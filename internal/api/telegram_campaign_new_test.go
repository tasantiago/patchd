package api_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// toques aperta, na ordem, os botões com estes textos, e devolve a última tela.
func (r *roboTeste) toques(t *testing.T, cs []tgChamada, textos ...string) []tgChamada {
	t.Helper()
	for _, x := range textos {
		b := tgBotao(cs, x)
		if b == "" {
			t.Fatalf("falta o botão %q em:\n%s\n%v", x, tgTexto(cs), tgBotoes(cs))
		}
		if len(b) > 64 {
			t.Fatalf("o dado do botão %q passa de 64 bytes: %s", x, b)
		}
		cs = r.toca(t, b)
	}
	return cs
}

func querTexto(t *testing.T, onde string, cs []tgChamada, quer ...string) {
	t.Helper()
	s := tgTexto(cs)
	for _, x := range quer {
		if !strings.Contains(s, x) {
			t.Errorf("%s sem %q:\n%s", onde, x, s)
		}
	}
}

// O caminho inteiro só com toques e o código, e a campanha igual à que o painel criaria com os mesmos campos.
func TestTelegramCriarCampanha(t *testing.T) {
	r, doPainel := roboComCampanha(t)
	cs := r.toques(t, r.diz(t, "/campanhas"), "Nova campanha")
	querTexto(t, "o quê", cs, "Nova campanha · 1 de 4", "O que ela leva?")
	cs = r.toques(t, cs, "Todas as atualizações do sistema")
	querTexto(t, "onde", cs, "2 de 4", "nada ainda")
	if tgBotao(cs, "Pronto") != "" {
		t.Error("Pronto sem escolher nada")
	}
	if tgTem(cs, "sendMessage") {
		t.Error("a montagem é uma mensagem só")
	}
	cs = r.toques(t, cs, "Sede", "Geral (2)")
	querTexto(t, "onde, com dois", cs, "7 equipamentos")
	cs = r.toques(t, cs, "Pronto", "Um prédio primeiro")
	querTexto(t, "piloto", cs, "3 de 4", "Qual prédio vai primeiro?")
	cs = r.toques(t, cs, "Geral (2)", "1 dia", "Assim que falar", "1 dia")
	querTexto(t, "conferência", cs, "Confira a campanha", "Atualizações do sistema · ", "Leva: todas as atualizações do sistema aprovadas", "7 equipamentos", "1º: Piloto — ", "observa por 1 dia",
		"2º: Demais equipamentos do escopo", "em até 1 dia", "Nada saiu ainda")
	if n := len(campanhasDe(t, r.st)); n != 1 {
		t.Fatalf("a conferência criou: %d", n)
	}
	cs = r.toques(t, cs, "Criar a campanha")
	querTexto(t, "código", cs, "Para criar como thyago", "código de 6 dígitos")
	cs = r.diz(t, codigoAgora(r.segredo, 0))
	querTexto(t, "criada", cs, "✅ Criada por thyago: nº 2, com 7 equipamentos")
	if b := tgBotao(cs, "Acompanhar"); b != "k:2" {
		t.Errorf("acompanhar: %q", b)
	}
	c := maisNova(t, r.st)
	igual := c
	igual.ID, igual.Name, igual.CreatedAt, igual.UpdatedAt = doPainel.ID, doPainel.Name, doPainel.CreatedAt, doPainel.UpdatedAt
	if !reflect.DeepEqual(igual, doPainel) {
		t.Errorf("o robô criou diferente do painel:\n%+v\n%+v", igual, doPainel)
	}
	ev, _ := r.st.AuditEvents(t.Context(), store.AuditFilter{Action: "campanha.criar"})
	if len(ev) != 2 || ev[0].Remote != "telegram" || ev[0].Username != "thyago" || !strings.HasSuffix(ev[0].Detail, "via Telegram") {
		t.Errorf("trilha: %+v", ev)
	}
	// O rascunho acabou: os botões dele não criam outra.
	for _, b := range []string{"criar:", "ir:resumo"} {
		r.toca(t, "w:"+strings.Split(tgBotao(cs, "Acompanhar")+":x", ":")[1]+":"+b)
	}
	if n := len(campanhasDe(t, r.st)); n != 2 {
		t.Errorf("campanhas: %d", n)
	}
}

