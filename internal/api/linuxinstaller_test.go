package api_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

// abreDeb: os scripts e a pasta com os arquivos do pacote, pelo dpkg-deb de verdade.
func abreDeb(t *testing.T, pacote []byte) (instala, remove, pasta string) {
	t.Helper()
	bin, err := exec.LookPath("dpkg-deb")
	if err != nil {
		t.Skip("sem o dpkg-deb")
	}
	dir := t.TempDir()
	arq := filepath.Join(dir, "x.deb")
	if err := os.WriteFile(arq, pacote, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "-R", arq, filepath.Join(dir, "x")).CombinedOutput(); err != nil { // #nosec G204 -- só nos testes
		t.Fatalf("%v: %s", err, out)
	}
	le := func(nome string) string {
		b, err := os.ReadFile(filepath.Join(dir, "x", nome)) // #nosec G304 -- pasta do teste
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if p := le("DEBIAN/postinst"); p != "#!/bin/sh\nexec /usr/lib/patchd-instalador/instalar.sh\n" {
		t.Errorf("o que o apt chama: %q", p)
	}
	return le("usr/lib/patchd-instalador/instalar.sh"), le("DEBIAN/prerm"), filepath.Join(dir, "x", "usr", "lib", "patchd-instalador")
}

// docs/linux.md: o token criado no painel já vem com o .deb e o .rpm: o agente, a CA e o token dentro.
func TestInstaladorDoLinux(t *testing.T) {
	agentes := map[string]string{"patchd-agent-darwin-arm64": "corpo mac", "patchd-agent-linux-amd64": "corpo linux", "patchd-agent-linux-arm64": "corpo linux arm"}
	par := parametrosFixos{api.RelayKey: "203.0.113.10:8443"}
	h, st, log := ambientePaginas(t, api.WithSettings(par), api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", agentes)), "v0.90.0"), api.WithAgentCA([]byte(caDeTeste)))
	cria := func(h http.Handler, onde string) (corpo, token string) {
		t.Helper()
		b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Linux"}, "validade": {"24"}, "usos": {"5"}, "onde": {onde}}).Body.String()
		return b, regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	}
	b, token := cria(h, "interna")
	for _, quer := range []string{`action="/painel/configuracao/agente/linux"><input type="hidden" name="token" value="` + token + `"><input type="hidden" name="processador" value="amd64"><button`, "sudo apt install ./patchd-agente_0.90.0_amd64.deb",
		"sudo dnf install ./patchd-agente-0.90.0.x86_64.rpm", "ARM de 64 bits", "sudo ./patchd-agent-linux-amd64 install"} {
		if !strings.Contains(b, quer) {
			t.Errorf("a página do token não traz %q", quer)
		}
	}
	baixa := func(formato, processador, token, rele string) (*http.Response, []byte) {
		r := pagina(h, "POST", "/painel/configuracao/agente/linux", sessaoAdmin, url.Values{"token": {token}, "formato": {formato}, "processador": {processador}, "rele": {rele}})
		return r.Result(), r.Body.Bytes()
	}
	r, corpo := baixa("rpm", "arm64", token, "")
	if r.StatusCode != http.StatusOK || r.Header.Get("Content-Disposition") != `attachment; filename="patchd-agente-0.90.0.aarch64.rpm"` || !strings.HasPrefix(string(corpo), "\xed\xab\xee\xdb") {
		t.Errorf("o .rpm: %d %v", r.StatusCode, r.Header)
	}
	r, corpo = baixa("deb", "amd64", token, "")
	if r.StatusCode != http.StatusOK || r.Header.Get("Content-Disposition") != `attachment; filename="patchd-agente_0.90.0_amd64.deb"` || r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Content-Length") != strconv.Itoa(len(corpo)) {
		t.Fatalf("o .deb: %d %v", r.StatusCode, r.Header)
	}
	if strings.Contains(log.String(), token) {
		t.Error("o token foi para o log")
	}
	if ev, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "agente.instalador_linux"}); len(ev) != 2 || strings.Contains(ev[0].Detail+ev[0].Target, token) {
		t.Errorf("trilha: %+v", ev)
	}
	for nome, x := range map[string][3]string{"token inventado": {"deb", "amd64", "x"}, "processador": {"deb", "386", token}, "formato": {"msi", "amd64", token}} {
		if r, _ := baixa(x[0], x[1], x[2], ""); r.StatusCode != http.StatusSeeOther || !strings.Contains(r.Header.Get("Location"), "instalador-erro") {
			t.Errorf("%s: %d %v", nome, r.StatusCode, r.Header)
		}
	}
	instala, remove, pasta := abreDeb(t, corpo)
	for _, quer := range []string{"./patchd-agent install -server 'https://patchd.exemplo:8443' -enroll-token-file \"$PWD/registro.token\" -ca-file /etc/patchd/ca.crt\n", "cp ca.crt /etc/patchd/ca.crt"} {
		if !strings.Contains(instala, quer) {
			t.Errorf("no script, faltou %q: %s", quer, instala)
		}
	}
	if !strings.Contains(remove, "/usr/local/sbin/patchd-agent service uninstall") {
		t.Errorf("%s", remove)
	}
	for nome, quer := range map[string]string{"patchd-agent": "corpo linux", "registro.token": token, "ca.crt": caDeTeste} {
		if g, err := os.ReadFile(filepath.Join(pasta, nome)); err != nil || string(g) != quer { // #nosec G304 -- pasta do teste
			t.Errorf("%s: %q %v", nome, g, err)
		}
	}
	if fi, err := os.Stat(filepath.Join(pasta, "registro.token")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("o token: %v %v", fi, err)
	}
	// O token que vale pelo relé leva o endereço dele.
	if b, token = cria(h, "ambos"); !strings.Contains(b, `name="rele" value="1"`) {
		t.Error("o token do relé não diz que é do relé")
	}
	_, corpo = baixa("deb", "amd64", token, "1")
	if instala, _, _ := abreDeb(t, corpo); !strings.Contains(instala, "-relay '203.0.113.10:8443'") {
		t.Errorf("sem o relé: %s", instala)
	}
	// Quem só lê, ou atende, não baixa; sem o agente publicado, a página diz por quê, e o comando continua lá.
	if r := pagina(h, "POST", "/painel/configuracao/agente/linux", sessaoTeste, url.Values{"token": {token}}); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	h, _, _ = ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-darwin-arm64": "x"})), "v0.90.0"))
	if b, _ := cria(h, "interna"); !strings.Contains(b, "a versão publicada não tem o agente do Linux") || strings.Contains(b, "agente/linux") {
		t.Error("sem o agente do Linux")
	}
}

