package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/totp"
	"github.com/tasantiago/patchd/internal/tpinstall"
)

// O robô de aprovação do Telegram (docs/telegram.md). Só saída: o servidor pergunta ao
// Telegram (getUpdates, long polling) e nada de fora chega nele. Um servidor por vez lê as
// mensagens (a trava do banco, em cmd/server). Regras:
//   - só a conversa privada; grupos e canais são ignorados (o botão do canal abre a conversa privada);
//   - só contas do painel vinculadas, dentro do prazo, com autenticador; conta local que deixou de ser admin perde o acesso;
//   - cada aprovação pede confirmação e o código do autenticador (TOTP), apagado do chat e sem
//     reuso; cinco erros travam o vínculo;
//   - a aprovação é a mesma do painel (as mesmas conferências) e entra na trilha como da conta, "via Telegram".

const (
	tgPoll         = 25 * time.Second // a espera do getUpdates
	tgAlertEvery   = 5 * time.Minute  // as aprovações novas no canal
	tgListTTL      = 30 * time.Minute // os botões do /pendencias
	tgChannelTTL   = 24 * time.Hour   // os botões do canal
	tgOTPWait      = 3 * time.Minute  // a espera do código do autenticador depois do "Confirmar"
	tgNoteWait     = 10 * time.Minute // a espera do texto de uma resposta (escreve-se devagar)
	tgAuthFailures = 5
	tgAuthLock     = 15 * time.Minute
	tgCodeFailures = 5 // códigos de vínculo errados por Telegram, por tgAuthLock
	tgMaxTokens    = 2000
	tgListPatches  = 8
	tgListOthers   = 5
	tgViaTelegram  = "via Telegram"
	tgAlertPrefix  = "telegram:aprovacao:"
)

// tgAction: uma aprovação oferecida num botão.
type tgAction struct {
	Kind    string      // tgPatch, tgThirdParty, tgRequest, tgRefuseRequest...
	A, B    string      // o item e a correção; o programa e a versão
	ID      int64       // o pedido do autoatendimento
	Note    string      // o motivo da recusa (tgRefuseRequest)
	Items   [][2]string // o lote fechado (tgPatchBatch, tgTPBatch): item e versão
	Form    url.Values  `json:",omitempty"` // a campanha conferida (tgCampCreate)
	Label   string
	Expires time.Time
}

const (
	tgPatch      = "patch"
	tgThirdParty = "terceiros"
	tgRequest    = "pedido"
	// tgRefuseRequest: recusar o pedido do autoatendimento (o botão Recusar da confirmação),
	// com o motivo que o usuário vê em Meus pedidos.
	tgRefuseRequest = "recusar-pedido"
)

// tgMenuKinds: os botões que só mostram algo ("m:"), sem confirmação nem código. tgAskKinds: as
// ações que pedem um job à máquina ("Pedir", não "Aprovar"), com confirmação e código.
var (
	tgMenuKinds = []string{tgShow, tgInstallMenu, tgScriptMenu, tgRebootMenu, tgTermMenu, tgTermAsk, tgDiagnose, tgFixMenu, tgSecurity, tgHelpShow, tgHelpNow, tgReturnOn, tgReturnOff, tgNoticePick, tgMissingPick, tgPhonePick, tgTicketText, tgPerson, tgCampPlaces, tgCampFails, tgCampStart, tgCampAgain, tgCampRepeat}
	tgAskKinds  = []string{tgRescan, tgWake, tgInstall, tgScript, tgReboot, tgQuickFix, tgMessageAct, tgIsolate, tgRelease}
)

// tgWait: a confirmação feita, esperando o código do autenticador.
type tgWait struct {
	Action        tgAction
	ChatID, MsgID int64 // a mensagem da confirmação, editada com o resultado
	Expires       time.Time
	// NeedNote: a recusa de um pedido esperando o motivo (a próxima mensagem de texto); depois
	// dele, o código.
	NeedNote bool
}

type tgCodeTries struct {
	n     int
	until time.Time
}

type tgState struct {
	// kick acorda a passada dos resultados (um job pedido pelo robô terminou); resultsMu faz
	// uma passada por vez (o resultado não sai duas vezes).
	kick      chan struct{}
	resultsMu sync.Mutex
	mu        sync.Mutex
	tokens    map[string]tgAction
	waits     map[int64]tgWait // pelo ID do Telegram
	codes     map[int64]tgCodeTries
	drafts    map[int64]tgDraft // a campanha que cada um está montando, pelo ID do Telegram
	// sent: o que saiu e o banco ainda não guardou. held: o mesmo, dos resultados e do "avise quando
	// ligar", que o banco guarda apagando o pedido.
	sent, held alerts.Unsaved
	strangers  tgStrangers
	// reader e offset: até onde o robô deste cliente já leu. O laço que recomeça (a rede caiu) não trata de novo o
	// que o Telegram ainda não soube que foi lido.
	reader *telegram.Client
	offset int64
	// public: o canal dos avisos é público (tgChannelPublic).
	public bool
}

func (a *api) tgStateNow() *tgState {
	a.tgOnce.Do(func() {
		a.tgs = &tgState{tokens: map[string]tgAction{}, waits: map[int64]tgWait{}, codes: map[int64]tgCodeTries{}, drafts: map[int64]tgDraft{}, kick: make(chan struct{}, 1)}
	})
	return a.tgs
}

// put guarda a ação e devolve o token curto do botão.
func (s *tgState) put(act tgAction, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tokens) >= tgMaxTokens {
		for k, v := range s.tokens {
			if now.After(v.Expires) {
				delete(s.tokens, k)
			}
		}
		for len(s.tokens) >= tgMaxTokens { // ainda cheio: sai o que vence antes
			var old string
			for k, v := range s.tokens {
				if old == "" || v.Expires.Before(s.tokens[old].Expires) {
					old = k
				}
			}
			delete(s.tokens, old)
		}
	}
	tok := rand.Text()[:12]
	s.tokens[tok] = act
	return tok
}

func (s *tgState) get(tok string, now time.Time) (tgAction, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	act, ok := s.tokens[tok]
	if ok && now.After(act.Expires) {
		delete(s.tokens, tok)
		ok = false
	}
	return act, ok
}

var tgDigits = regexp.MustCompile(`^[0-9]{4,12}$`)

const tgHelp telegram.HTML = `🤖 <b>Robô do patchd</b>

/resumo — o parque agora, numa mensagem

<b>Aprovações</b>
/pendencias — o que espera aprovação (correções, terceiros e pedidos), com os botões
/registros — os computadores que não conseguem se registrar, e o botão que renova o token do instalador
/cancelar — desiste da aprovação (ou da recusa) em andamento

<b>Atendimento</b>
/atendimentos — os pedidos de ajuda abertos: assumir, responder, resolver, encaminhar ao N2
/meus — os que estão com você: retornos, quem respondeu e o resto
/pedido <i>nome</i> — alguém pediu ajuda a você: abre o pedido por ela

<b>Máquinas</b>
/maquina <i>nome</i> — pelo nome, IP, usuário ou começo do ID: situação, contato, pendências e as ações do plantão
/pessoa <i>nome</i> — quem está ligando: onde está agora, a conta e os computadores dela

/diagnostico <i>nome</i> — o que está errado na máquina e o que fazer (só leitura)

/sistemas — os sistemas da instituição estão no ar?
/erro <i>código</i> — o que quer dizer, o que fazer e o que dizer à pessoa (vale a mensagem inteira)
/fichas — os computadores para formatar e entregar: autorizar, conferir, registrar a entrega; com o <i>tombo</i>, um deles
/visita <i>prédio</i> — vai até lá? os computadores que precisam de mão, e o que levar
/ligados — os computadores sem o agente que estão ligados agora, para instalar
/campanhas — as campanhas em andamento: acompanhar, pausar, retomar; com o <i>número</i> ou o <i>nome</i>, uma delas
/avisos — o que quem usa os computadores lê na Central: publicar para todos ou para um prédio, encerrar
/seguranca — os computadores expostos do parque; com o <i>nome</i>, o que corrigir num deles

<b>Terminal</b> <i>(aberto pelo /maquina, com a permissão de quem está na máquina)</i>
/ps <i>comando</i> — no PowerShell
/cmd <i>comando</i> — no cmd
/sh <i>comando</i> — no bash (Linux e macOS)
/fim — encerra o terminal

<b>Conta</b>
/vincular <i>código</i> — vincula este Telegram (no painel: Configuração › Telegram, cadastre o autenticador e gere o código)
/desvincular — desfaz o vínculo
/ajuda — esta mensagem

🔐 Cada aprovação pede confirmação e o <b>código de 6 dígitos</b> do autenticador (a mensagem é apagada). Recusar um pedido do autoatendimento pede o motivo, depois o código. <b>Nunca envie códigos em grupo.</b>`

