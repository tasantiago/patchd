package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/linuxmedia"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/winmedia"
)

// Um pen drive para vários computadores (docs/provisionamento.md): as fichas autorizadas da mesma imagem num pacote só. Cada computador acha a dele pela série.

// maxPack: quantos computadores cabem num pacote. Cada um leva o próprio instalador do agente, com o token dele.
const maxPack = 30

type packImage struct {
	provision.Image     // na versão que as fichas autorizaram
	Ready           int // quantas fichas dela podem ser formatadas agora
}

type provisionPackView struct {
	pageBase
	Images   []packImage
	Image    provision.Image // a escolhida; sem ID: nenhuma
	Where    string
	Problem  string // por que esta imagem não dá um pen drive
	Rows     []provisionRow
	NoSerial []provisionRow // sem a série o pen drive não sabe quem é
	Join     string         // um comando do djoin por computador
	Marked   map[int64]bool // o que a pessoa marcou antes de uma recusa; nil: todos
	Wipe     bool
	Max      int
}

// Checked diz se a ficha aparece marcada.
func (v provisionPackView) Checked(id int64) bool { return v.Marked == nil || v.Marked[id] }

// packReady: as fichas que dão um pen drive agora, a mais antiga primeiro.
func (a *api) packReady(r *http.Request) ([]provision.Order, error) {
	l, err := a.store.ProvisionOrders(r.Context(), store.ProvisionFilter{Open: true, Limit: 5000})
	if err != nil {
		return nil, err
	}
	l = slices.DeleteFunc(l, func(o provision.Order) bool { return !mediaNow(o, a.now()) })
	slices.SortFunc(l, func(x, y provision.Order) int { return cmp.Compare(x.ID, y.ID) })
	return l, nil
}

// packKey: o que vai num pacote só: a mesma imagem, na mesma versão.
type packKey struct {
	Image    int64
	Revision int
}

func keyOf(o provision.Order) packKey { return packKey{o.ImageID, o.ImageRevision} }

// packImages: as imagens das fichas, cada uma na versão que foi autorizada, com as de mais fichas antes.
func (a *api) packImages(ctx context.Context, ready []provision.Order) (out []packImage, err error) {
	at := map[packKey]int{}
	for _, o := range ready {
		k := keyOf(o)
		n, ok := at[k]
		if !ok {
			i, err := a.orderImage(ctx, o)
			if err != nil {
				return nil, err
			}
			n, i.Revision = len(out), k.Revision
			at[k], out = n, append(out, packImage{Image: i})
		}
		out[n].Ready++
	}
	slices.SortStableFunc(out, func(x, y packImage) int { return cmp.Compare(y.Ready, x.Ready) })
	return out, nil
}

// provisionPackPage: GET /painel/provisionamento/pendrive (imagem e versao: a do pacote).
func (a *api) provisionPackPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("imagem"), 10, 64)
	version, _ := strconv.Atoi(r.URL.Query().Get("versao"))
	a.renderPack(w, r, s, http.StatusOK, packKey{id, version}, nil, false, "")
}

func (a *api) renderPack(w http.ResponseWriter, r *http.Request, s panel.Session, status int, image packKey, marked map[int64]bool, wipe bool, problem string) {
	v := provisionPackView{pageBase: a.baseFor(r.Context(), s, "Um pen drive para vários", "provisionamento"), Max: maxPack, Marked: marked, Wipe: wipe}
	v.Error = problem
	ready, err := a.packReady(r)
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	if v.Images, err = a.packImages(r.Context(), ready); err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	for _, x := range v.Images { // sem dizer a versão, a que tem mais fichas
		if v.Image.ID == 0 && (image.Image == 0 || x.ID == image.Image && (image.Revision == 0 || x.Revision == image.Revision)) {
			v.Image = x.Image
		}
	}
	if v.Image.ID != 0 {
		build, why := a.mediaAgent(v.Image)
		if v.Problem = why; build == nil && why == "" {
			v.Problem = "o patchd não gera o pen drive deste tipo de imagem"
		}
		v.Where = whereFiles(v.Image)
		var join []string
		for _, o := range ready {
			switch {
			case keyOf(o) != packKey{v.Image.ID, v.Image.Revision}:
			case o.Serial == "":
				v.NoSerial = append(v.NoSerial, a.provisionRow(o))
			default:
				v.Rows = append(v.Rows, a.provisionRow(o))
				if v.Image.Kind == provision.KindWindows && v.Image.Answer.Domain != "" {
					join = append(join, winmedia.JoinCommand(v.Image.Answer.Domain, v.Image.Answer.Unit, o.Hostname))
				}
			}
		}
		v.Join = strings.Join(join, "\n")
		if v.Marked == nil && len(v.Rows) > maxPack { // as primeiras, para o número marcado ser um que dá
			v.Marked = map[int64]bool{}
			for _, x := range v.Rows[:maxPack] {
				v.Marked[x.ID] = true
			}
		}
	}
	a.render(w, r, status, "provisionamento-pendrive", v)
}

