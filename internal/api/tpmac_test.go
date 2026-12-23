package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// parqueDeMacs: Macs com programas, um Windows com o Chrome dele, e o Installomator no cache do servidor.
type parqueDeMacs struct {
	h   http.Handler
	st  *store.Memory
	src *complianceFalso
	pub ed25519.PublicKey
	dir string
	sc  installomator.Script
}

func novoParqueDeMacs(t *testing.T, opts ...api.Option) *parqueDeMacs {
	t.Helper()
	agora, ctx := time.Now().UTC(), context.Background()
	p := &parqueDeMacs{st: store.NewMemory(), src: &complianceFalso{itens: map[string][]protocol.PendingItem{}, terceiros: map[string][]protocol.ThirdPartyItem{}}, dir: t.TempDir()}
	abreSessao(t, p.st, sessaoTeste, agora)
	_ = p.st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "thyago", Role: panel.RoleAdmin, Source: panel.SourceAD, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	script := []byte("#!/bin/zsh\n# Installomator de teste\ncase $label in\n" + rotulosDeTeste + "*)\n    ;;\nesac\n")
	soma := sha256.Sum256(script)
	p.sc = installomator.Script{Version: "10.10", SHA256: hex.EncodeToString(soma[:])}
	_ = os.MkdirAll(filepath.Join(p.dir, "pacotes"), 0o750)
	if err := os.WriteFile(filepath.Join(p.dir, "pacotes", installomator.FileName(p.sc.SHA256)), script, 0o640); err != nil {
		t.Fatal(err)
	}
	m, _ := thirdparty.Default()
	pub, priv, _ := jobs.GenerateKey()
	p.pub = pub
	p.h = api.New(p.st, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), append([]api.Option{api.WithCompliance(p.src), api.WithJobKey(priv), api.WithContent(p.dir, nil),
		api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithInstallomator(p.sc)}, opts...)...)
	return p
}

// poe põe um computador no parque: "Google Chrome 158.0" na pasta Aplicativos, "~Google Chrome 158.0" na pasta da pessoa.
func (p *parqueDeMacs) poe(t *testing.T, id, sistema string, programas ...string) {
	t.Helper()
	so, ids := protocol.OSInfo{Family: "darwin", ID: "macos", Name: "macOS", Version: "26.7.3", Arch: "arm64", Hostname: id}, map[string]string{"Google Chrome": "google-chrome", "Firefox": "mozilla-firefox", "Visual Studio Code": "vscode",
		"Prancheta": "prancheta", "Catalogador": "catalogador-biblioteca"}
	if !strings.HasPrefix(sistema, "macOS") {
		so = protocol.OSInfo{Family: "windows", ID: "windows", Name: sistema, Arch: "amd64", Hostname: id}
	}
	inv := protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: so}
	for _, s := range programas {
		scope, pasta := "machine", "/Applications/"
		if nome, pessoa := strings.CutPrefix(s, "~"); pessoa {
			s, scope, pasta = nome, "user", "/Users/ana.souza/Applications/"
		}
		i := strings.LastIndex(s, " ")
		inv.Software = append(inv.Software, protocol.Software{Name: s[:i], Version: s[i+1:], Scope: scope, Publisher: "Google LLC", Source: pasta + s[:i] + ".app"})
		p.src.terceiros[id] = append(p.src.terceiros[id], protocol.ThirdPartyItem{AppID: ids[s[:i]], Program: s[:i], Name: s[:i], Installed: s[i+1:], Scope: scope, State: "DESATUALIZADO"})
	}
	if _, err := p.st.SaveInventory(context.Background(), id, inv); err != nil {
		t.Fatal(err)
	}
	p.src.fleet.Machines = append(p.src.fleet.Machines, protocol.ComplianceStatus{MachineID: id, Hostname: id, OS: sistema})
	p.st.SetMachineCapabilities(context.Background(), id, []string{protocol.CapabilityJobs, protocol.CapabilityInstallomator})
}

func (p *parqueDeMacs) fabricante(app, versao string) {
	_ = p.st.SaveThirdPartyVersion(context.Background(), app, "macos", versao, "teste")
}

func soTexto(html string) string {
	return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(html, " ")), " ")
}

