package api

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
)

// falsoKit é um instalador que não existe: serve para provar que um novo entra pela tabela, sem mexer no resto.
type falsoKit struct {
	d      kitRequest
	agente []byte
}

func (k *falsoKit) Put(b []byte) { k.agente = b }

func (k *falsoKit) Preview() ([][2]string, error) {
	o := k.d.order
	return [][2]string{{"resposta.ini", fmt.Sprintf("nome=%s\nserie=%s\napaga=%v\nsenha=%s\n", o.Hostname, o.Serial, k.d.wipe, k.d.password)}, {"patchd/token", k.d.token}}, nil
}

func (k *falsoKit) Write(w io.Writer) error { return falsoBench{k}.Write(w, nil) }

type falsoBench []*falsoKit

func (b falsoBench) Check() error {
	var vistos []string
	for _, k := range b {
		if k.d.order.Serial == "" || slices.Contains(vistos, k.d.order.Serial) {
			return errors.New("sem o número de série, ou repetido")
		}
		vistos = append(vistos, k.d.order.Serial)
	}
	return nil
}

func (b falsoBench) Write(w io.Writer, agente func(i int) ([]byte, error)) error {
	z := zip.NewWriter(w)
	for i, k := range b {
		pasta := ""
		if agente != nil {
			pasta = fmt.Sprintf("patchd/fichas/%d/", k.d.order.ID)
			var err error
			if k.agente, err = agente(i); err != nil {
				return err
			}
		}
		l, _ := k.Preview()
		for _, f := range append(l, [2]string{"patchd/agente.deb", string(k.agente)}) {
			e, err := z.Create(pasta + f[0])
			if err != nil {
				return err
			}
			_, _ = io.WriteString(e, f[1])
		}
	}
	return z.Close()
}

// comFalso põe o instalador que não existe nas duas tabelas. Os testes deste pacote não correm em paralelo.
func comFalso(t *testing.T) string {
	const id = "falso"
	kinds, products := provision.Kinds, provision.Products
	provision.Kinds = append(slices.Clone(kinds), struct{ ID, OS, Label string }{id, provision.Linux, "Um que não existe"})
	provision.Products = append(slices.Clone(products), provision.Product{ID: "sistema-falso", Label: "Sistema falso", Kind: id})
	installers[id] = installer{goos: "linux", format: "deb", where: "Copie-os para o pen drive do falso.", check: checkLinuxImage,
		kit: func(d kitRequest) (mediaKit, string) { return &falsoKit{d: d}, "" },
		bench: func(kits []mediaKit, _ time.Time) mediaBench {
			var b falsoBench
			for _, k := range kits {
				b = append(b, k.(*falsoKit))
			}
			return b
		}}
	t.Cleanup(func() { provision.Kinds, provision.Products = kinds, products; delete(installers, id) })
	return id
}

func imagemDe(kind string) provision.Image {
	i := provision.Image{ID: 1, Name: "Imagem de " + kind, OS: provision.KindOS(kind), Kind: kind, Arch: "amd64", Version: "", Edition: map[string]string{provision.KindWindows: "Windows 11 Pro"}[kind], Active: true}
	for _, p := range provision.Products {
		if p.Kind == kind {
			i.Product = p.ID
			break
		}
	}
	return i
}

