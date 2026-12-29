package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
)

// A simulação: o que o pen drive de uma ficha vai responder e fazer, antes de alguém autorizar. Nada é gerado: o token e a senha são de mentira, a ficha não muda
// e nenhum disco é tocado.

const (
	previewToken    = "patchd_enr_SIMULACAO" // #nosec G101 -- de mentira, só para a simulação
	previewPassword = "SENHA-SORTEADA"       // #nosec G101 -- de mentira, só para a simulação
)

type previewStep struct{ What, Detail string }

type previewView struct {
	pageBase
	Row   provisionRow
	Image provision.Image
	previewResult
}

// previewResult é o que a simulação diz, na tela e na API (provisionapi.go).
type previewResult struct {
	Revision int
	Wipe     bool
	CanWipe  bool
	Problem  string // por que não há o que mostrar
	Now      string // o que ele ouviria do servidor, se fosse ligado agora
	NowOK    bool
	Steps    []previewStep
	Files    [][2]string
}

// provisionPreviewPage: GET /painel/provisionamento/{id}/simular (disco=apagar: o que apaga sem perguntar).
func (a *api) provisionPreviewPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok {
		return
	}
	p, image, err := a.preview(r.Context(), o, r.URL.Query().Get("disco") == "apagar")
	if err != nil {
		a.internalError(w, r, "ler a imagem", err)
		return
	}
	a.render(w, r, http.StatusOK, "provisionamento-simular", previewView{a.baseFor(r.Context(), s, "Simulação: "+o.Hostname, "provisionamento"), a.provisionRow(o), image, p})
}

func (a *api) preview(ctx context.Context, o provision.Order, wipe bool) (v previewResult, image provision.Image, err error) {
	if image, err = a.orderImage(ctx, o); err != nil {
		return v, image, err
	}
	v = previewResult{Revision: cmp.Or(o.ImageRevision, o.ImageLatest), CanWipe: o.Serial != ""}
	v.Wipe = v.CanWipe && wipe
	in, ours := installers[image.Kind]
	v.NowOK, v.Now = wouldStart(o, in, v.Wipe, a.now())
	if !ours {
		v.Problem = "Quem instala esta imagem é outra ferramenta: o patchd acompanha a ficha, e não gera pen drive para simular."
		return v, image, nil
	}
	password := ""
	if image.Answer.Account != "" {
		password = previewPassword
	}
	kit, problem := a.kitFor(o, image, v.Wipe, nil, previewToken, password)
	if problem == "" {
		var bad error
		if v.Files, bad = kit.Preview(); bad != nil {
			problem = bad.Error()
		}
	}
	if problem != "" {
		v.Files, v.Problem = nil, "O pen drive não sai: "+problem+"."
	} else {
		v.Steps = previewSteps(o, image, in, v.Wipe)
		slices.SortStableFunc(v.Files, func(x, y [2]string) int { return strings.Count(x[0], "/") - strings.Count(y[0], "/") }) // a resposta do instalador, que fica na raiz, antes
	}
	return v, image, nil
}

// wouldStart pergunta à regra de verdade o que aconteceria com este pen drive agora. A ficha é uma cópia: nada é gasto.
func wouldStart(o provision.Order, in installer, wipe bool, now time.Time) (bool, string) {
	if in.goos == "windows" { // ele não pergunta ao servidor
		if mediaNow(o, now) {
			return true, "O pen drive já pode ser gerado: a formatação está autorizada."
		}
		return false, "O pen drive ainda não pode ser gerado: a formatação não está autorizada."
	}
	sig := provision.Signal{Stage: provision.StageStarted, Wipe: wipe, Boot: "simulação"}
	if o.DiskSeen != nil {
		sig.Disk = *o.DiskSeen
	}
	answer, _ := o.Take(sig, true, now)
	switch {
	case answer == provision.StageMay:
		return true, "Se fosse ligado agora, o servidor deixaria: a formatação está autorizada."
	case answer == provision.StageMayOnce:
		return false, "Se fosse ligado agora, pararia: ele já apagou este computador uma vez, e alguém precisa liberar na ficha."
	case answer == provision.StageMayDisk:
		return false, "Se fosse ligado agora, pararia: o disco não é o que se conhecia neste computador."
	}
	return false, "Se fosse ligado agora, pararia antes de tocar no disco: a formatação não está autorizada."
}

