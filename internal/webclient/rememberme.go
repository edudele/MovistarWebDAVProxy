package webclient

import (
	"context"
	"time"

	"github.com/chromedp/chromedp"

	"movistar-webdav-proxy/internal/logger"
)

// La sesión de la web caduca a las 24 h aunque haya actividad. Solo se renueva sola
// si el inicio de sesión dejó la cookie persistente (PLC), y la web solo la crea si
// en el formulario de acceso está marcada la casilla «recordarme» / «No cerrar
// sesión» (`rememberme=true`, también en el acceso con código por SMS). Esa casilla
// no viene marcada de serie, así que el proxy la marca cuando aparece. El inicio de
// sesión aparte (/web-relogin/) solo adopta una sesión con PLC, así que allí es
// imprescindible.
//
// Cada casilla se trata una sola vez (rmHandled): si el usuario la desmarca a mano,
// no se vuelve a marcar.
//
// Devuelve: none (no hay casilla), handled (ya tratada), already (ya estaba marcada),
// ticked (marcada ahora) o failed (no se pudo marcar).
const rememberMeJS = `(() => {
  const c = document.querySelector('.rememberContainer');
  if (!c) return 'none';
  const box = c.querySelector('input[type="checkbox"]') || c.querySelector('[role="checkbox"]');
  if (!box) return 'none';
  if (box.dataset.rmHandled) return 'handled';
  box.dataset.rmHandled = '1';
  const isOn = () => box.matches('input') ? box.checked : box.getAttribute('aria-checked') === 'true';
  if (isOn()) return 'already';
  box.click();
  if (!isOn()) { const l = c.querySelector('label'); if (l) l.click(); }
  return isOn() ? 'ticked' : 'failed';
})()`

// tickRememberMe marca «recordarme» en la pantalla de acceso de la pestaña si
// aparece. Se llama mientras no hay sesión iniciada (pestaña principal) o mientras
// se espera el inicio de sesión aparte.
func tickRememberMe(tab context.Context) {
	ctx, cancel := context.WithTimeout(tab, 5*time.Second)
	defer cancel()
	res, err := chromedp.Run(ctx, chromedp.Evaluate[string](rememberMeJS))
	if err != nil {
		return
	}
	if msg := rememberMeLog(res); msg != "" {
		logger.Log("%s", msg)
	}
}

// rememberMeLog devuelve la línea de log para el resultado de rememberMeJS (vacía
// si no hay nada que contar).
func rememberMeLog(res string) string {
	switch res {
	case "ticked":
		return "[WebSession] ☑️ Marcada la casilla «recordarme» del acceso: la sesión podrá renovarse sola."
	case "already":
		return "[WebSession] ☑️ La casilla «recordarme» del acceso ya estaba marcada."
	case "failed":
		return "[WebSession] ⚠️ No se pudo marcar la casilla «recordarme»: márcala a mano antes de iniciar sesión."
	}
	return ""
}
