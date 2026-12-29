package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/patrimonio"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
)

// A autorização para formatar (docs/provisionamento.md): as conferências que o patchd faz antes, quem pode dar, e até quando ela vale. Formatar não tem
// volta: o que só o patchd sabe do computador (alguém trabalhando nele agora, um caso de roubo aberto, a série que é de outro) aparece aqui.

// ProvisionSupportKey: o atendimento (N1) também autoriza a formatação ("1") ou só o administrador ("0").
const ProvisionSupportKey = "PATCHD_PROVISION_N1"

// freshSheet: por quanto tempo vale a leitura da folha "Antes de formatar".
const freshSheet = 7 * 24 * time.Hour

func (a *api) mayAuthorizeFormat(role string) bool {
	return role == panel.RoleAdmin || role == panel.RoleSupport && a.params != nil && a.params.Value(ProvisionSupportKey) == "1"
}

// Os níveis de uma conferência.
const (
	checkOK    = "ok"
	checkWarn  = "atencao" // pede que a pessoa diga que leu
	checkBlock = "grave"   // não deixa autorizar
)

type provisionCheck struct {
	Level, Label, Text string
	Href, Link         string
	Disks              []provision.Disk // só a do disco: vai com a autorização
}

// provisionChecks: o que se sabe do computador antes de alguém apagar o disco dele.
func (a *api) provisionChecks(ctx context.Context, o provision.Order) (out []provisionCheck, err error) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, err
	}
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		return nil, err
	}
	before, err := a.triedSoFar(ctx, all)
	if err != nil {
		return nil, err
	}
	return a.checksWith(ctx, o, all, images, before)
}

