package lostfile

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func here() place {
	home, _ := os.UserHomeDir()
	if !filepath.IsAbs(home) {
		return place{remote: func(string) bool { return false }, away: unplugged, same: func(a, b string) bool { return a == b }}
	}
	p := place{trash: trashInfos, opened: recentlyUsed, away: unplugged, same: func(a, b string) bool { return a == b },
		remote: func(path string) bool { return strings.Contains(path, "/gvfs/") }, // a pasta de rede aberta pelo gerenciador
		temp:   []string{"/tmp/", "/.cache/"},
		drafts: []string{filepath.Join(home, ".config/libreoffice/4/user/backup/*")}}
	dirs := userDirs(home)
	for _, f := range []struct{ label, key string }{{"Área de Trabalho", "XDG_DESKTOP_DIR"}, {"Documentos", "XDG_DOCUMENTS_DIR"}, {"Downloads", "XDG_DOWNLOAD_DIR"}, {"Imagens", "XDG_PICTURES_DIR"}} {
		if d := dirs[f.key]; filepath.IsAbs(d) && d != home {
			p.folders = append(p.folders, folder{f.label, filepath.Clean(d)})
		}
	}
	if len(p.folders) == 0 {
		p.folders = []folder{{"Pasta pessoal", home}}
	}
	return p
}

// unplugged: o arquivo ficava num disco que o gerenciador montou (/media/ana/PEN), e que não está mais ali.
func unplugged(path string, _ error) bool {
	for _, root := range []string{"/media/", "/run/media/"} {
		if rest, ok := strings.CutPrefix(path, root); ok {
			if at := strings.SplitN(rest, "/", 3); len(at) == 3 {
				_, err := os.Stat(filepath.Join(root, at[0], at[1])) // #nosec G304 G703 -- só confere se existe
				return errors.Is(err, os.ErrNotExist)
			}
		}
	}
	return false
}

// userDirs lê o user-dirs.dirs: o nome das pastas muda com a língua do sistema.
func userDirs(home string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(filepath.Join(home, ".config", "user-dirs.dirs")) // #nosec G304 G703 -- a configuração da própria pessoa
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && strings.HasPrefix(k, "XDG_") {
			out[k] = strings.Replace(strings.Trim(v, `"`), "$HOME", home, 1)
		}
	}
	return out
}

func dataHome() string {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share")
}

func recentlyUsed(context.Context) ([]File, error) {
	path := filepath.Join(dataHome(), "recently-used.xbel")
	fi, err := os.Stat(path) // #nosec G703 -- o registro da própria pessoa
	if err != nil {
		return nil, err
	}
	if fi.Size() > 16<<20 {
		return nil, errors.New("o registro dos arquivos abertos é grande demais")
	}
	b, err := os.ReadFile(path) // #nosec G304 G703 -- idem
	if err != nil {
		return nil, err
	}
	return parseRecent(b), nil
}

func trashInfos(ctx context.Context) (out []File, err error) {
	dir := filepath.Join(dataHome(), "Trash", "info")
	l, err := os.ReadDir(dir) // #nosec G304 G703 -- a Lixeira da própria pessoa
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // nunca apagou nada
	}
	if err != nil {
		return nil, err
	}
	for _, d := range l[:min(len(l), maxListed)] {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if !strings.HasSuffix(d.Name(), ".trashinfo") {
			continue
		}
		b, e := os.ReadFile(filepath.Join(dir, d.Name())) // #nosec G304 G703 -- idem
		if e != nil {
			continue
		}
		if path, at, ok := parseTrashInfo(b, time.Local); ok {
			folder, name := split(path)
			out = append(out, File{Kind: Trash, Name: name, Folder: folder, At: at})
		}
	}
	return out, nil
}

// Show abre a pasta do arquivo.
func Show(ctx context.Context, path string) error { return xdgOpen(ctx, filepath.Dir(path)) }

// ShowTrash abre a Lixeira.
func ShowTrash(ctx context.Context) error { return xdgOpen(ctx, "trash:///") }

func xdgOpen(ctx context.Context, what string) error {
	bin, err := exec.LookPath("xdg-open")
	if err != nil {
		return ErrUnsupported
	}
	return exec.CommandContext(ctx, bin, what).Run() // #nosec G204 -- o programa do sistema, e uma pasta da lista da própria pessoa
}
