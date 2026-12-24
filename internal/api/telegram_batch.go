package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// Aprovação em lote pelo robô, como a do painel (patchbatch.go): só uma lista fechada. O
// botão guarda os itens daquele /pendencias; a confirmação mostra a lista; o código do
// autenticador vale para o lote inteiro. Na hora de aprovar, cada item é conferido de novo:
// o que não está mais pendente fica de fora, o que outra pessoa aprovou é mantido.

const (
	tgPatchBatch = "lote-correcoes" // Items: as correções (item, versão)
	tgTPBatch    = "lote-terceiros" // Items: os programas (app, versão)
	// tgBatchShown: quantas linhas do lote a confirmação mostra (o resto, em número).
	tgBatchShown = 40
)

// tgBatchButton: o botão do lote, acima dos botões de um item.
func tgBatchButton(label, tok string) []telegram.Button {
	return []telegram.Button{{Text: telegram.ClipTo(label, 60), Data: "a:" + tok}}
}

// tgPatchBatchButtons: "todas as correções" e, quando é um pedaço menor, "só as graves"
// (exploradas, críticas e altas). Até maxApproveBatch, como no painel.
func (a *api) tgPatchBatchButtons(st *tgState, now, exp time.Time, patches []patchItem) telegram.Keyboard {
	if len(patches) < 2 {
		return nil
	}
	put := func(list []patchItem, title string) []telegram.Button {
		if len(list) > maxApproveBatch {
			list = list[:maxApproveBatch]
		}
		b := tgAction{Kind: tgPatchBatch, Expires: exp}
		var lines []string
		exploited := 0
		for _, p := range list {
			b.Items = append(b.Items, [2]string{p.ID, p.FixedIn})
			if p.Exploited {
				exploited++
			}
			if len(lines) < tgBatchShown {
				lines = append(lines, "• "+strings.TrimPrefix(tgPatchLabel(p), "Correção do sistema: "))
			}
		}
		head := fmt.Sprintf("Lote: %d correção(ões) do sistema", len(list))
		if exploited > 0 {
			head += fmt.Sprintf(", %d EXPLORADA(S)", exploited)
		}
		b.Label = head + "\n" + strings.Join(lines, "\n")
		if len(list) > tgBatchShown {
			b.Label += fmt.Sprintf("\n… e mais %d (a lista completa está no painel, Atualizações).", len(list)-tgBatchShown)
		}
		return tgBatchButton(fmt.Sprintf("%s (%d)", title, len(list)), st.put(b, now))
	}
	kb := telegram.Keyboard{put(patches, "Aprovar todas as correções")}
	var grave []patchItem
	for _, p := range patches {
		if p.Exploited || severityRank(p.Severity) >= 3 {
			grave = append(grave, p)
		}
	}
	if len(grave) >= 2 && len(grave) < len(patches) {
		kb = append(kb, put(grave, "Aprovar só as graves"))
	}
	return kb
}

// tgTPBatchButton: "todas as de terceiros".
func (a *api) tgTPBatchButton(st *tgState, now, exp time.Time, tps []tgThirdPartyWait) telegram.Keyboard {
	if len(tps) < 2 {
		return nil
	}
	if len(tps) > maxApproveBatch {
		tps = tps[:maxApproveBatch]
	}
	b := tgAction{Kind: tgTPBatch, Expires: exp}
	var lines []string
	for _, t := range tps {
		b.Items = append(b.Items, [2]string{t.App, t.Version})
		if len(lines) < tgBatchShown {
			lines = append(lines, "• "+t.Name+" "+t.Version)
		}
	}
	b.Label = fmt.Sprintf("Lote: %d atualização(ões) de terceiros\n%s", len(tps), strings.Join(lines, "\n"))
	if len(tps) > tgBatchShown {
		b.Label += fmt.Sprintf("\n… e mais %d (a lista completa está no painel).", len(tps)-tgBatchShown)
	}
	return telegram.Keyboard{tgBatchButton(fmt.Sprintf("Aprovar todas de terceiros (%d)", len(tps)), st.put(b, now))}
}

