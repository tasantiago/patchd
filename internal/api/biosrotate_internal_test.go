package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// bancadaBIOS: um parque com a senha da BIOS na guarda, e o relógio na mão.
type bancadaBIOS struct {
	t                *testing.T
	a                *api
	st               *store.Memory
	par              parametros
	agora            time.Time
	guardaPub, caixa []byte
}

func novaBancadaBIOS(t *testing.T) *bancadaBIOS {
	t.Helper()
	b := &bancadaBIOS{t: t, st: store.NewMemory(), par: parametros{}, agora: time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)}
	guarda, _ := machinebox.Generate()
	b.guardaPub, _ = machinebox.Public(guarda)
	b.caixa, _ = machinebox.Generate()
	_, chave, _ := jobs.GenerateKey()
	b.a = &api{store: b.st, logger: slog.New(slog.DiscardHandler), jobKey: chave, params: b.par, now: func() time.Time { return b.agora }}
	WithBIOSEscrow(guarda)(b.a)
	return b
}

func (b *bancadaBIOS) inventario(id, marca, modelo string, temSenha bool) {
	b.t.Helper()
	if _, err := b.st.SaveInventory(b.t.Context(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: fmt.Sprint(id, temSenha), OS: protocol.OSInfo{Family: "windows", Hostname: id},
		Hardware: &protocol.Hardware{Sources: []string{}, Manufacturer: marca, Model: modelo, Firmware: &protocol.Firmware{Interface: marca, AdminPassword: &temSenha}}}); err != nil {
		b.t.Fatal(err)
	}
	pub, _ := machinebox.Public(b.caixa)
	if err := b.st.SaveHostState(b.t.Context(), id, &protocol.MachineState{CollectedAt: time.Now().UTC(), BoxKey: machinebox.EncodePublic(pub), BIOSCopy: true}, "192.0.2.1"); err != nil {
		b.t.Fatal(err)
	}
}

// ficha: o computador está na bancada, com uma ficha de provisionamento aberta.
func (b *bancadaBIOS) ficha(id string) {
	b.t.Helper()
	ctx := b.t.Context()
	if _, _, err := b.st.SaveProvisionImage(ctx, provision.Image{Name: "Windows 11", OS: provision.Windows, Kind: provision.KindWindows, Edition: "Windows 11 Pro", Arch: "amd64", Active: true, UpdatedAt: b.agora, UpdatedBy: "ana"}); err != nil {
		b.t.Fatal(err)
	}
	if _, err := b.st.CreateProvisionOrder(ctx, provision.Order{ImageID: 1, ImageName: "Windows 11", MachineID: id, Hostname: id, CreatedBy: "ana", CreatedAt: b.agora}, ""); err != nil {
		b.t.Fatal(err)
	}
}

// ativa: a senha pw vale neste computador há tantos dias.
func (b *bancadaBIOS) ativa(id, modelo, pw string, dias int) store.BIOSPassword {
	b.t.Helper()
	b.inventario(id, "hp", modelo, true)
	desde := b.agora.AddDate(0, 0, -dias)
	env, _ := biospw.Seal(b.guardaPub, id, pw)
	g, _, err := b.st.CreateBIOSPassword(b.t.Context(), store.BIOSPassword{MachineID: id, Escrow: env, EscrowKeyID: b.a.escrow.id, CreatedAt: desde, CreatedBy: "ana"})
	if err != nil {
		b.t.Fatal(err)
	}
	_, _ = b.st.AttachBIOSJob(b.t.Context(), g.ID, 9000+g.ID, desde)
	if ok, err := b.st.SettleBIOSPassword(b.t.Context(), g.ID, 9000+g.ID, store.BIOSActive, "teste", desde); err != nil || !ok {
		b.t.Fatal(ok, err)
	}
	return g
}

