package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func ehWindows(t *testing.T, st *store.Memory, id string) {
	t.Helper()
	if _, err := st.SaveInventory(context.Background(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: id + "-win",
		OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: "vm"}}); err != nil {
		t.Fatal(err)
	}
}

// A correção rápida pelo painel: o achado do diagnóstico traz o botão; o job leva só o nome;
// uma por vez; fora do catálogo ou do sistema, nada; a leitura não corrige; o resultado aparece.
func TestCorrecaoRapidaNoPainel(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	aba, corrige := "/painel/maquinas/"+maqWin+"?aba=diagnostico", "/painel/maquinas/"+maqWin+"/corrigir"
	pede := func(sessao, fix string) (int, string) {
		r := pagina(h, "POST", corrige, sessao, url.Values{"correcao": {fix}})
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	if _, loc := pede(sessaoAdmin, jobs.QuickFixPrint); !strings.Contains(loc, "atualize o agente") {
		t.Errorf("agente anterior: %s", loc)
	}
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose, protocol.CapabilityQuickFix})
	if _, loc := pede(sessaoAdmin, jobs.QuickFixLock); !strings.Contains(loc, "não serve") || strings.Contains(pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(), jobs.QuickFixLock) {
		t.Errorf("agente que ainda não bloqueia a tela: %s", loc)
	}
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose, protocol.CapabilityQuickFix, protocol.CapabilityLockScreen})
	b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	for _, q := range jobs.QuickFixesFor("windows") {
		if q.Check != "" { // as de segurança ficam na aba Segurança
			if strings.Contains(b, q.ID) {
				t.Errorf("%s na aba Diagnóstico", q.ID)
			}
			continue
		}
		if !strings.Contains(b, `value="`+q.ID+`"`) || !strings.Contains(b, q.Label) {
			t.Errorf("sem %s", q.ID)
		}
	}
	if strings.Contains(pagina(h, "GET", aba, sessaoTeste, nil).Body.String(), "/corrigir") {
		t.Error("a leitura não vê os botões")
	}
	if c, _ := pede(sessaoTeste, jobs.QuickFixPrint); c != http.StatusForbidden {
		t.Errorf("leitura: %d", c)
	}
	if _, loc := pede(sessaoAdmin, "formatar"); !strings.Contains(loc, "não serve ao sistema") {
		t.Errorf("fora do catálogo: %s", loc)
	}
	n, _ := st.NextJobID(ctx)
	if err := st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: n, MachineID: maqWin, By: "ana", ReceivedAt: time.Now(), Data: *diagnosticoRuim()}); err != nil {
		t.Fatal(err)
	}
	if b := pagina(h, "GET", aba, sessaoAdmin, nil).Body.String(); strings.Count(b, `class="corrigir"`) != 2 {
		t.Error("os achados do relógio e da impressão trazem o botão")
	}
	if _, loc := pede(sessaoAdmin, jobs.QuickFixPrint); strings.Contains(loc, "erro") {
		t.Fatalf("pedido: %s", loc)
	}
	l, _ := st.Jobs(ctx, maqWin, 10)
	j, _, _ := st.JobForMachine(ctx, maqWin, l[0].ID)
	if len(l) != 1 || j.Type != jobs.TypeQuickFix || !strings.Contains(j.Payload, `"params":{"fix":"impressao"}`) {
		t.Fatalf("job: %+v", j)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "correcao.pedir"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "Destravar a impressão") {
		t.Errorf("trilha: %+v", ev)
	}
	if _, loc := pede(sessaoAdmin, jobs.QuickFixDNS); !strings.Contains(loc, "já há uma correção em andamento") {
		t.Errorf("duas ao mesmo tempo: %s", loc)
	}
	b = pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Destravar a impressão: pedido por thyago") || !strings.Contains(b, `http-equiv="refresh"`) || strings.Contains(b, "/corrigir") {
		t.Error("esperando")
	}
	mandaResultado(t, h, cred, j.ID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: "a impressão não voltou <x>", FinishedAt: time.Now()})
	b = pagina(h, "GET", aba, sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, `class="aviso erro"`) || !strings.Contains(b, "a impressão não voltou &lt;x&gt;") || !strings.Contains(b, "/corrigir") {
		t.Error("a falha aparece, e dá para tentar de novo")
	}
}

