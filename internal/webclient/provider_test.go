package webclient

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func restoreProvider(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { SetProvider("movistar") })
}

func TestSetProviderEligeElPortal(t *testing.T) {
	restoreProvider(t)
	casos := []struct{ provider, portal, upload, name string }{
		{"movistar", "https://micloud.movistar.es", "https://upload.micloud.movistar.es", "Movistar Cloud"},
		{"o2", "https://cloud.o2online.es", "https://upload.cloud.o2online.es", "O2 Cloud"},
		{" O2 ", "https://cloud.o2online.es", "https://upload.cloud.o2online.es", "O2 Cloud"},
		{"", "https://micloud.movistar.es", "https://upload.micloud.movistar.es", "Movistar Cloud"},
		{"otro", "https://micloud.movistar.es", "https://upload.micloud.movistar.es", "Movistar Cloud"},
	}
	for _, c := range casos {
		SetProvider(c.provider)
		if PortalURL != c.portal || uploadURL != c.upload || PortalName() != c.name {
			t.Errorf("SetProvider(%q) = %q, %q, %q; quiero %q, %q, %q", c.provider, PortalURL, uploadURL, PortalName(), c.portal, c.upload, c.name)
		}
	}
}

// Sin llamar a SetProvider, el modo web sigue siendo el de Movistar Cloud.
func TestProveedorPorDefectoEsMovistar(t *testing.T) {
	if PortalURL != "https://micloud.movistar.es" || uploadURL != "https://upload.micloud.movistar.es" || PortalName() != "Movistar Cloud" {
		t.Fatalf("por defecto: %q, %q, %q", PortalURL, uploadURL, PortalName())
	}
}

func TestOnLoginPage(t *testing.T) {
	restoreProvider(t)
	SetProvider("movistar")
	for href, want := range map[string]bool{
		"https://micloud.movistar.es/login": true,
		"https://t3.movistar.es/algo":       true,
		"https://auth.telefonica.es/x":      true,
		"https://micloud.movistar.es/":      false,
		"https://otra.web.es/":              false, // con Movistar no cambia nada
		"chrome-error://chromewebdata/":     false,
	} {
		if got := onLoginPage(href); got != want {
			t.Errorf("movistar onLoginPage(%q) = %v, quiero %v", href, got, want)
		}
	}
	SetProvider("o2")
	for href, want := range map[string]bool{
		"https://cloud.o2online.es/login":      true,
		"https://cloud.o2online.es/":           false,
		"https://cloud.o2online.es/#/photos":   false,
		"https://acceso.o2online.es/identidad": true, // acceso fuera del portal: no se le saca de ahí
		"about:blank":                          false,
		"chrome-error://chromewebdata/":        false,
	} {
		if got := onLoginPage(href); got != want {
			t.Errorf("o2 onLoginPage(%q) = %v, quiero %v", href, got, want)
		}
	}
}

func TestLoginViewMuestraElProveedor(t *testing.T) {
	restoreProvider(t)
	for provider, name := range map[string]string{"movistar": "Movistar Cloud", "o2": "O2 Cloud"} {
		SetProvider(provider)
		rec := httptest.NewRecorder()
		(&LoginView{alwaysLogin: true}).Handler("/web-login/").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/web-login/", nil))
		body := rec.Body.String()
		if !strings.Contains(body, "Inicio de sesión en "+name) || strings.Contains(body, "{{PORTAL}}") {
			t.Errorf("%s: la vista no muestra %q", provider, name)
		}
	}
}

// El script de las llamadas a SAPI debe leer validationKey sin distinguir mayúsculas.
func TestSapiJSValidationKeySinMayusculas(t *testing.T) {
	if !strings.Contains(sapiJS, "/validationKey=([^;]+)/i") {
		t.Error("sapiJS debe buscar validationKey sin distinguir mayúsculas")
	}
}