func (b *bancadaBIOS) passada() int {
	b.t.Helper()
	// O último contato é o relógio de verdade do banco em memória: aqui, todo mundo acabou de falar.
	n, err := b.a.biosRotatePass(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	return n
}

// pendente: a senha que está a caminho deste computador.
func (b *bancadaBIOS) pendente(id string) (p store.BIOSPassword, ok bool) {
	l, _ := b.st.BIOSPasswords(b.t.Context(), id)
	for _, x := range l {
		if x.State == store.BIOSPending {
			return x, x.JobID != 0
		}
	}
	return p, false
}

func (b *bancadaBIOS) responde(id, estado string) {
	b.t.Helper()
	p, ok := b.pendente(id)
	if !ok {
		b.t.Fatalf("%s: nada a caminho", id)
	}
	if ok, err := b.st.SettleBIOSPassword(b.t.Context(), p.ID, p.JobID, estado, "teste", b.agora); err != nil || !ok {
		b.t.Fatal(ok, err)
	}
}

func TestTrocaAutomaticaPorPrazo(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	velha := b.ativa("pc-01", "ProDesk 600 G5", "abcd2345efgh", 200)
	b.ativa("pc-02", "ProDesk 600 G5", "bbcd2345efgh", 190)
	b.ativa("pc-03", "EliteDesk 800 G6", "cbcd2345efgh", 185)
	b.ativa("pc-04", "ProDesk 600 G5", "dbcd2345efgh", 20)
	if n := b.passada(); n != 0 {
		t.Fatal("nasce desligada", n)
	}
	b.par[BIOSRotateKey] = "180"
	if n := b.passada(); n != 2 {
		t.Fatal("um de cada modelo", n)
	}
	p, ok := b.pendente("pc-01")
	if !ok || p.CreatedBy != biosAutoBy {
		t.Fatalf("a mais velha vai antes: %+v", p)
	}
	if _, ok := b.pendente("pc-02"); ok {
		t.Error("o segundo do modelo espera")
	}
	j, _, _ := b.st.JobForMachine(t.Context(), "pc-01", p.JobID)
	var payload jobs.Job
	_ = json.Unmarshal([]byte(j.Payload), &payload)
	q, err := jobs.ParseBIOSPasswordParams(payload.Params)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(q.Current)
	if hoje, err := machinebox.Open(b.caixa, machinebox.PurposeBIOSCurrent, raw); err != nil || string(hoje) != "abcd2345efgh" {
		t.Errorf("a de hoje sai da guarda: %v", err)
	}
	if ev, _ := b.st.AuditEvents(t.Context(), store.AuditFilter{Action: "bios.senha.gravar"}); len(ev) != 2 || ev[0].Username != "patchd" || !strings.Contains(ev[0].Detail, dueAge) {
		t.Errorf("trilha: %+v", ev)
	}
	if n := b.passada(); n != 0 {
		t.Error("com o primeiro a caminho, ninguém mais do modelo", n)
	}
	b.responde("pc-01", store.BIOSActive)
	if l, _, _ := b.st.BIOSPasswordByID(t.Context(), velha.ID); l.State != store.BIOSReplaced {
		t.Errorf("a velha sai: %s", l.State)
	}
	if n := b.passada(); n != 1 {
		t.Error("com o primeiro certo, vai o segundo; o de 20 dias, não", n)
	}
	if _, ok := b.pendente("pc-04"); ok {
		t.Error("trocou a de 20 dias")
	}
}

func TestTrocaAutomaticaPara(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.par[BIOSRotateKey] = "90"
	b.ativa("pc-01", "ProDesk 600 G5", "abcd2345efgh", 200)
	b.ativa("pc-02", "ProDesk 600 G5", "bbcd2345efgh", 190)
	b.ativa("pc-03", "EliteDesk 800 G6", "cbcd2345efgh", 185)
	b.passada()
	b.responde("pc-01", store.BIOSFailed)
	b.responde("pc-03", store.BIOSActive)
	if n := b.passada(); n != 0 {
		t.Error("a primeira errada para o modelo", n)
	}
	l, _ := b.st.BIOSHolds(t.Context(), store.BIOSAutoPassword)
	if len(l) != 1 || !strings.Contains(l[0].Scope, "ProDesk 600 G5") || !l[0].On() {
		t.Fatalf("%+v", l)
	}
	if ev, _ := b.st.AuditEvents(t.Context(), store.AuditFilter{Action: "bios.auto.parar"}); len(ev) != 1 {
		t.Errorf("um aviso só: %d", len(ev))
	}
	b.passada()
	if ev, _ := b.st.AuditEvents(t.Context(), store.AuditFilter{Action: "bios.auto.parar"}); len(ev) != 1 {
		t.Errorf("o aviso se repete: %d", len(ev))
	}
	b.agora = b.agora.Add(time.Minute)
	if _, err := b.st.ResumeBIOSAuto(t.Context(), store.BIOSAutoPassword, l[0].Scope, "ana", b.agora); err != nil {
		t.Fatal(err)
	}
	if n := b.passada(); n != 1 {
		t.Fatal("solta, continua com o outro", n)
	}
	if _, ok := b.pendente("pc-01"); ok {
		t.Error("a senha que a BIOS recusou não é tentada de novo")
	}
	if _, ok := b.pendente("pc-02"); !ok {
		t.Error("era a vez do pc-02")
	}
}

func TestTrocaAutomaticaDepoisDeVista(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	g := b.ativa("pc-01", "ProDesk 600 G5", "abcd2345efgh", 400)
	if err := b.st.MarkBIOSRevealed(t.Context(), g.ID, "ana", b.agora.Add(-3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.par[BIOSRotateKey] = "90"
	if n := b.passada(); n != 0 {
		t.Error("vencida, mas vista há 3 horas: alguém pode estar na frente dela", n)
	}
	b.par[BIOSRotateSeenKey] = "24"
	if err := b.st.MarkBIOSRevealed(t.Context(), g.ID, "ana", b.agora.Add(-23*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := b.passada(); n != 0 {
		t.Error("ainda no prazo de quem viu", n)
	}
	if err := b.st.MarkBIOSRevealed(t.Context(), g.ID, "ana", b.agora.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := b.passada(); n != 1 {
		t.Error("passou do prazo", n)
	}
}

func TestTrocaAutomaticaDeQuemEstaSem(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.inventario("pc-01", "hp", "ProDesk 600 G5", false)
	b.ativa("pc-02", "EliteDesk 800 G6", "bbcd2345efgh", 10)
	b.inventario("pc-02", "hp", "EliteDesk 800 G6", false) // alguém a tirou
	b.par[BIOSRotateKey] = "90"
	if n := b.passada(); n != 0 {
		t.Error("sem o parâmetro, ninguém ganha a primeira", n)
	}
	b.par[BIOSRotateNewKey] = "1"
	if n := b.passada(); n != 2 {
		t.Error("o novo e o que a perdeu", n)
	}
}

func TestQuemATrocaAutomaticaNaoToca(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.par[BIOSRotateKey] = "90"
	b.ativa("pc-01", "A", "abcd2345efgh", 200)
	b.ativa("pc-02", "B", "bbcd2345efgh", 200)
	b.ativa("pc-03", "C", "cbcd2345efgh", 200)
	b.ativa("pc-04", "D", "dbcd2345efgh", 200)
	ctx := t.Context()
	// pc-01: na bancada, com uma ficha aberta.
	b.ficha("pc-01")
	// pc-02: uma mudança de parâmetro a caminho, que leva a senha de hoje.
	if _, err := jobs.Issue(ctx, b.st, b.a.jobKey, jobs.Request{MachineID: "pc-02", Type: jobs.TypeBIOSSettings, TTL: time.Hour, By: "ana",
		Params: json.RawMessage(`{"vendor":"hp","box_key":"` + strings.Repeat("a", 12) + `","changes":[{"name":"Wake On LAN","value":"Enable"}]}`)}, b.agora); err != nil {
		t.Fatal(err)
	}
	// pc-03: alguém preparou uma senha agora há pouco.
	env, _ := biospw.Seal(b.guardaPub, "pc-03", "mmcd2345efgh")
	if _, _, err := b.st.CreateBIOSPassword(ctx, store.BIOSPassword{MachineID: "pc-03", Escrow: env, EscrowKeyID: b.a.escrow.id, CreatedAt: b.agora.Add(-time.Hour), CreatedBy: "rui"}); err != nil {
		t.Fatal(err)
	}
	if n := b.passada(); n != 1 {
		t.Error("só o pc-04", n)
	}
	if _, ok := b.pendente("pc-04"); !ok {
		t.Error("era a vez do pc-04")
	}
	// O job que venceu sem chegar devolve a senha; a mesma vai de novo um dia depois, e não na passada seguinte.
	p, _ := b.pendente("pc-04")
	if ok, err := b.st.SettleBIOSPassword(ctx, p.ID, p.JobID, store.BIOSPending, "o job venceu", b.agora); err != nil || !ok {
		t.Fatal(ok, err)
	}
	r, err := b.a.biosRotationNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	quer := map[string]string{"pc-01": "ficha", "pc-02": "", "pc-03": "alguém preparou", "pc-04": "não chegou à BIOS"}
	for _, d := range r.Due {
		if q := quer[d.plan.row.MachineID]; q == "" && d.Wait != "" || !strings.Contains(d.Wait, q) {
			t.Errorf("%s: %q", d.plan.row.MachineID, d.Wait)
		}
	}
	if len(r.Due) != 4 || r.Gate.Left() != biosAutoLimit-1 && r.Gate.Left() != biosAutoLimit {
		t.Errorf("%d %d", len(r.Due), r.Gate.Left())
	}
	// Quem não fala com o servidor espera: o prazo do job venceria.
	b.agora = b.agora.Add(3 * time.Hour)
	if n := b.passada(); n != 0 {
		t.Error("mandou a um computador calado", n)
	}
}

// A senha que o próprio administrador conferiu na BIOS volta a poder ser trocada.
func TestAnteriorConferidaVoltaAoLote(t *testing.T) {
	b := novaBancadaBIOS(t)
	b.agora = time.Now().UTC()
	b.par[BIOSRotateKey] = "90"
	b.ativa("pc-01", "A", "abcd2345efgh", 200)
	b.passada()
	b.responde("pc-01", store.BIOSUncertain)
	p, _ := b.st.BIOSPasswords(t.Context(), "pc-01")
	if ok, err := b.st.ResolveBIOSPassword(t.Context(), p[0].ID, false, biosCheckedBy+"ana: a anterior continua valendo", b.agora); err != nil || !ok {
		t.Fatal(ok, err)
	}
	r, err := b.a.biosRotationNow(t.Context())
	if err != nil || len(r.Due) != 1 || r.Due[0].Wait != "" {
		t.Fatalf("%+v %v", r.Due, err)
	}
	if why := r.Gate.Why(r.Due[0].Model); why != biosauto.WhyModel {
		t.Error("mas o modelo espera alguém mandar continuar:", why)
	}
}
