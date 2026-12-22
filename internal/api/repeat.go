package api

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

// O clique duplo. O navegador manda o formulário duas vezes, e os dois pedidos chegam juntos: cada um
// confere "já existe um?" antes de o outro gravar, e nascem dois avisos, dois recados, dois jobs. Aqui,
// o mesmo formulário da mesma sessão espera o primeiro terminar e recebe a resposta dele.

// repeatWindow: por quanto tempo o formulário igual é o mesmo clique (var: os testes mudam).
var repeatWindow = 3 * time.Second

type repeats struct {
	mu sync.Mutex
	m  map[[sha256.Size]byte]*repeat
}

type repeat struct {
	done   chan struct{} // fechado quando o primeiro terminou
	at     time.Time
	status int
	to     string // para onde o primeiro mandou; vazio: não há o que repetir
}

// repeatKey: o que faz dois pedidos serem o mesmo clique. ok falso: não se aplica (o envio de arquivo, e
// os comandos da Tela remota, em que repetir a tecla é o normal).
func repeatKey(r *http.Request, session []byte) (key [sha256.Size]byte, ok bool) {
	if r.Method != http.MethodPost || strings.HasPrefix(r.URL.Path, "/painel/tela/") {
		return key, false
	}
	var body []byte
	if r.Body != nil && r.Body != http.NoBody {
		if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/x-www-form-urlencoded" {
			return key, false
		}
		var err error
		if body, err = io.ReadAll(io.LimitReader(r.Body, maxPanelForm)); err != nil { // já está na memória (checkFormText)
			return key, false
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	h := sha256.New()
	for _, p := range [][]byte{session, []byte(r.URL.RequestURI()), body} {
		_, _ = fmt.Fprintf(h, "%d:", len(p))
		_, _ = h.Write(p)
	}
	return [sha256.Size]byte(h.Sum(nil)), true
}

// do roda next uma vez por clique. Só o redirecionamento se repete: uma página mostrada na hora (um
// token que aparece uma vez) ou um erro roda de novo, mas nunca ao mesmo tempo que o primeiro.
func (p *repeats) do(w http.ResponseWriter, r *http.Request, key [sha256.Size]byte, next func(http.ResponseWriter)) {
	for {
		p.mu.Lock()
		if p.m == nil {
			p.m = map[[sha256.Size]byte]*repeat{}
		}
		e := p.m[key]
		if e == nil {
			e = &repeat{done: make(chan struct{})}
			p.m[key] = e
			p.mu.Unlock()
			p.first(w, key, e, next)
			return
		}
		p.mu.Unlock()
		select {
		case <-e.done:
		case <-r.Context().Done():
			return // o navegador desistiu deste
		}
		if e.to != "" && time.Since(e.at) < repeatWindow {
			http.Redirect(w, r, e.to, e.status)
			return
		}
		p.forget(key, e)
	}
}

func (p *repeats) first(w http.ResponseWriter, key [sha256.Size]byte, e *repeat, next func(http.ResponseWriter)) {
	rec := &statusRecorder{ResponseWriter: w}
	defer func() { // também com pânico: quem espera não fica preso
		e.at = time.Now()
		if rec.status >= 300 && rec.status < 400 {
			e.status, e.to = rec.status, w.Header().Get("Location")
		}
		keep := e.to != "" && repeatWindow > 0
		close(e.done)
		if !keep {
			p.forget(key, e)
			return
		}
		time.AfterFunc(repeatWindow, func() { p.forget(key, e) })
	}()
	next(rec)
}

func (p *repeats) forget(key [sha256.Size]byte, e *repeat) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m[key] == e {
		delete(p.m, key)
	}
}