// runTelegramBot: o laço do robô, até o contexto acabar, o token mudar (devolve nil para o
// chamador começar de novo) ou o Telegram falhar (devolve o erro; o chamador espera e repete).
func (a *api) runTelegramBot(ctx context.Context) error {
	c := a.tg.Client()
	if c == nil {
		return nil
	}
	offset := a.tgStateNow().resume(c)
	var lastAlert, lastResults, lastWeekly, lastCamps time.Time
	connected, menuLen := false, 0
	// O resultado de um job pedido pelo robô sai assim que o agente responde (a saída do
	// terminal, a permissão): o servidor acorda esta passada (tgKickResults).
	kctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		st := a.tgStateNow()
		for {
			select {
			case <-kctx.Done():
				return
			case <-st.kick:
				safego.Do(a.logger, "resultados do robô", func() { a.tgResultsPass(kctx, c) })
			}
		}
	}()
	for ctx.Err() == nil {
		if a.tg.Client() != c {
			return nil
		}
		if a.now().Sub(lastResults) >= tgResultsEvery {
			lastResults = a.now()
			a.tgResultsPass(ctx, c)
		}
		if chat := a.tg.Chat(); chat != "" && a.now().Sub(lastAlert) >= tgAlertEvery {
			lastAlert = a.now()
			if err := a.tgChannelAlerts(ctx, c, chat); err != nil && ctx.Err() == nil {
				a.logger.Warn("Telegram: as aprovações do canal falharam; tento de novo na próxima passada", "error", err)
			}
			if err := a.tgEnrollAlerts(ctx, c, chat); err != nil && ctx.Err() == nil {
				a.logger.Warn("Telegram: o aviso dos registros recusados não saiu; tento de novo na próxima passada", "error", err)
			}
			if err := a.tgDigest(ctx, c, chat); err != nil && ctx.Err() == nil {
				a.logger.Warn("Telegram: o resumo das pendências no canal falhou; tento de novo na próxima passada", "error", err)
			}
		}
		if chat := a.tg.Chat(); chat != "" && a.now().Sub(lastWeekly) >= tgAlertEvery {
			lastWeekly = a.now()
			if err := a.tgWeekly(ctx, c, chat); err != nil && ctx.Err() == nil {
				a.logger.Warn("Telegram: o relatório da semana não saiu; tento de novo na próxima passada", "error", err)
			}
		}
		if a.now().Sub(lastCamps) >= tgCampEvery {
			lastCamps = a.now()
			if err := a.tgCampNews(ctx, c); err != nil && ctx.Err() == nil {
				a.logger.Warn("Telegram: o aviso a quem criou a campanha não saiu; tento de novo na próxima passada", "error", err)
			}
		}
		ups, err := c.GetUpdates(ctx, offset, tgPoll)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if !connected {
			// A cada (re)começo do laço: o Telegram respondeu, o robô está de pé. Sem isso, o log
			// só mostrava a falha anterior (docs/telegram.md, Operação).
			connected = true
			a.logger.Info("robô do Telegram conectado: o Telegram respondeu")
			a.tgChannelPublic(ctx, c, a.tg.Chat())
		}
		if menu := a.tgMenu(); len(menu) != menuLen { // a primeira vez, ou os pedidos foram ligados ou desligados
			menuLen = len(menu)
			if err := c.SetMyCommands(ctx, menu); err != nil && ctx.Err() == nil {
				a.logger.Warn("Telegram: o menu de comandos não foi gravado (o robô funciona sem ele)", "error", err)
			}
		}
		for _, u := range ups {
			offset = max(offset, u.UpdateID+1)
			a.tgStateNow().read(c, offset)
			// Uma mensagem que derrubasse o robô voltaria na próxima leitura, e o derrubaria para sempre.
			safego.Do(a.logger, "mensagem ao robô", func() { a.tgHandle(ctx, c, u) })
		}
	}
	return nil
}

// tgResultsPass: uma passada dos resultados, uma por vez.
func (a *api) tgResultsPass(ctx context.Context, c *telegram.Client) {
	st := a.tgStateNow()
	st.resultsMu.Lock()
	defer st.resultsMu.Unlock()
	once := &tgOnce{Store: a.store}
	if a.tg.Chat() != "" {
		if err := a.tgRefreshPosts(ctx, c, once, nil); err != nil && ctx.Err() == nil {
			a.logger.Warn("Telegram: as mensagens do canal não foram atualizadas; tento de novo na próxima passada", "error", err)
		}
	}
	if err := a.tgDecisions(ctx, c, a.tg.Chat(), once); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: quem aprovou o quê não foi ao canal; tento de novo na próxima passada", "error", err)
	}
	if err := a.tgHelpChannel(ctx, c, a.tg.Chat()); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: os pedidos de ajuda não foram ao canal; tento de novo na próxima passada", "error", err)
	}
	if err := a.tgHelpNews(ctx, c, a.tg.Chat()); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: as novidades dos pedidos de ajuda não saíram; tento de novo na próxima passada", "error", err)
	}
	if err := a.tgMyDay(ctx, c); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: o meu dia não saiu; tento de novo na próxima passada", "error", err)
	}
	if err := a.tgOutages(ctx, c, a.tg.Chat()); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: o aviso de queda em massa falhou", "error", err)
	}
	if err := a.tgSystems(ctx, c, a.tg.Chat()); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: o aviso dos sistemas não saiu; tento de novo na próxima passada", "error", err)
	}
	if err := a.tgProvision(ctx, c, a.tg.Chat()); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: o provisionamento não foi ao canal; tento de novo na próxima passada", "error", err)
	}
	if err := a.tgReturns(ctx, c); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: o aviso de máquina que ligou falhou; tento de novo na próxima passada", "error", err)
	}
	if err := a.tgJobResults(ctx, c); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: os resultados dos jobs falharam; tento de novo na próxima passada", "error", err)
	}
}

// tgKickResults acorda a passada dos resultados (sem robô neste servidor, não faz nada além
// de deixar o sinal; a passada de 1 minuto do robô de outro servidor manda).
func (a *api) tgKickResults() {
	select {
	case a.tgStateNow().kick <- struct{}{}:
	default:
	}
}

// tgHandle atende uma novidade. Erros do Telegram vão para o log; nada para o laço.
func (a *api) tgHandle(ctx context.Context, c *telegram.Client, u telegram.Update) {
	switch {
	case u.CallbackQuery != nil:
		if a.tgHears(ctx, u.CallbackQuery.From.ID, false) {
			a.tgCallback(ctx, c, *u.CallbackQuery)
		}
	case u.Message != nil && u.Message.Chat.Type == "private" && u.Message.From != nil && !u.Message.From.IsBot:
		if a.tgHears(ctx, u.Message.From.ID, strings.HasPrefix(strings.ToLower(strings.TrimSpace(u.Message.Text)), "/vincular")) {
			a.tgMessage(ctx, c, *u.Message)
		}
	}
}

func (a *api) tgSend(ctx context.Context, c *telegram.Client, chat int64, text telegram.HTML, kb telegram.Keyboard) {
	if kb != nil {
		kb = a.tgOnlyMine(ctx, chat, kb)
	}
	if _, err := c.SendMessage(ctx, fmt.Sprint(chat), text, kb); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: mensagem não mandada", "error", err)
	}
}

func (a *api) tgEdit(ctx context.Context, c *telegram.Client, chat, msg int64, text telegram.HTML, kb telegram.Keyboard) {
	if err := c.EditMessageText(ctx, chat, msg, text, kb); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: mensagem não editada", "error", err)
	}
}

func tgName(u telegram.User) string {
	n := strings.TrimSpace(u.FirstName)
	if u.Username != "" {
		n = strings.TrimSpace(n + " (@" + u.Username + ")")
	}
	return telegram.ClipTo(n, 100)
}

