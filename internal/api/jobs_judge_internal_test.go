package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A conferência do servidor no "ok" do agente (judge): o efeito tem de aparecer na busca que
// chegou depois da entrega. Sem teste até aqui para update, reboot e server_url.

func jobComParametros(t *testing.T, typ string, params json.RawMessage, delivered time.Time) store.JobRow {
	t.Helper()
	b, err := json.Marshal(jobs.Job{ID: 1, MachineID: "m1", Type: typ, Params: params})
	if err != nil {
		t.Fatal(err)
	}
	return store.JobRow{ID: 1, MachineID: "m1", Type: typ, DeliveredAt: &delivered, Payload: string(b)}
}

func apiDoJulgamento(t *testing.T, scanAt time.Time, rep *protocol.PatchScanReport) *api {
	t.Helper()
	st := store.NewMemory()
	if rep != nil {
		st.SetClock(func() time.Time { return scanAt })
		if err := st.SaveScan(context.Background(), "m1", *rep); err != nil {
			t.Fatal(err)
		}
	}
	return &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return scanAt }}
}

func ok(detail string) protocol.JobResult {
	return protocol.JobResult{Status: protocol.JobResultOK, Detail: detail}
}

// Todo tipo de job tem quem o julgue: sem isto, o que deu certo na máquina aparece no painel como falha. Só quatro dependem de uma
// busca nova, porque é nela que o efeito deles aparece.
func TestTodoTipoDeJobTemJulgamento(t *testing.T) {
	entregue := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	busca := &protocol.PatchScanReport{SchemaVersion: 1, ScannedAt: entregue.Add(time.Minute), Scans: []protocol.ScanResult{{Source: "apt", Missing: []protocol.MissingUpdate{}}}}
	esperam := []string{jobs.TypeRescan, jobs.TypeUpdate, jobs.TypeReboot, jobs.TypeWinUpdate}
	feito := []string{jobs.TypeScript, jobs.TypeMessage, jobs.TypeScreen, jobs.TypeNeighbors, jobs.TypeQuickFix, jobs.TypeCleanup, jobs.TypeShutdown, jobs.TypeCommand,
		jobs.TypeIsolate, jobs.TypeLocalAdmin, jobs.TypeLocalAdminOn, jobs.TypeTempAdmin, jobs.TypeMacUpdate, jobs.TypeFileVault}
	for _, tipo := range jobs.Types() {
		job := jobComParametros(t, tipo, nil, entregue)
		julga := func(rep *protocol.PatchScanReport) (string, string) {
			return apiDoJulgamento(t, entregue.Add(time.Minute), rep).judge(httptest.NewRequest("POST", "/", nil), job, ok("feito"))
		}
		estado, detalhe := julga(nil)
		if strings.Contains(detalhe, "nenhuma busca nova") != slices.Contains(esperam, tipo) {
			t.Errorf("%s, sem busca nova: %s: %s", tipo, estado, detalhe)
		}
		if slices.Contains(feito, tipo) && (estado != jobs.StateDone || detalhe != "feito") {
			t.Errorf("%s deu certo, e o painel diz %s: %s", tipo, estado, detalhe)
		}
		if _, detalhe := julga(busca); strings.Contains(detalhe, "sem conferência") {
			t.Errorf("%s: %s", tipo, detalhe)
		}
	}
}

