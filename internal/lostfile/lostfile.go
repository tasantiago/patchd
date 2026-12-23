// Package lostfile procura o arquivo que a pessoa não acha, para o "Não acho um arquivo" da Central
// (docs/resolver.md): na Lixeira, nos rascunhos que o Office e o LibreOffice guardam, entre os últimos abertos e, pelo
// nome, nas pastas dela. Só lê nomes, lugares e datas, com a conta da própria pessoa: nenhum arquivo é aberto, e nada
// sai do computador.
package lostfile

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/texto"
)

// Kind é onde o arquivo foi achado.
type Kind string

const (
	Trash  Kind = "lixeira"
	Draft  Kind = "rascunho" // o que o Office guardou de um documento fechado sem salvar
	Opened Kind = "aberto"
	Found  Kind = "achado" // pelo nome, nas pastas da pessoa
)

// File é um arquivo que pode ser o procurado.
type File struct {
	Kind   Kind
	Name   string
	Folder string    // onde está, ou estava, como a pessoa reconhece
	Path   string    // para mostrar na pasta; vazio na Lixeira e quando não está mais lá
	At     time.Time // quando foi aberto, apagado ou gravado
	Gone   bool      // foi aberto, e não está mais lá
	Away   bool      // o pen drive, ou o disco, em que estava não está ligado agora
	Temp   bool      // foi aberto de dentro do e-mail ou do navegador: a pasta é temporária, e some
}

// Result é o que se achou.
type Result struct {
	Files    []File
	TrashOK  bool // deu para olhar a Lixeira
	OpenedOK bool // o sistema guarda, e diz, o que foi aberto
	Searched bool // procurou o nome nas pastas da pessoa
	Stopped  bool // a busca pelo nome não chegou ao fim
}

// ErrUnsupported: este sistema não sabe mostrar.
var ErrUnsupported = errors.New("não dá para abrir a pasta por aqui")

const (
	trashFor   = 30 * 24 * time.Hour
	draftFor   = 30 * 24 * time.Hour
	openedFor  = 30 * 24 * time.Hour
	maxEach    = 8
	maxOpened  = 12
	maxEntries = 300_000          // o que a busca pelo nome olha
	searchTime = 10 * time.Second // e por quanto tempo
	maxListed  = 5000             // arquivos lidos numa pasta de lixeira ou de recentes
)

// folder é uma pasta da pessoa, com o nome que ela vê.
type folder struct{ label, path string }

// place é o que cada sistema sabe dizer; os testes põem um de mentira.
type place struct {
	folders []folder
	trash   func(ctx context.Context) ([]File, error)
	opened  func(ctx context.Context) ([]File, error)
	drafts  []string                          // padrões das pastas de rascunho
	remote  func(path string) bool            // o arquivo está na rede: não se confere se existe, para não esperar o servidor
	away    func(path string, err error) bool // o arquivo não foi achado (err) porque o disco dele não está ligado
	same    func(a, b string) bool            // o mesmo caminho
	temp    []string                          // pedaços de caminho das pastas temporárias, em minúsculas
}

// Look procura. words é o que a pessoa lembra do nome; vazio: só o que é recente.
func Look(ctx context.Context, words string, now time.Time) Result {
	return here().look(ctx, words, now)
}

func (p place) look(ctx context.Context, words string, now time.Time) (r Result) {
	want := strings.Fields(fold(words))
	match := func(name string) bool {
		n := fold(name)
		return !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(n, w) })
	}
	take := func(l []File, since time.Duration, limit int) {
		slices.SortStableFunc(l, func(a, b File) int { return b.At.Compare(a.At) })
		n := 0
		for _, f := range l {
			if n == limit || !match(f.Name) || len(want) == 0 && now.Sub(f.At) > since {
				continue
			}
			f.Name = texto.Clip(texto.Clean(f.Name), 200)
			f.Folder = p.label(f.Folder)
			r.Files = append(r.Files, f)
			n++
		}
	}
	if p.trash != nil {
		l, err := p.trash(ctx)
		r.TrashOK = err == nil
		take(l, trashFor, maxEach)
	}
	take(p.draftFiles(), draftFor, maxEach)
	if p.opened != nil {
		l, err := p.opened(ctx)
		r.OpenedOK = err == nil
		take(p.known(l), openedFor, maxOpened)
	}
	if len(want) > 0 && len(p.folders) > 0 {
		r.Searched = true
		l, all := p.search(ctx, match)
		r.Stopped = !all
		l = slices.DeleteFunc(l, func(f File) bool {
			return slices.ContainsFunc(r.Files, func(o File) bool { return o.Path != "" && p.same(o.Path, f.Path) })
		})
		take(l, 0, maxEach)
	}
	return r
}

