package api_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// parqueBIOS: computadores com a senha da BIOS na guarda.
type parqueBIOS struct {
	t                     *testing.T
	h                     http.Handler
	st                    *store.Memory
	guardaPriv, guardaPub []byte
	caixaPriv, caixaPub   []byte
	jobPriv               ed25519.PrivateKey
}

func novoParqueBIOS(t *testing.T, opts ...api.Option) *parqueBIOS {
	t.Helper()
	p := &parqueBIOS{t: t}
	p.guardaPriv, _ = machinebox.Generate()
	p.guardaPub, _ = machinebox.Public(p.guardaPriv)
	p.caixaPriv, _ = machinebox.Generate()
	p.caixaPub, _ = machinebox.Public(p.caixaPriv)
	_, p.jobPriv, _ = jobs.GenerateKey()
	p.h, p.st, _ = ambientePaginas(t, append([]api.Option{api.WithBIOSEscrow(p.guardaPriv), api.WithJobKey(p.jobPriv)}, opts...)...)
	return p
}

// inventario: o que a BIOS diz de si agora.
func (p *parqueBIOS) inventario(id, marca string, temSenha bool) {
	p.t.Helper()
	if _, err := p.st.SaveInventory(context.Background(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: id + time.Now().String(), OS: protocol.OSInfo{Family: "windows", Hostname: "pc-" + id[:4]},
		Hardware: &protocol.Hardware{Sources: []string{}, Firmware: &protocol.Firmware{Interface: marca, AdminPassword: &temSenha}}}); err != nil {
		p.t.Fatal(err)
	}
}

// computador entra no parque com a senha pw ativa na guarda, gravada em desde.
func (p *parqueBIOS) computador(id, marca, pw string, desde time.Time) store.BIOSPassword {
	p.t.Helper()
	ctx := context.Background()
	p.inventario(id, marca, true)
	e := estadoTeste()
	e.BoxKey, e.BIOSCopy = machinebox.EncodePublic(p.caixaPub), true
	if err := p.st.SaveHostState(ctx, id, e, "192.0.2.1"); err != nil {
		p.t.Fatal(err)
	}
	env, _ := biospw.Seal(p.guardaPub, id, pw)
	g, _, err := p.st.CreateBIOSPassword(ctx, store.BIOSPassword{MachineID: id, Escrow: env, EscrowKeyID: machinebox.KeyID(p.guardaPub), CreatedAt: desde, CreatedBy: "ana"})
	if err != nil {
		p.t.Fatal(err)
	}
	if _, err := p.st.AttachBIOSJob(ctx, g.ID, 9000+g.ID, desde); err != nil {
		p.t.Fatal(err)
	}
	if ok, err := p.st.SettleBIOSPassword(ctx, g.ID, 9000+g.ID, store.BIOSActive, "teste", desde); err != nil || !ok {
		p.t.Fatal(ok, err)
	}
	return g
}

// ultimoJob: a gravação de senha pedida a este computador; ok falso: nenhuma. atual: a senha de hoje que vai nela.
func (p *parqueBIOS) ultimoJob(id string) (job store.JobRow, atual string, ok bool) {
	p.t.Helper()
	l, _ := p.st.Jobs(context.Background(), id, 1)
	if len(l) == 0 {
		return job, "", false
	}
	job, _, _ = p.st.JobForMachine(context.Background(), id, l[0].ID)
	var payload jobs.Job
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		p.t.Fatal(err)
	}
	q, err := jobs.ParseBIOSPasswordParams(payload.Params)
	if err != nil {
		p.t.Fatal(err)
	}
	if q.Current == "" {
		return job, "", true
	}
	raw, _ := base64.StdEncoding.DecodeString(q.Current)
	pw, err := machinebox.Open(p.caixaPriv, machinebox.PurposeBIOSCurrent, raw)
	if err != nil {
		p.t.Fatal(err)
	}
	return job, string(pw), true
}

