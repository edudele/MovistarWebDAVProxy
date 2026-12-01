package webdav

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"movistar-webdav-proxy/internal/config"
	"movistar-webdav-proxy/internal/sapi"
)

// limitCloud simula una nube que no deja llevar a la papelera una carpeta con más
// de `limit` elementos (FOL-1036), como Movistar/O2 con folders.softdelete-updates-limit.
type limitCloud struct {
	mu      sync.Mutex
	limit   int
	folders map[int64][]map[string]interface{} // hijas por carpeta madre
	files   map[int64][]string                 // ids de archivo por carpeta
	deleted map[int64]bool                     // carpetas borradas
	fileDel int
	fol1036 int
}

func (c *limitCloud) items(id int64) int {
	n := len(c.files[id])
	for _, f := range c.folders[id] {
		n += 1 + c.items(f["id"].(int64))
	}
	return n
}

func (c *limitCloud) remove(parent int64, id int64) {
	list := c.folders[parent]
	for i, f := range list {
		if f["id"].(int64) == id {
			c.folders[parent] = append(list[:i:i], list[i+1:]...)
			return
		}
	}
}

func (c *limitCloud) parentOf(id int64) int64 {
	for p, list := range c.folders {
		for _, f := range list {
			if f["id"].(int64) == id {
				return p
			}
		}
	}
	return -1
}

func newLimitCloud(t *testing.T, limit int) (*limitCloud, *MovistarFS) {
	t.Helper()
	c := &limitCloud{limit: limit, folders: map[int64][]map[string]interface{}{}, files: map[int64][]string{}, deleted: map[int64]bool{}}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		body, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		defer c.mu.Unlock()
		switch {
		case r.URL.Path == "/sapi/media/folder/root" && q.Get("action") == "get":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": map[string]interface{}{
				"folders": []map[string]interface{}{{"id": 100, "name": "Root", "parentid": 0, "magic": true}}}})
		case r.URL.Path == "/sapi/media/folder" && q.Get("action") == "list":
			p, _ := strconv.ParseInt(q.Get("parentid"), 10, 64)
			off, _ := strconv.Atoi(q.Get("offset"))
			list := c.folders[p]
			if off > len(list) {
				off = len(list)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": map[string]interface{}{"folders": list[off:]}})
		case r.URL.Path == "/sapi/media/folder" && q.Get("action") == "softdelete":
			var id int64
			if v := q.Get("id"); v != "" {
				id, _ = strconv.ParseInt(v, 10, 64)
			} else {
				var b struct {
					Data struct {
						IDs []int64 `json:"ids"`
					} `json:"data"`
				}
				_ = json.Unmarshal(body, &b)
				if len(b.Data.IDs) > 0 {
					id = b.Data.IDs[0]
				}
			}
			if c.items(id) > c.limit {
				c.fol1036++
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"error": map[string]interface{}{"code": "FOL-1036", "message": "too many items"}})
				return
			}
			c.remove(c.parentOf(id), id)
			c.deleted[id] = true
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": "ok"})
		case r.URL.Path == "/sapi/media" && q.Get("action") == "get":
			fid, _ := strconv.ParseInt(q.Get("folderid"), 10, 64)
			off, _ := strconv.Atoi(q.Get("offset"))
			var media []map[string]interface{}
			for _, id := range c.files[fid] {
				media = append(media, map[string]interface{}{"id": id, "name": "f" + id + ".zip", "size": 10})
			}
			if off > len(media) {
				off = len(media)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": map[string]interface{}{"media": media[off:]}})
		case (r.URL.Path == "/sapi/media/file" && q.Get("action") == "delete") || (r.URL.Path == "/sapi/media" && q.Get("action") == "softdelete"):
			id := q.Get("id")
			if id == "" {
				var b struct {
					Data struct {
						Files []json.Number `json:"files"`
					} `json:"data"`
				}
				dec := json.NewDecoder(bytes.NewReader(body))
				dec.UseNumber()
				_ = dec.Decode(&b)
				if len(b.Data.Files) > 0 {
					id = b.Data.Files[0].String()
				}
			}
			for fid, ids := range c.files {
				for i, x := range ids {
					if x == id {
						c.files[fid] = append(ids[:i:i], ids[i+1:]...)
						c.fileDel++
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": "ok"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": map[string]interface{}{"media": []interface{}{}}})
		}
	}))
	t.Cleanup(mock.Close)
	client, err := sapi.NewClient(config.AccountConfig{Provider: "o2", Phone: "612345678", AccessToken: "a", RefreshToken: "r", ValidationKey: "vk"})
	if err != nil {
		t.Fatal(err)
	}
	client.SetBaseURLs(mock.URL+"/sapi", mock.URL)
	return c, NewMovistarFS(client)
}

// Una carpeta con más elementos que el límite (como la de una copia de Duplicati con
// 1.700 volúmenes) se borra por partes en vez de fallar con FOL-1036.
func TestRemoveAll_CarpetaQueSuperaElLimiteSeBorraPorPartes(t *testing.T) {
	c, mfs := newLimitCloud(t, 5)
	c.folders[100] = []map[string]interface{}{{"id": int64(300), "name": "respenda", "parentid": int64(100)}}
	c.folders[300] = []map[string]interface{}{{"id": int64(301), "name": "sub", "parentid": int64(300)}}
	for i := 0; i < 12; i++ {
		c.files[300] = append(c.files[300], fmt.Sprint(1000+i))
	}
	for i := 0; i < 8; i++ {
		c.files[301] = append(c.files[301], fmt.Sprint(2000+i))
	}

	if err := mfs.RemoveAll(context.Background(), "/respenda"); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if !c.deleted[300] || !c.deleted[301] {
		t.Fatalf("carpetas borradas: %v", c.deleted)
	}
	if c.fileDel != 20 || c.fol1036 == 0 {
		t.Errorf("archivos borrados %d (quiero 20), FOL-1036 recibidos %d (quiero > 0)", c.fileDel, c.fol1036)
	}
}

// Una carpeta dentro del límite se sigue borrando de una vez, sin tocar sus archivos.
func TestRemoveAll_CarpetaDentroDelLimiteDeUnaVez(t *testing.T) {
	c, mfs := newLimitCloud(t, 5)
	c.folders[100] = []map[string]interface{}{{"id": int64(300), "name": "pequena", "parentid": int64(100)}}
	c.files[300] = []string{"1", "2", "3"}
	if err := mfs.RemoveAll(context.Background(), "/pequena"); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if !c.deleted[300] || c.fileDel != 0 || c.fol1036 != 0 {
		t.Errorf("borrada=%v, archivos borrados uno a uno=%d, FOL-1036=%d; quiero true, 0, 0", c.deleted[300], c.fileDel, c.fol1036)
	}
}
