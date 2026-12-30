package api_test

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// roboComCampanha: o parque por prédio e uma campanha criada pelo painel, com o Fórum de piloto (2) e a Sede depois (5).
func roboComCampanha(t *testing.T) (*roboTeste, campaign.Campaign) {
	t.Helper()
	r := novoRobo(t)
	ids := parquePorPredio(t, r.st)
	f := url.Values{"nome": {"tudo <b>de dezembro"}, "tipo": {"sistema_todas"}, "predio": {fmt.Sprint(ids["PREDIO SEDE"]), fmt.Sprint(ids["FORUM GERAL"])},
		"piloto": {"predio"}, "piloto_predio": {fmt.Sprint(ids["FORUM GERAL"])}, "observacao": {"24"}, "quando": {"prazo"}, "prazo": {"24"}, "reenvios": {"0"}}
	if l := local(pagina(r.h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, r.h, f))); !strings.HasSuffix(l, "?criada=1") {
		t.Fatal(l)
	}
	return r, maisNova(t, r.st)
}

// jobDaCampanha cria o job de um computador na etapa atual, no estado dado.
func jobDaCampanha(t *testing.T, st *store.Memory, id int64, idx int, maquina, estado, detalhe string) {
	t.Helper()
	jid, err := st.NextJobID(t.Context())
	if err == nil {
		err = st.CreateJob(t.Context(), jobs.Record{ID: jid, MachineID: maquina, Type: jobs.TypeRescan, CampaignID: id, CampaignIdx: idx, NotAfter: time.Now().Add(time.Hour)})
	}
	if err != nil {
		t.Fatal(err)
	}
	if estado == jobs.StatePending {
		return
	}
	if ok, err := st.FinishJob(t.Context(), jid, estado, detalhe, time.Now().UTC()); !ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestTelegramVerCampanhas(t *testing.T) {
	r := novoRobo(t)
	if s := tgTexto(r.diz(t, "/campanhas")); !strings.Contains(s, "Nenhuma em andamento") {
		t.Fatalf("sem campanhas:\n%s", s)
	}
	r, c := roboComCampanha(t)
	c.LaunchedIdx, c.State = 0, campaign.StatePaused
	c.Detail = "FORUM GERAL: 1 job(s) sem sucesso (1 falhou); retome (campaign resume) para aceitar e seguir. Jobs: job 1 falhou"
	if ok, err := r.st.SaveCampaign(t.Context(), c, campaign.StateRunning); !ok || err != nil {
		t.Fatal(ok, err)
	}
	jobDaCampanha(t, r.st, c.ID, 0, "EQ2001", jobs.StateDone, "")
	jobDaCampanha(t, r.st, c.ID, 0, "EQ2002", jobs.StateFailed, "0x80070643 <x>")

	cs := r.diz(t, "/campanhas")
	s := tgTexto(cs)
	for _, quer := range []string{"⏸️ nº 1 · tudo <b>de dezembro", "etapa 1 de 2 · 1 de 7 pronto · 1 falhou · 5 ainda não saíram", "retome para aceitar e seguir"} {
		if !strings.Contains(s, quer) {
			t.Errorf("lista sem %q:\n%s", quer, s)
		}
	}
	if strings.Contains(s, "campaign resume") || strings.Contains(s, "job 1") {
		t.Errorf("a lista fala do terminal:\n%s", s)
	}
	abre := tgBotao(cs, "nº 1")
	if abre != "k:1" {
		t.Fatalf("botão: %q", abre)
	}
	cs = r.toca(t, abre)
	s = tgTexto(cs)
	for _, quer := range []string{"pausada", "Leva: todas as atualizações do sistema aprovadas", "assim que o computador falar com o servidor, em até 1 dia", "◉ ", "1 de 2 pronto · 1 falhou",
		"○ ", "0 de 5 prontos · 5 ainda não saíram", "Criada por thyago", "Abrir no painel"} {
		if !strings.Contains(s, quer) {
			t.Errorf("andamento sem %q:\n%s", quer, s)
		}
	}
	if !strings.Contains(tgHTML(cs), `href="https://patchd.exemplo.local:8443/painel/campanhas/1"`) {
		t.Errorf("sem o link:\n%s", tgHTML(cs))
	}
	// Atualizar muda a mesma mensagem.
	if x := r.toca(t, tgBotao(cs, "Atualizar")); !tgTem(x, "editMessageText") || tgTem(x, "sendMessage") {
		t.Errorf("atualizar: %s", tgTexto(x))
	}
	falhas := r.toca(t, tgBotao(cs, "1 falhou"))
	if s := tgTexto(falhas); !strings.Contains(s, "1 computador não recebeu") || !strings.Contains(s, "EQ2002 · falhou") || !strings.Contains(s, "0x80070643 <x>") {
		t.Errorf("falhas:\n%s", s)
	}
	if s := tgTexto(r.toca(t, tgBotao(falhas, "EQ2002"))); !strings.Contains(s, "EQ2002") {
		t.Errorf("a máquina:\n%s", s)
	}
	if b := tgBotao(falhas, "Voltar"); b != "k:1" {
		t.Errorf("voltar: %q", b)
	}
	if s := tgTexto(r.toca(t, tgBotao(cs, "Por prédio"))); strings.Index(s, "Forum") > strings.Index(s, "Sede") || !strings.Contains(s, "5 ainda não saíram") {
		t.Errorf("por prédio:\n%s", s)
	}
	// Pelo número, pelo nome sem acento, e a que não existe.
	for arg, quer := range map[string]string{"1": "Andamento", "#1": "Andamento", "DEZEMBRO": "Andamento", "99": "Nenhuma campanha com 99"} {
		if s := tgTexto(r.diz(t, "/campanhas "+arg)); !strings.Contains(s, quer) {
			t.Errorf("/campanhas %s:\n%s", arg, s)
		}
	}
	for _, d := range []string{"k:99", "k:0", "k:-1", "k:x", "u:"} {
		if s := tgTexto(r.toca(t, d)); strings.Contains(s, "Andamento") {
			t.Errorf("%s abriu algo:\n%s", d, s)
		}
	}
	// Encerrada: sai das abertas, e fica no fim da lista.
	terminaCampanha(t, r.st, 1, campaign.StateDone, "todas as etapas concluídas")
	if s := tgTexto(r.diz(t, "/campanhas")); !strings.Contains(s, "Nenhuma em andamento") || !strings.Contains(s, "✅ nº 1 · tudo <b>de dezembro · concluída") {
		t.Errorf("encerrada:\n%s", s)
	}
	if !slices.ContainsFunc(r.todas(), func(c tgChamada) bool {
		return c.Metodo == "setMyCommands" && strings.Contains(fmt.Sprint(c.P["commands"]), "campanhas")
	}) {
		t.Error("fora do menu do aplicativo")
	}
}

// Comandar pelo robô: a confirmação diz o que acontece, o código do autenticador vale uma vez, e tudo fica na trilha.
func TestTelegramComandarCampanhas(t *testing.T) {
	r, c := roboComCampanha(t)
	estado := func() campaign.Campaign {
		t.Helper()
		c, ok, err := r.st.Campaign(t.Context(), 1)
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		return c
	}
	cs := r.toca(t, "k:1")
	if tgBotao(cs, "Retomar") != "" || tgBotao(cs, "Reenviar") != "" || tgBotao(cs, "Arquivar") != "" {
		t.Errorf("em andamento, sobra botão: %s", tgTexto(cs))
	}
	pausa := tgBotao(cs, "Pausar")
	if s := tgTexto(r.toca(t, pausa)); !strings.Contains(s, "Pausar a campanha nº 1 · tudo <b>de dezembro") || !strings.Contains(s, "os jobs já criados seguem") || !strings.Contains(s, "Pausar como thyago?") {
		t.Fatalf("confirmação:\n%s", s)
	}
	if estado().State != campaign.StateRunning {
		t.Fatal("pausou sem o código")
	}
	cs = r.confirma(t, pausa)
	if s := tgTexto(cs); !strings.Contains(s, "✅ Pausada por thyago") {
		t.Fatalf("pausar:\n%s", s)
	}
	if x := estado(); x.State != campaign.StatePaused || x.Detail != "pausada por thyago" {
		t.Fatalf("pausada: %+v", x)
	}
	if tgBotao(cs, "Abrir a campanha") != "k:1" {
		t.Error("o resultado não leva à campanha")
	}
	// Pausar de novo, pelo botão velho: nada muda.
	if s := tgTexto(r.confirma(t, pausa)); !strings.Contains(s, "⚠️ Nada mudou: a campanha está pausada") {
		t.Errorf("pausar a pausada:\n%s", s)
	}
	retoma := tgBotao(r.toca(t, "k:1"), "Retomar")
	// O servidor a pausou de novo, por falha, depois que a pessoa abriu a tela: o botão velho não aceita falha que ninguém viu.
	x := estado()
	x.State, x.Detail, x.LaunchedIdx, x.UpdatedAt = campaign.StatePaused, "FORUM GERAL: 1 job(s) sem sucesso", 0, x.UpdatedAt.Add(time.Minute)
	if ok, err := r.st.SaveCampaign(t.Context(), x, campaign.StatePaused); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if s := tgTexto(r.confirma(t, retoma)); !strings.Contains(s, "Nada mudou: a campanha mudou desde que você a abriu") || estado().State != campaign.StatePaused {
		t.Errorf("retomar o que não viu:\n%s", s)
	}
	ev, _ := r.st.AuditEvents(t.Context(), store.AuditFilter{Action: "campanha.alterar"})
	if len(ev) != 1 || ev[0].Username != "thyago" || ev[0].Remote != "telegram" || ev[0].Target != "campanha 1" || ev[0].Detail != "pausar · 0 job(s) cancelado(s) · via Telegram" {
		t.Errorf("trilha: %+v", ev)
	}
	_ = c
}

func TestTelegramReenviarCancelarArquivar(t *testing.T) {
	r, c := roboComCampanha(t)
	c.State, c.LaunchedIdx, c.Detail = campaign.StatePaused, 0, "FORUM GERAL: 2 job(s) sem sucesso"
	if ok, err := r.st.SaveCampaign(t.Context(), c, campaign.StateRunning); !ok || err != nil {
		t.Fatal(ok, err)
	}
	jobDaCampanha(t, r.st, 1, 0, "EQ2001", jobs.StateExpired, "")
	jobDaCampanha(t, r.st, 1, 0, "EQ2002", jobs.StateRejected, "assinatura")
	cs := r.toca(t, "k:1")
	if s := tgTexto(cs); !strings.Contains(s, "Retomar aceita as falhas e segue. Reenviar tenta de novo antes de seguir.") || tgBotao(cs, "1 que recusou") == "" {
		t.Fatalf("pausada com falhas:\n%s", s)
	}
	if s := tgTexto(r.confirma(t, tgBotao(cs, "1 que falhou"))); !strings.Contains(s, "Reenvio pedido por thyago: sai no próximo minuto") {
		t.Fatalf("reenviar:\n%s", s)
	}
	if x, _, _ := r.st.Campaign(t.Context(), 1); x.State != campaign.StateRunning || !strings.Contains(x.Detail, "(expirado)") {
		t.Errorf("reenvio: %+v", x)
	}
	jobDaCampanha(t, r.st, 1, 0, "EQ2001", jobs.StatePending, "")
	if s := tgTexto(r.confirma(t, tgBotao(r.toca(t, "k:1"), "Cancelar"))); !strings.Contains(s, "✅ Cancelada por thyago: 1 job cancelado") {
		t.Errorf("cancelar:\n%s", s)
	}
	cs = r.toca(t, "k:1")
	if tgBotao(cs, "Pausar") != "" || tgBotao(cs, "Cancelar") != "" || tgBotao(cs, "Atualizar") != "" {
		t.Errorf("cancelada, com botão: %s", tgTexto(cs))
	}
	if s := tgTexto(r.confirma(t, tgBotao(cs, "Arquivar"))); !strings.Contains(s, "Arquivada, por thyago") {
		t.Errorf("arquivar:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/campanhas")); strings.Contains(s, "nº 1") {
		t.Errorf("arquivada na lista:\n%s", s)
	}
	if cs := r.diz(t, "/campanhas 1"); !strings.Contains(tgTexto(cs), "arquivada") || tgBotao(cs, "Desarquivar") == "" {
		t.Errorf("arquivada, pelo número:\n%s", tgTexto(cs))
	}
	for _, a := range []string{"campanha.reenviar", "campanha.alterar", "campanha.arquivar"} {
		if ev, _ := r.st.AuditEvents(t.Context(), store.AuditFilter{Action: a}); len(ev) != 1 || ev[0].Remote != "telegram" || !strings.HasSuffix(ev[0].Detail, "via Telegram") {
			t.Errorf("%s: %+v", a, ev)
		}
	}
}

// O atendimento acompanha, e não comanda: os botões não aparecem, e o do administrador é recusado no toque e na confirmação.
func TestTelegramCampanhasNoAtendimento(t *testing.T) {
	par := &parametrosVivos{parametrosFixos: parametrosFixos{}}
	par.muda(api.TelegramSupportKey, "1")
	r := novoRobo(t, api.WithSettings(par))
	parquePorPredio(t, r.st)
	if l := local(pagina(r.h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, r.h, formCampanha()))); l != "/painel/campanhas/1?criada=1" {
		t.Fatal(l)
	}
	pausa := tgBotao(r.toca(t, "k:1"), "Pausar")
	if err := r.st.SetTelegramRole(t.Context(), panel.SourceAD, "thyago", panel.RoleSupport); err != nil {
		t.Fatal(err)
	}
	cs := r.diz(t, "/campanhas 1")
	if s := tgTexto(cs); !strings.Contains(s, "Andamento") || tgBotao(cs, "Atualizar") == "" {
		t.Errorf("o atendimento não acompanha:\n%s", s)
	}
	if tgBotao(cs, "Pausar") != "" || tgBotao(cs, "Cancelar") != "" {
		t.Error("botão do administrador na conversa do atendimento")
	}
	// Ao atualizar a mensagem no lugar, os botões também não voltam.
	if x := r.toca(t, "u:1"); tgBotao(x, "Pausar") != "" || !tgTem(x, "editMessageText") {
		t.Errorf("ao atualizar: %v", tgBotoes(x))
	}
	for _, op := range []string{"a:", "c:", "m:"} {
		if s := tgTexto(r.toca(t, op+pausa[2:])); !strings.Contains(s, "Só um administrador") {
			t.Errorf("%s:\n%s", op, s)
		}
	}
	if x, _, _ := r.st.Campaign(t.Context(), 1); x.State != campaign.StateRunning {
		t.Errorf("mudou: %+v", x)
	}
	if err := r.st.SetTelegramRole(t.Context(), panel.SourceAD, "thyago", panel.RoleRead); err != nil {
		t.Fatal(err)
	}
	for _, x := range [][]tgChamada{r.diz(t, "/campanhas"), r.toca(t, "k:1"), r.toca(t, "u:1")} {
		if s := tgTexto(x); strings.Contains(s, "Andamento") || strings.Contains(s, "nº 1") {
			t.Errorf("quem não usa o robô leu:\n%s", s)
		}
	}
}

