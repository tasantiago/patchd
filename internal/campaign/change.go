package campaign

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
)

// Operações do admin numa campanha (Aula 11.2: as mesmas da linha de comando e do painel).
const (
	OpPause  = "pause"
	OpResume = "resume"
	OpCancel = "cancel"
	// OpReplace: a repetição encerra a execução que o servidor pausou, para a nova sair no lugar.
	OpReplace = "replace"
)

// ErrState: a operação não vale no estado atual (pausar uma pausada, cancelar uma concluída).
var ErrState = errors.New("operação fora de estado")

// ErrChanged: entre ler e gravar, a campanha mudou (o motor ou outro admin). Nada foi feito.
var ErrChanged = errors.New("a campanha mudou de estado agora há pouco; confira e tente de novo")

// ChangeStore é o que as operações usam do banco.
type ChangeStore interface {
	SaveCampaign(ctx context.Context, c Campaign, from string) (bool, error)
	CampaignJobs(ctx context.Context, id int64, idx int) ([]JobState, error)
	CancelJob(ctx context.Context, id int64, by string) (bool, error)
}

type ProviderStateChanger interface {
	ChangeProviderCampaign(context.Context, int64, string, string, string, string) error
}

// Change pausa, retoma ou cancela a campanha c (lida há pouco). A gravação só acontece se
// o estado ainda for o lido (from): o motor, que avança a cada minuto, nunca desfaz a
// decisão do admin, e o admin nunca desfaz a do motor sem ver. No cancelamento, os jobs
// ainda pendentes da campanha são cancelados; os entregues seguem (o agente pode estar
// executando). by aparece no detalhe ("pausada por fulano").
func Change(ctx context.Context, st ChangeStore, c Campaign, op, by string) (canceledJobs int, err error) {
	from := c.State
	switch op {
	case OpPause:
		if c.State != StateRunning {
			return 0, fmt.Errorf("%w: a campanha está %s; só se pausa uma em andamento", ErrState, c.State)
		}
		c.State, c.Detail = StatePaused, "pausada por "+by
	case OpResume:
		if err := Resume(&c); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrState, err)
		}
		c.Detail = "retomada por " + by
	case OpCancel:
		if c.State == StateDone || c.State == StateCanceled {
			return 0, fmt.Errorf("%w: a campanha já está %s", ErrState, c.State)
		}
		c.State, c.Detail = StateCanceled, "cancelada por "+by
	case OpReplace:
		if c.State != StatePaused || c.PausedByPerson() {
			return 0, fmt.Errorf("%w: a campanha está %s; só a que o servidor pausou dá lugar à próxima execução", ErrState, c.State)
		}
		c.State, c.Detail = StateCanceled, "encerrada pela "+by+"; estava pausada: "+c.Detail
	default:
		return 0, fmt.Errorf("operação desconhecida %q", op)
	}
	if c.Provider != "" && c.Provider != "patchd_agent" {
		handler, ok := st.(ProviderStateChanger)
		if !ok {
			return 0, ErrState
		}
		return 0, handler.ChangeProviderCampaign(ctx, c.ID, c.Provider, from, c.State, by)
	}
	ok, err := st.SaveCampaign(ctx, c, from)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrChanged
	}
	if op != OpCancel && op != OpReplace {
		return 0, nil
	}
	for idx := range c.StageCount() {
		list, err := st.CampaignJobs(ctx, c.ID, idx)
		if err != nil {
			return canceledJobs, err
		}
		for _, j := range list {
			if j.State == jobs.StatePending {
				if ok, _ := st.CancelJob(ctx, j.ID, "cancelamento da campanha "+strconv.FormatInt(c.ID, 10)); ok {
					canceledJobs++
				}
			}
		}
	}
	return canceledJobs, nil
}

// ResendStore é o que o pedido de reenvio usa do banco.
type ResendStore interface {
	RequestResend(ctx context.Context, id int64, reasons []string, detail, from string) (bool, error)
}

// RequestResend pede ao motor que reenvie, na etapa atual, os jobs sem sucesso
// dos motivos escolhidos (ResendReasons). Vale na campanha pausada ou em andamento; a pausada
// volta a andar, sem aceitar as falhas: o que falhar de novo pausa de novo. O motor faz o
// reenvio no próximo minuto, refazendo o plano de cada máquina (a que já não precisa sai
// como "dispensado").
func RequestResend(ctx context.Context, st ResendStore, c Campaign, reasons []string, by string) error {
	if c.State != StatePaused && c.State != StateRunning {
		return fmt.Errorf("%w: a campanha está %s; o reenvio vale na pausada ou em andamento", ErrState, c.State)
	}
	if c.LaunchedIdx != c.CurrentIdx {
		return fmt.Errorf("%w: a etapa atual ainda não foi liberada", ErrState)
	}
	if len(reasons) == 0 {
		return errors.New("escolha o que reenviar")
	}
	for _, r := range reasons {
		if !slices.Contains(ResendReasons, r) {
			return fmt.Errorf("motivo de reenvio desconhecido %q", r)
		}
	}
	ok, err := st.RequestResend(ctx, c.ID, reasons, fmt.Sprintf("reenvio pedido por %s (%s): sai no próximo minuto", by, strings.Join(reasons, ", ")), c.State)
	if err != nil {
		return err
	}
	if !ok {
		return ErrChanged
	}
	return nil
}
