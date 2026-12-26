package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// tentaRegistrar faz o pedido de registro de um computador e devolve o código HTTP.
func tentaRegistrar(t *testing.T, h http.Handler, tok, nome, instalacao string) int {
	t.Helper()
	corpo, _ := json.Marshal(protocol.EnrollRequest{AgentVersion: "v0.90.0",
		Evidence: protocol.IdentityEvidence{InstallID: instalacao, Hostname: nome, OSFamily: "windows"}})
	return envia(h, "POST", "/api/v1/enroll", tok, corpo).Code
}

// criaToken guarda um token e devolve o valor e o ID.
func criaToken(t *testing.T, st *store.Memory, nota string, vence time.Time, usos int) (string, int64) {
	t.Helper()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	id, err := st.CreateEnrollmentToken(context.Background(), hash, nota, vence, usos)
	if err != nil {
		t.Fatal(err)
	}
	return tok, id
}

func faltando(b string, trechos ...string) []string {
	var out []string
	for _, tr := range trechos {
		if !strings.Contains(b, tr) {
			out = append(out, tr)
		}
	}
	return out
}

// O instalador que ficou na GPO com o token vencido: o painel diz quem não entrou e por quê; o administrador renova, e o mesmo instalador registra.
func TestRegistroRecusadoERenovado(t *testing.T) {
	h, st, log := ambientePaginas(t)
	const aba = "/painel/configuracao?aba=agente"
	tok, id := criaToken(t, st, "GPO dos laboratórios", time.Now().Add(-time.Hour), 50)

	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); strings.Contains(b, `id="recusados"`) {
		t.Error("sem recusa, não há cartão")
	}
	for i := range 10 {
		if rc := tentaRegistrar(t, h, tok, "LAB-0"+strconv.Itoa(i), "guid-lab-"+strconv.Itoa(i)); rc != http.StatusUnauthorized {
			t.Fatalf("token vencido: %d", rc)
		}
	}
	if rc := tentaRegistrar(t, h, tok, "LAB-09", "guid-lab-9"); rc != http.StatusUnauthorized { // de novo, 5 minutos depois
		t.Fatal(rc)
	}
	if strings.Contains(log.String(), tok) || !strings.Contains(log.String(), "hostname=LAB-09") {
		t.Error("o log diz qual computador, e nunca o token")
	}

	b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if f := faltando(b, `id="recusados"`, "<h3>Token 1 · GPO dos laboratórios", "venceu em ", "<b>10 computadores</b>: LAB-09, LAB-08", " e mais 2.", "Renove o token, sem trocar o instalador",
		`action="/painel/configuracao/agente/token/1/renovar"`, `<option value="720" selected>30 dias</option>`, `<option value="0">Sem vencimento</option>`,
		`name="mais" min="0" max="10000" value="50"`, "<td><b>LAB-00</b></td><td>Windows</td><td><code>192.0.2.1</code></td><td>token vencido</td><td>v0.90.0</td>", `<td class="num">2</td>`); len(f) > 0 {
		t.Errorf("faltou %q em\n%s", f, b)
	}
	if strings.Contains(b, tok) {
		t.Error("o token na página")
	}
	// A página inicial de quem administra aponta para lá; a de quem só consulta, não.
	if b := pagina(h, "GET", "/painel/", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Computadores que não conseguem se registrar") || !strings.Contains(b, `href="/painel/configuracao?aba=agente#recusados"`) {
		t.Error("o sinal na página inicial")
	}
	if b := pagina(h, "GET", "/painel/", sessaoTeste, nil).Body.String(); strings.Contains(b, "não conseguem se registrar") {
		t.Error("o sinal para quem não abre a página")
	}

	// Renovar: quem não administra não pode, e o que está fora da lista não entra.
	renova := func(cookie string, id int64, validade, mais string) (int, string) {
		r := pagina(h, "POST", "/painel/configuracao/agente/token/"+strconv.FormatInt(id, 10)+"/renovar", cookie, url.Values{"validade": {validade}, "mais": {mais}})
		return r.Code, local(r)
	}
	if rc, _ := renova(sessaoTeste, id, "720", "0"); rc != http.StatusForbidden {
		t.Errorf("leitura renova: %d", rc)
	}
	for _, c := range [][3]string{{"5", "1", "validade"}, {"x", "1", "validade"}, {"720", "-1", "quantidade"}, {"720", "", "quantidade"}, {"720", "10001", "quantidade"}} {
		if rc, l := renova(sessaoAdmin, id, c[0], c[1]); rc != http.StatusSeeOther || l != aba+"&renovar-erro="+c[2] {
			t.Errorf("%v: %d %s", c, rc, l)
		}
	}
	if _, l := renova(sessaoAdmin, 77, "720", "1"); l != aba+"&renovar-erro=token" {
		t.Errorf("inexistente: %s", l)
	}
	for _, q := range []string{"validade", "quantidade", "token", "inventado"} {
		if b := pagina(h, "GET", aba+"&renovar-erro="+q, sessaoAdmin, nil).Body.String(); !strings.Contains(b, `class="aviso erro"`) {
			t.Errorf("o recado de %s", q)
		}
	}
	if rc := tentaRegistrar(t, h, tok, "LAB-09", "guid-lab-9"); rc != http.StatusUnauthorized {
		t.Fatalf("nada disso renovou: %d", rc)
	}
	if rc, l := renova(sessaoAdmin, id, "720", "2"); rc != http.StatusSeeOther || l != aba+"&renovado=1" {
		t.Fatalf("renovar: %d %s", rc, l)
	}
	b = pagina(h, "GET", aba+"&renovado=1", sessaoAdmin, nil).Body.String()
	if f := faltando(b, "Token 1 renovado, com o mesmo valor", `<span class="estado em_dia">valendo</span>`, "entra sozinho em até 5 minutos, se estiver ligado", `<td class="num">0 de 2</td><td>válido</td>`); len(f) > 0 {
		t.Errorf("depois de renovar, faltou %q em\n%s", f, b)
	}

	// O mesmo instalador agora registra, e quem entra sai da lista. O limite novo vale.
	for _, i := range []string{"9", "8"} {
		if rc := tentaRegistrar(t, h, tok, "LAB-0"+i, "guid-lab-"+i); rc != http.StatusCreated {
			t.Fatalf("o token renovado: %d", rc)
		}
	}
	if rc := tentaRegistrar(t, h, tok, "LAB-07", "guid-lab-7"); rc != http.StatusUnauthorized {
		t.Fatalf("o terceiro de dois: %d", rc)
	}
	b = pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if f := faltando(b, "já registrou os 2 computadores que podia", "<b>8 computadores</b>: LAB-07", "<td>token esgotado</td>", `name="mais" min="0" max="10000" value="8"`); len(f) > 0 || strings.Contains(b, "<td><b>LAB-09</b></td>") {
		t.Errorf("esgotado: faltou %q em\n%s", f, b)
	}
	eventos, err := st.AuditEvents(context.Background(), store.AuditFilter{Actions: []string{"token.renovar"}, Limit: 10})
	if err != nil || len(eventos) != 1 || eventos[0].Target != "token 1" || !strings.HasPrefix(eventos[0].Detail, "mais 2 computador(es), validade: ") || eventos[0].Username != "thyago" {
		t.Errorf("auditoria: %+v %v", eventos, err)
	}

	// Revogado, o token não volta, e a página não oferece.
	if l := local(pagina(h, "POST", "/painel/configuracao/agente/token/1/revogar", sessaoAdmin, url.Values{})); l != aba+"&revogado=1" {
		t.Fatal(l)
	}
	if _, l := renova(sessaoAdmin, id, "720", "0"); l != aba+"&renovar-erro=token" {
		t.Errorf("revogado: %s", l)
	}
	b = pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if f := faltando(b, "revogado em ", "Um token revogado não volta"); len(f) > 0 || strings.Contains(b, "/token/1/renovar") {
		t.Errorf("revogado: faltou %q em\n%s", f, b)
	}

	// Limpar a lista.
	if r := pagina(h, "POST", "/painel/configuracao/agente/recusados/limpar", sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura limpa: %d", r.Code)
	}
	if l := local(pagina(h, "POST", "/painel/configuracao/agente/recusados/limpar", sessaoAdmin, url.Values{})); l != aba+"&recusados=limpa" {
		t.Errorf("limpar: %s", l)
	}
	if b := pagina(h, "GET", aba+"&recusados=limpa", sessaoAdmin, nil).Body.String(); strings.Contains(b, `id="recusados"`) || !strings.Contains(b, "Lista limpa.") {
		t.Error("a lista limpa")
	}
}

