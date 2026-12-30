package api

import (
	"errors"
	"html/template"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
)

func machineGone(err error) bool { return errors.Is(err, jobs.ErrMachineUnavailable) }

// withErrorPages troca a resposta curta do http.Error e do http.NotFound (uma linha preta numa página branca, e em inglês quando é a do próprio Go) por uma página do
// painel, com o motivo, a busca e o caminho de volta. Vale só para quem pediu HTML numa tela do painel: a API, os downloads, as imagens e os scripts recebem o de antes.
func (a *api) withErrorPages(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isPanel(r) || r.Method == http.MethodHead || !strings.Contains(r.Header.Get("Accept"), "text/html") {
			next.ServeHTTP(w, r)
			return
		}
		e := &errorHolder{ResponseWriter: w}
		next.ServeHTTP(e, r)
		if e.held != 0 {
			a.errorPage(w, r, e.held, strings.TrimSpace(string(e.text)))
		}
	})
}

// errorHolder segura a resposta de erro em texto puro; o resto passa direto.
type errorHolder struct {
	http.ResponseWriter
	wrote bool
	held  int
	text  []byte
}

func (e *errorHolder) WriteHeader(code int) {
	if e.held != 0 {
		return
	}
	if !e.wrote && code >= 400 && strings.HasPrefix(e.Header().Get("Content-Type"), "text/plain") && e.Header().Get("Content-Disposition") == "" {
		e.held = code
		return
	}
	e.wrote = e.wrote || code >= 200
	e.ResponseWriter.WriteHeader(code)
}

func (e *errorHolder) Write(b []byte) (int, error) {
	if e.held != 0 {
		e.text = append(e.text, b[:min(len(b), max(2000-len(e.text), 0))]...)
		return len(b), nil
	}
	e.wrote = true
	return e.ResponseWriter.Write(b)
}

// Unwrap deixa o http.ResponseController alcançar a conexão.
func (e *errorHolder) Unwrap() http.ResponseWriter { return e.ResponseWriter }

type errorPageView struct {
	pageBase
	Heading, Text string
	Retry         bool // o que foi enviado não valeu: voltar traz o formulário preenchido
	Search        bool
}

func (a *api) errorPage(w http.ResponseWriter, r *http.Request, code int, text string) {
	w.Header().Del("Content-Length")
	v := errorPageView{Heading: "Não deu certo", Text: sentence(text), Retry: r.Method == http.MethodPost}
	switch {
	case code == http.StatusNotFound:
		v.Heading, v.Search, v.Retry = "Não encontrei esta página", true, false
		if text == "404 page not found" {
			v.Text = "O endereço mudou, ou o que ele mostrava não existe mais: um computador aposentado, um pedido já apagado, um link antigo."
		}
	case code == http.StatusMethodNotAllowed:
		v.Heading, v.Text = "Este endereço é de um botão", "Ele só funciona pelo botão da página, não aberto direto no navegador. Acontece ao recarregar depois de entrar de novo: nada foi feito."
	case code == http.StatusRequestEntityTooLarge || text == "formulário inválido":
		v.Text = "O servidor não conseguiu ler o que foi enviado: grande demais, ou cortado no caminho. Nada foi gravado."
	}
	// Num erro do próprio servidor o layout não é montado: ele também lê o banco.
	if code < http.StatusInternalServerError {
		if s, _, ok, err := a.currentSession(r); err == nil && ok {
			v.pageBase = a.baseFor(r.Context(), s, v.Heading, "")
			a.render(w, r, code, "erro-painel", v)
			return
		}
	}
	pageHeaders(w)
	w.WriteHeader(code)
	_ = plainErrorPage.Execute(w, v)
}

// sentence: o recado começa com maiúscula e termina com ponto.
func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return ""
	}
	s = string(unicode.ToUpper(r)) + s[n:]
	if !strings.ContainsAny(s[len(s)-1:], ".!?") {
		s += "."
	}
	return s
}

var plainErrorPage = template.Must(template.New("erro-simples").Parse(`<!doctype html><html lang="pt-BR"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Heading}} · patchd</title>` + faviconLink + styleLink + `</head>
<body class="entrar"><main class="entrar"><div class="card"><h1>{{.Heading}}</h1>
<p>{{.Text}}</p>
<p><a href="/painel">Voltar ao início</a></p></div></main></body></html>`))

var _ = template.Must(pages.New("erro-painel").Parse(`{{template "topo" .}}
<h1>{{.Heading}}</h1>
<div class="card"><p>{{.Text}}</p>
{{if .Retry}}<p>Volte pelo navegador: o formulário continua preenchido.</p>{{end}}
{{if .Search}}<form method="get" action="/painel/buscar" class="filtros" role="search"><label>O que você procurava? <input type="search" name="q" maxlength="300" placeholder="computador, pessoa, IP…"></label><button type="submit">Buscar</button></form>{{end}}
<p><a class="btn sec" href="/painel/">Ir para o início</a> <a class="btn sec" href="/painel/parque">Ver os computadores</a></p></div>
{{template "fim"}}`))
