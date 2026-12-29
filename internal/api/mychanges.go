package api

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// "O que mudou neste computador" (docs/meu-computador.md), para quem o usa: o que entrou, saiu e foi feito nele em
// 30 dias, e se foi a TI. Sai da linha do tempo, só com o que muda o dia da pessoa: as anotações da equipe, os
// alertas, a segurança, o terminal e as perguntas ao parque não vão.

// changeLag: o inventário que mostra o programa novo chega até isto depois de a tarefa terminar.
const changeLag = 48 * time.Hour

// changeJobs: o que cada tarefa concluída quer dizer para a pessoa. As de programa são à parte: o inventário diz
// melhor o que mudou.
var changeJobs = map[string]string{
	jobs.TypeWinUpdate: "Atualizações do Windows instaladas", jobs.TypeUpdate: "Atualizações do sistema instaladas", jobs.TypeReboot: "Computador reiniciado",
	jobs.TypeCleanup: "Arquivos temporários apagados", jobs.TypeBIOSSettings: "Configurações da placa-mãe alteradas", jobs.TypeBIOSBoot: "Ordem de inicialização alterada", jobs.TypeScript: "Manutenção feita pela equipe de TI",
	jobs.TypeScreen: "Acesso à tela, com permissão dada neste computador",
}

// changeProgram é um programa que uma tarefa pôs, trocou ou tirou.
type changeProgram struct {
	name, version, by string
	rules             []thirdparty.App    // as que o reconhecem no inventário; nenhuma: vale o nome
	linux             *jobs.LinuxPackages // o instalado num Linux, com o nome de cada forma
	source            string              // o removido de uma loja do Linux ("snap:firefox")
	at                time.Time
	removed, told     bool
}

// showsUp: a tarefa que terminou em done explica o que o inventário de at mostrou.
func showsUp(done, at time.Time) bool {
	return !done.After(at.Add(time.Hour)) && at.Sub(done) <= changeLag
}

// owns: o programa do inventário é este, na hora certa.
func (p *changeProgram) owns(program string, at time.Time, removed bool) bool {
	switch {
	case p.removed != removed || !showsUp(p.at, at):
		return false
	case p.linux != nil:
		return slices.ContainsFunc([]protocol.Software{{Source: program}, {Name: program, Source: protocol.SourceDpkg}, {Name: program, Source: protocol.SourceRPM}}, p.linux.Has)
	case p.source != "":
		return program == p.source
	}
	return program == p.name || strings.EqualFold(program, programName(p.name)) || slices.ContainsFunc(p.rules, func(r thirdparty.App) bool { return r.MatchesName(program) })
}

