package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/recovery"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
)

// A recuperação do agente, vista do servidor (docs/recuperacao.md): o que houve em cada computador, quem voltou sozinho e quem precisa de uma pessoa.

// RecoveryKey: a recuperação automática ligada ("1") ou desligada ("0").
const RecoveryKey = "PATCHD_AGENT_RECOVERY"

const (
	recoveryDays = 30
	// recoveryReports: por computador e por hora. A recuperação fala quando algo muda; mais que isso é um computador com defeito.
	recoveryReports = 60
)

func (a *api) noRecovery() bool { return a.params != nil && a.params.Value(RecoveryKey) == "0" }

// submitRecovery: POST /api/v1/agent/recovery. Quem fala é a recuperação, e não o agente: isto não conta como contato dele.
func (a *api) submitRecovery(w http.ResponseWriter, r *http.Request, id string) {
	var rep protocol.RecoveryReport
	if !decodeJSON(w, r, &rep) {
		return
	}
	now := a.now()
	if err := rep.Validate(now); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_recovery", err.Error())
		return
	}
	if a.limiter.take(now, quota{"rec\x00" + id, recoveryReports}) == 0 {
		writeError(w, http.StatusTooManyRequests, "too_many", "recuperações demais em pouco tempo")
		return
	}
	if err := a.store.SaveRecoveries(r.Context(), id, rep.Incidents, now); err != nil {
		a.internalError(w, r, "guardar a recuperação do agente", err)
		return
	}
	for _, i := range rep.Incidents {
		a.logger.Info("recuperação do agente", "machine_id", id, "problema", i.Problem, "desde", i.Since, "tentativas", i.Tries, "voltou", i.FixedAt != nil, "motivo", i.Why, "falha", i.Failure,
			"request_id", RequestID(r.Context()))
		if i.Problem == protocol.RecoveryHung || i.Problem == protocol.RecoveryUpdate || !a.siemConfig().On() || !a.siemSeen.once(fmt.Sprintf("recuperacao\x00%s\x00%d", id, i.Since.Unix()), 7*24*time.Hour, now) {
			continue
		}
		a.security(r.Context(), store.SecurityEvent{Action: siem.AgentStopped, MachineID: id, Remote: remoteIP(r), Detail: strings.Trim(recovery.Label(i.Problem)+"; "+i.Why, "; ")})
	}
	writeJSON(w, http.StatusOK, protocol.SubmitResponse{Status: "stored"})
}

// recoveryRow é uma ocorrência na tela.
type recoveryRow struct {
	Name, Href, Version, At, What, Why, State, Class string
	Times                                            int // em 7 dias, neste computador
	Needs                                            bool
}

func recoveryState(r store.Recovery) (text, class string) {
	switch {
	case r.FixedAt != nil && r.Ours:
		return "Voltou sozinho em " + spanText(r.FixedAt.Sub(r.Since)), "concluido"
	case r.FixedAt != nil:
		return "Voltou em " + spanText(r.FixedAt.Sub(r.Since)), "concluido"
	case !alerts.RecoveryStuck(r):
		return "O agente voltou a falar", "concluido"
	case r.Problem == protocol.RecoveryBlocked:
		return "Bloqueado: a recuperação não mexe", "falhou"
	}
	return fmt.Sprintf("Não voltou, com %d tentativa(s)", r.Tries), "falhou"
}

func recoveryWhy(r store.Recovery) string {
	return strings.Trim(r.Why+"; "+r.Failure, "; ")
}

// recoverySub: a linha de baixo do número de computadores em que o agente parou.
func recoverySub(needs int) string {
	s := fmt.Sprintf("em %d dias; ", recoveryDays)
	switch needs {
	case 0:
		return s + "nenhum precisa de alguém"
	case 1:
		return s + "1 precisa de alguém"
	}
	return s + fmt.Sprintf("%d precisam de alguém", needs)
}

// recoveryRows: uma linha por ocorrência, com as que precisam de alguém na frente.
func (a *api) recoveryRows(list []store.Recovery, now time.Time) (rows []recoveryRow, needs, stopped int) {
	times, seen := map[string]int{}, map[string]bool{}
	for _, r := range list {
		if now.Sub(r.Since) <= alerts.RecoveryWindow {
			times[r.MachineID]++
		}
	}
	var first, rest []recoveryRow
	for _, r := range list {
		x := recoveryRow{Name: cmp.Or(r.Hostname, short(r.MachineID)), Href: machinePath(r.MachineID) + "?aba=tempo&tipo=agente", Version: dash(r.AgentVersion), At: a.stamp(r.Since),
			What: upperFirst(recovery.Label(r.Problem)), Why: recoveryWhy(r), Times: times[r.MachineID]}
		x.State, x.Class = recoveryState(r)
		x.Needs = !seen[r.MachineID] && (alerts.RecoveryStuck(r) || x.Times >= alerts.RecoveryOften)
		seen[r.MachineID] = true
		if x.Needs {
			needs++
			first = append(first, x)
		} else {
			rest = append(rest, x)
		}
	}
	return append(first, rest...), needs, len(seen)
}

// recoveryNote: o aviso na página do computador e no robô. Vazio: nada a dizer.
func (a *api) recoveryNote(ctx context.Context, id string) string {
	now := a.now()
	list, err := a.store.Recoveries(ctx, store.RecoveryFilter{MachineID: id, Since: now.Add(-alerts.RecoveryWindow)})
	if err != nil {
		a.logger.Warn("ler as recuperações do agente", "machine_id", id, "error", err)
		return ""
	}
	if len(list) == 0 {
		return ""
	}
	r := list[0]
	why := ""
	if w := recoveryWhy(r); w != "" {
		why = " (" + w + ")"
	}
	switch {
	case alerts.RecoveryStuck(r):
		return fmt.Sprintf("O agente parou %s: %s%s. A recuperação tentou %d vez(es) e ele não voltou.", ago(now.Sub(r.Since)), recovery.Label(r.Problem), why, r.Tries)
	case len(list) >= alerts.RecoveryOften:
		return fmt.Sprintf("O agente parou %d vezes em 7 dias, e voltou. A última, %s: %s%s.", len(list), ago(now.Sub(r.Since)), recovery.Label(r.Problem), why)
	}
	return ""
}

func (a *api) timelineRecovery(ctx context.Context, id string, since time.Time) ([]timelineItem, error) {
	list, err := a.store.Recoveries(ctx, store.RecoveryFilter{MachineID: id, Since: since, Limit: 200})
	if err != nil {
		return nil, err
	}
	var out []timelineItem
	for _, r := range list {
		state, class := recoveryState(r)
		it := timelineItem{At: r.Since, Kind: "agente", Title: "O agente parou: " + recovery.Label(r.Problem), Text: strings.Trim(state+". "+recoveryWhy(r), ". "), Level: "atencao"}
		if class == "falhou" {
			it.Level = "erro"
		}
		out = append(out, it)
	}
	return out, nil
}
