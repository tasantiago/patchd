package api_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/escrowcopy"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

var impressoes atomic.Int64

// novaImpressao: um inventário diferente a cada chamada. A hora não serve: no Windows o relógio anda aos saltos, e dois seguidos saem iguais.
func novaImpressao() string { return "teste-" + strconv.FormatInt(impressoes.Add(1), 10) }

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
	if _, err := p.st.SaveInventory(context.Background(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: novaImpressao(), OS: protocol.OSInfo{Family: "windows", Hostname: "pc-" + id[:4]},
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

// A página da rotação diz quem vai, quem espera e por quê; e a parada só sai com motivo e trilha.
func TestPaginaDaRotacao(t *testing.T) {
	ctx := context.Background()
	par := parametrosFixos{api.BIOSRotateKey: "0"}
	p := novoParqueBIOS(t, api.WithSettings(par))
	p.computador("60ef97e4-0001", "hp", "abcd2345efgh", time.Now().AddDate(0, 0, -200))
	p.computador("7aa604f7-0002", "hp", "wxyz6789mnpq", time.Now().AddDate(0, 0, -190))
	pg := func(q string) string {
		r := pagina(p.h, "GET", "/painel/bios/rotacao"+q, sessaoAdmin, nil)
		if r.Code != http.StatusOK {
			t.Fatal(r.Code)
		}
		return r.Body.String()
	}
	if s := pg(""); !strings.Contains(s, ">desligada<") || strings.Contains(s, "vai na próxima passada") {
		t.Error("desligada, ninguém entra na fila")
	}
	par[api.BIOSRotateKey], par[api.BIOSRotateSeenKey] = "180", "24"
	s := pg("")
	if !strings.Contains(s, ">ligada<") || !strings.Contains(s, "a cada 180 dias; 24 horas depois de alguém ver") || strings.Count(s, "vai na próxima passada") != 1 || !strings.Contains(s, "o primeiro computador deste modelo ainda não respondeu") {
		t.Error("um vai, e o outro do mesmo modelo espera por ele")
	}
	if strings.Contains(s, "abcd2345efgh") {
		t.Fatal("a senha apareceu na página")
	}
	if _, err := p.st.HoldBIOSAuto(ctx, store.BIOSAutoPassword, biosauto.Stop{Reason: "3 de 9 deram errado"}, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if s := pg(""); !strings.Contains(s, "Parada em todos os modelos") || !strings.Contains(s, ">parada<") || strings.Contains(s, "vai na próxima passada") {
		t.Error("parada: ninguém vai")
	}
	continua := func(f url.Values) string {
		return local(pagina(p.h, "POST", "/painel/bios/rotacao/continuar", sessaoAdmin, f))
	}
	if l := continua(url.Values{"escopo": {""}, "motivo": {"x"}}); !strings.HasSuffix(l, "erro=motivo") {
		t.Error("sem motivo:", l)
	}
	if l := continua(url.Values{"escopo": {"outro"}, "motivo": {"conferido na bancada"}}); !strings.HasSuffix(l, "erro=solta") {
		t.Error("parada que não existe:", l)
	}
	if l := continua(url.Values{"escopo": {""}, "motivo": {"conferido na bancada"}}); !strings.HasSuffix(l, "continua=1") {
		t.Error(l)
	}
	if ev, _ := p.st.AuditEvents(ctx, store.AuditFilter{Action: "bios.auto.continuar"}); len(ev) != 1 || ev[0].Username != "thyago" || !strings.Contains(ev[0].Detail, "conferido na bancada") {
		t.Errorf("trilha: %+v", ev)
	}
	if s := pg("?continua=1"); strings.Contains(s, "Parada em") || !strings.Contains(s, "recomeça por um computador de cada modelo") {
		t.Error("solta")
	}
}

// Quem revela fica sabendo que a senha vai mudar, e se já há uma troca a caminho.
func TestRevelacaoAvisaDaTroca(t *testing.T) {
	const id = "60ef97e4-0001"
	par := parametrosFixos{api.BIOSRotateSeenKey: "8"}
	p := novoParqueBIOS(t, api.WithSettings(par))
	g := p.computador(id, "hp", "abcd2345efgh", time.Now().AddDate(0, 0, -5))
	revela := func() string {
		return pagina(p.h, "POST", "/painel/maquinas/"+id+"/bios/"+strconv.FormatInt(g.ID, 10)+"/revelar", sessaoAdmin, url.Values{"motivo": {"chamado 4801, tela da BIOS"}}).Body.String()
	}
	if s := revela(); !strings.Contains(s, "abcd 2345 efgh") || !strings.Contains(s, "trocada sozinha daqui a 8 horas") || strings.Contains(s, "a caminho deste computador") {
		t.Error("sem troca a caminho")
	}
	if l := p.lote(url.Values{"sit": {"vista"}, "limite": {"1"}}); !strings.HasSuffix(l, "?feitas=1&puladas=0") {
		t.Fatal(l)
	}
	if s := revela(); !strings.Contains(s, "a caminho deste computador") {
		t.Error("há uma troca a caminho")
	}
}

// As idades contam as duas guardas, e a planilha diz de quem é cada uma sem mostrar nenhuma.
func TestIdadesDasSenhas(t *testing.T) {
	ctx := context.Background()
	p := novoParqueBIOS(t, api.WithSettings(parametrosFixos{api.BIOSRotateKey: "180", api.LocalAdminKey: "30"}))
	velha := p.computador("60ef97e4-0001", "hp", "abcd2345efgh", time.Now().AddDate(0, 0, -400))
	p.computador("7aa604f7-0002", "hp", "wxyz6789mnpq", time.Now().AddDate(0, 0, -100))
	p.inventario("7aa604f7-0002", "hp", false) // alguém a tirou
	if err := p.st.MarkBIOSRevealed(ctx, velha.ID, "ana.souza", time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"60ef97e4-0001"} {
		l, ok, err := p.st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: id, Account: "suporte", Escrow: []byte("envelope"), EscrowKeyID: "x", CreatedAt: time.Now().AddDate(0, 0, -100), CreatedBy: "automático"})
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		_, _ = p.st.AttachLocalAdminJob(ctx, l, 7000+l)
		if ok, err := p.st.SettleLocalAdmin(ctx, l, 7000+l, store.BIOSActive, "teste", time.Now().AddDate(0, 0, -100)); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	s := pagina(p.h, "GET", "/painel/bios/rotacao", sessaoAdmin, nil).Body.String()
	for _, q := range []string{
		`<tr><td>de 90 a 179 dias</td><td>0</td><td>1</td></tr>`,
		`<tr><td>um ano ou mais</td><td><span class="nivel-atencao">1</span></td><td>0</td></tr>`,
		`<tr><td>vista por alguém, e ainda vale</td><td><span class="nivel-atencao">1</span></td><td>0</td></tr>`,
		`<tr><td>a BIOS está sem senha</td><td><span class="nivel-erro">1</span></td><td>—</td></tr>`,
		"troca a cada 30 dias",
	} {
		if !strings.Contains(s, q) {
			t.Errorf("falta %s", q)
		}
	}
	r := pagina(p.h, "GET", "/painel/bios/rotacao.csv", sessaoAdmin, nil)
	csv := r.Body.String()
	if r.Code != http.StatusOK || strings.Count(strings.TrimSpace(csv), "\n") != 3 {
		t.Fatalf("%d\n%s", r.Code, csv)
	}
	for _, q := range []string{"a BIOS está sem senha", "ana.souza", "administrador local", "passou do prazo", "suporte"} {
		if !strings.Contains(csv, q) != (q == "passou do prazo") { // vista há uma hora: ainda não está na hora
			t.Errorf("planilha, %q:\n%s", q, csv)
		}
	}
	if strings.Contains(csv, "abcd2345efgh") || strings.Contains(csv, "envelope") {
		t.Fatal("a planilha mostrou o que não devia")
	}
	if ev, _ := p.st.AuditEvents(ctx, store.AuditFilter{Action: "exportar.csv"}); len(ev) != 1 || ev[0].Username != "thyago" {
		t.Errorf("trilha: %+v", ev)
	}
	if c := pagina(p.h, "GET", "/painel/bios/rotacao.csv", sessaoTeste, nil).Code; c != http.StatusForbidden {
		t.Error("só administrador:", c)
	}
}

// A cópia de emergência sai cifrada, com a trilha, e a página diz o que mudou depois dela.
func TestCopiaDeEmergenciaPeloPainel(t *testing.T) {
	ctx := context.Background()
	p := novoParqueBIOS(t)
	baixa := func(s string) *httptest.ResponseRecorder {
		return pagina(p.h, "POST", "/painel/bios/copia", s, url.Values{})
	}
	if l := local(baixa(sessaoAdmin)); !strings.HasSuffix(l, "erro=vazia") {
		t.Error("sem senha não há o que copiar:", l)
	}
	p.computador("60ef97e4-0001", "hp", "abcd2345efgh", time.Now().Add(-time.Hour))
	pg := func() string { return pagina(p.h, "GET", "/painel/bios/rotacao", sessaoAdmin, nil).Body.String() }
	if s := pg(); !strings.Contains(s, "Nenhuma cópia nos registros") {
		t.Error("nunca copiada")
	}
	if c := baixa(sessaoTeste).Code; c != http.StatusForbidden {
		t.Error("só administrador:", c)
	}
	r := baixa(sessaoAdmin)
	if r.Code != http.StatusOK || !strings.Contains(r.Header().Get("Content-Disposition"), "patchd-guarda-") || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(r.Code, r.Header())
	}
	if strings.Contains(r.Body.String(), "abcd2345efgh") {
		t.Fatal("a senha saiu legível")
	}
	f, err := escrowcopy.Parse(r.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if ok, bad := f.Check(p.guardaPriv); ok != 1 || len(bad) != 0 {
		t.Errorf("a chave da guarda abre: %d %v", ok, bad)
	}
	if ev, _ := p.st.AuditEvents(ctx, store.AuditFilter{Action: "bios.copia.baixar"}); len(ev) != 1 || ev[0].Username != "thyago" {
		t.Errorf("trilha: %+v", ev)
	}
	if s := pg(); !strings.Contains(s, ">em dia<") || !strings.Contains(s, "Ela tem as 1 senhas de hoje") {
		t.Error("em dia")
	}
	p.computador("7aa604f7-0002", "hp", "wxyz6789mnpq", time.Now().Add(time.Minute))
	_ = p.st.RecordAudit(ctx, store.AuditEvent{At: time.Now().Add(2 * time.Minute), Username: "rui", Action: "cli.bios.export", Detail: "-out x → falhou (código 1)"})
	if s := pg(); !strings.Contains(s, ">desatualizada<") || !strings.Contains(s, "<b>1</b> das 2 senhas mudaram") {
		t.Error("a exportação que falhou não conta, e a senha nova falta na cópia")
	}
	_ = p.st.RecordAudit(ctx, store.AuditEvent{At: time.Now().Add(3 * time.Minute), Username: "rui", Action: "cli.bios.export", Detail: "-out x → ok"})
	if s := pg(); !strings.Contains(s, ">em dia<") || !strings.Contains(s, "por rui") {
		t.Error("a do terminal também vale")
	}
	// A chave do FileVault que chegou depois também falta nela.
	if ok, err := p.st.AddDiskKey(ctx, store.DiskKey{MachineID: "7aa604f7-0002", Escrow: []byte("x"), EscrowKeyID: "k", JobID: 1, MadeAt: time.Now(), CreatedAt: time.Now().Add(4 * time.Minute)}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if s := pg(); !strings.Contains(s, "<b>1</b> das 3 senhas mudaram") {
		t.Error("a chave do Mac conta")
	}
}

// Desfazer: volta ao valor de antes só o que ainda está como a última mudança deixou, pelo mesmo pedido dos parâmetros.
func TestDesfazerMudancaDaBIOS(t *testing.T) {
	const id = "60ef97e4-0001"
	ctx := context.Background()
	p := novoParqueBIOS(t)
	p.computador(id, "hp", "abcd2345efgh", time.Now().AddDate(0, 0, -5))
	sim := true
	liga := func(nome, valor string) protocol.BIOSSetting {
		return protocol.BIOSSetting{Name: nome, Kind: protocol.BIOSKindEnum, Value: valor, Possible: []string{"Disable", "Enable"}}
	}
	if _, err := p.st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "hoje", OS: protocol.OSInfo{Family: "windows", Hostname: "pc-60ef"}, Hardware: &protocol.Hardware{Sources: []string{},
		Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &sim, Settings: []protocol.BIOSSetting{liga("USB Storage Boot", "Enable"), liga("Fast Boot", "Enable"), liga("Num Lock", "Enable")}}}}); err != nil {
		t.Fatal(err)
	}
	muda := func(quando time.Time, nome, de, para string) {
		if err := p.st.AddBIOSChanges(ctx, id, quando, []bioschange.Change{{Name: nome, From: de, To: para, Cause: bioschange.Outside}}); err != nil {
			t.Fatal(err)
		}
	}
	muda(time.Now().Add(-4*time.Hour), "Fast Boot", "Enable", "Disable") // já voltou: nada a desfazer
	muda(time.Now().Add(-3*time.Hour), "Fast Boot", "Disable", "Enable")
	muda(time.Now().Add(-2*time.Hour), "USB Storage Boot", "Disable", "Enable")
	muda(time.Now().Add(-time.Hour), bioschange.Version, "1.0", "2.0")
	aba := func(s string) string {
		return pagina(p.h, "GET", "/painel/maquinas/"+id+"?aba=bios", s, nil).Body.String()
	}
	pg := aba(sessaoAdmin)
	if n := strings.Count(pg, "Voltar ao que era"); n != 2 {
		t.Fatalf("a do pendrive e a última do início rápido: %d", n)
	}
	if !strings.Contains(pg, `name="n0" value="USB Storage Boot"><input type="hidden" name="v0" value="Disable">`) {
		t.Error("volta o pendrive a desligado")
	}
	if strings.Contains(aba(sessaoTeste), "Voltar ao que era") {
		t.Error("só o administrador desfaz")
	}
	l := local(pagina(p.h, "POST", "/painel/maquinas/"+id+"/bios/configurar", sessaoAdmin, url.Values{"n0": {"USB Storage Boot"}, "v0": {"Disable"}, "motivo": {"alguém ligou por fora"}, "confirmo": {"1"}}))
	if !strings.Contains(l, "bios-config=pedida") {
		t.Fatal(l)
	}
	if strings.Contains(aba(sessaoAdmin), "Voltar ao que era") {
		t.Error("com a alteração a caminho, espera")
	}
}
