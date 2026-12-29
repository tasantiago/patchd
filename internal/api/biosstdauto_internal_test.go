package api

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// hp põe no parque um HP sem senha na BIOS, com o Wake on LAN neste valor.
func (b *bancadaBIOS) hp(id, modelo, wake string) {
	b.t.Helper()
	sem := false
	if _, err := b.st.SaveInventory(b.t.Context(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: fmt.Sprint(id, wake, b.agora), OS: protocol.OSInfo{Family: "windows", Hostname: id},
		Hardware: &protocol.Hardware{Sources: []string{}, Manufacturer: "hp", Model: modelo, Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &sem,
			Settings: []protocol.BIOSSetting{{Name: "Wake On LAN", Kind: protocol.BIOSKindEnum, Value: wake, Possible: []string{"Disable", "Boot to Hard Drive"}}}}}}); err != nil {
		b.t.Fatal(err)
	}
	pub, _ := machinebox.Public(b.caixa)
	if err := b.st.SaveHostState(b.t.Context(), id, &protocol.MachineState{CollectedAt: time.Now().UTC(), BoxKey: machinebox.EncodePublic(pub), BIOSCopy: true}, "192.0.2.1"); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bancadaBIOS) padrao() int {
	b.t.Helper()
	n, err := b.a.biosStdAutoPass(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	return n
}

// ultimo: o último pedido de mudança deste computador.
func (b *bancadaBIOS) ultimo(id string) store.JobRow {
	b.t.Helper()
	l, _ := b.st.Jobs(b.t.Context(), id, 50)
	var out store.JobRow
	for _, j := range l {
		if j.Type == jobs.TypeBIOSSettings && j.ID > out.ID {
			out = j
		}
	}
	return out
}

func (b *bancadaBIOS) termina(id, estado string) {
	b.t.Helper()
	j := b.ultimo(id)
	if jobs.Final(j.State) || j.ID == 0 {
		b.t.Fatalf("%s: nada a caminho", id)
	}
	if ok, err := b.st.FinishJob(b.t.Context(), j.ID, estado, "teste", b.agora); err != nil || !ok {
		b.t.Fatal(ok, err)
	}
}

func (b *bancadaBIOS) espera(id string) string {
	b.t.Helper()
	plans, err := b.a.biosStdPlans(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	r, err := b.a.biosStdAutoNow(b.t.Context(), plans)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, d := range r.Due {
		if d.target.plan.lote.row.MachineID == id {
			return d.Wait
		}
	}
	return "fora da fila"
}

func TestPadraoAutomatico(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.hp("pc-01", "ProDesk 600 G5", "Disable")
	b.hp("pc-02", "ProDesk 600 G5", "Disable")
	b.hp("pc-03", "EliteDesk 800 G6", "Disable")
	b.hp("pc-04", "EliteDesk 800 G6", "Boot to Hard Drive")
	if n := b.padrao(); n != 0 {
		t.Fatal("nasce desligado", n)
	}
	b.par[BIOSStdAutoKey] = biosstd.GoalUSBBoot
	if n := b.padrao(); n != 0 {
		t.Fatal("só o objetivo marcado", n)
	}
	b.par[BIOSStdAutoKey] = biosstd.GoalWake
	if n := b.padrao(); n != 2 {
		t.Fatal("um de cada modelo", n)
	}
	if j := b.ultimo("pc-01"); j.CreatedBy != biosStdAutoBy {
		t.Errorf("%+v", j)
	}
	if n := b.padrao(); n != 0 {
		t.Error("espera a resposta do primeiro", n)
	}
	b.termina("pc-01", jobs.StateDone)
	b.termina("pc-03", jobs.StateFailed)
	if n := b.padrao(); n != 1 || b.ultimo("pc-02").ID == 0 {
		t.Error("com o primeiro certo, vai o outro do modelo", n)
	}
	l, _ := b.st.BIOSHolds(t.Context(), store.BIOSAutoStandard)
	if len(l) != 1 || !strings.Contains(l[0].Scope, "EliteDesk 800 G6") {
		t.Fatalf("o modelo que falhou para: %+v", l)
	}
	if s, _ := b.st.BIOSHolds(t.Context(), store.BIOSAutoPassword); len(s) != 0 {
		t.Error("a parada do padrão não para a troca das senhas")
	}
	if ev, _ := b.st.AuditEvents(t.Context(), store.AuditFilter{Action: "bios.config.job"}); len(ev) != 3 || ev[0].Username != "patchd" || !strings.Contains(ev[0].Detail, "Wake On LAN") {
		t.Errorf("trilha: %+v", ev)
	}
	// Mesmo solto, quem recusou não é tentado de novo sem uma pessoa.
	b.agora = b.agora.Add(25 * time.Hour)
	if _, err := b.st.ResumeBIOSAuto(t.Context(), store.BIOSAutoStandard, l[0].Scope, "ana", b.agora); err != nil {
		t.Fatal(err)
	}
	if w := b.espera("pc-03"); !strings.Contains(w, "a última alteração falhou") {
		t.Error(w)
	}
}

// A BIOS que aceita e não muda não recebe o mesmo pedido toda semana; a que alguém mudou de volta recebe, até três vezes.
func TestPadraoAutomaticoNaoInsiste(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.par[BIOSStdAutoKey] = biosstd.GoalWake
	b.hp("pc-01", "ProDesk 600 G5", "Disable")
	if b.padrao() != 1 {
		t.Fatal("o primeiro pedido")
	}
	b.termina("pc-01", jobs.StateDone)
	if w := b.espera("pc-01"); w != "fora da fila" {
		t.Error("nos primeiros dias, espera o reinício:", w)
	}
	inicio := b.agora
	passa := func(d time.Duration) { // os pedidos são do relógio do teste, e o último contato, do de verdade
		b.agora = inicio.Add(d)
		b.st.SetClock(func() time.Time { return b.agora })
		b.hp("pc-01", "ProDesk 600 G5", "Disable")
	}
	passa(8 * 24 * time.Hour)
	if w := b.espera("pc-01"); !strings.Contains(w, "continua com o valor antigo") {
		t.Fatal("aceitou e não mudou:", w)
	}
	desfaz := func() {
		_ = b.st.AddBIOSChanges(t.Context(), "pc-01", b.agora, []bioschange.Change{{Name: "Wake On LAN", From: "Boot to Hard Drive", To: "Disable", Cause: bioschange.Outside}})
	}
	desfaz()
	for i := range 2 {
		if n := b.padrao(); n != 1 {
			t.Fatal("alguém mudou de volta: corrige", i, n, b.espera("pc-01"))
		}
		b.termina("pc-01", jobs.StateDone)
		passa(time.Duration(16+8*i) * 24 * time.Hour)
		desfaz()
	}
	if w := b.espera("pc-01"); !strings.Contains(w, "3 vezes em 30 dias") {
		t.Error("na quarta, alguém precisa ver:", w)
	}
}

// O cartão diz quem vai e quem espera, e a parada só sai com o motivo de uma pessoa.
func TestPadraoAutomaticoNaPagina(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.hp("pc-01", "ProDesk 600 G5", "Disable")
	ana := panel.Session{Username: "ana", Role: panel.RoleAdmin}
	pagina := func() string {
		w := httptest.NewRecorder()
		b.a.biosStdPage(w, httptest.NewRequest("GET", padraoBase, nil), ana)
		return w.Body.String()
	}
	if pg := pagina(); !strings.Contains(pg, `id="automatico"`) || !strings.Contains(pg, "só volta quando alguém monta um lote") {
		t.Error("desligado")
	}
	b.par[BIOSStdAutoKey] = biosstd.GoalWake
	if pg := pagina(); !strings.Contains(pg, "vai na próxima passada") {
		t.Error("diz quem vai")
	}
	b.padrao()
	b.termina("pc-01", jobs.StateFailed)
	b.padrao()
	if pg := pagina(); !strings.Contains(pg, "Parado em HP ProDesk 600 G5") || !strings.Contains(pg, "Nada a pedir agora") {
		t.Error("diz que parou, e que quem falhou há pouco está na contagem")
	}
	l, _ := b.st.BIOSHolds(t.Context(), store.BIOSAutoStandard)
	if len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	b.agora = b.agora.Add(time.Minute)
	solta := func(motivo string) string {
		r := httptest.NewRequest("POST", padraoBase+"/continuar", strings.NewReader(url.Values{"escopo": {l[0].Scope}, "motivo": {motivo}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		b.a.biosStdResumeAction(w, r, ana)
		return w.Header().Get("Location")
	}
	if u := solta("x"); u != padraoBase+"?erro=motivo" {
		t.Error("sem motivo", u)
	}
	if h, _ := b.st.BIOSHolds(t.Context(), store.BIOSAutoStandard); !h[0].On() {
		t.Error("continua parado")
	}
	if u := solta("placa trocada, chamado 123"); u != padraoBase+"?continua=1" {
		t.Error(u)
	}
	if u := solta("placa trocada, chamado 123"); u != padraoBase+"?erro=solta" {
		t.Error("de novo", u)
	}
	if strings.Contains(pagina(), "Parado em") {
		t.Error("soltou")
	}
	if ev, _ := b.st.AuditEvents(t.Context(), store.AuditFilter{Action: "bios.auto.continuar"}); len(ev) != 1 || ev[0].Username != "ana" || !strings.Contains(ev[0].Detail, "chamado 123") {
		t.Errorf("trilha: %+v", ev)
	}
}

// Quem está na bancada, com ficha aberta, é do provisionamento.
func TestPadraoAutomaticoEsperaAFicha(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.par[BIOSStdAutoKey] = biosstd.GoalWake
	b.hp("pc-01", "ProDesk 600 G5", "Disable")
	b.ficha("pc-01")
	if n := b.padrao(); n != 0 {
		t.Error("com ficha aberta, não mexe", n)
	}
	if w := b.espera("pc-01"); !strings.Contains(w, "ficha de provisionamento") {
		t.Error(w)
	}
}

// O que uma pessoa decidiu pelo painel vale mais que o automático: a tarefa cancelada não volta em seguida, e a mudança contrária ao padrão fica uma semana.
func TestPadraoAutomaticoRespeitaAPessoa(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.st.SetClock(func() time.Time { return b.agora })
	b.par[BIOSStdAutoKey] = biosstd.GoalWake
	b.hp("pc-01", "ProDesk 600 G5", "Disable")
	b.padrao()
	if ok, err := b.st.CancelJob(t.Context(), b.ultimo("pc-01").ID, "ana"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	b.agora = b.agora.Add(10 * time.Minute)
	if n := b.padrao(); n != 0 {
		t.Error("cancelada por uma pessoa, não volta em seguida")
	}
	if w := b.espera("pc-01"); !strings.Contains(w, "cancelou") {
		t.Error(w)
	}

	b.hp("pc-02", "EliteDesk 800 G6", "Boot to Hard Drive")
	facts, err := b.a.biosFacts(t.Context(), "pc-02")
	if err != nil {
		t.Fatal(err)
	}
	job, err := b.a.issueBIOSSettings(t.Context(), "pc-02", facts, nil, []biosconfig.Change{{Name: "Wake On LAN", Value: "Disable"}}, "ana")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := b.st.FinishJob(t.Context(), job, jobs.StateDone, "", b.agora); err != nil || !ok {
		t.Fatal(ok, err)
	}
	b.agora = b.agora.Add(time.Hour)
	b.hp("pc-02", "EliteDesk 800 G6", "Disable")
	if n := b.padrao(); n != 0 {
		t.Error("ana acabou de pedir o contrário")
	}
	if w := b.espera("pc-02"); !strings.Contains(w, "pediu o contrário pelo painel") {
		t.Error(w)
	}
	b.agora = b.agora.Add(8 * 24 * time.Hour)
	b.hp("pc-02", "EliteDesk 800 G6", "Disable")
	if w := b.espera("pc-02"); w != "" {
		t.Error("uma semana depois, volta ao padrão:", w)
	}
}
