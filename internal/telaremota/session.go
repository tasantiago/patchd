package telaremota

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Upload: o que o agente manda ao servidor a cada volta.
type Upload struct {
	State, Detail    string
	JPEG             []byte // nil: sem quadro novo
	W, H             int
	ScreenW, ScreenH int
}

// ErrSessionGone: o servidor não conhece a sessão (acabou, ou o servidor reiniciou).
var ErrSessionGone = errors.New("o servidor não tem mais a sessão")

// Runner executa o job tela: pergunta a quem está na máquina, abre a fonte e mantém a sessão.
type Runner struct {
	// Ask mostra a pergunta na tela e devolve a resposta (false: não, ou sem resposta).
	Ask func(ctx context.Context, p jobs.ScreenParams) (bool, error)
	// User é a conta que está na tela agora; nil: sempre pergunta.
	User func() (string, error)
	// Open abre a fonte da tela (o auxiliar na sessão do usuário).
	Open func(ctx context.Context, p jobs.ScreenParams) (Source, error)
	// Post manda ao servidor (ErrSessionGone: acabou do lado de lá).
	Post func(ctx context.Context, session string, up Upload) (protocol.ScreenReply, error)
	// Base: o contexto do agente (a sessão continua depois do job, até o agente parar).
	Base   context.Context
	Logger *slog.Logger
	// FrameEvery: o intervalo mínimo entre dois quadros (padrão: 250 ms, até 4 por segundo).
	FrameEvery time.Duration
	// GiveUp: sem falar com o servidor por esse tempo, a sessão acaba (padrão: 20 s).
	GiveUp time.Duration
	Now    func() time.Time
	// Done (testes): chamado quando a sessão em segundo plano termina.
	Done func(reason string)

	mu     sync.Mutex
	active string
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Start executa o job: devolve o detalhe do resultado. A sessão aceita continua em segundo
// plano até o fim.
func (r *Runner) Start(ctx context.Context, p jobs.ScreenParams) (string, error) {
	if err := p.CheckWindow(r.now()); err != nil {
		return "", fmt.Errorf("%w: %v", jobs.ErrRefused, err)
	}
	r.mu.Lock()
	if r.active != "" {
		r.mu.Unlock()
		return "", fmt.Errorf("%w: já há uma sessão da tela aberta nesta máquina", jobs.ErrRefused)
	}
	r.active = p.Session
	r.mu.Unlock()
	release := func() {
		r.mu.Lock()
		r.active = ""
		r.mu.Unlock()
	}
	r.Logger.Warn("tela remota: pedido recebido", "sessao", p.Session, "por", p.By, "modo", p.Mode, "motivo", p.Reason)
	account := r.unasked(p)
	ok, err := account != "", error(nil)
	if !ok {
		actx, cancel := context.WithTimeout(ctx, 90*time.Second)
		ok, err = r.Ask(actx, p)
		cancel()
	}
	if err != nil {
		release()
		r.tell(ctx, p.Session, protocol.ScreenStateError, err.Error())
		return "", err
	}
	if !ok {
		release()
		r.tell(ctx, p.Session, protocol.ScreenStateRefused, "quem está na máquina não aceitou (ou não respondeu em 1 minuto)")
		r.Logger.Warn("tela remota: recusada na máquina", "sessao", p.Session)
		return "recusada por quem está na máquina (ou sem resposta em 1 minuto)", nil
	}
	src, err := r.Open(ctx, p)
	if err != nil {
		release()
		r.tell(ctx, p.Session, protocol.ScreenStateError, "abrir a tela: "+err.Error())
		return "", fmt.Errorf("abrir a tela: %w", err)
	}
	base := r.Base
	if base == nil {
		base = context.Background()
	}
	how := "aceita por quem está na máquina"
	if account != "" {
		how = "aberta sem perguntar, pela exceção autorizada, com a conta " + account + " na tela"
	}
	r.Logger.Warn("tela remota: "+how, "sessao", p.Session, "por", p.By, "modo", p.Mode, "ate", p.Until)
	go func() {
		reason := r.loop(base, p, src, account)
		_ = src.Close()
		release()
		r.Logger.Warn("tela remota: sessão encerrada", "sessao", p.Session, "motivo", reason)
		if r.Done != nil {
			r.Done(reason)
		}
	}()
	return how + "; sessão até " + p.Until.UTC().Format("02/01 15:04") + " UTC", nil
}

// unasked: a conta na tela, se é a que um administrador autorizou a abrir sem a pergunta. Vazio: pergunta, como sempre.
func (r *Runner) unasked(p jobs.ScreenParams) string {
	if p.NoAsk == "" || r.User == nil {
		return ""
	}
	u, err := r.User()
	if err != nil || !strings.EqualFold(u, p.NoAsk) {
		r.Logger.Warn("tela remota: a exceção não vale agora, e a pergunta vai para a tela", "sessao", p.Session, "autorizada", p.NoAsk, "na_tela", u, "error", err)
		return ""
	}
	return u
}

// tellPause: entre uma tentativa e outra de dizer o estado.
var tellPause = 2 * time.Second

// tell manda um estado sem quadro (recusa, erro, fim). Insiste um pouco: sem ele, o painel mostraria aberta uma sessão que já acabou.
func (r *Runner) tell(ctx context.Context, session, state, detail string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var err error
	for range 4 {
		if _, err = r.Post(ctx, session, Upload{State: state, Detail: detail}); err == nil || errors.Is(err, ErrSessionGone) {
			return
		}
		sleep(ctx, tellPause)
	}
	r.Logger.Warn("tela remota: estado não enviado", "sessao", session, "estado", state, "error", err)
}

// loop: captura, manda, aplica as entradas, até o fim. Devolve o motivo. account: a conta da tela que abriu sem a pergunta.
func (r *Runner) loop(ctx context.Context, p jobs.ScreenParams, src Source, account string) string {
	every, giveUp := r.FrameEvery, r.GiveUp
	if every <= 0 {
		every = 250 * time.Millisecond
	}
	if giveUp <= 0 {
		giveUp = 20 * time.Second
	}
	ctx, cancel := context.WithDeadline(ctx, p.Until)
	defer cancel()
	lastOK := r.now()
	captureFails := 0
	var pending []byte // o quadro que não chegou ao servidor vai de novo
	var queue []protocol.ScreenInput
	var pw, ph, psw, psh int
	for {
		if ctx.Err() != nil {
			if r.now().Before(p.Until) {
				return "o agente parou"
			}
			return "o prazo acabou"
		}
		f, err := src.Frame(ctx, p.Width)
		switch {
		case errors.Is(err, ErrEndedByUser):
			r.tell(context.WithoutCancel(ctx), p.Session, protocol.ScreenStateEnded, "quem está na máquina encerrou")
			return "quem está na máquina encerrou"
		case err != nil:
			captureFails++
			if captureFails >= 5 {
				r.tell(context.WithoutCancel(ctx), p.Session, protocol.ScreenStateError, "a captura da tela falhou: "+err.Error())
				return "a captura falhou: " + err.Error()
			}
		default:
			captureFails = 0
			if f.Changed {
				pending, pw, ph, psw, psh = f.JPEG, f.W, f.H, f.ScreenW, f.ScreenH
			}
		}
		up := Upload{State: protocol.ScreenStateActive}
		if account != "" {
			up.Detail = protocol.ScreenUnasked + account
		}
		if pending != nil {
			up.JPEG, up.W, up.H, up.ScreenW, up.ScreenH = pending, pw, ph, psw, psh
		}
		sent := r.now()
		reply, err := r.Post(ctx, p.Session, up)
		switch {
		case errors.Is(err, ErrSessionGone):
			return "o servidor encerrou a sessão"
		case err != nil:
			if ctx.Err() != nil {
				continue
			}
			if r.now().Sub(lastOK) > giveUp {
				return "sem falar com o servidor: " + err.Error()
			}
			sleep(ctx, time.Second)
			continue
		}
		lastOK, pending, account = r.now(), nil, ""
		if reply.End {
			return "encerrada pelo servidor: " + reply.Reason
		}
		for _, in := range reply.Inputs {
			if p.Mode == jobs.ScreenControl && in.Check() == nil { // só ver: o agente não aplica, mesmo que o servidor mande
				queue = append(queue, pieces(in)...)
			}
		}
		for turn := r.now(); len(queue) > 0 && r.now().Sub(turn) < inputTurn; {
			in := queue[0]
			queue = queue[1:]
			if err := src.Input(ctx, in); errors.Is(err, ErrEndedByUser) {
				r.tell(context.WithoutCancel(ctx), p.Session, protocol.ScreenStateEnded, "quem está na máquina encerrou")
				return "quem está na máquina encerrou"
			} else if err != nil {
				r.Logger.Warn("tela remota: entrada não aplicada", "sessao", p.Session, "tipo", in.Kind, "error", err)
			}
		}
		// Depois de um quadro, o intervalo; sem quadro e sem entrada, o servidor já segurou a
		// resposta (até 1 s): só não deixa virar um laço apertado se ele não segurar.
		if waited := r.now().Sub(sent); len(queue) == 0 && (up.JPEG != nil || (len(reply.Inputs) == 0 && waited < every)) {
			sleep(ctx, every-min(waited, every)+time.Millisecond)
		}
	}
}

// Um texto longo vai em pedaços, com um quadro entre eles: quem atende o vê aparecer, e o servidor não dá o computador por mudo. Num teclado sem
// acentos, o GNOME leva quase meio segundo em cada letra acentuada.
const inputPiece = 40 // letras

var inputTurn = 3 * time.Second // depois disso, um quadro

func pieces(in protocol.ScreenInput) []protocol.ScreenInput {
	text := []rune(in.Text)
	if len(text) <= inputPiece {
		return []protocol.ScreenInput{in}
	}
	var out []protocol.ScreenInput
	for part := range slices.Chunk(text, inputPiece) {
		in.Text = string(part)
		out = append(out, in)
	}
	return out
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
