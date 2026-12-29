package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

func dentroDoZip(t *testing.T, corpo []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(corpo), int64(len(corpo)))
	if err != nil {
		t.Fatalf("o pacote não se lê: %v", err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return out
}

// O pen drive da ficha: só com a formatação autorizada, com um token que é dela, que cai com a autorização e que faz a ficha reconhecer o computador.
func TestPenDriveDaFicha(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC()
	agentes := map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"}
	h, st, log := ambientePaginas(t, api.WithClock(func() time.Time { return agora }), api.WithPublicURL("https://patchd.exemplo:8443"), api.WithTimezone("America/Porto_Velho"),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", agentes)), "v0.90.0"), api.WithAgentCA([]byte(caDeTeste)))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	img := imagemWindows()
	img.Set("conta", "suporte")
	img.Set("kms", "sim")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	p := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	baixa := func(sessao string, f url.Values) (int, string, []byte, http.Header) {
		t.Helper()
		r := pagina(h, "POST", p+"/pendrive", sessao, f)
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc, r.Body.Bytes(), r.Header()
	}
	if c, loc, _, _ := baixa(sessaoN1, url.Values{}); c != http.StatusSeeOther || !strings.Contains(loc, "depois de a formatação ser autorizada") {
		t.Errorf("sem autorização: %d %s", c, loc)
	}
	if strings.Contains(n.ver(sessaoN1, p), `id="pendrive"`) {
		t.Error("o quadro aparece antes da autorização")
	}
	autoriza := func() {
		t.Helper()
		if c, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}}); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
			t.Fatalf("autorizar: %d %s", c, loc)
		}
	}
	autoriza()
	n.tem("autorizada", n.ver(sessaoN1, p), `id="pendrive"`, "ABC1200", "O técnico escolhe na tela", "Apagar o disco interno inteiro")
	if strings.Contains(n.ver(sessaoN1, p), "O fuso não vai junto") {
		t.Error("com o fuso definido, o aviso sobra")
	}
	if strings.Contains(n.ver(sessaoTeste, p), `id="pendrive"`) {
		t.Error("a leitura vê o pen drive")
	}
	if c, _, _, _ := baixa(sessaoTeste, url.Values{}); c != http.StatusForbidden {
		t.Errorf("a leitura baixa: %d", c)
	}
	// Apagar sem perguntar pede a confirmação escrita.
	for _, conf := range []string{"", "41201"} {
		if c, loc, _, _ := baixa(sessaoN1, url.Values{"disco": {"apagar"}, "confirma": {conf}}); c != http.StatusSeeOther || !strings.Contains(loc, "escreva o tombo") {
			t.Errorf("apagar com %q: %d %s", conf, c, loc)
		}
	}
	if l, _ := st.EnrollmentTokens(ctx); len(l) != 0 {
		t.Errorf("uma recusa criou token: %+v", l)
	}
	c, _, corpo, cab := baixa(sessaoN1, url.Values{"disco": {"escolher"}})
	if c != http.StatusOK || cab.Get("Cache-Control") != "no-store" || cab.Get("Content-Disposition") != `attachment; filename="pendrive-pc-041200-ficha-1.zip"` {
		t.Fatalf("baixar: %d %v", c, cab)
	}
	f := dentroDoZip(t, corpo)
	s, agente := dentroDoMsi(t, []byte(f["patchd/patchd-agente.msi"]))
	if agente != agentes["patchd-agent-windows-amd64.exe"] || s.Server != "https://patchd.exemplo:8443" || s.CA != caDeTeste || !strings.HasPrefix(s.Token, identity.EnrollmentPrefix) {
		t.Errorf("o instalador do agente: %+v", s)
	}
	x := f["autounattend.xml"]
	n.tem("resposta", x, "<ComputerName>PC-041200</ComputerName>", "<Value>Windows 11 Pro</Value>", "W269N-WFGWX", "<Name>suporte</Name>", "confere.cmd")
	if strings.Contains(x, "WillWipeDisk") {
		t.Error("apagaria o disco sem que ninguém pedisse")
	}
	_, senha, _ := strings.Cut(f["patchd/LEIA-ME.txt"], "Senha: ")
	senha, _, _ = strings.Cut(senha, "\r")
	if len(senha) < 12 || strings.Contains(log.String(), senha) || strings.Contains(log.String(), s.Token) {
		t.Error("a senha não veio, ou a senha ou o token foram para o log")
	}
	// Baixar de novo invalida o anterior; o apagar vai no arquivo só quando pedido.
	c, _, corpo, _ = baixa(sessaoN1, url.Values{"disco": {"apagar"}, "confirma": {"41200"}})
	if c != http.StatusOK {
		t.Fatalf("apagar: %d", c)
	}
	f = dentroDoZip(t, corpo)
	s2, _ := dentroDoMsi(t, []byte(f["patchd/patchd-agente.msi"]))
	if !strings.Contains(f["autounattend.xml"], "<WillWipeDisk>true") || s2.Token == s.Token {
		t.Error("o segundo pacote é igual ao primeiro")
	}
	trilha, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.pendrive"})
	if len(trilha) != 2 || trilha[0].Username != "ana.souza" || !strings.Contains(trilha[0].Detail+trilha[1].Detail, "apaga o primeiro disco") || strings.Contains(trilha[0].Detail, s2.Token) {
		t.Errorf("auditoria: %+v", trilha)
	}

	registra := func(tok, instalacao, uuid, serie, nome string) (int, pcDeTeste) {
		t.Helper()
		b, _ := json.Marshal(protocol.EnrollRequest{AgentVersion: "v1", Evidence: protocol.IdentityEvidence{OSFamily: "windows", InstallID: instalacao, HardwareUUID: uuid, Serial: serie, Hostname: nome}})
		r := envia(h, "POST", "/api/v1/enroll", tok, b)
		var out protocol.EnrollResponse
		_ = json.Unmarshal(r.Body.Bytes(), &out)
		return r.Code, pcDeTeste{out.MachineID, out.Credential}
	}
	if c, _ := registra(s.Token, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "X", "A"); c != http.StatusUnauthorized && c != http.StatusForbidden {
		t.Errorf("o token do pacote anterior ainda registra: %d", c)
	}
	// Na lista geral ele não entra; a página dele é a da ficha, e ninguém o renova por fora.
	b := n.ver(sessaoAdmin, "/painel/configuracao?aba=agente")
	n.tem("tokens", b, "tokens de pen drives")
	if strings.Contains(b, "ficha 1 de provisionamento · PC-041200</a>") {
		t.Error("o token da ficha está na lista")
	}
	if r := pagina(h, "GET", "/painel/configuracao/agente/token/2", sessaoAdmin, nil); r.Code != http.StatusSeeOther || r.Header().Get("Location") != p {
		t.Errorf("a página do token: %d %s", r.Code, r.Header().Get("Location"))
	}
	if r := pagina(h, "POST", "/painel/configuracao/agente/instalador/windows", sessaoAdmin, url.Values{"token": {"id:2"}, "arquitetura": {"amd64"}}); r.Code == http.StatusOK {
		t.Error("o token da ficha saiu por outro instalador")
	}

	// Desfazer a autorização derruba o pen drive.
	if c, loc, _ := n.manda(sessaoAdmin, p+"/desautorizar", url.Values{"nota": {"o equipamento mudou"}}); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
		t.Fatalf("desfazer: %d %s", c, loc)
	}
	if c, _ := registra(s2.Token, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "X", "A"); c != http.StatusUnauthorized && c != http.StatusForbidden {
		t.Errorf("o token vale sem autorização: %d", c)
	}

	// O computador que volta com o token é o da ficha, mesmo com outro nome e sem dizer a série.
	autoriza()
	_, _, corpo, _ = baixa(sessaoN1, url.Values{})
	s, _ = dentroDoMsi(t, []byte(dentroDoZip(t, corpo)["patchd/patchd-agente.msi"]))
	agora = agora.Add(5 * time.Minute)
	c, pc := registra(s.Token, "a1b2c3d4-0000-4000-8000-000000000002", uuidB, "", "WIN-ABCDEF")
	if c != http.StatusCreated && c != http.StatusOK {
		t.Fatalf("registro com o pen drive: %d", c)
	}
	l, err := st.ProvisionOrders(ctx, store.ProvisionFilter{})
	if err != nil || len(l) != 1 || l[0].State != provision.Installed || l[0].NewMachineID != pc.id {
		t.Errorf("a ficha não reconheceu quem veio com o token dela: %v %+v", err, l)
	}
	if c, loc, _, _ := baixa(sessaoN1, url.Values{}); c != http.StatusSeeOther || !strings.Contains(loc, "autorizada") {
		t.Errorf("baixar depois de instalado: %d %s", c, loc)
	}
	// A instalação refeita com o mesmo pen drive: a ficha segue com o registro novo, e o relatório sai dele.
	relogioAnda()
	c, de2 := registra(s.Token, "a1b2c3d4-0000-4000-8000-000000000005", uuidB, "", "WIN-REFEITA")
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{}); c != http.StatusCreated && c != http.StatusOK || l[0].State != provision.Installed || l[0].NewMachineID != de2.id || de2.id == pc.id {
		t.Errorf("a instalação refeita: %d %+v", c, l)
	}
	n.tem("a história", n.ver(sessaoAdmin, p), "a instalação foi refeita")
	// O mesmo pen drive num segundo computador: o primeiro continua falando, e não toma a ficha de volta a cada inventário.
	n.inventario(pc, "Windows 11 Pro", "PRIMEIRO", "")
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{}); l[0].NewMachineID != de2.id {
		t.Error("o registro de antes tomou a ficha de volta")
	}
	// Quem já estava na rede e só tem a mesma série não troca a ficha que já voltou.
	n.inventario(n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000006", uuidC, "ABC1200", "OUTRO"), "Windows 11 Pro", "OUTRO", "ABC1200")
	if l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{}); l[0].NewMachineID != de2.id {
		t.Error("um registro sem o pen drive tomou a ficha")
	}
	// Entregue, o pen drive esquecido na gaveta não registra mais ninguém.
	if _, loc, _ := n.manda(sessaoAdmin, p+"/entregar", url.Values{"recebeu": {"Rui Lima"}, "ciente": {"sim"}, "mesmo-assim": {"sim"}}); !strings.Contains(loc, "feito") {
		t.Fatalf("entregar: %s", loc)
	}
	if c, _ := registra(s.Token, "a1b2c3d4-0000-4000-8000-000000000009", uuidC, "Z9", "B"); c != http.StatusUnauthorized && c != http.StatusForbidden {
		t.Errorf("o token vale depois da entrega: %d", c)
	}
}