// linha: o que a página diz de um programa.
func linha(html, id string) string {
	i := strings.Index(html, `<tr id="`+id+`">`)
	if i < 0 {
		return ""
	}
	return html[i : i+strings.Index(html[i:], "</tr>")]
}

func marca(app, versao string) string {
	return url.Values{"app": {app}, "versao": {versao}}.Encode()
}

// docs/macos.md, Programas dos Macs: aprovar a versão do fabricante sem instalador guardado, pedir a atualização a quem está atrás e revogar.
func TestProgramasDosMacs(t *testing.T) {
	p := novoParqueDeMacs(t)
	ctx := context.Background()
	const nova = "159.0.8154.113"
	p.poe(t, "mac-velho", "macOS 26.7.3", "Google Chrome 158.0.8000.1", "Firefox 162.0.2")
	p.poe(t, "mac-novo", "macOS 26.7.3", "Google Chrome "+nova)
	p.poe(t, "mac-pasta", "macOS 26.7.3", "~Google Chrome 157.0")
	p.poe(t, "mac-antigo", "macOS 26.7.3", "Google Chrome 157.0")
	p.st.SetMachineCapabilities(ctx, "mac-antigo", []string{protocol.CapabilityJobs})
	p.poe(t, "win-1", "Windows 11 Pro", "Google Chrome 100.0")
	p.fabricante("google-chrome", nova)
	p.fabricante("mozilla-firefox", "162.0.2")
	p.fabricante("vscode", "1.151.1") // nenhum Mac o tem: não aparece
	_ = p.st.SaveThirdPartyVersion(ctx, "google-chrome", "windows", "159.0.8154.200", "teste")

	ver := func(sessao string) string {
		return pagina(p.h, "GET", "/painel/macs/programas", sessao, nil).Body.String()
	}
	pede := func(acao string, form url.Values) string {
		t.Helper()
		r := pagina(p.h, "POST", "/painel/macs/programas/"+acao, sessaoAdmin, form)
		if r.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d %s", acao, r.Code, r.Body)
		}
		return soTexto(pagina(p.h, "GET", local(r), sessaoAdmin, nil).Body.String())
	}
	diz := func(quando, html, quer string) {
		t.Helper()
		if !strings.Contains(soTexto(html), quer) {
			t.Errorf("%s: faltou %q em %q", quando, quer, soTexto(html))
		}
	}

	b := ver(sessaoAdmin)
	diz("sem aprovação", linha(b, "google-chrome"), "Google Chrome Espera aprovação A "+nova+" atualizaria 2 Macs. 1 Mac precisa da TI: há duas cópias, a cópia fica na pasta da pessoa, ou a versão não se lê 4 "+nova+" —")
	diz("nada a fazer", linha(b, "mozilla-firefox"), "Firefox Em dia 1 162.0.2 —")
	if linha(b, "vscode") != "" || strings.Contains(b, "atualizar\">Atualizar agora") || strings.Contains(linha(b, "mozilla-firefox"), `name="sel"`) {
		t.Errorf("sem aprovação, não há o que pedir:\n%s", b)
	}
	diz("na página dos Macs", pagina(p.h, "GET", "/painel/macs", sessaoAdmin, nil).Body.String(), "1 programa espera aprovação.")
	if b := ver(sessaoTeste); !strings.Contains(b, "Espera aprovação") || strings.Contains(b, `name="sel"`) || strings.Contains(b, "Aprovar a versão") {
		t.Error("a leitura vê o que falta, e não o botão")
	}

	// Só a versão que a tela mostrou, e só de programa que os Macs instalam.
	diz("a versão mudou", pede("aprovar", url.Values{"sel": {marca("google-chrome", "158.9"), marca("7zip", "26.04"), "lixo"}}), "Nada foi aprovado. 3 ficaram de fora")
	p.fabricante("saiu-do-manifesto", "1.0")
	diz("sem regra", pede("aprovar", url.Values{"sel": {marca("saiu-do-manifesto", "1.0")}}), "Nada foi aprovado. 1 ficou de fora")
	diz("nada marcado", pede("aprovar", url.Values{}), "Nenhum programa marcado.")
	diz("observação longa", pede("aprovar", url.Values{"sel": {marca("google-chrome", nova)}, "nota": {strings.Repeat("a", 501)}}), "no máximo 500")
	diz("nada aprovado, nada a pedir", pede("atualizar", url.Values{"sel": {marca("google-chrome", nova)}}), "Nada foi pedido.")
	if l, _ := p.st.ThirdPartyApprovals(ctx); len(l) != 0 {
		t.Fatalf("aprovou: %+v", l)
	}

	if s := pede("aprovar", url.Values{"sel": {marca("google-chrome", nova), marca("google-chrome", nova)}, "nota": {"testado num Mac"}}); !strings.Contains(s, "1 programa aprovado para os Macs.") || strings.Contains(s, "já estava") {
		t.Errorf("aprovar, com o mesmo programa duas vezes no pedido: %s", s)
	}
	diz("de novo", pede("aprovar", url.Values{"sel": {marca("google-chrome", nova)}}), "Nada foi aprovado. 1 já estava aprovado.")
	// A aprovação não vale para o Windows.
	if l, _ := p.st.ThirdPartyApprovals(ctx); len(l) != 1 || l[0].AppID != "google-chrome/macos" || l[0].Version != nova || l[0].Note != "testado num Mac" || l[0].ApprovedBy != "thyago" {
		t.Fatalf("aprovação: %+v", l)
	}
	b = ver(sessaoAdmin)
	diz("aprovada", linha(b, "google-chrome"), nova+" thyago")
	diz("aprovada", linha(b, "google-chrome"), "Para atualizar 2 Macs têm uma versão menor que a aprovada.")
	diz("aprovada", linha(b, "google-chrome"), "testado num Mac Revogar")
	diz("na página dos Macs", pagina(p.h, "GET", "/painel/macs", sessaoAdmin, nil).Body.String(), "2 Macs têm algum abaixo da versão aprovada.")
	diz("na página do programa", pagina(p.h, "GET", "/painel/patch/programa?app=google-chrome", sessaoAdmin, nil).Body.String(), "4 com o programa, 2 para atualizar")
	// O Enter na observação vale pelo primeiro botão do formulário: não pode ser o de revogar.
	if form := b[strings.Index(b, `action="/painel/macs/programas/aprovar"`):]; strings.Contains(form[:strings.Index(form, "</form>")], `formaction="/painel/macs/programas/revogar"`) ||
		!strings.Contains(b, `type="submit" form="revogar" name="revogar"`) {
		t.Error("o botão de revogar está no formulário de aprovar")
	}

	// Quem só lê vê a página, sem nenhum botão, e não consegue pedir.
	if b := ver(sessaoTeste); strings.Contains(b, `name="sel"`) || strings.Contains(b, "/painel/macs/programas/revogar") || strings.Contains(b, "Aprovar a versão") || strings.Contains(b, "Atualizar agora") {
		t.Error("a leitura vê botões")
	}
	for _, acao := range []string{"aprovar", "revogar", "atualizar"} {
		if r := pagina(p.h, "POST", "/painel/macs/programas/"+acao, sessaoTeste, url.Values{"sel": {marca("google-chrome", nova)}, "revogar": {marca("google-chrome", nova)}}); r.Code != http.StatusForbidden {
			t.Errorf("leitura, %s: %d", acao, r.Code)
		}
	}
	if r := pagina(p.h, "POST", "/painel/macs/programas/apagar", sessaoAdmin, url.Values{}); r.Code != http.StatusNotFound {
		t.Errorf("ação que não existe: %d", r.Code)
	}

	diz("atualizar", pede("atualizar", url.Values{"sel": {marca("google-chrome", nova)}}), "1 atualização pedida, em 1 Mac.")
	diz("o agente antigo", pede("atualizar", url.Values{"sel": {marca("google-chrome", nova)}}), "Nada foi pedido. 1 já tinha um pedido a caminho. 1 Mac ficou de fora: atualize o agente dele.")
	l, _ := p.st.Jobs(ctx, "mac-velho", 10)
	if len(l) != 1 || l[0].Type != jobs.TypeThirdParty || time.Until(l[0].NotAfter) < 6*24*time.Hour {
		t.Fatalf("job: %+v", l)
	}
	env, _ := p.st.DeliverJobs(ctx, "mac-velho", time.Now())
	j, err := jobs.Verify(p.pub, env[0], "mac-velho", time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if q, err := jobs.ParseThirdPartyParams(j.Params); err != nil || q.App != "google-chrome" || q.Version != nova || q.SHA256 != p.sc.SHA256 || !slices.Equal(q.Args, []string{"googlechromepkg"}) {
		t.Errorf("parâmetros: %+v %v", q, err)
	}
	for id, n := range map[string]int{"mac-novo": 0, "mac-pasta": 0, "mac-antigo": 0, "win-1": 0} {
		if l, _ := p.st.Jobs(ctx, id, 10); len(l) != n {
			t.Errorf("%s recebeu %+v", id, l)
		}
	}
	for acao, quer := range map[string]string{"terceiros.aprovar": nova + " · nos Macs", "terceiros.macs": "Google Chrome · 1 pedido(s) em 1 Mac(s)"} {
		if ev, _ := p.st.AuditEvents(ctx, store.AuditFilter{Action: acao}); len(ev) != 1 || ev[0].Detail != quer {
			t.Errorf("auditoria %s: %+v", acao, ev)
		}
	}

	diz("revogar", pede("revogar", url.Values{"revogar": {marca("google-chrome", nova)}}), "Aprovação revogada.")
	if l, _ := p.st.ThirdPartyApprovals(ctx); len(l) != 0 {
		t.Errorf("sobrou: %+v", l)
	}
	diz("revogar o nada", pede("revogar", url.Values{"revogar": {"x"}}), "Nenhum programa marcado.")
	diz("revogar de novo", pede("revogar", url.Values{"revogar": {marca("google-chrome", nova)}}), "Aprovação revogada.")
	if ev, _ := p.st.AuditEvents(ctx, store.AuditFilter{Action: "terceiros.revogar"}); len(ev) != 1 {
		t.Errorf("auditoria da revogação: %+v", ev)
	}
}

