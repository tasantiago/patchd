package agent

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Não atrapalhar (docs/nao-atrapalhar.md): o job de campanha com quiet=true não começa durante a
// reunião ou a apresentação de quem está no computador. Volta "adiado" na hora, sem tocar na
// máquina; quando a pessoa termina, o agente avisa (Unblocked) e a campanha pede de novo. O
// reinício já agendado que cairia no meio de uma chamada é cancelado antes da hora.
//
// O computador nunca fica para trás por causa disso: cada espera tem limite de tempo e de vezes,
// e um microfone que o Windows diz estar sempre em uso só atrasa uma vez.
const (
	// quietMax: quanto, contado do primeiro adiamento, as reuniões seguram os jobs.
	quietMax = 4 * time.Hour
	// quietTimes: quantas reuniões seguram os jobs nesse prazo (cada uma gasta uma tentativa da
	// campanha).
	quietTimes = 6
	// quietRenew: um novo prazo só começa depois disso, e só se o computador já foi visto livre.
	quietRenew = 12 * time.Hour
	// quietFree: livre por este tempo, a reunião acabou (e não só o intervalo entre duas).
	quietFree = 5 * time.Minute
	// quietBeforeReboot: a esta distância do reinício, ainda dá tempo de cancelar.
	quietBeforeReboot = 3 * time.Minute
	// presentingFor: quanto vale um "estou apresentando" da Central (ela repete a cada minuto).
	presentingFor = 150 * time.Second
)

// ReasonQuiet: o motivo do check-in antecipado quando a reunião acaba, ou quando ela cancela um
// reinício.
const ReasonQuiet = "reuniao"

// ReasonStayOut: o do reinício que escolhia por onde iniciar e não aconteceu.
const ReasonStayOut = "reinicio-cancelado"

type quietState struct {
	mu         sync.Mutex
	since      time.Time // o primeiro adiamento do prazo atual; zero: nenhum
	times      int
	seenFree   bool      // já foi visto livre por quietFree desde since
	freeSince  time.Time // zero: ocupado na última conferência
	waiting    []int64   // adiados que esperam a reunião acabar
	presenting time.Time // até quando vale o aviso da Central
	reboot     *PendingReboot
	into       *PendingReboot // o que deixou recado na placa: se não acontecer, o recado sai
	aborted    int64          // o job do reinício que a reunião cancelou, até o ciclo contar ao servidor
}

// Presenting recebe da Central que a pessoa está com uma apresentação em tela cheia.
func (a *Agent) Presenting() {
	a.qs.mu.Lock()
	defer a.qs.mu.Unlock()
	a.qs.presenting = time.Now().Add(presentingFor) // o canal local abre antes de o relógio do laço existir
}

// inCall: há reunião ou apresentação agora. Com a trava.
func (a *Agent) inCall() bool {
	return a.now().Before(a.qs.presenting) || a.InCall != nil && a.InCall()
}

// quietHold diz se o job tem de esperar a reunião, e passa a vigiar o fim dela.
func (a *Agent) quietHold(id int64) bool {
	q := &a.qs
	q.mu.Lock()
	defer q.mu.Unlock()
	return a.quietHoldLocked(id)
}

func (a *Agent) quietHoldLocked(id int64) bool {
	q := &a.qs
	if a.InCall == nil || !a.inCall() {
		return false
	}
	now := a.now()
	if q.since.IsZero() || q.seenFree && now.Sub(q.since) >= quietRenew {
		q.since, q.times, q.seenFree = now, 0, false
	}
	if now.Sub(q.since) >= quietMax || q.times >= quietTimes && len(q.waiting) == 0 {
		a.Logger.Info("computador em reunião, mas a espera chegou ao limite: o job segue", "job_id", id)
		return false
	}
	if len(q.waiting) == 0 { // vários jobs juntos, ou a mesma reunião: uma vez só
		q.times++
	}
	q.freeSince = time.Time{}
	if len(q.waiting) < maxBlocked {
		q.waiting = append(q.waiting, id)
	}
	return true
}

