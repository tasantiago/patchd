package api_test

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

// versaoComMac publica uma versão com estes agentes (nome do arquivo → conteúdo).
func versaoComMac(t *testing.T, version string, agentes map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	vdir := filepath.Join(dir, version)
	_ = os.MkdirAll(vdir, 0o755)
	m := release.Manifest{SchemaVersion: release.ManifestSchemaVersion, Version: version, CreatedAt: time.Now().UTC().Truncate(time.Second)}
	for name, data := range agentes {
		p := strings.Split(strings.TrimSuffix(name, ".exe"), "-")
		_ = os.WriteFile(filepath.Join(vdir, name), []byte(data), 0o644)
		m.Files = append(m.Files, release.File{OS: p[2], Arch: p[3], Name: name, SHA256: release.HashBytes([]byte(data)), Size: int64(len(data))})
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	man, sig, err := release.Sign(priv, m)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(vdir, release.ManifestFile), man, 0o644)
	_ = os.WriteFile(filepath.Join(vdir, release.SignatureFile), sig, 0o644)
	if err := release.Dir(dir).Publish(version); err != nil {
		t.Fatal(err)
	}
	return dir
}

// dentroDoPkg: os scripts e os arquivos do instalador, descomprimidos.
func dentroDoPkg(t *testing.T, pkg []byte) string {
	t.Helper()
	if len(pkg) < 28 || string(pkg[:4]) != "xar!" {
		t.Fatalf("não é um .pkg: %q", pkg[:min(len(pkg), 80)])
	}
	n := 28 + int(binary.BigEndian.Uint64(pkg[8:]))
	z, err := zlib.NewReader(bytes.NewReader(pkg[28:n]))
	if err != nil {
		t.Fatal(err)
	}
	toc, _ := io.ReadAll(z)
	m := regexp.MustCompile(`<name>Scripts</name>.*?<length>(\d+)</length><offset>(\d+)</offset>`).FindSubmatch(toc)
	if m == nil {
		t.Fatalf("sem os scripts: %s", toc)
	}
	tam, _ := strconv.Atoi(string(m[1]))
	ini, _ := strconv.Atoi(string(m[2]))
	g, err := gzip.NewReader(bytes.NewReader(pkg[n+ini : n+ini+tam]))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(g)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// docs/macos.md: o token criado no painel já vem com o instalador para Mac: o agente dos dois processadores, a CA e o token dentro.
func TestInstaladorDoMac(t *testing.T) {
	mac := map[string]string{"patchd-agent-darwin-arm64": "corpo arm64", "patchd-agent-darwin-amd64": "corpo amd64", "patchd-agent-linux-amd64": "corpo linux"}
	par := parametrosFixos{api.RelayKey: "203.0.113.10:8443"}
	h, st, log := ambientePaginas(t, api.WithSettings(par), api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", mac)), "v0.90.0"), api.WithAgentCA([]byte(caDeTeste)))
	cria := func(h http.Handler) (pagina1, token string) {
		t.Helper()
		b := pagina(h, "POST", "/painel/configuracao/agente/token", sessaoAdmin, url.Values{"nota": {"Macs"}, "validade": {"24"}, "usos": {"5"}}).Body.String()
		return b, regexp.MustCompile(`patchd_enr_[A-Za-z0-9_-]+`).FindString(b)
	}
	b, token := cria(h)
	if !strings.Contains(b, `action="/painel/configuracao/agente/mac"><input type="hidden" name="token" value="`+token+`"><button`) || !strings.Contains(b, "sudo installer -pkg patchd-0.90.0.pkg -target /") {
		t.Errorf("a página do token não oferece o instalador: %s", b)
	}
	r := pagina(h, "POST", "/painel/configuracao/agente/mac", sessaoAdmin, url.Values{"token": {token}})
	if r.Code != http.StatusOK || r.Header().Get("Content-Disposition") != `attachment; filename="patchd-0.90.0.pkg"` || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("Content-Length") != strconv.Itoa(r.Body.Len()) {
		t.Fatalf("%d %v", r.Code, r.Header())
	}
	dentro := dentroDoPkg(t, r.Body.Bytes())
	for _, quer := range []string{"install -server 'https://patchd.exemplo:8443' -enroll-token-file \"$PWD/registro.token\" -ca-file \"$PWD/ca.crt\" -relay '203.0.113.10:8443' > \"$log\"", "./registro.token\x00" + token, "./ca.crt\x00" + caDeTeste, "./patchd-agent-darwin-arm64\x00corpo arm64", "./patchd-agent-darwin-amd64\x00corpo amd64"} {
		if !strings.Contains(dentro, quer) {
			t.Errorf("no pacote, faltou %q", quer)
		}
	}
	// O agente roda, e só o root lê o token (no cpio, o modo está 58 bytes antes do nome).
	for nome, modo := range map[string]string{"./postinstall": "100755", "./patchd-agent-darwin-arm64": "100755", "./patchd-agent-darwin-amd64": "100755", "./registro.token": "100600", "./ca.crt": "100600"} {
		if i := strings.Index(dentro, nome+"\x00"); i < 76 || dentro[i-58:i-52] != modo {
			t.Errorf("%s com o modo %q", nome, dentro[max(i-58, 0):max(i-52, 0)])
		}
	}
	if strings.Contains(dentro, "corpo linux") || strings.Contains(log.String(), token) {
		t.Error("levou o agente de outro sistema, ou o token foi para o log")
	}
	if ev, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "agente.instalador_mac"}); len(ev) != 1 || ev[0].Target != "patchd-0.90.0.pkg" || strings.Contains(ev[0].Detail, token) {
		t.Errorf("trilha: %+v", ev)
	}
	if strings.Contains(dentro, "-wait-enroll") {
		t.Error("o agente publicado não conhece a opção de esperar")
	}
	for _, ruim := range []string{"", "patchd_enr_curto", token + "'; rm x", "patchd_mac_" + token[11:]} {
		if r := pagina(h, "POST", "/painel/configuracao/agente/mac", sessaoAdmin, url.Values{"token": {ruim}}); r.Code != http.StatusSeeOther || !strings.Contains(local(r), "instalador-erro=o+token") {
			t.Errorf("token %q: %d %s", ruim, r.Code, local(r))
		}
	}
	if b := pagina(h, "GET", "/painel/configuracao?aba=agente&instalador-erro=o+token+%3Cb%3E", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Sem o instalador: o token &lt;b&gt;.") {
		t.Error("o motivo não aparece")
	}

	// O agente que sabe esperar o registro recebe a opção.
	espera := map[string]string{"patchd-agent-darwin-arm64": "corpo wait-enroll arm64", "patchd-agent-darwin-amd64": "corpo wait-enroll amd64"}
	h, _, _ = ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.91.0", espera)), "v0.91.0"))
	if strings.Contains(b, "se registra sozinho depois") {
		t.Error("o cartão promete o que o agente publicado não faz")
	}
	if b, token = cria(h); !strings.Contains(b, "confira no Inventário se o Mac apareceu") {
		t.Error("o cartão não diz que ele espera")
	}
	r = pagina(h, "POST", "/painel/configuracao/agente/mac", sessaoAdmin, url.Values{"token": {token}})
	if d := dentroDoPkg(t, r.Body.Bytes()); !strings.Contains(d, "registro.token\" -wait-enroll > ") {
		t.Error("sem a opção de esperar")
	}

	// Sem CA própria, o agente usa as do sistema; sem relé, não fala dele. E o que falta no servidor vira um motivo, e não um pacote quebrado.
	h, _, _ = ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0-rc1", mac)), "v0.90.0-rc1"))
	_, token = cria(h)
	r = pagina(h, "POST", "/painel/configuracao/agente/mac", sessaoAdmin, url.Values{"token": {token}})
	if d := dentroDoPkg(t, r.Body.Bytes()); strings.Contains(d, "ca.crt") || strings.Contains(d, "-relay") || !strings.Contains(r.Header().Get("Content-Disposition"), "patchd-0.90.0.pkg") {
		t.Error("sem CA e sem relé, o pacote fala deles")
	}
	delete(mac, "patchd-agent-darwin-arm64")
	for diz, opts := range map[string][]api.Option{
		"PATCHD_PUBLIC_URL":               {api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", mac)), "v0.90.0")},
		"para os dois processadores":      {api.WithPublicURL("https://patchd.exemplo"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", mac)), "v0.90.0")},
		"nenhuma versão do agente está p": {api.WithPublicURL("https://patchd.exemplo")},
	} {
		h, _, _ := ambientePaginas(t, opts...)
		b, token := cria(h)
		if !strings.Contains(b, "Sem instalador para o Mac: ") || !strings.Contains(b, diz) || strings.Contains(b, "/configuracao/agente/mac") {
			t.Errorf("%s: a página oferece o que não dá", diz)
		}
		if r := pagina(h, "POST", "/painel/configuracao/agente/mac", sessaoAdmin, url.Values{"token": {token}}); r.Code != http.StatusSeeOther {
			t.Errorf("%s: %d", diz, r.Code)
		}
	}
}
