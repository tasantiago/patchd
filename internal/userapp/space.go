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
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/myspace"
	"github.com/tasantiago/patchd/internal/ui"
)

// "Liberar espaço" (docs/liberar-espaco.md): o que ocupa o disco na conta da pessoa. A leitura é da própria
// Central, com as permissões dela; nem o agente nem o servidor ficam sabendo. Nenhum documento se apaga
// por aqui: só a Lixeira e os temporários antigos, quando ela pede.

const (
	tabSpace     = "espaco"
	spaceFresh   = 5 * time.Minute
	spaceLimit   = 45 * time.Second
	trashAsk     = "lixeira"
	spacePreview = 5 // as demais linhas ficam em Ver mais
)

// IcDisco: o disco com a fatia.
var IcDisco = ui.Icon(`<circle cx="12" cy="12" r="8"/><path d="M12 4v8l5.6 5.7"/>`)

type spaceState struct {
	report  *myspace.Report
	running bool
}

type spaceBar struct {
	Name, Size, Kind string
	Percent          int // da maior: a largura da barra
}

type spaceFile struct {
	N                      int
	Name, Dir, Size, Since string
	Base, Kind             string
}

// Preserve a extensão e o final que distingue os arquivos de uma mesma série.
// O nome completo continua acessível pelo teclado e pelo toque.
func (f spaceFile) ShortName() string {
	if utf8.RuneCountInString(f.Name) <= 42 {
		return ""
	}
	name := []rune(f.Name)
	return string(name[:20]) + "…" + string(name[len(name)-14:])
}

type spacePage struct {
	Running                bool
	Free, Total, Occupied  string
	Used                   int    // por cento
	Trash, Temp            string // vazio: nada a limpar
	TrashUnknown           bool
	AskTrash               bool
	Places, MorePlaces     []spaceBar
	Files, MoreFiles       []spaceFile
	ShowFiles              bool
	Partial, NothingToMake bool
}

func spaceSize(n int64) string {
	switch gb := float64(n) / (1 << 30); {
	case n > 0 && n < 1<<20:
		return "< 1 MB"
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

// O ícone identifica o tipo sem abrir o arquivo ou consultar o sistema.
func spaceFileKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".7z", ".rar", ".tar", ".gz", ".xz", ".bz2", ".zst":
		return "compactado"
	case ".exe", ".msi", ".dmg", ".pkg", ".deb", ".rpm", ".iso":
		return "pacote"
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic", ".tiff", ".svg":
		return "imagem"
	case ".mp4", ".mov", ".mkv", ".avi", ".webm", ".wmv", ".m4v":
		return "video"
	case ".wav", ".flac", ".mp3", ".m4a", ".ogg":
		return "audio"
	case ".pdf":
		return "pdf"
	}
	return "arquivo"
}

// O nome da pasta vem do disco. Só os valores conhecidos viram classes de CSS.
func spaceFolderKind(name string) string {
	switch name {
	case "Downloads":
		return "download"
	case "Imagens":
		return "imagem"
	case "Vídeos":
		return "video"
	case "Músicas":
		return "audio"
	case "Documentos":
		return "arquivo"
	case "Área de trabalho":
		return "desktop"
	}
	return "pasta"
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
	if s.running || s.report == nil || time.Since(s.report.At).Abs() > spaceFresh {
		a.startScan()
		d.Space = &spacePage{Running: true}
		return
	}
	r := s.report
	p := &spacePage{Partial: r.Partial, TrashUnknown: r.Trash < 0}
	d.Checked = r.At.In(a.loc()).Format("02/01 15:04")
	if r.Total > 0 && r.Free <= r.Total {
		diskSize := func(n uint64) string {
			return spaceSize(int64(min(n, 1<<60))) // #nosec G115 -- cortado antes
		}
		p.Free, p.Total, p.Occupied = diskSize(r.Free), diskSize(r.Total), diskSize(r.Total-r.Free)
		p.Used = int(float64(r.Total-r.Free) * 100 / float64(r.Total))
	}
	if r.Trash > 0 {
		p.Trash = spaceSize(r.Trash)
		p.AskTrash = q.Get("confirmar") == trashAsk
	}
	if r.Temp > 0 {
		p.Temp = spaceSize(r.Temp)
	}
	for _, x := range r.Places {
		name := spaceName(x.Name)
		percent := int(100 * float64(x.Bytes) / float64(max(r.Places[0].Bytes, 1)))
		p.Places = append(p.Places, spaceBar{Name: name, Kind: spaceFolderKind(name), Size: spaceSize(x.Bytes), Percent: max(1, percent)})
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
		name := filepath.Base(f.Rel)
		p.Files = append(p.Files, spaceFile{N: i, Base: d.Base, Name: name, Kind: spaceFileKind(name),
			Dir: first, Size: spaceSize(f.Bytes), Since: f.At.In(a.loc()).Format("02/01/2006")})
	}
	if len(p.Files) > spacePreview {
		p.Files, p.MoreFiles = p.Files[:spacePreview], p.Files[spacePreview:]
		p.ShowFiles = q.Get("arquivos") == "todos"
	}
	if len(p.Places) > spacePreview {
		p.Places, p.MorePlaces = p.Places[:spacePreview], p.Places[spacePreview:]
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
	back := a.base() + "?aba=" + tabSpace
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
		if n >= spacePreview {
			back += "&arquivos=todos#arquivo-" + strconv.Itoa(n)
		}
	default:
		http.Error(w, "ação inválida", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	a.flash = f
	a.mu.Unlock()
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func (a *App) reveal(path string) {
	if a.revealFile != nil {
		a.revealFile(path)
		return
	}
	RevealFile(path)
}
