package bait

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type bancada struct {
	*Watcher
	agora    time.Time
	homes    []Home
	avisos   int
	isolados int
	erroIso  error
}

func nova(t *testing.T, dir string, homes ...string) *bancada {
	t.Helper()
	b := &bancada{Watcher: New(dir), agora: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	for _, h := range homes {
		b.homes = append(b.homes, Home{h, os.Getuid(), os.Getgid()})
	}
	b.Homes = func() ([]Home, error) { return b.homes, nil }
	b.now = func() time.Time { return b.agora }
	gravou := uint64(0)
	b.counters = func() map[uint32]written {
		gravou += 1 << 20
		return map[uint32]written{7: {"cifra.exe", gravou}, 8: {"quieto", 5}}
	}
	b.Changed = func() { b.avisos++ }
	b.Isolate = func(context.Context) error { b.isolados++; return b.erroIso }
	b.Log = silent{}
	return b
}

func (b *bancada) passa(t *testing.T, d time.Duration) {
	t.Helper()
	b.agora = b.agora.Add(d)
	b.Look(t.Context())
}

func escreve(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func existe(p string) bool { _, err := os.Lstat(p); return err == nil }

var ligada = &protocol.BaitPolicy{On: true}

func TestIscaLigaVigiaEDesliga(t *testing.T) {
	dados, casa := t.TempDir(), t.TempDir()
	b := nova(t, dados, casa, filepath.Join(casa, "nao-existe"))
	b.passa(t, 0)
	if existe(filepath.Join(casa, Folder)) {
		t.Fatal("desligada, e pôs a isca")
	}
	b.SetPolicy(ligada)
	b.passa(t, time.Second)
	for _, x := range baits {
		if raw, err := os.ReadFile(filepath.Join(casa, Folder, x.name)); err != nil || string(raw) != string(x.data) {
			t.Fatalf("%s: %v", x.name, err)
		}
	}
	// O que é da vida normal não dispara: abrir, tocar a data, o arquivo de trava, o do sistema, apagar uma.
	pasta := filepath.Join(casa, Folder)
	_ = os.Chtimes(filepath.Join(pasta, "fotos.jpg"), time.Now(), time.Now().Add(time.Hour))
	escreve(t, filepath.Join(pasta, "Thumbs.db"), "x")
	escreve(t, filepath.Join(pasta, "~$contrato-assinado.docx"), "x")
	_ = os.Remove(filepath.Join(pasta, "documentos.pdf"))
	b.passa(t, time.Minute)
	if len(b.Report()) != 0 || b.avisos != 0 {
		t.Fatalf("alarme falso: %+v", b.Report())
	}
	b.passa(t, placeEvery)
	if !existe(filepath.Join(pasta, "documentos.pdf")) {
		t.Error("a isca apagada não voltou")
	}
	// Apagar a pasta inteira também não; ela volta.
	_ = os.RemoveAll(pasta)
	b.passa(t, time.Minute)
	b.passa(t, placeEvery)
	if len(b.Report()) != 0 || !existe(filepath.Join(pasta, "fotos.jpg")) {
		t.Errorf("pasta apagada: %+v", b.Report())
	}
	// Desligar tira só o que é nosso.
	escreve(t, filepath.Join(pasta, "meu.txt"), "da pessoa")
	b.passa(t, time.Second)
	b.SetPolicy(nil)
	if existe(filepath.Join(pasta, "fotos.jpg")) || !existe(filepath.Join(pasta, "meu.txt")) {
		t.Error("desligar tirou o que não devia, ou deixou a isca")
	}
	_ = os.Remove(filepath.Join(pasta, "meu.txt"))
	b.SetPolicy(ligada)
	b.passa(t, time.Second)
	b.SetPolicy(&protocol.BaitPolicy{})
	if existe(pasta) {
		t.Error("a pasta vazia ficou")
	}
}

func TestIscaDispara(t *testing.T) {
	ataques := map[string]func(pasta string){
		"troca o conteúdo": func(p string) { escreve(t, filepath.Join(p, "contas-2026.xlsx"), strings.Repeat("z", 24<<10)) },
		"mesmo tamanho, renomeia e deixa resgate": func(p string) {
			_ = os.Rename(filepath.Join(p, "contas-2026.xlsx"), filepath.Join(p, "contas-2026.xlsx.trancado"))
			escreve(t, filepath.Join(p, "COMO-RECUPERAR.txt"), "pague")
		},
		"trunca": func(p string) { escreve(t, filepath.Join(p, "fotos.jpg"), "") },
		"vira outra coisa": func(p string) {
			_ = os.Remove(filepath.Join(p, "fotos.jpg"))
			_ = os.Mkdir(filepath.Join(p, "fotos.jpg"), 0o755)
		},
	}
	maps.Copy(ataques, ataquesDoSistema)
	for nome, ataque := range ataques {
		t.Run(nome, func(t *testing.T) {
			dados, casa, outra := t.TempDir(), t.TempDir(), t.TempDir()
			b := nova(t, dados, casa, outra)
			b.SetPolicy(ligada)
			b.passa(t, 0)
			ataque(filepath.Join(casa, Folder))
			b.passa(t, 10*time.Second)
			h := b.Report()
			if len(h) != 1 || h[0].Folder != filepath.Join(casa, Folder) || len(h[0].What) == 0 || h[0].Writers[0].Name != "cifra.exe" || h[0].Isolated || b.avisos != 1 {
				t.Fatalf("%+v avisos=%d", h, b.avisos)
			}
			if b.isolados != 0 {
				t.Error("isolou sem a política mandar")
			}
			// Não repete: nem na passada seguinte, nem depois de o agente reiniciar.
			b.passa(t, 10*time.Second)
			b2 := nova(t, dados, casa, outra)
			b2.agora = b.agora
			b2.passa(t, time.Minute)
			if b.avisos != 1 || b2.avisos != 0 || len(b2.Report()) != 1 {
				t.Errorf("repetiu: %d %d %+v", b.avisos, b2.avisos, b2.Report())
			}
			// Depois, a pasta mexida fica guardada, e as iscas voltam numa nova.
			b2.passa(t, rearm+placeEvery)
			l, _ := filepath.Glob(filepath.Join(casa, asideName+"*"))
			if len(l) != 1 || !existe(filepath.Join(casa, Folder, "fotos.jpg")) || b2.avisos != 0 {
				t.Errorf("rearmar: %q avisos=%d", l, b2.avisos)
			}
			ataque(filepath.Join(casa, Folder))
			b2.passa(t, 10*time.Second)
			if b2.avisos != 1 || len(b2.Report()) != 2 {
				t.Errorf("segundo ataque: avisos=%d %+v", b2.avisos, b2.Report())
			}
			b2.agora = b2.agora.Add(keepHit + time.Hour)
			if len(b2.Report()) != 0 {
				t.Error("repete o aviso para sempre")
			}
		})
	}
}

// O ataque com o agente parado aparece na partida dele.
func TestIscaMexidaComOAgenteParado(t *testing.T) {
	for _, renomeia := range []bool{false, true} {
		dados, casa := t.TempDir(), t.TempDir()
		b := nova(t, dados, casa)
		b.SetPolicy(ligada)
		b.passa(t, 0)
		for _, x := range baits {
			p := filepath.Join(casa, Folder, x.name)
			escreve(t, p, strings.Repeat("?", len(x.data)))
			if renomeia {
				_ = os.Rename(p, p+".trancado")
			}
		}
		b2 := nova(t, dados, casa)
		b2.agora = b.agora.Add(time.Hour)
		b2.passa(t, 0)
		if h := b2.Report(); len(h) != 1 {
			t.Errorf("renomeia=%v: %+v", renomeia, h)
		}
	}
}

func TestIscaIsola(t *testing.T) {
	casa := t.TempDir()
	b := nova(t, t.TempDir(), casa)
	b.SetPolicy(&protocol.BaitPolicy{On: true, Isolate: true})
	b.passa(t, 0)
	escreve(t, filepath.Join(casa, Folder, "fotos.jpg"), "cifrado")
	b.passa(t, 10*time.Second)
	if h := b.Report(); b.isolados != 1 || !h[0].Isolated {
		t.Fatalf("%d %+v", b.isolados, h)
	}
	b.erroIso = errors.New("é o servidor do patchd")
	b.passa(t, rearm+placeEvery)
	escreve(t, filepath.Join(casa, Folder, "fotos.jpg"), "cifrado")
	b.passa(t, 10*time.Second)
	if h := b.Report(); h[0].Isolated || h[0].Error != "é o servidor do patchd" {
		t.Fatalf("%+v", h[0])
	}
}

// No serviço do Linux, /home é só de leitura para o agente: quem escreve é ele mesmo, fora das proteções (Do).
func TestIscaOndeOAgenteSoLe(t *testing.T) {
	casa := t.TempDir()
	b := nova(t, t.TempDir(), casa)
	soLeitura := func(nome string) error { return &os.PathError{Op: "mkdirat", Path: nome, Err: syscall.EROFS} }
	var pedidos []string
	b.Elsewhere = func(op string, h Home) error {
		pedidos = append(pedidos, op)
		return Do(op, h)
	}

	f := &folder{seen: map[string]stamp{}}
	por := func() error {
		if !existe(filepath.Join(casa, Folder)) {
			return soLeitura(Folder)
		}
		return f.place(b.homes[0])
	}
	if err := b.write(OpPlace, b.homes[0], por); err != nil || len(f.seen) != len(baits) || len(f.check(casa)) != 0 {
		t.Fatalf("pôr: %v, %d iscas anotadas", err, len(f.seen))
	}
	escreve(t, filepath.Join(casa, Folder, "documentos.pdf"), "cifrado")
	if len(f.check(casa)) == 0 {
		t.Error("a isca posta de fora não é vigiada")
	}
	if err := b.write(OpAside, b.homes[0], func() error { return soLeitura(Folder) }); err != nil || existe(filepath.Join(casa, Folder)) {
		t.Errorf("guardar: %v", err)
	}
	if err := Do(OpPlace, b.homes[0]); err != nil {
		t.Fatal(err)
	}
	if err := b.write(OpRemove, b.homes[0], func() error { return soLeitura(Folder) }); err != nil || existe(filepath.Join(casa, Folder)) {
		t.Errorf("tirar: %v", err)
	}
	if !slices.Equal(pedidos, []string{OpPlace, OpAside, OpRemove}) {
		t.Errorf("pedidos: %v", pedidos)
	}

	// Outro erro não vai para fora; e quem não tem a quem pedir devolve o que houve.
	if err := b.write(OpPlace, b.homes[0], func() error { return os.ErrPermission }); !errors.Is(err, os.ErrPermission) || len(pedidos) != 3 {
		t.Errorf("sem permissão: %v %v", err, pedidos)
	}
	b.Elsewhere = nil
	if err := b.write(OpPlace, b.homes[0], func() error { return soLeitura(Folder) }); !errors.Is(err, syscall.EROFS) {
		t.Errorf("sem quem escreva: %v", err)
	}
	if err := Do("outra", b.homes[0]); err == nil {
		t.Error("operação desconhecida aceita")
	}
}

func TestQuemGravava(t *testing.T) {
	antes := map[uint32]written{1: {"a", 100}, 2: {"b", 0}, 3: {"velho", 1 << 30}}
	depois := map[uint32]written{1: {"a", 200}, 2: {"b", 5 << 20}, 3: {"novo-com-o-mesmo-pid", 1 << 20}, 4: {"nasceu", 9 << 20}}
	got := rank(antes, depois)
	var nomes []string
	for _, w := range got {
		nomes = append(nomes, w.Name)
	}
	if !slices.Equal(nomes, []string{"nasceu", "b", "novo-com-o-mesmo-pid"}) || got[2].Bytes != 1<<20 {
		t.Errorf("%+v", got)
	}
}
