package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

// machineList: os computadores que a pessoa escreveu ou colou, um por linha (ou separados por vírgula, ponto e vírgula ou tabulação): o nome, o patrimônio, a série ou o ID.
// Uma lista de escolha com o parque inteiro pede o Ctrl em cada clique, e um clique sem ele desfaz todos os outros.
func (a *api) machineList(ctx context.Context, text string) (ids []string, problem string, err error) {
	var asked []string
	for _, x := range strings.FieldsFunc(text, func(c rune) bool { return strings.ContainsRune(",;\t\r\n", c) }) {
		if x = strings.TrimSpace(x); x != "" {
			asked = append(asked, x)
		}
	}
	if len(asked) == 0 {
		return nil, "", nil
	}
	fleet, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, "", err
	}
	// O que cada texto diz, do mais certo para o menos: quem tem um computador chamado 41200 não está falando do patrimônio de outro.
	exact, byName, byOther := map[string]bool{}, map[string][]string{}, map[string][]string{}
	add := func(m map[string][]string, key, id string) {
		if key = strings.ToLower(strings.TrimSpace(key)); key != "" && !slices.Contains(m[key], id) {
			m[key] = append(m[key], id)
		}
	}
	for _, e := range fleet {
		exact[e.ID] = true
		add(byName, e.Name, e.ID)
		add(byOther, e.Asset.Tombo, e.ID)
		add(byOther, e.Serial, e.ID)
	}
	var unknown, double []string
	for _, x := range asked {
		found := []string{x}
		if !exact[x] {
			if found = byName[strings.ToLower(x)]; len(found) == 0 {
				found = byOther[strings.ToLower(x)]
			}
		}
		switch len(found) {
		case 0:
			unknown = append(unknown, x)
		case 1:
			ids = append(ids, found[0])
		default:
			double = append(double, x)
		}
	}
	if len(unknown) > 0 {
		problem = "Não estão no parque: " + firstNames(unknown, 10) + ". Confira a escrita, ou tire da lista."
	}
	if len(double) > 0 {
		problem = strings.TrimSpace(problem + " Há mais de um computador com: " + firstNames(double, 10) + ". Use o ID, que está na página de cada um.")
	}
	slices.Sort(ids)
	return slices.Compact(ids), problem, nil
}

// firstNames: os primeiros, e quantos mais.
func firstNames(list []string, n int) string {
	if len(list) <= n {
		return strings.Join(list, ", ")
	}
	return fmt.Sprintf("%s e mais %d", strings.Join(list[:n], ", "), len(list)-n)
}

// machineListText: a lista de volta no campo, pelo nome; pelo ID quando o nome falta ou se repete.
func machineListText(ids []string, names map[string]string) string {
	times := map[string]int{}
	for _, n := range names {
		times[strings.ToLower(n)]++
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		n, ok := names[id]
		if !ok { // saiu do parque: some da lista, como sempre
			continue
		}
		if n == "" || times[strings.ToLower(n)] > 1 || strings.ContainsAny(n, ",;\t\r\n") {
			n = id
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(x, y string) int { return cmp.Compare(strings.ToLower(x), strings.ToLower(y)) })
	return strings.Join(out, "\n")
}