// tgAccount: a conta do painel vinculada a este Telegram, pronta para aprovar. refusal: o
// motivo, para o usuário, quando não está.
func (a *api) tgAccount(ctx context.Context, id int64) (l store.TelegramLink, refusal string, err error) {
	l, ok, err := a.store.TelegramLinkByID(ctx, id)
	if err != nil {
		return l, "", err
	}
	now := a.now()
	switch {
	case !ok:
		return l, "Este Telegram não está vinculado. No painel, no menu da sua conta: Meu Telegram (cadastre o autenticador e gere o código).", nil
	case l.Blocked != "":
		return l, blockedRefusal(l.Blocked), nil
	case !telegramLinkValid(l, now):
		return l, fmt.Sprintf("O vínculo venceu (vale %d dias). Gere um código novo no painel, em Meu Telegram.", int(telegramLinkTTL/(24*time.Hour))), nil
	case !l.HasTOTP:
		return l, "A conta está sem autenticador. Cadastre no painel, em Meu Telegram.", nil
	case len(a.tgKey) == 0:
		return l, "O servidor está sem a chave mestra das integrações: não confere o autenticador.", nil
	case l.Source == panel.SourceScan:
		return l, "Esta conta não aprova.", nil
	case l.Source == panel.SourceLocal:
		users, err := a.store.PanelUsers(ctx)
		if err != nil {
			return l, "", err
		}
		l.Role = "" // na conta local, vale o perfil de agora
		if i := slices.IndexFunc(users, func(u panel.User) bool { return u.Name == l.Username }); i >= 0 {
			l.Role = users[i].Role
		}
	}
	if !a.tgMayUse(l.Role) {
		if l.Role == panel.RoleSupport {
			return l, "O robô ainda não atende o perfil atendimento. Um administrador liga em Configuração › Parâmetros › Telegram.", nil
		}
		return l, "A conta " + l.Username + " não é admin no painel: o robô não aprova por ela.", nil
	}
	return l, "", nil
}

func (a *api) tgMessage(ctx context.Context, c *telegram.Client, m telegram.Message) {
	from, text := *m.From, strings.TrimSpace(m.Text)
	cmd, arg, _ := strings.Cut(text, " ")
	cmd, _, _ = strings.Cut(strings.ToLower(cmd), "@") // /pendencias@robo_exemplo_bot
	st := a.tgStateNow()
	switch {
	case cmd == "/start" || cmd == "/ajuda" || cmd == "/help":
		h := telegram.HTML(tgHelp)
		switch l, refusal, err := a.tgAccount(ctx, from.ID); {
		case err != nil:
			a.tgRefuse(ctx, c, m.Chat.ID, "", err)
			return
		case refusal != "": // o que o robô sabe fazer não é da conta de quem está de fora
			a.tgSend(ctx, c, m.Chat.ID, tgHelpStranger, nil)
			return
		case l.Role != panel.RoleAdmin:
			h = tgHelpSupport
		}
		a.tgSend(ctx, c, m.Chat.ID, a.tgHelpText(h), nil)
	case cmd == "/vincular":
		a.tgLink(ctx, c, m, strings.TrimSpace(arg))
	case cmd == "/cancelar":
		st.mu.Lock()
		w, was := st.waits[from.ID]
		delete(st.waits, from.ID)
		st.mu.Unlock()
		d, drafting := st.dropDraft(from.ID, "")
		if was = was && !a.now().After(w.Expires); !was && drafting && a.now().Before(d.Expires) {
			a.tgEdit(ctx, c, d.Chat, d.Msg, "🚫 Campanha descartada: nada foi criado.", nil)
			a.tgSend(ctx, c, m.Chat.ID, "🚫 Campanha descartada. Nada foi criado.", nil)
			return
		}
		if !was {
			a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Nada em andamento."), nil)
			return
		}
		a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, telegram.Plain("🚫 Cancelado: "+strings.ToLower(tgNothing(w.Action))+".")), nil)
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("🚫 Cancelado. "+tgNothing(w.Action)+"."), nil)
	case cmd == "/desvincular":
		l, ok, err := a.store.TelegramLinkByID(ctx, from.ID)
		if err == nil && ok {
			_, err = a.store.DeleteTelegramLink(ctx, l.Source, l.Username)
		}
		switch {
		case err != nil:
			a.logger.Error("Telegram: desvincular", "error", err)
			a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Não deu para desvincular agora; tente de novo ou peça no painel."), nil)
		case !ok:
			a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Este Telegram não está vinculado."), nil)
		default:
			a.logger.Warn("Telegram: vínculo desfeito pelo próprio Telegram", "username", l.Username, "source", l.Source)
			a.auditTelegram(ctx, l.Username, l.Source, "telegram.desvincular", l.Username, "pelo próprio Telegram")
			a.tgSend(ctx, c, m.Chat.ID, "✅ Vínculo desfeito. Este Telegram não aprova mais nada.", nil)
		}
	case cmd == "/maquina" || cmd == "/máquina":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgMachineCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/pessoa" || cmd == "/pessoas" || cmd == "/quem":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgPersonCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/resumo":
		l, refusal, err := a.tgAccount(ctx, from.ID)
		if err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgSummary(ctx, c, m.Chat.ID, l.Role == panel.RoleAdmin)
	case cmd == "/atendimentos" || cmd == "/ajudas":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		if a.tgNoTickets(ctx, c, m.Chat.ID) {
			return
		}
		a.tgHelpQueue(ctx, c, m.Chat.ID)
	case cmd == "/meus":
		l, refusal, err := a.tgAccount(ctx, from.ID)
		if err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		if a.tgNoTickets(ctx, c, m.Chat.ID) {
			return
		}
		a.tgMineCommand(ctx, c, m.Chat.ID, l.Username)
	case cmd == "/pedido":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		if a.tgNoTickets(ctx, c, m.Chat.ID) {
			return
		}
		a.tgPhoneCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/sistemas" || cmd == "/sistema":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgSystemsCommand(ctx, c, m.Chat.ID)
	case cmd == "/erro" || cmd == "/erros" || cmd == "/codigo" || cmd == "/código":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgCodeCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/fichas" || cmd == "/ficha" || cmd == "/provisionamento":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgProvCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/campanhas" || cmd == "/campanha":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		if foldText(strings.TrimSpace(arg)) == "nova" {
			if _, refusal, err := a.tgAdminAccount(ctx, from.ID); err != nil || refusal != "" {
				a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
				return
			}
			a.tgDraftStart(ctx, c, from.ID, nil, nil)
			return
		}
		a.tgCampCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/visita" || cmd == "/visitas":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgVisitCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/ligados" || cmd == "/ligado":
		if _, refusal, err := a.tgAdminAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgOnCommand(ctx, c, m.Chat.ID)
	case cmd == "/avisos" || cmd == "/aviso":
		if _, refusal, err := a.tgAdminAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		if arg = strings.TrimSpace(arg); arg != "" {
			a.tgNoticeBuildings(ctx, c, m.Chat.ID, arg)
			return
		}
		a.tgNotices(ctx, c, m.Chat.ID)
	case cmd == "/seguranca" || cmd == "/segurança":
		if _, refusal, err := a.tgAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgSecurityCommand(ctx, c, m.Chat.ID, arg)
	case cmd == "/diagnostico" || cmd == "/diagnóstico":
		l, refusal, err := a.tgAccount(ctx, from.ID)
		if err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgDiagnoseCommand(ctx, c, l, m.Chat.ID, arg)
	case cmd == "/registros" || cmd == "/registro":
		if _, refusal, err := a.tgAdminAccount(ctx, from.ID); err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		a.tgEnrollCommand(ctx, c, m.Chat.ID)
	case cmd == "/ps" || cmd == "/powershell":
		a.tgTermCommand(ctx, c, m, jobs.ShellPowerShell, arg)
	case cmd == "/cmd":
		a.tgTermCommand(ctx, c, m, jobs.ShellCmd, arg)
	case cmd == "/sh" || cmd == "/bash":
		a.tgTermCommand(ctx, c, m, jobs.ShellBash, arg)
	case cmd == "/fim":
		a.tgTermEnd(ctx, c, m)
	case cmd == "/pendencias" || cmd == "/pendências":
		l, refusal, err := a.tgAdminAccount(ctx, from.ID)
		if err != nil || refusal != "" {
			a.tgRefuse(ctx, c, m.Chat.ID, refusal, err)
			return
		}
		text, kb, err := a.tgPendingList(ctx)
		if err != nil {
			a.logger.Error("Telegram: listar pendências", "error", err, "username", l.Username)
			a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Não deu para listar as pendências agora; tente de novo em instantes."), nil)
			return
		}
		a.tgSend(ctx, c, m.Chat.ID, text, kb)
	case !strings.HasPrefix(text, "/") && a.tgNote(ctx, c, m, text):
		// o motivo da recusa, quando há uma esperando
	case !strings.HasPrefix(text, "/") && a.tgDraftText(ctx, c, m, text):
		// o nome, a busca ou a hora da campanha que a pessoa está montando
	case tgDigits.MatchString(text):
		a.tgOTP(ctx, c, m, text)
	default:
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Não entendi. /ajuda mostra os comandos."), nil)
	}
}