// previewSteps: o que acontece, na ordem.
func previewSteps(o provision.Order, i provision.Image, in installer, wipe bool) (out []previewStep) {
	add := func(what, detail string, args ...any) {
		out = append(out, previewStep{what, fmt.Sprintf(detail, args...)})
	}
	if o.Serial != "" {
		add("Confere o computador", "Só segue no de série %s. Em outro, para sem tocar no disco.", o.Serial)
	} else {
		add("Não confere o computador", "A ficha não tem o número de série. Quem confere é a pessoa.")
	}
	add("Confere o prazo", "Um dia depois de vencida a autorização, para.")
	switch {
	case in.goos == "windows":
		add("Não pergunta ao servidor", "O instalador do Windows ainda não tem rede nessa hora. Valem o prazo e o que está no pen drive.")
	case wipe:
		add("Pergunta ao servidor", "Sem um “pode”, espera, e nada é apagado. Vale uma vez.")
	default:
		add("Pergunta ao servidor", "Se a autorização foi desfeita, para. Sem rede, segue: quem escolhe o disco está na frente dele.")
	}
	if m := i.Answer.Mirror; m != "" {
		add("Confere o espelho dos pacotes", "Os pacotes vêm de %s. Se ele não responder, para antes de tocar no disco.", m)
	}
	known := ""
	if len(o.Disks) > 0 {
		known = " O patchd conhece nele: " + diskNames(o.Disks) + "; se for outro, com algo dentro, para."
	}
	switch {
	case wipe:
		add("APAGA o disco interno inteiro", "%s", "Sem perguntar, e só se houver um disco só."+known)
	case i.Answer.Own:
		add("A pessoa escolhe o disco", "O escolhido é apagado inteiro.")
	default:
		add("A pessoa escolhe o disco e a partição", "O que estiver nela é apagado.")
	}
	add("Instala "+i.Name, "%s", strings.Join(slices.DeleteFunc([]string{provision.KindLabel(i.Kind), i.Version, i.Edition, i.Arch, i.Source}, func(s string) bool { return s == "" }), " · "))
	add("Dá o nome "+o.Hostname, "%s", "É como ele aparece na rede.")
	if i.Answer.Account != "" {
		add("Cria a conta "+i.Answer.Account, "Administrador local. A senha é sorteada na hora de gerar o pen drive, e aparece no LEIA-ME.")
	} else {
		add("Pede a primeira conta", "A imagem não diz a conta local: o instalador para e pergunta.")
	}
	if i.Answer.Domain != "" && in.domain {
		add("Entra no domínio "+i.Answer.Domain, "Só se o arquivo do djoin for junto. Sem ele, continua sendo um passo do técnico.")
	}
	add("Instala o agente do patchd", "Com o token desta ficha. Quando ele fala com o servidor, a ficha passa a “pronto para entregar”.")
	return out
}

func init() {
	template.Must(pages.New("provisionamento-simular").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "inicio")}}
<header class="pv-cab"><div class="maq-id"><p class="muted"><a href="{{.Row.Href}}">Voltar à ficha de {{.Row.Hostname}}</a></p><h1>Simulação do pen drive</h1><p class="muted">O que ele vai fazer e responder, com {{.Image.Name}} (revisão {{.Revision}}). <b>Nada é gerado nem apagado</b>: o token e a senha abaixo são de mentira.</p></div></header>
{{if .Problem}}<p class="aviso atencao" id="problema">{{.Problem}}</p>{{else}}
<nav class="abas" aria-label="como o disco é escolhido"><a href="{{.Row.Href}}/simular"{{if not .Wipe}} class="ativa" aria-current="page"{{end}}>O técnico escolhe o disco</a>{{if .CanWipe}}<a href="{{.Row.Href}}/simular?disco=apagar"{{if .Wipe}} class="ativa" aria-current="page"{{end}}>Apagar sem perguntar</a>{{end}}</nav>
<section class="card"><h2>O que acontece, na ordem</h2><p class="aviso {{if .NowOK}}ok{{else}}atencao{{end}}" id="agora">{{.Now}}</p>
<ol class="pv-passos">{{range .Steps}}<li><b>{{.What}}.</b> {{.Detail}}</li>{{end}}</ol></section>
<section class="card" id="arquivos"><h2>Os arquivos <span class="muted">({{len .Files}})</span></h2><p class="muted">Os que vão no pacote, além do agente.</p>
{{range .Files}}<details class="pv-mais"><summary><code>{{index . 0}}</code></summary><pre class="comando">{{index . 1}}</pre></details>{{end}}</section>{{end}}
</div>{{template "fim"}}`))
}
