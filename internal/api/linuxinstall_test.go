package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

const linuxTeste = "60ef97e4-0001"

func ambienteLinux(t *testing.T) (http.Handler, *store.Memory) {
	t.Helper()
	_, priv, _ := jobs.GenerateKey()
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithCustomApps(m, nil, nil))
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	gravaLinux(t, st, linuxTeste, "NOTE-LX", inventarioDoLinux())
	if err := st.SetMachineCapabilities(context.Background(), linuxTeste, []string{protocol.CapabilityJobs, protocol.CapabilityUninstall, protocol.CapabilityLinuxInstall}); err != nil {
		t.Fatal(err)
	}
	return h, st
}

func pedidoDoJob(t *testing.T, st *store.Memory, local string) jobs.InstallParams {
	t.Helper()
	_, n, ok := strings.Cut(local, "job=")
	id, err := strconv.ParseInt(n, 10, 64)
	if !ok || err != nil {
		t.Fatalf("sem job: %s", local)
	}
	j, _, _ := st.JobForMachine(context.Background(), linuxTeste, id)
	var payload jobs.Job
	if err := json.Unmarshal([]byte(j.Payload), &payload); err != nil || payload.Type != jobs.TypeInstall {
		t.Fatalf("%+v %v", payload, err)
	}
	p, err := jobs.ParseInstallParams(payload.Params)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Quem atende escolhe da lista; o administrador também pede qualquer pacote, pelo nome.
func TestInstalarProgramaNoLinuxPeloPainel(t *testing.T) {
	h, st := ambienteLinux(t)
	const aba = "/painel/maquinas/" + linuxTeste + "?aba=software"
	pede := func(sessao string, v url.Values) string {
		r := pagina(h, "POST", "/painel/maquinas/"+linuxTeste+"/software/instalar", sessao, v)
		l, _ := url.QueryUnescape(r.Header().Get("Location"))
		if r.Code != http.StatusSeeOther {
			return strconv.Itoa(r.Code)
		}
		return l
	}
	b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	for _, tr := range []string{"Instalar um programa", `<option value="vlc">VLC</option>`, "Outro, pelo nome do pacote", `<option value="apt">apt</option>`, `<option value="snap">Snap</option>`, `<option value="flatpak">Flatpak</option>`} {
		if !strings.Contains(b, tr) {
			t.Errorf("admin: faltou %q", tr)
		}
	}
	if strings.Contains(b, `<option value="gimp">`) || strings.Contains(b, `<option value="mozilla-firefox">`) {
		t.Error("o que já está instalado (o gimp, e o Firefox pelo Snap) não se oferece")
	}
	b = pagina(h, "GET", aba, sessaoN1, nil).Body.String()
	if !strings.Contains(b, `<option value="vlc">VLC</option>`) || strings.Contains(b, "Outro, pelo nome do pacote") {
		t.Error("quem atende vê a lista, e não o campo livre")
	}
	if b := pagina(h, "GET", aba, sessaoTeste, nil).Body.String(); strings.Contains(b, "Instalar um programa") {
		t.Error("quem só lê não instala")
	}

	p := pedidoDoJob(t, st, pede(sessaoN1, url.Values{"app": {"vlc"}}))
	if p.App != "vlc" || p.Name != "VLC" || p.Apt[0] != "vlc" || p.Flatpak != "org.videolan.VLC" {
		t.Errorf("pedido: %+v", p)
	}
	for nome, c := range map[string]struct {
		sessao string
		v      url.Values
		quer   string
	}{
		"de novo":          {sessaoN1, url.Values{"app": {"vlc"}}, "já foi pedido"},
		"já instalado":     {sessaoAdmin, url.Values{"app": {"gimp"}}, "GIMP já está instalado (2.10.36-3), pelo inventário de "},
		"fora da lista":    {sessaoAdmin, url.Values{"app": {"nao-ha"}}, "saiu da lista"},
		"livre, atendente": {sessaoN1, url.Values{"origem": {"apt"}, "pacote": {"htop"}}, "403"},
		"livre, uma opção": {sessaoAdmin, url.Values{"origem": {"apt"}, "pacote": {"-y"}}, "nome de pacote inválido"},
		"livre, vazio":     {sessaoAdmin, url.Values{"origem": {"apt"}, "pacote": {" "}}, "escreva o nome"},
		"nada escolhido":   {sessaoN1, url.Values{}, "escolha o programa"},
		"livre, dois snap": {sessaoAdmin, url.Values{"origem": {"snap"}, "pacote": {"a b"}}, "um programa por vez"},
		"sem origem":       {sessaoAdmin, url.Values{"origem": {"curl"}, "pacote": {"x"}}, "de onde o programa vem"},
		"quem só lê":       {sessaoTeste, url.Values{"app": {"vlc"}}, "403"},
	} {
		if l := pede(c.sessao, c.v); !strings.Contains(l, c.quer) {
			t.Errorf("%s: %s", nome, l)
		}
	}
	p = pedidoDoJob(t, st, pede(sessaoAdmin, url.Values{"origem": {"apt"}, "pacote": {"htop, iotop"}}))
	if p.App != "" || p.Name != "htop iotop" || len(p.Apt) != 2 {
		t.Errorf("livre: %+v", p)
	}
	if ev, _ := st.AuditEvents(context.Background(), store.AuditFilter{Action: "programa.instalar"}); len(ev) != 2 || !strings.Contains(ev[1].Detail, "VLC · apt: vlc") {
		t.Errorf("auditoria: %+v", ev)
	}
	// Sem loja nenhuma, o que só existe nelas não se oferece; com o Flatpak instalado e vazio, sim.
	bash := protocol.Software{Name: "bash", Version: "5", Scope: "machine", Source: protocol.SourceDpkg}
	gravaLinux(t, st, linuxTeste, "NOTE-LX", []protocol.Software{bash})
	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); strings.Contains(b, `<option value="bitwarden">`) || strings.Contains(b, `<option value="flatpak">`) || !strings.Contains(b, `<option value="gimp">`) {
		t.Error("sem loja")
	}
	if l := pede(sessaoAdmin, url.Values{"app": {"bitwarden"}}); !strings.Contains(l, "não há de onde instalar Bitwarden neste computador: ele só existe em Snap: bitwarden; Flatpak: com.bitwarden.desktop") {
		t.Errorf("sem loja: %s", l)
	}
	gravaLinux(t, st, linuxTeste, "NOTE-LX", []protocol.Software{bash, {Name: "flatpak", Version: "1.14", Scope: "machine", Source: protocol.SourceDpkg}})
	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); !strings.Contains(b, `<option value="bitwarden">`) || !strings.Contains(b, `<option value="flatpak">`) || strings.Contains(b, `<option value="snap">`) {
		t.Error("com o Flatpak vazio")
	}
	// No openSUSE, os mesmos programas têm outro nome, e o que se escreve vai para o zypper. O agente recebe a lista de rpm, sem campo novo.
	suse := func(n string) protocol.Software {
		return protocol.Software{Name: n, Version: "1", Scope: "machine", Publisher: "openSUSE", Source: protocol.SourceRPM}
	}
	gravaLinux(t, st, linuxTeste, "NOTE-LX", []protocol.Software{suse("bash"), suse("zypper"), suse("glibc")})
	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); !strings.Contains(b, `<option value="zypper">zypper</option>`) || strings.Contains(b, `<option value="dnf">`) || !strings.Contains(b, `<option value="mozilla-firefox">`) {
		t.Error("a origem no openSUSE")
	}
	if p := pedidoDoJob(t, st, pede(sessaoN1, url.Values{"app": {"mozilla-firefox"}})); !slices.Equal(p.Dnf, []string{"MozillaFirefox", "MozillaFirefox-translations-common"}) || p.Zypper != nil {
		t.Errorf("no openSUSE: %+v", p)
	}
	if p := pedidoDoJob(t, st, pede(sessaoAdmin, url.Values{"origem": {"zypper"}, "pacote": {"yast2-lan"}})); !slices.Equal(p.Dnf, []string{"yast2-lan"}) || p.Zypper != nil {
		t.Errorf("livre, no openSUSE: %+v", p)
	}
	if l := pede(sessaoAdmin, url.Values{"origem": {"zypper"}, "pacote": {"yast2-lan"}}); !strings.Contains(l, "já foi pedido") {
		t.Errorf("livre, de novo: %s", l)
	}
	// O agente anterior não instala, e a tela diz.
	_ = st.SetMachineCapabilities(context.Background(), linuxTeste, []string{protocol.CapabilityJobs})
	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "atualize o agente") || strings.Contains(b, `<option value="vlc">`) {
		t.Error("agente anterior")
	}
	if l := pede(sessaoAdmin, url.Values{"app": {"vlc"}}); !strings.Contains(l, "atualize o agente") {
		t.Errorf("agente anterior: %s", l)
	}
}

