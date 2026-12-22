package userapp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/myspace"
	"github.com/tasantiago/patchd/internal/ui"
)

// "Liberar espaço" (docs/liberar-espaco.md): o que ocupa o disco na conta da pessoa. A leitura é da própria
// Central, com as permissões dela; nem o agente nem o servidor ficam sabendo. Nenhum documento se apaga
// por aqui: só a Lixeira e os temporários antigos, quando ela pede.

const (
	tabSpace   = "espaco"
	spaceFresh = 5 * time.Minute
	spaceLimit = 45 * time.Second
	trashAsk   = "lixeira"
)

// IcDisco: o disco com a fatia.
var IcDisco = ui.Icon(`<circle cx="12" cy="12" r="8"/><path d="M12 4v8l5.6 5.7"/>`)

type spaceState struct {
	report  *myspace.Report
	running bool
}

type spaceBar struct {
	Name, Size string
	Percent    int // da maior: a largura da barra
}

type spaceFile struct {
	N                      int
	Name, Dir, Size, Since string
}

type spacePage struct {
	Running                bool
	Free, Total            string
	Used                   int    // por cento
	Trash, Temp            string // vazio: nada a limpar
	TrashUnknown           bool
	AskTrash               bool
	Places                 []spaceBar
	Files                  []spaceFile
	Partial, NothingToMake bool
}

func spaceSize(n int64) string {
	switch gb := float64(n) / (1 << 30); {
	case gb >= 10:
		return fmt.Sprintf("%.0f GB", gb)
	case gb >= 1:
		return strings.Replace(fmt.Sprintf("%.1f GB", gb), ".", ",", 1)
	}
	return fmt.Sprintf("%d MB", n>>20)
}

// spaceNames: as pastas da conta com o nome que o sistema mostra.
var spaceNames = map[string]string{"downloads": "Downloads", "documents": "Documentos", "desktop": "Área de trabalho", "pictures": "Imagens", "videos": "Vídeos", "movies": "Vídeos",
	"music": "Músicas", "onedrive": "OneDrive", "saved games": "Jogos salvos", "contacts": "Contatos"}

func spaceName(dir string) string {
	if n := spaceNames[strings.ToLower(dir)]; n != "" {
		return n
	}
	return dir
}

// startScan começa a leitura, se não houver uma em andamento.
func (a *App) startScan() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.space.running {
		return
	}
	a.space.running = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), spaceLimit)
		defer cancel()
		r := a.Space.Scan(ctx)
		a.mu.Lock()
		a.space.report, a.space.running = &r, false
		a.mu.Unlock()
	}()
}

// dropScan esquece o retrato: o próximo é lido de novo.
func (a *App) dropScan() {
	a.mu.Lock()
	a.space.report = nil
	a.mu.Unlock()
}

func (a *App) spacePage(d *pageData, resp localapi.Response, q url.Values) {
	if d.Error != "" || resp.Catalog == nil || resp.Catalog.MyComputer == "" || a.Space == nil {
		if d.Tab == tabSpace && d.Error == "" {
			d.Tab = tabUpdates
		}
		return
	}
	d.Computer = append(d.Computer, tab{ID: tabSpace, Label: "Liberar espaço"})
	if d.Tab != tabSpace {
		return
	}
	a.mu.Lock()
	s := a.space
	a.mu.Unlock()
	if s.report == nil || !s.running && time.Since(s.report.At).Abs() > spaceFresh {
		a.startScan()
		d.Space = &spacePage{Running: true}
		return
	}
	r := s.report
	p := &spacePage{Partial: r.Partial, TrashUnknown: r.Trash < 0}
	if r.Total > 0 {
		p.Free, p.Total = spaceSize(int64(min(r.Free, 1<<60))), spaceSize(int64(min(r.Total, 1<<60))) // #nosec G115 -- cortado antes
		p.Used = int(100 - float64(r.Free)*100/float64(r.Total))
	}
	if r.Trash > 0 {
		p.Trash = spaceSize(r.Trash)
		p.AskTrash = q.Get("confirmar") == trashAsk
	}
	if r.Temp > 0 {
		p.Temp = spaceSize(r.Temp)
	}
	for _, x := range r.Places {
		p.Places = append(p.Places, spaceBar{Name: spaceName(x.Name), Size: spaceSize(x.Bytes), Percent: max(1, int(x.Bytes*100/max(r.Places[0].Bytes, 1)))})
	}
	for i, f := range r.Files {
		dir := filepath.Dir(f.Rel)
		first, rest, _ := strings.Cut(filepath.ToSlash(dir), "/")
		if first = spaceName(first); rest != "" {
			first += " › " + strings.ReplaceAll(rest, "/", " › ")
		}
		if dir == "." {
			first = "sua pasta"
		}
		p.Files = append(p.Files, spaceFile{N: i, Name: filepath.Base(f.Rel), Dir: first, Size: spaceSize(f.Bytes), Since: f.At.In(a.loc()).Format("02/01/2006")})
	}
	p.NothingToMake = p.Trash == "" && p.Temp == "" && !p.TrashUnknown
	d.Space = p
}