// Quando não dá para gerar, a ficha diz por quê, e nenhum token sobra.
func TestPenDriveQueNaoDaParaGerar(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC()
	for nome, c := range map[string]struct {
		opts   []api.Option
		imagem func(url.Values)
		ficha  func(url.Values)
		pagina string // o que a ficha mostra
		recusa string // o que o POST responde; vazio: sai
	}{
		"sem versão publicada": {opts: []api.Option{api.WithPublicURL("https://patchd.exemplo")}, pagina: "Não dá para gerar agora", recusa: "vers"},
		"sem série não apaga": {opts: []api.Option{api.WithPublicURL("https://patchd.exemplo"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ patchd-registro.json"})), "v0.90.0")},
			ficha: func(f url.Values) { f.Del("serie") }, pagina: "não tem como conferir o computador", recusa: "sem o número de série"},
		"imagem que o patchd não monta": {opts: []api.Option{api.WithPublicURL("https://patchd.exemplo")}, imagem: func(f url.Values) { f.Set("instalador", "outro") }, recusa: "deste tipo de imagem"},
	} {
		t.Run(nome, func(t *testing.T) {
			h, st, _ := ambientePaginas(t, append(c.opts, api.WithClock(func() time.Time { return agora }))...)
			n := navegador{t, h}
			img := imagemWindows()
			if c.imagem != nil {
				c.imagem(img)
			}
			if code, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); code != http.StatusSeeOther {
				t.Fatalf("imagem: %d %s", code, b)
			}
			f := url.Values{"tombo": {"77001"}, "serie": {"NOVO77001"}, "nome": {"PC-077001"}}
			if c.ficha != nil {
				c.ficha(f)
			}
			p := n.fichaPronta(f)
			if code, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"77001"}, "prazo": {"3"}, "ciente": {"sim"}}); code != http.StatusSeeOther || !strings.Contains(loc, "feito") {
				t.Fatalf("autorizar: %d %s", code, loc)
			}
			b := n.ver(sessaoAdmin, p)
			if c.pagina == "" {
				if strings.Contains(b, `id="pendrive"`) {
					t.Error("oferece um pen drive que não sabe fazer")
				}
			} else {
				n.tem("ficha", b, c.pagina)
			}
			code, loc, _ := n.manda(sessaoAdmin, p+"/pendrive", url.Values{"disco": {"apagar"}, "confirma": {"77001"}})
			if code != http.StatusSeeOther || !strings.Contains(loc, c.recusa) {
				t.Errorf("%d %s", code, loc)
			}
			if l, _ := st.EnrollmentTokens(ctx); len(l) != 0 {
				t.Errorf("sobrou token: %+v", l)
			}
		})
	}
}

