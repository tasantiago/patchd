package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

// comArquivos manda um formulário com arquivos (nome do arquivo: conteúdo, no campo "dominio").
func comArquivos(t *testing.T, h http.Handler, sessao, caminho string, f url.Values, arquivos map[string][]byte) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for k, vs := range f {
		for _, v := range vs {
			_ = m.WriteField(k, v)
		}
	}
	for nome, d := range arquivos {
		w, err := m.CreateFormFile("dominio", nome)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(d)
	}
	_ = m.Close()
	r := httptest.NewRequest("POST", caminho, &b)
	r.Header.Set("Content-Type", m.FormDataContentType())
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessao})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Um pen drive para vários: só fichas autorizadas, da mesma imagem e com série, cada uma com o token e a senha dela.
func TestPenDriveParaVarios(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC()
	h, st, log := ambientePaginas(t, api.WithClock(func() time.Time { return agora }), api.WithPublicURL("https://patchd.exemplo:8443"),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"})), "v0.90.0"))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, h}
	const pagina = "/painel/provisionamento/pendrive"
	n.tem("sem ninguém", n.ver(sessaoN1, pagina), "Nenhum computador pode ser formatado agora")
	img := imagemWindows()
	img.Set("dominio", "exemplo.local")
	img.Set("conta", "suporte")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	for i := range 4 { // a 4 fica sem autorização; a 3, sem a série
		f := url.Values{"tombo": {fmt.Sprint(41200 + i)}, "serie": {fmt.Sprintf("ABC120%d", i)}, "nome": {fmt.Sprintf("PC-04120%d", i)}}
		if i == 2 {
			f.Del("serie")
		}
		p := n.fichaPronta(f)
		if i < 3 {
			if c, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {fmt.Sprint(41200 + i)}, "prazo": {"3"}, "ciente": {"sim"}}); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
				t.Fatalf("autorizar %d: %d %s", i, c, loc)
			}
		}
	}
	n.tem("o atalho", n.ver(sessaoN1, "/painel/provisionamento"), "Um pen drive para vários")
	b := n.ver(sessaoN1, pagina)
	n.tem("a página", b, `value="1" aria-label="Levar PC-041200" checked`, `value="2"`, "/machine PC-041200 ", "/machine PC-041201 ", "Ficaram de fora, por não terem o número de série na ficha", "PC-041202")
	if strings.Contains(b, "PC-041203") || strings.Contains(b, `aria-label="Levar PC-041202"`) {
		t.Error("a página oferece quem não pode")
	}
	if c := comArquivos(t, h, sessaoTeste, pagina, url.Values{"imagem": {"1"}, "ficha": {"1", "2"}}, nil).Code; c != http.StatusForbidden {
		t.Errorf("a leitura baixa: %d", c)
	}
	um, dois := arquivoDoDjoin("PC-041200", "exemplo.local"), arquivoDoDjoin("PC-041201", "exemplo.local")
	for nome, c := range map[string]struct {
		f        url.Values
		arquivos map[string][]byte
		diz      string
	}{
		"nenhuma":             {url.Values{"imagem": {"1"}}, nil, "Marque os computadores"},
		"sem autorização":     {url.Values{"imagem": {"1"}, "ficha": {"1", "4"}}, nil, "não está mais autorizada"},
		"outra imagem":        {url.Values{"imagem": {"9"}, "ficha": {"1"}}, nil, "uma imagem só"},
		"sem a série":         {url.Values{"imagem": {"1"}, "ficha": {"1", "3"}}, nil, "sem o número de série"},
		"apagar sem o número": {url.Values{"imagem": {"1"}, "ficha": {"1", "2"}, "disco": {"apagar"}, "quantos": {"3"}}, nil, "são 2"},
		"domínio de outro":    {url.Values{"imagem": {"1"}, "ficha": {"1"}}, map[string][]byte{"b.txt": dois}, "não é o que o djoin grava para um dos computadores marcados"},
	} {
		r := comArquivos(t, h, sessaoN1, pagina, c.f, c.arquivos)
		if r.Code != http.StatusUnprocessableEntity || !strings.Contains(r.Body.String(), c.diz) {
			t.Errorf("%s: %d sem %q", nome, r.Code, c.diz)
		}
	}
	if l, _ := st.EnrollmentTokens(ctx); len(l) != 0 {
		t.Errorf("uma recusa criou token: %+v", l)
	}
	r := comArquivos(t, h, sessaoN1, pagina, url.Values{"imagem": {"1"}, "ficha": {"1", "2"}, "disco": {"apagar"}, "quantos": {"2"}}, map[string][]byte{"b.txt": dois, "a.txt": um})
	if r.Code != http.StatusOK || r.Header().Get("Content-Disposition") != `attachment; filename="pendrive-2-computadores.zip"` || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("baixar: %d %v %.800s", r.Code, r.Header(), r.Body)
	}
	z := dentroDoZip(t, r.Body.Bytes())
	var tokens, senhas []string
	for i, dom := range map[int][]byte{1: um, 2: dois} {
		dir := fmt.Sprintf("patchd/fichas/%d/", i)
		s, _ := dentroDoMsi(t, []byte(z[dir+"patchd/patchd-agente.msi"]))
		_, senha, _ := strings.Cut(z[dir+"patchd/LEIA-ME.txt"], "Senha: ")
		senha, _, _ = strings.Cut(senha, "\r")
		if s.Token == "" || len(senha) < 12 || !strings.Contains(z[dir+"autounattend.xml"], senha) || z[dir+"patchd/dominio.txt"] != string(dom) || strings.Contains(log.String(), s.Token) || strings.Contains(log.String(), senha) {
			t.Errorf("a ficha %d no pacote", i)
		}
		tokens, senhas = append(tokens, s.Token), append(senhas, senha)
	}
	if tokens[0] == tokens[1] || senhas[0] == senhas[1] {
		t.Error("os dois têm o mesmo token ou a mesma senha")
	}
	if x := z["autounattend.xml"]; !strings.Contains(x, "<WillWipeDisk>true") || strings.Contains(x, "PC-0412") {
		t.Error("a resposta comum")
	}
	trilha, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.pendrive"})
	if len(trilha) != 2 || !strings.Contains(trilha[0].Detail, "num pen drive para 2 · apaga o primeiro disco · entra no domínio exemplo.local") {
		t.Errorf("auditoria: %+v", trilha)
	}
	// Cada token leva à ficha dele.
	pc := n.registraToken(tokens[0], "a1b2c3d4-0000-4000-8000-00000000000a", uuidA, "WIN-A")
	l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{})
	voltou := 0
	for _, o := range l {
		if o.NewMachineID == pc && o.State == provision.Installed {
			voltou++
		}
	}
	if voltou != 1 {
		t.Errorf("quem voltou: %d", voltou)
	}
}