// A lista do Linux: a pronta e os que a TI inclui daqui, com quem os tem e a quem se oferecem.
func TestListaDeProgramasDoLinux(t *testing.T) {
	h, st := ambienteLinux(t)
	ctx := context.Background()
	if err := st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "vlc", CanInstall: true, NeedsApproval: true, Groups: []string{"GG-Comunicacao"}, UpdatedBy: "ti"}); err != nil {
		t.Fatal(err)
	}
	const lista = "/painel/linux/programas"
	b := pagina(h, "GET", lista, sessaoAdmin, nil).Body.String()
	for _, tr := range []string{"Programas do Linux", "<strong>VLC</strong>", "apt: vlc; dnf: vlc; Snap: vlc; Flatpak: org.videolan.VLC", "GG-Comunicacao, com aprovação", "Incluir outro programa", "/painel/campanhas?tipo=instalar&amp;programa=vlc#nova"} {
		if !strings.Contains(b, tr) {
			t.Errorf("faltou %q", tr)
		}
	}
	linha := b[strings.Index(b, `<tr id="mozilla-firefox">`):]
	if linha = linha[:strings.Index(linha, "</tr>")]; !strings.Contains(linha, `<td class="num">1</td>`) {
		t.Errorf("o Firefox do Snap conta: %s", linha)
	}
	if b := pagina(h, "GET", lista, sessaoN1, nil).Body.String(); !strings.Contains(b, "<strong>VLC</strong>") || strings.Contains(b, "Incluir outro programa") || strings.Contains(b, "Em vários") {
		t.Error("quem atende vê a lista, e não a muda")
	}
	inclui := func(v url.Values) (int, string) {
		r := pagina(h, "POST", lista+"/incluir", sessaoAdmin, v)
		return r.Code, r.Header().Get("Location") + r.Body.String()
	}
	if c, l := inclui(url.Values{"nome": {"Sistema Interno"}, "apt": {"sistema-interno sistema-interno-pt"}, "dnf": {"sistema-interno"}, "zypper": {"sistema-interno-suse"}}); c != http.StatusSeeOther || !strings.Contains(l, "incluido=sistema-interno") {
		t.Fatalf("%d %s", c, l)
	}
	if b := pagina(h, "GET", lista, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "<strong>Sistema Interno</strong>") || !strings.Contains(b, "Tirar Sistema Interno") || !strings.Contains(b, "dnf: sistema-interno; zypper: sistema-interno-suse") {
		t.Error("incluído")
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+linuxTeste+"?aba=software", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `<option value="sistema-interno">Sistema Interno</option>`) {
		t.Error("vale na hora")
	}
	for nome, v := range map[string]url.Values{"repetido": {"nome": {"Sistema Interno"}, "apt": {"x"}}, "da lista pronta": {"nome": {"VLC"}, "apt": {"x"}}, "sem pacote": {"nome": {"Outro"}},
		"pacote estranho": {"nome": {"Outro"}, "apt": {"--purge"}}, "sem nome": {"apt": {"x"}}} {
		if c, l := inclui(v); c != http.StatusUnprocessableEntity || !strings.Contains(l, "Nada foi incluído") {
			t.Errorf("%s: %d", nome, c)
		}
	}
	tira := func(id string) string {
		return pagina(h, "POST", lista+"/tirar", sessaoAdmin, url.Values{"id": {id}}).Header().Get("Location")
	}
	if l := tira("vlc"); !strings.Contains(l, "erro=") {
		t.Errorf("o da lista pronta não sai: %s", l)
	}
	_ = st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "sistema-interno", CanInstall: true, UpdatedBy: "ti"})
	if l := tira("sistema-interno"); !strings.Contains(l, "erro=em-uso") {
		t.Errorf("em uso: %s", l)
	}
	_, _ = st.DeleteSelfServiceOffer(ctx, "sistema-interno")
	if l := tira("sistema-interno"); !strings.Contains(l, "tirado=1") {
		t.Errorf("tirar: %s", l)
	}
}

