package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// A volta do computador (docs/provisionamento.md): o agente se registra depois de formatado, com um registro novo, e o servidor reconhece de qual ficha
// ele é pela série ou pelo nome. Não importa com que ferramenta ele foi formatado. O que o computador declara só move a ficha: não dá acesso a nada.

// provisionFresh: por quanto tempo vale a lista das fichas que esperam um computador (o inventário a consulta sempre).
const provisionFresh = 30 * time.Second

type provisionCache struct {
	mu     sync.Mutex
	at     time.Time
	orders []provision.Order
}

// provisionStale faz a próxima consulta ler o banco: uma ficha mudou.
func (a *api) provisionStale() {
	a.provisioning.mu.Lock()
	a.provisioning.at = time.Time{}
	a.provisioning.mu.Unlock()
}

// awaited: as fichas que esperam o computador voltar, e as que ele já voltou e ainda não foi entregue: a instalação pode ser refeita com o mesmo pen drive.
func (a *api) awaited(ctx context.Context) ([]provision.Order, error) {
	c := &a.provisioning
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := a.now(); c.at.IsZero() || now.Sub(c.at) >= provisionFresh || now.Before(c.at) {
		l, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Open: true, Limit: 5000})
		if err != nil {
			return c.orders, err
		}
		c.orders = l
		c.at = now
	}
	return c.orders, nil
}

// noteArrival confere se o computador que falou é o de uma ficha. É um extra do registro e do inventário: a falha vai para o log, e eles seguem.
func (a *api) noteArrival(ctx context.Context, id, serial, hostname string) {
	orders, err := a.awaited(ctx)
	if err != nil {
		a.logger.Error("provisionamento: ler as fichas abertas", "machine_id", id, "error", err, "request_id", RequestID(ctx))
	}
	if len(orders) == 0 {
		return
	}
	// Quem entrou com o token do pen drive é o computador da ficha, tenha a série que tiver.
	byToken, err := a.store.ProvisionOrderByToken(ctx, id)
	if err != nil {
		a.logger.Error("provisionamento: ler o token do computador", "machine_id", id, "error", err, "request_id", RequestID(ctx))
	}
	i := slices.IndexFunc(orders, func(o provision.Order) bool { return o.ID == byToken && o.NewMachineID != id })
	if i < 0 {
		i = slices.IndexFunc(orders, func(o provision.Order) bool {
			return o.State != provision.Installed && o.MachineID != id && o.Recognizes(serial, hostname)
		})
	}
	if i < 0 {
		return
	}
	o := orders[i]
	fail := func(what string, err error) {
		a.logger.Error("provisionamento: "+what, "machine_id", id, "ficha", o.ID, "error", err, "request_id", RequestID(ctx))
	}
	// Só vale o registro feito depois da ficha: um computador que já estava no parque não foi formatado.
	since, err := a.store.EnrolledAt(ctx, []string{id, o.NewMachineID})
	if err != nil {
		fail("ler quando o computador se registrou", err)
		return
	}
	at, ok := since[id]
	if !ok || at.Before(o.CreatedAt) {
		return
	}
	// Refeita, a instalação é a mais nova das duas. Sem isto, o pen drive usado em dois computadores passaria a ficha de um para o outro a cada inventário.
	if last, ok := since[o.NewMachineID]; ok && !at.After(last) {
		return
	}
	// A mesma instalação que se registrou outra vez (perdeu a credencial, por exemplo) também não.
	links, err := a.store.IdentityLinks(ctx)
	if err != nil {
		fail("ler as identidades", err)
		return
	}
	for _, l := range links {
		if l.MachineID == id && l.Relation == identity.RelationReenrollment {
			return
		}
	}
	if ok, err := a.arrive(ctx, o, id, hostname, ""); err != nil {
		fail("guardar a chegada", err)
	} else if ok {
		a.logger.Info("provisionamento: o computador da ficha voltou", "machine_id", id, "ficha", o.ID, "request_id", RequestID(ctx))
	}
}

// arrive põe a ficha em "pronto para entregar". by vazio: o servidor reconheceu sozinho.
func (a *api) arrive(ctx context.Context, o provision.Order, id, hostname, by string) (bool, error) {
	detail := "com o nome " + cmp.Or(hostname, short(id))
	switch {
	case o.State == provision.Installed:
		detail += "; a instalação foi refeita, e a ficha segue com o registro novo"
	case o.State == provision.Prepared:
		detail += "; ninguém tinha autorizado a formatação"
	case o.Expired(a.now()):
		detail += "; a autorização já tinha vencido"
	}
	if id == o.MachineID { // só quem atende diz isso, à mão: o servidor não toma o registro de antes pela volta
		detail += "; é o mesmo registro de antes: o sistema foi atualizado, e não formatado"
	}
	ok, err := a.store.ArriveProvisionOrder(ctx, o.ID, id, by, texto.Clip(detail, 400), a.now())
	a.provisionStale()
	if ok && err == nil {
		a.joinGroups(ctx, o, id)
	}
	return ok, err
}

