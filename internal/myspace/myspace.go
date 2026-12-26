// Package myspace mostra à pessoa o que ocupa o disco na conta dela (docs/liberar-espaco.md): as pastas,
// os maiores arquivos, a Lixeira e os temporários. Roda na Central, com as permissões dela, e nada sai do
// computador. Só apaga o que ela pedir, e só da Lixeira e dos temporários antigos: nunca um documento.
package myspace

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// TempAge: um temporário mais novo que isto pode estar em uso.
	TempAge = 7 * 24 * time.Hour
	// maxFiles: uma conta com mais arquivos que isto é lida em parte.
	maxFiles = 400_000
	// bigFile: abaixo disto, um arquivo não faz diferença na lista.
	bigFile = 50 << 20
	topN    = 10
)

// Place é uma pasta da conta e quanto ela ocupa.
type Place struct {
	Name  string
	Bytes int64
}

// File é um arquivo grande.
type File struct {
	Path  string // completo
	Rel   string // a partir da pasta da conta
	Bytes int64
	At    time.Time
}

// Report é o retrato do espaço.
type Report struct {
	At          time.Time
	Free, Total uint64 // o disco da conta
	Places      []Place
	Files       []File
	Trash       int64 // -1: não dá para saber
	Temp        int64 // só o que dá para limpar
	Partial     bool  // parou no meio: há mais do que aparece
}

// Reader sabe onde olhar. Os campos são trocados nos testes.
type Reader struct {
	Home, Temp string
	Now        func() time.Time
	Disk       func(dir string) (free, total uint64, err error)
	TrashSize  func() (int64, error)
	EmptyTrash func() error
	// Remote: o arquivo está só na nuvem (o OneDrive "sob demanda"): aparece na pasta e não ocupa o disco.
	Remote func(fs.FileInfo) bool
	Bytes  func(fs.FileInfo) int64
}

// New lê a conta de quem roda.
func New() (*Reader, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	// O Windows costuma dar o TEMP com o nome curto (C:\\Users\\ANASOU~1\\...): sem o nome inteiro, a pasta não
	// pareceria estar dentro da conta.
	return &Reader{Home: longPath(home), Temp: longPath(os.TempDir()), Now: time.Now, Disk: diskSpace, TrashSize: trashSize, EmptyTrash: emptyTrash, Remote: RemoteOnly,
		Bytes: func(i fs.FileInfo) int64 { return i.Size() }}, nil
}

func longPath(p string) string {
	if q, err := filepath.EvalSymlinks(p); err == nil {
		return q
	}
	return p
}

// hidden: a pasta do sistema ou dos programas dentro da conta. A pessoa não arruma isso, e apagar ali
// quebra programa.
func hidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$") || slices.Contains([]string{"appdata", "library", "snap", "ntuser.dat"}, strings.ToLower(name))
}

// Scan lê a conta até o fim ou até ctx acabar (Partial).
func (r *Reader) Scan(ctx context.Context) Report {
	out := Report{At: r.Now(), Trash: -1}
	out.Free, out.Total, _ = r.Disk(r.Home)
	if n, err := r.TrashSize(); err == nil {
		out.Trash = n
	}
	out.Temp = r.oldTemp(ctx, nil)
	entries, err := os.ReadDir(r.Home)
	if err != nil {
		out.Partial = true
		return out
	}
	files := 0
	for _, e := range entries {
		if hidden(e.Name()) || e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		place := Place{Name: e.Name()}
		err := filepath.WalkDir(filepath.Join(r.Home, e.Name()), func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil || files > maxFiles {
				out.Partial = true
				return filepath.SkipAll
			}
			if err != nil { // sem permissão, ou sumiu: segue
				return nil
			}
			if !d.Type().IsRegular() {
				return nil // pastas entram; atalhos e junções não são seguidos
			}
			files++
			i, err := d.Info()
			if err != nil || r.Remote(i) {
				return nil
			}
			n := r.Bytes(i)
			place.Bytes += n
			if n >= bigFile && (len(out.Files) < topN || n > out.Files[len(out.Files)-1].Bytes) {
				rel, _ := filepath.Rel(r.Home, p)
				out.Files = append(out.Files, File{Path: p, Rel: rel, Bytes: n, At: i.ModTime()})
				slices.SortStableFunc(out.Files, func(a, b File) int { return int(min(max(b.Bytes-a.Bytes, -1), 1)) })
				out.Files = out.Files[:min(len(out.Files), topN)]
			}
			return nil
		})
		if err != nil {
			out.Partial = true
		}
		if place.Bytes > 0 && e.IsDir() {
			out.Places = append(out.Places, place)
		}
	}
	slices.SortStableFunc(out.Places, func(a, b Place) int { return int(min(max(b.Bytes-a.Bytes, -1), 1)) })
	out.Places = out.Places[:min(len(out.Places), topN)]
	return out
}

// oldTemp soma os temporários da conta mais velhos que TempAge, e os apaga se remove não for nil.
func (r *Reader) oldTemp(ctx context.Context, remove func(rel string) error) (total int64) {
	if !r.ownTemp() {
		return 0
	}
	cut := r.Now().Add(-TempAge)
	_ = filepath.WalkDir(r.Temp, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		i, err := d.Info()
		if err != nil || i.ModTime().After(cut) {
			return nil
		}
		rel, err := filepath.Rel(r.Temp, p)
		if err != nil || remove != nil && remove(rel) != nil {
			return nil // em uso, ou de outra conta: fica
		}
		total += r.Bytes(i)
		return nil
	})
	return total
}

// ownTemp: a pasta temporária é só desta conta? O /tmp do Linux é de todos: não se mexe.
func (r *Reader) ownTemp() bool {
	if r.Temp == "" || !filepath.IsAbs(r.Temp) || filepath.Clean(r.Temp) == filepath.Clean(r.Home) {
		return false
	}
	rel, err := filepath.Rel(r.Home, r.Temp)
	return err == nil && filepath.IsLocal(rel) && rel != "."
}

// CleanTemp apaga os temporários antigos da conta e devolve quanto liberou. A pasta fica aberta por
// os.Root: nem um atalho trocado no meio leva a exclusão para fora dela.
func (r *Reader) CleanTemp(ctx context.Context) (int64, error) {
	if !r.ownTemp() {
		return 0, nil
	}
	root, err := os.OpenRoot(r.Temp)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	return r.oldTemp(ctx, root.Remove), nil
}
