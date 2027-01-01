package api_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// Os ataques ao robô do Telegram (docs/telegram.md, "Quem tenta atacar o robô"), contra um Telegram de mentira.

// comandosDoRobo lê do próprio código todos os comandos que o robô entende: um comando novo entra nos ataques sozinho.
func comandosDoRobo(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("telegram_bot.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range regexp.MustCompile(`cmd == "(/[^"]+)"`).FindAllStringSubmatch(string(b), -1) {
		out = append(out, m[1])
	}
	if len(out) < 40 {
		t.Fatalf("só achei %d comandos", len(out))
	}
	return out
}

// segredosDoParque: o que nenhum estranho pode ler.
var segredosDoParque = []string{"vm-ubuntu", "curl", "60ef97e4", "92fc3b93", "thyago", "8.18.0"}

// estado: o que um ataque poderia ter mudado.
func estadoDoRobo(t *testing.T, st *store.Memory) string {
	t.Helper()
	ctx := context.Background()
	var b strings.Builder
	for _, m := range []string{"60ef97e4-0001", "7aa604f7-0002", maqWin} {
		l, err := st.Jobs(ctx, m, 100)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "jobs %s %d\n", m, len(l))
	}
	ap, _ := st.PatchApprovals(ctx)
	links, _ := st.TelegramLinks(ctx)
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{})
	fmt.Fprintf(&b, "aprovações %d\nvínculos %d %d\nauditoria %d", len(ap), len(links), links[0].TelegramID, len(ev))
	return b.String()
}

func TestAtaqueDeEstranho(t *testing.T) {
	t.Cleanup(api.SetTelegramStrangersAll(1 << 30)) // o limite de respostas não pode esconder o que passaria
	r := novoRoboNoCanal(t, "@alertas_exemplo", api.WithSettings(parametrosFixos{}))
	// Os botões de verdade: os do canal e os da conversa do admin.
	cs := r.diz(t, "/pendencias")
	cs = append(cs, r.diz(t, "/maquina 60ef97e4")...)
	var toks []string
	for _, b := range append(tgBotoes(cs), tgBotoes(r.todas())...) {
		_, tok, _ := strings.Cut(b, ":")
		toks = append(toks, tok)
	}
	if len(toks) < 5 {
		t.Fatalf("botões: %v", toks)
	}
	toks = append(toks, "", "1", "-1", "9223372036854775807", "AAAAAAAAAAAA", "x:criar:", "' OR 1=1 --", strings.Repeat("A", 64))
	antes := estadoDoRobo(t, r.st)
	intruso := int64(700000) // um estranho novo a cada tentativa, pelo mesmo motivo
	n, respostas, vazou := 0, 0, map[string]bool{}
	confere := func(o string, cs []tgChamada) {
		t.Helper()
		n++
		de := intruso
		intruso++
		s := tgTexto(cs)
		if len(cs) > 0 {
			respostas++
		}
		for _, x := range segredosDoParque {
			if strings.Contains(s, x) && !vazou[o] {
				vazou[o] = true
				t.Errorf("%s: um estranho leu %q:\n%s", o, x, s)
			}
		}
		for _, c := range cs { // nada sai para outra conversa
			if id := fmt.Sprint(c.P["chat_id"]); c.Metodo == "sendMessage" && id != fmt.Sprint(de) {
				t.Errorf("%s: mensagem para %s", o, id)
			}
		}
		if len(tgBotoes(cs)) > 0 {
			t.Errorf("%s: um estranho recebeu botões", o)
		}
	}
	for _, cmd := range comandosDoRobo(t) {
		for _, arg := range []string{"", " 60ef97e4", "@robo_exemplo_bot vm-ubuntu"} {
			r.upd++
			confere(cmd+arg, r.passo(t, msgPriv(r.upd, r.upd, intruso, cmd+arg)))
		}
	}
	for _, op := range []string{"a", "c", "m", "r", "x", "p", "k", "u", "w", "", "zz"} {
		for _, tok := range toks {
			for _, priv := range []bool{true, false} {
				r.upd++
				u := botao(r.upd, intruso, op+":"+tok, 50, priv)
				confere(op+":"+tok, r.passo(t, u))
			}
		}
	}
	// A conversa de outra pessoa: o toque do estranho diz vir da conversa do admin.
	for _, op := range []string{"a", "c", "x"} {
		r.upd++
		u := botao(r.upd, intruso, op+":"+toks[0], 50, true)
		u.CallbackQuery.Message.Chat.ID = 81
		confere("conversa alheia "+op, r.passo(t, u))
	}
	// O estranho manda o código certo do admin: não serve para a conta dele.
	r.upd++
	confere("código do admin", r.passo(t, msgPriv(r.upd, r.upd, intruso, codigoAgora(r.segredo, 0))))
	if depois := estadoDoRobo(t, r.st); depois != antes {
		t.Errorf("o ataque mudou o sistema:\nantes:\n%s\ndepois:\n%s", antes, depois)
	}
	// O /ajuda de quem está de fora não conta o que o robô sabe fazer.
	r.upd++
	if s := tgTexto(r.passo(t, msgPriv(r.upd, r.upd, 779, "/start"))); !strings.Contains(s, "só atende a equipe de TI") || strings.Contains(s, "/ps") || strings.Contains(s, "/maquina") {
		t.Errorf("ajuda do estranho:\n%s", s)
	}
	if respostas != n { // cada uma chegou ao robô e foi recusada por ele
		t.Errorf("%d tentativas, %d respondidas", n, respostas)
	}
	t.Logf("%d tentativas de um estranho", n)
}

// Grupo, canal, robô e mensagem sem remetente, mesmo com o ID do admin: o robô não responde.
func TestAtaqueForaDaConversaPrivada(t *testing.T) {
	r := novoRobo(t)
	antes := estadoDoRobo(t, r.st)
	for _, cmd := range comandosDoRobo(t) {
		for _, tipo := range []string{"group", "supergroup", "channel", "", "PRIVATE"} {
			r.upd++
			u := msgPriv(r.upd, r.upd, 81, cmd+" 60ef97e4")
			u.Message.Chat = telegram.Chat{ID: -100555, Type: tipo}
			if cs := r.passo(t, u); tgTem(cs, "sendMessage") || tgTem(cs, "deleteMessage") {
				t.Fatalf("%s em %q:\n%s", cmd, tipo, tgTexto(cs))
			}
		}
		for _, de := range []*telegram.User{nil, {ID: 81, IsBot: true}} {
			r.upd++
			u := msgPriv(r.upd, r.upd, 81, cmd+" 60ef97e4")
			u.Message.From = de
			if cs := r.passo(t, u); len(cs) != 0 {
				t.Fatalf("%s de %+v:\n%s", cmd, de, tgTexto(cs))
			}
		}
	}
	if depois := estadoDoRobo(t, r.st); depois != antes {
		t.Errorf("mudou:\n%s\n%s", antes, depois)
	}
}

// O celular do admin desbloqueado na mão de outra pessoa, sem o autenticador: nada se aprova nem se executa,
// o código usado não vale de novo e cinco erros travam.
func TestAtaqueComOCelularDoAdmin(t *testing.T) {
	r := novoRobo(t)
	b := tgBotao(r.diz(t, "/pendencias"), "Aprovar")
	if b == "" {
		t.Fatal("sem botão")
	}
	tok := strings.TrimPrefix(b, "a:")
	r.toca(t, b)
	r.toca(t, "c:"+tok)
	travou := 0
	for i := range 12 {
		s := tgTexto(r.diz(t, codigoAgora(r.segredo, int64(50+i))))
		if strings.Contains(s, "travado por 15 minutos") || strings.Contains(s, "Travado por código errado") {
			travou++
		}
		r.toca(t, "c:"+tok)
	}
	// Travado: nem o código certo passa.
	s := tgTexto(r.diz(t, codigoAgora(r.segredo, 1)))
	if travou == 0 || !strings.Contains(s, "Travado por código errado") {
		t.Errorf("não travou (%d):\n%s", travou, s)
	}
	if ap, _ := r.st.PatchApprovals(t.Context()); len(ap) != 0 {
		t.Errorf("aprovou sem o código: %+v", ap)
	}
}

// Outra pessoa da equipe não usa a confirmação do admin: cada um com a sua, e com o seu código.
func TestAtaqueEntreContas(t *testing.T) {
	r := novoRobo(t)
	ctx := t.Context()
	chave := chaveDeTeste(t)
	_ = autenticadorDeTeste(t, r.st, chave, panel.SourceAD, "bruno")
	_ = r.st.NewTelegramCode(ctx, panel.SourceAD, "bruno", api.TelegramCodeHash("BRUNOBRUN2"), time.Now().Add(time.Minute), time.Now())
	if _, err := r.st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("BRUNOBRUN2"), 82, "Bruno", time.Now()); err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimPrefix(tgBotao(r.diz(t, "/pendencias"), "Aprovar"), "a:")
	r.toca(t, "c:"+tok) // o admin confirmou e vai mandar o código
	r.upd++
	if s := tgTexto(r.passo(t, msgPriv(r.upd, r.upd, 82, codigoAgora(r.segredo, 0)))); !strings.Contains(s, "Nada esperando o código") {
		t.Errorf("o código do admin na conversa do outro:\n%s", s)
	}
	r.upd++
	u := botao(r.upd, 82, "c:"+tok, 60, true)
	u.CallbackQuery.Message.Chat.ID = 81 // a conversa é do admin
	r.passo(t, u)
	r.upd++
	if s := tgTexto(r.passo(t, msgPriv(r.upd, r.upd, 82, codigoAgora(r.segredo, 0)))); !strings.Contains(s, "Nada esperando o código") {
		t.Errorf("o outro confirmou na conversa do admin:\n%s", s)
	}
	if ap, _ := r.st.PatchApprovals(ctx); len(ap) != 0 {
		t.Errorf("aprovou: %+v", ap)
	}
}

// Uma enxurrada de estranhos não ocupa o robô.
func TestAtaqueEnxurrada(t *testing.T) {
	r := novoRobo(t)
	conta := func(de func(i int) int64, txt string) int {
		n := 0
		for i := range 200 {
			r.upd++
			n += len(r.passo(t, msgPriv(r.upd, r.upd, de(i), txt)))
		}
		return n
	}
	um := conta(func(int) int64 { return 777 }, "/ajuda")
	vinc := conta(func(int) int64 { return 778 }, "/vincular ABCDEFGHJK")
	muitos := conta(func(i int) int64 { return int64(5000 + i) }, "/resumo")
	t.Logf("200 mensagens de um estranho: %d chamadas ao Telegram; 200 códigos de vínculo: %d; 200 estranhos: %d", um, vinc, muitos)
	if um > 12 || vinc > 20 || muitos > 60 {
		t.Errorf("o robô responde a tudo que estranhos mandam: %d, %d e %d chamadas para 200 mensagens", um, vinc, muitos)
	}
	// Com a enxurrada correndo, a equipe se vincula.
	_ = r.st.NewTelegramCode(t.Context(), panel.SourceAD, "bruno", api.TelegramCodeHash("BRUNOBRUN2"), time.Now().Add(time.Minute), time.Now())
	r.upd++
	if s := tgTexto(r.passo(t, msgPriv(r.upd, r.upd, 82, "/vincular BRUNOBRUN2"))); !strings.Contains(s, "Vinculado à conta bruno") {
		t.Errorf("a equipe não conseguiu se vincular:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/maquina 60ef97e4")); !strings.Contains(s, "60ef97e4") {
		t.Errorf("o admin ficou sem resposta:\n%s", s)
	}
}

// abreTerminal: o terminal permitido por quem está na máquina.
func (tr *terminalRobo) abre(t *testing.T) {
	t.Helper()
	bs := tgBotoes(tr.f.passo(t, msgPriv(1, 1, 81, "/maquina "+tr.maq.MachineID[:8])))
	tr.f.passo(t, botao(2, 81, bs[3], 60, true))
	tr.f.passo(t, msgPriv(3, 3, 81, "impressora parou, chamado 1234"))
	tr.f.passo(t, msgPriv(4, 4, 81, codigoAgora(tr.segredo, -1)))
	js := tr.pega()
	if len(js) != 1 {
		t.Fatalf("jobs: %+v", js)
	}
	ask, err := jobs.ParseTerminalAskParams(js[0].Params)
	if err != nil {
		t.Fatal(err)
	}
	tr.responde(js[0].ID, protocol.JobResult{Status: protocol.JobResultOK, Detail: `permitido por EXEMPLO\ana.souza até ` + ask.Until.Format(time.RFC3339)})
	tr.espera("🔓 Terminal em nb-teste")
}

// O mesmo comando entregue duas vezes (a rede caiu antes de o servidor confirmar que leu) roda uma vez só, e o que
// ficou parado na fila do Telegram não roda mais.
func TestAtaqueComandoRepetidoOuVelho(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	tr := novoTerminalRobo(t, "windows", "nb-teste")
	roda := func() (para func()) {
		ctx, cancel := context.WithCancel(context.Background())
		fim := make(chan error, 1)
		go func() { fim <- tr.run(ctx) }()
		return func() { cancel(); <-fim }
	}
	para := roda()
	tr.abre(t)
	cmd := msgPriv(10, 10, 81, "/ps Restart-Service spooler")
	cmd.Message.Date = time.Now().Unix()
	tr.f.passo(t, cmd)
	para() // o robô recomeça (a rede caiu) e o Telegram entrega de novo o que não foi confirmado
	tr.f.passos = tr.f.polls.Load()
	para = roda()
	defer func() { para() }()
	tr.f.passo(t, cmd)
	l, _ := tr.st.TerminalCommands(t.Context(), store.TerminalFilter{MachineID: tr.maq.MachineID})
	if len(l) != 1 {
		t.Errorf("o mesmo /ps rodou %d vezes", len(l))
	}
	velho := msgPriv(11, 11, 81, "/ps Stop-Computer")
	velho.Message.Date = time.Now().Add(-20 * time.Minute).Unix()
	s := tgTexto(tr.f.passo(t, velho))
	for _, j := range tr.pega() {
		if strings.Contains(string(j.Params), "Stop-Computer") {
			t.Errorf("um comando de 20 minutos atrás rodou:\n%s", s)
		}
	}
}

// Quem perdeu o perfil não recebe mais nada, nem o que tinha pedido antes.
func TestAtaqueDeQuemSaiu(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	tr := novoTerminalRobo(t, "windows", "nb-teste")
	ctx, cancel := context.WithCancel(context.Background())
	fim := make(chan error, 1)
	go func() { fim <- tr.run(ctx) }()
	defer func() { cancel(); <-fim }()
	tr.abre(t)
	tr.f.passo(t, msgPriv(10, 10, 81, "/ps Get-Content C:\\segredo.txt"))
	js := tr.pega()
	if err := tr.st.SetTelegramRole(ctx, panel.SourceAD, "thyago", panel.RoleRead); err != nil {
		t.Fatal(err)
	}
	zero := 0
	tr.responde(js[0].ID, protocol.JobResult{Status: protocol.JobResultOK, ExitCode: &zero, Output: "CONTEUDO-SECRETO\n", Detail: "código de saída 0"})
	tr.f.passo(t, msgPriv(11, 11, 81, "/resumo"))
	time.Sleep(300 * time.Millisecond)
	if s := tgTexto(tr.f.todas()); strings.Contains(s, "CONTEUDO-SECRETO") {
		t.Errorf("quem perdeu o perfil recebeu a saída")
	}
	if s := tgTexto(tr.f.passo(t, msgPriv(12, 12, 81, "/ps dir"))); strings.Contains(s, "enviado") {
		t.Errorf("quem perdeu o perfil ainda manda comando:\n%s", s)
	}
}

// O canal com @nome, ou com o nome público dado no Telegram, é de qualquer pessoa: o painel avisa.
func TestCanalPublicoAvisa(t *testing.T) {
	for chat, quer := range map[string]bool{"@alertas_exemplo": true, "-1001234567890": false} {
		r := novoRoboNoCanal(t, chat, api.WithSettings(parametrosFixos{}))
		if tem := strings.Contains(pagina(r.h, "GET", "/painel/configuracao?aba=telegram", sessaoAdmin, nil).Body.String(), "Este canal é público"); tem != quer {
			t.Errorf("%s: aviso %v, quero %v", chat, tem, quer)
		}
	}
}

// O estranho também esbarra no limite de todos juntos, menos no /vincular.
func TestLimiteDosEstranhos(t *testing.T) {
	agora := time.Now()
	conta := func(mesmo, vincular bool) (n int) {
		allow := api.NewTelegramStrangers()
		for i := range 300 {
			id := int64(1)
			if !mesmo {
				id = int64(i)
			}
			if allow(id, vincular, agora) {
				n++
			}
		}
		return n
	}
	if a, b, c := conta(true, false), conta(false, false), conta(false, true); a != 10 || b != 60 || c != 300 {
		t.Errorf("um: %d, todos: %d, vincular: %d", a, b, c)
	}
	allow := api.NewTelegramStrangers()
	for range 20 {
		allow(1, false, agora)
	}
	if allow(1, false, agora) || !allow(1, false, agora.Add(16*time.Minute)) {
		t.Error("o limite não volta depois do prazo")
	}
}