// tgPatchBatchExecute aprova o lote de correções: só o que ainda está pendente, como o
// painel; o que outra pessoa aprovou antes fica com a aprovação dela.
func (a *api) tgPatchBatchExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	if a.compliance == nil {
		return "Sem a avaliação do parque neste servidor: nada foi aprovado."
	}
	items, err := a.fleetItems(ctx)
	if err != nil {
		a.logger.Error("Telegram: listar os itens pendentes", "error", err)
		return "Erro ao conferir o lote; nada foi aprovado. Tente no painel."
	}
	pending := map[string]patchItem{}
	for _, p := range items {
		pending[store.ApprovalKey(p.ID, p.FixedIn)] = p
	}
	var list []store.PatchApproval
	skipped, already, deliver := 0, 0, a.deliverNow(nil)
	for _, it := range act.Items {
		p, ok := pending[store.ApprovalKey(it[0], it[1])]
		switch {
		case !ok:
			skipped++ // não está mais pendente em máquina nenhuma
		case p.Approval != nil:
			already++
		default:
			list = append(list, store.PatchApproval{Item: p.ID, FixedIn: p.FixedIn, ApprovedBy: l.Username, Note: tgViaTelegram, DeliverSince: deliver})
		}
	}
	created, err := a.store.ApprovePatches(ctx, list)
	if err != nil {
		a.logger.Error("Telegram: aprovar o lote", "error", err)
		return "Erro ao aprovar o lote; nada mudou. Tente no painel."
	}
	a.delivery.Reset()
	already += len(list) - len(created)
	a.logger.Info("lote de aprovação", "aprovados", len(created), "ja_aprovados", already, "fora", skipped, "username", l.Username, "via", "telegram")
	a.auditTelegram(ctx, l.Username, l.Source, "patch.aprovar_lote", "",
		fmt.Sprintf("%d aprovado(s), %d já aprovado(s), %d fora · %s%s", len(created), already, skipped, tgViaTelegram, deliverMark(deliver)))
	return tgBatchResult(l.Username, len(created), already, skipped) + a.tgGoes(len(created))
}

// tgTPBatchExecute aprova o lote de terceiros, um a um, pelas conferências do painel.
func (a *api) tgTPBatchExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	ok, already, skipped, deliver := 0, 0, 0, a.deliverNow(nil)
	for _, it := range act.Items {
		app, ver := it[0], it[1]
		if !a.canApproveTP(app) {
			skipped++
			continue
		}
		problem, err := a.approveTPVersion(ctx, app, ver, l.Username, tgViaTelegram, deliver)
		switch {
		case err != nil:
			a.logger.Error("Telegram: aprovar o instalador do lote", "error", err, "app", app)
			return fmt.Sprintf("Erro no meio do lote: %d aprovada(s) até aqui; o resto ficou como estava. Tente no painel.", ok)
		case problem == "nao-guardado", problem == "mudou":
			skipped++
		case problem == "ja-aprovado":
			already++
		default:
			ok++
			a.logger.Info("instalador de terceiros aprovado", "app", app, "version", ver, "username", l.Username, "via", "telegram", "lote", true)
			a.auditTelegram(ctx, l.Username, l.Source, "terceiros.aprovar", app, ver+" · lote · "+tgViaTelegram+deliverMark(deliver))
		}
	}
	return tgBatchResult(l.Username, ok, already, skipped) + a.tgGoes(ok)
}

func tgBatchResult(user string, ok, already, skipped int) string {
	s := fmt.Sprintf("Lote aprovado por %s: %d aprovada(s)", user, ok)
	if already > 0 {
		s += fmt.Sprintf(", %d já estava(m) aprovada(s) (a aprovação original foi mantida)", already)
	}
	if skipped > 0 {
		s += fmt.Sprintf(", %d fora (não está(ão) mais pendente(s) ou sem instalador)", skipped)
	}
	return s + "."
}
