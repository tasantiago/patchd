package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// O acesso da TI aos computadores com Linux (docs/admin-local.md). Quem administra o próprio computador consegue mudar a senha da conta de
// suporte, ou tirar o sudo dela. O agente confere e conta no check-in; aqui, o servidor anota, avisa e pede uma troca de senha, que devolve
// tudo. Se a mudança se repete, ele para: aí é assunto de conversa, e não de máquina.

const (
	// SupportGuardKey: o que fazer quando mexem na conta de suporte: SupportFix ou SupportTell.
	SupportGuardKey = "PATCHD_ADMIN_LOCAL_PROTEGER"
	SupportFix      = "consertar"
	SupportTell     = "avisar"

	// supportOften: tantas vezes em supportWindow, no mesmo computador, e o patchd para de consertar.
	supportOften  = 3
	supportWindow = 7 * 24 * time.Hour
	// supportRetry: a espera depois do primeiro conserto que não deu. Cresce quatro vezes a cada um, até um dia.
	supportRetry = 15 * time.Minute
	supportShown = 90 * 24 * time.Hour
	supportRows  = 10
)

func (a *api) supportFixes() bool {
	return a.params == nil || a.params.Value(SupportGuardKey) != SupportTell
}

// noteSupport cuida do que o check-in contou da conta de suporte. Um defeito aqui não derruba o check-in. Vem depois de o estado estar no
// banco e antes da entrega dos jobs: o conserto vai na mesma resposta.
func (a *api) noteSupport(r *http.Request, id string, st *protocol.MachineState) {
	if st == nil || st.Support == nil { // não conferiu: não quer dizer que está tudo bem
		return
	}
	if err := a.supportReport(r.Context(), id, *st.Support); err != nil {
		a.logger.Error("conta de suporte: tratar o que mudou", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
	}
}

func (a *api) supportReport(ctx context.Context, id string, now protocol.SupportAccess) error {
	open, err := a.store.SupportIncidents(ctx, store.SupportIncidentFilter{MachineID: id, Open: true, Limit: 1})
	if err != nil || len(open) == 0 && len(now.Problems) == 0 {
		return err
	}
	kept, err := a.keptLocalAdmin(ctx, id)
	if err != nil {
		return err
	}
	at := a.now()
	if len(now.Problems) == 0 || kept.why != "" || kept.account != now.Account { // voltou ao normal, ou a TI já não cuida desta conta
		if len(open) == 0 {
			return nil
		}
		i := open[0]
		i.ClosedAt, i.Fixed = &at, len(now.Problems) == 0 && kept.valid.State == store.BIOSActive && !kept.valid.CreatedAt.Before(i.At)
		a.logger.Info("conta de suporte: fechado", "machine_id", id, "conta", now.Account, "conserto", i.Fixed)
		return a.store.UpdateSupportIncident(ctx, i)
	}
	if len(open) == 0 {
		if kept.waiting { // a senha está sendo trocada: o que o computador vê agora já vai mudar
			return nil
		}
		if ok, err := a.store.OpenSupportIncident(ctx, store.SupportIncident{MachineID: id, Account: now.Account, Problems: now.Problems, At: at}); err != nil || !ok {
			return err // já havia: outro check-in chegou junto, e cuida dela
		}
		what := supportWhat(now.Problems)
		a.logger.Warn("conta de suporte mexida por fora do patchd", "machine_id", id, "conta", now.Account, "mudancas", now.Problems)
		a.security(ctx, store.SecurityEvent{Action: siem.SupportTouched, MachineID: id, Target: id, Detail: texto.Clip("conta "+now.Account+": "+what, 500)})
		if open, err = a.store.SupportIncidents(ctx, store.SupportIncidentFilter{MachineID: id, Open: true, Limit: 1}); err != nil || len(open) == 0 {
			return err
		}
	}
	i := open[0]
	i.Problems = now.Problems
	if i.TriedAt != nil && kept.last.State == store.BIOSFailed && !kept.last.CreatedAt.Before(*i.TriedAt) {
		i.Failure = supportFailure(kept.last.Result)
	}
	if kept.waiting || i.Held || !a.supportFixes() || i.TriedAt != nil && at.Sub(*i.TriedAt) < supportWait(i.Tries) {
		return a.store.UpdateSupportIncident(ctx, i)
	}
	recent, err := a.store.SupportIncidents(ctx, store.SupportIncidentFilter{MachineID: id, Since: at.Add(-supportWindow), Limit: supportOften + 1})
	if err != nil {
		return err
	}
	if len(recent) > supportOften {
		i.Held = true
		a.auditServer(ctx, "admin_local.consertar.parar", id, fmt.Sprintf("conta %s: %s; já tinha sido mexida %d vezes em 7 dias", i.Account, supportWhat(i.Problems), supportOften))
		return a.store.UpdateSupportIncident(ctx, i)
	}
	job, refusal, err := a.rotateLocalAdmin(ctx, id, localAdminAuto, "", false)
	if err != nil {
		return err
	}
	i.Tries, i.TriedAt, i.Failure = i.Tries+1, &at, refusal
	if refusal == "" {
		a.auditServer(ctx, "admin_local.consertar", id, fmt.Sprintf("conta %s: %s; job %d põe uma senha nova e devolve o acesso", i.Account, supportWhat(i.Problems), job))
	}
	return a.store.UpdateSupportIncident(ctx, i)
}

// supportWait: quanto esperar depois de tries consertos pedidos.
func supportWait(tries int) time.Duration {
	wait := supportRetry
	for range min(max(tries, 1), 5) - 1 {
		wait *= 4
	}
	return min(wait, localAdminRetry)
}

// supportFailure: o que o computador respondeu, sem o que a fila de jobs põe na frente.
func supportFailure(result string) string {
	return shortError(strings.TrimPrefix(cmp.Or(result, "o computador não disse por quê"), "o agente informou falha: "), 250)
}

// supportWhat: "a senha foi mudada e a conta perdeu o sudo".
func supportWhat(problems []string) string { return store.SupportText(problems) }

// --- No painel ---------------------------------------------------------------------------

// supportNote é o que a aba Segurança diz da proteção da conta.
type supportNote struct {
	Alert   string // mexeram, e ainda não voltou
	Next    string // o que o patchd está fazendo, ou o que falta
	Doubt   bool   // a senha guardada pode não valer
	History string
	Watched bool // o agente confere
	Late    bool // sabe conferir, e ainda não confere
}

func (a *api) supportNoteOf(ctx context.Context, id, account string, caps []string) (n supportNote, err error) {
	list, err := a.store.SupportIncidents(ctx, store.SupportIncidentFilter{MachineID: id, Since: a.now().Add(-supportShown), Limit: 50})
	if err != nil {
		return n, err
	}
	if h, ok, err := a.store.HostState(ctx, id); err != nil {
		return n, err
	} else if ok && h.State != nil && h.State.Support != nil {
		n.Watched = h.State.Support.Account == account
	}
	n.Late = !n.Watched && slices.Contains(caps, protocol.CapabilitySupportWatch)
	if len(list) == 0 {
		return n, nil
	}
	if i := list[0]; i.ClosedAt == nil {
		n.Alert = fmt.Sprintf("Mexeram na conta %s por fora do patchd: %s (visto em %s).", i.Account, supportWhat(i.Problems), a.stamp(i.At))
		n.Doubt = len(i.Problems) > 1 || i.Problems[0] != protocol.SupportNoSudo
		n.Next = a.supportNext(i)
	}
	n.History = fmt.Sprintf("Mexeram nela %s em 90 dias, a última em %s.", counted(len(list), "vez", "vezes"), a.stamp(list[0].At))
	return n, nil
}

// supportNext: o que acontece agora com uma ocorrência aberta.
func (a *api) supportNext(i store.SupportIncident) string {
	switch {
	case i.Held:
		return fmt.Sprintf("Já tinha acontecido %d vezes em 7 dias, e o patchd parou de consertar sozinho. Converse com quem usa o computador; depois, Trocar agora conserta.", supportOften)
	case i.Failure != "" && i.TriedAt != nil && a.supportFixes():
		return fmt.Sprintf("O patchd tentou consertar e não conseguiu: %s. Tenta de novo a partir de %s.", strings.TrimRight(i.Failure, "."), a.stamp(i.TriedAt.Add(supportWait(i.Tries))))
	case !a.supportFixes():
		return "O patchd está configurado só para avisar. Trocar agora põe uma senha nova e devolve o acesso."
	}
	return "O patchd já pediu uma senha nova, que devolve o acesso. Leva o tempo de um ou dois contatos do computador."
}

type supportRow struct {
	ID, Name, What, When, State, Class string
}

// supportRecent: as ocorrências do parque, para a página Linux.
func (a *api) supportRecent(ctx context.Context, name func(id string) string) (rows []supportRow, more int, err error) {
	list, err := a.store.SupportIncidents(ctx, store.SupportIncidentFilter{Since: a.now().Add(-30 * 24 * time.Hour), Limit: 500})
	if err != nil {
		return nil, 0, err
	}
	for _, open := range []bool{true, false} { // as abertas primeiro
		for _, i := range list {
			if (i.ClosedAt == nil) != open {
				continue
			}
			if len(rows) == supportRows {
				more++
				continue
			}
			r := supportRow{ID: i.MachineID, Name: name(i.MachineID), What: supportWhat(i.Problems), When: a.stamp(i.At), State: "consertando", Class: "atencao"}
			switch {
			case i.ClosedAt != nil && i.Fixed:
				r.State, r.Class = "consertada", "ok"
			case i.ClosedAt != nil:
				r.State, r.Class = "voltou ao normal", ""
			case i.Held:
				r.State, r.Class = "repetiu: o patchd parou", "grave"
			case !a.supportFixes():
				r.State, r.Class = "à espera de alguém", "grave"
			case i.Failure != "":
				r.State, r.Class = "não deu: "+shortError(i.Failure, 120), "grave"
			}
			rows = append(rows, r)
		}
	}
	return rows, more, nil
}

func init() {
	template.Must(pages.New("conta-de-suporte-mexida").Parse(`{{define "conta-de-suporte-mexida"}}{{with .Alert}}<p class="aviso erro" role="alert">{{.}} {{$.Next}}</p>{{end}}{{if .Late}}<p class="aviso atencao">O patchd ainda não confere se alguém mexe nesta conta: isso começa na próxima troca de senha. <b>Trocar agora</b> já começa.</p>{{end}}{{end}}`))
}
