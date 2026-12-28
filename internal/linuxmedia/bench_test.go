package linuxmedia

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func bancada(f Family, muda ...func(i int, k *Kit)) Bench {
	b := Bench{At: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}
	for i := range 3 {
		k := kit(f)
		k.Agent, k.Order, k.Serial, k.Answer.Computer = nil, int64(7+i), fmt.Sprintf("ABC %d", 1200+i), fmt.Sprintf("PC-04120%d", i)
		k.Password = fmt.Sprintf("senha-de-teste-%d", i)
		k.Answer.PasswordHash, k.Answer.WipeOnlyDisk, k.Signal, k.Token = HashPassword(k.Password), true, "https://patchd.exemplo/api/v1/provision/stage", fmt.Sprintf("patchd_enr_%d", i)
		for _, m := range muda {
			m(i, &k)
		}
		b.Kits = append(b.Kits, k)
	}
	return b
}

func pacoteDeVarios(t *testing.T, b Bench) map[string]string {
	t.Helper()
	var w bytes.Buffer
	if err := b.Write(&w, func(i int) ([]byte, error) { return fmt.Appendf(nil, "agente %d", i), nil }); err != nil {
		t.Fatal(err)
	}
	return abre(t, w.Bytes())
}

func TestVariosNoMesmoPenDriveDoLinux(t *testing.T) {
	for _, f := range []Family{Ubuntu, Kickstart, Debian} {
		b := bancada(f)
		p := pacoteDeVarios(t, b)
		raiz := map[Family]string{Ubuntu: "user-data", Kickstart: "ks.cfg", Debian: "preseed.cfg"}[f]
		r := p[raiz]
		// Na raiz não há nada de um computador só; a ficha é achada antes da conferência, e a conferência, antes do disco.
		for i, k := range b.Kits {
			if strings.Contains(r, k.Answer.Computer) || strings.Contains(r, k.Answer.PasswordHash) || strings.Contains(r, k.Token) {
				t.Errorf("%s: a resposta comum tem algo da ficha %d", f, k.Order)
			}
			dir := fmt.Sprintf("patchd/fichas/%d/", k.Order)
			tem(t, string(f)+" conferência", p[dir+"patchd/confere.sh"], "CERTA='"+k.Serial+"'")
			tem(t, string(f)+" LEIA-ME", p[dir+"patchd/LEIA-ME.txt"], k.Password)
			tem(t, string(f)+" lista", p["patchd/LEIA-ME.txt"], k.Answer.Computer, k.Serial)
			if strings.Contains(p["patchd/LEIA-ME.txt"], k.Password) || p[dir+"patchd/agente."+k.Format] != fmt.Sprintf("agente %d", i) || p[dir+raiz] == "" {
				t.Errorf("%s: a pasta da ficha %d", f, k.Order)
			}
		}
		if a, c := strings.Index(r, "escolhe.sh"), strings.Index(r, "confere.sh"); a < 0 || c < a {
			t.Errorf("%s: a ficha não é escolhida antes da conferência\n%s", f, r)
		}
		tem(t, string(f), r, `agente.sh `+map[Family]string{Kickstart: "/mnt/sysroot"}[f])
		if !strings.Contains(r, `$(cat /tmp/patchd-nome)`) && !strings.Contains(r, `$(cat /tmp/patchd-nome | tr`) && !strings.Contains(r, `$(cat /tmp/patchd-nome)\"`) {
			t.Errorf("%s: o passo do agente não usa o nome da ficha\n%s", f, r)
		}
	}
}

