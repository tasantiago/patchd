package api

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/tasantiago/patchd/internal/texto"
)

// Voltar ao lugar depois de entrar (docs/interface-painel.md). A sessão vence com 30 minutos parada, e
// os links dos avisos abrem o painel de fora: sem isto, quem atende entrava e caía na página inicial,
// e a resposta que estava escrevendo se perdia.
//
// O destino fica num cookie de 15 minutos, no navegador da pessoa. Ele só vale se for uma página do
// próprio painel: nada que venha de fora escolhe outro endereço.
const (
	backCookie = "patchd_volta"
	backMaxAge = 15 * 60
	backMaxLen = 1500
	// keptMax: quanto do texto que não foi enviado volta para a tela.
	keptMax = 8000
)

// keptFields: os campos de texto livre dos formulários, que valem ser devolvidos. Só estes: uma senha
// ou um código nunca volta para a tela.
var keptFields = []string{"texto", "resposta", "mensagem", "nota", "motivo", "observacao", "descricao"}

// backTarget confere o destino: uma página do painel, no próprio servidor. Vazio: não serve.
func backTarget(uri string) string {
	if len(uri) > backMaxLen || strings.ContainsFunc(uri, func(r rune) bool { return r <= ' ' || r == '\\' || r >= 0x7f }) {
		return ""
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" || !strings.HasPrefix(uri, "/painel/") {
		return ""
	}
	// Com ".." ou "//" o caminho poderia virar outro depois de arrumado pelo navegador ou pelo servidor.
	if c := path.Clean(u.Path); c != strings.TrimSuffix(u.Path, "/") || c == "/painel" || !strings.HasPrefix(c, "/painel/") {
		return ""
	}
	for _, p := range []string{"/painel/entrar", "/painel/sair", "/painel/oidc"} {
		if u.Path == p || strings.HasPrefix(u.Path, p+"/") {
			return ""
		}
	}
	if path.Ext(u.Path) != "" { // CSV, imagens e estilos: não são páginas
		return ""
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}

// wantedPage: a página em que a pessoa estava. No envio de um formulário, é a página do formulário.
func wantedPage(r *http.Request) string {
	if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "document" {
		return ""
	}
	if r.Method == http.MethodGet {
		return backTarget(r.URL.RequestURI())
	}
	u, err := url.Parse(r.Referer())
	if err != nil || u.Host != r.Host {
		return ""
	}
	return backTarget(u.RequestURI())
}

func setBackCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	// SameSite=Lax: o link do aviso vem de outro site (o Telegram), e o cookie precisa chegar à página de
	// entrar. Não é credencial: só diz para onde ir, e é conferido na volta.
	// #nosec G124 -- Lax de propósito; Secure segue o TLS da conexão (o laboratório roda sem TLS)
	http.SetCookie(w, &http.Cookie{Name: backCookie, Value: value, Path: "/painel/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil})
}

// toLogin manda para a página de entrar, lembrando o lugar. Se um texto deixou de ser enviado porque a
// sessão venceu, ele volta na própria página, para copiar.
func (a *api) toLogin(w http.ResponseWriter, r *http.Request) {
	if to := wantedPage(r); to != "" {
		setBackCookie(w, r, base64.RawURLEncoding.EncodeToString([]byte(to)), backMaxAge)
	}
	if kept := keptText(r); kept != "" {
		a.renderLogin(w, http.StatusUnauthorized, loginData{Kept: kept, AD: a.directory != nil})
		return
	}
	http.Redirect(w, r, "/painel/entrar", http.StatusSeeOther)
}

// keptText: o que a pessoa escreveu e não foi enviado. O formulário já passou pelo sameOrigin.
func keptText(r *http.Request) string {
	// O corpo já foi lido e limitado por checkFormText; o de um envio de arquivo não é aberto aqui.
	if r.Method != http.MethodPost || r.ParseForm() != nil {
		return ""
	}
	var out []string
	for _, f := range keptFields {
		if v := strings.TrimSpace(r.PostForm.Get(f)); v != "" {
			out = append(out, v)
		}
	}
	return texto.Clip(strings.Join(out, "\n\n"), keptMax)
}

// backPage lê o destino do cookie, conferido de novo: o navegador pode mandar qualquer coisa.
func backPage(r *http.Request) string {
	c, err := r.Cookie(backCookie)
	if err != nil {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return ""
	}
	return backTarget(string(b))
}

// afterLogin diz para onde ir depois de entrar, e esquece o lugar.
func afterLogin(w http.ResponseWriter, r *http.Request) string {
	to := backPage(r)
	if _, err := r.Cookie(backCookie); err == nil {
		setBackCookie(w, r, "", -1)
	}
	if to == "" {
		return "/painel/"
	}
	return to
}

// alreadyIn: quem abre um link do Telegram Web pode já ter entrado. O navegador não manda o cookie da
// sessão num pedido que vem de outro site (SameSite=Strict, que protege as páginas), e a pessoa via a
// tela de entrar. O link, clicado já dentro do painel, leva a sessão junto.
func alreadyIn(r *http.Request) string {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "cross-site" && s != "same-site" {
		return ""
	}
	return backPage(r)
}