func campanhasDe(t *testing.T, st *store.Memory) []campaign.Campaign {
	t.Helper()
	l, err := st.Campaigns(t.Context(), 100)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Andares, piloto por andar, horário escrito, nome escrito; e o código mandado cedo não vira nome.
func TestTelegramCampanhaPorAndar(t *testing.T) {
	r := novoRobo(t)
	parquePorPredio(t, r.st)
	cs := r.toques(t, r.diz(t, "/campanhas nova"), "Reiniciar quem precisa", "30 min", "Andares", "1º andar", "2º andar", "Voltar")
	querTexto(t, "onde", cs, "3 equipamentos")
	if tgBotao(cs, "2 andares") == "" {
		t.Errorf("os andares marcados: %v", tgBotoes(cs))
	}
	cs = r.toques(t, cs, "Pronto", "Um andar primeiro", "2º andar", "Sem observação")
	querTexto(t, "quando", cs, "falta cadastrá-la em")
	if tgBotao(cs, "Na janela") != "" {
		t.Error("oferece a janela que o prédio não tem")
	}
	cs = r.toques(t, cs, "Em horário fixo", "Outra hora")
	querTexto(t, "hora", cs, "Escreva a hora")
	cs = r.diz(t, "25:90")
	querTexto(t, "hora errada", cs, "A hora vai como 02:00")
	if !tgTem(cs, "deleteMessage") {
		t.Error("o texto fica no meio da conversa")
	}
	cs = r.toques(t, r.diz(t, "01:30"), "2 h")
	querTexto(t, "conferência", cs, "Reinício pendente · ", "onde houver reinício pendente, com aviso de 30 min", "1º: Piloto — ", "2º andar, 1", "sem observação", "todo dia, das 01:30 às 03:30")
	r.toques(t, cs, "Nome")
	cs = r.diz(t, "123456")
	querTexto(t, "código cedo", cs, "parece o código do autenticador")
	cs = r.diz(t, "Reinício da Sede <1>")
	querTexto(t, "nome", cs, "Reinício da Sede <1>", "Confira a campanha")
	r.toques(t, cs, "Criar a campanha")
	querTexto(t, "criada", r.diz(t, codigoAgora(r.segredo, 0)), "Criada por thyago: nº 1, com 3 equipamentos")
	c := maisNova(t, r.st)
	if c.Name != "Reinício da Sede <1>" || c.RebootDelay != 30*time.Minute || c.Observe != 0 || c.Daily == nil || c.Daily.Start != 90*time.Minute || c.Daily.Duration != 2*time.Hour ||
		c.Scope.Pilot == nil || c.Scope.Pilot.Kind != campaign.PilotFloor || len(c.Scope.Floors) != 2 {
		t.Errorf("%+v %+v", c, c.Scope)
	}
}

// O que muda entre a conferência e o código não passa; e a pessoa confere de novo sem recomeçar.
func TestTelegramCampanhaMudouNoMeio(t *testing.T) {
	r := novoRobo(t)
	parquePorPredio(t, r.st)
	tombosComMaisUm(t, r.st)
	cs := r.toques(t, r.diz(t, "/campanha nova"), "Buscar atualizações", "Todos:", "Pronto", "todos de uma vez", "Assim que falar", "6 horas")
	querTexto(t, "conferência", cs, "Sem piloto: todos recebem na primeira liberação", "7 equipamentos")
	r.toques(t, cs, "Criar a campanha")
	entraNoForum(t, r.st, "EQ2003")
	cs = r.diz(t, codigoAgora(r.segredo, -1))
	querTexto(t, "mudou", cs, "⚠️ Nada foi criado: os equipamentos mudaram desde a conferência")
	if n := len(campanhasDe(t, r.st)); n != 0 {
		t.Fatal("criou")
	}
	cs = r.toques(t, cs, "Conferir de novo")
	querTexto(t, "de novo", cs, "8 equipamentos")
	// Voltar da espera do código desfaz a espera: o código seguinte não cria nada.
	cs = r.toques(t, cs, "Criar a campanha", "Voltar à conferência")
	querTexto(t, "sem espera", r.diz(t, codigoAgora(r.segredo, 0)), "Nada esperando o código")
	r.toques(t, cs, "Criar a campanha")
	querTexto(t, "criada", r.diz(t, codigoAgora(r.segredo, 1)), "com 8 equipamentos")
}

func TestTelegramCampanhaDesistir(t *testing.T) {
	r := novoRobo(t)
	parquePorPredio(t, r.st)
	cs := r.diz(t, "/campanhas nova")
	velho := tgBotao(cs, "Buscar atualizações")
	querTexto(t, "descartar", r.toques(t, cs, "Descartar"), "nada foi criado")
	if cs := r.toca(t, velho); tgTem(cs, "editMessageText") || tgTem(cs, "sendMessage") {
		t.Error("o rascunho descartado ainda responde")
	}
	r.toques(t, r.diz(t, "/campanhas nova"), "Buscar atualizações", "Sede", "Pronto", "todos de uma vez", "Assim que falar", "1 hora", "Criar a campanha")
	querTexto(t, "/cancelar", r.diz(t, "/cancelar"), "Nada foi criado")
	querTexto(t, "depois", r.diz(t, codigoAgora(r.segredo, 0)), "Nada esperando o código")
	r.diz(t, "/campanhas nova")
	querTexto(t, "/cancelar no meio", r.diz(t, "/cancelar"), "Campanha descartada")
	querTexto(t, "/cancelar sem nada", r.diz(t, "/cancelar"), "Nada em andamento")
	// Os toques inventados não derrubam nem criam nada.
	id := strings.Split(tgBotao(r.diz(t, "/campanhas nova"), "Buscar atualizações"), ":")[1]
	for _, x := range []string{"", ":", "criar:", "ir:resumo", "ir:nada", "pag:-9", "pag:99999999999999999999", "tipo:uninstall", "tipo:x", "item:x", "prog:x", "aviso:7", "obs:5", "prazo:9", "hora:", "hora:9", "hora:0230",
		"dur:1", "predio:999", "predio:-1", "andares:999", "andar:x", "pp:1", "pab:999", "pa:x", "onde-ok:", "itens-ok:", "texto:x", "quando:nunca", "piloto:x", "sem:", "limpar:", strings.Repeat("9", 300)} {
		r.toca(t, "w:"+id+":"+x)
	}
	if n := len(campanhasDe(t, r.st)); n != 0 {
		t.Errorf("campanhas: %d", n)
	}
}

// Os KBs: os aprovados para marcar, e os escritos.
func TestTelegramCampanhaDeKBs(t *testing.T) {
	r := novoRobo(t)
	parquePorPredio(t, r.st)
	for i, kb := range []string{"KB5127648", "KB5127648", "KB5130001"} {
		if _, err := r.st.ApprovePatch(t.Context(), store.PatchApproval{Item: fmt.Sprintf("CVE-2026-100%d", i), FixedIn: "Windows 11 (" + kb + ")", ApprovedBy: "ana"}); err != nil {
			t.Fatal(err)
		}
	}
	cs := r.toques(t, r.diz(t, "/campanhas nova"), "KBs do Windows")
	if tgBotao(cs, "KB5127648 · 2 CVEs") == "" || tgBotao(cs, "Pronto") != "" {
		t.Fatalf("%v", tgBotoes(cs))
	}
	cs = r.toques(t, cs, "KB5127648", "Escrever")
	querTexto(t, "escrever", cs, "KB5127648, separados por vírgula")
	querTexto(t, "errado", r.diz(t, "curl"), "Não entendi “curl”")
	cs = r.toques(t, r.diz(t, "5140002, kb5127648"), "Pronto, com 2", "Sede", "Pronto", "todos de uma vez", "Assim que falar", "3 dias")
	querTexto(t, "conferência", cs, "Leva: KB5127648, KB5140002", "Sem aprovação em Patch, ninguém recebe hoje: KB5140002", "Windows: KB5127648, KB5140002 · ")
	// Mudar o tipo na conferência volta direto a ela, e larga os KBs.
	cs = r.toques(t, cs, "O que leva", "Buscar atualizações")
	querTexto(t, "outro tipo", cs, "Leva: buscar atualizações", "Buscar atualizações · ")
	if strings.Contains(tgTexto(cs), "KB51") {
		t.Errorf("sobrou o KB:\n%s", tgTexto(cs))
	}
}

// Muitos prédios: páginas e busca sem acento.
func TestTelegramCampanhaMuitosPredios(t *testing.T) {
	r := novoRobo(t)
	var list []store.AssetLocation
	for i := 1; i <= 20; i++ {
		nome := fmt.Sprintf("EQ%d", 5000+i)
		if _, err := r.st.SaveInventory(t.Context(), nome, protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + nome, OS: protocol.OSInfo{Family: "windows", Hostname: nome}}); err != nil {
			t.Fatal(err)
		}
		list = append(list, store.AssetLocation{Tombo: fmt.Sprint(5000 + i), Building: fmt.Sprintf("GALPÃO %02d", i)})
	}
	if err := r.st.ReplaceAssetLocations(t.Context(), list, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	cs := r.toques(t, r.diz(t, "/campanhas nova"), "Buscar atualizações")
	querTexto(t, "páginas", cs, "Página 1 de 3")
	cs = r.toques(t, cs, "Mais ›", "Mais ›")
	querTexto(t, "última", cs, "Página 3 de 3")
	if tgBotao(cs, "Mais ›") != "" || tgBotao(cs, "Anteriores") == "" {
		t.Errorf("%v", tgBotoes(cs))
	}
	r.toques(t, cs, "Buscar prédio")
	cs = r.diz(t, "galpao 17")
	querTexto(t, "busca", cs, "Com “galpao 17” no nome: 1")
	cs = r.toques(t, cs, "17 (1)", "Limpar a busca")
	querTexto(t, "depois da busca", cs, "1 equipamento", "Página 1 de 3")
	// Um prédio só, sem andares: não há piloto a escolher.
	querTexto(t, "sem piloto", r.toques(t, cs, "Pronto"), "4 de 4")
}

// As opções, a repetição e segurar o que já ia sozinho: tudo o que o formulário do painel tem.
func TestTelegramCampanhaComOpcoes(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	r := novoRobo(t, api.WithSettings(parametrosFixos{api.DeliveryKey: delivery.ModeContact, api.DeliveryServersKey: delivery.ModeManual, api.MicrosoftFallbackKey: "1"}), api.WithDelivery(&campaign.Engine{Key: priv}))
	parquePorPredio(t, r.st)
	desde := time.Now().UTC()
	if _, err := r.st.ApprovePatch(t.Context(), store.PatchApproval{Item: "curl", FixedIn: "8.18.0-1ubuntu2.10", ApprovedBy: "ana", DeliverSince: &desde}); err != nil {
		t.Fatal(err)
	}
	cs := r.toques(t, r.diz(t, "/campanhas nova"), "Todas as atualizações do sistema", "Todos:", "Pronto", "Um prédio primeiro", "Geral (2)", "1 dia", "Em horário fixo", "02:00", "3 h")
	querTexto(t, "conferência", cs, "Já vai sozinho, sem esperar a campanha nem o piloto: curl 8.18.0-1ubuntu2.10")
	cs = r.toques(t, cs, "Só a campanha leva")
	querTexto(t, "segurar", cs, "Ao criar, deixa de ir sozinho, em todo o parque: curl 8.18.0-1ubuntu2.10")
	cs = r.toques(t, cs, "Opções", "Reenviar sozinho: não", "Até 2 vezes", "Ligar pela rede", "Buscar na Microsoft", "Voltar à conferência")
	querTexto(t, "opções", cs, "Opções: reenvia sozinho a quem falhar, até 2 vezes; liga pela rede antes, e desliga depois; busca na Microsoft se o WSUS falhar")
	cs = r.toques(t, cs, "Repetir", "Toda semana", "Pronto")
	querTexto(t, "sem dia", cs, "Escolha ao menos um dia")
	r.toques(t, cs, "ter", "qui", "Pronto", "Outra hora")
	cs = r.toques(t, r.diz(t, "7:30"), "prédios novos", "só na data", "Pronto")
	querTexto(t, "repetição", cs, "Repete: toda semana (ter, qui), às 07:30; a próxima em", "com os prédios novos", "agora nada sai: só na data")
	if strings.Contains(tgTexto(cs), "Atualizações do sistema · ") {
		t.Errorf("a que repete leva a data no nome:\n%s", tgTexto(cs))
	}
	if ap, _ := r.st.PatchApprovals(t.Context()); ap[0].DeliverSince == nil {
		t.Fatal("parou a entrega antes do código")
	}
	r.toques(t, cs, "Criar a campanha")
	cs = r.diz(t, codigoAgora(r.segredo, 0))
	querTexto(t, "criada", cs, "Criada por thyago: nº 1, com 7 equipamentos.", "Repete toda semana (ter, qui), às 07:30", "1 atualização deixou de ir sozinha")
	if strings.Contains(tgTexto(cs), "próximo minuto") {
		t.Errorf("só na data, e diz que sai já:\n%s", tgTexto(cs))
	}
	c := maisNova(t, r.st)
	if !campaign.IsStored(c.State, c.Detail) || c.AutoResend != 2 || !c.Wake || !c.MicrosoftFallback || c.Daily == nil {
		t.Errorf("%+v", c)
	}
	rep, on, _ := r.st.CampaignRepeat(t.Context(), c.ID)
	if !on || rep.Kind != campaign.RepeatWeekly || !rep.AllBuildings || rep.SetBy != "thyago" || rep.Start != 7*time.Hour+30*time.Minute {
		t.Errorf("%+v", rep)
	}
	if ap, _ := r.st.PatchApprovals(t.Context()); ap[0].DeliverSince != nil {
		t.Error("a entrega não parou")
	}
	for _, a := range []string{"campanha.criar", "campanha.repetir", "patch.entrega"} {
		if ev, _ := r.st.AuditEvents(t.Context(), store.AuditFilter{Action: a}); len(ev) != 1 || !strings.HasSuffix(ev[0].Detail, "via Telegram") {
			t.Errorf("%s: %+v", a, ev)
		}
	}
	// Trocar para prazo larga o que só vale com hora marcada.
	cs = r.toques(t, r.diz(t, "/campanhas nova"), "Buscar atualizações", "Todos:", "Pronto", "todos de uma vez", "Em horário fixo", "02:00", "3 h", "Opções", "Ligar pela rede", "Voltar à", "Quando", "Assim que falar", "6 horas")
	if strings.Contains(tgTexto(cs), "liga pela rede") || tgBotao(cs, "Criar a campanha") == "" {
		t.Errorf("com prazo:\n%s", tgTexto(cs))
	}
	// O mesmo quando a pessoa escolhe o prazo e volta sem dizer qual: antes, a conferência recusava uma opção que a tela já não mostrava.
	cs = r.toques(t, cs, "Quando", "Em horário fixo", "02:00", "3 h", "Opções", "Ligar pela rede", "Voltar à", "Quando", "Assim que falar", "Voltar", "Voltar à")
	if tgBotao(cs, "Criar a campanha") == "" {
		t.Errorf("voltou do prazo:\n%s", tgTexto(cs))
	}
	// As outras duas repetições, e desistir dela.
	cs = r.toques(t, cs, "Repetir", "Todo mês", "15", "08:00", "Pronto")
	querTexto(t, "mês", cs, "Repete: todo mês, no dia 15, às 08:00")
	cs = r.toques(t, cs, "Repetir", "Depois das correções", "3", "22:00", "Pronto")
	querTexto(t, "patch", cs, "3 dias depois da segunda terça-feira, às 22:00")
	cs = r.toques(t, cs, "Repetir", "Não repetir")
	if strings.Contains(tgTexto(cs), "Repete:") {
		t.Errorf("não repete:\n%s", tgTexto(cs))
	}
}
