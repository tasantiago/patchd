package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// Aprovação em lote (Aula 13.4). Duas etapas, como em qualquer ação que mexe em muitos
// itens de uma vez:
//
//  1. Conferir: a lista marcada (ou o filtro inteiro) vira uma página que mostra
//     exatamente o que será aprovado. Nada é gravado.
//  2. Aprovar: o servidor confere de novo cada item (ainda pendente? já aprovado por
//     outra pessoa?) e grava o lote numa transação só.
//
// "Aprovar todos do filtro" vira uma lista fechada na conferência: o que se aprova é o
// que se viu, mesmo que uma nova avaliação traga itens novos entre um clique e outro.

const (
	// maxApproveBatch: itens marcados à mão por lote (o máximo de uma página). "Todos do
	// filtro" não tem limite: a conferência leva a impressão digital da lista (batchDigest),
	// não a lista inteira.
	maxApproveBatch = 200
	maxBatchBytes   = 256 << 10 // 200 itens marcados com nomes longos cabem com folga
	batchShown      = 200       // linhas que a conferência mostra; o resto vai no resumo
)

// batchDigest: a impressão digital de uma lista fechada de aprovações (a ordem não importa).
// A conferência do "todos do filtro" a leva no formulário; no clique, o servidor refaz o filtro
// e só aprova se a lista der a mesma impressão: o que se aprova é o que se viu, sem mandar
// 10.000 campos de volta.
func batchDigest(keys []string) string {
	keys = slices.Clone(keys)
	slices.Sort(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func itemKeys(list []patchItem) []string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		out = append(out, store.ApprovalKey(p.ID, p.FixedIn))
	}
	return out
}

// batchSel é o valor de um item no formulário: id e correção juntos, como numa URL.
func batchSel(id, fixed string) string { return url.Values{"id": {id}, "fix": {fixed}}.Encode() }

// parseBatchSel desfaz batchSel; ok=false para valores fora do formato.
func parseBatchSel(v string) (id, fixed string, ok bool) {
	q, err := url.ParseQuery(v)
	if err != nil || len(q["id"]) != 1 || len(q["fix"]) != 1 {
		return "", "", false
	}
	id, fixed = q.Get("id"), q.Get("fix")
	return id, fixed, id != "" && len(id) <= maxApproveLen && len(fixed) <= maxApproveLen
}

type batchRow struct {
	ID, FixedIn, Kind, Severity, Sel string
	Exploited                        bool
	Machines                         int
}

type batchView struct {
	pageBase
	Rows            []batchRow
	Exploited       int
	Total           int    // itens (ou correções) do lote
	More            int    // além das linhas mostradas
	Digest          string // "todos do filtro": a impressão digital da lista conferida
	Max, MaxNote    int
	Note            string
	Status, Q, Back string
	Skipped         int // marcados que não estão mais aguardando
	// Por correção: as linhas são correções, e o lote aprova todos os itens aguardando delas.
	FixMode  bool
	FixItems int
	Hidden   []optView // o resto do filtro (ver, sistema, severidade, por): Value é o nome, Label o valor
	Deliver  *deliverChoice
}