func (a *api) tgRefuse(ctx context.Context, c *telegram.Client, chat int64, refusal string, err error) {
	if err != nil {
		a.logger.Error("Telegram: conferir a conta vinculada", "error", err)
		refusal = "Não deu para conferir a conta agora; tente de novo em instantes."
	}
	a.tgSend(ctx, c, chat, tgWarn(refusal), nil)
}

// tgLink: /vincular CÓDIGO. A mensagem com o código é apagada.
func (a *api) tgLink(ctx context.Context, c *telegram.Client, m telegram.Message, code string) {
	_ = c.DeleteMessage(ctx, m.Chat.ID, m.MessageID)
	st, now, id := a.tgStateNow(), a.now(), m.From.ID
	st.mu.Lock()
	tries := st.codes[id]
	if now.After(tries.until) {
		tries = tgCodeTries{}
	}
	st.mu.Unlock()
	if tries.n >= tgCodeFailures {
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Muitos códigos errados. Espere 15 minutos."), nil)
		return
	}
	if code == "" {
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Use /vincular CÓDIGO (o código de Configuração › Telegram)."), nil)
		return
	}
	l, err := a.store.ConsumeTelegramCode(ctx, telegramCodeHash(code), id, tgName(*m.From), now)
	switch {
	case errors.Is(err, store.ErrTelegramCode):
		st.mu.Lock()
		st.codes[id] = tgCodeTries{n: tries.n + 1, until: now.Add(tgAuthLock)}
		st.mu.Unlock()
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Código inválido ou vencido. Gere outro no painel."), nil)
	case errors.Is(err, store.ErrTelegramTaken):
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Este Telegram já está vinculado a outra conta do painel. Use /desvincular antes."), nil)
	case err != nil:
		a.logger.Error("Telegram: vincular", "error", err)
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Não deu para vincular agora; tente de novo em instantes."), nil)
	default:
		st.mu.Lock()
		delete(st.codes, id)
		st.mu.Unlock()
		a.logger.Info("Telegram vinculado", "username", l.Username, "source", l.Source)
		a.auditTelegram(ctx, l.Username, l.Source, "telegram.vincular", l.Username, "Telegram "+tgName(*m.From))
		a.tgSend(ctx, c, m.Chat.ID, telegram.Fmt("✅ Vinculado à conta <b>%s</b> do painel até %s.\n\n/pendencias mostra o que espera aprovação.",
			l.Username, a.stamp(l.LinkedAt.Add(telegramLinkTTL))), nil)
	}
}

// tgCallback: o toque num botão. "a:" pede a confirmação; "c:" confirma e pede o código do autenticador; "x:" desiste.
func (a *api) tgCallback(ctx context.Context, c *telegram.Client, q telegram.CallbackQuery) {
	answer := func(text string) {
		if err := c.AnswerCallback(ctx, q.ID, text); err != nil && ctx.Err() == nil {
			a.logger.Warn("Telegram: resposta ao botão", "error", err)
		}
	}
	op, tok, _ := strings.Cut(q.Data, ":")
	st, now := a.tgStateNow(), a.now()
	act, ok := st.get(tok, now)
	if op == "w" { // o rascunho de uma campanha
		act, ok = tgAction{Kind: tgCampStart}, true
	}
	if op == "p" { // a ficha de provisionamento, pelo número: o botão do canal não vence
		act, ok = tgAction{Kind: tgProvShow, A: tok}, true
	}
	if op == "k" || op == "u" { // a campanha, pelo número: também não vence
		if n, err := strconv.ParseInt(tok, 10, 64); err == nil && n > 0 {
			act, ok = tgAction{Kind: tgCampShow, ID: n}, true
		}
	}
	if !ok {
		act, ok = a.tgPostAct(ctx, tok)
	}
	if !ok {
		answer("Este botão venceu. Peça de novo (/pendencias ou /maquina).")
		return
	}
	l, refusal, err := a.tgAccount(ctx, q.From.ID)
	if err != nil || refusal != "" {
		if err != nil {
			a.logger.Error("Telegram: conferir a conta vinculada", "error", err)
			refusal = "Não deu para conferir a conta agora."
		}
		answer(telegram.ClipTo(refusal, 190))
		return
	}
	if op != "x" && !tgMay(l.Role, act) {
		answer(tgAdminOnly)
		return
	}
	private := q.Message != nil && q.Message.Chat.Type == "private" && q.Message.Chat.ID == q.From.ID
	switch op {
	case "p":
		answer("")
		a.tgProvByID(ctx, c, q.From.ID, act.A)
	case "w":
		if !private {
			answer("Monte a campanha na conversa privada.")
			return
		}
		a.tgDraftTap(ctx, c, l, q.From.ID, tok, answer)
	case "k", "u":
		if private {
			answer("")
		} else {
			answer("Mandei na sua conversa com o robô.")
		}
		var msg int64
		if op == "u" && private {
			msg = q.Message.MessageID
		}
		a.tgCampByID(ctx, c, q.From.ID, msg, act.ID)
	case "m":
		// Uma máquina da lista do /maquina: o detalhe, na conversa privada.
		answer("")
		switch act.Kind {
		case tgInstallMenu:
			a.tgInstallMenuSend(ctx, c, q.From.ID, act.A)
			return
		case tgScriptMenu:
			a.tgScriptMenuSend(ctx, c, q.From.ID, act.A)
			return
		case tgRebootMenu:
			a.tgRebootMenuSend(ctx, c, q.From.ID, act.A)
			return
		case tgFixMenu:
			a.tgFixMenuSend(ctx, c, q.From.ID, act.A)
			return
		case tgReturnOn, tgReturnOff:
			a.tgReturnToggle(ctx, c, q.From.ID, act)
			return
		case tgHelpShow:
			a.tgHelpTicket(ctx, c, q.From.ID, l.Username, act.ID)
			return
		case tgHelpNow:
			a.tgHelpNowExecute(ctx, c, l, q.From.ID, act)
			return
		case tgNoticePick:
			a.tgNoticeBuildings(ctx, c, q.From.ID, "")
			return
		case tgMissingPick:
			a.tgMissingMenu(ctx, c, q.From.ID, act.A)
			return
		case tgTicketText:
			a.tgSummaryText(ctx, c, q.From.ID, act.A)
			return
		case tgPhonePick:
			a.tgPhoneMenu(ctx, c, q.From.ID, act)
			return
		case tgCampPlaces, tgCampFails:
			a.tgCampMenu(ctx, c, q.From.ID, act)
			return
		case tgCampAgain:
			a.tgCampAgainStart(ctx, c, q.From.ID, act.ID)
			return
		case tgCampRepeat:
			a.tgCampRepeats(ctx, c, q.From.ID)
			return
		case tgCampStart:
			a.tgDraftStart(ctx, c, q.From.ID, nil, nil)
			return
		case tgPerson:
			a.tgSendPerson(ctx, c, q.From.ID, act.A)
			return
		case tgSecurity:
			a.tgMachineSecurity(ctx, c, q.From.ID, act.A)
			return
		case tgDiagnose:
			a.tgDiagnoseRequest(ctx, c, l, q.From.ID, act.A)
			return
		case tgTermMenu:
			a.tgTermStart(ctx, c, q.From.ID, q.From.ID, act.A)
			return
		}
		if act.Kind != tgShow {
			return
		}
		e, ok, err := a.tgMachine(ctx, act.A)
		switch {
		case err != nil:
			a.logger.Error("Telegram: ler a máquina", "error", err)
			a.tgSend(ctx, c, q.From.ID, telegram.Plain("Não deu para ler a máquina agora; tente de novo em instantes."), nil)
		case !ok:
			a.tgSend(ctx, c, q.From.ID, telegram.Plain("A máquina não está mais no inventário."), nil)
		default:
			a.tgSendMachine(ctx, c, q.From.ID, e)
		}
	case "a":
		if slices.Contains(tgMenuKinds, act.Kind) {
			answer("")
			return
		}
		answer("")
		// Do canal, a confirmação vai para a conversa privada.
		if what, _, _, most, ok := tgNoteWanted(act); ok {
			// Com texto, o texto e o código já confirmam: pede o texto direto.
			m, err := c.SendMessage(ctx, fmt.Sprint(q.From.ID), tgCard(act.Label, tgNotePrompt(what, most)+tgPhoneAsk(act)+telegram.Fmt("\n<i>Vai como %s.</i>", l.Username)),
				telegram.Keyboard{{{Text: "Cancelar", Data: "x:" + tok}}})
			if err != nil {
				a.logger.Warn("Telegram: mensagem não mandada", "error", err)
				return
			}
			st.mu.Lock()
			st.waits[q.From.ID] = tgWait{Action: act, ChatID: q.From.ID, MsgID: m.MessageID, Expires: now.Add(tgNoteWait), NeedNote: true}
			st.mu.Unlock()
			return
		}
		verb := "Aprovar"
		if slices.Contains(tgAskKinds, act.Kind) {
			verb = "Pedir"
		}
		switch act.Kind {
		case tgNoticeEnd:
			verb = "Encerrar"
		case tgRenew:
			verb = "Renovar"
		case tgProvAuth:
			verb = "Autorizar"
		case tgCampOp:
			verb = texto.Capital(act.B)
		}
		row := []telegram.Button{{Text: "Confirmar", Data: "c:" + tok}}
		if act.Kind == tgRequest {
			row = append(row, telegram.Button{Text: "Recusar", Data: "r:" + tok})
		}
		row = append(row, telegram.Button{Text: "Cancelar", Data: "x:" + tok})
		ask := telegram.Fmt("%s como <b>%s</b>?", verb, l.Username)
		if slices.Contains([]string{tgPatch, tgThirdParty, tgPatchBatch, tgTPBatch}, act.Kind) {
			if goes := a.tgGoes(1); goes != "" { // aprovar manda instalar: a pessoa lê antes de confirmar
				ask += telegram.Fmt("\n<i>%s</i>", strings.TrimSpace(goes))
			}
		}
		a.tgSend(ctx, c, q.From.ID, tgCard(act.Label, ask), telegram.Keyboard{row})
	case "c":
		if !private {
			answer("Confirme na conversa privada.")
			return
		}
		answer("")
		if what, _, _, most, ok := tgNoteWanted(act); ok { // primeiro o texto, depois o código
			st.mu.Lock()
			st.waits[q.From.ID] = tgWait{Action: act, ChatID: q.Message.Chat.ID, MsgID: q.Message.MessageID, Expires: now.Add(tgNoteWait), NeedNote: true}
			st.mu.Unlock()
			a.tgEdit(ctx, c, q.Message.Chat.ID, q.Message.MessageID, tgCard(act.Label, tgNotePrompt(what, most)), nil)
			return
		}
		st.mu.Lock()
		st.waits[q.From.ID] = tgWait{Action: act, ChatID: q.Message.Chat.ID, MsgID: q.Message.MessageID, Expires: now.Add(tgOTPWait)}
		st.mu.Unlock()
		a.tgEdit(ctx, c, q.Message.Chat.ID, q.Message.MessageID, tgCard(act.Label, "🔑 Envie o <b>código de 6 dígitos</b> do autenticador (a mensagem será apagada).\n"+tgHint("/cancelar desiste.")), nil)
	case "r":
		// Recusar o pedido: primeiro o motivo, depois o código.
		if !private || act.Kind != tgRequest {
			answer("Recuse na conversa privada.")
			return
		}
		answer("")
		refuse := act
		refuse.Kind = tgRefuseRequest
		st.mu.Lock()
		st.waits[q.From.ID] = tgWait{Action: refuse, ChatID: q.Message.Chat.ID, MsgID: q.Message.MessageID, Expires: now.Add(tgOTPWait), NeedNote: true}
		st.mu.Unlock()
		a.tgEdit(ctx, c, q.Message.Chat.ID, q.Message.MessageID, tgCard(act.Label,
			telegram.Fmt("✍️ <b>Recusar:</b> escreva o motivo (o usuário vê em Meus pedidos; até %d caracteres).\n", selfservice.MaxNote)+tgHint("/cancelar desiste.")), nil)
	case "x":
		answer("Cancelado.")
		st.mu.Lock()
		delete(st.waits, q.From.ID)
		st.mu.Unlock()
		if q.Message != nil {
			a.tgEdit(ctx, c, q.Message.Chat.ID, q.Message.MessageID, tgCard(act.Label, telegram.Plain("🚫 Cancelado: "+strings.ToLower(tgNothing(act))+".")), nil)
		}
	default:
		answer("")
	}
}

