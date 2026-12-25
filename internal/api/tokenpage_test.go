package api_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

// O instalador que não foi baixado na hora: pela página do token, quantas vezes precisar, sem o servidor guardar o valor dele.
func TestBaixarOInstaladorDeNovo(t *testing.T) {
	agentes := map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json", "patchd-agent-linux-amd64": "ELF corpo", "patchd-agent-darwin-amd64": "corpo intel", "patchd-agent-darwin-arm64": "corpo apple"}
	h, st, log := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", agentes)), "v0.90.0"))
	ctx := t.Context()
	cria := func(nota, usos string) string {
		b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {nota}, "validade": {"24"}, "usos": {usos}}).Body.String()
		return regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	}
	original := cria("GPO <A>", "2")
	const pag = "/painel/configuracao/agente/token/1"
	if b := pagina(h, "GET", "/painel/configuracao?aba=agente", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `<a href="`+pag+`">GPO &lt;A&gt;</a>`) {
		t.Error("a lista leva à página do token")
	}
	r := pagina(h, "GET", pag, sessaoAdmin, nil)
	b := r.Body.String()
	for _, s := range []string{"Token de registro 1: GPO &lt;A&gt;", "0 de 2 usos", "<b>válido</b>", `action="/painel/configuracao/agente/windows"><input type="hidden" name="token" value="id:1">`, `action="/painel/configuracao/agente/mac"><input type="hidden" name="token" value="id:1">`, `action="/painel/configuracao/agente/linux"><input type="hidden" name="token" value="id:1">`} {
		if r.Code != http.StatusOK || !strings.Contains(b, s) {
			t.Errorf("%d: falta %q em\n%s", r.Code, s, b)
		}
	}
	if strings.Contains(b, "patchd_enr_") {
		t.Error("a página não mostra token nenhum")
	}
	baixa := func(sessao, ref string) (int, string, []byte) {
		r := pagina(h, "POST", "/painel/configuracao/agente/windows", sessao, url.Values{"token": {ref}, "processador": {"amd64"}})
		return r.Code, r.Header().Get("Location"), r.Body.Bytes()
	}
	tokens := map[string]bool{original: true}
	for i := range 2 {
		cod, _, corpo := baixa(sessaoAdmin, "id:1")
		if cod != http.StatusOK {
			t.Fatalf("download: %d", cod)
		}
		s, _ := dentroDoMsi(t, corpo)
		if tokens[s.Token] || !strings.HasPrefix(s.Token, identity.EnrollmentPrefix) {
			t.Errorf("cada download leva um segredo próprio: %q", s.Token)
		}
		tokens[s.Token] = true
		_, cred := identity.NewSecret(identity.CredentialPrefix)
		if _, err := st.Enroll(ctx, identity.Hash(s.Token), identity.NewMachine{ID: "novo-" + string(rune('a'+i)), CredentialHash: cred}); err != nil {
			t.Errorf("o instalador baixado registra: %v", err)
		}
		if strings.Contains(log.String(), s.Token) {
			t.Error("o segredo foi para o log")
		}
	}
	for _, x := range [][2]string{{"/painel/configuracao/agente/mac", ""}, {"/painel/configuracao/agente/linux", "deb"}} {
		if r := pagina(h, "POST", x[0], sessaoAdmin, url.Values{"token": {"id:1"}, "processador": {"amd64"}, "formato": {x[1]}}); r.Code != http.StatusSeeOther {
			t.Errorf("%s com o token já esgotado: %d", x[0], r.Code)
		}
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "agente.instalador_windows"})
	if len(ev) != 2 || ev[0].Detail != "com o token 1 dentro" {
		t.Errorf("trilha: %+v", ev)
	}
	// Esgotado: a página pede a renovação, e o download não sai.
	if b := pagina(h, "GET", pag, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "<b>esgotado</b>") || !strings.Contains(b, `action="`+pag+`/renovar"`) || strings.Contains(b, "id:1") {
		t.Errorf("esgotado:\n%s", b)
	}
	if cod, para, _ := baixa(sessaoAdmin, "id:1"); cod != http.StatusSeeOther || !strings.Contains(para, url.QueryEscape("o token 1 está esgotado: renove-o antes de baixar")) {
		t.Errorf("esgotado: %d %s", cod, para)
	}
	if _, err := st.RenewEnrollmentToken(ctx, 1, time.Now().Add(time.Hour), 5); err != nil {
		t.Fatal(err)
	}
	for _, x := range [][2]string{{"/painel/configuracao/agente/mac", ""}, {"/painel/configuracao/agente/linux", "deb"}} {
		if r := pagina(h, "POST", x[0], sessaoAdmin, url.Values{"token": {"id:1"}, "processador": {"amd64"}, "formato": {x[1]}}); r.Code != http.StatusOK || r.Header().Get("Content-Disposition") == "" {
			t.Errorf("%s: %d", x[0], r.Code)
		}
	}
	// Revogado: não volta.
	if _, err := st.RevokeEnrollmentToken(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if b := pagina(h, "GET", pag, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Este token foi revogado e não volta") || strings.Contains(b, "/renovar\"") {
		t.Errorf("revogado:\n%s", b)
	}
	for _, ref := range []string{"id:1", "id:99", "id:x", "id:", "id:-1"} {
		if cod, para, _ := baixa(sessaoAdmin, ref); cod != http.StatusSeeOther || !strings.Contains(para, "instalador-erro=") {
			t.Errorf("%s: %d %s", ref, cod, para)
		}
	}
	// Só o administrador.
	if cod, _, _ := baixa(sessaoTeste, "id:1"); cod != http.StatusForbidden {
		t.Errorf("leitura baixa: %d", cod)
	}
	if r := pagina(h, "GET", pag, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura abre: %d", r.Code)
	}
	for _, u := range []string{"/painel/configuracao/agente/token/99", "/painel/configuracao/agente/token/x"} {
		if r := pagina(h, "GET", u, sessaoAdmin, nil); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", u, r.Code)
		}
	}
}