// approveBatchAction é a ação das duas etapas: sem confirmar=1, mostra a conferência;
// com confirmar=1, aprova.
func (a *api) approveBatchAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBatchBytes)
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/painel/patch?erro=lote-grande", http.StatusSeeOther)
		return
	}
	pq := parsePatchQuery(r.PostForm) // o filtro de onde o lote saiu, para voltar a ele
	back := pq.href()
	if a.compliance == nil {
		redirectPatch(w, r, back)
		return
	}
	sels := r.PostForm["sel"]
	byFilter := r.PostFormValue("filtro") == "1"
	if !byFilter && len(sels) > maxApproveBatch {
		redirectPatch(w, r, withParams(back, "erro", "lote-grande"))
		return
	}
	items, err := a.fleetItems(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "listar os itens pendentes", err)
		return
	}
	if pq.View == "correcao" {
		a.approveFixBatch(w, r, s, items, pq, sels, byFilter)
		return
	}

	// Os escolhidos, na ordem da lista (exploradas e severidade primeiro).
	var chosen []patchItem
	skipped := 0
	if byFilter {
		for _, p := range filterPatch(items, pq) {
			if p.Approval == nil {
				chosen = append(chosen, p)
			}
		}
	} else {
		want := map[string]bool{}
		for _, v := range sels {
			id, fixed, ok := parseBatchSel(v)
			if ok {
				want[store.ApprovalKey(id, fixed)] = true
			}
		}
		for _, p := range items {
			k := store.ApprovalKey(p.ID, p.FixedIn)
			if !want[k] {
				continue
			}
			delete(want, k)
			if p.Approval != nil {
				skipped++ // aprovado por outra pessoa depois que a lista foi aberta
				continue
			}
			chosen = append(chosen, p)
		}
		skipped += len(want) // não estão mais pendentes em máquina nenhuma
	}

	// Só se aprova uma lista fechada, que passou pela conferência: as marcadas (sel) vêm
	// uma a uma; o filtro, pela impressão digital da lista que a conferência mostrou.
	confirm := r.PostFormValue("confirmar") == "1"
	digest := ""
	if byFilter {
		digest = batchDigest(itemKeys(chosen))
		if confirm && r.PostFormValue("resumo") != digest {
			msg := ""
			if r.PostFormValue("resumo") != "" {
				msg = "A lista do filtro mudou desde a conferência (chegou avaliação nova, ou alguém aprovou parte dela). Confira de novo."
			}
			a.batchConfirm(w, r, s, chosen, skipped, pq, r.PostFormValue("nota"), msg, digest)
			return
		}
	}
	if !confirm {
		a.batchConfirm(w, r, s, chosen, skipped, pq, "", "", digest)
		return
	}

	note := strings.TrimSpace(r.PostFormValue("nota"))
	if utf8.RuneCountInString(note) > maxNoteLen {
		a.batchConfirm(w, r, s, chosen, skipped, pq, note, fmt.Sprintf("A observação tem no máximo %d caracteres.", maxNoteLen), digest)
		return
	}
	if len(chosen) == 0 {
		redirectPatch(w, r, withParams(back, "lote", "0", "fora", strconv.Itoa(skipped)))
		return
	}
	list, deliver := make([]store.PatchApproval, 0, len(chosen)), a.deliverNow(r)
	for _, p := range chosen {
		list = append(list, store.PatchApproval{Item: p.ID, FixedIn: p.FixedIn, ApprovedBy: s.Username, Note: note, DeliverSince: deliver})
	}
	created, err := a.store.ApprovePatches(r.Context(), list)
	if err != nil {
		a.internalError(w, r, "aprovar o lote", err)
		return
	}
	a.delivery.Reset()
	rid := RequestID(r.Context())
	if len(created) <= batchShown { // acima disso, o resumo basta: cada aprovação está no banco, com quem aprovou
		for _, ap := range created {
			a.logger.Info("patch aprovado", "item", ap.Item, "fixed_in", ap.FixedIn, "username", s.Username, "lote", true, "request_id", rid)
		}
	}
	already := len(list) - len(created)
	a.logger.Info("lote de aprovação", "aprovados", len(created), "ja_aprovados", already, "fora", skipped,
		"username", s.Username, "request_id", rid)
	a.audit(r, s, "patch.aprovar_lote", "", fmt.Sprintf("%d aprovado(s), %d já aprovado(s), %d fora%s", len(created), already, skipped, deliverMark(deliver)))
	redirectPatch(w, r, withParams(delivering(back, deliver), "lote", strconv.Itoa(len(created)), "ja", strconv.Itoa(already),
		"fora", strconv.Itoa(skipped)))
}