// O pen drive do Linux: a mesma ficha, com a resposta e o pacote do agente de cada família.
func TestPenDriveDoLinux(t *testing.T) {
	agentes := map[string]string{"patchd-agent-linux-amd64": "ELF wait-enroll", "patchd-agent-linux-arm64": "ELF arm wait-enroll"}
	for instalador, c := range map[string]struct{ arquivo, pacote, rotulo string }{
		"ubuntu": {"user-data", "patchd/agente.deb", "CIDATA"}, "kickstart": {"ks.cfg", "patchd/agente.rpm", "OEMDRV"}, "debian": {"preseed.cfg", "patchd/agente.deb", "FAT32"},
	} {
		t.Run(instalador, func(t *testing.T) {
			h, st, log := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", agentes)), "v0.90.0"), api.WithAgentCA([]byte(caDeTeste)))
			parqueDeProvisionamento(t, st)
			n := navegador{t, h}
			img := url.Values{"nome": {"Linux padrão"}, "sistema": {"linux"}, "instalador": {instalador}, "produto": {produtoDe[instalador]}, "arquitetura": {"amd64"}, "em-uso": {"sim"}, "conta": {"Suporte.TI"}, "idioma": {"pt-BR"}, "teclado": {"0409:00020409"}}
			if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusUnprocessableEntity || !strings.Contains(b, "letras minúsculas") {
				t.Errorf("conta do Windows no Linux: %d", c)
			}
			img.Set("conta", "suporte")
			if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
				t.Fatalf("imagem: %d %s", c, b)
			}
			p := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
			n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
			n.tem("ficha", n.ver(sessaoAdmin, p), `id="pendrive"`, c.rotulo)
			r := pagina(h, "POST", p+"/pendrive", sessaoAdmin, url.Values{"disco": {"apagar"}, "confirma": {"41200"}})
			if r.Code != http.StatusOK {
				t.Fatalf("baixar: %d %s", r.Code, r.Header().Get("Location"))
			}
			f := dentroDoZip(t, r.Body.Bytes())
			n.tem(c.arquivo, f[c.arquivo], "PC-041200", "suporte", "$6$", "um-disco", "pt_BR", "Etc/UTC") // sem o fuso, o Fedora e o RHEL param para perguntar
			n.tem("teclado", f[c.arquivo], "intl")
			if len(f[c.pacote]) == 0 || !strings.Contains(f["patchd/confere.sh"], "CERTA='ABC1200'") {
				t.Errorf("os arquivos: %d bytes de agente", len(f[c.pacote]))
			}
			_, senha, _ := strings.Cut(f["patchd/LEIA-ME.txt"], "Senha: ")
			senha, _, _ = strings.Cut(senha, "\r")
			if len(senha) < 12 || strings.Contains(f[c.arquivo], senha) || strings.Contains(log.String(), senha) {
				t.Error("a senha não veio, ou está em claro na resposta ou no log")
			}
			if l, _ := st.EnrollmentTokens(context.Background()); len(l) != 1 || l[0].Order != 1 {
				t.Errorf("token: %+v", l)
			}
		})
	}
}

