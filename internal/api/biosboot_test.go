package api_test

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// entradas monta a ordem da placa: "0000:disco:Windows Boot Manager".
func entradas(atual string, l ...string) *protocol.BootConfig {
	c := &protocol.BootConfig{Current: atual}
	for _, s := range l {
		p := strings.SplitN(s, ":", 3)
		kind, off := strings.CutPrefix(p[1], "-")
		c.Entries = append(c.Entries, protocol.BootEntry{ID: p[0], Kind: kind, Name: p[2], Off: off})
	}
	return c
}

const (
	bootWin = "0000:disco:Windows Boot Manager"
	bootUSB = "0003:usb:Pendrive de Teste"
	bootPXE = "0005:rede:PXE IPv4"
	bootAju = "0001:placa:Enter Setup"
)

func TestOrdemDeInicializacao(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const id = "60ef97e4-0001"
	const maq = "/painel/maquinas/" + id
	n := 0
	placa := func(c *protocol.BootConfig, caps ...string) {
		t.Helper()
		n++
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "b" + strconv.Itoa(n), OS: protocol.OSInfo{Family: "windows", Hostname: "pc-lab-02"},
			Hardware: &protocol.Hardware{Sources: []string{}, Firmware: &protocol.Firmware{Mode: protocol.FirmwareUEFI, Boot: c}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.CheckInAll(ctx, id, store.Checkin{AgentVersion: "v0.90.0", Capabilities: caps, At: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	tela := func(s string) string { return pagina(h, "GET", maq+"?aba=bios", s, nil).Body.String() }
	pede := func(rota string, form url.Values) string {
		return strings.TrimSuffix(strings.TrimPrefix(local(pagina(h, "POST", maq+"/bios/"+rota, sessaoAdmin, form)), maq+"?aba=bios&"), "#boot")
	}
	disco := func() url.Values { return url.Values{"primeiro": {"disco"}, "motivo": {"chamado 41"}} }

	placa(nil)
	if b := tela(sessaoAdmin); strings.Contains(b, `id="boot"`) {
		t.Error("agente que não lê a ordem: nada a mostrar")
	}
	if l := pede("ordem", disco()); l != "boot-erro=bloqueada" {
		t.Error(l)
	}
	placa(entradas("0000", bootUSB, bootPXE, bootWin, bootAju)) // lê, mas não anuncia que sabe mudar
	if b := tela(sessaoAdmin); !strings.Contains(b, "Tenta pen drive e rede antes do disco interno") || !strings.Contains(b, "atualize-o") || strings.Contains(b, "/bios/ordem") {
		t.Error("sem o recurso, só mostra")
	}
	if l := pede("ordem", disco()); l != "boot-erro=bloqueada" {
		t.Error(l)
	}

	placa(entradas("0000", bootUSB, bootPXE, bootWin, bootAju), protocol.CapabilityBoot)
	b := tela(sessaoAdmin)
	for _, quer := range []string{"Pôr o disco interno primeiro", "Só na próxima vez", `value="partida:0003:usb"`, "iniciou por aqui da última vez", `name="e2" value="0000:disco"`} {
		if !strings.Contains(b, quer) {
			t.Errorf("falta %q", quer)
		}
	}
	if strings.Contains(b, "partida:0001:placa") || strings.Contains(b, "O pen drive não está na lista?") {
		t.Error("a tela da BIOS não é um lugar por onde iniciar; e o pen drive está na lista")
	}
	if b := tela(sessaoTeste); !strings.Contains(b, "Windows Boot Manager") || strings.Contains(b, "/bios/ordem") || strings.Contains(b, "partida:") {
		t.Error("a leitura vê, e não muda")
	}
	if r := pagina(h, "POST", maq+"/bios/ordem", sessaoTeste, disco()); r.Code != 403 {
		t.Errorf("a leitura pediu: %d", r.Code)
	}

	// Os pedidos que não valem.
	ordem := func(l ...string) url.Values { // "0000:disco=1"
		v := url.Values{"motivo": {"chamado 41"}}
		for i, s := range l {
			ref, pos, _ := strings.Cut(s, "=")
			v.Set("e"+strconv.Itoa(i), ref)
			v.Set("p"+strconv.Itoa(i), pos)
		}
		return v
	}
	semMotivo := disco()
	semMotivo.Del("motivo")
	for quer, v := range map[string]url.Values{
		"motivo": semMotivo,
		"ordem":  ordem("0003:usb=x", "0005:rede=2", "0000:disco=3", "0001:placa=4"),
		"mudou":  ordem("0003:usb=2", "0005:rede=2", "0000:disco=1"),
		"placa":  ordem("0003:usb=2", "0005:rede=3", "0000:disco=4", "0001:placa=1"),
		"nada":   ordem("0003:usb=1", "0005:rede=2", "0000:disco=3", "0001:placa=4"),
	} {
		if l := pede("ordem", v); l != "boot-erro="+quer {
			t.Errorf("%s: %s", quer, l)
		}
	}
	if l, _ := st.Jobs(ctx, id, 5); len(l) != 0 {
		t.Fatalf("nada valia, e há %d jobs", len(l))
	}

	ultimo := int64(0)
	entregue := func() jobs.Job {
		t.Helper()
		env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
		if len(env) != 1 {
			t.Fatalf("entregues: %d", len(env))
		}
		j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), ultimo)
		if err != nil {
			t.Fatal(err)
		}
		ultimo = j.ID
		return j
	}
	// Levar a terceira ao topo é só escrever 1 nela.
	if l := pede("ordem", ordem("0003:usb=1", "0005:rede=2", "0000:disco=1", "0001:placa=4")); l != "boot=pedida&job=1" {
		t.Fatal(l)
	}
	p, err := jobs.ParseBIOSBootParams(entregue().Params)
	if err != nil || strings.Join(p.Order, " ") != "0000:disco 0003:usb 0005:rede 0001:placa" {
		t.Errorf("%+v %v", p, err)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "bios.boot.job", Limit: 1}); len(ev) == 0 || !strings.Contains(ev[0].Detail, "para: Windows Boot Manager → Pendrive de Teste") {
		t.Errorf("trilha: %+v", ev)
	}
	if l := pede("ordem", disco()); l != "boot-erro=bloqueada" {
		t.Errorf("duas ao mesmo tempo: %s", l)
	}
	// Com a mudança a caminho, iniciar só uma vez por outro lugar continua valendo.
	if b := tela(sessaoAdmin); !strings.Contains(b, "a caminho (job 1)") || !strings.Contains(b, "Só na próxima vez") {
		t.Error("a mudança a caminho")
	}

	// Gravou, e a ordem ficou: nada a avisar. Depois a BIOS a reescreve.
	if _, err := st.FinishJob(ctx, 1, jobs.StateDone, "ordem gravada", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	placa(entradas("0000", bootWin, bootUSB, bootPXE, bootAju), protocol.CapabilityBoot)
	if b := tela(sessaoAdmin); !strings.Contains(b, "O disco interno vem primeiro") || strings.Contains(b, "a ordem de agora é outra") || strings.Contains(b, "Pôr o disco interno primeiro") {
		t.Error("conforme o pedido")
	}
	placa(entradas("0000", bootUSB, bootWin, bootPXE, bootAju), protocol.CapabilityBoot)
	if b := tela(sessaoAdmin); !strings.Contains(b, "a ordem de agora é outra") {
		t.Error("a placa voltou atrás, e ninguém disse")
	}
	placa(entradas("0000", bootWin, bootPXE, bootAju), protocol.CapabilityBoot) // tiraram o pen drive: outra lista
	if b := tela(sessaoAdmin); strings.Contains(b, "a ordem de agora é outra") || !strings.Contains(b, "O pen drive não está na lista?") {
		t.Error("com outras entradas, não há o que comparar")
	}

	// Só na próxima vez.
	uma := func(alvo string) url.Values {
		return url.Values{"tela": {alvo}, "aviso": {"2"}, "ciente": {"1"}}
	}
	for alvo, quer := range map[string]string{"partida:0003:usb": "erro=parar-nao-da", "partida:dvd": "erro=parar-form", "partida:0001:placa": "erro=parar-nao-da", "partida:": "erro=parar-form"} {
		if l := pede("parar", uma(alvo)); l != quer {
			t.Errorf("%s: %s", alvo, l)
		}
	}
	if l := pede("parar", uma("partida:0005:rede")); l != "parar=partida&job=2" {
		t.Fatal(l)
	}
	rp, err := jobs.ParseRebootParams(entregue().Params)
	if alvo, ok := jobs.BootTarget(rp.Into); err != nil || !ok || alvo != "0005:rede" || !rp.Asked {
		t.Errorf("%+v %v", rp, err)
	}
	if b := pagina(h, "GET", maq+"?aba=bios&parar=partida&job=2", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "inicia uma vez por onde você escolheu") {
		t.Error("o aviso depois do pedido")
	}
}