// A aprovação do Windows vale também para os Macs, e a versão maior que só existe no Windows não vira uma falha neles.
func TestProgramasDosMacsComOWindows(t *testing.T) {
	p := novoParqueDeMacs(t)
	ctx := context.Background()
	p.poe(t, "mac-1", "macOS 26.7.3", "Google Chrome 158.0", "Visual Studio Code 1.0", "Firefox 162.0")
	p.fabricante("google-chrome", "159.0.8154.113")
	p.fabricante("vscode", "mais nova") // não se compara: conta como sem versão
	_, _ = p.st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "google-chrome", Version: "159.0.8154.200", ApprovedBy: "ana"})
	// Aprovadas depois: uma versão menor do Chrome, que não vale mais que a outra; o VS Code, que ninguém pediu; o Firefox, já em dia.
	time.Sleep(2 * time.Millisecond)
	for _, a := range [][2]string{{"google-chrome/macos", "158.5"}, {"vscode/macos", "1.151.1"}, {"mozilla-firefox/macos", "162.0"}} {
		_, _ = p.st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: a[0], Version: a[1], ApprovedBy: "rui"})
	}
	b := pagina(p.h, "GET", "/painel/macs/programas", sessaoAdmin, nil).Body.String()
	if s := soTexto(linha(b, "google-chrome")); !strings.Contains(s, "159.0.8154.200 ana") || !strings.Contains(s, "a do Windows") || !strings.Contains(s, "Para atualizar 1 Mac tem uma versão menor") || strings.Contains(s, "Revogar") {
		t.Errorf("%s", s)
	}
	if s := soTexto(linha(b, "vscode")); !strings.Contains(s, "Para atualizar 1 Mac") || !strings.Contains(s, "1 — 1.151.1 rui") {
		t.Errorf("a versão que não se compara não aparece: %s", s)
	}
	if r := pagina(p.h, "POST", "/painel/macs/programas/atualizar", sessaoAdmin, url.Values{"sel": {marca("google-chrome", "159.0.8154.113"), marca("mozilla-firefox", "162.0")}}); r.Code != http.StatusSeeOther || !strings.Contains(local(r), "pedidos=1") {
		t.Fatalf("pedido: %d %s", r.Code, local(r))
	}
	env, _ := p.st.DeliverJobs(ctx, "mac-1", time.Now())
	j, err := jobs.Verify(p.pub, env[0], "mac-1", time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if q, _ := jobs.ParseThirdPartyParams(j.Params); q.Version != "159.0.8154.113" {
		t.Errorf("o Mac teria de alcançar uma versão que o fabricante não publicou para ele: %+v", q)
	}
	// O mesmo na página da máquina: o botão aparece, e o plano tem a versão do Mac.
	if b := pagina(p.h, "GET", "/painel/maquinas/mac-1?aba=pendencias", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "158.0 → 159.0.8154.113 ou mais nova") {
		t.Errorf("página do Mac:\n%s", soTexto(b))
	}
}

