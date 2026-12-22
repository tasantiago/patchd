package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// O servidor não acredita só no "ok" do agente: confere no inventário ou na busca nova. Estes testes
// fixam o veredito de cada conferência.

type esperado struct{ state, diz string }

func (q esperado) confere(t *testing.T, nome, state, detail string) {
	t.Helper()
	if state != q.state || !strings.Contains(detail, q.diz) || !strings.Contains(detail, "agente: terminou") {
		t.Errorf("%s: %s %q, quero %s com %q", nome, state, detail, q.state, q.diz)
	}
}

func jobDe(t *testing.T, id int64, tipo string, params any, entregue time.Time) store.JobRow {
	t.Helper()
	p, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(jobs.Job{ID: id, MachineID: "m1", Type: tipo, Params: p})
	return store.JobRow{ID: id, MachineID: "m1", Type: tipo, Payload: string(payload), DeliveredAt: &entregue}
}

var resOK = protocol.JobResult{Status: protocol.JobResultOK, Detail: "terminou"}

func pedidoVazio() *http.Request { return httptest.NewRequest("POST", "/", nil) }

func TestJulgaAtualizacaoDoWindows(t *testing.T) {
	const alvo, outro = "11111111-2222-3333-4444-555555555555", "99999999-2222-3333-4444-555555555555"
	ha, nao := true, false
	busca := func(fonte string, faltam []string, erro string) protocol.ScanResult {
		s := protocol.ScanResult{Source: fonte, Error: erro}
		if erro == "" {
			s.Missing = []protocol.MissingUpdate{}
			for _, id := range faltam {
				s.Missing = append(s.Missing, protocol.MissingUpdate{ID: id, KBs: []string{"5000001"}})
			}
		}
		return s
	}
	p := jobs.WinUpdateParams{Updates: []jobs.WinUpdate{{ID: alvo, KB: "5000001"}}}
	reserva := p
	reserva.Fallback = true
	for nome, c := range map[string]struct {
		p       jobs.WinUpdateParams
		scans   []protocol.ScanResult
		reboot  *bool
		quer    esperado
		tambem  string
		semScan bool
	}{
		"sumiu da busca":         {p: p, scans: []protocol.ScanResult{busca("wua-default", []string{outro}, "")}, quer: esperado{jobs.StateDone, "não mostra mais"}},
		"espera o reinício":      {p: p, scans: []protocol.ScanResult{busca("wua-default", []string{alvo}, "")}, reboot: &ha, quer: esperado{jobs.StateDone, "aguardando reinício"}},
		"continua lá":            {p: p, scans: []protocol.ScanResult{busca("wua-default", []string{alvo}, "")}, reboot: &nao, quer: esperado{jobs.StateFailed, "ainda mostra pendente"}},
		"continua lá, sem saber": {p: p, scans: []protocol.ScanResult{busca("wua-default", []string{alvo}, "")}, quer: esperado{jobs.StateFailed, "ainda mostra pendente"}},
		"a busca falhou":         {p: p, scans: []protocol.ScanResult{busca("wua-default", nil, "0x8024402C")}, quer: esperado{jobs.StateFailed, "0x8024402C"}},
		"sem a fonte":            {p: p, scans: nil, quer: esperado{jobs.StateFailed, "não traz a fonte"}},
		"reserva: vale a direta": {p: reserva, scans: []protocol.ScanResult{busca("wua-default", nil, "0x8024402C"), busca("wua-microsoft", nil, "")}, quer: esperado{jobs.StateDone, "não mostra mais"}, tambem: "com a Microsoft de reserva"},
		"nenhuma busca no banco": {p: p, semScan: true, quer: esperado{jobs.StateFailed, "não conseguiu ler a busca nova"}},
	} {
		st := store.NewMemory()
		a := &api{store: st}
		if !c.semScan {
			rep := protocol.PatchScanReport{SchemaVersion: 1, ScannedAt: time.Now(), Scans: c.scans}
			if c.reboot != nil {
				rep.Reboot = &protocol.RebootStatus{Pending: c.reboot}
			}
			if err := st.SaveScan(t.Context(), "m1", rep); err != nil {
				t.Fatal(err)
			}
		}
		state, detail := a.judgeWinUpdate(pedidoVazio(), jobDe(t, 1, jobs.TypeWinUpdate, c.p, time.Now()), resOK, "2026-12-22 12:00:00")
		if c.semScan {
			detail += "; agente: terminou"
		}
		c.quer.confere(t, nome, state, detail)
		if !strings.Contains(detail, c.tambem) {
			t.Errorf("%s: %q sem %q", nome, detail, c.tambem)
		}
	}
	a := &api{store: store.NewMemory()}
	if state, d := a.judgeWinUpdate(pedidoVazio(), store.JobRow{Payload: "{"}, resOK, ""); state != jobs.StateFailed || d == "" {
		t.Errorf("payload ilegível: %s %s", state, d)
	}
}