func arquivoDoDjoin(computador, dominio string) []byte {
	em16 := func(s string) (b []byte) {
		for _, u := range utf16.Encode([]rune(s)) {
			b = append(b, byte(u), byte(u>>8))
		}
		return append(b, 0, 0)
	}
	raw := append(append(bytes.Repeat([]byte{1}, 200), em16(dominio)...), em16(computador)...)
	return append([]byte{0xff, 0xfe}, em16(base64.StdEncoding.EncodeToString(raw))...)
}

// O domínio: a imagem diz qual, a ficha dá o comando, e o arquivo do djoin só entra no pacote do computador dele.
func TestPenDriveNoDominio(t *testing.T) {
	ctx := context.Background()
	h, st, log := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"})), "v0.90.0"))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	img := imagemWindows()
	for _, c := range [][3]string{{"exemplo", "", "por extenso"}, {"", "OU=X", "diga o domínio"}, {"exemplo.local", "Sala 1", "como no Active Directory"}} {
		img.Set("dominio", c[0])
		img.Set("ou", c[1])
		if code, loc, b := n.manda(sessaoAdmin, "/painel/imagens", img); code == http.StatusSeeOther && !strings.Contains(loc, c[2]) || code != http.StatusSeeOther && !strings.Contains(b, c[2]) {
			t.Errorf("%v: %d %s %s", c, code, loc, b)
		}
	}
	img.Set("dominio", "Exemplo.local")
	img.Set("ou", "OU=Sala 1,DC=exemplo,DC=local")
	if c, loc, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
		t.Fatalf("imagem: %d %s %s", c, loc, b)
	}
	p := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	if c, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}}); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
		t.Fatalf("autorizar: %d %s", c, loc)
	}
	n.tem("a ficha", n.ver(sessaoN1, p), "djoin /provision /domain exemplo.local /machine PC-041200 /machineou &#34;OU=Sala 1,DC=exemplo,DC=local&#34; /reuse /savefile PC-041200.txt", `enctype="multipart/form-data"`, `type="file"`)
	baixa := func(arquivo []byte) (int, string, []byte) {
		t.Helper()
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		_ = m.WriteField("disco", "escolher")
		if arquivo != nil {
			f, err := m.CreateFormFile("dominio", "PC-041200.txt")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.Write(arquivo)
		}
		_ = m.Close()
		r := httptest.NewRequest("POST", p+"/pendrive", &b)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoN1})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		loc, _ := url.QueryUnescape(w.Header().Get("Location"))
		return w.Code, loc, w.Body.Bytes()
	}
	for nome, c := range map[string]struct {
		arquivo []byte
		diz     string
	}{"outro computador": {arquivoDoDjoin("PC-041201", "exemplo.local"), "de outro computador"}, "outro domínio": {arquivoDoDjoin("PC-041200", "outro.local"), "de outro domínio"}, "outra coisa": {[]byte("oi"), "não é o que o djoin grava"}} {
		if code, loc, _ := baixa(c.arquivo); code != http.StatusSeeOther || !strings.Contains(loc, c.diz) {
			t.Errorf("%s: %d %s", nome, code, loc)
		}
	}
	if code, _, _ := baixa(bytes.Repeat([]byte("A"), 1<<20)); code != http.StatusBadRequest {
		t.Errorf("grande demais: %d", code)
	}
	if l, _ := st.EnrollmentTokens(ctx); len(l) != 0 {
		t.Errorf("uma recusa criou token: %+v", l)
	}
	code, _, corpo := baixa(nil)
	if code != http.StatusOK || dentroDoZip(t, corpo)["patchd/dominio.txt"] != "" {
		t.Errorf("sem o arquivo: %d", code)
	}
	bom := arquivoDoDjoin("PC-041200", "exemplo.local")
	code, _, corpo = baixa(bom)
	if code != http.StatusOK {
		t.Fatalf("com o arquivo: %d", code)
	}
	if f := dentroDoZip(t, corpo); f["patchd/dominio.txt"] != string(bom) || !strings.Contains(f["patchd/agente.cmd"], "djoin.exe /requestodj") {
		t.Error("o arquivo não foi no pacote")
	}
	trilha, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.pendrive"})
	if len(trilha) != 2 || !strings.Contains(trilha[0].Detail+trilha[1].Detail, "entra no domínio exemplo.local") {
		t.Errorf("auditoria: %+v", trilha)
	}
	if strings.Contains(log.String(), base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 30))) {
		t.Error("o arquivo do domínio foi para o log")
	}
	// No Linux o pen drive não entra em domínio: a tela esconde os campos do Windows, e o que ficou escrito neles não é gravado.
	deb := imagemWindows()
	deb.Set("nome", "Debian da casa")
	deb.Set("sistema", "linux")
	deb.Set("instalador", string(provision.KindDebian))
	deb.Set("dominio", "exemplo.local")
	deb.Set("kms", "sim")
	deb.Set("sistema", "windows")
	if code, loc, b := n.manda(sessaoAdmin, "/painel/imagens", deb); !strings.Contains(loc, "feito=gravada") {
		t.Errorf("Linux com domínio: %d %s %s", code, loc, b)
	}
	l, err := st.ProvisionImages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range l {
		if i.Name == "Debian da casa" && (i.OS != provision.Linux || i.Answer.Domain != "" || i.Answer.KMS) {
			t.Errorf("Debian gravado com o que é do Windows: %+v", i)
		}
	}
}