// Os scripts, rodados de verdade com um agente de mentira.
func TestScriptsDoInstaladorDoLinux(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil || runtime.GOOS == "windows" { // o sh do Git no Windows não entende os caminhos dele
		t.Skip("só onde há o sh e os caminhos do Linux")
	}
	instala, remove := api.LinuxInstallScripts("https://patchd.exemplo:8443", "", true)
	dir := t.TempDir()
	raiz := filepath.Join(dir, "raiz")
	troca := strings.NewReplacer("/usr/lib/patchd-instalador", filepath.Join(raiz, "instalador"), "/etc/patchd", filepath.Join(raiz, "etc"), "/var/log/", raiz+"/", "/usr/local/sbin/patchd-agent", filepath.Join(raiz, "patchd-agent"))
	poe := func(nome, texto string, modo os.FileMode) {
		t.Helper()
		p := filepath.Join(raiz, nome)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(texto), modo); err != nil {
			t.Fatal(err)
		}
	}
	roda := func(script string, args ...string) (string, error) {
		out, err := exec.Command(sh, append([]string{"-c", troca.Replace(script), "script"}, args...)...).CombinedOutput() // #nosec G204 -- só nos testes
		return string(out), err
	}
	existe := func(nome string) bool { _, err := os.Stat(filepath.Join(raiz, nome)); return err == nil }
	poe("instalador/registro.token", "t", 0o600)
	poe("instalador/ca.crt", "ca", 0o644)
	poe("instalador/patchd-agent", "#!/bin/sh\necho \"não alcancei o servidor\" >&2\nexit 4\n", 0o755)
	out, err := roda(instala, "configure", "")
	if err == nil || !strings.Contains(out, "não alcancei o servidor") || !strings.Contains(out, "não foi registrado") || !strings.Contains(out, "instalar.sh") || !existe("instalador/registro.token") {
		t.Errorf("sem o servidor, o motivo aparece e o token fica: %v %q", err, out)
	}
	poe("instalador/patchd-agent", "#!/bin/sh\necho \"$@\" > "+raiz+"/pedido\n", 0o755)
	if out, err := roda(instala, "configure", ""); err != nil || out != "" || existe("instalador/registro.token") || !existe("etc/ca.crt") {
		t.Errorf("registrado, o token sai: %v %q", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(raiz, "pedido")); !strings.Contains(string(b), "install -server https://patchd.exemplo:8443 -enroll-token-file "+raiz) { // #nosec G304 -- pasta do teste
		t.Errorf("%q", b)
	}
	_ = os.Remove(filepath.Join(raiz, "pedido"))
	if out, err := roda(instala, "configure", ""); err != nil || out != "" || existe("pedido") {
		t.Errorf("o pacote já usado não registra de novo: %v %q", err, out)
	}
	poe("patchd-agent", "#!/bin/sh\necho \"$@\" > "+raiz+"/saida\n", 0o755)
	for _, troca := range []string{"upgrade", "1"} {
		if out, err := roda(remove, troca); err != nil || out != "" || existe("saida") {
			t.Errorf("na troca de versão (%s), o agente fica: %v %q", troca, err, out)
		}
	}
	for _, sai := range []string{"remove", "0"} {
		_ = os.Remove(filepath.Join(raiz, "saida"))
		if out, err := roda(remove, sai); err != nil || !existe("saida") {
			t.Errorf("%s: %v %q", sai, err, out)
		}
	}
	_ = os.Remove(filepath.Join(raiz, "patchd-agent"))
	if out, err := roda(remove, "remove"); err != nil || out != "" {
		t.Errorf("sem o agente, o pacote sai do mesmo jeito: %v %q", err, out)
	}
}
