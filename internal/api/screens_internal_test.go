package api

import (
	"testing"
)

// O nome da tela, um pedaço dele, ou o jeito de chamá-la, levam à tela certa.
func TestBuscaDeTelas(t *testing.T) {
	all := func(screen) bool { return true }
	for q, want := range map[string]string{
		"windows": "/painel/inventario?so=windows", "falhas na busca": patchSourcesHref, "instaladores pendentes": pendingInstallersHref(),
		"campanhas": "/painel/campanhas", "Campanha": "/painel/campanhas", "linux": "/painel/linux", "Macs": "/painel/macs", "duplicados": "/painel/inventario/duplicados",
		"senha da BIOS em lote": "/painel/bios/lote", "rotação de senhas": "/painel/bios/rotacao", "por onde iniciam": "/painel/bios/inicializacao",
		"impressora": "/painel/atendimento/impressoras", "impressoras": "/painel/atendimento/impressoras", "quem fez": "/painel/configuracao?aba=auditoria",
		"token": "/painel/configuracao?aba=agente", "relatorio do mes": "/painel/mes", "Relatório do mês": "/painel/mes", "roubado": "/painel/desaparecidos",
		"exceções": "/painel/excecoes", "exceções do shield": "/painel/shield?aba=excecoes", "wsus": "/painel/patch", "formatar planilha": "/painel/provisionamento/lote",
	} {
		if hits, _ := screenHits(q, all); len(hits) == 0 || hits[0].Path != want {
			t.Errorf("%q: %+v, quer %s", q, hits, want)
		}
	}
	for _, q := range []string{"", "  ", "da", "pc-007", "192.0.2.10", "xyz campanha", "a b c d e f g h i j"} {
		if hits, exact := screenHits(q, all); len(hits) != 0 || exact {
			t.Errorf("%q achou %+v", q, hits)
		}
	}
	for q, want := range map[string]bool{"campanhas": true, "campanha": true, "senha bios": false, "bios": false, "ao vivo": true, "etiquetas": true, "cam": false, "lin": false} {
		if _, exact := screenHits(q, all); exact != want {
			t.Errorf("%q é o nome de uma tela: %t, quer %t", q, exact, want)
		}
	}
	seen := map[string]bool{}
	for _, s := range screens {
		if seen[s.Path] || seen[s.Name] || s.Words != foldText(s.Words) {
			t.Errorf("tela repetida, ou palavras com acento: %+v", s)
		}
		seen[s.Path], seen[s.Name] = true, true
	}
}

// ScreenPaths: as telas da busca e o perfil mínimo de cada uma, para o teste das rotas.
func ScreenPaths() map[string]string {
	out := map[string]string{}
	for _, s := range screens {
		out[s.Path] = s.Role
	}
	return out
}