// Sem um Mac no parque, nada disso aparece; sem o Installomator no servidor, a página diz o que falta e não oferece o pedido.
func TestProgramasDosMacsSemMacOuSemScript(t *testing.T) {
	p := novoParqueDeMacs(t)
	p.poe(t, "win-1", "Windows 11 Pro", "Google Chrome 100.0")
	p.fabricante("google-chrome", "159.0")
	if b := pagina(p.h, "GET", "/painel/macs/programas", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Nada para mostrar") || strings.Contains(b, "Google Chrome") {
		t.Errorf("sem Mac:\n%s", soTexto(b))
	}
	p = novoParqueDeMacs(t)
	p.poe(t, "mac-1", "macOS 26.7.3", "Google Chrome 158.0")
	_, _ = p.st.ApproveThirdParty(context.Background(), store.ThirdPartyApproval{AppID: "google-chrome/macos", Version: "159.0", ApprovedBy: "ana"})
	b := soTexto(pagina(p.h, "GET", "/painel/macs/programas", sessaoAdmin, nil).Body.String())
	if !strings.Contains(b, "159.0 ana") || !strings.Contains(b, "Para atualizar 1 Mac tem uma versão menor") {
		t.Errorf("sem a versão do fabricante, a aprovada continua valendo: %s", b)
	}
	if err := os.WriteFile(filepath.Join(p.dir, "pacotes", installomator.FileName(p.sc.SHA256)), []byte("outro"), 0o640); err != nil {
		t.Fatal(err)
	}
	b = pagina(p.h, "GET", "/painel/macs/programas", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Os Macs ainda não atualizam programas") || strings.Contains(b, "Atualizar agora nos Macs") {
		t.Errorf("sem o script:\n%s", soTexto(b))
	}
	if r := pagina(p.h, "POST", "/painel/macs/programas/atualizar", sessaoAdmin, url.Values{"sel": {marca("google-chrome", "159.0")}}); !strings.Contains(local(r), "erro=sem-installomator") {
		t.Errorf("pedido sem o script: %s", local(r))
	}
}

