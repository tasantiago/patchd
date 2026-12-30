package api_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/softpolicy"
	"github.com/tasantiago/patchd/internal/store"
)

// O banco falha no meio: a consulta de número "alvo" do pedido marcado volta com erro, como numa
// queda do PostgreSQL ou num prazo vencido. Repetindo com cada número, passa por todos os pontos em
// que um pedido fala com o banco.

type falhaNaConsulta struct {
	mu      sync.Mutex
	alvo, n int
	alvoSQL string   // em vez do número: a primeira que tem este texto
	sql     string   // a consulta que falhou
	sempre  []string // as que têm um destes textos falham sempre: o banco só de leitura
}

type chaveFalha struct{}

type consultaQueFalha struct{}

func (consultaQueFalha) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return falhaSeForAVez(ctx, d.SQL)
}

func (consultaQueFalha) TraceBatchStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	return falhaSeForAVez(ctx, "lote: "+d.Batch.QueuedQueries[0].SQL)
}

func falhaSeForAVez(ctx context.Context, sql string) context.Context {
	f, _ := ctx.Value(chaveFalha{}).(*falhaNaConsulta)
	if f == nil {
		return ctx
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.sempre {
		if strings.Contains(sql, x) {
			c, cancel := context.WithCancel(ctx)
			cancel()
			return c
		}
	}
	if f.n++; f.sql != "" || f.n != f.alvo && (f.alvoSQL == "" || !strings.Contains(sql, f.alvoSQL)) {
		return ctx
	}
	f.sql = strings.Join(strings.Fields(sql), " ")
	c, cancel := context.WithCancel(ctx)
	cancel()
	return c
}

func (consultaQueFalha) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData)     {}
func (consultaQueFalha) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (consultaQueFalha) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// comFalhas repete o pedido com cada consulta falhando e chama ve com o resultado de cada uma.
func comFalhas(servidor func() http.Handler, novo func() *http.Request, ve func(w *httptest.ResponseRecorder, sql string)) int {
	total := 0
	for alvo := 1; alvo < 200; alvo++ {
		f := &falhaNaConsulta{alvo: alvo}
		r := novo()
		w := httptest.NewRecorder()
		servidor().ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chaveFalha{}, f)))
		if f.sql == "" {
			break
		}
		total++
		ve(w, f.sql)
	}
	return total
}

// Toda página do painel, com cada consulta falhando: nenhum pânico, e nada de "não existe" ou de
// volta ao login por causa do banco.
func TestPaginasComOBancoFalhando(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := context.Background()
	agora := time.Now().UTC()
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "u-admin", Role: panel.RoleAdmin, Source: panel.SourceLocal,
		CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
		t.Fatal(err)
	}
	log := &syncBuffer{}
	_, priv, _ := jobs.GenerateKey()
	h := api.New(st, slog.New(slog.NewTextHandler(log, nil)), api.WithJobKey(priv), api.WithCompliance(&complianceFalso{}))
	total := 0
	for _, r := range lerRotas(t) {
		if r.Metodo != "GET" || !strings.HasPrefix(r.Caminho, "/painel") {
			continue
		}
		novo := func() *http.Request {
			req := httptest.NewRequest("GET", "http://patchd.exemplo"+caminhoDeTeste(r.Caminho), nil)
			req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
			return req
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, novo())
		normal := w.Code
		total += comFalhas(func() http.Handler { return h }, novo, func(w *httptest.ResponseRecorder, sql string) {
			if r.Caminho == "/painel/entrar" {
				return // sem saber da sessão, mostra o formulário
			}
			if w.Code != normal && w.Code != http.StatusInternalServerError && w.Code != http.StatusServiceUnavailable {
				t.Errorf("%s: %d (sem falha: %d) quando falha %.120s", r.Caminho, w.Code, normal, sql)
			}
		})
	}
	if s := log.String(); strings.Contains(s, "pânico") {
		t.Errorf("pânico: %.2000s", s[strings.Index(s, "pânico"):])
	}
	if total < 200 {
		t.Errorf("só %d falhas: a marcação do pedido quebrou?", total)
	}
	t.Logf("%d falhas", total)
}

