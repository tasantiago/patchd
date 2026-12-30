package api

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/errcode"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/texto"
)

// A busca rápida do topo (em todas as telas): o nome, o IP, o usuário conectado, o número de
// série, o tombo ou o começo do ID de uma máquina. Um resultado só abre a máquina direto;
// vários (ou nenhum) caem na lista de equipamentos já filtrada, onde dá para refinar. Quando o que
// se digitou só casa com gente, quem atende cai em "Quem está ligando?" (person.go). Um código de erro, ou a
// mensagem com ele, abre o que ele quer dizer (codes.go). E o nome de uma tela abre a tela (screens.go).

// quickSearch: GET /painel/buscar?q=.
func (a *api) quickSearch(w http.ResponseWriter, r *http.Request) {
	q := texto.Clip(strings.TrimSpace(r.URL.Query().Get("q")), maxCodeText)
	if errcode.Looks(q) {
		http.Redirect(w, r, codeURL(q), http.StatusFound)
		return
	}
	if q = texto.Clip(q, maxSearchLen); q == "" {
		http.Redirect(w, r, "/painel/inventario", http.StatusFound)
		return
	}
	list := "/painel/inventario?" + url.Values{"q": {q}}.Encode()
	rows, err := a.inventoryList(r.Context())
	if err != nil {
		a.internalError(w, r, "listar o inventário", err)
		return
	}
	all := buildEquip(rows, a.now())
	if assets, err := a.assetMap(r.Context()); err == nil {
		withAssets(all, assets)
	}
	// O começo do ID (o que as tabelas mostram, como "60ef97e4") também acha a máquina.
	needle := strings.ToLower(q)
	var byID []equip
	if len(needle) >= 4 {
		for _, e := range all {
			if strings.HasPrefix(strings.ToLower(e.ID), needle) {
				byID = append(byID, e)
			}
		}
	}
	// O nome inteiro vence o pedaço: "PC-01" abre a PC-01 mesmo existindo a PC-010.
	var exact []equip
	for _, e := range all {
		if strings.EqualFold(e.Name, q) {
			exact = append(exact, e)
		}
	}
	found := filterEquip(all, equipQuery{Field: "todos", Q: q})
	hits, exactScreen := screenHits(q, a.screenShown(r.Context(), a.base(r, "", "")))
	switch {
	case len(byID) == 1:
		http.Redirect(w, r, machinePath(byID[0].ID), http.StatusFound)
	case len(exact) == 1:
		http.Redirect(w, r, machinePath(exact[0].ID), http.StatusFound)
	case exactScreen:
		http.Redirect(w, r, hits[0].Path, http.StatusFound) // "campanhas", "linux", "senha da bios em lote": o nome da tela
	case len(found) == 1:
		http.Redirect(w, r, machinePath(found[0].ID), http.StatusFound)
	default:
		if s, _ := SessionFrom(r.Context()); (s.Role == panel.RoleAdmin || s.Role == panel.RoleSupport) && !slices.ContainsFunc(found, func(e equip) bool { return onlyMachine(e, q) }) {
			switch people, _, err := a.findPeople(r.Context(), q); {
			case err != nil: // a lista de equipamentos ainda serve
				a.logger.Warn("busca rápida: não deu para procurar a pessoa", "error", err)
			case len(people) == 1:
				list = people[0].Href
			case len(people) > 1:
				list = peopleURL + "?" + url.Values{"q": {q}}.Encode()
			}
		}
		if len(found) == 0 && strings.HasPrefix(list, "/painel/inventario") && errcode.Mentions(q) && len(errcode.Lookup(q)) > 0 {
			list = codeURL(q) // "1603", "erro 691": nenhum computador, e ninguém, com esse nome
		}
		if len(found) == 0 && strings.HasPrefix(list, "/painel/inventario") && len(hits) == 1 {
			list = hits[0].Path
		}
		http.Redirect(w, r, list, http.StatusFound)
	}
}

// onlyMachine: a busca casa com algo do computador, e não só com quem está nele.
func onlyMachine(e equip, q string) bool {
	e.Users = nil
	return len(filterEquip([]equip{e}, equipQuery{Field: "todos", Q: q})) > 0
}
