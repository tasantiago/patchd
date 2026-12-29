package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Por onde o parque inicia, e o disco primeiro em vários (docs/bios-inicializacao.md).
func TestInicializacaoDoParque(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const url1 = "/painel/bios/inicializacao"
	maquina := func(id, nome, fab, modo string, c *protocol.BootConfig, caps ...string) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "i" + id, OS: protocol.OSInfo{Family: "windows", Hostname: nome},
			Hardware: &protocol.Hardware{Manufacturer: fab, Sources: []string{}, Firmware: &protocol.Firmware{Mode: modo, Boot: c}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.CheckInAll(ctx, id, store.Checkin{AgentVersion: "v0.90.0", Capabilities: caps, At: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	const a, b, c, d, e, f = "aaaaaaaa-000a", "bbbbbbbb-000b", "cccccccc-000c", "dddddddd-000d", "eeeeeeee-000e", "ffffffff-000f"
	fora := entradas("0000", bootUSB, bootPXE, bootWin)
	maquina(a, "bt-a", "HP", protocol.FirmwareUEFI, fora, protocol.CapabilityBoot)
	maquina(b, "bt-b", "Dell Inc.", protocol.FirmwareUEFI, entradas("0000", bootPXE, bootWin), protocol.CapabilityBoot)
	maquina(c, "bt-c", "LENOVO", protocol.FirmwareUEFI, entradas("0000", bootWin, bootUSB), protocol.CapabilityBoot)
	maquina(d, "bt-d", "HP", protocol.FirmwareLegacy, nil, protocol.CapabilityBoot)
	maquina(e, "bt-e", "HP", protocol.FirmwareUEFI, fora) // lê, e o agente não sabe mudar
	maquina(f, "bt-f", "Apple Inc.", protocol.FirmwareUEFI, nil)

	ver := func(q, s string) string { return pagina(h, "GET", url1+q, s, nil).Body.String() }
	pg := ver("", sessaoTeste)
	for _, quer := range []string{"bt-a", "bt-b", "bt-e", "pen drive → rede → disco interno", "atualize-o", `?ver=fora"><span class="kpi-rot">Algo antes do disco</span><span class="kpi-val nivel-atencao">3</span>`,
		`?ver=disco"><span class="kpi-rot">Disco primeiro</span><span class="kpi-val nivel-ok">1</span>`} {
		if !strings.Contains(pg, quer) {
			t.Errorf("faltou %q", quer)
		}
	}
	if strings.Contains(pg, "bt-c") || strings.Contains(pg, "bt-f") || strings.Contains(pg, `id="lote"`) {
		t.Error("o certo, o Mac, e o lote para quem só lê")
	}
	if pg := ver("?ver=sem", sessaoTeste); !strings.Contains(pg, "bt-d") || !strings.Contains(pg, "modo antigo") || strings.Contains(pg, "bt-f") {
		t.Error("o modo antigo não se sabe")
	}
	digest := func(q string) string {
		if m := listaDoLote.FindStringSubmatch(ver(q+"&conferir=1", sessaoAdmin)); m != nil {
			return m[1]
		}
		return ""
	}
	envia := func(limite, lista, motivo string) string {
		return local(pagina(h, "POST", url1, sessaoAdmin, url.Values{"limite": {limite}, "lista": {lista}, "motivo": {motivo}}))
	}
	um, dez := digest("?limite=1"), digest("?limite=10")
	if um == "" || dez == "" || um == dez {
		t.Fatalf("conferência: %q %q", um, dez)
	}
	if l := envia("10", dez, ""); !strings.Contains(l, "erro=motivo") {
		t.Error(l)
	}
	if l := envia("10", um, "chamado 41"); !strings.Contains(l, "erro=mudou") {
		t.Error(l)
	}
	if r := pagina(h, "POST", url1, sessaoTeste, url.Values{"limite": {"10"}, "lista": {dez}, "motivo": {"chamado 41"}}); r.Code != http.StatusForbidden {
		t.Errorf("a leitura pediu: %d", r.Code)
	}
	for _, id := range []string{a, b, c, d, e} {
		if l, _ := st.Jobs(ctx, id, 5); len(l) != 0 {
			t.Fatalf("nada valia: %s", id)
		}
	}
	if l := envia("10", dez, "chamado 41"); l != url1+"?feitas=2&puladas=0" {
		t.Fatal(l)
	}
	env, _ := st.DeliverJobs(ctx, a, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("entregues: %d", len(env))
	}
	j, err := jobs.Verify(pub, env[0], a, time.Now().UTC(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := jobs.ParseBIOSBootParams(j.Params); err != nil || p.First != protocol.BootDisk || len(p.Order) != 0 {
		t.Errorf("%+v %v", p, err)
	}
	lote, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "bios.boot.lote", Limit: 5})
	cada, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "bios.boot.job", Limit: 5})
	if len(lote) != 1 || !strings.Contains(lote[0].Detail, "2 computador(es)") || !strings.Contains(lote[0].Detail, "chamado 41") || len(cada) != 2 || !strings.Contains(cada[0].Detail, "em lote") {
		t.Errorf("trilha: %+v %+v", lote, cada)
	}
	if pg := ver("?ver=a-caminho", sessaoAdmin); !strings.Contains(pg, "bt-a") || !strings.Contains(pg, "bt-b") {
		t.Error("a caminho")
	}
	if digest("?limite=10") != "" {
		t.Error("com pedido aberto, ninguém entra de novo")
	}
	// A que falhou espera um dia, com o motivo à vista.
	if ok, err := st.FinishJob(ctx, j.ID, jobs.StateFailed, "a placa recusou", time.Now().UTC()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if pg := ver("?conferir=1&limite=10", sessaoAdmin); !strings.Contains(pg, "a última mudança falhou") || listaDoLote.MatchString(pg) {
		t.Error("a que falhou não volta sozinha")
	}
	// A placa que desfaz: gravou, e a ordem continua outra. Insistir em lote não adianta.
	envB, _ := st.DeliverJobs(ctx, b, time.Now().UTC())
	jb, err := jobs.Verify(pub, envB[0], b, time.Now().UTC(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.FinishJob(ctx, jb.ID, jobs.StateDone, "", time.Now().UTC()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if pg := ver("?conferir=1&limite=10", sessaoAdmin); !strings.Contains(pg, "a ordem voltou a ser outra") || listaDoLote.MatchString(pg) {
		t.Error("a placa que desfaz não entra de novo no lote")
	}
}

// Um parâmetro em vários (docs/bios-config.md, seção 13), e a página que junta tudo (docs/bios.md).
func TestUmParametroEmVarios(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	caixaPriv, _ := machinebox.Generate()
	caixa, _ := machinebox.Public(caixaPriv)
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const base = "/painel/bios/parametros"
	enum := func(name, value string, possible ...string) protocol.BIOSSetting {
		return protocol.BIOSSetting{Name: name, Value: value, Kind: protocol.BIOSKindEnum, Possible: possible}
	}
	maquina := func(id, nome, modelo string, senha bool, s ...protocol.BIOSSetting) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "i" + id, OS: protocol.OSInfo{Family: "windows", Hostname: nome},
			Hardware: &protocol.Hardware{Manufacturer: "HP", Model: modelo, SerialNumber: "SER" + nome, Sources: []string{}, Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &senha, Settings: s}}}); err != nil {
			t.Fatal(err)
		}
		e := estadoTeste()
		e.BoxKey = machinebox.EncodePublic(caixa)
		if err := st.SaveHostState(ctx, id, e, "192.0.2.1"); err != nil {
			t.Fatal(err)
		}
	}
	const a, b, c, d, e = "aaaaaaaa-000a", "bbbbbbbb-000b", "cccccccc-000c", "dddddddd-000d", "eeeeeeee-000e"
	fast := func(v string) protocol.BIOSSetting { return enum("Fast Boot", v, "Disable", "Enable") }
	maquina(a, "pm-a", "EliteDesk 800 G6", false, fast("Enable"), enum("Secure Boot", "Disable", "Disable", "Enable"))
	maquina(b, "pm-b", "ProDesk 400 G7", false, fast("Enable"))
	maquina(c, "pm-c", "ProDesk 400 G7", true, fast("Enable")) // tem senha, e a guarda está desligada
	maquina(d, "pm-d", "ProDesk 400 G7", false, fast("Disable"))
	maquina(e, "pm-e", "ProDesk 400 G7", false, enum("Fast Boot", "Enable", "Enable", "Auto")) // a BIOS dela não aceita
	ver := func(q, s string) string { return pagina(h, "GET", base+q, s, nil).Body.String() }

	if r := pagina(h, "GET", base, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	pg := ver("", sessaoAdmin)
	if !strings.Contains(pg, `?cfg=fastboot"`) || !strings.Contains(pg, "na BIOS: Fast Boot") || !strings.Contains(pg, `<td class="num">5</td>`) {
		t.Error("a lista das configurações")
	}
	for _, q := range []string{"?cfg=inventada", "?cfg=" + url.QueryEscape(".*")} {
		if r := pagina(h, "GET", base+q, sessaoAdmin, nil); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", q, r.Code)
		}
	}
	if pg := ver("?cfg=fastboot&ver=disable", sessaoAdmin); !strings.Contains(pg, "pm-d") || strings.Contains(pg, ">pm-a<") || !strings.Contains(pg, "5 computadores com esta configuração") {
		t.Error("quem está em cada valor")
	}
	q := url.Values{"cfg": {"fastboot"}, "para": {"disable"}, "limite": {"50"}}
	pg = ver("?"+q.Encode(), sessaoAdmin)
	m := listaDoLote.FindStringSubmatch(pg)
	if m == nil || !strings.Contains(pg, "Aplicar em 2") || !strings.Contains(pg, "pm-c: ") || !strings.Contains(pg, "pm-e: a BIOS dele não aceita esse valor") || !strings.Contains(pg, "Ligado → Desligado") {
		t.Fatalf("conferência:\n%s", pg[strings.Index(pg, "<h1>"):])
	}
	if pg := ver("?"+q.Encode()+"&modelo="+url.QueryEscape("hp|elitedesk 800 g6"), sessaoAdmin); !strings.Contains(pg, "Aplicar em") {
		t.Error("modelo que não existe na lista: sem filtro, e a tela diz 'todos os modelos'")
	}
	envia := func(mais url.Values) string {
		f := url.Values{"lista": {m[1]}, "motivo": {"chamado 42"}}
		for k, v := range q {
			f[k] = v
		}
		for k, v := range mais {
			f[k] = v
		}
		return local(pagina(h, "POST", base, sessaoAdmin, f))
	}
	for quer, mais := range map[string]url.Values{"motivo": {"motivo": {" "}}, "mudou": {"limite": {"1"}}, "vazio": {"para": {"inventado"}}} {
		if l := envia(mais); !strings.Contains(l, "erro="+quer) {
			t.Errorf("%s: %s", quer, l)
		}
	}
	// A de risco alto só se consulta, nem por um pedido montado à mão.
	if pg := ver("?cfg=secureboot&para=enable", sessaoAdmin); !strings.Contains(pg, "só muda uma a uma") || strings.Contains(pg, `name="motivo"`) {
		t.Error("risco alto na tela")
	}
	if l := envia(url.Values{"cfg": {"secureboot"}, "para": {"enable"}}); !strings.Contains(l, "erro=vazio") {
		t.Errorf("risco alto por fora: %s", l)
	}
	if l, _ := st.Jobs(ctx, a, 5); len(l) != 0 {
		t.Fatal("nada valia")
	}
	if l := envia(nil); l != base+"?cfg=fastboot&feitas=2&puladas=0" {
		t.Fatal(l)
	}
	for _, id := range []string{a, b} {
		env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
		if len(env) != 1 {
			t.Fatalf("%s: %d", id, len(env))
		}
		j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if p, err := jobs.ParseBIOSSettingsParams(j.Params); err != nil || len(p.Changes) != 1 || p.Changes[0].Name != "Fast Boot" || p.Changes[0].Value != "Disable" {
			t.Errorf("%+v %v", p, err)
		}
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "bios.parametro.lote", Limit: 5}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "Fast Boot = Disable") || !strings.Contains(ev[0].Detail, "chamado 42") {
		t.Errorf("trilha: %+v", ev)
	}

	// A página que junta tudo.
	hub := func(q, s string) string { return pagina(h, "GET", "/painel/bios"+q, s, nil).Body.String() }
	if pg := hub("", sessaoAdmin); !strings.Contains(pg, `href="/painel/bios/parametros"`) || !strings.Contains(pg, `href="/painel/bios/lote"`) || !strings.Contains(pg, `?ver=definir">Sem senha</a></dt><dd class="nivel-atencao">4</dd>`) {
		t.Error("os quatro assuntos")
	}
	if pg := hub("", sessaoTeste); strings.Contains(pg, "/painel/bios/parametros") || strings.Contains(pg, "/painel/bios/lote") || strings.Contains(pg, "/painel/bios/padrao") || !strings.Contains(pg, `href="/painel/bios/inicializacao"`) {
		t.Error("quem só lê não vê porta que não abre")
	}
	for q, quer := range map[string]string{"pm-d": d, "SERpm-b": b, "erpm-c": c} { // o nome, a série, e um pedaço que só um tem
		if l := local(pagina(h, "GET", "/painel/bios?q="+q, sessaoTeste, nil)); l != "/painel/maquinas/"+quer+"?aba=bios" {
			t.Errorf("busca %s: %s", q, l)
		}
	}
	if pg := hub("?q=pm-", sessaoTeste); strings.Count(pg, "?aba=bios\"><b>pm-") != 5 {
		t.Error("vários: a pessoa escolhe")
	}
	if pg := hub("?q="+url.QueryEscape("<b>nada"), sessaoTeste); !strings.Contains(pg, "Nenhum computador com") || strings.Contains(pg, "<b><b>nada") {
		t.Error("ninguém, com o texto escapado")
	}
	maquina("88888888-0001", "pm-d", "ProDesk 400 G7", false) // o mesmo nome em dois registros
	if pg := hub("?q=PM-D", sessaoTeste); strings.Count(pg, "?aba=bios\"><b>pm-d") != 2 {
		t.Error("nome repetido: a pessoa escolhe")
	}
	for i := range 12 {
		maquina("99999999-00"+strconv.Itoa(10+i), "mt-"+strconv.Itoa(10+i), "X", false)
	}
	if pg := hub("?q=mt-", sessaoTeste); !strings.Contains(pg, "E mais 2") {
		t.Error("a lista tem limite")
	}
}
