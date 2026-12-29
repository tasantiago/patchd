package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/msi/msitest"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// dentroDoMsi: os dados do registro e o agente que o instalador leva.
func dentroDoMsi(t *testing.T, corpo []byte) (s winpkg.Setup, agente string) {
	t.Helper()
	p, err := msitest.Open(corpo)
	if err != nil {
		t.Fatalf("o instalador não se lê: %v", err)
	}
	_, l, err := msitest.Cabinet(p.Streams["patchd.cab"])
	if err == nil {
		err = json.Unmarshal(l["dados"], &s)
	}
	if err != nil {
		t.Fatalf("o gabinete do instalador: %v", err)
	}
	return s, string(l["agente"])
}

// docs/instalar-no-windows.md: o token criado no painel já vem com o .msi: o agente publicado, com o servidor, a CA e o token ao lado.
func TestInstaladorDoWindows(t *testing.T) {
	const sabe = " patchd-registro.json" // o agente que lê o que o .msi deixa
	agentes := map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo" + sabe, "patchd-agent-windows-arm64.exe": "MZ corpo arm" + sabe}
	par := parametrosFixos{api.RelayKey: "203.0.113.10:8443"}
	h, st, log := ambientePaginas(t, api.WithSettings(par), api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", agentes)), "v0.90.0"), api.WithAgentCA([]byte(caDeTeste)))
	cria := func(h http.Handler) (cartao, token string) {
		t.Helper()
		b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Windows"}, "validade": {"24"}, "usos": {"5"}}).Body.String()
		_, cartao, _ = strings.Cut(b, `id="windows"`)
		cartao, _, _ = strings.Cut(cartao, `id="linux"`)
		return cartao, regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	}
	c, token := cria(h)
	for _, quer := range []string{`action="/painel/configuracao/agente/windows"><input type="hidden" name="token" value="` + token + `"><button type="submit" name="processador" value="amd64">Baixar o instalador (.msi)</button>`,
		`value="arm64" class="sec">Para computadores com processador ARM</button>`, `msiexec /i patchd-agente-0.90.0.msi /qn`, `if exist &#34;%ProgramData%\patchd\credential.json&#34; if exist &#34;%ProgramFiles%\patchd\patchd-agent.exe&#34; sc query patchd-agent &gt;nul 2&gt;&amp;1 &amp;&amp; exit /b 0
msiexec /i &#34;\\servidor\pasta\patchd-agente-0.90.0.msi&#34; /qn`, "<details><summary>Pelo PowerShell, com os arquivos separados</summary>", `.\patchd-agent-windows-amd64.exe install`} {
		if !strings.Contains(c, quer) {
			t.Errorf("faltou %q em %s", quer, c)
		}
	}
	baixa := func(sessao, processador, token string) (*http.Response, []byte) {
		r := pagina(h, "POST", "/painel/configuracao/agente/windows", sessao, url.Values{"token": {token}, "processador": {processador}})
		return r.Result(), r.Body.Bytes()
	}
	abre := func(corpo []byte) (winpkg.Setup, string) { t.Helper(); return dentroDoMsi(t, corpo) }
	r, corpo := baixa(sessaoAdmin, "amd64", token)
	if r.StatusCode != http.StatusOK || r.Header.Get("Content-Disposition") != `attachment; filename="patchd-agente-0.90.0.msi"` || r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Content-Length") != strconv.Itoa(len(corpo)) {
		t.Fatalf("%d %v", r.StatusCode, r.Header)
	}
	if s, agente := abre(corpo); agente != "MZ corpo"+sabe || s != (winpkg.Setup{Server: "https://patchd.exemplo:8443", Token: token, CA: caDeTeste, Relay: "203.0.113.10:8443"}) {
		t.Errorf("%q %+v", agente, s)
	}
	r, corpo = baixa(sessaoAdmin, "arm64", token)
	if _, agente := abre(corpo); agente != "MZ corpo arm"+sabe || r.Header.Get("Content-Disposition") != `attachment; filename="patchd-agente-0.90.0-arm64.msi"` {
		t.Errorf("ARM: %q %v", agente, r.Header)
	}
	if strings.Contains(log.String(), token) {
		t.Error("o token foi para o log")
	}
	if ev, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "agente.instalador_windows"}); len(ev) != 2 || strings.Contains(ev[0].Detail+ev[0].Target, token) {
		t.Errorf("trilha: %+v", ev)
	}
	for nome, x := range map[string][2]string{"token inventado": {"amd64", "x"}, "processador": {"386", token}, "sem processador": {"", token}} {
		if r, _ := baixa(sessaoAdmin, x[0], x[1]); r.StatusCode != http.StatusSeeOther || !strings.Contains(r.Header.Get("Location"), "instalador-erro") {
			t.Errorf("%s: %d %v", nome, r.StatusCode, r.Header)
		}
	}
	if r, _ := baixa(sessaoTeste, "amd64", token); r.StatusCode != http.StatusForbidden {
		t.Errorf("leitura: %d", r.StatusCode)
	}
	// Sem o agente do Windows, ou com um anterior ao .msi, a página diz por quê, e o comando fica à vista.
	for porque, publicados := range map[string]map[string]string{
		"a versão publicada não tem o agente do Windows":                                    {"patchd-agent-darwin-arm64": "x"},
		"o agente publicado (v0.90.0) é anterior a este instalador. Publique a versão nova": {"patchd-agent-windows-amd64.exe": "MZ antigo"},
	} {
		h, _, _ = ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", publicados)), "v0.90.0"))
		if c, _ := cria(h); !strings.Contains(c, porque) || strings.Contains(c, "agente/windows") || !strings.Contains(c, "<details open>") {
			t.Errorf("queria %q: %s", porque, c)
		}
	}
}