// No robô: a correção pede confirmação e código; o diagnóstico traz os botões do que sugeriu.
func TestCorrecaoRapidaNoRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	r := novoRobo(t)
	ehWindows(t, r.st, maqDiag)
	if tgBotao(r.diz(t, "/maquina 60ef97e4"), "Correções rápidas") != "" {
		t.Error("agente anterior sem o botão")
	}
	_ = r.st.SetMachineCapabilities(ctx, maqDiag, []string{protocol.CapabilityDiagnose, protocol.CapabilityQuickFix})
	menu := r.toca(t, tgBotao(r.diz(t, "/maquina 60ef97e4"), "Correções rápidas"))
	b := tgBotao(menu, "Destravar a impressão")
	if !strings.HasPrefix(b, "a:") || tgBotao(menu, "Windows Update") == "" {
		t.Fatalf("menu: %s", tgTexto(menu))
	}
	if s := tgTexto(r.toca(t, b)); !strings.Contains(s, "Pedir como thyago?") || !strings.Contains(s, "quem imprimiu manda de novo") {
		t.Errorf("confirmação:\n%s", s)
	}
	if l, _ := r.st.Jobs(ctx, maqDiag, 10); len(l) != 0 {
		t.Error("sem o código, nada")
	}
	if s := tgTexto(r.confirma(t, b)); !strings.Contains(s, "✅ Destravar a impressão pedido por thyago: job 1") {
		t.Fatalf("pedido:\n%s", s)
	}
	if s := tgTexto(r.confirma(t, b)); !strings.Contains(s, "⚠️ Nada foi pedido: já há uma correção em andamento") {
		t.Errorf("repetido:\n%s", s)
	}
	_, _ = r.st.FinishJob(ctx, 1, jobs.StateDone, "fila vazia", time.Now())
	r.diz(t, "/ajuda")
	if s := tgTexto(r.todas()); !strings.Contains(s, "✅ Job 1 · correção rápida: Destravar a impressão") {
		t.Errorf("resultado:\n%s", s)
	}
	// O diagnóstico com a correção num toque.
	r.diz(t, "/diagnostico 60ef97e4")
	_ = r.st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 2, MachineID: maqDiag, By: "thyago", ReceivedAt: time.Now(), Data: *diagnosticoRuim()})
	_, _ = r.st.FinishJob(ctx, 2, jobs.StateDone, "", time.Now())
	r.diz(t, "/ajuda")
	all := r.todas()
	if tgBotao(all, "🔧 Acertar o relógio") == "" {
		t.Errorf("sem o botão da correção sugerida:\n%s", tgTexto(all))
	}
}

// Toda correção de segurança aponta uma conferência que existe, e uma só por sistema.
func TestCorrecoesDeSegurancaTemConferencia(t *testing.T) {
	for _, so := range []string{"windows", "darwin", "linux"} {
		seen := map[string]bool{}
		for _, q := range jobs.QuickFixesFor(so) {
			if q.Check == "" {
				continue
			}
			if _, ok := posture.ByID(q.Check); !ok || seen[q.Check] {
				t.Errorf("%s: %s aponta %q", so, q.ID, q.Check)
			}
			seen[q.Check] = true
		}
	}
}

