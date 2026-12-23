package api

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/wuerr"
)

// Atualizações do Windows pela Central de software: o usuário instala, quando quiser, o que
// a TI já aprovou: os KBs com CVE aprovada em Patch e pendentes na busca da própria máquina.
// Vêm da fonte da política (WSUS ou Windows Update), do cache do servidor se o parâmetro incluir
// a máquina, ou, com a fonte reserva ligada, direto da Microsoft quando o WSUS não oferece
// (selfServiceWinJob). O job nunca reinicia; o reinício continua sendo o da aba Reinício.

// SelfServiceWindowsKey liga e desliga a seção (Configuração › Parâmetros › Agentes).
const SelfServiceWindowsKey = "PATCHD_SELFSERVICE_WINDOWS"

// selfServiceWindowsOn: o parâmetro (sem o serviço de parâmetros, ligado).
func (a *api) selfServiceWindowsOn() bool {
	if a.params == nil {
		return true
	}
	return a.params.Value(SelfServiceWindowsKey) != "desligado"
}

// selfServiceWindows monta a seção Windows da Central e o job (nil: desligado, sem Windows,
// servidor, ou sem busca do Windows Update).
func (a *api) selfServiceWindows(ctx context.Context, id string) (*selfservice.WindowsPlan, error) {
	if !a.selfServiceWindowsOn() || a.compliance == nil {
		return nil, nil
	}
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found || inv.OS.ID != "windows" || strings.Contains(inv.OS.Name, "Server") || strings.HasPrefix(inv.OS.Edition, "Server") {
		return nil, err // em servidor, a atualização fica com a TI
	}
	rep, found, err := a.store.LatestScan(ctx, id)
	if err != nil || !found || !hasWUA(rep) {
		return nil, err
	}
	d, found, err := a.compliance.Detail(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	approvals, err := a.store.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	c := winPlan(d.Items, approvals, rep)
	at := rep.ScannedAt
	plan := &selfservice.WindowsPlan{State: protocol.SelfServiceWindowsState{Updates: []protocol.SelfServiceWinUpdate{}, Problem: c.Problem, ScanAt: &at}}
	cache, err := a.winCacheFor(ctx, id)
	if err != nil {
		return nil, err
	}
	params, kbs := a.selfServiceWinJob(c, rep, cache)
	exploited := map[string]bool{}
	for _, row := range c.Rows {
		exploited[row.KB] = row.Exploit > 0
		// Esperam a TI: as que alguma busca da máquina mostra pendentes e não vão no job — sem
		// CVE aprovada em Patch, ou aprovadas que nenhuma fonte disponível entrega (o WSUS não
		// oferece e a fonte reserva da Microsoft está desligada).
		if !slices.Contains(kbs, row.KB) && missingInScans(rep, row.KB) {
			plan.State.Waiting++
		}
	}
	if len(kbs) == 0 {
		if plan.State.Problem == "" {
			plan.State.Problem = winUnanswered(rep)
		}
		if plan.State.Problem == "" && plan.State.Waiting == 0 {
			plan.State.Others = winOthers(rep, c.Rows)
		}
		return plan, nil
	}
	plan.State.Problem = "" // a fonte da política falhou, mas a Microsoft (ou o cache) entrega
	plan.Params = params
	for _, kb := range kbs {
		u := protocol.SelfServiceWinUpdate{KB: kb, Exploited: exploited[kb]}
		for _, sc := range rep.Scans {
			if !strings.HasPrefix(sc.Source, "wua-") {
				continue
			}
			for _, m := range sc.Missing {
				if slices.Contains(m.KBs, kb) {
					if u.Title == "" {
						u.Title = m.Title
					}
					u.Restart = u.Restart || m.RestartRequired
				}
			}
		}
		plan.State.Updates = append(plan.State.Updates, u)
	}
	return plan, nil
}

// winUnanswered: por que não se sabe se falta algo ("": alguma busca respondeu, a da política ou a direta na
// Microsoft). O catálogo offline não basta: só traz as de segurança. Sem isto, a Central diria "em dia" quando a
// busca falha e nenhuma CVE está pendente.
func winUnanswered(rep protocol.PatchScanReport) string {
	if slices.ContainsFunc(rep.Scans, func(s protocol.ScanResult) bool { return s.Source == "wua-microsoft" && s.Missing != nil }) {
		return ""
	}
	if p := jobs.PolicySourceProblem(rep); p != "" {
		return wuerr.Annotate(p)
	}
	return ""
}

// winOthers conta o que as buscas mostram pendente e nenhuma CVE do catálogo explica (o .NET, a versão nova do
// Windows): quem cuida é a TI. As definições do antivírus, que entram sozinhas, e os drivers não contam.
func winOthers(rep protocol.PatchScanReport, rows []winKBRow) int {
	ids := map[string]bool{}
	for _, sc := range rep.Scans {
		if !strings.HasPrefix(sc.Source, "wua-") {
			continue
		}
		for _, m := range sc.Missing {
			if m.Type != "driver" && m.Classification != "definition" && m.Classification != "driver" &&
				!slices.ContainsFunc(rows, func(r winKBRow) bool { return slices.Contains(m.KBs, r.KB) }) {
				ids[cmp.Or(m.ID, m.Title)] = true
			}
		}
	}
	return len(ids)
}

// selfServiceWinJob escolhe o job da Central e os KBs dele, entre os aprovados em Patch que
// alguma busca da máquina mostra pendentes (nunca o que a TI não aprovou):
//   - pelo cache do servidor, se o parâmetro inclui a máquina (não depende do WSUS);
//   - pela fonte da política (WSUS), com o que ela oferece; com a reserva ligada e o agente que
//     sabe, o mesmo job refaz pela Microsoft se o WSUS não entregar na hora;
//   - pela Microsoft (a fonte reserva, em Parâmetros), quando a política não oferece nenhum
//     aprovado (o WSUS não aprovou, só o catálogo offline mostra) ou a busca nela falhou.
//
// O KB que nenhuma busca mostra pendente (já instalado, aguardando reinício, outro número)
// não vai: o botão voltaria sempre, sem nada para instalar.
func (a *api) selfServiceWinJob(c winUpdateCard, rep protocol.PatchScanReport, cache bool) (jobs.WinUpdateParams, []string) {
	var approved []string
	for _, row := range c.Rows {
		if row.Approved > 0 && missingInScans(rep, row.KB) {
			approved = append(approved, row.KB)
		}
	}
	if len(approved) == 0 {
		return jobs.WinUpdateParams{}, nil
	}
	if cache {
		p, skip := jobs.CacheWinUpdates(rep, firstKBs(approved))
		if skip != "" {
			return jobs.WinUpdateParams{}, nil
		}
		return capWinUpdates(p), kbsOfJob(p)
	}
	ms := a.microsoftAllowed() && rep.MicrosoftUpdate != nil && rep.MicrosoftUpdate.Available
	if c.Problem == "" && len(c.Installable) > 0 {
		kbs := firstKBs(c.Installable)
		p, _, _ := jobs.WinUpdatesForKBs(rep, kbs)
		p.Fallback = ms && rep.MicrosoftUpdate.InJob
		return capWinUpdates(p), kbs
	}
	if !ms {
		return jobs.WinUpdateParams{}, nil
	}
	p, skip := jobs.MicrosoftWinUpdates(rep, firstKBs(approved))
	if skip != "" {
		return jobs.WinUpdateParams{}, nil
	}
	return p, kbsOfJob(p)
}

// missingInScans: alguma busca do Windows Update da máquina (a da política, a do catálogo
// offline ou a direta na Microsoft) mostra o KB pendente.
func missingInScans(rep protocol.PatchScanReport, kb string) bool {
	for _, s := range rep.Scans {
		if !strings.HasPrefix(s.Source, "wua-") {
			continue
		}
		for _, m := range s.Missing {
			if slices.Contains(m.KBs, kb) {
				return true
			}
		}
	}
	return false
}

func firstKBs(kbs []string) []string {
	if len(kbs) > jobs.MaxWinUpdates {
		return kbs[:jobs.MaxWinUpdates]
	}
	return kbs
}

func capWinUpdates(p jobs.WinUpdateParams) jobs.WinUpdateParams {
	if len(p.Updates) > jobs.MaxWinUpdates {
		p.Updates = p.Updates[:jobs.MaxWinUpdates]
	}
	return p
}

// kbsOfJob: os KBs do job, na ordem, sem repetir.
func kbsOfJob(p jobs.WinUpdateParams) []string {
	var out []string
	for _, u := range p.Updates {
		if !slices.Contains(out, u.KB) {
			out = append(out, u.KB)
		}
	}
	return out
}