func TestJulgamentoDoUpdate(t *testing.T) {
	entregue := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	params, _ := json.Marshal(jobs.UpdateParams{Packages: []jobs.Package{{Name: "curl", MinVersion: "8.18.0-1ubuntu2.10"}}})
	job := jobComParametros(t, jobs.TypeUpdate, params, entregue)
	apt := func(missing []protocol.MissingUpdate, erro string) *protocol.PatchScanReport {
		return &protocol.PatchScanReport{SchemaVersion: 1, ScannedAt: entregue.Add(time.Minute), Scans: []protocol.ScanResult{{Source: "apt", Missing: missing, Error: erro}}}
	}
	casos := []struct {
		nome       string
		scanAt     time.Time
		rep        *protocol.PatchScanReport
		estado, em string
	}{
		{"sem busca nenhuma", entregue, nil, jobs.StateFailed, "nenhuma busca nova chegou"},
		{"busca de antes da entrega", entregue.Add(-time.Minute), apt([]protocol.MissingUpdate{}, ""), jobs.StateFailed, "nenhuma busca nova chegou"},
		{"nada pendente", entregue.Add(time.Minute), apt([]protocol.MissingUpdate{}, ""), jobs.StateDone, "1 pacote(s) conferidos"},
		{"ainda abaixo da pedida", entregue.Add(time.Minute), apt([]protocol.MissingUpdate{{ID: "curl", Package: "curl", InstalledVersion: "8.18.0-1ubuntu2.7"}}, ""),
			jobs.StateFailed, "curl instalada 8.18.0-1ubuntu2.7, pedida ≥ 8.18.0-1ubuntu2.10"},
		// Pendente de novo, mas já acima da pedida (saiu outra correção depois): o pedido foi atendido.
		{"pendente acima da pedida", entregue.Add(time.Minute), apt([]protocol.MissingUpdate{{ID: "curl", Package: "curl", InstalledVersion: "8.18.0-1ubuntu2.10"}}, ""),
			jobs.StateDone, "conferidos"},
		{"versão instalada desconhecida", entregue.Add(time.Minute), apt([]protocol.MissingUpdate{{ID: "curl", Package: "curl"}}, ""), jobs.StateFailed, "instalada ?"},
		{"busca do apt falhou", entregue.Add(time.Minute), apt(nil, "dpkg travado"), jobs.StateFailed, "a busca do apt falhou (dpkg travado)"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			a := apiDoJulgamento(t, c.scanAt, c.rep)
			estado, detalhe := a.judge(httptest.NewRequest("POST", "/", nil), job, ok("apt ok"))
			if estado != c.estado || !strings.Contains(detalhe, c.em) {
				t.Errorf("%s: %q; quer %s com %q", estado, detalhe, c.estado, c.em)
			}
		})
	}
}

func TestJulgamentoDoUpdateNoDnf(t *testing.T) {
	for _, fonte := range []string{"dnf", "zypper"} { // os dois listam o aviso, com a versão que ele corrige
		t.Run(fonte, func(t *testing.T) { julgamentoPelosAvisos(t, fonte) })
	}
}

func julgamentoPelosAvisos(t *testing.T, fonte string) {
	t.Helper()
	entregue := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	params, _ := json.Marshal(jobs.UpdateParams{Packages: []jobs.Package{{Name: "openssl", MinVersion: "3.2.4-1.fc43"}}})
	job := jobComParametros(t, jobs.TypeUpdate, params, entregue)
	dnf := func(fixed string) *protocol.PatchScanReport {
		return &protocol.PatchScanReport{SchemaVersion: 1, Scans: []protocol.ScanResult{{Source: fonte,
			Missing: []protocol.MissingUpdate{{ID: "FEDORA-2026-0001", Package: "openssl", FixedVersion: fixed}}}}}
	}
	// O advisory pendente corrige até a pedida (ou antes): a pedida não foi instalada.
	for _, fixed := range []string{"3.2.4-1.fc43", "3.2.3-1.fc43"} {
		a := apiDoJulgamento(t, entregue.Add(time.Minute), dnf(fixed))
		if estado, detalhe := a.judge(httptest.NewRequest("POST", "/", nil), job, ok("dnf ok")); estado != jobs.StateFailed || !strings.Contains(detalhe, "FEDORA-2026-0001") {
			t.Errorf("correção %s: %s %q", fixed, estado, detalhe)
		}
	}
	// Só um advisory mais novo que a pedida: a pedida entrou.
	a := apiDoJulgamento(t, entregue.Add(time.Minute), dnf("3.2.5-1.fc43"))
	if estado, detalhe := a.judge(httptest.NewRequest("POST", "/", nil), job, ok("dnf ok")); estado != jobs.StateDone {
		t.Errorf("advisory mais novo: %s %q", estado, detalhe)
	}
}