func TestVariosRecusaOQueNaoServeNoLinux(t *testing.T) {
	for nome, c := range map[string]struct {
		muda func(i int, k *Kit)
		diz  string
	}{
		"sem série":     {func(i int, k *Kit) { k.Serial = map[bool]string{false: k.Serial}[i == 1] }, "PC-041201: sem o número de série"},
		"mesma série":   {func(_ int, k *Kit) { k.Serial = "ABC" }, "a mesma série"},
		"mesmo nome":    {func(_ int, k *Kit) { k.Answer.Computer = "PC-1" }, "dão o nome PC-1"},
		"outra conta":   {func(i int, k *Kit) { k.Answer.Account = fmt.Sprintf("conta%d", i) }, "uma imagem só"},
		"outro disco":   {func(i int, k *Kit) { k.Answer.WipeOnlyDisk = i == 0 }, "um modo só"},
		"série hostil":  {func(i int, k *Kit) { k.Serial += "') reboot;; '" }, "caractere que o instalador não entende"},
		"nome inválido": {func(i int, k *Kit) { k.Answer.Computer += " x" }, "não serve"},
	} {
		if err := bancada(Ubuntu, c.muda).Write(io.Discard, nil); err == nil || !strings.Contains(err.Error(), c.diz) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	if err := (Bench{}).Write(io.Discard, nil); err == nil {
		t.Error("sem ninguém")
	}
	quebra := errors.New("o agente não saiu")
	if err := bancada(Ubuntu).Write(io.Discard, func(int) ([]byte, error) { return nil, quebra }); !errors.Is(err, quebra) {
		t.Errorf("%v", err)
	}
}

// A escolha, rodada de verdade no sh, com um /sys e um mount de mentira: acha a ficha, e a resposta comum vira a do computador.
func TestEscolheAFicha(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	b := bancada(Ubuntu)
	p := pacoteDeVarios(t, b)
	for serie, ficha := range map[string]int{" abc  1201 \n": 1, "ABC 1202": 2, "ABC 120": -1, "": -1} {
		raiz := t.TempDir()
		escreve(t, raiz, p)
		escreve(t, raiz, map[string]string{"sys/class/dmi/id/product_serial": serie, "bin/sleep": "#!/bin/sh\nkill $PPID\n", "bin/chvt": "#!/bin/sh\n", "bin/mount": "#!/bin/sh\necho \"$2\" > " + raiz + "/montou\n", "tmp/x": ""})
		troca := strings.NewReplacer("/sys/", raiz+"/sys/", "/tmp/", raiz+"/tmp/", "/dev/tty8 /dev/tty1 /dev/console", raiz+"/tmp/tela").Replace
		escreve(t, raiz, map[string]string{"patchd/escolhe.sh": troca(p["patchd/escolhe.sh"])})
		c := exec.Command("sh", filepath.Join(raiz, "patchd/escolhe.sh"))
		c.Env = append(os.Environ(), "PATH="+raiz+"/bin:"+os.Getenv("PATH"))
		o, err := c.CombinedOutput()
		montou, _ := os.ReadFile(filepath.Join(raiz, "montou"))
		if ficha < 0 {
			if err == nil || !strings.Contains(string(o), "NAO ESTA NESTE PEN DRIVE") || len(montou) > 0 {
				t.Errorf("%q: %v %s", serie, err, o)
			}
			continue
		}
		k := b.Kits[ficha]
		if err != nil || !strings.HasSuffix(strings.TrimSpace(string(montou)), fmt.Sprintf("/fichas/%d", k.Order)) {
			t.Fatalf("%q: %v %s %s", serie, err, montou, o)
		}
		if n, _ := os.ReadFile(filepath.Join(raiz, "tmp/patchd-nome")); strings.TrimSpace(string(n)) != k.Answer.Computer {
			t.Errorf("o nome: %q", n)
		}
		if h, _ := os.ReadFile(filepath.Join(raiz, "tmp/patchd-resumo")); strings.TrimSpace(string(h)) != k.Answer.PasswordHash {
			t.Errorf("o resumo: %q", h)
		}
		// O mesmo sed que o instalador roda: a resposta comum fica com o nome e a senha da ficha, como a que ela teria num pen drive só dela.
		u, err := exec.Command("sed", "-f", filepath.Join(raiz, "tmp/patchd-ficha.sed"), filepath.Join(raiz, "user-data")).Output()
		if err != nil {
			t.Fatal(err)
		}
		tem(t, "a resposta trocada", string(u), `hostname: "`+k.Answer.Computer+`"`, `password: "`+k.Answer.PasswordHash+`"`)
		if s := string(u); strings.Contains(s, benchHash) || strings.Contains(s, benchHost) {
			t.Errorf("sobrou marca: %s", s)
		}
	}
}
