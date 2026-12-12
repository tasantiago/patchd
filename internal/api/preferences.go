package api

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
)

// Preferências visuais (o que a página inicial e a Ao vivo mostram): da conta, neste
// navegador, num cookie. A lista de chaves é fechada; o cookie não controla autorização nem
// leva dado ao template, só liga e desliga blocos que a conta já pode ver.

// prefMaxCookie: o valor mais longo aceito (as listas são curtas; maior que isso, cookie forjado).
const prefMaxCookie = 256

// prefCookieName: o nome do cookie da página para a conta (sem o nome da conta em claro).
func prefCookieName(page string, s panel.Session) string {
	account := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s", s.Source, s.Username)))
	return fmt.Sprintf("patchd_%s_%x", page, account[:8])
}

// prefFromCookie: as chaves ligadas guardadas no cookie. ok false: sem cookie, ou com valor
// fora da lista (então vale o padrão: tudo ligado). "none" é a seleção vazia.
func prefFromCookie(r *http.Request, name string, known func(string) bool) (keys []string, ok bool) {
	c, err := r.Cookie(name)
	if err != nil || len(c.Value) > prefMaxCookie || c.Value == "" {
		return nil, false
	}
	if c.Value == "none" {
		return []string{}, true
	}
	keys = strings.Split(c.Value, ",")
	for _, k := range keys {
		if !known(k) {
			return nil, false
		}
	}
	return keys, true
}

// setPrefCookie grava a seleção (vazia: "none") por 180 dias.
func (a *api) setPrefCookie(w http.ResponseWriter, r *http.Request, name string, enabled []string) {
	value := strings.Join(enabled, ",")
	if value == "" {
		value = "none"
	}
	// #nosec G124 -- preferência visual, não autenticação; Secure acompanha o TLS, com HttpOnly e SameSite estrito
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/painel/", MaxAge: 180 * 24 * 60 * 60,
		Expires: a.now().Add(180 * 24 * time.Hour), HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
}