// tgNotePrompt pede o texto da ação.
func tgNotePrompt(what string, most int) telegram.HTML {
	return telegram.Fmt("✍️ <b>%s:</b> escreva o texto (até %d caracteres).\n", what, most) + tgHint("/cancelar desiste.")
}

// tgNothing: o "nada aconteceu" de cada ação, para as falhas do código e o cancelamento.
func tgNothing(act tgAction) string {
	switch act.Kind {
	case tgRefuseRequest:
		return "Nada foi recusado"
	case tgTermAsk:
		return "Nada foi pedido"
	case tgHelpText, tgMachineNote, tgNoticeNew, tgNoticeEnd, tgMissingOpen, tgMissingClose, tgPhoneNew, tgProvAuth, tgProvRevoke, tgProvDeliver, tgCampOp:
		return "Nada mudou"
	case tgRenew:
		return "Nada foi renovado"
	case tgCampCreate:
		return "Nada foi criado"
	}
	if slices.Contains(tgAskKinds, act.Kind) {
		return "Nada foi pedido"
	}
	return "Nada foi aprovado"
}

// tgNote: o motivo da recusa, se este Telegram tem uma recusa esperando por ele. false: não
// há (a mensagem segue o caminho de sempre).
func (a *api) tgNote(ctx context.Context, c *telegram.Client, m telegram.Message, text string) bool {
	st, now, id := a.tgStateNow(), a.now(), m.From.ID
	st.mu.Lock()
	w, ok := st.waits[id]
	if !ok || !w.NeedNote || now.After(w.Expires) {
		st.mu.Unlock()
		return false
	}
	what, verb, minLen, maxLen := "Motivo da recusa", "recusar", 1, selfservice.MaxNote
	if w.Action.Kind == tgTermAsk {
		what, verb, minLen, maxLen = "Motivo", "pedir", minTerminalReason, maxTerminalReason
	}
	if x, v, least, most, ok := tgNoteWanted(w.Action); ok {
		what, verb, minLen, maxLen = x, v, least, most
	}
	note := strings.TrimSpace(text)
	if tgDigits.MatchString(note) {
		// Parece o código do autenticador mandado cedo: apaga e pede o motivo em palavras.
		st.mu.Unlock()
		if err := c.DeleteMessage(ctx, m.Chat.ID, m.MessageID); err != nil && ctx.Err() == nil {
			a.logger.Warn("Telegram: a mensagem do código não foi apagada; apague-a no aplicativo", "error", err)
		}
		a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgWarn("Isso parece o código do autenticador (a mensagem foi apagada). "+
			"Escreva primeiro o motivo, em palavras; o código vem depois.")+"\n"+tgHint("/cancelar desiste.")), nil)
		return true
	}
	if utf8.RuneCountInString(note) < minLen {
		st.mu.Unlock()
		a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgWarn(fmt.Sprintf("O motivo tem de %d a %d caracteres; escreva de novo.", minLen, maxLen))+"\n"+tgHint("/cancelar desiste.")), nil)
		return true
	}
	if r := []rune(note); len(r) > maxLen {
		note = string(r[:maxLen])
	}
	w.NeedNote = false
	w.Action.Note = note
	w.Action.Label += "\n" + what + ": " + note
	w.Expires = now.Add(tgOTPWait)
	st.waits[id] = w
	st.mu.Unlock()
	a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, telegram.Fmt("🔑 Envie o <b>código de 6 dígitos</b> do autenticador para %s (a mensagem será apagada).\n", verb)+tgHint("/cancelar desiste.")), nil)
	return true
}

