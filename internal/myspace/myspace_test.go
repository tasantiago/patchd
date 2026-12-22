package myspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// leitor: uma conta de mentira, em que cada byte vale 1 MB (arquivos grandes sem encher o disco).
func leitor(t *testing.T) (*Reader, func(rel string, mb int, dias int) string) {
	t.Helper()
	home := t.TempDir()
	agora := time.Now()
	r := &Reader{Home: home, Temp: filepath.Join(home, "AppData", "Local", "Temp"), Now: func() time.Time { return agora },
		Disk:      func(string) (uint64, uint64, error) { return 5 << 30, 100 << 30, nil },
		TrashSize: func() (int64, error) { return 3 << 30, nil }, EmptyTrash: func() error { return nil },
		Remote: func(i fs.FileInfo) bool { return i.Name() == "nuvem.zip" }, Bytes: func(i fs.FileInfo) int64 { return i.Size() << 20 }}
	return r, func(rel string, mb, dias int) string {
		t.Helper()
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, mb), 0o600); err != nil {
			t.Fatal(err)
		}
		q := agora.Add(-time.Duration(dias) * 24 * time.Hour)
		if err := os.Chtimes(p, q, q); err != nil {
			t.Fatal(err)
		}
		return p
	}
}

func TestRetratoDoEspaco(t *testing.T) {
	r, cria := leitor(t)
	cria("Downloads/instalador.iso", 4000, 300)
	cria("Downloads/pequeno.txt", 1, 1)
	cria("Documents/fotos/video.mp4", 900, 10)
	cria("Documents/nuvem.zip", 9000, 10)
	cria("solto.zip", 60, 1)
	cria("AppData/Roaming/programa/dados.db", 5000, 1)
	cria(".cache/x", 7000, 1)
	cria("AppData/Local/Temp/velho.tmp", 200, 30)
	cria("AppData/Local/Temp/novo.tmp", 100, 1)
	fora := t.TempDir()
	_ = os.WriteFile(filepath.Join(fora, "gigante"), make([]byte, 9999), 0o600)
	if runtime.GOOS != "windows" {
		_ = os.Symlink(fora, filepath.Join(r.Home, "atalho"))
		_ = os.Symlink(fora, filepath.Join(r.Home, "Downloads", "atalho"))
	}
	x := r.Scan(context.Background())
	if x.Free != 5<<30 || x.Trash != 3<<30 || x.Temp != 200<<20 || x.Partial {
		t.Errorf("%+v", x)
	}
	if len(x.Places) != 2 || x.Places[0] != (Place{"Downloads", 4001 << 20}) || x.Places[1] != (Place{"Documents", 900 << 20}) {
		t.Errorf("pastas (sem as escondidas, sem o atalho, sem o que está na nuvem): %+v", x.Places)
	}
	if len(x.Files) != 3 || x.Files[0].Rel != filepath.Join("Downloads", "instalador.iso") || x.Files[1].Bytes != 900<<20 || x.Files[2].Rel != "solto.zip" {
		t.Errorf("arquivos: %+v", x.Files)
	}
	for i := range 15 {
		cria(filepath.ToSlash(filepath.Join("Videos", string(rune('a'+i)))), 100+i, 1)
	}
	if x := r.Scan(context.Background()); len(x.Files) != topN || x.Files[topN-1].Bytes < 107<<20 {
		t.Errorf("os %d maiores: %+v", topN, x.Files)
	}
	ctx, cancela := context.WithCancel(context.Background())
	cancela()
	r.TrashSize = func() (int64, error) { return 0, errors.New("sem acesso") }
	if x := r.Scan(ctx); !x.Partial || x.Trash != -1 {
		t.Errorf("parou no meio: %+v", x)
	}
}

func TestLimpaTemporarios(t *testing.T) {
	r, cria := leitor(t)
	velho, novo := cria("AppData/Local/Temp/a/velho.tmp", 200, 30), cria("AppData/Local/Temp/novo.tmp", 100, 1)
	doc := cria("Documents/velho.doc", 5, 900)
	if runtime.GOOS != "windows" {
		_ = os.Symlink(filepath.Dir(doc), filepath.Join(r.Temp, "atalho"))
	}
	n, err := r.CleanTemp(context.Background())
	if n != 200<<20 || err != nil {
		t.Errorf("%d %v", n, err)
	}
	if _, err := os.Stat(velho); err == nil {
		t.Error("o velho ficou")
	}
	for _, p := range []string{novo, doc} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("apagou %s", p)
		}
	}
	// Uma pasta temporária que não é só da conta (o /tmp) não se toca.
	comum := t.TempDir()
	p := filepath.Join(comum, "de-outro.tmp")
	_ = os.WriteFile(p, []byte("x"), 0o600)
	q := r.Now().Add(-90 * 24 * time.Hour)
	_ = os.Chtimes(p, q, q)
	for _, d := range []string{comum, "", "relativo", r.Home, filepath.Dir(r.Home)} {
		r.Temp = d
		if n, err := r.CleanTemp(context.Background()); n != 0 || err != nil {
			t.Errorf("%q: %d %v", d, n, err)
		}
	}
	if _, err := os.Stat(p); err != nil {
		t.Error("apagou o temporário de outro")
	}
}

func TestDaConta(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if free, total, err := r.Disk(r.Home); err != nil || total == 0 || free > total {
		t.Errorf("%d de %d: %v", free, total, err)
	}
	n, err := r.TrashSize()
	t.Logf("Lixeira: %d %v", n, err)
	if err == nil && n < 0 {
		t.Error("Lixeira negativa")
	}
}