// Executar de novo leva à conferência com os dados da que terminou; a que repete aparece na lista e para com o código.
func TestTelegramExecutarDeNovoERepetir(t *testing.T) {
	r, velha := roboComCampanha(t)
	if tgBotao(r.toca(t, "k:1"), "Executar de novo") != "" {
		t.Error("em andamento, já oferece executar de novo")
	}
	terminaCampanha(t, r.st, 1, campaign.StateDone, "todas as etapas concluídas")
	cs := r.toques(t, r.toca(t, "k:1"), "Executar de novo")
	querTexto(t, "conferência", cs, "Confira a campanha", "tudo <b>de dezembro", "7 equipamentos", "1º: Piloto — ")
	cs = r.toques(t, cs, "Repetir", "Todo mês", "10", "08:00", "Pronto", "Criar a campanha")
	querTexto(t, "código", cs, "código de 6 dígitos")
	querTexto(t, "criada", r.diz(t, codigoAgora(r.segredo, -1)), "nº 2, com 7 equipamentos", "Repete todo mês, no dia 10, às 08:00")
	nova := maisNova(t, r.st)
	if nova.Origin() != 1 || nova.Type != velha.Type || nova.Scope.Pilot == nil {
		t.Errorf("%+v", nova)
	}
	cs = r.diz(t, "/campanhas")
	querTexto(t, "lista", cs, "1 campanha repete; a próxima vez é em")
	querTexto(t, "as que repetem", r.toques(t, cs, "As que repetem (1)"), "nº 2 · tudo <b>de dezembro", "todo mês, no dia 10, às 08:00; a próxima em")
	cs = r.toca(t, "k:2")
	querTexto(t, "andamento", cs, "🔁 Repete todo mês, no dia 10")
	r.delta = 0 // o código de antes já foi
	para := tgBotao(cs, "Parar de repetir")
	querTexto(t, "parar", r.confirma(t, para), "✅ A campanha não repete mais, por thyago")
	if _, on, _ := r.st.CampaignRepeat(t.Context(), 1); on {
		t.Error("ainda repete")
	}
	if c, _, _ := r.st.Campaign(t.Context(), 2); c.State != campaign.StateRunning {
		t.Errorf("a execução parou junto: %s", c.State)
	}
	querTexto(t, "parar de novo", r.confirma(t, para), "Nada mudou: a campanha já não repetia")
	if ev, _ := r.st.AuditEvents(t.Context(), store.AuditFilter{Action: "campanha.repetir.parar"}); len(ev) != 1 || ev[0].Remote != "telegram" {
		t.Errorf("%+v", ev)
	}
}

// O /resumo mostra a campanha parada, que espera alguém, e não a que está andando.
func TestTelegramResumoComCampanhaPausada(t *testing.T) {
	r, _ := roboComCampanha(t)
	if s := tgTexto(r.diz(t, "/resumo")); strings.Contains(s, "campanha") {
		t.Errorf("em andamento:\n%s", s)
	}
	terminaCampanha(t, r.st, 1, campaign.StatePaused, "Piloto passou do limite de falhas")
	querTexto(t, "resumo", r.diz(t, "/resumo"), "⏸️ 1 campanha pausada · /campanhas")
}