// O que o agente manda não se perde em silêncio: com o banco falhando, o servidor não diz que
// recebeu (o agente tenta de novo). A exceção é a comparação com os programas não autorizados, que o
// servidor refaz sozinho.
func TestAgenteComOBancoFalhando(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := t.Context()
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t", time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	cred, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: "m-1", CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := jobs.GenerateKey()
	extras := []string{"software_rules", "missing_cases", "machine_people", "machine_isolations", "bait_hits", "machine_experience", "crash_onsets", "temp_admins", "usb_devices", "provision_orders"} // o que não pode derrubar o agente
	servidor := func() http.Handler {
		return api.New(st, slog.New(slog.DiscardHandler), api.WithJobKey(priv), api.WithSettings(parametrosFixos{api.PenDrivesKey: "1"}))
	} // novo a cada uso: o limite de pedidos por máquina
	pedido := func(caminho string, corpo any) *http.Request {
		b, _ := json.Marshal(corpo)
		r := httptest.NewRequest("POST", "http://patchd.exemplo"+caminho, strings.NewReader(string(b)))
		r.Header.Set("Authorization", "Bearer "+cred)
		r.Header.Set("Content-Type", "application/json")
		return r
	}
	n, boot := 0, time.Now().UTC().Add(-time.Minute)
	nao := false
	for nome, c := range map[string]struct {
		caminho string
		corpo   func() any
	}{
		"check-in": {"/api/v1/agent/checkin", func() any {
			return protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now().UTC(), State: &protocol.MachineState{CollectedAt: time.Now().UTC(),
				Users:      []protocol.LoggedUser{{Account: `EXEMPLO\ana`, Session: protocol.SessionConsole, Active: true}},
				Experience: &protocol.Experience{CollectedAt: time.Now().UTC(), Boot: &protocol.DiagBoot{Typical: 200, Seconds: 200, Samples: 1}},
				USB:        []protocol.USBDevice{{Name: "Kingston", Serial: "ABC", LastAt: time.Now().UTC()}}}}
		}},
		"inventário": {"/api/v1/agent/inventory", func() any {
			n++
			return protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, Hash: "sha256:" + strings.Repeat("0", 60) + itoa(int64(1000+n)), CollectedAt: time.Now().UTC(),
				OS: protocol.OSInfo{Family: "windows", Hostname: "NB-01"}}
		}},
		"busca": {"/api/v1/agent/scan", func() any {
			return protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC(),
				Scans:  []protocol.ScanResult{{Source: "wua-default", Missing: []protocol.MissingUpdate{}}},
				Reboot: &protocol.RebootStatus{Pending: &nao, LastBoot: &boot, Signals: []protocol.RebootSignal{}}}
		}},
	} {
		if k := comFalhas(servidor, func() *http.Request { return pedido(c.caminho, c.corpo()) }, func(w *httptest.ResponseRecorder, sql string) {
			if w.Code != http.StatusInternalServerError && !slices.ContainsFunc(extras, func(x string) bool { return strings.Contains(sql, x) }) {
				t.Errorf("%s: %d quando falha %.120s", nome, w.Code, sql)
			}
		}); k < 2 {
			t.Errorf("%s: só %d consultas", nome, k)
		}
		w := httptest.NewRecorder()
		if servidor().ServeHTTP(w, pedido(c.caminho, c.corpo())); w.Code >= 300 {
			t.Fatalf("%s sem falha: %d %s", nome, w.Code, w.Body)
		}
	}

	// O resultado de um job: a falha do banco na conferência não encerra o job como falha da máquina,
	// e o segundo envio fecha certo.
	chave := protocol.Software{Name: "Editor", Version: "1.0", Scope: "machine", Uninstall: protocol.UninstallMSI, ProductCode: "{11111111-2222-3333-4444-555555555555}",
		Source: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{11111111-2222-3333-4444-555555555555}`}
	tira, _ := json.Marshal(jobs.UninstallParams{Name: chave.Name, Version: chave.Version, Key: chave.Source, Method: "msi", ProductCode: chave.ProductCode})
	for tipo, c := range map[string]struct {
		params json.RawMessage
		res    protocol.JobResult
	}{
		jobs.TypeReboot:    {json.RawMessage(`{"delay_minutes":5}`), protocol.JobResult{Detail: "reiniciou"}},
		jobs.TypeRescan:    {nil, protocol.JobResult{Detail: "buscou"}},
		jobs.TypeDiagnose:  {nil, protocol.JobResult{Detail: "coletado", Diagnosis: diagnosticoRuim()}},
		jobs.TypeUninstall: {tira, protocol.JobResult{Detail: "saiu"}},
	} {
		h := servidor()
		for alvo := 1; ; alvo++ {
			rec, err := jobs.Issue(ctx, st, priv, jobs.Request{MachineID: "m-1", Type: tipo, TTL: time.Hour, By: "t", Params: c.params}, time.Now())
			if err != nil {
				t.Fatal(tipo, err)
			}
			if _, err := st.DeliverJobs(ctx, "m-1", time.Now().Add(-2*time.Minute)); err != nil {
				t.Fatal(err)
			}
			c.res.Status, c.res.FinishedAt = protocol.JobResultOK, time.Now().UTC()
			manda := func(ctx context.Context) int {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, pedido(protocol.JobResultPath+itoa(rec.ID)+"/result", c.res).WithContext(ctx))
				return w.Code
			}
			f := &falhaNaConsulta{alvo: alvo}
			code := manda(context.WithValue(ctx, chaveFalha{}, f))
			if f.sql == "" {
				if alvo < 3 {
					t.Errorf("%s: só %d consultas", tipo, alvo-1)
				}
				break
			}
			if j, _, _ := st.JobForMachine(ctx, "m-1", rec.ID); code != http.StatusInternalServerError || jobs.Final(j.State) {
				t.Errorf("%s: %d e o job %s (%s) quando falha %.120s", tipo, code, j.State, j.Detail, f.sql)
			}
			if code := manda(ctx); code != http.StatusOK {
				t.Errorf("%s: o segundo envio: %d", tipo, code)
			}
			if j, _, _ := st.JobForMachine(ctx, "m-1", rec.ID); j.State != jobs.StateDone {
				t.Errorf("%s: %s (%s) depois do segundo envio", tipo, j.State, j.Detail)
			}
		}
	}
}

// O inventário entrou, mas o banco falhou ao comparar com os programas não autorizados: o próximo
// inventário, de qualquer máquina, refaz a comparação.
func TestNaoAutorizadoDepoisDaFalha(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := t.Context()
	if _, err := st.AddSoftwareRule(ctx, store.SoftwareRule{Rule: softpolicy.Rule{Name: "AnyDesk"}, CreatedBy: "t", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	creds := map[string]string{}
	for _, id := range []string{"m-1", "m-2"} {
		_, th := identity.NewSecret(identity.EnrollmentPrefix)
		if _, err := st.CreateEnrollmentToken(ctx, th, "t", time.Now().Add(time.Hour), 1); err != nil {
			t.Fatal(err)
		}
		cred, ch := identity.NewSecret(identity.CredentialPrefix)
		if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: id, CredentialHash: ch}); err != nil {
			t.Fatal(err)
		}
		creds[id] = cred
	}
	h := api.New(st, slog.New(slog.DiscardHandler))
	inventario := func(id string, f *falhaNaConsulta, sw ...protocol.Software) {
		t.Helper()
		b, _ := json.Marshal(protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + strings.Repeat("0", 63) + id[2:], CollectedAt: time.Now().UTC(),
			OS: protocol.OSInfo{Family: "windows", Hostname: "NB-" + id}, Software: sw})
		r := httptest.NewRequest("POST", "http://patchd.exemplo/api/v1/agent/inventory", strings.NewReader(string(b)))
		r.Header.Set("Authorization", "Bearer "+creds[id])
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, r.WithContext(context.WithValue(ctx, chaveFalha{}, f))); w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	achados := func() int {
		l, err := st.SoftwareFindings(ctx, store.SoftwareFindingFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	f := &falhaNaConsulta{alvoSQL: "FROM software_rules"}
	inventario("m-1", f, protocol.Software{Name: "AnyDesk", Version: "8", Scope: "machine", Source: "x"})
	if f.sql == "" || achados() != 0 {
		t.Fatalf("a falha: %q, %d achados", f.sql, achados())
	}
	if inventario("m-2", nil); achados() != 1 {
		t.Error("o programa ficou sem ser visto")
	}
}

// O resumo que se cola no chamado diz o que não deu para ler: a linha que falta pareceria "não há nada" (nenhum programa não autorizado, disco com
// folga, nenhum sistema fora do ar).
func TestResumoDizOQueNaoLeu(t *testing.T) {
	st, ctx, agora := postgresDeTeste(t), context.Background(), time.Now().UTC()
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "u-admin", Role: panel.RoleAdmin, Source: panel.SourceLocal,
		CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", CollectedAt: agora, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "PC900001"}}); err != nil {
		t.Fatal(err)
	}
	h := api.New(st, slog.New(slog.DiscardHandler), api.WithCompliance(&complianceFalso{}))
	novo := func() *http.Request {
		req := httptest.NewRequest("GET", "http://patchd.exemplo/painel/maquinas/"+maqWin+"/resumo", nil)
		req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
		return req
	}
	w := httptest.NewRecorder()
	if h.ServeHTTP(w, novo()); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "deu para") {
		t.Fatal(w.Code, w.Body)
	}
	disse := 0
	comFalhas(func() http.Handler { return h }, novo, func(w *httptest.ResponseRecorder, sql string) {
		switch b := w.Body.String(); {
		case w.Code >= 500:
		case strings.Contains(b, "Não deu para ler agora: ") || strings.Contains(b, "fora do ar agora: não deu para conferir"):
			disse++
		default:
			t.Errorf("não diz o que faltou quando falha %.120s", sql)
		}
	})
	if disse < 5 {
		t.Errorf("só %d falhas ditas", disse)
	}
}
