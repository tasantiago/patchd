package api_test

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// docs/instalar-no-windows.md: o token criado no painel já vem com o .exe: o agente publicado, com o servidor, a CA e o token no fim.
func TestInstaladorDoWindows(t *testing.T) {
	agentes := map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo", "patchd-agent-windows-arm64.exe": "MZ corpo arm"}
	par := parametrosFixos{api.RelayKey: "203.0.113.10:8443"}
	h, st, log := ambientePaginas(t, api.WithSettings(par), api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", agentes)), "v0.90.0"), api.WithAgentCA([]byte(caDeTeste)))
	cria := func(h http.Handler, onde string) (cartao, token string) {
		t.Helper()
		b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Windows"}, "validade": {"24"}, "usos": {"5"}, "onde": {onde}}).Body.String()
		_, cartao, _ = strings.Cut(b, `id="windows"`)
		cartao, _, _ = strings.Cut(cartao, `id="linux"`)
		return cartao, regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	}
	c, token := cria(h, "interna")
	for _, quer := range []string{`action="/painel/configuracao/agente/windows"><input type="hidden" name="token" value="` + token + `"><button type="submit" name="processador" value="amd64">Baixar o instalador (.exe)</button>`,
		`value="arm64" class="sec">Para computadores com processador ARM</button>`, `patchd-agente-0.90.0.exe /quiet`, "<details><summary>Pelo PowerShell, com os arquivos separados</summary>", `.\patchd-agent-windows-amd64.exe install`} {
		if !strings.Contains(c, quer) {
			t.Errorf("faltou %q em %s", quer, c)
		}
	}
	baixa := func(sessao, processador, token, rele string) (*http.Response, []byte) {
		r := pagina(h, "POST", "/painel/configuracao/agente/windows", sessao, url.Values{"token": {token}, "processador": {processador}, "rele": {rele}})
		return r.Result(), r.Body.Bytes()
	}
	abre := func(corpo []byte) (winpkg.Setup, string) {
		t.Helper()
		s, n, err := winpkg.Read(bytes.NewReader(corpo), int64(len(corpo)))
		if err != nil || s == nil {
			t.Fatalf("o instalador não se lê: %v", err)
		}
		return *s, string(corpo[:n])
	}
	r, corpo := baixa(sessaoAdmin, "amd64", token, "")
	if r.StatusCode != http.StatusOK || r.Header.Get("Content-Disposition") != `attachment; filename="patchd-agente-0.90.0.exe"` || r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Content-Length") != strconv.Itoa(len(corpo)) {
		t.Fatalf("%d %v", r.StatusCode, r.Header)
	}
	if s, agente := abre(corpo); agente != "MZ corpo" || s != (winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: token, CA: caDeTeste}) {
		t.Errorf("%q %+v", agente, s)
	}
	r, corpo = baixa(sessaoAdmin, "arm64", token, "")
	if _, agente := abre(corpo); agente != "MZ corpo arm" || r.Header.Get("Content-Disposition") != `attachment; filename="patchd-agente-0.90.0-arm64.exe"` {
		t.Errorf("ARM: %q %v", agente, r.Header)
	}
	if strings.Contains(log.String(), token) {
		t.Error("o token foi para o log")
	}
	if ev, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "agente.instalador_windows"}); len(ev) != 2 || strings.Contains(ev[0].Detail+ev[0].Target, token) {
		t.Errorf("trilha: %+v", ev)
	}
	for nome, x := range map[string][2]string{"token inventado": {"amd64", "x"}, "processador": {"386", token}, "sem processador": {"", token}} {
		if r, _ := baixa(sessaoAdmin, x[0], x[1], ""); r.StatusCode != http.StatusSeeOther || !strings.Contains(r.Header.Get("Location"), "instalador-erro") {
			t.Errorf("%s: %d %v", nome, r.StatusCode, r.Header)
		}
	}
	if r, _ := baixa(sessaoTeste, "amd64", token, ""); r.StatusCode != http.StatusForbidden {
		t.Errorf("leitura: %d", r.StatusCode)
	}
	// O token que vale pelo relé leva o endereço dele.
	if c, token = cria(h, "ambos"); !strings.Contains(c, `name="rele" value="1"`) {
		t.Error("o token do relé não diz que é do relé")
	}
	_, corpo = baixa(sessaoAdmin, "amd64", token, "1")
	if s, _ := abre(corpo); s.Relay != "203.0.113.10:8443" {
		t.Errorf("sem o relé: %+v", s)
	}
	// Sem o agente do Windows, a página diz por quê, e o comando fica à vista.
	h, _, _ = ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-darwin-arm64": "x"})), "v0.90.0"))
	if c, _ := cria(h, "interna"); !strings.Contains(c, "a versão publicada não tem o agente do Windows") || strings.Contains(c, "agente/windows") || !strings.Contains(c, "<details open>") {
		t.Errorf("sem o agente do Windows: %s", c)
	}
}