func TestJulgaSenhaDaBIOS(t *testing.T) {
	sim, nao := true, false
	for nome, c := range map[string]struct {
		hw   *protocol.Hardware
		quer esperado
	}{
		"definida":     {&protocol.Hardware{Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &sim}}, esperado{jobs.StateDone, "senha de administrador definida"}},
		"não definida": {&protocol.Hardware{Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &nao}}, esperado{jobs.StateFailed, jobs.BIOSUncertain}},
		"não informa":  {&protocol.Hardware{Firmware: &protocol.Firmware{Interface: "hp"}}, esperado{jobs.StateFailed, jobs.BIOSUncertain}},
		"sem hardware": {nil, esperado{jobs.StateFailed, jobs.BIOSUncertain}},
	} {
		st := store.NewMemory()
		if _, err := st.SaveInventory(t.Context(), "m1", protocol.InventoryReport{SchemaVersion: 1, Hash: "h", Hardware: c.hw}); err != nil {
			t.Fatal(err)
		}
		state, detail := (&api{store: st}).judgeBIOS(pedidoVazio(), store.JobRow{MachineID: "m1"}, resOK)
		c.quer.confere(t, nome, state, detail)
	}
}

func TestJulgaProgramaDeTerceiros(t *testing.T) {
	rule, err := thirdparty.BuildCustom(thirdparty.CustomInput{Name: "Leitor Exemplo", InventoryName: "Leitor Exemplo", NameMode: thirdparty.NameEquals,
		InstallType: "inno", UnsignedReason: "teste", Upload: true})
	if err != nil {
		t.Fatal(err)
	}
	const sid = "S-1-5-21-1-2-3-1001"
	manifesto := thirdparty.NewLive(thirdparty.Manifest{Version: 1, Apps: []thirdparty.App{rule}})
	params := jobs.ThirdPartyParams{App: rule.ID, Version: "2.5", SHA256: strings.Repeat("a", 64), Size: 10, Installer: "inno", Args: []string{"/VERYSILENT"}}
	doUsuario := params
	doUsuario.User, doUsuario.UserSID = `EXEMPLO\ana.souza`, sid
	sw := func(v, escopo, quem string) protocol.Software {
		return protocol.Software{Name: "Leitor Exemplo", Version: v, Scope: escopo, User: quem, Source: "hklm:" + v + quem}
	}
	antes, depois := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for nome, c := range map[string]struct {
		p        jobs.ThirdPartyParams
		entregue time.Time
		sw       []protocol.Software
		quer     esperado
	}{
		"na versão":                      {params, antes, []protocol.Software{sw("2.5", "machine", "")}, esperado{jobs.StateDone, "Leitor Exemplo 2.5"}},
		"mais novo que o job":            {params, antes, []protocol.Software{sw("2.10", "machine", "")}, esperado{jobs.StateDone, "2.10"}},
		"abaixo":                         {params, antes, []protocol.Software{sw("2.4", "machine", "")}, esperado{jobs.StateFailed, "abaixo de 2.5"}},
		"duas instalações":               {params, antes, []protocol.Software{sw("2.4", "machine", ""), sw("2.5", "machine", "")}, esperado{jobs.StateFailed, "deixou uma duplicata"}},
		"versão que não se compara":      {params, antes, []protocol.Software{sw("beta", "machine", "")}, esperado{jobs.StateFailed, "não se compara"}},
		"não apareceu":                   {params, antes, nil, esperado{jobs.StateFailed, "não mostra o programa"}},
		"foi para o perfil":              {params, antes, []protocol.Software{sw("2.5", "user", sid)}, esperado{jobs.StateFailed, "só para um usuário"}},
		"inventário de antes, já estava": {params, depois, []protocol.Software{sw("2.5", "machine", "")}, esperado{jobs.StateDone, "já estava instalado"}},
		"inventário de antes, velho":     {params, depois, []protocol.Software{sw("2.4", "machine", "")}, esperado{jobs.StateFailed, "não mudou depois da entrega"}},
		"do usuário":                     {doUsuario, antes, []protocol.Software{sw("2.5", "user", strings.ToLower(sid))}, esperado{jobs.StateDone, `no perfil de EXEMPLO\ana.souza`}},
		"do usuário, velho":              {doUsuario, antes, []protocol.Software{sw("2.4", "user", sid)}, esperado{jobs.StateFailed, "abaixo de 2.5"}},
		"de outro usuário":               {doUsuario, antes, []protocol.Software{sw("2.5", "user", "S-1-5-21-1-2-3-1002")}, esperado{jobs.StateFailed, "não mostra o programa no perfil"}},
	} {
		st := store.NewMemory()
		credencialInterna(t, st, "m1")
		if _, err := st.SaveInventory(t.Context(), "m1", protocol.InventoryReport{SchemaVersion: 1, Hash: "h", OS: protocol.OSInfo{ID: "windows", Family: "windows"}, Software: c.sw}); err != nil {
			t.Fatal(err)
		}
		state, detail := (&api{store: st, tpManifest: manifesto}).judgeThirdParty(pedidoVazio(), jobDe(t, 1, jobs.TypeThirdParty, c.p, c.entregue), resOK)
		c.quer.confere(t, nome, state, detail)
	}
	// Sem inventário, sem regras ou com o job ilegível: falha com o motivo, sem dar por feito.
	st := store.NewMemory()
	job := jobDe(t, 1, jobs.TypeThirdParty, params, antes)
	for nome, a := range map[string]*api{"não mudou": {store: st, tpManifest: manifesto}, "sem as regras": {store: st}} {
		if state, d := a.judgeThirdParty(pedidoVazio(), job, resOK); state != jobs.StateFailed || !strings.Contains(d, nome) {
			t.Errorf("%s: %s %s", nome, state, d)
		}
	}
	job.Payload = "{"
	if state, _ := (&api{store: st, tpManifest: manifesto}).judgeThirdParty(pedidoVazio(), job, resOK); state != jobs.StateFailed {
		t.Error("payload ilegível")
	}
}