// batchConfirm mostra a conferência: o resumo do lote inteiro e as primeiras batchShown linhas.
// digest: "todos do filtro" (a confirmação leva o filtro e a impressão, não a lista).
func (a *api) batchConfirm(w http.ResponseWriter, r *http.Request, s panel.Session, chosen []patchItem, skipped int,
	pq patchQuery, note, errMsg, digest string) {
	if len(chosen) == 0 {
		redirectPatch(w, r, withParams(pq.href(), "erro", "lote-vazio"))
		return
	}
	v := batchView{pageBase: a.baseFor(r.Context(), s, "Aprovar em lote", "patch"), MaxNote: maxNoteLen,
		Note: note, Status: pq.Status, Q: pq.Q, Back: pq.href(), Skipped: skipped, Total: len(chosen), Digest: digest, Hidden: hiddenQuery(pq), Deliver: a.deliverChoice()}
	v.Error = errMsg
	for i, p := range chosen {
		if p.Exploited {
			v.Exploited++
		}
		if i >= batchShown {
			continue
		}
		v.Rows = append(v.Rows, batchRow{ID: p.ID, FixedIn: dash(p.FixedIn), Kind: dash(p.Kind), Severity: dash(p.Severity),
			Sel: batchSel(p.ID, p.FixedIn), Exploited: p.Exploited, Machines: len(p.Machines)})
	}
	v.More = len(chosen) - len(v.Rows)
	a.render(w, r, http.StatusOK, "patch-lote", v)
}

// redirectPatch volta para a lista do patch. O destino vem de patchQuery.href e withParams:
// sempre /painel/patch com a query montada por url.Values, nunca um endereço de fora. A
// conferência do prefixo é a defesa para quando alguém mudar isso (Aula 20.2, gosec G710).
func redirectPatch(w http.ResponseWriter, r *http.Request, target string) {
	if !strings.HasPrefix(target, "/painel/patch") || strings.HasPrefix(target, "//") {
		target = "/painel/patch"
	}
	http.Redirect(w, r, target, http.StatusSeeOther) // #nosec G710 -- destino local conferido acima
}

// withParams acrescenta parâmetros a um caminho que pode já ter query.
func withParams(path string, kv ...string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	q := u.Query()
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// batchFlash: a mensagem da lista depois de um lote (os números vêm da URL, conferidos).
func batchFlash(q url.Values) (flash, errMsg string) {
	switch q.Get("erro") {
	case "lote-vazio":
		return "", "Nenhum item aguardando aprovação foi marcado."
	case "lote-grande":
		return "", fmt.Sprintf("Marque no máximo %d itens por vez; para mais, use \"Conferir todos do filtro\".", maxApproveBatch)
	case "correcao":
		return "", "Correção ausente ou fora do formato."
	case "paradas":
		return "", "As entregas paradas mudaram desde que a página abriu. Confira a faixa de novo."
	case "correcao-grande":
		return "", fmt.Sprintf("A correção tem mais de %d itens aguardando: aprove em lotes.", maxFixItems)
	}
	if !q.Has("lote") {
		return "", ""
	}
	n := func(k string) int {
		v, err := strconv.Atoi(q.Get(k))
		if err != nil || v < 0 {
			return 0
		}
		return v
	}
	lote, ja, fora := n("lote"), n("ja"), n("fora")
	msg := fmt.Sprintf("%d %s em lote.", lote, plural(lote, "item aprovado", "itens aprovados"))
	if ja > 0 {
		msg += fmt.Sprintf(" %d já %s por outra pessoa; a aprovação original ficou.", ja, plural(ja, "estava aprovado", "estavam aprovados"))
	}
	if fora > 0 {
		msg += fmt.Sprintf(" %d %s de fora: não %s mais aguardando.", fora, plural(fora, "ficou", "ficaram"), plural(fora, "está", "estão"))
	}
	return msg, ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
