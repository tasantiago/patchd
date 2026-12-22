package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/store"
)

var reDemais = regexp.MustCompile(`Códigos errados demais`)

// deUmaVez manda n pedidos ao mesmo tempo e conta as respostas por código.
func deUmaVez(n int, pede func(i int) int) map[int]int {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		conta = map[int]int{}
		vai   = make(chan struct{})
	)
	for i := range n {
		wg.Go(func() {
			<-vai
			c := pede(i)
			mu.Lock()
			conta[c]++
			mu.Unlock()
		})
	}
	close(vai)
	wg.Wait()
	return conta
}

// O limite de tentativas vale também para uma rajada: conferir antes e anotar só depois deixaria
// passar tantas senhas quantas coubessem no meio.
func TestLoginRajadaNaoFuraOLimite(t *testing.T) {
	h, _, _ := ambientePainel(t)
	conta := deUmaVez(40, func(i int) int {
		return entra(h, "thyago", fmt.Sprintf("senha errada numero %d", i), "198.51.100.7").Code
	})
	if conta[http.StatusUnauthorized] != 5 || conta[http.StatusTooManyRequests] != 35 {
		t.Errorf("um usuário, um IP: %v; quero 5 conferidas e 35 recusadas", conta)
	}
	// Uma senha por usuário (o outro jeito de adivinhar): o IP tem o limite dele.
	conta = deUmaVez(60, func(i int) int {
		return entra(h, fmt.Sprintf("pessoa%d", i), "Verao2026!Verao2026", "198.51.100.8").Code
	})
	if conta[http.StatusUnauthorized] != 20 || conta[http.StatusTooManyRequests] != 40 {
		t.Errorf("muitos usuários, um IP: %v; quero 20 conferidas e 40 recusadas", conta)
	}
	// Num IPv6, cada computador tem uma rede inteira de endereços (/64): contam como um só.
	conta = map[int]int{}
	for i := range 8 {
		conta[entra(h, "thyago", "senha errada e longa", fmt.Sprintf("[2001:db8:1:2::%x]", i+1)).Code]++
	}
	if conta[http.StatusUnauthorized] != 5 {
		t.Errorf("endereços da mesma rede IPv6: %v; quero 5 conferidas", conta)
	}
}

func TestLoginCertoDepoisDeRajadaDeAcertos(t *testing.T) {
	// Quem acerta não gasta o limite do IP: uma sala inteira atrás do mesmo endereço entra.
	h, _, _ := ambientePainel(t)
	for range 25 {
		if w := entra(h, "thyago", senhaAdmin, "198.51.100.9"); w.Code != http.StatusSeeOther {
			t.Fatalf("%d", w.Code)
		}
	}
}

func TestSegundoFatorRajadaNaoFuraOLimite(t *testing.T) {
	l := novoLoginFator(t, api.FactorAdmins, true)
	w := entra(l.h, "thyago", senhaAdmin, "198.51.100.1")
	segredo := segredoDe(t, w)
	if w = l.codigo(acha(t, reBilhete, w), l.agora(segredo, 0), "198.51.100.1"); sessaoDe(w) == nil {
		t.Fatalf("cadastro: %d", w.Code)
	}
	bilhete := acha(t, reBilhete, entra(l.h, "thyago", senhaAdmin, "198.51.100.2"))
	certo := l.agora(segredo, 1)
	var conferidas atomic.Int64
	deUmaVez(200, func(i int) int {
		c := fmt.Sprintf("%06d", i)
		if c == certo || c == l.agora(segredo, 0) || c == l.agora(segredo, -1) {
			c = "999999"
		}
		w := l.manda("/painel/entrar/codigo", "198.51.100.2", nil, url.Values{"bilhete": {bilhete}, "codigo": {c}})
		if !reDemais.Match(w.Body.Bytes()) {
			conferidas.Add(1)
		}
		return w.Code
	})
	if n := conferidas.Load(); n != 5 {
		t.Errorf("%d códigos conferidos numa rajada; quero 5", n)
	}
	if w := l.codigo(bilhete, certo, "198.51.100.2"); sessaoDe(w) != nil {
		t.Error("o código certo entrou depois da trava")
	}
}

// Sem senha nenhuma, dá para mandar recusas o quanto se queira: elas não podem encher o banco.
func TestRecusasNaoEnchemAAuditoria(t *testing.T) {
	h, st, _ := ambientePainel(t)
	for i := range 300 {
		entra(h, fmt.Sprintf("pessoa%d", i), "senha errada e longa", "198.51.100.20")
	}
	ev, err := st.AuditEvents(t.Context(), store.AuditFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	n, aviso := 0, 0
	for _, e := range ev {
		if e.Remote == "198.51.100.20" {
			n++
			if strings.Contains(e.Detail, "ficam só no log") {
				aviso++
			}
		}
	}
	if ataque, _ := st.AuditEvents(t.Context(), store.AuditFilter{Action: "login.ataque"}); len(ataque) != 1 || ataque[0].Target != "198.51.100.20" {
		t.Errorf("o ataque vira um evento só: %+v", ataque)
	}
	n-- // o do ataque não conta no limite
	if n != 40 || aviso != 1 {
		t.Errorf("%d linhas na auditoria, %d com o aviso; quero 40 e 1", n, aviso)
	}
	// Outro endereço continua com o próprio rastro.
	entra(h, "thyago", "senha errada e longa", "198.51.100.21")
	if ev, _ = st.AuditEvents(t.Context(), store.AuditFilter{Limit: 1}); len(ev) != 1 || ev[0].Remote != "198.51.100.21" {
		t.Errorf("o outro endereço ficou sem rastro: %+v", ev)
	}
}