// Na Central, o programa oferecido aparece para instalar e vira o job do Linux, com a pessoa como autora; o que já está instalado aparece assim.
func TestCentralInstalaNoLinux(t *testing.T) {
	h, st := ambienteLinux(t)
	ctx := context.Background()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	gravaLinux(t, st, maq.MachineID, "NOTE-LX", inventarioDoLinux())
	for _, o := range []store.SelfServiceOffer{{AppID: "vlc", CanInstall: true}, {AppID: "gimp", CanInstall: true}, {AppID: "inkscape", CanInstall: true, NeedsApproval: true},
		{AppID: "wireshark", CanInstall: true, Groups: []string{"GG-Redes"}}, {AppID: "okular", CanUpdate: true}} {
		o.UpdatedBy = "ti"
		if err := st.SetSelfServiceOffer(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	ana := protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`, Groups: []string{`EXEMPLO\Domain Users`}}
	loja := func() (c protocol.SelfServiceCatalog) {
		t.Helper()
		body, _ := json.Marshal(ana)
		if r := envia(h, "POST", protocol.SelfServiceCatalogPath, maq.Credential, body); r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &c) != nil {
			t.Fatalf("loja: %d %s", r.Code, r.Body)
		}
		return c
	}
	pede := func(app string) (resp protocol.SelfServiceResponse) {
		t.Helper()
		body, _ := json.Marshal(protocol.SelfServiceRequest{SelfServiceUser: ana, App: app, Action: "instalar"})
		if r := envia(h, "POST", protocol.SelfServiceRequestPath, maq.Credential, body); r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &resp) != nil {
			t.Fatalf("pedido: %d %s", r.Code, r.Body)
		}
		return resp
	}
	// O agente anterior não instala: a loja fica vazia, em vez de oferecer o que vai falhar.
	if c := loja(); len(c.Items) != 0 {
		t.Errorf("agente anterior: %+v", c.Items)
	}
	_ = st.SetMachineCapabilities(ctx, maq.MachineID, []string{protocol.CapabilityJobs, protocol.CapabilityLinuxInstall})
	resumo := func(c protocol.SelfServiceCatalog) string {
		var out []string
		for _, i := range c.Items {
			out = append(out, strings.TrimSpace(i.App+" "+i.Action+" "+i.Installed+i.Target))
		}
		return strings.Join(out, "; ")
	}
	if s := resumo(loja()); s != "inkscape instalar; vlc instalar; gimp instalado 2.10.36-3" {
		t.Errorf("loja: %s", s)
	}
	for _, app := range []string{"wireshark", "okular", "gimp", "nao-ha"} {
		if r := pede(app); r.Status != protocol.SelfServiceRefused {
			t.Errorf("%s: %+v", app, r)
		}
	}
	r := pede("vlc")
	if r.Status != protocol.SelfServiceCreated || r.Message != "Pedido aceito: VLC. A instalação roda sozinha, em segundo plano, e o programa aparece no menu quando terminar." {
		t.Fatalf("%+v", r)
	}
	j, _, _ := st.JobForMachine(ctx, maq.MachineID, r.JobID)
	if j.Type != jobs.TypeInstall || j.CreatedBy != `autoatendimento: EXEMPLO\ana.souza` || !strings.Contains(j.Payload, `"app":"vlc"`) {
		t.Errorf("job: %+v", j)
	}
	if c := loja(); c.OpenJob != r.JobID || len(c.Requests) != 1 || c.Requests[0].Name != "VLC" || c.Requests[0].Version != "" {
		t.Errorf("meus pedidos: %+v", c)
	}
	if r2 := pede("vlc"); r2.Status != protocol.SelfServiceWait || r2.JobID != r.JobID {
		t.Errorf("um por vez: %+v", r2)
	}
	// O agente instalou e mandou o inventário novo: concluído, com o que ele disse. Sem o programa no inventário, falhou.
	conclui := func(jobID int64, sw []protocol.Software, quer string) {
		t.Helper()
		gravaLinux(t, st, maq.MachineID, "NOTE-LX", sw)
		if c := mandaResultado(t, h, maq.Credential, jobID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "VLC 3.0.20 instalado pelo apt", FinishedAt: time.Now()}); c != http.StatusOK {
			t.Fatalf("resultado: %d", c)
		}
		if j, _, _ := st.JobForMachine(ctx, maq.MachineID, jobID); !strings.HasPrefix(j.State+": "+j.Detail, quer) {
			t.Errorf("veredito: %s: %s", j.State, j.Detail)
		}
	}
	vlc := protocol.Software{Name: "vlc", Title: "Reprodutor de mídias VLC", Version: "3.0.20-3", Scope: "machine", Source: protocol.SourceDpkg}
	conclui(r.JobID, append(inventarioDoLinux(), vlc), jobs.StateDone+": VLC 3.0.20 instalado pelo apt")

	// Com aprovação: o pedido vai para a TI, e o job sai quando ela aprova.
	r = pede("inkscape")
	if r.Status != protocol.SelfServiceApproval || !strings.Contains(r.Message, "aprovação da TI (nº 1): Inkscape. Assim que for aprovado") {
		t.Fatalf("%+v", r)
	}
	if l, _ := url.QueryUnescape(pagina(h, "POST", "/painel/autoatendimento/pedidos/1/aprovar", sessaoAdmin, url.Values{}).Header().Get("Location")); strings.Contains(l, "erro") {
		t.Errorf("aprovar: %s", l)
	}
	js, _ := st.Jobs(ctx, maq.MachineID, 5)
	if len(js) != 2 || js[0].Type != jobs.TypeInstall || js[0].CreatedBy != `autoatendimento: EXEMPLO\ana.souza` {
		t.Fatalf("aprovado: %+v", js)
	}
	conclui(js[0].ID, inventarioDoLinux(), jobs.StateFailed+": o inventário de ")

	// A prévia da configuração mostra a loja daquele computador.
	b := pagina(h, "GET", "/painel/configuracao?aba=autoatendimento&maquina="+maq.MachineID, sessaoAdmin, nil).Body.String()
	for _, tr := range []string{"<td>VLC</td><td>—</td><td>Instalar</td>", "<td>GIMP</td><td><code>2.10.36-3</code></td><td>instalado</td>"} {
		if !strings.Contains(b, tr) {
			t.Errorf("prévia: faltou %q", tr)
		}
	}
	if strings.Contains(b, "<td>Okular (PDF)</td><td>—</td>") {
		t.Error("a oferta que só atualiza não aparece")
	}
}

// No robô, a lista é a do autoatendimento, sem versão, e o pedido vira o mesmo job.
func TestRoboInstalaNoLinux(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("F", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, priv, _ := jobs.GenerateKey()
	m, _ := thirdparty.Default()
	_, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithThirdPartyManifest(thirdparty.NewLive(m)), api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("LINLINLIN2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("LINLINLIN2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	gravaLinux(t, st, linuxTeste, "NOTE-LX", inventarioDoLinux())
	_ = st.SetMachineCapabilities(ctx, linuxTeste, []string{protocol.CapabilityJobs, protocol.CapabilityLinuxInstall})
	for _, app := range []string{"vlc", "gimp"} { // o gimp já está lá
		if err := st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: app, CanInstall: true, UpdatedBy: "ti"}); err != nil {
			t.Fatal(err)
		}
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	lista := func(upd int64) (string, []string) {
		t.Helper()
		bs := tgBotoes(f.passo(t, msgPriv(upd, upd, 81, "/maquina "+linuxTeste)))
		i := slices.IndexFunc(bs, func(b string) bool { return strings.HasPrefix(b, "m:") })
		if i < 0 {
			t.Fatalf("sem o botão de instalar: %v", bs)
		}
		cs := f.passo(t, botao(upd+1, 81, bs[i], 40, true))
		return tgTexto(cs), tgBotoes(cs)
	}
	txt, bs := lista(1)
	if !strings.Contains(txt, "(1)") || len(bs) != 1 {
		t.Fatalf("lista:\n%s %v", txt, bs)
	}
	if s := tgTexto(f.passo(t, botao(3, 81, bs[0], 50, true))); !strings.Contains(s, "Instalar VLC em NOTE-LX") || !strings.Contains(s, "Pedir como thyago?") {
		t.Fatalf("confirmação:\n%s", s)
	}
	f.passo(t, botao(4, 81, "c:"+strings.TrimPrefix(bs[0], "a:"), 51, true))
	if s := tgTexto(f.passo(t, msgPriv(5, 5, 81, codigoAgora(segredo, 0)))); !strings.Contains(s, "Pedido por thyago: job 1 (instalar VLC). A máquina instala no próximo contato.") {
		t.Fatalf("instalar:\n%s", s)
	}
	if l, _ := st.Jobs(ctx, linuxTeste, 10); len(l) != 1 || l[0].Type != jobs.TypeInstall || l[0].CreatedBy != "thyago" {
		t.Fatalf("job: %+v", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "programa.instalar"}); len(ev) != 1 || ev[0].Remote != "telegram" {
		t.Errorf("trilha: %+v", ev)
	}
}

// A campanha leva o programa só aos computadores com Linux que não o têm. Da lista, "Em vários" já abre o formulário preenchido.
func TestCampanhaDeInstalarNoLinux(t *testing.T) {
	h, st := ambienteLinux(t)
	ctx := context.Background()
	b := pagina(h, "GET", "/painel/campanhas?tipo=instalar&programa=vlc", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, `value="instalar" checked`) || !strings.Contains(b, `<option value="vlc" selected>VLC</option>`) || !strings.Contains(b, `value="Linux: instalar VLC"`) {
		t.Error("vindo da lista, o formulário já abre preenchido")
	}
	if r := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, formCampanha("tipo", "instalar", "programa_linux", "nao-ha")); r.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(r.Body.String(), "Escolha o programa da lista do Linux") {
		t.Errorf("fora da lista: %d", r.Code)
	}
	form := formCampanha("nome", "Linux: instalar VLC", "tipo", "instalar", "programa_linux", "vlc", "observacao", "1")
	b = pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, form).Body.String()
	for _, tr := range []string{"programa: VLC", "<td>1 recebem o programa · 1 não é Linux</td>", `name="programa_linux" value="vlc"`, "Só os computadores com Linux recebem o programa"} {
		if !strings.Contains(b, tr) {
			t.Errorf("conferência: faltou %q\n%s", tr, b)
		}
	}
	form = confirmado(t, h, form)
	if l := local(pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, form)); l != "/painel/campanhas/1?criada=1" {
		t.Fatalf("criar: %s", l)
	}
	if c, _, _ := st.Campaign(ctx, 1); c.Type != jobs.TypeInstall || c.App != "vlc" || c.Version != "" {
		t.Errorf("criada: %+v", c)
	}
	if b := pagina(h, "GET", "/painel/campanhas/1", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "vlc nos computadores com Linux") {
		t.Error("a página da campanha diz o que ela leva")
	}
	deNovoIgual(t, h, st)
}
