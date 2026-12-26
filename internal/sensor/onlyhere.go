package sensor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/bait"
	"github.com/tasantiago/patchd/internal/certs"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// "Antes de formatar" (jobs.SensorOnlyHere, docs/antes-de-formatar.md): o que só existe neste computador e se perde quando ele é formatado ou
// trocado. Só nomes de pasta, tamanhos, quantidades e datas: nenhum arquivo é aberto, nenhum atalho é seguido e nada na rede é lido. Dos
// arquivos, só saem o caminho do correio guardado fora do servidor (.pst) e o dos bancos do Access e do Firebird, que ninguém lembra de copiar.

const (
	onlyHereTime  = 3 * time.Minute
	onlyHereFiles = 1_500_000 // arquivos olhados, somados
	onlyHereNames = 40        // .pst e bancos citados, de cada um
)

// Root é uma pasta fora das contas onde alguém pode ter guardado arquivo: a raiz de um disco, ou uma pasta de dados do sistema.
type Root struct {
	Path string
	// Skip: o que há nela e é do sistema (em minúsculas). Whole: a pasta inteira é um item só, sem abrir em subpastas.
	Skip  []string
	Whole bool
	Note  string // "outro disco: formatar o do sistema não o apaga"
}

type hereFile struct {
	path  string
	bytes int64
	at    time.Time
}

// tally soma uma pasta.
type tally struct {
	files, cloud  int
	bytes         int64
	last          time.Time
	mail, bases   []hereFile
	denied, extra bool // sem permissão; parou no limite
}

type hereWalk struct {
	s     Sensors
	left  int
	ended bool
}

// noise: o que está em toda pasta e ninguém sente falta.
func noiseFile(name string) bool {
	n := strings.ToLower(name)
	return n == "desktop.ini" || n == "thumbs.db" || n == ".ds_store" || strings.HasSuffix(n, ".lnk") || strings.HasSuffix(n, ".url") || strings.HasPrefix(n, "~$") || strings.HasPrefix(n, "ntuser.")
}

func (w *hereWalk) add(t *tally, path string, info fs.FileInfo) {
	if noiseFile(info.Name()) {
		return
	}
	if w.s.Remote != nil && w.s.Remote(info) {
		t.cloud++
		return
	}
	t.files++
	t.bytes += info.Size()
	if at := info.ModTime(); at.After(t.last) {
		t.last = at
	}
	f := hereFile{path, info.Size(), info.ModTime()}
	switch strings.ToLower(filepath.Ext(info.Name())) {
	case ".pst":
		t.mail = append(t.mail, f)
	case ".mdb", ".accdb", ".fdb", ".gdb":
		t.bases = append(t.bases, f)
	}
}

// away: path é outro sistema de arquivos montado dentro de base, e não mora neste computador.
func (w *hereWalk) away(path, base string) bool {
	return w.s.Mount != nil && w.s.Local != nil && w.s.Mount(path, base) && !w.s.Local(path)
}

// walk soma dir e o que há dentro, sem seguir link nem sair para outro sistema de arquivos.
func (w *hereWalk) walk(ctx context.Context, dir string) (t tally) {
	if w.s.Local != nil && !w.s.Local(dir) {
		return t
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if w.ended = w.ended || ctx.Err() != nil || w.left <= 0; w.ended {
			t.extra = true
			return filepath.SkipAll
		}
		if err != nil {
			t.denied = t.denied || errors.Is(err, fs.ErrPermission)
			return nil // sem permissão, ou sumiu no meio: segue
		}
		if d.IsDir() {
			if !plain(d.Type()) || p != dir && w.away(p, dir) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		w.left--
		if info, err := d.Info(); err == nil {
			w.add(&t, p, info)
		}
		return nil
	})
	return t
}

func (t tally) note(more ...string) string {
	var out []string
	if !t.last.IsZero() {
		out = append(out, "o mais novo é de "+t.last.Format("02/01/2006"))
	}
	if t.cloud > 0 {
		out = append(out, fmt.Sprintf("mais %d só na nuvem", t.cloud))
	}
	if t.extra {
		out = append(out, "contagem parcial")
	}
	if t.denied {
		out = append(out, "não deu para ler tudo")
	}
	for _, m := range more {
		if m != "" {
			out = append(out, m)
		}
	}
	return strings.Join(out, "; ")
}

func (t tally) item(key, name, user, path string, more ...string) protocol.AnswerItem {
	return protocol.AnswerItem{Key: key, Name: name, User: user, Where: path, Version: strconv.FormatInt(t.bytes, 10), Source: strconv.Itoa(t.files), Note: t.note(more...)}
}

// systemHome: dentro da conta, o que é do sistema e dos programas. O correio, que fica ali, é procurado à parte.
func systemHome(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, ".") || strings.HasPrefix(n, "$") || strings.HasPrefix(n, "patchd-isca-") || n == bait.Folder || slices.Contains([]string{"appdata", "library", "snap", "links", "searches", "saved games", "contacts", "intelgraphicsprofiles", "microsoftedgebackups"}, n)
}

// mailDirs: onde o Outlook guarda o arquivo local quando ninguém escolhe outro lugar.
var mailDirs = [][]string{{"AppData", "Local", "Microsoft", "Outlook"}, {"AppData", "Roaming", "Microsoft", "Outlook"}}