// registraToken registra um computador com o token de um pen drive e devolve o ID dele.
func (n navegador) registraToken(token, instalacao, uuid, nome string) string {
	n.t.Helper()
	b, _ := json.Marshal(protocol.EnrollRequest{AgentVersion: "v1", Evidence: protocol.IdentityEvidence{OSFamily: "windows", InstallID: instalacao, HardwareUUID: uuid, Hostname: nome}})
	r := envia(n.h, "POST", "/api/v1/enroll", token, b)
	var out protocol.EnrollResponse
	if _ = json.Unmarshal(r.Body.Bytes(), &out); out.MachineID == "" {
		n.t.Fatalf("registro: %d %s", r.Code, r.Body)
	}
	return out.MachineID
}

// No Linux, a senha não aparece em claro na resposta de ninguém, e cada computador leva o próprio pacote do agente.
func TestPenDriveParaVariosNoLinux(t *testing.T) {
	h, _, _ := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-linux-amd64": "ELF wait-enroll"})), "v0.90.0"))
	n := navegador{t, h}
	for _, instalador := range []string{"ubuntu", "kickstart", "debian"} {
		img := url.Values{"nome": {"Linux " + instalador}, "sistema": {"linux"}, "instalador": {instalador}, "produto": {produtoDe[instalador]}, "arquitetura": {"amd64"}, "em-uso": {"sim"}, "conta": {"suporte"}, "idioma": {"pt-BR"}, "teclado": {"0416:00010416"}}
		if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
			t.Fatalf("imagem: %d %s", c, b)
		}
	}
	// As três imagens ganham duas fichas cada uma, na ordem em que foram gravadas.
	for i := range 6 {
		tombo := fmt.Sprint(41300 + i)
		_, loc, b := n.manda(sessaoAdmin, "/painel/provisionamento", url.Values{"tombo": {tombo}, "serie": {"LNX" + tombo}, "nome": {"PC-0" + tombo}, "imagem": {fmt.Sprint(i/2 + 1)}})
		p, _, _ := strings.Cut(loc, "?")
		if p == "" {
			t.Fatalf("ficha: %s", b)
		}
		n.autoriza(sessaoAdmin, p, url.Values{"confirma": {tombo}, "prazo": {"3"}, "ciente": {"sim"}})
	}
	n.tem("as imagens", n.ver(sessaoAdmin, "/painel/provisionamento/pendrive?imagem=2"), "<b>Linux ubuntu</b><small class=\"muted\">revisão 1 · 2 computadores", "<b>Linux kickstart</b>", "<b>Linux debian</b>", `aria-current="page"`)
	for img := 1; img <= 3; img++ {
		a, b := fmt.Sprint(2*img-1), fmt.Sprint(2*img)
		if r := comArquivos(t, h, sessaoAdmin, "/painel/provisionamento/pendrive", url.Values{"imagem": {fmt.Sprint(img)}, "ficha": {a}}, map[string][]byte{"x.txt": arquivoDoDjoin("PC-041300", "exemplo.local")}); !strings.Contains(r.Body.String(), "não diz o domínio") {
			t.Errorf("domínio no Linux: %d", r.Code)
		}
		r := comArquivos(t, h, sessaoAdmin, "/painel/provisionamento/pendrive", url.Values{"imagem": {fmt.Sprint(img)}, "ficha": {a, b}, "disco": {"apagar"}, "quantos": {"2"}}, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("imagem %d: %d", img, r.Code)
		}
		z := dentroDoZip(t, r.Body.Bytes())
		for _, f := range []string{a, b} {
			dir := "patchd/fichas/" + f + "/"
			_, senha, _ := strings.Cut(z[dir+"patchd/LEIA-ME.txt"], "Senha: ")
			senha, _, _ = strings.Cut(senha, "\r")
			for nome, d := range z {
				if len(senha) < 12 || strings.Contains(d, senha) && !strings.HasSuffix(nome, dir+"patchd/LEIA-ME.txt") {
					t.Errorf("a senha da ficha %s em %s", f, nome)
				}
			}
			if len(z[dir+"patchd/agente.deb"])+len(z[dir+"patchd/agente.rpm"]) == 0 || !strings.HasPrefix(z[dir+"patchd/nome"], "PC-0413") {
				t.Errorf("a pasta da ficha %s", f)
			}
		}
	}
}