// spaceAction: POST espaco (acao: lixeira, temporarios, conferir ou abrir, com n).
func (a *App) spaceAction(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil || a.Space == nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	var f *flash
	switch r.PostForm.Get("acao") {
	case trashAsk:
		f = &flash{"sucesso", "A Lixeira está vazia."}
		if err := a.Space.EmptyTrash(); err != nil {
			f = &flash{"erro", "A Lixeira não esvaziou inteira. Tente pela área de trabalho: botão direito na Lixeira, Esvaziar."}
		}
		a.dropScan()
	case "temporarios":
		n, err := a.Space.CleanTemp(r.Context())
		f = &flash{"sucesso", "Temporários antigos limpos: " + spaceSize(n) + " a mais no disco."}
		if err != nil {
			f = &flash{"erro", "Não deu para limpar os temporários agora."}
		} else if n == 0 {
			f = &flash{"atencao", "Nada foi limpo: os temporários antigos estão em uso."}
		}
		a.dropScan()
	case "conferir":
		a.dropScan()
	case "abrir":
		n, err := strconv.Atoi(r.PostForm.Get("n"))
		a.mu.Lock()
		rep := a.space.report
		a.mu.Unlock()
		if err != nil || rep == nil || n < 0 || n >= len(rep.Files) {
			f = &flash{"atencao", "A lista mudou: confira de novo."}
			break
		}
		a.reveal(rep.Files[n].Path)
	default:
		http.Error(w, "ação inválida", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	a.flash = f
	a.mu.Unlock()
	http.Redirect(w, r, a.base()+"?aba="+tabSpace, http.StatusSeeOther)
}

func (a *App) reveal(path string) {
	if a.revealFile != nil {
		a.revealFile(path)
		return
	}
	RevealFile(path)
}

const spaceTmpl = `{{define "espaco"}}{{with .Space}}<section><h1>Liberar espaço</h1>
{{if .Running}}<p class="aviso andamento" role="status">Conferindo o que ocupa o disco. Leva alguns segundos, e esta página volta sozinha.</p></section>
{{else}}{{if .Total}}<p>Restam <b>{{.Free}}</b> de {{.Total}} neste computador.</p><meter class="espaco" min="0" max="100" low="80" high="90" optimum="0" value="{{.Used}}" aria-label="disco usado: {{.Used}}%">{{.Used}}%</meter>{{end}}
{{if .AskTrash}}<div class="confirma"><p><b>Esvaziar a Lixeira?</b> O que está nela sai de vez: não dá para recuperar.</p><div class="botoes"><form method="post" action="{{$.Base}}espaco"><button type="submit" name="acao" value="lixeira">Esvaziar ({{.Trash}})</button></form><a class="sec" href="{{$.Base}}?aba=espaco">Cancelar</a></div></div>{{end}}
{{if .NothingToMake}}<p class="nota">A Lixeira está vazia e não há temporários antigos para limpar.</p>
{{else}}<ul class="lista">{{if and .Trash (not .AskTrash)}}<li><div><strong>Lixeira</strong><span class="ver">{{.Trash}}</span><span class="det">O que você já apagou ainda ocupa espaço.</span></div><a class="btn" href="{{$.Base}}?aba=espaco&amp;confirmar=lixeira">Esvaziar</a></li>{{end}}
{{if .Temp}}<li><div><strong>Temporários antigos</strong><span class="ver">{{.Temp}}</span><span class="det">Sobras de programas, com mais de uma semana. Nenhum documento seu.</span></div><form method="post" action="{{$.Base}}espaco"><button type="submit" name="acao" value="temporarios">Limpar</button></form></li>{{end}}
{{if .TrashUnknown}}<li><div><strong>Lixeira</strong><span class="det">O sistema não deixa ver daqui. Esvazie pela área de trabalho.</span></div></li>{{end}}</ul>{{end}}
</section>
{{if .Files}}<section><h2>Os seus maiores arquivos</h2><p class="nota">Nada aqui é apagado. Abra a pasta e decida: guarde na rede, no OneDrive ou apague o que não usa.</p><ul class="lista">{{range .Files}}<li><div><strong>{{.Name}}</strong><span class="ver">{{.Size}} · {{.Dir}}</span><span class="det">mudou em {{.Since}}</span></div><form method="post" action="{{$.Base}}espaco"><input type="hidden" name="n" value="{{.N}}"><button class="sec" type="submit" name="acao" value="abrir" aria-label="Abrir a pasta de {{.Name}}">Abrir a pasta</button></form></li>{{end}}</ul></section>{{end}}
{{if .Places}}<section><h2>Onde está o espaço</h2><ul class="fatias">{{range .Places}}<li><span>{{.Name}}</span><meter min="0" max="100" value="{{.Percent}}" aria-hidden="true"></meter><b>{{.Size}}</b></li>{{end}}</ul></section>{{end}}
<section><p class="nota">{{if .Partial}}São muitos arquivos: a conta parou antes do fim, e pode haver mais. {{end}}Só você vê esta página, e nada dela é enviado. Os arquivos que estão só na nuvem não contam.</p>
<form method="post" action="{{$.Base}}espaco"><button class="sec" type="submit" name="acao" value="conferir">Conferir de novo</button></form></section>{{end}}{{end}}{{end}}`
