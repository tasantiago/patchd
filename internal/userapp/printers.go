package userapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// As impressoras (docs/impressoras.md): a lista vem da TI, as de perto primeiro. No Windows, quem adiciona é a própria Central, na conta de quem
// usa, sem administrador, como faria o Explorador do Windows. No Linux isso pede administrador, e quem adiciona é o agente.

const tabPrinters = "impressoras"

// printerWait: conectar pode esperar o servidor de impressão e a cópia do driver.
const printerWait = 75 * time.Second

// IcImpressora: a impressora com a folha.
var IcImpressora = ui.Icon(`<path d="M7 9V4h10v5"/><rect x="4" y="9" width="16" height="7" rx="1.5"/><path d="M7 14h10v6H7z"/>`)

// Printers mexe nas impressoras da conta de quem usa o computador.
type Printers interface {
	// Installed: as que a conta tem, pelo caminho ou nome, e qual é a padrão.
	Installed() (names []string, standard string, err error)
	Add(path string) error
	SetDefault(path string) error
}

// Por que não adicionou, quando dá para dizer.
var (
	ErrPrinterDriver = errors.New("o Windows pede que um administrador instale o driver desta impressora")
	ErrPrinterAccess = errors.New("a sua conta não tem permissão nesta impressora")
	ErrPrinterServer = errors.New("o servidor de impressão não respondeu, ou a impressora não existe mais")
)

type printerItem struct {
	ID                int64
	Name, Place, Note string
	Has, Default      bool
}

type printerGroup struct {
	Label string
	List  []printerItem
}

type printersPage struct {
	Search, Clear string
	Groups        []printerGroup
	Total         int
	Near          bool // sabemos quais ficam perto
	Error         bool
	ForAll        bool // a adicionada vale para todos do computador
}

func (a *App) printerList(ctx context.Context) ([]protocol.SelfServicePrinter, bool) {
	r, err := a.Call(ctx, localapi.Request{Op: localapi.OpPrinters})
	return r.Printers, err == nil && r.OK
}

func (a *App) printersPage(ctx context.Context, d *pageData, resp localapi.Response, q url.Values) {
	if d.Error != "" || resp.Catalog == nil || resp.Catalog.Printers == 0 || a.Printers == nil {
		if d.Tab == tabPrinters && d.Error == "" {
			d.Tab = tabUpdates
		}
		return
	}
	d.Computer = append(d.Computer, tab{ID: tabPrinters, Label: "Impressoras"})
	if d.Tab != tabPrinters {
		return
	}
	p := &printersPage{ForAll: a.PrintersByAgent, Clear: a.base() + "?aba=" + tabPrinters, Search: clip(strings.Join(strings.Fields(q.Get("busca")), " "), maxStoreSearch)}
	d.Printers = p
	list, ok := a.printerList(ctx)
	p.Error, p.Total = !ok, len(list)
	have, standard, _ := a.Printers.Installed() // sem saber, todas mostram "Adicionar": repetir não estraga nada
	has := map[string]bool{}
	for _, n := range have {
		has[strings.ToLower(n)] = true
	}
	groups := map[string]*printerGroup{protocol.PrinterFloor: {Label: "No seu andar"}, protocol.PrinterBuilding: {Label: "No seu prédio"}, protocol.PrinterFar: {Label: "Outras impressoras"}}
	needle := fold(p.Search)
	for _, x := range list {
		p.Near = p.Near || x.Near != protocol.PrinterFar
		g := groups[x.Near]
		if g == nil { // um servidor mais novo, com outra palavra
			g = groups[protocol.PrinterFar]
		}
		if !strings.Contains(fold(x.Name+"\n"+x.Place+"\n"+x.Note+"\n"+x.Path), needle) {
			continue
		}
		g.List = append(g.List, printerItem{ID: x.ID, Name: x.Name, Place: x.Place, Note: x.Note, Has: has[strings.ToLower(x.Path)], Default: strings.EqualFold(x.Path, standard)})
	}
	if !p.Near {
		groups[protocol.PrinterFar].Label = ""
	}
	for _, k := range []string{protocol.PrinterFloor, protocol.PrinterBuilding, protocol.PrinterFar} {
		if len(groups[k].List) > 0 {
			p.Groups = append(p.Groups, *groups[k])
		}
	}
}