// Um pedido leva até 200 Macs; o resto fica para o próximo, e a página diz quantos.
func TestProgramasDosMacsEmLote(t *testing.T) {
	p := novoParqueDeMacs(t)
	for i := range 203 {
		p.poe(t, fmt.Sprintf("mac-%03d", i), "macOS 26.7.3", "Google Chrome 158.0", "Visual Studio Code 1.0")
	}
	p.fabricante("google-chrome", "159.0")
	p.fabricante("vscode", "1.151.1")
	sel := url.Values{"sel": {marca("google-chrome", "159.0"), marca("vscode", "1.151.1")}}
	if r := pagina(p.h, "POST", "/painel/macs/programas/aprovar", sessaoAdmin, sel); !strings.Contains(local(r), "aprovados=2") {
		t.Fatalf("aprovar: %s", local(r))
	}
	r := pagina(p.h, "POST", "/painel/macs/programas/atualizar", sessaoAdmin, sel)
	if b := soTexto(pagina(p.h, "GET", local(r), sessaoAdmin, nil).Body.String()); !strings.Contains(b, "400 atualizações pedidas, em 200 Macs.") || !strings.Contains(b, "3 Macs ficaram para o próximo pedido.") {
		t.Fatalf("primeiro pedido: %s", local(r))
	}
	r = pagina(p.h, "POST", "/painel/macs/programas/atualizar", sessaoAdmin, sel)
	if !strings.Contains(local(r), "pedidos=6") || !strings.Contains(local(r), "macs=3") || !strings.Contains(local(r), "abertos=400") {
		t.Errorf("segundo pedido: %s", local(r))
	}
}