// tgOTP: a mensagem com o código do autenticador. Apagada sempre, antes de qualquer conferência.
func (a *api) tgOTP(ctx context.Context, c *telegram.Client, m telegram.Message, given string) {
	if err := c.DeleteMessage(ctx, m.Chat.ID, m.MessageID); err != nil && ctx.Err() == nil {
		a.logger.Warn("Telegram: a mensagem do código não foi apagada; apague-a no aplicativo", "error", err)
	}
	st, now, id := a.tgStateNow(), a.now(), m.From.ID
	st.mu.Lock()
	w, ok := st.waits[id]
	delete(st.waits, id)
	st.mu.Unlock()
	if !ok || now.After(w.Expires) || w.NeedNote {
		a.tgSend(ctx, c, m.Chat.ID, telegram.Plain("Nada esperando o código (a mensagem foi apagada). Use /pendencias."), nil)
		return
	}
	// again: o erro foi no código (ou no banco), não na ação. Ela continua esperando (com o texto já escrito), se a
	// pessoa não começou outra; quem limita as tentativas é a trava dos cinco erros.
	again := func(what string, hint telegram.HTML) {
		w.Expires = now.Add(tgOTPWait)
		st.mu.Lock()
		if _, other := st.waits[id]; !other {
			st.waits[id] = w
		}
		st.mu.Unlock()
		a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgWarn(what)+"\n<i>"+hint+"</i>"), nil)
	}
	l, refusal, err := a.tgAccount(ctx, id)
	if err != nil {
		a.logger.Error("Telegram: conferir a conta vinculada", "error", err)
		again("Não deu para conferir a conta agora. "+tgNothing(w.Action)+"; envie o código de novo em instantes.", "/cancelar desiste.")
		return
	}
	if refusal != "" {
		a.tgRefuse(ctx, c, m.Chat.ID, refusal, nil)
		return
	}
	if !tgMay(l.Role, w.Action) { // o perfil mudou no meio
		a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgWarn(tgAdminOnly+" "+tgNothing(w.Action)+".")), nil)
		return
	}
	if l.LockedUntil != nil && now.Before(*l.LockedUntil) {
		a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgWarn("Travado por código errado até "+a.stamp(*l.LockedUntil)+". "+tgNothing(w.Action)+".")), nil)
		return
	}
	secret, err := a.openTOTP(l)
	if err != nil {
		a.logger.Error("Telegram: o segredo do autenticador não abre (chave mestra trocada?)", "error", err, "username", l.Username)
		a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgWarn("O servidor não conseguiu conferir o código. Cadastre o autenticador de novo no painel. "+tgNothing(w.Action)+".")), nil)
		return
	}
	step, ok := totp.Verify(secret, given, now)
	if !ok {
		locked, err := a.store.TelegramAuthFailed(ctx, id, tgAuthFailures, now.Add(tgAuthLock), now)
		if err != nil {
			a.logger.Error("Telegram: contar o código errado", "error", err)
		}
		a.logger.Warn("Telegram: código do autenticador errado", "username", l.Username, "source", l.Source, "travado", locked)
		if locked {
			a.auditTelegram(ctx, l.Username, l.Source, "telegram.bloqueado", l.Username, fmt.Sprintf("%d códigos errados", tgAuthFailures))
			a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgWarn("Código errado de novo: o vínculo ficou travado por 15 minutos. "+tgNothing(w.Action)+".")), nil)
			return
		}
		a.auditTelegram(ctx, l.Username, l.Source, "telegram.codigo_errado", l.Username, "")
		again("Código errado. "+tgNothing(w.Action)+"; envie o código de novo.", "Cinco erros travam o vínculo por 15 minutos. /cancelar desiste.")
		return
	}
	// O mesmo código (o mesmo passo de 30 s) não vale duas vezes, nem num segundo servidor.
	fresh, err := a.store.TelegramTOTPOK(ctx, id, step, now)
	switch {
	case err != nil:
		a.logger.Error("Telegram: gravar o passo do autenticador", "error", err)
		again("Não deu para conferir o código agora. "+tgNothing(w.Action)+"; espere o próximo (até 30 s) e envie.", "/cancelar desiste.")
		return
	case !fresh:
		again("Este código já foi usado. Espere o próximo (até 30 s) e envie.", telegram.Fmt("%s. /cancelar desiste.", tgNothing(w.Action)))
		return
	}
	var result string
	var kb telegram.Keyboard
	switch w.Action.Kind {
	case tgCampCreate:
		result, kb = a.tgCampCreateRun(ctx, l, id, w.Action)
	case tgCampOp:
		result, kb = a.tgExecute(ctx, l, w.Action), telegram.Keyboard{{tgCampOpen("Abrir a campanha", w.Action.ID)}}
	default:
		result = a.tgExecute(ctx, l, w.Action)
	}
	a.tgEdit(ctx, c, w.ChatID, w.MsgID, tgCard(w.Action.Label, tgOutcome(result)), kb)
}

// tgRefuseExecute: a recusa do pedido do autoatendimento, como a do painel.
func (a *api) tgRefuseExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	q, why, err := a.selfService().Refuse(ctx, act.ID, l.Username, act.Note)
	switch {
	case errors.Is(err, selfservice.ErrNotFound):
		return "Não recusado: o pedido não existe mais."
	case err != nil:
		a.logger.Error("Telegram: recusar o pedido", "error", err, "request", act.ID)
		return "Erro ao recusar; nada mudou. Tente no painel."
	case why != "":
		return "Não recusado: " + why + "."
	}
	a.logger.Info("pedido do autoatendimento recusado", "request", q.ID, "machine_id", q.MachineID, "username", l.Username, "via", "telegram")
	a.auditTelegram(ctx, l.Username, l.Source, "autoatendimento.reprovar", q.MachineID,
		fmt.Sprintf("pedido %d · %s %s · %s · de %s · motivo: %s · %s", q.ID, q.AppID, q.Version, q.Action, q.Account, dash(q.Note), tgViaTelegram))
	return "Recusado por " + l.Username + ". O usuário vê o motivo em Meus pedidos."
}