// A aba Segurança corrige o que ela aponta: o botão só no achado, só para quem administra e só
// no agente que anuncia; o resultado aparece nela, e não na aba Diagnóstico.
func TestCorrecaoDeSegurancaNoPainel(t *testing.T) {
	ctx := context.Background()
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	ruim := posturaWin(func(p *protocol.Posture) { p.Firewall.Enabled, p.SMB1 = bp(false), bp(true) })
	checkinCom(t, h, cred, ruim)
	ver := func(aba, sessao string) string {
		return pagina(h, "GET", "/painel/maquinas/"+maqWin+"?aba="+aba, sessao, nil).Body.String()
	}
	pede := func(fix string) string {
		loc, _ := url.QueryUnescape(pagina(h, "POST", "/painel/maquinas/"+maqWin+"/corrigir", sessaoAdmin, url.Values{"correcao": {fix}}).Header().Get("Location"))
		return loc
	}
	// Agente com as correções do atendimento, mas não com as de segurança.
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityQuickFix})
	if strings.Contains(ver("seguranca", sessaoAdmin), "/corrigir") || !strings.Contains(pede(jobs.SecurityFixFirewall), "não serve") {
		t.Error("agente anterior às correções de segurança")
	}
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix})
	b := ver("seguranca", sessaoAdmin)
	if strings.Count(b, `name="correcao"`) != 2 || !strings.Contains(b, `value="`+jobs.SecurityFixFirewall+`"`) || !strings.Contains(b, `value="`+jobs.SecurityFixSMB1+`"`) {
		t.Error("um botão por achado")
	}
	if strings.Contains(ver("seguranca", sessaoTeste), "/corrigir") {
		t.Error("a leitura não vê os botões")
	}
	if loc := pede(jobs.SecurityFixFirewall); !strings.HasSuffix(loc, "?aba=seguranca") {
		t.Fatalf("pedido: %s", loc)
	}
	b = ver("seguranca", sessaoAdmin)
	if strings.Contains(b, "/corrigir") || !strings.Contains(b, `http-equiv="refresh"`) || !strings.Contains(b, "pedido por thyago") {
		t.Error("esperando")
	}
	l, _ := st.Jobs(ctx, maqWin, 1)
	mandaResultado(t, h, cred, l[0].ID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: "a política de grupo (GPO) manda <b>", FinishedAt: time.Now()})
	if b = ver("seguranca", sessaoAdmin); !strings.Contains(b, "a política de grupo (GPO) manda &lt;b&gt;") || !strings.Contains(b, "/corrigir") {
		t.Error("a falha aparece na aba Segurança")
	}
	if strings.Contains(ver("diagnostico", sessaoAdmin), "política de grupo (GPO)") {
		t.Error("o resultado da segurança não vai para a aba Diagnóstico")
	}
}

// /seguranca no robô: o parque; um computador, com o botão que pede confirmação e código.
func TestSegurancaNoRobo(t *testing.T) {
	ctx := context.Background()
	r := novoRobo(t)
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	if s := tgTexto(r.diz(t, "/seguranca")); !strings.Contains(s, "Nenhum computador informou") {
		t.Errorf("sem dados:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/seguranca 92fc3b93")); !strings.Contains(s, "ainda não informa a segurança") {
		t.Errorf("máquina sem dados:\n%s", s)
	}
	if tgBotao(r.diz(t, "/maquina 92fc3b93"), "Segurança") != "" {
		t.Error("sem dados não há botão")
	}
	checkinCom(t, r.h, cred, posturaWin(nil))
	checkinCom(t, r.h, cred, posturaWin(func(p *protocol.Posture) {
		p.Firewall.Enabled = bp(false)
		p.Admins = append(p.Admins, protocol.PostureAdmin{Name: `EXEMPLO\<b>ana</b>`})
	}))
	_ = r.st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix})
	s := tgTexto(r.diz(t, "/seguranca"))
	for _, quer := range []string{"🔴 1 com problema grave", "O que mais expõe", "• Firewall: 1", "Pioraram nas últimas 24 h", "EXEMPLO\\<b>ana</b>"} {
		if !strings.Contains(s, quer) {
			t.Errorf("parque sem %q:\n%s", quer, s)
		}
	}
	um := r.toca(t, tgBotao(r.diz(t, "/maquina 92fc3b93"), "Segurança"))
	if s := tgTexto(um); !strings.Contains(s, "🔴 Firewall: desligado") {
		t.Errorf("máquina:\n%s", s)
	}
	q, _ := jobs.QuickFixByID(jobs.SecurityFixFirewall)
	bt := tgBotao(um, q.Label)
	if !strings.HasPrefix(bt, "a:") {
		t.Fatalf("botão da correção: %q\n%s", bt, tgTexto(um))
	}
	if s := tgTexto(r.confirma(t, bt)); !strings.Contains(s, "✅ "+q.Label+" pedido por thyago") {
		t.Errorf("pedido:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/seguranca 92fc3b93")); !strings.Contains(s, "⏳") {
		t.Errorf("esperando:\n%s", s)
	}
}