// lote confere e manda o lote f. Vazio: não havia ninguém nele.
func (p *parqueBIOS) lote(f url.Values) string {
	p.t.Helper()
	const lote = "/painel/bios/lote"
	pg := pagina(p.h, "GET", lote+"?"+f.Encode(), sessaoAdmin, nil).Body.String()
	m := listaDoLote.FindStringSubmatch(pg)
	if m == nil {
		return ""
	}
	f.Set("lista", m[1])
	f.Set("motivo", "chamado 4810, conferência do parque")
	return local(pagina(p.h, "POST", lote, sessaoAdmin, f))
}

// Alguém tirou a senha na tela da BIOS: o painel não pode dizer que ela continua valendo.
func TestSenhaQueSumiuDaBIOS(t *testing.T) {
	const id = "60ef97e4-0001"
	p := novoParqueBIOS(t)
	p.computador(id, "hp", "abcd2345efgh", time.Now().Add(-48*time.Hour))
	hub := func() string { return pagina(p.h, "GET", "/painel/bios", sessaoAdmin, nil).Body.String() }
	if pg := hub(); !strings.Contains(pg, `ver=guarda">Com a senha guardada`) || strings.Contains(pg, `ver=sumiu">`) {
		t.Fatal("com a senha na BIOS, ela conta como guardada")
	}
	p.inventario(id, "hp", false)
	if pg := hub(); strings.Contains(pg, `ver=guarda">Com a senha guardada`) || !strings.Contains(pg, `ver=sumiu">Tinha senha, e hoje está sem`) {
		t.Error("sem a senha na BIOS, o controle avisa")
	}
	if pg := pagina(p.h, "GET", "/painel/maquinas/"+id+"?aba=bios", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "Esta BIOS está sem senha") {
		t.Error("e o cartão do computador também")
	}
	if l := p.lote(url.Values{"sit": {"sumiu"}, "limite": {"50"}}); !strings.HasSuffix(l, "?feitas=1&puladas=0") {
		t.Fatal(l)
	}
	if _, atual, ok := p.ultimoJob(id); !ok || atual != "" {
		t.Errorf("é uma definição: a BIOS não tem senha de hoje (%q, %v)", atual, ok)
	}
}

// Quem não quer a troca automática troca em lote as mais velhas, com a da guarda como a de hoje.
func TestTrocaEmLotePelaIdade(t *testing.T) {
	const velha, nova = "60ef97e4-0001", "7aa604f7-0002"
	ctx := context.Background()
	p := novoParqueBIOS(t)
	g := p.computador(velha, "hp", "abcd2345efgh", time.Now().AddDate(0, 0, -200))
	p.computador(nova, "hp", "wxyz6789mnpq", time.Now().AddDate(0, 0, -20))
	f := url.Values{"sit": {"guarda"}, "idade": {"180"}, "limite": {"50"}}
	if l := p.lote(f); !strings.HasSuffix(l, "?feitas=1&puladas=0") {
		t.Fatal(l)
	}
	j, atual, ok := p.ultimoJob(velha)
	if !ok || atual != "abcd2345efgh" {
		t.Errorf("a de hoje sai da guarda: %q", atual)
	}
	if _, _, ok := p.ultimoJob(nova); ok {
		t.Error("a de 20 dias fica como está")
	}
	if ev, _ := p.st.AuditEvents(ctx, store.AuditFilter{Action: "bios.senha.lote"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "1 com a da guarda há 180 dias ou mais") {
		t.Errorf("trilha: %+v", ev)
	}
	// A BIOS recusou a senha da guarda: ela não é a que vale, e repetir trava a placa.
	if ok, err := p.st.SettleBIOSPassword(ctx, g.ID+2, j.ID, store.BIOSFailed, "senha errada", time.Now()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	f = url.Values{"sit": {"guarda"}, "falhas": {"1"}, "limite": {"50"}, "idade": {"90"}}
	if l := p.lote(f); l != "" {
		t.Error("a recusada volta ao lote: " + l)
	}
}
