package webdav

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"movistar-webdav-proxy/internal/config"
	"movistar-webdav-proxy/internal/sapi"
)

// rangeServer sirve payload por rangos. cut decide cuántos bytes entrega como
// mucho una respuesta (según el inicio y si el rango era cerrado); 0 = sin corte.
// La respuesta anuncia en Content-Length/Content-Range lo que de verdad envía,
// como hace O2 con los archivos de más de 2 GiB (issue #84 del original).
type rangeServer struct {
	payload []byte
	cut     func(start int64, closed bool) int64
	mu      sync.Mutex
	ranges  []string
}

func (s *rangeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rng := r.Header.Get("Range")
	s.mu.Lock()
	s.ranges = append(s.ranges, rng)
	s.mu.Unlock()
	start, closed := int64(0), false
	if rng != "" {
		spec := strings.TrimPrefix(rng, "bytes=")
		parts := strings.SplitN(spec, "-", 2)
		start, _ = strconv.ParseInt(parts[0], 10, 64)
		closed = len(parts) == 2 && parts[1] != ""
	}
	end := int64(len(s.payload))
	if s.cut != nil {
		if c := s.cut(start, closed); c > 0 && start+c < end {
			end = start + c
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start, 10))
	if rng != "" {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, len(s.payload)))
		w.WriteHeader(http.StatusPartialContent)
	}
	_, _ = w.Write(s.payload[start:end])
}

func newRangeReader(t *testing.T, s *rangeServer) *WebDAVFileReader {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	client, err := sapi.NewClient(config.AccountConfig{Provider: "o2", AccessToken: "x"})
	if err != nil {
		t.Fatal(err)
	}
	client.SetBaseURLs(srv.URL+"/sapi", srv.URL+"/upload")
	mfs := NewMovistarFS(client)
	item := sapi.MediaItem{Name: "video.mkv", URL: srv.URL + "/file", Size: int64(len(s.payload))}
	return NewWebDAVFileReader(mfs, "/video.mkv", item)
}

func testPayload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

// Un corte a mitad de una descarga larga se retoma sin que el cliente lo note.
func TestFileReader_RetomaCorteLargo(t *testing.T) {
	payload := testPayload(5 << 20)
	s := &rangeServer{payload: payload, cut: func(int64, bool) int64 { return 2 << 20 }}
	r := newRangeReader(t, s)
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("contenido distinto: %d bytes leídos de %d", len(got), len(payload))
	}
	if len(s.ranges) != 3 {
		t.Errorf("peticiones = %v, quiero 3", s.ranges)
	}
}

// Si con el rango abierto la nube entrega solo 2 bytes, se pasa al rango cerrado.
func TestFileReader_RangoAbiertoCortoPasaACerrado(t *testing.T) {
	payload := testPayload(3 << 20)
	s := &rangeServer{payload: payload, cut: func(start int64, closed bool) int64 {
		if start >= 1<<20 && !closed {
			return 2
		}
		return 0
	}}
	r := newRangeReader(t, s)
	defer r.Close()
	if _, err := r.Seek(2<<20, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, payload[2<<20:]) {
		t.Fatalf("contenido distinto: %d bytes", len(got))
	}
	want := []string{fmt.Sprintf("bytes=%d-", 2<<20), fmt.Sprintf("bytes=%d-%d", 2<<20+2, len(payload)-1)}
	if fmt.Sprint(s.ranges) != fmt.Sprint(want) {
		t.Errorf("peticiones = %q, quiero %q", s.ranges, want)
	}
}

// Si la nube corta siempre a los pocos bytes, se abandona enseguida con un error
// en vez de pedir miles de rangos.
func TestFileReader_CorteSiempreCortoAbandona(t *testing.T) {
	payload := testPayload(1 << 20)
	s := &rangeServer{payload: payload, cut: func(start int64, _ bool) int64 {
		if start >= 1000 {
			return 2
		}
		return 0
	}}
	r := newRangeReader(t, s)
	defer r.Close()
	if _, err := r.Seek(1000, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if !errors.Is(err, errDownloadCutShort) {
		t.Fatalf("err = %v, quiero errDownloadCutShort", err)
	}
	if len(got) != 6 {
		t.Errorf("leídos %d bytes, quiero 6 (3 cortes de 2)", len(got))
	}
	if len(s.ranges) != 3 {
		t.Errorf("peticiones = %d (%q), quiero 3", len(s.ranges), s.ranges)
	}
}

// Un archivo que llega entero no genera peticiones de más.
func TestFileReader_SinCorteUnaPeticion(t *testing.T) {
	payload := testPayload(64 << 10)
	s := &rangeServer{payload: payload}
	r := newRangeReader(t, s)
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("ReadAll: %v, %d bytes", err, len(got))
	}
	if len(s.ranges) != 1 {
		t.Errorf("peticiones = %q, quiero 1", s.ranges)
	}
}
