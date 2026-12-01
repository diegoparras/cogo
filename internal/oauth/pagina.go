package oauth

import (
	"html/template"
	"net/http"
)

// La pantalla de consentimiento: con la estética Escriba del visor, en
// palabras de persona, y mostrando a dónde vuelve la aplicación (la
// especificación lo exige). Aprobar pide ser una persona: usa la llave raíz
// que el visor ya guardó en este navegador, o la sesión, o la pide.

type datosConsentimiento struct {
	Pedido      string
	Cliente     string
	ClienteHost string
	VueltaHost  string
	Perfiles    []string
	Propone     string
	// Herramientas: la conexión es al portero de herramientas, no a la memoria.
	Herramientas bool
}

var nombresPerfil = map[string]string{
	"simple":   "Para un chat: 5 herramientas (consultar, contar, preguntar, pedir permiso, ponerse al día)",
	"completo": "Para código: 14 herramientas",
	"todo":     "Todo, con radiografías: 16 herramientas",
}

var plantillaConsentimiento = template.Must(template.New("c").Funcs(template.FuncMap{
	"nombrePerfil": func(p string) string {
		if n, ok := nombresPerfil[p]; ok {
			return n
		}
		return p
	},
}).Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Conectar {{.Cliente}} a COGO</title>
<link rel="stylesheet" href="/fonts.css">
<style>
:root{--bg:#fafafb;--panel:#fff;--border:rgba(15,15,20,.10);--text:#16161a;--muted:#70707b;--muted2:#3c3c44;--accent:#3f4654;--ok:#1a7f37;--err:#cf222e}
@media (prefers-color-scheme: dark){:root{--bg:#0a0a0c;--panel:#141418;--border:rgba(255,255,255,.10);--text:#ededf0;--muted:#8b8b96;--muted2:#bdbdc7;--accent:#9aa4b2;--ok:#3fb950;--err:#f85149}}
body{margin:0;background:var(--bg);color:var(--text);font:14px/1.5 Inter,-apple-system,"Segoe UI",Roboto,sans-serif;letter-spacing:-.011em;display:grid;place-items:center;min-height:100vh;padding:24px;box-sizing:border-box}
.c{width:min(460px,100%);background:var(--panel);border:1px solid var(--border);border-radius:16px;padding:24px;display:flex;flex-direction:column;gap:14px;box-shadow:0 12px 32px -16px rgba(15,15,20,.16)}
.logo{width:40px;height:40px;border-radius:10px}
h1{margin:0;font-size:20px;font-weight:600;letter-spacing:-.02em}
p{margin:0;color:var(--muted2)}
.dato{font-size:13px;color:var(--muted)}
.dato b{color:var(--text);font-weight:600}
label{display:flex;gap:8px;align-items:flex-start;font-size:13.5px;cursor:pointer}
input[type=password]{font:inherit;padding:9px 12px;border:1px solid var(--border);border-radius:9px;background:transparent;color:var(--text)}
.botones{display:flex;gap:8px;justify-content:flex-end}
button{font:inherit;font-size:13.5px;font-weight:600;border-radius:10px;padding:9px 15px;cursor:pointer;border:1px solid var(--accent);background:var(--accent);color:#fff}
button.no{background:transparent;color:var(--text);border-color:var(--border)}
.msg{font-size:13px;color:var(--err)}
.oculto{display:none}
</style></head><body>
<main class="c">
<img class="logo" src="/cogo.svg" alt="COGO">
{{if .Herramientas}}<h1>¿Dejás que {{.Cliente}} use tus herramientas?</h1>
<p>Va a poder usar las herramientas que aprobaste en COGO (GitHub, n8n, tus APIs). Leer pasa; cada escritura pasa por el freno de COGO y, si hace falta, por tu bandeja. No ve tu memoria con esta conexión.</p>
{{else}}<h1>¿Dejás que {{.Cliente}} use COGO?</h1>
<p>Va a poder leer lo que tu proyecto sabe y contar lo que descubra. COGO decide el color de cada cosa: la aplicación no.</p>
{{end}}<div class="dato">Aplicación: <b>{{.ClienteHost}}</b> · vuelve a: <b>{{.VueltaHost}}</b></div>
{{if not .Herramientas}}<div>
{{range .Perfiles}}<label><input type="radio" name="perfil" value="{{.}}"{{if eq . $.Propone}} checked{{end}}> {{nombrePerfil .}}</label>
{{end}}</div>{{end}}
<div id="llave" class="oculto"><p>Para aprobar tenés que ser vos: pegá la llave raíz de COGO.</p><input type="password" id="raiz" placeholder="llave raíz"></div>
<div class="msg" id="msg"></div>
<div class="botones"><button class="no" id="no">No permitir</button><button id="si">Permitir</button></div>
<p class="dato">Lo podés revocar cuando quieras desde COGO → Conexiones MCP.</p>
</main>
<script>
const pedido = {{.Pedido}};
async function responder(permite) {
  const perfil = (document.querySelector("input[name=perfil]:checked") || {}).value || "";
  const raiz = document.getElementById("raiz").value.trim();
  let tok = raiz; try { if (!tok) tok = localStorage.getItem("cogo.token") || ""; } catch (e) {}
  const h = { "Content-Type": "application/json" };
  if (tok) h.Authorization = "Bearer " + tok;
  const r = await fetch("/api/oauth/aprobar", { method: "POST", headers: h, credentials: "same-origin", body: JSON.stringify({ pedido, permite, perfil }) });
  if (r.status === 401 || r.status === 403) {
    document.getElementById("llave").classList.remove("oculto");
    document.getElementById("msg").textContent = raiz ? "Esa llave no alcanza para aprobar." : "";
    return;
  }
  const j = await r.json().catch(() => ({}));
  if (!j.ok) { document.getElementById("msg").textContent = j.error || "No se pudo responder."; return; }
  if (raiz) { try { localStorage.setItem("cogo.token", raiz); } catch (e) {} }
  location.assign(j.redirect);
}
document.getElementById("si").addEventListener("click", () => responder(true));
document.getElementById("no").addEventListener("click", () => responder(false));
</script>
</body></html>`))

var plantillaError = template.Must(template.New("e").Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>COGO</title>
<style>body{margin:0;font:14px/1.5 Inter,-apple-system,"Segoe UI",sans-serif;display:grid;place-items:center;min-height:100vh;padding:24px;background:#fafafb;color:#16161a}main{max-width:440px;border:1px solid rgba(15,15,20,.1);border-radius:16px;padding:24px;background:#fff}h1{font-size:18px;margin:0 0 8px}p{margin:0;color:#3c3c44}</style>
</head><body><main><h1>{{.T}}</h1><p>{{.D}}</p></main></body></html>`))

func paginaConsentimiento(w http.ResponseWriter, d datosConsentimiento) {
	cabecerasPagina(w)
	_ = plantillaConsentimiento.Execute(w, d)
}

func paginaError(w http.ResponseWriter, titulo, detalle string) {
	cabecerasPagina(w)
	w.WriteHeader(http.StatusBadRequest)
	_ = plantillaError.Execute(w, struct{ T, D string }{titulo, detalle})
}

// cabecerasPagina: la pantalla de consentimiento no se puede embeber (contra el
// clickjacking: que otra página te haga tocar "Permitir" sin verlo) ni guardar.
func cabecerasPagina(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}
