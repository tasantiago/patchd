package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

const (
	maqDiag = "60ef97e4-0001" // já no armazenamento do ambientePaginas
	maqWin  = "92fc3b93-0003" // só na avaliação: o teste a registra (credencialDe)
)

// credencialDe registra a máquina no armazenamento e devolve a credencial dela.
func credencialDe(t *testing.T, st *store.Memory, id string) string {
	t.Helper()
	ctx := context.Background()
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t", time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	cred, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: id, CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	return cred
}

func mandaResultado(t *testing.T, h http.Handler, cred string, job int64, res protocol.JobResult) int {
	t.Helper()
	b, _ := json.Marshal(res)
	return envia(h, "POST", protocol.JobResultPath+itoa(job)+"/result", cred, b).Code
}

func diagnosticoRuim() *protocol.Diagnosis {
	agora := time.Now().UTC()
	boot := agora.Add(-3 * time.Hour)
	skew, falso := int64(400), false
	return &protocol.Diagnosis{CollectedAt: agora, BootAt: &boot,
		Server:   &protocol.DiagServer{OK: true, Millis: 12, SkewSeconds: &skew},
		Network:  &protocol.DiagNetwork{Gateway: "192.0.2.1", DNS: []protocol.DiagDNS{{Addr: "192.0.2.53", Error: "não respondeu"}, {Addr: "192.0.2.54", OK: true, Millis: 2}}},
		Printing: &protocol.DiagPrinting{Running: &falso},
		Events:   []protocol.DiagEvent{{Source: "Origem <b>Hostil</b>", ID: 7, Level: "erro", Count: 3, Last: agora, Message: "mensagem do log"}},
		Done:     map[string]bool{protocol.DiagBlockPrinting: true}}
}

// Do botão à resposta: o admin pede, o agente responde, a aba mostra o que está errado e o que
// fazer; o segundo pedido com um em aberto não cria outro; a leitura vê, mas não pede nem vê o log.
func TestDiagnosticoNoPainel(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	aba, pede := "/painel/maquinas/"+maqWin+"?aba=diagnostico", "/painel/maquinas/"+maqWin+"/diagnostico"

	// Agente anterior: a aba diz para atualizar e o pedido é recusado.
	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "anterior ao diagnóstico") || strings.Contains(b, "Fazer o diagnóstico") {
		t.Error("agente anterior")
	}
	if r := pagina(h, "POST", pede, sessaoAdmin, url.Values{}); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "erro=diagnostico") {
		t.Errorf("pedido com agente anterior: %d %s", r.Code, r.Header().Get("Location"))
	}
	if err := st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityJobs, protocol.CapabilityDiagnose}); err != nil {
		t.Fatal(err)
	}
	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Fazer o diagnóstico") {
		t.Error("sem o botão")
	}
	if b := pagina(h, "GET", aba, sessaoTeste, nil).Body.String(); strings.Contains(b, "Fazer o diagnóstico") {
		t.Error("a leitura não pede")
	}
	if r := pagina(h, "POST", pede, sessaoTeste, url.Values{}); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	for range 2 {
		if r := pagina(h, "POST", pede, sessaoAdmin, url.Values{}); r.Code != http.StatusSeeOther || strings.Contains(r.Header().Get("Location"), "erro") {
			t.Fatalf("pedido: %d %s", r.Code, r.Header().Get("Location"))
		}
	}
	l, _ := st.Jobs(ctx, maqWin, 10)
	if len(l) != 1 || l[0].Type != jobs.TypeDiagnose || l[0].CreatedBy != "thyago" {
		t.Fatalf("jobs: %+v", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar"}); len(ev) != 1 {
		t.Errorf("trilha: %+v", ev)
	}
	b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Diagnóstico pedido por thyago") || !strings.Contains(b, `http-equiv="refresh"`) || strings.Contains(b, "Fazer o diagnóstico") {
		t.Error("esperando a resposta")
	}

	if c := mandaResultado(t, h, cred, l[0].ID, protocol.JobResult{Status: protocol.JobResultOK, FinishedAt: time.Now(), Diagnosis: diagnosticoRuim()}); c != http.StatusOK {
		t.Fatalf("resultado: %d", c)
	}
	if j, _, _ := st.JobForMachine(ctx, maqWin, l[0].ID); j.State != jobs.StateDone {
		t.Fatalf("job: %+v", j)
	}
	b = pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"Relógio adiantado 6 min", "O serviço de impressão está parado", "Um dos DNS da máquina não responde", "Diagnosticar de novo",
		"Origem &lt;b&gt;Hostil&lt;/b&gt; (7)", "mensagem do log", "2 problemas e 1 ponto de atenção", "Ligada há 3 h"} {
		if !strings.Contains(b, quer) {
			t.Errorf("aba sem %q", quer)
		}
	}
	if strings.Contains(b, `http-equiv="refresh"`) || strings.Contains(b, "<b>Hostil") {
		t.Error("recarga ou escape")
	}
	if b := pagina(h, "GET", aba, sessaoTeste, nil).Body.String(); !strings.Contains(b, "Relógio adiantado") || strings.Contains(b, "mensagem do log") {
		t.Error("a leitura vê o veredito, sem as mensagens do log")
	}

	// O segundo diagnóstico: só o que mudou vem marcado, e o anterior continua à mão.
	pagina(h, "POST", pede, sessaoAdmin, url.Values{})
	l2, _ := st.Jobs(ctx, maqWin, 10)
	d := diagnosticoRuim()
	d.Domain = &protocol.DiagDomain{Joined: true, Name: "exemplo.local", SecureChannel: new(bool)}
	mandaResultado(t, h, cred, l2[0].ID, protocol.JobResult{Status: protocol.JobResultOK, FinishedAt: time.Now(), Diagnosis: d})
	b = pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if n := strings.Count(b, `class="ach-novo"`); n != 1 || !strings.Contains(b, "Diagnósticos anteriores") || !strings.Contains(b, "diagnostico="+itoa(l[0].ID)) {
		t.Errorf("comparação: %d novos", n)
	}
	if b := pagina(h, "GET", aba+"&diagnostico="+itoa(l[0].ID), sessaoAdmin, nil).Body.String(); strings.Contains(b, "relação de confiança") {
		t.Error("o anterior não tem o domínio")
	}
	// Sem o retrato, o job falha.
	pagina(h, "POST", pede, sessaoAdmin, url.Values{})
	l3, _ := st.Jobs(ctx, maqWin, 10)
	mandaResultado(t, h, cred, l3[0].ID, protocol.JobResult{Status: protocol.JobResultOK, FinishedAt: time.Now()})
	if j, _, _ := st.JobForMachine(ctx, maqWin, l3[0].ID); j.State != jobs.StateFailed {
		t.Errorf("sem o retrato: %+v", j)
	}
}