// packJoins separa os arquivos do djoin que vieram: de cada computador, o dele.
func packJoins(files []*multipart.FileHeader, orders []provision.Order, domain string) (map[int64][]byte, error) {
	out := map[int64][]byte{}
	for _, h := range files {
		f, err := h.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, winmedia.MaxJoinFile+1))
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(orders, func(o provision.Order) bool { return winmedia.CheckJoinFile(data, o.Hostname, domain) == nil })
		if i < 0 {
			return nil, fmt.Errorf("o arquivo %q não é o que o djoin grava para um dos computadores marcados, no domínio %s", texto.Clip(h.Filename, 80), domain)
		}
		out[orders[i].ID] = data
	}
	return out, nil
}

// provisionPackAction: POST /painel/provisionamento/pendrive (imagem, ficha=ID..., disco, quantos, dominio: os arquivos do djoin).
func (a *api) provisionPackAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	const limit = maxPack*winmedia.MaxJoinFile + 128<<10
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := parseUpload(r, limit); err != nil {
		http.Error(w, "formulário inválido, ou arquivos grandes demais: os do domínio têm poucos KB", http.StatusBadRequest)
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	files := r.MultipartForm.File["dominio"]
	var image packKey
	image.Image, _ = strconv.ParseInt(r.PostFormValue("imagem"), 10, 64)
	image.Revision, _ = strconv.Atoi(r.PostFormValue("versao"))
	wipe := r.PostFormValue("disco") == "apagar"
	marked := map[int64]bool{}
	for _, x := range r.PostForm["ficha"] {
		if id, _ := strconv.ParseInt(x, 10, 64); id > 0 {
			marked[id] = true
		}
	}
	refuse := func(why string) { a.renderPack(w, r, s, http.StatusUnprocessableEntity, image, marked, wipe, why) }
	typed, _ := strconv.Atoi(strings.TrimSpace(r.PostFormValue("quantos")))
	switch {
	case len(marked) == 0:
		refuse("Marque os computadores que vão neste pen drive.")
		return
	case len(marked) > maxPack:
		refuse(fmt.Sprintf("Cabem até %d computadores num pen drive, e você marcou %d.", maxPack, len(marked)))
		return
	case wipe && typed != len(marked):
		refuse(fmt.Sprintf("Para apagar os discos sem perguntar, escreva quantos computadores você marcou: são %d.", len(marked)))
		return
	}
	ready, err := a.packReady(r)
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	orders := slices.DeleteFunc(ready, func(o provision.Order) bool { return !marked[o.ID] })
	if len(orders) != len(marked) {
		refuse("Uma das fichas marcadas não está mais autorizada. Confira a lista e tente de novo.")
		return
	}
	if image.Revision == 0 { // uma página aberta antes de existirem revisões
		image.Revision = orders[0].ImageRevision
	}
	if slices.ContainsFunc(orders, func(o provision.Order) bool { return keyOf(o) != image }) {
		refuse("Um pen drive leva uma imagem só, na mesma revisão: marque computadores que recebem a mesma.")
		return
	}
	img, err := a.orderImage(r.Context(), orders[0])
	if err != nil {
		a.internalError(w, r, "ler a imagem", err)
		return
	}
	build, problem := a.mediaAgent(img)
	if build == nil {
		refuse("Não dá para gerar agora: " + cmp.Or(problem, "o patchd não gera o pen drive deste tipo de imagem") + ".")
		return
	}
	joins := map[int64][]byte{}
	if len(files) > 0 {
		if img.Kind != provision.KindWindows || img.Answer.Domain == "" {
			refuse("Esta imagem não diz o domínio.")
			return
		}
		if joins, err = packJoins(files, orders, img.Answer.Domain); err != nil {
			refuse("Nada foi gerado: " + err.Error() + ".")
			return
		}
	}

	win, lin := winmedia.Bench{At: a.now()}, linuxmedia.Bench{At: a.now()}
	drafts := make([]mediaDraft, len(orders))
	for i, o := range orders {
		if drafts[i], problem = a.draftMedia(o, img, wipe, joins[o.ID]); problem != "" {
			refuse(o.Hostname + ": " + problem + ".")
			return
		}
		if d := drafts[i]; d.windows != nil {
			win.Kits = append(win.Kits, *d.windows)
		} else {
			lin.Kits = append(lin.Kits, *d.linux)
		}
	}
	check, write := lin.Check, lin.Write
	if img.Kind == provision.KindWindows {
		check, write = win.Check, win.Write
	}
	if err := check(); err != nil {
		refuse("Nada foi gerado: " + err.Error() + ".")
		return
	}
	// O primeiro agente sai antes de qualquer coisa valer: se ele não se monta, os outros também não.
	first, err := build(drafts[0].token)
	if err != nil {
		a.internalError(w, r, "montar o agente do pen drive", err)
		return
	}
	for i, o := range orders {
		ok, err := a.mediaToken(r.Context(), o, drafts[i])
		if err != nil {
			a.internalError(w, r, "criar o token do pen drive", err)
			return
		}
		if !ok {
			refuse("A ficha de " + o.Hostname + " foi encerrada enquanto o pacote era montado. Tente de novo.")
			return
		}
	}
	names := make([]string, len(orders))
	for i, o := range orders {
		names[i] = o.Hostname
		a.audit(r, s, "provisionamento.pendrive", o.MachineID, texto.Clip(provisionAudit(o)+fmt.Sprintf(" · num pen drive para %d", len(orders))+map[bool]string{true: " · apaga o primeiro disco", false: " · o disco é escolhido na tela"}[wipe]+
			map[bool]string{true: " · entra no domínio " + img.Answer.Domain}[len(joins[o.ID]) > 0], 900))
	}
	a.logger.Info("pen drive de vários computadores baixado", "fichas", len(orders), "username", s.Username, "apaga_o_disco", wipe, "dominio", len(joins), "request_id", RequestID(r.Context()))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="pendrive-%d-computadores.zip"`, len(orders)))
	w.Header().Set("Cache-Control", "no-store")
	err = write(httpx.ExtendWrites(w, downloadIdle), func(i int) ([]byte, error) {
		if i == 0 {
			return first, nil
		}
		return build(drafts[i].token)
	})
	if err != nil {
		// O pacote já ia pela metade: cortar a conexão é o que faz o navegador dizer que o arquivo não chegou inteiro.
		a.logger.Warn("pen drive de vários computadores interrompido", "error", err, "request_id", RequestID(r.Context()))
		panic(http.ErrAbortHandler)
	}
}

func init() {
	template.Must(pages.New("provisionamento-pendrive").Parse(`{{template "topo" .}}
<header class="maq-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Um pacote só para os computadores que vão receber a mesma imagem. Cada um acha a própria ficha pelo número de série; quem não está na lista para antes de tocar no disco.</p></div></header>
{{template "pv-abas" (abasProvisionamento "inicio")}}
{{if not .Images}}<div class="card"><p class="vazio"><strong>Nenhum computador pode ser formatado agora.</strong> O pen drive sai depois de a formatação ser autorizada, em <a href="/painel/provisionamento/autorizar">Autorizar vários</a> ou na página de cada um.</p></div>{{else}}
{{$sel := .Image.ID}}{{$ver := .Image.Revision}}{{if gt (len .Images) 1}}<nav class="pv-imagem-de" aria-label="Imagem">{{range .Images}}<a href="?imagem={{.ID}}&amp;versao={{.Revision}}"{{if and (eq .ID $sel) (eq .Revision $ver)}} class="ativa" aria-current="page"{{end}}>{{template "pv-sistema" (eq .OS "linux")}}<span><b>{{.Name}}</b><small class="muted">revisão {{.Revision}} · {{.Ready}} {{if eq .Ready 1}}computador{{else}}computadores{{end}}</small></span></a>{{end}}</nav>{{end}}
{{if not .Image.ID}}<p class="muted">Escolha a imagem.</p>{{else if .Problem}}<div class="card"><h2>{{.Image.Name}}</h2><p class="aviso atencao">Não dá para gerar agora: {{.Problem}}.</p></div>{{else if not .Rows}}<div class="card"><h2>{{.Image.Name}}</h2><p class="vazio">Nenhuma ficha autorizada desta imagem tem o número de série.</p></div>{{else}}
<form class="formulario pv-pen pv-varios" method="post" action="/painel/provisionamento/pendrive" enctype="multipart/form-data"><input type="hidden" name="imagem" value="{{.Image.ID}}"><input type="hidden" name="versao" value="{{.Image.Revision}}">
<section class="card"><div class="card-cab"><h2>1. Quais computadores</h2><span class="muted">{{.Image.Name}}, revisão {{.Image.Revision}}</span></div>
<ul class="pv-marcar">{{range .Rows}}<li><label><input type="checkbox" name="ficha" value="{{.ID}}" aria-label="Levar {{.Hostname}}"{{if $.Checked .ID}} checked{{end}}><span class="pv-quem"><b>{{.Hostname}}</b><small class="muted">{{if .Tombo}}tombo {{.Tombo}} · {{end}}série {{.Serial}}</small></span><span class="pv-para">{{if .Place}}{{.Place}}{{else}}<span class="muted">sem destino na ficha</span>{{end}}<small class="muted">autorizado até {{.Expires}}</small></span></label><a href="{{.Href}}" aria-label="Ficha de {{.Hostname}}">Ficha</a></li>{{end}}</ul>
{{if gt (len .Rows) .Max}}<p class="muted">Cabem até {{.Max}} num pen drive: marque os outros no próximo.</p>{{end}}
{{if .NoSerial}}<p class="aviso atencao">Ficaram de fora, por não terem o número de série na ficha: {{range $i, $x := .NoSerial}}{{if $i}}, {{end}}<a href="{{$x.Href}}">{{$x.Hostname}}</a>{{end}}.</p>{{end}}</section>
<section class="card"><h2>2. O disco de cada um</h2>
<fieldset class="escolhas"><legend class="sr">O disco</legend><label class="opcao"><input type="radio" name="disco" value="escolher"{{if not .Wipe}} checked{{end}}><span>O técnico escolhe na tela<small>{{if .Image.Answer.Own}}A tela mostra os discos, e o escolhido é apagado inteiro.{{else}}O instalador mostra os discos e as partições.{{end}}</small></span></label><label class="opcao"><input type="radio" name="disco" value="apagar"{{if .Wipe}} checked{{end}}><span>Apagar o disco interno inteiro, sem perguntar<small>Só nos computadores marcados, e só no que tiver um disco só: com mais de um, a instalação para e avisa.</small></span></label></fieldset>
<div class="campo so-apagar"><label for="pk-quantos">Para apagar sem perguntar, escreva quantos computadores você marcou</label><input type="text" id="pk-quantos" name="quantos" inputmode="numeric" maxlength="3" autocomplete="off"></div>
{{if .Join}}<details class="pv-mais" id="dominio"><summary>Já entrar no domínio {{.Image.Answer.Domain}} (opcional)</summary><p class="muted">Num computador do domínio, com a conta de quem pode criar computadores nele, rode as linhas de uma vez e escolha aqui todos os arquivos que elas gravarem. O patchd acha de quem é cada um, e não guarda cópia.</p><pre class="comando copiar">{{.Join}}</pre>
<div class="campo"><label for="pk-dominio">Os arquivos do domínio</label><input type="file" id="pk-dominio" name="dominio" accept=".txt,.djoin" multiple><small class="muted">O computador que ficar sem o arquivo entra no domínio pelas mãos do técnico.</small></div></details>{{end}}</section>
<section class="card"><h2>3. Baixe, copie e ligue</h2><ol class="pv-passos"><li><b>Baixe os arquivos</b> dos computadores marcados.<p class="acoes"><button type="submit">Baixar os arquivos (.zip)</button></p><p class="muted">Guarde como uma senha: tem o token e a senha local de todos. Baixar de novo invalida o anterior, também o que saiu da página de cada um.</p></li>
<li><b>Ponha no pen drive.</b> {{.Where}} O LEIA-ME explica passo a passo. O mesmo pacote pode ir em vários pen drives, para fazer mais de um computador ao mesmo tempo.</li>
{{template "pv-boot" ""}}</ol></section></form>{{end}}{{end}}
{{template "fim"}}`))
}
