package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
)

// Aula 16.6: o formulário da campanha em coluna, com os campos de cada tipo marcados (o CSS
// esconde os que não valem, por :has()) e o escopo por prédio e andar.
func TestFormularioDaCampanha(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, _, _ := ambientePaginas(t, api.WithJobKey(priv))
	b := pagina(h, "GET", "/painel/campanhas", sessaoAdmin, nil).Body.String()
	for _, quer := range []string{`<form class="campanha"`, `class="campo so-fontes"`, `class="campo so-reinicio"`,
		`<legend>Escopo da campanha</legend>`, `<legend>Implantação piloto</legend>`, `<script`} {
		if quer == `<script` {
			if strings.Contains(b, quer) {
				t.Error("o formulário não usa JavaScript")
			}
			continue
		}
		if !strings.Contains(b, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	// O texto manda para o botão com o nome que ele tem no alto da página.
	if !strings.Contains(b, "Abra <b>Ajuda</b>") || !strings.Contains(b, `class="header-help"`) || strings.Contains(b, "Abra “Como usar esta página”") {
		t.Error("o texto cita um botão que não existe com esse nome")
	}
	// Nenhum grupo de implantação numérico no formulário de campanha nova.
	if strings.Contains(b, `name="anel"`) || strings.Contains(b, "Grupos de implantação") {
		t.Error("o formulário ainda oferece grupos numéricos")
	}
	// Trocou de tipo depois de digitar KBs: o campo some da tela e o texto é ignorado.
	f := formCampanha("fontes", "KB5127648", "tipo", "rescan")
	if b := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, f).Body.String(); !strings.Contains(b, `name="confirmar" value="1"`) {
		t.Errorf("rescan com o campo de fontes escondido preenchido:\n%s", b)
	}
	if b := pagina(h, "GET", "/painel/campanhas?tipo=reboot", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `value="reboot" checked`) || !strings.Contains(b, `value="Reinício pendente"`) {
		t.Error("?tipo=reboot")
	}
	// Aula 20.4: o CSS saiu da página para /painel/estilo.css.
	if css := pagina(h, "GET", "/painel/estilo.css", "", nil).Body.String(); !strings.Contains(css, `form.campanha:has(input[name=tipo]:checked:not([value=thirdparty]):not([value=terceiros_todos])) .so-fechar{display:none}`) {
		t.Error("CSS do :has()")
	}
}

// Campanha em horário fixo todo dia (de madrugada), sem depender da janela de cada grupo: a
// conferência diz o horário, e a campanha guarda a hora, a duração e o fuso do painel.
func TestCampanhaEmHorarioFixoPeloPainel(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithTimezone("America/Porto_Velho"))
	if b := pagina(h, "GET", "/painel/campanhas", sessaoAdmin, nil).Body.String(); !strings.Contains(b, `value="horario"`) ||
		!strings.Contains(b, `<input type="time" name="hora" value="02:00"`) || !strings.Contains(b, "fuso America/Porto_Velho") {
		t.Fatalf("formulário:\n%s", b)
	}
	f := formCampanha("tipo", "reboot", "aviso", "15", "quando", "horario", "hora", "02:30", "duracao", "180", "nome", "reinício de madrugada")
	b := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, f).Body.String()
	if !strings.Contains(b, "em horário fixo, todos 02:30-05:30 (America/Porto_Velho)") || !strings.Contains(b, `name="hora" value="02:30"`) ||
		strings.Contains(b, "Sem janela, cada máquina reinicia") {
		t.Fatalf("conferência:\n%s", b)
	}
	pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, confirmado(t, h, f))
	l, _ := st.Campaigns(t.Context(), 5)
	if len(l) != 1 || l[0].Daily == nil || l[0].Daily.Start != 150*time.Minute || l[0].Daily.Duration != 3*time.Hour || l[0].UseWindow {
		t.Fatalf("campanha: %+v", l)
	}
	if b := pagina(h, "GET", "/painel/campanhas", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "reiniciar, às 02:30") {
		t.Errorf("lista:\n%s", b)
	}
	// Hora fora do formato: volta com o erro.
	f = formCampanha("quando", "horario", "hora", "25:00", "duracao", "180")
	if b := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, f).Body.String(); !strings.Contains(b, "Horário fixo: a hora em HH:MM") {
		t.Error("hora inválida")
	}
}

// Pesquisar um prédio no meio do formulário devolve tudo o que já foi preenchido, e não mostra erro do que falta.
func TestPesquisarPredioNaoPerdeOFormulario(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ids := parquePorPredio(t, st)
	sede, forum := fmt.Sprint(ids["PREDIO SEDE"]), fmt.Sprint(ids["FORUM GERAL"])
	send := func(kv ...string) (int, string) {
		f := url.Values{"nome": {"curl de outubro"}, "tipo": {"update"}, "fontes": {"curl"}, "quando": {"janela"}, "observacao": {"24"}, "prazo": {"24"},
			"predio": {sede}, "repetir": {"mes"}, "repetir_mes": {"12"}, "repetir_hora": {"03:15"}, "acao": {"buscar"}}
		for i := 0; i+1 < len(kv); i += 2 {
			f.Set(kv[i], kv[i+1])
		}
		r := pagina(h, "POST", "/painel/campanhas/nova", sessaoAdmin, f)
		return r.Code, r.Body.String()
	}
	code, b := send("predios", "forum", "nome", "")
	if code != http.StatusOK || strings.Contains(b, `class="aviso erro"`) {
		t.Errorf("a pesquisa respondeu %d, ou com erro", code)
	}
	for _, want := range []string{`value="update" checked`, `value="curl"`, `value="janela" checked`, `name="predio" value="` + sede + `" checked`, `name="predio" value="` + forum + `"`,
		`name="predios" value="forum"`, `value="mes" checked`, `value="03:15"`} {
		if !strings.Contains(b, want) {
			t.Errorf("depois da pesquisa, faltou %q", want)
		}
	}
	if _, b := send("predios", "nada com este nome", "predio", ""); strings.Contains(b, `<details class="escopo-predio"`) || !strings.Contains(b, "fora da pesquisa") {
		t.Error("a pesquisa não filtrou")
	}
	// Limpar a pesquisa também é pesquisa.
	if code, b := send("predios", "", "predios_antes", "forum"); code != http.StatusOK || !strings.Contains(b, `<form class="campanha"`) {
		t.Errorf("limpar a pesquisa: %d", code)
	}
	// O Enter num campo aperta o primeiro botão, que é o Pesquisar: sem pesquisa, ele confere.
	if _, b := send("quando", "prazo", "repetir", ""); !strings.Contains(b, "Conferir a campanha") {
		t.Error("o Enter, sem pesquisa, não levou à conferência")
	}
	// Com erro em outro campo, a repetição escolhida continua no formulário.
	if code, b := send("acao", "", "observacao", "7"); code != http.StatusUnprocessableEntity || !strings.Contains(b, "Escolha a observação da lista") || !strings.Contains(b, `value="mes" checked`) || !strings.Contains(b, `value="03:15"`) {
		t.Errorf("a repetição se perdeu no erro (%d)", code)
	}
}