// No robô: /diagnostico pede sem código (só leitura), avisa se já há um a caminho e manda o
// resultado no privado com o que fazer.
func TestDiagnosticoNoRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	r := novoRobo(t)
	if s := tgTexto(r.diz(t, "/diagnostico 60ef97e4")); !strings.Contains(s, "atualize o agente") {
		t.Errorf("agente anterior:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/diagnostico")); !strings.Contains(s, "Use /diagnostico nome") {
		t.Errorf("sem nome:\n%s", s)
	}
	if err := r.st.SetMachineCapabilities(ctx, maqDiag, []string{protocol.CapabilityDiagnose}); err != nil {
		t.Fatal(err)
	}
	if s := tgTexto(r.diz(t, "/diagnostico 60ef97e4")); !strings.Contains(s, "Diagnóstico pedido (job 1)") {
		t.Fatalf("pedido:\n%s", s)
	}
	b := tgBotao(r.diz(t, "/maquina 60ef97e4"), "Diagnóstico")
	if s := tgTexto(r.toca(t, b)); !strings.Contains(s, "Já há um diagnóstico a caminho (job 1)") {
		t.Errorf("de novo:\n%s", s)
	}
	// Várias máquinas: a lista; o botão pede.
	if b := tgBotao(r.diz(t, "/diagnostico vm"), "vm"); !strings.HasPrefix(b, "m:") {
		t.Errorf("lista: %q", b)
	}
	if ev, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar"}); len(ev) != 1 || ev[0].Remote != "telegram" {
		t.Errorf("trilha: %+v", ev)
	}
	d := diagnosticoRuim()
	if err := r.st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 1, MachineID: maqDiag, By: "thyago", ReceivedAt: time.Now(), Data: *d}); err != nil {
		t.Fatal(err)
	}
	_, _ = r.st.FinishJob(ctx, 1, jobs.StateDone, "diagnóstico coletado", time.Now())
	s := tgTexto(r.diz(t, "/ajuda")) + tgTexto(r.todas())
	for _, quer := range []string{"🩺 Diagnóstico de vm", "🔴 2 problemas e 1 ponto de atenção", "→ Acerte o relógio.", "⏱ Ligada há 3 h"} {
		if !strings.Contains(s, quer) {
			t.Errorf("resultado sem %q:\n%s", quer, s)
		}
	}
	// Falhou: a mensagem de sempre.
	r.diz(t, "/diagnostico 60ef97e4")
	_, _ = r.st.FinishJob(ctx, 2, jobs.StateExpired, "", time.Now())
	if s := tgTexto(r.diz(t, "/ajuda")) + tgTexto(r.todas()); !strings.Contains(s, "Job 2 · diagnóstico da máquina") {
		t.Errorf("vencido:\n%s", s)
	}
}
