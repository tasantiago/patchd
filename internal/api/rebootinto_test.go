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
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// docs/bios-config.md, seção 11: o computador reinicia e para na tela da BIOS. Só oferece o que a máquina sabe fazer, pede que haja alguém na frente dela,
// e o job vale por pouco tempo.
func TestReiniciarNaTelaDaBIOS(t *testing.T) {
	pub, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const id = "60ef97e4-0001"
	const maq = "/painel/maquinas/" + id
	n := 0
	maquina := func(familia, modo string, caps ...string) {
		t.Helper()
		n++
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "i" + strconv.Itoa(n), OS: protocol.OSInfo{Family: familia, Hostname: "pc-lab-02"},
			Hardware: &protocol.Hardware{Sources: []string{}, Firmware: &protocol.Firmware{Mode: modo}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.CheckInAll(ctx, id, store.Checkin{AgentVersion: "v0.90.0", Capabilities: caps, At: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	tela := func(s string) string { return pagina(h, "GET", maq+"?aba=bios", s, nil).Body.String() }
	pede := func(form url.Values) string {
		return strings.TrimPrefix(local(pagina(h, "POST", maq+"/bios/parar", sessaoAdmin, form)), maq+"?aba=bios&")
	}
	certo := func(tela string) url.Values {
		return url.Values{"tela": {tela}, "aviso": {"5"}, "ciente": {"1"}}
	}
	const bios, shift = `name="tela" value="bios"`, "segure <b>Shift</b>"

	maquina("windows", protocol.FirmwareUEFI)
	if b := tela(sessaoAdmin); strings.Contains(b, bios) || !strings.Contains(b, "o agente desta máquina ainda não sabe fazer isso") {
		t.Error("agente anterior: sem botão, e com o motivo")
	}
	if l := pede(certo("bios")); l != "erro=parar-nao-da" {
		t.Errorf("agente anterior: %s", l)
	}
	maquina("darwin", "", protocol.CapabilityMacRestart)
	if b := tela(sessaoAdmin); strings.Contains(b, `id="parar"`) {
		t.Error("num Mac não há o que mostrar")
	}
	if l := pede(certo("bios")); l != "erro=parar-nao-da" {
		t.Errorf("Mac: %s", l)
	}
	// Em modo antigo, a placa não recebe recado.
	maquina("windows", protocol.FirmwareLegacy, protocol.CapabilityRestartInto)
	if b := tela(sessaoAdmin); strings.Contains(b, `id="parar"`) {
		t.Error("modo antigo")
	}
	if l := pede(certo("bios")); l != "erro=parar-nao-da" {
		t.Errorf("modo antigo: %s", l)
	}
	maquina("linux", protocol.FirmwareUEFI, protocol.CapabilityRestartInto)
	if b := tela(sessaoAdmin); !strings.Contains(b, bios) || strings.Contains(b, shift) {
		t.Error("no Linux, sem a dica do Windows")
	}

	maquina("windows", protocol.FirmwareUEFI, protocol.CapabilityRestartInto)
	if b := tela(sessaoAdmin); !strings.Contains(b, bios) || !strings.Contains(b, shift) || strings.Contains(b, "protegido pelo BitLocker") {
		t.Error("Windows em UEFI")
	}
	if b := tela(sessaoTeste); strings.Contains(b, `id="parar"`) {
		t.Error("a leitura não reinicia ninguém")
	}
	sim := true
	if err := st.SavePosture(ctx, store.MachinePosture{MachineID: id, Data: protocol.Posture{OS: "windows", Volumes: []protocol.PostureVolume{{Mount: "C:", System: true, Encrypted: &sim}}}, SeenAt: time.Now().UTC()}, nil); err != nil {
		t.Fatal(err)
	}
	if b := tela(sessaoAdmin); !strings.Contains(b, "protegido pelo BitLocker") {
		t.Error("com o disco cifrado, falta o aviso da chave de recuperação")
	}

	for caso, muda := range map[string]func(url.Values){
		"parar-ciente": func(v url.Values) { v.Del("ciente") },
		"parar-form":   func(v url.Values) { v.Set("aviso", "7") },
	} {
		v := certo("bios")
		muda(v)
		if l := pede(v); l != "erro="+caso {
			t.Errorf("%s: %s", caso, l)
		}
	}
	if l := pede(certo("disco")); l != "erro=parar-form" {
		t.Errorf("tela inventada: %s", l)
	}
	if l, _ := st.Jobs(ctx, id, 5); len(l) != 0 {
		t.Fatalf("nada foi pedido, e há %d jobs", len(l))
	}
	if r := pagina(h, "POST", maq+"/bios/parar", sessaoTeste, certo("bios")); r.Code != 403 {
		t.Errorf("a leitura pediu: %d", r.Code)
	}

	if l := pede(certo("bios")); l != "parar=bios&job=1" {
		t.Fatalf("o pedido: %s", l)
	}
	l, _ := st.Jobs(ctx, id, 5)
	if len(l) != 1 || l[0].Type != jobs.TypeReboot || l[0].NotAfter.After(time.Now().Add(21*time.Minute)) {
		t.Fatalf("o job: %+v", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar", Limit: 1}); len(ev) == 0 || !strings.Contains(ev[0].Detail, "para na tela da BIOS") {
		t.Errorf("trilha: %+v", ev)
	}
	env, _ := st.DeliverJobs(ctx, id, time.Now().UTC())
	if len(env) != 1 {
		t.Fatalf("entregues: %d", len(env))
	}
	j, err := jobs.Verify(pub, env[0], id, time.Now().UTC(), 0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := jobs.ParseRebootParams(j.Params)
	if err != nil || p.Into != jobs.RebootIntoBIOS || !p.Asked || p.DelayMinutes != 5 {
		t.Errorf("os parâmetros: %+v %v", p, err)
	}
	if b := pagina(h, "GET", maq+"?aba=bios&parar=bios&job=1", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "reinicia e para na tela da BIOS") {
		t.Error("o aviso depois do pedido")
	}
	if l := pede(certo("opcoes")); l != "erro=parar-form" {
		t.Errorf("as opções do Windows não existem mais: %s", l)
	}
	if l := pede(certo("bios")); l != "erro=reinicio-aberto&job=1" {
		t.Errorf("dois ao mesmo tempo: %s", l)
	}

	// A página estava aberta, e o computador saiu do parque: quem pede lê o motivo, e não "erro interno".
	if _, err := st.FinishJob(ctx, 1, jobs.StateDone, "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RetireMachine(ctx, id, "teste", "admin"); err != nil {
		t.Fatal(err)
	}
	if r := pagina(h, "POST", maq+"/bios/parar", sessaoAdmin, certo("bios")); r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "foi aposentado ou não existe mais no patchd: nada foi pedido") {
		t.Errorf("aposentado: %d %s", r.Code, r.Body)
	}
}
