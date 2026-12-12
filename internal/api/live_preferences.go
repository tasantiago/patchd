package api

import (
	"fmt"
	"net/http"
	"slices"
)

// Ao vivo › Personalizar (Fase 8, D9): cada conta escolhe os blocos que a página mostra, neste
// navegador (o cookie de preferences.go, com os blocos ocultos). Sem JavaScript: um formulário
// GET grava e volta para o endereço limpo da página (a recarga automática não regrava nem repete
// o aviso). Esconder um bloco não poupa leitura: a cópia de 10 s é a mesma para todas as telas.

type liveBlock struct {
	Key, Label string
	AdminOnly  bool // só o admin vê (e escolhe)
	Enabled    bool
}

var liveBlocks = []liveBlock{
	{Key: "mostradores", Label: "Mostradores do parque"},
	{Key: "numeros", Label: "Números (jobs, alertas, Tela remota, pedidos)"},
	{Key: "graficos", Label: "Gráficos da última hora"},
	{Key: "predios", Label: "Por prédio"},
	{Key: "servidor", Label: "O servidor", AdminOnly: true},
	{Key: "listas", Label: "CPU mais alta e menos disco livre"},
	{Key: "alertas", Label: "Alertas abertos agora"},
	{Key: "terminados", Label: "Jobs que acabaram de terminar"},
	{Key: "jobs", Label: "Jobs por hora (24 h)"},
}

func liveBlockKnown(k string) bool {
	return slices.ContainsFunc(liveBlocks, func(b liveBlock) bool { return b.Key == k })
}

// liveBack: o endereço limpo da página, com o intervalo, a pausa e o modo TV de agora.
func liveBack(every int, paused, tv bool) string {
	u := fmt.Sprintf("/painel/ao-vivo?a=%d", every)
	if paused {
		u += "&pausa=1"
	}
	if tv {
		u += "&tv=1"
	}
	return u
}

// livePreferences: grava a escolha (personalizar=1 ou restaurar; devolve true depois do
// redirecionamento) ou lê a guardada para v.Show e v.Blocks.
func (a *api) livePreferences(w http.ResponseWriter, r *http.Request, v *liveView) bool {
	// O cookie guarda os blocos OCULTOS: um bloco novo (de uma versão seguinte) aparece para
	// quem já personalizou, em vez de nascer escondido. "none": nada oculto.
	name := prefCookieName("aovivo-ocultos", v.Session)
	q := r.URL.Query()
	switch q.Get("personalizar") {
	case "1", "restaurar":
		var hidden []string
		if q.Get("personalizar") == "1" {
			old, _ := prefFromCookie(r, name, liveBlockKnown)
			for _, b := range liveBlocks {
				switch {
				case b.AdminOnly && !v.Admin:
					// O perfil de leitura não vê a opção: o que ela era para o admin fica como estava.
					if slices.Contains(old, b.Key) {
						hidden = append(hidden, b.Key)
					}
				case !slices.Contains(q["bloco"], b.Key):
					hidden = append(hidden, b.Key)
				}
			}
		}
		a.setPrefCookie(w, r, name, hidden)
		http.Redirect(w, r, liveBack(v.Every, v.Paused, v.TV), http.StatusSeeOther)
		return true
	}
	v.Show = map[string]bool{}
	hidden, _ := prefFromCookie(r, name, liveBlockKnown)
	for _, b := range liveBlocks {
		v.Show[b.Key] = !slices.Contains(hidden, b.Key)
		if b.AdminOnly && !v.Admin {
			continue
		}
		b.Enabled = v.Show[b.Key]
		v.Blocks = append(v.Blocks, b)
		if b.Enabled {
			v.AnyShown = true
		}
	}
	return false
}