// known confere, dos abertos, quais ainda estão no lugar; as pastas saem, e o repetido também.
func (p place) known(l []File) (out []File) {
	slices.SortStableFunc(l, func(a, b File) int { return b.At.Compare(a.At) })
	for _, f := range l {
		if len(out) >= 4*maxOpened && len(l) > maxListed || slices.ContainsFunc(out, func(o File) bool { return p.same(o.Folder+o.Name, f.Folder+f.Name) }) {
			continue
		}
		low := strings.ToLower(f.Folder) + string(filepath.Separator)
		f.Temp = slices.ContainsFunc(p.temp, func(t string) bool { return strings.Contains(low, t) })
		if !p.remote(f.Path) {
			fi, err := os.Stat(f.Path) // #nosec G304 G703 -- só confere se existe, com a conta da própria pessoa
			if err == nil && fi.IsDir() {
				continue
			}
			switch {
			case err != nil && p.away(f.Path, err):
				f.Away, f.Path = true, ""
			case errors.Is(err, fs.ErrNotExist):
				f.Gone, f.Path = true, ""
			}
		}
		out = append(out, f)
	}
	return out
}

func (p place) draftFiles() (out []File) {
	for _, pat := range p.drafts {
		l, _ := filepath.Glob(pat)
		for _, path := range l[:min(len(l), maxListed)] {
			if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
				out = append(out, File{Kind: Draft, Name: filepath.Base(path), Folder: filepath.Dir(path), Path: path, At: fi.ModTime()})
			}
		}
	}
	return out
}

// search anda pelas pastas da pessoa. all falso: parou no prazo, ou havia arquivos demais.
func (p place) search(ctx context.Context, match func(string) bool) (out []File, all bool) {
	ctx, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	seen := 0
	for i, root := range p.folders {
		if slices.ContainsFunc(p.folders[:i], func(o folder) bool { return p.same(o.path, root.path) }) {
			continue
		}
		err := filepath.WalkDir(root.path, func(path string, d fs.DirEntry, err error) error {
			if seen++; ctx.Err() != nil || seen > maxEntries {
				return fs.SkipAll
			}
			if err != nil {
				return nil // uma pasta sem acesso não para a busca
			}
			if d.IsDir() {
				if n := d.Name(); path != root.path && (strings.HasPrefix(n, ".") || n == "node_modules" || slices.ContainsFunc(p.folders, func(o folder) bool { return p.same(o.path, path) })) {
					return fs.SkipDir // a pasta que está na lista é vista na vez dela
				}
				return nil
			}
			if !match(d.Name()) || strings.HasPrefix(d.Name(), "~$") || strings.EqualFold(d.Name(), "desktop.ini") {
				return nil
			}
			if fi, err := d.Info(); err == nil {
				out = append(out, File{Kind: Found, Name: d.Name(), Folder: filepath.Dir(path), Path: path, At: fi.ModTime()})
			}
			return nil
		})
		if err != nil {
			return out, false
		}
		if ctx.Err() != nil || seen > maxEntries {
			return out, false
		}
	}
	return out, true
}

// label troca o começo do caminho pelo nome que a pessoa vê: "Documentos › 2026".
func (p place) label(dir string) string {
	best := folder{}
	for _, f := range p.folders {
		if len(f.path) > len(best.path) && (p.same(dir, f.path) || len(dir) > len(f.path) && p.same(dir[:len(f.path)], f.path) && os.IsPathSeparator(dir[len(f.path)])) {
			best = f
		}
	}
	s := dir
	if best.path != "" {
		s = best.label
		for _, x := range strings.FieldsFunc(dir[len(best.path):], func(r rune) bool { return r == filepath.Separator || r == '/' }) {
			s += " › " + x
		}
	}
	return texto.Clip(texto.Clean(s), 300)
}

var noAccent = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c")

func fold(s string) string { return noAccent.Replace(strings.ToLower(s)) }

// split separa o nome da pasta num caminho do Windows, seja qual for o sistema que lê.
func split(path string) (dir, name string) {
	path = strings.TrimRight(path, `\/`)
	i := strings.LastIndexAny(path, `\/`)
	if i < 0 {
		return "", path
	}
	return cmp.Or(path[:i], path[:i+1]), path[i+1:]
}