func TestJulgamentoDoReinicio(t *testing.T) {
	entregue := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	job := jobComParametros(t, jobs.TypeReboot, json.RawMessage(`{}`), entregue)
	sim, nao := true, false
	boot := func(at time.Time) *time.Time { return &at }
	busca := func(rb *protocol.RebootStatus) *protocol.PatchScanReport {
		return &protocol.PatchScanReport{SchemaVersion: 1, Reboot: rb}
	}
	casos := []struct {
		nome       string
		rep        *protocol.PatchScanReport
		estado, em string
	}{
		{"reiniciou e nada pendente", busca(&protocol.RebootStatus{Pending: &nao, LastBoot: boot(entregue.Add(2 * time.Minute))}), jobs.StateDone, "reiniciou às 2026-12-12 10:02 UTC"},
		{"boot de antes da entrega", busca(&protocol.RebootStatus{Pending: &nao, LastBoot: boot(entregue.Add(-time.Hour))}), jobs.StateFailed, "a máquina não reiniciou"},
		{"boot no instante da entrega", busca(&protocol.RebootStatus{Pending: &nao, LastBoot: boot(entregue)}), jobs.StateFailed, "a máquina não reiniciou"},
		{"reiniciou e ainda pendente", busca(&protocol.RebootStatus{Pending: &sim, LastBoot: boot(entregue.Add(2 * time.Minute))}), jobs.StateFailed, "ainda mostra reinício pendente"},
		{"sem a hora do boot", busca(&protocol.RebootStatus{Pending: &nao}), jobs.StateFailed, "não informa a hora do boot"},
		{"sem o reinício na busca", busca(nil), jobs.StateFailed, "não informa a hora do boot"},
		// Pendente desconhecido (nenhum sinal forte) com o boot depois: conta como reiniciado.
		{"pendente desconhecido", busca(&protocol.RebootStatus{LastBoot: boot(entregue.Add(time.Minute))}), jobs.StateDone, "reiniciou"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			a := apiDoJulgamento(t, entregue.Add(5*time.Minute), c.rep)
			estado, detalhe := a.judge(httptest.NewRequest("POST", "/", nil), job, ok("reiniciando"))
			if estado != c.estado || !strings.Contains(detalhe, c.em) {
				t.Errorf("%s: %q; quer %s com %q", estado, detalhe, c.estado, c.em)
			}
		})
	}
	// O agente conferiu na hora que não havia reinício pendente: dispensado, não recusado.
	a := apiDoJulgamento(t, entregue, nil)
	if estado, _ := a.judge(httptest.NewRequest("POST", "/", nil), job, protocol.JobResult{Status: protocol.JobResultRejected, Detail: jobs.RebootNothingPending}); estado != jobs.StateDismissed {
		t.Errorf("nada pendente: %s", estado)
	}
	if estado, _ := a.judge(httptest.NewRequest("POST", "/", nil), job, protocol.JobResult{Status: protocol.JobResultRejected, Detail: "outro motivo"}); estado != jobs.StateRejected {
		t.Errorf("recusa comum: %s", estado)
	}
}

func TestJulgamentoDaTrocaDeEndereco(t *testing.T) {
	params, _ := jobs.ServerURLParamsJSON("https://patchd.exemplo.local:8443")
	job := jobComParametros(t, jobs.TypeServerURL, params, time.Now())
	a := apiDoJulgamento(t, time.Now(), nil)
	pedido := func(host string, comTLS bool) (string, string) {
		r := httptest.NewRequest("POST", "/api/v1/agent/jobs/1/result", nil)
		r.Host = host
		if comTLS {
			r.TLS = &tls.ConnectionState{}
		} else {
			r.TLS = nil
		}
		return a.judge(r, job, ok("endereço trocado"))
	}
	if estado, detalhe := pedido("PATCHD.exemplo.local:8443", true); estado != jobs.StateDone || !strings.Contains(detalhe, "https://patchd.exemplo.local:8443") {
		t.Errorf("pelo endereço novo: %s %q", estado, detalhe)
	}
	if estado, detalhe := pedido("patchd.exemplo.local:8443", false); estado != jobs.StateFailed || !strings.Contains(detalhe, "sem TLS") {
		t.Errorf("sem TLS: %s %q", estado, detalhe)
	}
	if estado, detalhe := pedido("antigo.exemplo.local", true); estado != jobs.StateFailed || !strings.Contains(detalhe, "não no endereço pedido") {
		t.Errorf("pelo endereço velho: %s %q", estado, detalhe)
	}
	// Parâmetros fora da forma normal no payload (job adulterado ou de versão antiga): falha.
	ruim := job
	ruim.Payload = `{"id":1,"machine_id":"m1","type":"server_url","params":{"url":"http://x"}}`
	if estado, _ := a.judge(httptest.NewRequest("POST", "/", nil), ruim, ok("")); estado != jobs.StateFailed {
		t.Errorf("payload ruim: %s", estado)
	}
}