func arquivosDoZip(t *testing.T, b []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		if strings.Contains(f.Name, `\`) || path.IsAbs(f.Name) || path.Clean(f.Name) != f.Name || strings.HasPrefix(f.Name, "..") {
			t.Errorf("caminho %q dentro do pacote", f.Name)
		}
		if _, dois := out[f.Name]; dois {
			t.Errorf("%s vem duas vezes", f.Name)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		c, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(c)
	}
	return out
}

// O contrato: tudo o que o resto do módulo espera de um instalador. Os quatro, e mais um inventado, passam pelo mesmo caminho.
func TestContratoDosInstaladores(t *testing.T) {
	falso := comFalso(t)
	agora := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	vence := agora.Add(72 * time.Hour)
	a := &api{publicURL: "https://patchd.exemplo:8443", now: func() time.Time { return agora }}
	for _, k := range provision.Kinds {
		in, ok := installers[k.ID]
		if k.ID == provision.KindOther {
			if ok {
				t.Error("“outra ferramenta” não tem pen drive")
			}
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			if !ok || in.where == "" || in.check == nil || in.kit == nil || in.bench == nil || (in.goos != "windows" && in.goos != "linux") || !slices.Contains([]string{"msi", "deb", "rpm"}, in.format) || (in.goos == "windows") != (k.OS == provision.Windows) {
				t.Fatalf("a tabela não diz tudo: %+v", in)
			}
			img := imagemDe(k.ID)
			if err := img.Validate(); err != nil {
				t.Fatalf("a imagem de exemplo: %v", err)
			}
			if err := in.check(img); err != nil {
				t.Errorf("a imagem boa foi recusada: %v", err)
			}
			img.Answer.Account = `a;b "c`
			if in.check(img) == nil {
				t.Error("aceita uma conta que quebraria a resposta")
			}
			img.Answer.Account = "suporte"
			ficha := provision.Order{ID: 41, Hostname: "PC-041200", Tombo: "41200", Serial: "ABC1200", ImageID: 1, State: provision.Authorized, ExpiresAt: &vence}

			// Apagar sem conferir o computador, nunca.
			sem := ficha
			sem.Serial = ""
			if _, por := a.kitFor(sem, img, true, nil, "patchd_enr_x", ""); por == "" {
				t.Error("apaga sem perguntar um computador que não sabe conferir")
			}
			kit, por := a.kitFor(ficha, img, true, nil, "patchd_enr_segredo", "senha-da-conta")
			if por != "" {
				t.Fatal(por)
			}
			antes, err := kit.Preview()
			if err != nil {
				t.Fatal(err)
			}
			tudo := ""
			for _, f := range antes {
				tudo += f[1]
				if strings.Contains(f[1], "\x00") {
					t.Errorf("%s não é texto que se leia", f[0])
				}
			}
			for _, quer := range []string{"PC-041200", "ABC1200", "patchd_enr_segredo", "senha-da-conta"} {
				if !strings.Contains(tudo, quer) {
					t.Errorf("o pacote não leva %q", quer)
				}
			}
			// O que se lê antes é o que sai: a simulação não pode mostrar uma coisa, e o pacote levar outra.
			kit.Put([]byte("AGENTE"))
			var b bytes.Buffer
			if err := kit.Write(&b); err != nil {
				t.Fatal(err)
			}
			z := arquivosDoZip(t, b.Bytes())
			if len(z) != len(antes)+1 {
				t.Errorf("a simulação mostra %d arquivos, e o pacote leva %d", len(antes), len(z))
			}
			agentes := 0
			for nome, c := range z {
				if c == "AGENTE" && strings.HasSuffix(nome, "."+in.format) {
					agentes++
				} else if !slices.ContainsFunc(antes, func(f [2]string) bool { return f[0] == nome }) {
					t.Errorf("%s vai no pacote e não aparece na simulação", nome)
				}
			}
			if agentes != 1 {
				t.Errorf("%d agentes no pacote", agentes)
			}

			// Vários num pen drive: cada um com o seu agente, e nenhum sem série ou repetido.
			outra := ficha
			outra.ID, outra.Hostname, outra.Tombo, outra.Serial = 42, "PC-041201", "41201", "ABC1201"
			kit2, _ := a.kitFor(outra, img, true, nil, "patchd_enr_outro", "senha-da-outra")
			b.Reset()
			var pedidos []int
			dois := in.bench([]mediaKit{kit, kit2}, agora)
			if err := dois.Check(); err != nil {
				t.Fatal(err)
			}
			if err := dois.Write(&b, func(i int) ([]byte, error) {
				pedidos = append(pedidos, i)
				return fmt.Appendf(nil, "AGENTE %d", i), nil
			}); err != nil || !slices.Equal(pedidos, []int{0, 1}) {
				t.Errorf("vários: %v, agentes pedidos %v", err, pedidos)
			}
			conteudos := slices.Collect(maps.Values(arquivosDoZip(t, b.Bytes())))
			if !slices.Contains(conteudos, "AGENTE 0") || !slices.Contains(conteudos, "AGENTE 1") {
				t.Error("falta o agente de um deles")
			}
			if in.bench([]mediaKit{kit, kit}, agora).Check() == nil {
				t.Error("aceita dois computadores com a mesma série")
			}
			// Os passos da simulação dizem o principal.
			passos := fmt.Sprint(previewSteps(ficha, img, in, true))
			for _, quer := range []string{"ABC1200", "APAGA", "PC-041200", "suporte", "agente"} {
				if !strings.Contains(passos, quer) {
					t.Errorf("os passos não falam de %q: %s", quer, passos)
				}
			}
			if strings.Contains(fmt.Sprint(previewSteps(ficha, img, in, false)), "APAGA") {
				t.Error("diz que apaga sozinho quando a pessoa é que escolhe")
			}
		})
	}
	if _, ok := installers[falso]; !ok {
		t.Fatal("o inventado não entrou")
	}
}

// ComFalso: o instalador inventado, para os testes de fora do pacote.
var ComFalso = comFalso