// A imagem da casa: um .wim no lugar do da Microsoft. O instalador a acha pelo número, e as instruções dizem como pôr o arquivo no pen drive.
func TestPenDriveComAImagemDaCasa(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo:8443"), api.WithAgentCA([]byte(caDeTeste)),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"})), "v0.90.0"))
	n := navegador{t, h}
	img := imagemWindows()
	img.Set("conta", "suporte")
	img.Set("midia", "propria")
	img.Set("origem", `\\servidor.exemplo.local\imagens\casa.wim`)
	for _, x := range []string{"0", "100", "um", "-1"} {
		img.Set("indice", x)
		if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusUnprocessableEntity || !strings.Contains(b, "de 1 a 99") || !strings.Contains(b, `name="midia" value="propria" checked`) {
			t.Errorf("número %q: %d", x, c)
		}
	}
	img.Set("indice", "")
	if c, loc, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatal(c, loc, b)
	}
	if l, _ := st.ProvisionImages(t.Context()); len(l) != 1 || !l[0].Answer.Own || l[0].Answer.Index != 1 {
		t.Fatalf("gravada: %+v", l)
	}
	n.tem("a lista", n.ver(sessaoAdmin, "/painel/imagens"), "com a imagem de vocês")
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	n.tem("a ficha", n.ver(sessaoAdmin, p), "que já tem a imagem de vocês no lugar da da Microsoft", "casa.wim")
	f := dentroDoZip(t, pagina(h, "POST", p+"/pendrive", sessaoAdmin, url.Values{"disco": {"escolher"}}).Body.Bytes())
	if x := f["patchd/aplica.cmd"]; !strings.Contains(x, "/Apply-Image") || !strings.Contains(x, "/Index:1 ") || !strings.Contains(x, "PC-041200") {
		t.Errorf("quem põe a imagem no disco: %s", x)
	}
	if x := f["patchd/resposta.xml"]; !strings.Contains(x, "<ComputerName>PC-041200</ComputerName>") || strings.Contains(f["autounattend.xml"], "ImageInstall") {
		t.Errorf("a resposta que vai no disco: %s", x)
	}
	n.tem("o disco, na ficha", n.ver(sessaoAdmin, p), "o escolhido é apagado inteiro")
	n.tem("o LEIA-ME", f["patchd/LEIA-ME.txt"], "apague o install.esd ou o install.wim", `/SWMFile:E:\sources\install.swm /FileSize:3800`, `casa.wim`)
	// De volta à da Microsoft, autorizada de novo, volta a ser pelo nome.
	img.Set("id", "1")
	img.Set("midia", "microsoft")
	n.manda(sessaoAdmin, "/painel/imagens", img)
	n.manda(sessaoAdmin, p+"/desautorizar", url.Values{"nota": {"usar a imagem da Microsoft"}})
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}})
	f = dentroDoZip(t, pagina(h, "POST", p+"/pendrive", sessaoAdmin, url.Values{"disco": {"escolher"}}).Body.Bytes())
	if x := f["autounattend.xml"]; !strings.Contains(x, "<Key>/IMAGE/NAME</Key>") || strings.Contains(x, "INDEX") || f["patchd/aplica.cmd"] != "" || strings.Contains(f["patchd/LEIA-ME.txt"], "install.swm") {
		t.Errorf("a da Microsoft: %s", x)
	}
}