// O token que o servidor não conhece, o nome que tenta virar página e quem veio pelo relé.
func TestRegistroRecusadoOutrosMotivos(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	const aba = "/painel/configuracao?aba=agente"
	if rc := tentaRegistrar(t, h, identity.EnrollmentPrefix+"inventado", `<script>alert(1)</script>`, "guid-a"); rc != http.StatusUnauthorized {
		t.Fatal(rc)
	}
	um, _ := criaToken(t, st, "", time.Now().Add(-time.Hour), 1)
	pelo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r.WithContext(api.ViaRelay(r.Context()))) })
	if rc := tentaRegistrar(t, pelo, um, "NOTE-01", "guid-b"); rc != http.StatusUnauthorized {
		t.Fatal(rc)
	}
	if rc := tentaRegistrar(t, h, "sem o formato de um token", "NOTE-02", "guid-c"); rc != http.StatusUnauthorized {
		t.Fatal(rc)
	}
	b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if f := faltando(b, "<h3>Um token que este servidor não conhece", "&lt;script&gt;alert(1)&lt;/script&gt;", "Crie um token aqui, baixe o instalador",
		"<h3>Token 1 <", "<td><b>NOTE-01</b></td><td>Windows</td><td><code>pelo relé</code></td><td>token vencido</td>"); len(f) > 0 || strings.Contains(b, "<script>alert(1)") || strings.Contains(b, "NOTE-02") {
		t.Errorf("faltou %q em\n%s", f, b)
	}
	// O de um computador só, renovado, serve a quantos se disser, por qualquer prazo da lista, dos dois lados.
	if l := local(pagina(h, "POST", "/painel/configuracao/agente/token/1/renovar", sessaoAdmin, url.Values{"validade": {"720"}, "mais": {"2"}})); l != aba+"&renovado=1" {
		t.Errorf("renovar: %s", l)
	}
	if toks, _ := st.EnrollmentTokens(ctx); len(toks) != 1 || toks[0].MaxUses != 2 || time.Until(toks[0].ExpiresAt) < 719*time.Hour {
		t.Errorf("o token: %+v", toks)
	}
	for i, porta := range []http.Handler{pelo, h} {
		if rc := tentaRegistrar(t, porta, um, "NOTE-01", "guid-"+strconv.Itoa(i)); rc != http.StatusCreated {
			t.Errorf("depois de renovar: %d", rc)
		}
	}
}

// Quem manda recusas sem parar enche só o log: a lista guarda até um tanto por endereço.
func TestRegistroRecusadoTemLimitePorEndereco(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	tok, _ := criaToken(t, st, "", time.Now().Add(-time.Hour), 1)
	for range 1100 {
		if rc := tentaRegistrar(t, h, tok, "LAB-01", "guid-lab-1"); rc != http.StatusUnauthorized {
			t.Fatal(rc)
		}
	}
	l, err := st.RefusedEnrollments(context.Background())
	if err != nil || len(l) != 1 || l[0].Tries != 1000 {
		t.Errorf("%+v %v", l, err)
	}
}