// tgExecute faz a aprovação com as conferências do painel e devolve o resultado em texto.
func (a *api) tgExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	switch act.Kind {
	case tgPatch:
		if a.compliance == nil {
			return "Sem a avaliação do parque neste servidor: nada foi aprovado."
		}
		deliver := a.deliverNow(nil)
		problem, err := a.approvePatchItem(ctx, act.A, act.B, l.Username, tgViaTelegram, deliver)
		switch {
		case err != nil:
			a.logger.Error("Telegram: aprovar o item", "error", err, "item", act.A)
			return "Erro ao aprovar; nada mudou. Tente no painel."
		case problem == "nao-pendente":
			return "Não aprovado: o item não está mais pendente em nenhuma máquina."
		case problem == "ja-aprovado":
			return "Já estava aprovado; a aprovação original foi mantida."
		}
		a.logger.Info("patch aprovado", "item", act.A, "fixed_in", act.B, "username", l.Username, "via", "telegram")
		a.auditTelegram(ctx, l.Username, l.Source, "patch.aprovar", act.A, "correção "+act.B+" · "+tgViaTelegram+deliverMark(deliver))
		return "Aprovado por " + l.Username + "." + a.tgGoes(1)
	case tgThirdParty:
		if !a.canApproveTP(act.A) {
			return "Não aprovado: o programa não tem mais regra de instalação."
		}
		deliver := a.deliverNow(nil)
		problem, err := a.approveTPVersion(ctx, act.A, act.B, l.Username, tgViaTelegram, deliver)
		switch {
		case err != nil:
			a.logger.Error("Telegram: aprovar o instalador", "error", err, "app", act.A)
			return "Erro ao aprovar; nada mudou. Tente no painel."
		case problem == "nao-guardado":
			return "Não aprovado: esta versão não tem mais instalador guardado."
		case problem == "mudou":
			return "Não aprovado: o fabricante já publicou outra versão para o Mac."
		case problem == "ja-aprovado":
			return "Já estava aprovada; a aprovação original foi mantida."
		}
		a.logger.Info("instalador de terceiros aprovado", "app", act.A, "version", act.B, "username", l.Username, "via", "telegram")
		a.auditTelegram(ctx, l.Username, l.Source, "terceiros.aprovar", act.A, act.B+" · "+tgViaTelegram+deliverMark(deliver))
		return "Aprovada por " + l.Username + "." + a.tgGoes(1)
	case tgRequest:
		res, why, err := a.selfService().Approve(ctx, act.ID, l.Username)
		switch {
		case errors.Is(err, selfservice.ErrNotFound):
			return "Não aprovado: o pedido não existe mais."
		case errors.Is(err, selfservice.ErrOff):
			return "Não aprovado: o autoatendimento está desligado neste servidor."
		case err != nil:
			a.logger.Error("Telegram: aprovar o pedido", "error", err, "pedido", act.ID)
			return "Erro ao aprovar; nada mudou. Tente no painel."
		case why != "":
			return "Não aprovado: " + why + "."
		}
		q := res.Request
		a.chromeStale()
		a.logger.Info("autoatendimento: pedido aprovado", "pedido", q.ID, "job_id", res.Job.ID, "machine_id", q.MachineID, "app", q.AppID,
			"username", l.Username, "via", "telegram")
		a.auditTelegram(ctx, l.Username, l.Source, "autoatendimento.aprovar", q.MachineID,
			fmt.Sprintf("pedido %d · job %d · %s %s · %s · de %s · %s", q.ID, res.Job.ID, q.AppID, q.Version, q.Action, q.Account, tgViaTelegram))
		return fmt.Sprintf("Aprovado por %s: job %d criado. ", l.Username, res.Job.ID) + a.tgWatchJob(ctx, l, q.MachineID, res.Job.ID, "Aviso aqui quando terminar.")
	}
	if act.Kind == tgTermAsk {
		return a.tgTermAskExecute(ctx, l, act)
	}
	if act.Kind == tgPatchBatch {
		return a.tgPatchBatchExecute(ctx, l, act)
	}
	if act.Kind == tgTPBatch {
		return a.tgTPBatchExecute(ctx, l, act)
	}
	if act.Kind == tgRefuseRequest {
		return a.tgRefuseExecute(ctx, l, act)
	}
	if act.Kind == tgWake {
		return a.tgWakeExecute(ctx, l, act.A)
	}
	if act.Kind == tgRescan {
		return a.tgRescanExecute(ctx, l, act.A)
	}
	if act.Kind == tgInstall {
		return a.tgInstallExecute(ctx, l, act.A, act.B)
	}
	if act.Kind == tgScript {
		return a.tgScriptExecute(ctx, l, act.A, act.ID)
	}
	if act.Kind == tgReboot {
		return a.tgRebootExecute(ctx, l, act.A, act.B)
	}
	if act.Kind == tgMessageAct {
		return a.tgMessageExecute(ctx, l, act)
	}
	if act.Kind == tgMachineNote {
		return a.tgNoteExecute(ctx, l, act)
	}
	if act.Kind == tgIsolate || act.Kind == tgRelease {
		return a.tgIsolationExecute(ctx, l, act)
	}
	if act.Kind == tgMissingOpen || act.Kind == tgMissingClose {
		return a.tgMissingExecute(ctx, l, act)
	}
	if act.Kind == tgProvAuth || act.Kind == tgProvRevoke || act.Kind == tgProvDeliver {
		return a.tgProvExecute(ctx, l, act)
	}
	if act.Kind == tgNoticeNew || act.Kind == tgNoticeEnd {
		return a.tgNoticeExecute(ctx, l, act)
	}
	if act.Kind == tgPhoneNew {
		return a.tgPhoneExecute(ctx, l, act)
	}
	if act.Kind == tgHelpText {
		return a.tgHelpExecute(ctx, l, act)
	}
	if act.Kind == tgQuickFix {
		return a.tgQuickFixExecute(ctx, l, act.A, act.B)
	}
	if act.Kind == tgCampOp {
		return a.tgCampExecute(ctx, l, act)
	}
	if act.Kind == tgRenew {
		return a.tgRenewExecute(ctx, l, act.ID)
	}
	return "Ação desconhecida: nada foi aprovado."
}

