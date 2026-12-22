package helpdesk

import (
	"cmp"
	"slices"
	"time"
)

// Vários pedidos parecidos em pouco tempo costumam ser um problema só (o link do prédio, o
// servidor de impressão, um golpe por e-mail): quem atende um por um demora a perceber.
const (
	ClusterWindow = time.Hour
	clusterPlace  = 3 // do mesmo lugar
	clusterAll    = 5 // do mesmo assunto, em lugares diferentes
	clusterWide   = 3 // em tantos lugares ao mesmo tempo, o problema é geral: um quadro só
)

// Cluster são pedidos do mesmo assunto que chegaram juntos.
type Cluster struct {
	Category string
	Place    string // vazio: em vários lugares
	IDs      []int64
	Since    time.Time
}

// Clusters junta os pedidos abertos na última hora por assunto e lugar. Conta uma vez cada
// pessoa; "outro" não é assunto. place diz o lugar do pedido (vazio: não se sabe).
func Clusters(list []Ticket, place func(Ticket) string, now time.Time) []Cluster {
	type key struct{ category, place string }
	groups, people := map[key]*Cluster{}, map[key]map[string]bool{}
	add := func(k key, t Ticket) {
		c := groups[k]
		if c == nil {
			c = &Cluster{Category: k.category, Place: k.place, Since: t.CreatedAt}
			groups[k], people[k] = c, map[string]bool{}
		}
		c.IDs, people[k][cmp.Or(t.Account, t.Person)+"\x00"+t.MachineID] = append(c.IDs, t.ID), true
		if t.CreatedAt.Before(c.Since) {
			c.Since = t.CreatedAt
		}
	}
	for _, t := range list {
		if t.Category == "outro" || now.Sub(t.CreatedAt) > ClusterWindow || t.CreatedAt.After(now) {
			continue
		}
		if p := place(t); p != "" {
			add(key{t.Category, p}, t)
		}
		add(key{t.Category, ""}, t)
	}
	var out []Cluster
	byPlace, places := map[string]int{}, map[string]int{}
	for k, c := range groups {
		if k.place != "" && len(people[k]) >= clusterPlace {
			slices.Sort(c.IDs)
			out = append(out, *c)
			byPlace[k.category] += len(c.IDs)
			places[k.category]++
		}
	}
	wide := func(category string) bool { return places[category] >= clusterWide }
	out = slices.DeleteFunc(out, func(c Cluster) bool { return wide(c.Category) })
	for k, c := range groups {
		// O geral só interessa pelo que os lugares já não explicam.
		if k.place == "" && len(people[k]) >= clusterAll && (wide(k.category) || len(c.IDs)-byPlace[k.category] >= clusterPlace) {
			slices.Sort(c.IDs)
			out = append(out, *c)
		}
	}
	slices.SortFunc(out, func(a, b Cluster) int {
		return cmp.Or(cmp.Compare(len(b.IDs), len(a.IDs)), cmp.Compare(a.Category, b.Category), cmp.Compare(a.Place, b.Place))
	})
	return out
}