// myChanges junta as mudanças da máquina, a mais nova primeiro. Dos programas instalados só para uma conta, vão os
// de quem pergunta: os das outras não são assunto dela. from: desde quando se sabe (zero: os ChangesDays inteiros).
func (a *api) myChanges(ctx context.Context, id string, u protocol.SelfServiceUser) (out []protocol.SelfServiceChange, from time.Time, err error) {
	since := a.now().AddDate(0, 0, -protocol.ChangesDays)
	js, err := a.store.Jobs(ctx, id, timelineJobs)
	if err != nil {
		return nil, from, err
	}
	rules := map[string][]thirdparty.App{}
	if a.tpManifest != nil {
		for _, r := range a.tpManifest.Get().Apps {
			rules[r.ID] = append(rules[r.ID], r)
		}
	}
	var programs []*changeProgram
	var updates []time.Time // quando o patchd atualizou o sistema
	for _, j := range js {
		if j.State != jobs.StateDone || j.FinishedAt == nil || j.FinishedAt.Before(since) {
			continue
		}
		by := protocol.ChangeByIT
		if who, own := strings.CutPrefix(j.CreatedBy, store.SelfServiceAuthorPrefix); own {
			if by = protocol.ChangeByOther; strings.EqualFold(who, u.Account) {
				by = protocol.ChangeByYou
			}
		}
		if j.Type == jobs.TypeUpdate {
			updates = append(updates, *j.FinishedAt)
		}
		switch j.Type {
		case jobs.TypeThirdParty, jobs.TypeUninstall, jobs.TypeInstall, jobs.TypeQuickFix:
			full, ok, err := a.store.JobForMachine(ctx, id, j.ID)
			if err != nil {
				return nil, from, err
			}
			if !ok {
				continue
			}
			if j.Type == jobs.TypeQuickFix {
				out = append(out, protocol.SelfServiceChange{At: *j.FinishedAt, Title: "Correção feita: " + quickFixLabel(jobQuickFix(full)), By: by})
			} else if p := jobProgram(full, rules); p != nil {
				p.at, p.by = *j.FinishedAt, by
				programs = append(programs, p)
			}
		default:
			if t := changeJobs[j.Type]; t != "" {
				out = append(out, protocol.SelfServiceChange{At: *j.FinishedAt, Title: t, By: by})
			}
		}
	}
	diffs, from, err := a.softwareDiffs(ctx, id, since, func(owner string) bool {
		return owner == "" || strings.EqualFold(owner, cmp.Or(u.SID, u.Account)) // o SID, no Windows; o nome, no Mac
	})
	if err != nil {
		return nil, from, err
	}
	switch {
	case from.IsZero():
		from = a.now()
	case !from.After(since):
		from = time.Time{}
	}
	for _, d := range diffs {
		for _, x := range []struct {
			one, many string
			removed   bool
			l         []string
		}{{"instalado", "Programas instalados", false, d.Added}, {"atualizado", "Programas atualizados", false, d.Changed}, {"removido", "Programas removidos", true, d.Removed}} {
			var rest []string // o que não saiu de uma tarefa do patchd
			for _, item := range x.l {
				i := slices.IndexFunc(programs, func(p *changeProgram) bool { return !p.told && p.owns(d.names[item], d.At, x.removed) })
				if i < 0 {
					rest = append(rest, item)
					continue
				}
				programs[i].told = true
				out = append(out, protocol.SelfServiceChange{At: programs[i].at, Title: item + " " + x.one, By: programs[i].by})
			}
			switch len(rest) {
			case 0:
			case 1:
				out = append(out, protocol.SelfServiceChange{At: d.At, Title: rest[0] + " " + x.one})
			default:
				out = append(out, protocol.SelfServiceChange{At: d.At, Title: x.many, Detail: clipNames(rest)})
			}
		}
		if d.OSFrom != "" {
			out = append(out, protocol.SelfServiceChange{At: d.At, Title: "Sistema atualizado", Detail: d.OSFrom + " → " + d.OSTo})
		} else if d.Parts != nil && len(d.Parts.Changed) > 0 && !slices.ContainsFunc(updates, func(done time.Time) bool { return showsUp(done, d.At) }) {
			// No Linux, a distribuição também se atualiza sozinha. Quais pacotes, é assunto da equipe.
			out = append(out, protocol.SelfServiceChange{At: d.At, Title: changeJobs[jobs.TypeUpdate]})
		}
	}
	for _, p := range programs { // o inventário ainda não mostrou, ou é a mesma versão de novo
		if !p.told {
			verb := " instalado"
			if p.removed {
				verb = " removido"
			}
			out = append(out, protocol.SelfServiceChange{At: p.at, Title: strings.TrimSpace(p.name+" "+p.version) + verb, By: p.by})
		}
	}
	slices.SortStableFunc(out, func(x, y protocol.SelfServiceChange) int {
		return cmp.Or(y.At.Compare(x.At), strings.Compare(x.Title, y.Title))
	})
	if n := len(out); n > 0 && !from.IsZero() && out[n-1].At.Before(from) {
		from = out[n-1].At
	}
	return out, from, nil
}

// jobProgram: o programa da tarefa, com o nome que a loja usa; nil: não dá para saber.
func jobProgram(j store.JobRow, rules map[string][]thirdparty.App) *changeProgram {
	var payload jobs.Job
	if json.Unmarshal([]byte(j.Payload), &payload) != nil {
		return nil
	}
	if j.Type == jobs.TypeUninstall {
		p, err := jobs.ParseUninstallParams(payload.Params)
		if err != nil {
			return nil
		}
		out := &changeProgram{name: p.Name, version: p.Version, removed: true}
		if store, _ := storeOf(p.Key); store != "" {
			out.source = p.Key
		}
		return out
	}
	if j.Type == jobs.TypeInstall {
		p, err := jobs.ParseInstallParams(payload.Params)
		if err != nil {
			return nil
		}
		return &changeProgram{name: p.Name, linux: &p.LinuxPackages}
	}
	p, err := jobs.ParseThirdPartyParams(payload.Params)
	if err != nil {
		return nil
	}
	out := &changeProgram{name: p.App, version: p.Version, rules: rules[p.App]}
	if len(out.rules) > 0 {
		out.name = cmp.Or(out.rules[0].Name, p.App)
	}
	return out
}

// selfServiceChanges: POST /api/v1/agent/selfservice/changes.
func (a *api) selfServiceChanges(w http.ResponseWriter, r *http.Request, id string) {
	var u protocol.SelfServiceUser
	if !decodeJSON(w, r, &u) {
		return
	}
	if err := u.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_user", err.Error())
		return
	}
	if a.myComputerMode() == "" {
		writeError(w, http.StatusNotFound, "off", "a aba Meu computador está desligada")
		return
	}
	l, from, err := a.myChanges(r.Context(), id, u)
	if err != nil {
		a.internalError(w, r, "ler o que mudou no computador", err)
		return
	}
	out := protocol.SelfServiceChanges{Changes: l[:min(len(l), protocol.MaxChanges)], More: max(len(l)-protocol.MaxChanges, 0)}
	if out.Changes == nil {
		out.Changes = []protocol.SelfServiceChange{}
	}
	if !from.IsZero() {
		out.Since = &from
	}
	writeJSON(w, http.StatusOK, out)
}