// O "ok" de um tipo sem conferência no servidor não vira concluído.
func TestJulgamentoDeTipoSemConferencia(t *testing.T) {
	entregue := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	a := apiDoJulgamento(t, entregue.Add(time.Minute), &protocol.PatchScanReport{SchemaVersion: 1})
	job := jobComParametros(t, "tipo_novo", nil, entregue)
	if estado, detalhe := a.judge(httptest.NewRequest("POST", "/", nil), job, ok("")); estado != jobs.StateFailed || !strings.Contains(detalhe, "sem conferência") {
		t.Errorf("%s %q", estado, detalhe)
	}
	if estado, detalhe := a.judge(httptest.NewRequest("POST", "/", nil), jobComParametros(t, jobs.TypeRescan, nil, entregue), ok("")); estado != jobs.StateDone || !strings.Contains(detalhe, "2026-12-12 10:01:00") {
		t.Errorf("rescan: %s %q", estado, detalhe)
	}
}

// A desinstalação: concluída só quando o inventário atual não mostra mais a entrada (a mesma
// chave com o mesmo nome, sem diferenciar maiúsculas); sem inventário, falha.
func TestJulgamentoDaDesinstalacao(t *testing.T) {
	chave := `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Programa Teste`
	params, err := json.Marshal(jobs.UninstallParams{ReplaceEntry: jobs.ReplaceEntry{Name: "Programa Teste", Version: "1.0", Key: chave, Method: "quiet"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.ParseUninstallParams(params); err != nil {
		t.Fatalf("parâmetros: %v", err)
	}
	job := jobComParametros(t, jobs.TypeUninstall, params, time.Now())
	com := func(sw ...protocol.Software) *api {
		a := apiDoJulgamento(t, time.Now(), nil)
		if _, err := a.store.(*store.Memory).SaveInventory(context.Background(), "m1", protocol.InventoryReport{SchemaVersion: 1, Hash: "h", Software: sw}); err != nil {
			t.Fatal(err)
		}
		return a
	}
	r := httptest.NewRequest("POST", "/", nil)
	if estado, detalhe := apiDoJulgamento(t, time.Now(), nil).judge(r, job, ok("removido")); estado != jobs.StateFailed || !strings.Contains(detalhe, "não conseguiu ler o inventário") {
		t.Errorf("sem inventário: %s %q", estado, detalhe)
	}
	if estado, detalhe := com(protocol.Software{Name: " programa teste ", Version: "1.0", Source: strings.ToUpper(chave)}).judge(r, job, ok("removido")); estado != jobs.StateFailed || !strings.Contains(detalhe, "ainda mostra") {
		t.Errorf("ainda instalado: %s %q", estado, detalhe)
	}
	// Outra entrada com o mesmo nome em outra chave (a versão nova que fica): concluído.
	if estado, detalhe := com(protocol.Software{Name: "Programa Teste", Version: "2.0", Source: chave + " 2.0"}).judge(r, job, ok("removido")); estado != jobs.StateDone || !strings.Contains(detalhe, "não mostra mais Programa Teste 1.0") {
		t.Errorf("removido: %s %q", estado, detalhe)
	}
}