func (s Sensors) onlyHere(ctx context.Context, now time.Time) jobs.QueryAnswer {
	if s.Profiles == nil {
		return jobs.QueryAnswer{Value: NotApplicable}
	}
	ctx, cancel := context.WithTimeout(ctx, onlyHereTime)
	defer cancel()
	list, err := s.Profiles()
	if err != nil {
		return jobs.QueryAnswer{Value: "erro ao listar", Extra: "as contas deste computador: " + err.Error()}
	}
	w := &hereWalk{s: s, left: onlyHereFiles}
	var items []protocol.AnswerItem
	var denied []string
	named := func(user string, t tally) {
		for key, l := range map[string][]hereFile{jobs.HereMail: t.mail, jobs.HereBase: t.bases} {
			slices.SortFunc(l, func(a, b hereFile) int { return cmp.Or(cmp.Compare(b.bytes, a.bytes), cmp.Compare(a.path, b.path)) })
			for _, f := range l[:min(len(l), onlyHereNames)] {
				items = append(items, protocol.AnswerItem{Key: key, Name: filepath.Base(f.path), User: user, Where: f.path, Version: strconv.FormatInt(f.bytes, 10), Source: "1", Note: "mexido em " + f.at.Format("02/01/2006")})
			}
		}
	}
	for _, p := range list[:min(len(list), maxProfiles)] {
		if w.ended {
			break
		}
		if _, err := os.Lstat(p.Home); errors.Is(err, fs.ErrNotExist) { // #nosec G703 -- a pasta que o sistema diz ser da conta; só leitura
			continue
		}
		if s.Local != nil && !s.Local(p.Home) {
			items = append(items, protocol.AnswerItem{Key: jobs.HereRemote, Name: "A pasta desta conta mora na rede", User: p.User, Where: p.Home})
			continue
		}
		entries, err := os.ReadDir(p.Home)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				denied = append(denied, p.User)
			}
			continue
		}
		var loose tally
		for _, e := range entries {
			path := filepath.Join(p.Home, e.Name())
			switch {
			case e.IsDir() && plain(e.Type()) && !systemHome(e.Name()):
				t := w.walk(ctx, path)
				if t.files+t.cloud > 0 || t.denied {
					more := ""
					if strings.HasPrefix(strings.ToLower(e.Name()), "onedrive") {
						more = "pasta do OneDrive: confira se ele terminou de sincronizar"
					}
					items = append(items, t.item(jobs.HereFolder, e.Name(), p.User, path, more))
				}
				named(p.User, t)
			case e.Type().IsRegular() && !strings.HasPrefix(e.Name(), "."):
				if info, err := e.Info(); err == nil {
					w.add(&loose, path, info)
				}
			}
		}
		if loose.files > 0 {
			items = append(items, loose.item(jobs.HereFolder, "(soltos na pasta da conta)", p.User, p.Home))
			named(p.User, loose)
		}
		for _, rel := range mailDirs {
			if dir, info, err := descend(p.Home, rel...); err == nil && info.IsDir() {
				named(p.User, tally{mail: w.walk(ctx, dir).mail})
			}
		}
	}
	if s.Roots != nil {
		for _, r := range s.Roots() {
			items = append(items, w.root(ctx, r, named)...)
		}
	}
	if s.Certs != nil {
		if l, err := s.Certs(ctx, now); err == nil {
			for _, c := range certs.Current(l) {
				if c.Person != "" && c.Until.After(now) {
					items = append(items, protocol.AnswerItem{Key: jobs.HereCert, Name: c.Name, User: c.Person, Where: c.Issuer, Note: "vale até " + c.Until.Format("02/01/2006")})
				}
			}
		}
	}
	out := jobs.QueryAnswer{Items: items, Value: jobs.HereSome}
	if len(items) == 0 {
		out.Value = jobs.HereNone
	}
	var extra []string
	if w.ended {
		extra = append(extra, "a leitura parou no limite de tempo: pode haver mais")
	}
	if len(denied) > 0 {
		extra = append(extra, "sem permissão para ler a pasta de "+strings.Join(denied, ", "))
	}
	out.Extra = strings.Join(extra, "; ")
	return out
}

// root olha uma pasta fora das contas.
func (w *hereWalk) root(ctx context.Context, r Root, named func(string, tally)) (items []protocol.AnswerItem) {
	if w.ended || w.s.Local != nil && !w.s.Local(r.Path) {
		return nil
	}
	if r.Whole {
		if info, err := os.Lstat(r.Path); err != nil || !info.IsDir() || !plain(info.Mode()) {
			return nil
		}
		if t := w.walk(ctx, r.Path); t.files > 0 {
			items = append(items, t.item(jobs.HereRoot, r.Path, "", r.Path, r.Note))
			named("", t)
		}
		return items
	}
	entries, err := os.ReadDir(r.Path)
	if err != nil {
		return nil
	}
	var loose tally
	for _, e := range entries {
		n, path := strings.ToLower(e.Name()), filepath.Join(r.Path, e.Name())
		if strings.HasPrefix(n, "$") || strings.HasPrefix(n, ".") || slices.Contains(r.Skip, n) {
			continue
		}
		if e.IsDir() && plain(e.Type()) {
			if w.away(path, r.Path) {
				continue
			}
			if t := w.walk(ctx, path); t.files > 0 {
				items = append(items, t.item(jobs.HereRoot, path, "", path, r.Note))
				named("", t)
			}
		} else if e.Type().IsRegular() && !strings.HasSuffix(n, ".sys") && !strings.HasSuffix(n, ".log") && !strings.HasSuffix(n, ".tmp") {
			if info, err := e.Info(); err == nil {
				w.add(&loose, path, info)
			}
		}
	}
	if loose.files > 0 {
		items = append(items, loose.item(jobs.HereRoot, "(soltos em "+r.Path+")", "", r.Path, r.Note))
		named("", loose)
	}
	return items
}