// credencialInterna registra a máquina no armazenamento em memória.
func credencialInterna(t *testing.T, st *store.Memory, id string) {
	t.Helper()
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(t.Context(), th, "t", time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	_, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(t.Context(), th, identity.NewMachine{ID: id, CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
}

// O canal chama na partida quem tem o que receber: um job por entregar e dentro do prazo, ou alguém
// esperando a máquina ligar.
func TestQuemEEsperadoNaPartida(t *testing.T) {
	agora := time.Now()
	for nome, c := range map[string]struct {
		monta func(st *store.Memory)
		quer  bool
	}{
		"nada": {func(*store.Memory) {}, false},
		"job por entregar": {func(st *store.Memory) {
			novoJob(t, st, agora.Add(time.Hour), nil)
		}, true},
		"job vencido": {func(st *store.Memory) { novoJob(t, st, agora.Add(-time.Minute), nil) }, false},
		"job agendado para depois": {func(st *store.Memory) {
			depois := agora.Add(30 * time.Minute)
			novoJob(t, st, agora.Add(time.Hour), &depois)
		}, false},
		"alguém espera esta":  {func(st *store.Memory) { esperaVolta(t, st, "m1") }, true},
		"alguém espera outra": {func(st *store.Memory) { esperaVolta(t, st, "m2") }, false},
	} {
		st := store.NewMemory()
		credencialInterna(t, st, "m1")
		credencialInterna(t, st, "m2")
		c.monta(st)
		a := &api{store: st, now: func() time.Time { return agora }}
		if got := a.waitedFor(t.Context(), "m1"); got != c.quer {
			t.Errorf("%s: %v", nome, got)
		}
	}
}

// Todo tipo de aviso do canal tem nome na tela.
func TestTodoAvisoDoCanalTemNome(t *testing.T) {
	for _, k := range alerts.Kinds {
		if tgKindLabel(k) == k {
			t.Errorf("%s sem nome", k)
		}
	}
}

// As tabelas do diagnóstico: cada fato no lugar, o log do sistema só para o admin.
func TestTabelasDoDiagnostico(t *testing.T) {
	sim, nao, gasto, temp := true, false, 12, 41
	d := protocol.Diagnosis{
		Processes: []protocol.DiagProcess{{Name: "navegador", PID: 42, CPU: 12.34, Memory: 3 << 30}},
		Events:    []protocol.DiagEvent{{Source: "Disco", ID: 7, Level: protocol.DiagCritical, Count: 3, Last: time.Now()}, {Source: "kernel", Count: 1, Last: time.Now(), Message: "x"}},
		Printing:  &protocol.DiagPrinting{Printers: []protocol.DiagPrinter{{Name: "Sala 1", Default: true, Jobs: 2}, {Name: "Sala 2", Problem: "sem papel"}}},
		Services:  []protocol.DiagService{{Name: "Spooler", State: "parado", ExitCode: 1067}},
		DiskHealth: []protocol.DiagDisk{{Model: "A", Kind: "SSD", Failing: &nao, Status: "OK", Wear: &gasto, TempC: &temp},
			{Model: "B", Failing: &sim, Status: "Pred Fail"}, {Model: "C", Status: "sem SMART"}},
	}
	a := &api{now: time.Now}
	junta := func(admin bool) string {
		var b strings.Builder
		for _, x := range a.diagTables(d, admin) {
			b.WriteString("# " + x.Title + "\n")
			for _, l := range x.Rows {
				if len(l) != len(x.Head) {
					t.Errorf("%s: %d colunas para %d títulos", x.Title, len(l), len(x.Head))
				}
				b.WriteString(strings.Join(l, " | ") + "\n")
			}
		}
		return b.String()
	}
	s := junta(true)
	for _, quer := range []string{"navegador | 42 | 12.3% | 3", "Disco (7) · crítico | 3 | ", "Sala 1 (padrão) | 2 | em ordem", "Sala 2 | 0 | sem papel", "— | Spooler | parado | 1067",
		"A | SSD | em ordem | 12% | 41 °C", "B | — | com defeito (Pred Fail) | — | —", "C | — | não informada (sem SMART)"} {
		if !strings.Contains(s, quer) {
			t.Errorf("sem %q em:\n%s", quer, s)
		}
	}
	if s := junta(false); strings.Contains(s, "crítico") || !strings.Contains(s, "navegador") {
		t.Error("sem o admin, o log não aparece; o resto, sim")
	}
	if l := a.diagTables(protocol.Diagnosis{}, true); len(l) != 0 {
		t.Errorf("vazio: %+v", l)
	}
}

func novoJob(t *testing.T, st *store.Memory, fim time.Time, inicio *time.Time) {
	t.Helper()
	j := store.NewJob{ID: 1, MachineID: "m1", Type: jobs.TypeRescan, Signed: protocol.SignedJob{Payload: "{}", Signature: "s"}, CreatedBy: "t", NotAfter: fim}
	if inicio != nil {
		j.NotBefore = *inicio
	}
	if err := st.CreateJob(t.Context(), j); err != nil {
		t.Fatal(err)
	}
}

func esperaVolta(t *testing.T, st *store.Memory, id string) {
	t.Helper()
	if _, err := st.WatchReturn(t.Context(), store.TelegramReturnWatch{MachineID: id, TelegramID: 1, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
}
