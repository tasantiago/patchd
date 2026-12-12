package api

import "net/http"

type dashboardOption struct {
	Key, Label string
	Enabled    bool
}

var dashboardOptions = []dashboardOption{
	{Key: "indicadores", Label: "Indicadores principais"},
	{Key: "conformidade", Label: "Conformidade do parque"},
	{Key: "seguranca", Label: "Segurança e correções pendentes"},
	{Key: "sistemas", Label: "Composição dos sistemas"},
	{Key: "comunicacao", Label: "Comunicação dos equipamentos"},
	{Key: "execucoes", Label: "Execuções de jobs"},
	{Key: "campanhas", Label: "Situação das campanhas"},
	{Key: "decisoes", Label: "Decisões e acompanhamentos"},
	{Key: "prioridades", Label: "Equipamentos para priorizar"},
}

func (v dashboardView) wants(keys ...string) bool {
	for _, key := range keys {
		if v.Show[key] {
			return true
		}
	}
	return false
}

// Preferências visuais pertencem à conta neste navegador, sem alterar parâmetros globais
// (preferences.go).
func (a *api) dashboardPreferences(w http.ResponseWriter, r *http.Request, v *dashboardView) {
	v.Show = map[string]bool{}
	for _, option := range dashboardOptions {
		v.Show[option.Key] = true
	}
	name := prefCookieName("dashboard", v.Session)
	apply := func(keys []string) {
		for key := range v.Show {
			v.Show[key] = false
		}
		for _, key := range keys {
			if _, known := v.Show[key]; known {
				v.Show[key] = true
			}
		}
	}
	if keys, ok := prefFromCookie(r, name, func(k string) bool { _, known := v.Show[k]; return known }); ok {
		apply(keys)
	}
	q := r.URL.Query()
	switch q.Get("personalizar") {
	case "1":
		apply(q["bloco"])
		v.Flash = "Sua seleção de gráficos foi salva."
	case "restaurar":
		for key := range v.Show {
			v.Show[key] = true
		}
		v.Flash = "Todos os gráficos foram habilitados."
	}
	var enabled []string
	for _, option := range dashboardOptions {
		option.Enabled = v.Show[option.Key]
		v.Options = append(v.Options, option)
		if option.Enabled {
			enabled = append(enabled, option.Key)
		}
	}
	v.EmptySelection = len(enabled) == 0
	if q.Get("personalizar") == "1" || q.Get("personalizar") == "restaurar" {
		a.setPrefCookie(w, r, name, enabled)
	}
}
