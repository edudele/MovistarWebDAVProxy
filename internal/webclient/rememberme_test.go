package webclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// El script que marca «recordarme» solo debe tocar la casilla del formulario de acceso
// y no volver a tratar una casilla ya manejada (para no desmarcarla en cada vuelta).
func TestRememberMeJSEsConservador(t *testing.T) {
	for _, quiero := range []string{".rememberContainer", "rmHandled", "'none'", "'handled'", "'already'", "'ticked'", "'failed'"} {
		if !strings.Contains(rememberMeJS, quiero) {
			t.Errorf("rememberMeJS debe contener %q", quiero)
		}
	}
}

func TestRememberMeLog(t *testing.T) {
	for res, quiero := range map[string]string{"ticked": "Marcada", "already": "ya estaba", "failed": "No se pudo", "none": "", "handled": "", "": ""} {
		got := rememberMeLog(res)
		if quiero == "" && got != "" || quiero != "" && !strings.Contains(got, quiero) {
			t.Errorf("rememberMeLog(%q) = %q, quiero que contenga %q", res, got, quiero)
		}
	}
}

func TestLoginViewAvisaDeRecordarme(t *testing.T) {
	rec := httptest.NewRecorder()
	(&LoginView{alwaysLogin: true}).Handler("/web-login/").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/web-login/", nil))
	if !strings.Contains(rec.Body.String(), "recordarme") {
		t.Error("la vista debe explicar la casilla «recordarme»")
	}
}

// Prueba con Chromium (CHROME_SMOKE=1): el script marca la casilla una vez, no la
// vuelve a tocar si el usuario la desmarca, y no hace nada sin formulario.
func TestSmokeRememberMeJS(t *testing.T) {
	if os.Getenv("CHROME_SMOKE") == "" {
		t.Skip("CHROME_SMOKE no definido")
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.Flag("no-sandbox", true))
	if p := os.Getenv("CHROME_PATH"); p != "" {
		opts = append(opts, chromedp.ExecPath(p))
	}
	actx, acancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer acancel()
	ctx, cancel := chromedp.NewContext(actx)
	defer cancel()
	ctx, tcancel := context.WithTimeout(ctx, 30*time.Second)
	defer tcancel()

	run := func(js string) string {
		t.Helper()
		v, err := chromedp.Run(ctx, chromedp.Evaluate[string](js))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	load := func(html string) {
		t.Helper()
		if _, err := chromedp.Run(ctx, chromedp.Navigate("data:text/html,"+url.PathEscape(html))); err != nil {
			t.Fatal(err)
		}
	}

	load(`<form><input name="user"></form>`)
	if got := run(rememberMeJS); got != "none" {
		t.Errorf("sin casilla: %q, quiero none", got)
	}

	load(`<div class="rememberContainer"><label><input type="checkbox" id="b"> recordarme</label></div>`)
	if got := run(rememberMeJS); got != "ticked" {
		t.Errorf("primera vez: %q, quiero ticked", got)
	}
	run(`document.getElementById('b').checked = false; 'x'`) // el usuario la desmarca
	if got := run(rememberMeJS); got != "handled" {
		t.Errorf("segunda vez: %q, quiero handled", got)
	}
	if run(`String(document.getElementById('b').checked)`) != "false" {
		t.Error("no debe volver a marcar una casilla que el usuario desmarcó")
	}

	load(`<div class="rememberContainer"><input type="checkbox" checked></div>`)
	if got := run(rememberMeJS); got != "already" {
		t.Errorf("ya marcada: %q, quiero already", got)
	}

	// Casilla accesible (role=checkbox) que cambia aria-checked al pulsarla.
	load(`<div class="rememberContainer"><span role="checkbox" aria-checked="false" onclick="this.setAttribute('aria-checked','true')"></span></div>`)
	if got := run(rememberMeJS); got != "ticked" {
		t.Errorf("role=checkbox: %q, quiero ticked", got)
	}
}