// printerAction: POST impressora (id e acao: adicionar ou padrao). O caminho nunca vem do formulário: sai
// da lista da TI, lida de novo.
func (a *App) printerAction(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.PostForm.Get("id"), 10, 64)
	do := r.PostForm.Get("acao")
	if err != nil || id <= 0 || do != "adicionar" && do != "padrao" || a.Printers == nil {
		http.Error(w, "impressora inválida", http.StatusBadRequest)
		return
	}
	back := func(f flash, tab string) {
		a.mu.Lock()
		a.flash = &f
		a.mu.Unlock()
		http.Redirect(w, r, a.base()+"?aba="+tab, http.StatusSeeOther)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	list, ok := a.printerList(ctx)
	if !ok {
		back(flash{"erro", "Não foi possível ler a lista de impressoras. Tente de novo em alguns minutos."}, tabPrinters)
		return
	}
	var p protocol.SelfServicePrinter
	for _, x := range list {
		if x.ID == id {
			p = x
		}
	}
	if p.ID == 0 {
		back(flash{"atencao", "Esta impressora não está mais na lista."}, tabPrinters)
		return
	}
	done := make(chan error, 1)
	go func() {
		switch {
		case do == "padrao":
			done <- a.Printers.SetDefault(p.Path)
		case a.PrintersByAgent:
			done <- a.addByAgent(context.WithoutCancel(ctx), p.ID)
		default:
			done <- a.Printers.Add(p.Path)
		}
	}()
	select {
	case err = <-done:
	case <-time.After(cmp.Or(a.printerWait, printerWait)):
		back(flash{"atencao", "O computador ainda está conectando à " + p.Name + ". Ela aparece como “adicionada” aqui quando terminar."}, tabPrinters)
		return
	}
	switch {
	case err != nil && do == "adicionar":
		a.printerFailed(p, err, back)
	case err != nil:
		back(flash{"erro", "A impressora padrão não mudou: " + err.Error() + "."}, tabPrinters)
	case do == "padrao":
		back(flash{"sucesso", p.Name + " é a sua impressora padrão."}, tabPrinters)
	default:
		back(flash{"sucesso", p.Name + " adicionada. Já aparece ao mandar imprimir."}, tabPrinters)
	}
}

// addByAgent pede ao agente para pôr a impressora no computador.
func (a *App) addByAgent(ctx context.Context, id int64) error {
	ctx, cancel := context.WithTimeout(ctx, printerWait)
	defer cancel()
	r, err := a.Call(ctx, localapi.Request{Op: localapi.OpPrinterAdd, ID: id})
	switch {
	case err != nil:
		return errors.New("o agente deste computador não respondeu")
	case !r.OK:
		return errors.New(cmp.Or(r.Error, "o agente deste computador não conseguiu"))
	}
	return nil
}

// printerFailed: não adicionou. Com o pedido de ajuda ligado, ele já vai escrito.
func (a *App) printerFailed(p protocol.SelfServicePrinter, err error, back func(flash, string)) {
	msg := "Não deu para adicionar a " + p.Name + ": " + err.Error() + "."
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, cerr := a.Call(ctx, localapi.Request{Op: localapi.OpCatalog})
	if cerr != nil || !c.OK || c.Catalog == nil || c.Catalog.Help == nil {
		back(flash{"erro", msg + " Avise a equipe de TI."}, tabPrinters)
		return
	}
	a.mu.Lock()
	a.helpDraft = &helpDraft{Category: "impressora", Text: clip(fmt.Sprintf("Não consegui adicionar a impressora %s (%s): %s.", p.Name, p.Path, err), protocol.MaxHelpText)}
	a.mu.Unlock()
	back(flash{"atencao", msg + " O pedido para a TI já está escrito abaixo: confira e envie."}, tabHelp+"#pedir")
}

const printersTmpl = `{{define "impressoras"}}{{with .Printers}}<section><div class="central-titulo"><span aria-hidden="true">{{template "icone" "impressoras"}}</span><h1>Impressoras</h1></div>
{{if .Error}}<p class="aviso atencao" role="status">Não foi possível ler as impressoras agora. Tente de novo em alguns minutos.</p>
{{else}}<p class="nota">Adicione a que for usar: ela passa a aparecer quando você manda imprimir. {{if .ForAll}}Vale para todos que usam este computador.{{else}}Só na sua conta.{{end}}</p>
{{if gt .Total 8}}<form class="busca-loja" method="get" action="{{$.Base}}"><input type="hidden" name="aba" value="impressoras"><input type="search" name="busca" value="{{.Search}}" maxlength="60" placeholder="Ex.: colorida, 3º andar" aria-label="Buscar impressora"><button type="submit">Buscar</button>{{if .Search}} <a href="{{.Clear}}">ver todas</a>{{end}}</form>{{end}}
{{range $i, $g := .Groups}}{{if .Label}}<h2>{{.Label}}</h2>{{end}}<ul class="lista central-impressoras">{{range .List}}<li><span class="central-glyph" aria-hidden="true">{{template "icone" "impressoras"}}</span><div><strong>{{.Name}}</strong>{{if .Place}}<span class="ver">{{.Place}}</span>{{end}}{{if .Note}}<span class="det">{{.Note}}</span>{{end}}</div>
{{if .Default}}<span class="selo sucesso">sua padrão</span>{{else}}<form method="post" action="{{$.Base}}impressora"><input type="hidden" name="id" value="{{.ID}}">{{if .Has}}<span class="selo neutro">adicionada</span> <button class="sec" type="submit" name="acao" value="padrao" aria-label="Usar {{.Name}} como padrão">Usar como padrão</button>{{else}}<button type="submit" name="acao" value="adicionar" aria-label="Adicionar {{.Name}}">Adicionar</button>{{end}}</form>{{end}}</li>{{end}}</ul>
{{else}}<p class="vazio">Nada com “{{.Search}}”. <a href="{{.Clear}}">Ver todas</a></p>{{end}}
<p class="nota">Adicionar pode levar um minuto na primeira vez.</p>{{end}}</section>{{end}}{{end}}`