// joinGroups põe o computador que voltou nos grupos da Padronização que a ficha diz. É o último passo da volta: a falha vai para o log, e a ficha segue.
func (a *api) joinGroups(ctx context.Context, o provision.Order, id string) {
	names, err := a.store.JoinStandardization(ctx, id, o.Standards, store.StandardizationAuthor)
	if err != nil {
		a.logger.Error("provisionamento: o computador não entrou nos grupos da Padronização", "machine_id", id, "ficha", o.ID, "error", err, "request_id", RequestID(ctx))
		return
	}
	if len(names) > 0 {
		a.auditServer(ctx, "provisionamento.grupos", id, texto.Clip(fmt.Sprintf("ficha %d · %s · entrou em: %s", o.ID, o.Hostname, strings.Join(names, ", ")), 600))
	}
}

// provisionLinkAction: POST /painel/provisionamento/{id}/pronto (computador): quem atende diz qual é, quando o servidor não reconheceu.
func (a *api) provisionLinkAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	refuse := func(why string) {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {why}}.Encode(), http.StatusSeeOther)
	}
	name := provision.Line(r.PostFormValue("computador"))
	all, err := a.fleetEquip(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	var hits []equip
	for _, e := range all {
		if e.ID == name || name != "" && (strings.EqualFold(e.Name, name) || strings.EqualFold(firstLabel(e.Name), name)) {
			hits = append(hits, e)
		}
	}
	// O registro novo e o antigo têm o mesmo nome: vale o que fala há menos tempo.
	slices.SortFunc(hits, func(x, y equip) int { return y.LastSeen.Compare(x.LastSeen) })
	if len(hits) == 0 {
		refuse("não há nenhum computador com esse nome no parque; o agente já se registrou?")
		return
	}
	if o.State == provision.Installed {
		refuse("a ficha não estava esperando um computador")
		return
	}
	done, err := a.arrive(r.Context(), o, hits[0].ID, hits[0].Name, s.Username)
	if err != nil {
		a.internalError(w, r, "guardar a chegada", err)
		return
	}
	if !done {
		refuse("a ficha não estava esperando um computador")
		return
	}
	a.audit(r, s, "provisionamento.pronto", hits[0].ID, texto.Clip(fmt.Sprintf("ficha %d · %s · %s", o.ID, o.Hostname, hits[0].Name), 600))
	http.Redirect(w, r, provisionPath(o.ID)+"?feito=pronto", http.StatusSeeOther)
}

// arrivalView: o computador que voltou, na ficha.
type arrivalView struct {
	Name, Href, When, OS, Seen string
	Notes                      []provisionCheck
	Merge                      string // o endereço para juntar o registro antigo (só o administrador)
}

// provisionArrival confere o que voltou com o que a ficha pedia.
func (a *api) provisionArrival(ctx context.Context, o provision.Order, all map[string]equip, admin bool) (*arrivalView, error) {
	if o.InstalledAt == nil {
		return nil, nil
	}
	v := &arrivalView{Name: short(o.NewMachineID), When: a.stamp(*o.InstalledAt)}
	e, ok := all[o.NewMachineID]
	if !ok {
		v.Name = o.Hostname
		v.Notes = append(v.Notes, provisionCheck{Level: checkWarn, Label: "Fora do parque", Text: "O registro que voltou foi aposentado ou incorporado a outro."})
		return v, nil
	}
	v.Name, v.Href, v.OS, v.Seen = cmp.Or(e.Name, short(e.ID)), machinePath(e.ID), e.OS, a.stamp(e.LastSeen)
	add := func(level, label, text string) {
		v.Notes = append(v.Notes, provisionCheck{Level: level, Label: label, Text: text})
	}
	if e.Name != "" && !strings.EqualFold(firstLabel(e.Name), o.Hostname) {
		add(checkWarn, "Nome", "Ele está na rede como "+firstLabel(e.Name)+", e a ficha pede "+o.Hostname+".")
	}
	if e.OS != "" && (o.ImageOS == provision.Windows) != strings.Contains(e.OS, "Windows") {
		add(checkWarn, "Sistema", "A ficha pede "+osLabel(o.ImageOS)+", e ele voltou com "+e.OS+".")
	}
	links, err := a.store.IdentityLinks(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if l.MachineID == e.ID && l.Relation == identity.RelationClone {
			who := short(l.RelatedMachineID)
			if x, ok := all[l.RelatedMachineID]; ok && x.Name != "" {
				who = x.Name
			}
			add(checkWarn, "Imagem clonada", "A instalação dele tem a mesma identidade da do "+who+": a imagem foi copiada sem gerar uma nova (sysprep no Windows, /etc/machine-id no Linux). Refaça a imagem antes de usá-la em outros.")
			break
		}
	}
	if old, ok := all[o.MachineID]; ok && old.ID != e.ID && admin {
		v.Merge = machinePath(e.ID) + "/mesclar?" + url.Values{"origem": {old.ID}}.Encode()
	}
	return v, nil
}

// previousText: o que o computador era, para a ficha guardar.
func previousText(e equip) string {
	return texto.Clip(strings.Join(slices.DeleteFunc([]string{e.Name, e.OS, strings.TrimSpace(e.Manufacturer + " " + e.Model)}, func(s string) bool { return s == "" }), " · "), 400)
}