// checkQuiet confere, a cada minuto, se a reunião acabou (ou a espera chegou ao limite): true se
// há job adiado para ir de novo. Só pergunta ao sistema quando há o que decidir.
func (a *Agent) checkQuiet() bool {
	if a.InCall == nil {
		return false
	}
	q := &a.qs
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.since.IsZero() || q.seenFree && len(q.waiting) == 0 {
		return false
	}
	now := a.now()
	if a.inCall() {
		q.freeSince = time.Time{}
	} else if q.freeSince.IsZero() {
		q.freeSince = now
	}
	free := !q.freeSince.IsZero() && now.Sub(q.freeSince) >= quietFree
	if free {
		q.seenFree = true
	}
	if len(q.waiting) == 0 || !free && now.Sub(q.since) < quietMax {
		return false
	}
	a.Logger.Info("a reunião acabou ou a espera chegou ao limite: os jobs adiados podem ir de novo", "jobs", q.waiting)
	a.release(q.waiting)
	q.waiting = nil
	return true
}

// release põe os jobs na lista de liberados do próximo check-in.
func (a *Agent) release(ids []int64) {
	bs := a.blockedInit()
	bs.mu.Lock()
	defer bs.mu.Unlock()
	for _, id := range ids {
		if !slices.Contains(bs.unblocked, id) && len(bs.unblocked) < maxBlocked {
			bs.unblocked = append(bs.unblocked, id)
		}
	}
}

// watchReboot guarda o reinício agendado que respeita a reunião; nil: não há.
func (a *Agent) watchReboot(pr *PendingReboot) {
	a.qs.mu.Lock()
	defer a.qs.mu.Unlock()
	a.qs.reboot, a.qs.into = nil, nil
	if pr != nil && pr.Into != "" {
		c := *pr
		a.qs.into = &c
	}
	if pr != nil && pr.Quiet {
		c := *pr
		a.qs.reboot = &c
	}
}

// checkStayOut confere, a cada minuto, se o reinício que deixou recado na placa passou da hora sem acontecer (alguém cancelou no computador), e apaga o
// recado já, mesmo sem rede: até o próximo ciclo, a pessoa reiniciaria pelo menu e cairia no pen drive ou na tela da BIOS. true: há o que contar.
func (a *Agent) checkStayOut(ctx context.Context) bool {
	a.qs.mu.Lock()
	pr := a.qs.into
	if pr == nil || !a.now().After(pr.At.Add(rebootLateInto)) {
		a.qs.mu.Unlock()
		return false
	}
	a.qs.into = nil
	a.qs.mu.Unlock()
	if a.RebootStatus != nil {
		if st, err := a.RebootStatus(ctx); err == nil && st.LastBoot != nil && st.LastBoot.After(pr.BootBefore.Add(time.Minute)) {
			return false // aconteceu: a placa já leu o recado
		}
	}
	a.stayOut(ctx, pr)
	return true
}

// checkQuietReboot cancela o reinício que está para acontecer no meio de uma reunião: true se
// cancelou (o ciclo conta ao servidor, e a campanha pede outro quando a pessoa terminar).
func (a *Agent) checkQuietReboot(ctx context.Context) bool {
	q := &a.qs
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.reboot == nil || a.AbortRestart == nil {
		return false
	}
	left := q.reboot.At.Sub(a.now())
	if left > quietBeforeReboot {
		return false
	}
	id := q.reboot.JobID
	if left <= 0 {
		q.reboot = nil
		return false
	}
	if !a.quietHoldLocked(id) {
		return false
	}
	if err := a.AbortRestart(ctx); err != nil {
		a.Logger.Warn("reinício no meio de uma reunião: não deu para cancelar", "job_id", id, "error", err)
		q.waiting = slices.DeleteFunc(q.waiting, func(w int64) bool { return w == id })
		return false
	}
	q.reboot, q.aborted = nil, id
	a.Logger.Info("reinício cancelado: computador em reunião", "job_id", id)
	return true
}

// quietAborted diz se a reunião cancelou o reinício deste job (e esquece a resposta).
func (a *Agent) quietAborted(id int64) bool {
	a.qs.mu.Lock()
	defer a.qs.mu.Unlock()
	if id == 0 || a.qs.aborted != id {
		return false
	}
	a.qs.aborted = 0
	return true
}

// holdForCall responde "adiado" ao job que tem de esperar a reunião; true: não siga com ele.
func (a *Agent) holdForCall(state *State, id int64, quiet bool) bool {
	if !quiet || !a.quietHold(id) {
		return false
	}
	a.Logger.Info("job adiado: computador em reunião ou apresentação", "job_id", id)
	a.queueJobResult(state, id, protocol.JobResultPostponed, jobs.ErrBusy.Error()+"; vai de novo quando terminar")
	return true
}