// tgPatchesWaiting: as correções pendentes sem aprovação, exploradas primeiro, depois as mais
// graves e as de mais máquinas.
func (a *api) tgPatchesWaiting(ctx context.Context) ([]patchItem, error) {
	if a.compliance == nil {
		return nil, nil
	}
	items, err := a.fleetItems(ctx)
	if err != nil {
		return nil, err
	}
	var out []patchItem
	for _, p := range items {
		if p.Approval == nil {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y patchItem) int {
		if x.Exploited != y.Exploited {
			if x.Exploited {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(severityRank(y.Severity), severityRank(x.Severity)); c != 0 {
			return c
		}
		if c := cmp.Compare(len(y.Machines), len(x.Machines)); c != 0 {
			return c
		}
		return cmp.Compare(x.ID, y.ID)
	})
	return out, nil
}

func tgPatchLabel(p patchItem) string {
	s := p.ID + " " + p.FixedIn
	if p.Severity != "" {
		s += " · " + strings.ToLower(p.Severity)
	}
	if p.Exploited {
		s += " · EXPLORADA"
	}
	s += " · " + counted(len(p.Machines), "máquina", "máquinas")
	if p.Note != "" {
		s += " · " + p.Note
	}
	return "Correção do sistema: " + s
}

// tgPatchLine: a correção na lista, com o ID e a versão em código e o EXPLORADA em negrito.
func tgPatchLine(p patchItem) telegram.HTML {
	h := telegram.Code(p.ID) + " → " + telegram.Code(p.FixedIn)
	if p.Severity != "" {
		h += " · " + telegram.Plain(strings.ToLower(p.Severity))
	}
	if p.Exploited {
		h += " · <b>EXPLORADA</b>"
	}
	h += telegram.Fmt(" · %s", counted(len(p.Machines), "máquina", "máquinas"))
	if p.Note != "" {
		h += " · " + telegram.I(p.Note)
	}
	return h
}

type tgThirdPartyWait struct{ App, Name, Version string }

func (a *api) tgThirdPartyWaiting(ctx context.Context) ([]tgThirdPartyWait, error) {
	inst, err := a.tpInstallers(ctx)
	if err != nil {
		return nil, err
	}
	var out []tgThirdPartyWait
	for id, in := range inst {
		if in.State != tpInstWaiting {
			continue
		}
		name := id
		if r := a.installRule(id); r != nil && r.Name != "" {
			name = r.Name
		}
		out = append(out, tgThirdPartyWait{App: id, Name: name, Version: in.Newest})
	}
	// Nos Macs, só o programa que a TI já aprovou uma vez: o que ninguém gerencia não vira aviso.
	macs, err := a.macPrograms(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range macs {
		if p.Own && p.Waiting() {
			out = append(out, tgThirdPartyWait{App: tpinstall.MacApproval(p.ID), Name: p.Name + " (Macs)", Version: p.Reference})
		}
	}
	slices.SortFunc(out, func(x, y tgThirdPartyWait) int { return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out, nil
}

func tgButton(label, tok string) []telegram.Button {
	return []telegram.Button{{Text: telegram.ClipTo("Aprovar: "+label, 60), Data: "a:" + tok}}
}

// tgPendingList: o /pendencias.
func (a *api) tgPendingList(ctx context.Context) (telegram.HTML, telegram.Keyboard, error) {
	return a.tgPendingFor(ctx, tgListTTL, "📋 <b>Pendências</b>",
		telegram.Fmt("<i>Os botões valem %d minutos. Cada aprovação pede confirmação e o código do autenticador.</i>", int(tgListTTL/time.Minute)))
}

// tgPendingFor: a lista do que espera aprovação, com os botões valendo ttl (30 min na conversa
// privada, 24 h no resumo do canal), o título e o rodapé de cada uso. Sem nada esperando, o
// teclado volta nil.
func (a *api) tgPendingFor(ctx context.Context, ttl time.Duration, head, foot telegram.HTML) (telegram.HTML, telegram.Keyboard, error) {
	st, now := a.tgStateNow(), a.now()
	exp := now.Add(ttl)
	var b strings.Builder
	var kb telegram.Keyboard
	section := func(icon, title string, n int, none string) {
		if n == 0 {
			b.WriteString(string(telegram.Fmt("%s <b>%s</b>: %s\n", icon, title, none)))
			return
		}
		b.WriteString(string(telegram.Fmt("%s <b>%s</b> (%d)\n", icon, title, n)))
	}
	line := func(h telegram.HTML) { b.WriteString("• " + string(h) + "\n") }
	more := func(n int, where string) { b.WriteString(string(telegram.Fmt("<i>… e mais %d %s</i>\n", n, where))) }
	patches, err := a.tgPatchesWaiting(ctx)
	if err != nil {
		return "", nil, err
	}
	b.WriteString(string(head) + "\n\n")
	section("🛡", "Correções do sistema sem aprovação", len(patches), "nenhuma")
	kb = append(kb, a.tgPatchBatchButtons(st, now, exp, patches)...)
	for i, p := range patches {
		if i == tgListPatches {
			more(len(patches)-i, "no painel (Atualizações)")
			break
		}
		label := tgPatchLabel(p)
		line(tgPatchLine(p))
		kb = append(kb, tgButton(p.ID+" "+p.FixedIn, st.put(tgAction{Kind: tgPatch, A: p.ID, B: p.FixedIn, Label: label, Expires: exp}, now)))
	}
	tps, err := a.tgThirdPartyWaiting(ctx)
	if err != nil {
		return "", nil, err
	}
	b.WriteString("\n")
	section("📦", "Atualizações de terceiros", len(tps), "nenhuma")
	kb = append(kb, a.tgTPBatchButton(st, now, exp, tps)...)
	for i, t := range tps {
		if i == tgListOthers {
			more(len(tps)-i, "no painel")
			break
		}
		label := "Atualização de terceiros: " + t.Name + " " + t.Version
		line(telegram.Fmt("%s %s", t.Name, telegram.Code(t.Version)))
		kb = append(kb, tgButton(t.Name+" "+t.Version, st.put(tgAction{Kind: tgThirdParty, A: t.App, B: t.Version, Label: label, Expires: exp}, now)))
	}
	if _, err := a.store.ExpireSelfServiceRequests(ctx, now.Add(-store.RequestTTL), now); err != nil {
		return "", nil, err
	}
	reqs, err := a.store.SelfServiceRequests(ctx, store.RequestFilter{Waiting: true, Limit: 100})
	if err != nil {
		return "", nil, err
	}
	names, err := a.machineNames(ctx)
	if err != nil {
		return "", nil, err
	}
	b.WriteString("\n")
	section("🙋", "Pedidos do autoatendimento", len(reqs), "nenhum")
	for i, q := range reqs {
		if i == tgListOthers {
			more(len(reqs)-i, "no painel (Autoatendimento)")
			break
		}
		app := q.AppID
		if r := a.installRule(q.AppID); r != nil && r.Name != "" {
			app = r.Name
		}
		host := names[q.MachineID]
		if host == "" {
			host = short(q.MachineID)
		}
		what := fmt.Sprintf("nº %d: %s %s (%s) · %s em %s", q.ID, app, q.Version, q.Action, q.Account, host)
		line(telegram.Fmt("nº %d: %s %s (%s) · %s em <b>%s</b>", q.ID, app, telegram.Code(q.Version), q.Action, q.Account, host))
		kb = append(kb, tgButton(fmt.Sprintf("pedido %d", q.ID), st.put(tgAction{Kind: tgRequest, ID: q.ID, Label: "Pedido do autoatendimento " + what, Expires: exp}, now)))
	}
	if len(kb) == 0 {
		return "✅ Nada esperando aprovação.", nil, nil
	}
	b.WriteString("\n" + string(foot))
	return telegram.HTML(b.String()), kb, nil
}

// tgChannelAlerts põe no canal as correções graves (exploradas, críticas ou altas) e as
// atualizações de terceiros que passaram a esperar aprovação, uma vez cada, com o botão. Nas de antes, tira o que ninguém espera mais.
func (a *api) tgChannelAlerts(ctx context.Context, c *telegram.Client, chat string) error {
	patches, err := a.tgPatchesWaiting(ctx)
	if err != nil {
		return err
	}
	tps, err := a.tgThirdPartyWaiting(ctx)
	if err != nil {
		return err
	}
	waiting := tgWaiting{}
	for _, p := range patches {
		waiting[tgItemKey(tgAction{Kind: tgPatch, A: p.ID, B: p.FixedIn})] = true
	}
	for _, t := range tps {
		waiting[tgItemKey(tgAction{Kind: tgThirdParty, A: t.App, B: t.Version})] = true
	}
	return errors.Join(a.tgNewApprovals(ctx, c, chat, patches, tps), a.tgRefreshPosts(ctx, c, &tgOnce{Store: a.store}, waiting))
}

func (a *api) tgNewApprovals(ctx context.Context, c *telegram.Client, chat string, patches []patchItem, tps []tgThirdPartyWait) error {
	type cand struct {
		key  string
		line telegram.HTML
		act  tgAction
		btn  string
	}
	var all []cand
	for _, p := range patches {
		if !p.Exploited && severityRank(p.Severity) < 3 {
			continue
		}
		label := tgPatchLabel(p)
		all = append(all, cand{key: tgAlertPrefix + "patch:" + store.ApprovalKey(p.ID, p.FixedIn), line: "🛡 " + tgPatchLine(p),
			act: tgAction{Kind: tgPatch, A: p.ID, B: p.FixedIn, Label: label}, btn: p.ID + " " + p.FixedIn})
	}
	for _, t := range tps {
		all = append(all, cand{key: tgAlertPrefix + "terceiros:" + store.TPApprovalKey(t.App, t.Version), line: telegram.Fmt("📦 %s %s", t.Name, telegram.Code(t.Version)),
			act: tgAction{Kind: tgThirdParty, A: t.App, B: t.Version, Label: "Atualização de terceiros: " + t.Name + " " + t.Version}, btn: t.Name + " " + t.Version})
	}
	// Os pedidos do autoatendimento (com "pedidos" nos avisos do canal), com o botão: o
	// Aprovar abre, na conversa privada, Confirmar e Recusar.
	if a.tgChannelWants(alerts.KindRequests) {
		reqs, err := a.store.SelfServiceRequests(ctx, store.RequestFilter{Waiting: true, Limit: 100})
		if err != nil {
			return err
		}
		var names map[string]string
		if len(reqs) > 0 {
			if names, err = a.machineNames(ctx); err != nil {
				return err
			}
		}
		for _, q := range reqs {
			app := q.AppID
			if r := a.installRule(q.AppID); r != nil && r.Name != "" {
				app = r.Name
			}
			host := names[q.MachineID]
			if host == "" {
				host = short(q.MachineID)
			}
			what := fmt.Sprintf("nº %d: %s %s (%s) · %s em %s", q.ID, app, q.Version, q.Action, q.Account, host)
			all = append(all, cand{key: tgAlertPrefix + fmt.Sprintf("pedido:%d", q.ID),
				line: telegram.Fmt("🙋 nº %d: %s %s (%s) · %s em <b>%s</b>", q.ID, app, telegram.Code(q.Version), q.Action, q.Account, host),
				act:  tgAction{Kind: tgRequest, ID: q.ID, Label: "Pedido do autoatendimento " + what}, btn: fmt.Sprintf("pedido %d", q.ID)})
		}
	}
	if len(all) == 0 {
		return nil
	}
	keys := make([]string, len(all))
	for i, x := range all {
		keys[i] = x.key
	}
	sent, err := a.tgStateNow().sent.Sent(ctx, a.store, keys)
	if err != nil {
		return err
	}
	var fresh []cand
	for _, x := range all {
		if !sent[x.key] {
			fresh = append(fresh, x)
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	st, now := a.tgStateNow(), a.now()
	d := tgPostData{More: max(0, len(fresh)-tgListPatches)}
	for _, x := range fresh[:min(len(fresh), tgListPatches)] {
		x.act.Expires = now.Add(tgPostTTL)
		d.Items = append(d.Items, tgPostItem{Token: st.put(x.act, now), Act: x.act, Line: x.line, Button: x.btn})
	}
	text, kb := tgAlertText(d, false, func(tgPostItem) telegram.HTML { return "" })
	m, err := a.tgChannelPost(ctx, c, chat, text, kb, false)
	if err != nil {
		return err
	}
	d.Text = string(text)
	a.tgKeepPost(ctx, m, tgPostAlert, d)
	fk := make([]string, len(fresh))
	for i, x := range fresh {
		fk[i] = x.key
	}
	return a.tgStateNow().sent.Mark(ctx, a.store, fk, now)
}