// checksWith: as conferências, com o parque, as imagens e os resultados até aqui já lidos.
func (a *api) checksWith(ctx context.Context, o provision.Order, all []equip, images []provision.Image, before map[tried]provision.Tally) (out []provisionCheck, err error) {
	add := func(level, label, text string) {
		out = append(out, provisionCheck{Level: level, Label: label, Text: text})
	}
	for _, i := range images {
		if i.ID == o.ImageID && !i.Active {
			add(checkWarn, "Imagem", "“"+i.Name+"” saiu de uso depois que a ficha foi feita.")
		}
		switch {
		case i.ID != o.ImageID || i.Proven > 0:
		case i.Trying > 0:
			add(checkOK, "Imagem experimental", fmt.Sprintf("Nenhum computador foi entregue ainda com a revisão %d desta imagem, e já há %d em andamento com ela. Termine um antes: um erro na imagem se repete em todos.", i.Revision, i.Trying))
		default:
			add(checkOK, "Imagem experimental", fmt.Sprintf("Este é o primeiro computador com a revisão %d desta imagem. Vá até a entrega com ele antes de fazer os outros.", i.Revision))
		}
	}
	// Quem é este computador, pelo que o parque diz hoje.
	var bySerial, byTombo []equip
	var e *equip
	const mismatch = "Tombo e série não batem"
	for i := range all {
		if s, ok := identity.NormalizeSerial(all[i].Serial); ok && o.Serial != "" && s == o.Serial {
			bySerial = append(bySerial, all[i])
		}
		if o.Tombo != "" && slices.Contains(patrimonio.Tombos(all[i].Name), o.Tombo) {
			byTombo = append(byTombo, all[i])
		}
		if all[i].ID == o.MachineID {
			e = &all[i]
		}
	}
	if len(bySerial) > 1 {
		add(checkWarn, "Número de série", fmt.Sprintf("%d computadores do parque têm esta mesma série (%s). Confira a etiqueta do equipamento.", len(bySerial), equipNames(bySerial)))
	}
	if len(bySerial) == 1 && o.Tombo != "" {
		if t := patrimonio.Tombos(bySerial[0].Name); len(t) > 0 && !slices.Contains(t, o.Tombo) {
			add(checkWarn, mismatch, fmt.Sprintf("Esta série é a do %s, e a ficha diz tombo %s. Um dos dois está errado, ou a plaqueta foi trocada.", equipNames(bySerial), o.Tombo))
		}
	}
	if len(byTombo) == 1 && o.Serial != "" {
		if s, ok := identity.NormalizeSerial(byTombo[0].Serial); ok && s != o.Serial {
			add(checkWarn, mismatch, fmt.Sprintf("O computador deste tombo no parque é o %s, de série %s.", equipNames(byTombo), s))
		}
	}
	// O registro da ficha e a série dela são de equipamentos diferentes: o pen drive apaga o da série, e as conferências olham o do registro.
	if e != nil && o.Serial != "" && !slices.ContainsFunc(out, func(c provisionCheck) bool { return c.Label == mismatch }) {
		if s, ok := identity.NormalizeSerial(e.Serial); ok && s != o.Serial {
			add(checkWarn, "Número de série", fmt.Sprintf("No parque, o %s tem a série %s, e a ficha diz %s: é o computador desta outra série que vai ser apagado.", equipNames([]equip{*e}), s, o.Serial))
		} else if len(bySerial) == 1 && bySerial[0].ID != e.ID {
			add(checkWarn, "Número de série", fmt.Sprintf("A ficha é do %s, mas a série dela é a do %s: é ele que vai ser apagado.", equipNames([]equip{*e}), equipNames(bySerial)))
		}
	}
	if e == nil && len(bySerial) == 1 {
		e = &bySerial[0]
	}
	if e == nil && len(byTombo) == 1 {
		e = &byTombo[0]
	}
	// O nome novo já é de outro computador que está no parque.
	for _, x := range all {
		if (e == nil || x.ID != e.ID) && strings.EqualFold(firstLabel(x.Name), o.Hostname) {
			add(checkWarn, "Nome na rede", fmt.Sprintf("Já há um %s no parque (último contato %s). Dois computadores com o mesmo nome brigam no domínio.", x.Name, a.stamp(x.LastSeen)))
			break
		}
	}
	if e == nil {
		add(checkOK, "Computador", "Não está no parque: nada do que ele tem é conhecido pelo patchd.")
		return out, nil
	}
	if n := slices.IndexFunc(images, func(i provision.Image) bool { return i.ID == o.ImageID }); n >= 0 {
		model := texto.Model(e.Manufacturer, e.Model)
		if level, text := checkModel(images[n], model, before[tried{o.ImageID, model}]); text != "" {
			out = append(out, provisionCheck{Level: level, Label: "Imagem neste modelo", Text: text, Href: resultsHref, Link: "Ver os resultados"})
		}
	}
	miss, err := a.machineMissing(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	if miss != nil {
		out = append(out, provisionCheck{Level: checkBlock, Label: "Caso aberto", Text: "Este computador está marcado como " + strings.ToLower(missingLabel(miss.Kind)) + ". Formatar apaga o que ajudaria a esclarecer: encerre o caso antes.",
			Href: fmt.Sprintf("%s/%d", missingHref, miss.ID), Link: "Ver o caso"})
	}
	host, known, err := a.store.HostState(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	if l := knownDisks(host.State); len(l) > 0 {
		out = append(out, provisionCheck{Level: checkOK, Label: "Disco", Text: "O patchd conhece nele: " + diskNames(l) + ". Para apagar sem perguntar, o pen drive confere se é este, e para se for outro.", Disks: l})
	}
	if delivery.Server(protocol.ComplianceDetail{OS: e.OS}, host, known) {
		text := "É um servidor (" + e.OS + "): o que ele oferece aos outros vai parar."
		if !strings.Contains(e.OS, "Server") {
			text = "Pode ser um servidor (" + e.OS + ", sem área de trabalho conhecida): confira o que ele serve."
		}
		add(checkWarn, "Servidor", text)
	}
	if e.Online {
		var who []string
		for _, u := range e.Users {
			if u.Active {
				who = append(who, personText(u))
			}
		}
		if len(who) > 0 {
			add(checkWarn, "Em uso agora", "Com a sessão aberta: "+texto.Clip(strings.Join(who, ", "), 200)+". Fale com a pessoa antes.")
		}
	}
	sheet := provisionCheck{Level: checkWarn, Label: "Antes de formatar", Href: formatPath(e.ID), Link: "Abrir a folha"}
	q, j, asked, err := a.store.LastAnswer(ctx, e.ID, jobs.SensorOnlyHere)
	if err != nil {
		return nil, err
	}
	value := ""
	if asked && j.State == jobs.StateDone {
		value, _, _ = answerOf(j)
	}
	switch {
	case value != jobs.HereSome && value != jobs.HereNone:
		sheet.Text = "Ninguém leu o que só existe neste computador. Sem isso, não se sabe o que vai se perder."
	case a.now().Sub(q.CreatedAt) > freshSheet:
		sheet.Text = "A leitura do que só existe nele é de " + a.stamp(q.CreatedAt) + ": pode já haver arquivos novos."
	case value == jobs.HereSome:
		sheet.Text = "Há arquivos que só existem neste computador (lido em " + a.stamp(q.CreatedAt) + "). Confira se já foram guardados."
	default:
		sheet.Level, sheet.Text = checkOK, "Nada que só exista nele, na leitura de "+a.stamp(q.CreatedAt)+"."
	}
	out = append(out, sheet)
	b, err := a.store.ProvisionPlaybook(ctx)
	if err != nil {
		return nil, err
	}
	if left := o.Missing(provision.StepsFor(b.Before, o.ImageOS)); len(left) > 0 {
		add(checkWarn, "Roteiro da casa", "Falta marcar na ficha: "+texto.Clip(strings.Join(left, "; "), 400)+".")
	}
	if !e.Online && !e.LastSeen.IsZero() {
		add(checkOK, "Último contato", "O que se sabe dele é de "+a.stamp(e.LastSeen)+".")
	}
	// Os avisos antes, os que impedem antes ainda.
	rank := map[string]int{checkBlock: 0, checkWarn: 1, checkOK: 2}
	slices.SortStableFunc(out, func(x, y provisionCheck) int { return rank[x.Level] - rank[y.Level] })
	return out, nil
}

// knownDisks: os discos internos do computador, no último estado que o agente mandou. O tamanho é o do maior volume de cada um.
func knownDisks(s *protocol.MachineState) (out []provision.Disk) {
	if s == nil {
		return nil
	}
	for _, d := range s.Disks {
		if d.Bus == "USB" || d.Bus == "SD" || d.Bus == "iSCSI" || d.TotalBytes == 0 {
			continue
		}
		if d.Bus == "RAID" || d.Bus == "Storage Spaces" {
			d.Model = "" // o nome é o do conjunto, e não o do disco que o instalador vai ver
		}
		i := slices.IndexFunc(out, func(x provision.Disk) bool { return x.Model == d.Model })
		if i < 0 {
			i, out = len(out), append(out, provision.Disk{Model: d.Model})
		}
		out[i].Bytes = max(out[i].Bytes, d.TotalBytes)
	}
	return out
}

func diskNames(l []provision.Disk) string {
	var out []string
	for _, d := range l {
		out = append(out, cmp.Or(d.Model, "um disco")+fmt.Sprintf(" (ao menos %d GB)", d.Bytes/1e9))
	}
	return strings.Join(out, "; ")
}

func firstLabel(name string) string {
	n, _, _ := strings.Cut(name, ".")
	return n
}

func equipNames(l []equip) string {
	var out []string
	for _, e := range l[:min(len(l), 5)] {
		n := e.Name
		if n == "" {
			n = short(e.ID)
		}
		out = append(out, n)
	}
	if len(l) > 5 {
		out = append(out, "…")
	}
	return strings.Join(out, ", ")
}

// checkSummary: os avisos em uma linha, para a história e a auditoria: o que a pessoa leu antes de autorizar.
func checkSummary(l []provisionCheck) string {
	var out []string
	for _, c := range l {
		if c.Level != checkOK {
			out = append(out, c.Label)
		}
	}
	if len(out) == 0 {
		return "sem avisos"
	}
	return "ciente de: " + strings.ToLower(strings.Join(out, "; "))
}

// confirmText: o que se escreve para autorizar. É o que está colado no equipamento, e não o que a tela já mostra em destaque.
func confirmText(o provision.Order) (value, label string) {
	if o.Tombo != "" {
		return o.Tombo, "tombo"
	}
	return o.Serial, "número de série"
}

func confirms(o provision.Order, typed string) bool {
	want, _ := confirmText(o)
	if o.Tombo != "" {
		return patrimonio.Normalize(typed) == want
	}
	s, ok := identity.NormalizeSerial(typed)
	return ok && s == want
}

// authorizeFormat confere e autoriza. refusal: por que não.
func (a *api) authorizeFormat(ctx context.Context, o provision.Order, seen time.Time, days int, aware bool, by string) (expires time.Time, detail, refusal string, err error) {
	return a.authorizeWith(ctx, o, seen, days, aware, by, a.provisionChecks)
}

// authorizeWith é o authorizeFormat com as conferências de quem chama: em lote, o parque é lido uma vez só.
func (a *api) authorizeWith(ctx context.Context, o provision.Order, seen time.Time, days int, aware bool, by string, check func(context.Context, provision.Order) ([]provisionCheck, error)) (expires time.Time, detail, refusal string, err error) {
	now := a.now().UTC().Truncate(time.Microsecond)
	switch {
	case !o.Editable(now):
		return expires, "", "a ficha não está esperando autorização", nil
	case !slices.Contains(provision.Terms, days):
		return expires, "", "escolha o prazo da lista", nil
	}
	checks, err := check(ctx, o)
	if err != nil {
		return expires, "", "", err
	}
	for _, c := range checks {
		if c.Level == checkBlock {
			return expires, "", strings.TrimRight(c.Text, "."), nil
		}
		if c.Level == checkWarn && !aware {
			return expires, "", "leia os avisos e marque que está ciente", nil
		}
	}
	expires = now.Add(time.Duration(days) * 24 * time.Hour)
	detail = fmt.Sprintf("até %s · revisão %d da imagem · %s", a.stamp(expires), o.ImageLatest, checkSummary(checks)) // a versão é a que a pessoa leu: se ela mudar, a ficha muda junto
	var disks []provision.Disk
	for _, c := range checks {
		disks = append(disks, c.Disks...)
	}
	ok, err := a.store.AuthorizeProvisionOrder(ctx, o.ID, seen, by, detail, disks, now, expires)
	a.provisionStale()
	if err == nil && !ok {
		refusal = "a ficha mudou enquanto você lia; confira de novo"
	}
	return expires, detail, refusal, err
}

// provisionAuthorizeAction: POST /painel/provisionamento/{id}/autorizar (confirma, prazo, ciente, versao).
func (a *api) provisionAuthorizeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok {
		return
	}
	if !a.mayAuthorizeFormat(s.Role) {
		a.forbidden(w, r, s, "autorizar a formatação")
		return
	}
	if !parseProvisionForm(w, r) {
		return
	}
	refuse := func(why string) {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {why}}.Encode()+"#autorizar", http.StatusSeeOther)
	}
	if !confirms(o, r.PostFormValue("confirma")) {
		_, label := confirmText(o)
		refuse("o " + label + " escrito não é o desta ficha")
		return
	}
	days, _ := strconv.Atoi(r.PostFormValue("prazo"))
	version, _ := strconv.ParseInt(r.PostFormValue("versao"), 10, 64)
	_, detail, refusal, err := a.authorizeFormat(r.Context(), o, time.UnixMicro(version), days, r.PostFormValue("ciente") == "sim", s.Username)
	if err != nil {
		a.internalError(w, r, "autorizar a formatação", err)
		return
	}
	if refusal != "" {
		refuse(refusal)
		return
	}
	a.logger.Warn("formatação autorizada", "ficha", o.ID, "machine_id", o.MachineID, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "provisionamento.autorizar", o.MachineID, texto.Clip(provisionAudit(o)+" · "+detail, 900))
	http.Redirect(w, r, provisionPath(o.ID)+"?feito=autorizada", http.StatusSeeOther)
}

// provisionRevokeAction: POST /painel/provisionamento/{id}/desautorizar (nota).
func (a *api) provisionRevokeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	note, refusal := missingText(r.PostFormValue("nota"), minCloseNote)
	if refusal != "" {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	done, err := a.store.RevokeProvisionOrder(r.Context(), o.ID, s.Username, note, a.now())
	a.provisionStale()
	if err != nil {
		a.internalError(w, r, "desfazer a autorização", err)
		return
	}
	if !done {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {errNotAuthorized.Error()}}.Encode(), http.StatusSeeOther)
		return
	}
	a.dropMedia(r.Context(), o.ID)
	a.audit(r, s, "provisionamento.desautorizar", o.MachineID, texto.Clip(fmt.Sprintf("ficha %d · %s · %s", o.ID, o.Hostname, strings.Join(strings.Fields(note), " ")), 600))
	http.Redirect(w, r, provisionPath(o.ID)+"?feito=desautorizada", http.StatusSeeOther)
}

var errNotAuthorized = errors.New("a ficha não está mais autorizada, ou a instalação já começou")
