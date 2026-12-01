package webdav

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"movistar-webdav-proxy/internal/config"
)

func restoreDefaultMaxUpload(t *testing.T) {
	t.Helper()
	prev := defaultMaxUploadMB.Load()
	t.Cleanup(func() { defaultMaxUploadMB.Store(prev) })
}

// Sin MAX_UPLOAD_MB: 4096 MB (Movistar) o el del proveedor (100 con O2).
// MAX_UPLOAD_MB, si está definida, manda siempre.
func TestGetMaxUploadMB_PorProveedorYVariable(t *testing.T) {
	restoreDefaultMaxUpload(t)
	t.Setenv("MAX_UPLOAD_MB", "")
	defaultMaxUploadMB.Store(4096)
	if got := GetMaxUploadMB(); got != 4096 {
		t.Errorf("por defecto = %d, quiero 4096", got)
	}
	SetDefaultMaxUploadMB(O2UploadLimitMB)
	if got := GetMaxUploadMB(); got != 100 || GetMaxUploadBytes() != 104857600 {
		t.Errorf("con O2 = %d MB (%d bytes), quiero 100 MB (104857600 bytes)", got, GetMaxUploadBytes())
	}
	t.Setenv("MAX_UPLOAD_MB", "4096")
	if got := GetMaxUploadMB(); got != 4096 {
		t.Errorf("MAX_UPLOAD_MB=4096 con O2 = %d, quiero 4096", got)
	}
	t.Setenv("MAX_UPLOAD_MB", "basura")
	if got := GetMaxUploadMB(); got != 100 {
		t.Errorf("MAX_UPLOAD_MB inválida = %d, quiero el del proveedor (100)", got)
	}
	SetDefaultMaxUploadMB(0) // un valor no válido no cambia nada
	if got := GetMaxUploadMB(); got != 100 {
		t.Errorf("tras SetDefaultMaxUploadMB(0) = %d, quiero 100", got)
	}
}

// Una subida que supera el límite se rechaza con 413 y un mensaje que explica qué
// hacer, tanto si el cliente avisa del tamaño (Content-Length) como si no (chunked).
func TestPUT_SuperaLimite413ConExplicacion(t *testing.T) {
	restoreDefaultMaxUpload(t)
	t.Setenv("MAX_UPLOAD_MB", "1")
	srv, cleanup := setupTestWebDAVServer(t, config.AuthConfig{AuthDisabled: true})
	defer cleanup()
	payload := bytes.Repeat([]byte("B"), 1024*1024+512)

	conLongitud := httptest.NewRequest("PUT", "/volumen_grande.zip", bytes.NewReader(payload))
	sinLongitud := httptest.NewRequest("PUT", "/volumen_grande_chunked.zip", io.NopCloser(bytes.NewReader(payload)))
	sinLongitud.ContentLength = -1

	for name, req := range map[string]*http.Request{"Content-Length": conLongitud, "chunked": sinLongitud} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: código %d, quiero 413", name, rec.Code)
		}
		body := rec.Body.String()
		for _, want := range []string{"límite de 1 MB", "MAX_UPLOAD_MB", "Reintentarlo no lo arreglará"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: el cuerpo no contiene %q: %q", name, want, body)
			}
		}
	}
}