// O robô mostra o programa dos Macs que a TI já aprovou uma vez e que tem versão nova, e aprova só para eles. O que ninguém gerencia não
// vira aviso.
func TestProgramasDosMacsNoRobo(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("C", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	p := novoParqueDeMacs(t, api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	p.poe(t, "mac-1", "macOS 26.7.3", "Google Chrome 158.0", "Firefox 161.0", "Visual Studio Code 1.0")
	for app, v := range map[string]string{"google-chrome": "159.0", "mozilla-firefox": "162.0", "vscode": "1.151.1"} {
		p.fabricante(app, v)
	}
	// O Chrome já foi aprovado uma vez; o Firefox, nunca; o VS Code já está aprovado na versão do fabricante.
	for _, a := range [][2]string{{"google-chrome/macos", "158.0"}, {"vscode/macos", "1.151.1"}} {
		_, _ = p.st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: a[0], Version: a[1], ApprovedBy: "ana"})
	}
	segredo := autenticadorDeTeste(t, p.st, chave, panel.SourceAD, "thyago")
	_ = p.st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("QQQQQQQQ33"), time.Now().Add(time.Minute), time.Now())
	if _, err := p.st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("QQQQQQQQ33"), 55, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	cs := f.passo(t, msgPriv(1, 1, 55, "/pendencias"))
	if l := tgTexto(cs); !strings.Contains(l, "Atualizações de terceiros (1)") || !strings.Contains(l, "Google Chrome (Macs) 159.0") || strings.Contains(l, "Firefox") || strings.Contains(l, "Visual Studio") {
		t.Fatalf("lista:\n%s", l)
	}
	bs := tgBotoes(cs)
	if len(bs) != 1 {
		t.Fatalf("botões: %v", bs)
	}
	f.passo(t, botao(2, 55, bs[0], 10, true))
	f.passo(t, botao(3, 55, "c:"+strings.TrimPrefix(bs[0], "a:"), 11, true))
	if s := tgTexto(f.passo(t, msgPriv(4, 4, 55, codigoAgora(segredo, 0)))); !strings.Contains(s, "Aprovada por thyago.") {
		t.Fatalf("aprovar:\n%s", s)
	}
	l, _ := p.st.ThirdPartyApprovals(ctx)
	if !slices.ContainsFunc(l, func(a store.ThirdPartyApproval) bool {
		return a.AppID == "google-chrome/macos" && a.Version == "159.0" && a.ApprovedBy == "thyago"
	}) || len(l) != 3 {
		t.Errorf("aprovações: %+v", l)
	}
	if l := tgTexto(f.passo(t, msgPriv(5, 5, 55, "/pendencias"))); strings.Contains(l, "Google Chrome") {
		t.Errorf("ainda na lista:\n%s", l)
	}
}

// Nas telas que já existiam: a campanha oferece a versão aprovada só para os Macs, e o autoatendimento diz para quem ela vale.
func TestProgramasDosMacsNasOutrasTelas(t *testing.T) {
	p := novoParqueDeMacs(t)
	ctx := context.Background()
	p.poe(t, "mac-1", "macOS 26.7.3", "Google Chrome 158.0")
	for _, a := range [][2]string{{"google-chrome/macos", "159.0"}, {"mozilla-firefox/macos", "162.0"}, {"mozilla-firefox", "161.0"}} {
		_, _ = p.st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: a[0], Version: a[1], ApprovedBy: "ana"})
	}
	b := pagina(p.h, "GET", "/painel/campanhas?tipo=thirdparty&programa=google-chrome/macos+159.0", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, `<option value="google-chrome/macos 159.0" selected>Google Chrome 159.0 (só nos Macs)</option>`) || strings.Contains(b, `value="mozilla-firefox 161.0"`) {
		t.Errorf("campanha: %q", regexp.MustCompile(`<option value="[a-z-]+(/macos)? [0-9.]+".*?</option>`).FindAllString(b, -1))
	}
	b = soTexto(pagina(p.h, "GET", "/painel/configuracao?aba=autoatendimento", sessaoAdmin, nil).Body.String())
	if !strings.Contains(b, "159.0 (só nos Macs)") || !strings.Contains(b, "161.0 · nos Macs, 162.0") {
		t.Errorf("autoatendimento: %s", b)
	}
	// A página de um programa que nenhum computador tem, e que só os Macs instalariam, não some.
	if r := pagina(p.h, "GET", "/painel/patch/programa?app=vscode", sessaoAdmin, nil); r.Code != http.StatusOK {
		t.Errorf("programa sem instalação: %d", r.Code)
	}
}
