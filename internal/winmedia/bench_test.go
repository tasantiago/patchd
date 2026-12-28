package winmedia

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func bancada(muda ...func(i int, k *Kit)) Bench {
	b := Bench{At: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}
	for i := range 3 {
		k := Kit{Answer: resposta(), Order: int64(7 + i), Tombo: fmt.Sprint(41200 + i), Serial: fmt.Sprintf("ABC%d", 1200+i), Image: "Windows 11 Pro 25H2", At: b.At, Signal: "https://patchd.exemplo/api/v1/provision/stage", Token: fmt.Sprintf("patchd_enr_%d", i)}
		k.Answer.Computer, k.Answer.Password, k.Answer.WipeDisk0 = fmt.Sprintf("PC-04120%d", i), fmt.Sprintf("senha-de-teste-%d", i), true
		for _, m := range muda {
			m(i, &k)
		}
		b.Kits = append(b.Kits, k)
	}
	return b
}

func TestVariosNoMesmoPenDrive(t *testing.T) {
	b := bancada(func(i int, k *Kit) {
		if i == 1 {
			k.Domain, k.Join = "exemplo.local", arquivoDoDjoin(k.Answer.Computer, "exemplo.local")
		}
	})
	var w bytes.Buffer
	if err := b.Write(&w, func(i int) ([]byte, error) { return fmt.Appendf(nil, "msi %d", i), nil }); err != nil {
		t.Fatal(err)
	}
	p := abre(t, w.Bytes())
	comum := p["autounattend.xml"]
	for _, q := range []string{`%d:\patchd\confere.cmd`, "<WillWipeDisk>true"} {
		if !strings.Contains(comum, q) {
			t.Errorf("a resposta comum não tem %q", q)
		}
	}
	// A comum só vai até o disco: com o resto nela, o Windows usaria o dela, e não o da ficha.
	if strings.Contains(comum, "specialize") || strings.Contains(comum, "oobeSystem") || strings.Contains(comum, "ComputerName") || !strings.HasSuffix(comum, "</unattend>\r\n") {
		t.Errorf("a resposta comum: %s", comum)
	}
	valores(t, []byte(comum))
	vbs := deUTF16(t, p["patchd/escolhe.vbs"])
	for i, k := range b.Kits {
		dir := fmt.Sprintf("patchd/fichas/%d/", k.Order)
		if strings.Contains(comum, k.Answer.Computer) || strings.Contains(comum, k.Answer.Password) || strings.Contains(p["patchd/LEIA-ME.txt"], k.Answer.Password) {
			t.Errorf("a raiz tem algo da ficha %d", k.Order)
		}
		if !strings.Contains(vbs, fmt.Sprintf("Case \"%s\" FichaDe = %d\r\n", k.Serial, k.Order)) || !strings.Contains(p["patchd/LEIA-ME.txt"], k.Serial) {
			t.Errorf("a ficha %d não está na lista", k.Order)
		}
		if p[dir+"patchd/patchd-agente.msi"] != fmt.Sprintf("msi %d", i) || !strings.Contains(p[dir+"autounattend.xml"], "<ComputerName>"+k.Answer.Computer+"<") ||
			!strings.Contains(p[dir+"autounattend.xml"], k.Answer.Password) || !strings.Contains(p[dir+"patchd/sinal.txt"], k.Token) || (p[dir+"patchd/dominio.txt"] != "") != (i == 1) {
			t.Errorf("a pasta da ficha %d", k.Order)
		}
	}
	for nome, d := range p {
		if strings.Contains(d, "{{") {
			t.Errorf("%s tem uma marca sem preencher", nome)
		}
		if strings.HasSuffix(nome, ".cmd") && (strings.Count(d, "\n") != strings.Count(d, "\r\n") || strings.IndexFunc(d, func(r rune) bool { return r > '~' }) >= 0) {
			t.Errorf("%s: fim de linha ou acento", nome)
		}
	}
	c := p["patchd/confere.cmd"]
	if strings.Index(c, "drvload") > strings.Index(c, "escolhe.vbs") || !strings.Contains(c, "goto para") || !strings.Contains(c, `call %1\patchd\fichas\%F%\patchd\confere.cmd %1\patchd\fichas\%F%`) {
		t.Errorf("a conferência: %s", c)
	}
	// A resposta da ficha só vai para a raiz depois de conferida, e uma que não coube para tudo.
	if i, j := strings.Index(c, "call %1"), strings.Index(c, `copy /y %1\patchd\fichas\%F%\autounattend.xml %1\Unattend.xml >nul && exit /b 0`); i < 0 || j < i {
		t.Errorf("a resposta da ficha: %s", c)
	}
	if c := p["patchd/agente.cmd"]; !strings.Contains(c, `del /f /q %1\Unattend.xml`) || !strings.Contains(c, `call %1\patchd\fichas\%F%\patchd\agente.cmd %1\patchd\fichas\%F%`) {
		t.Errorf("o passo do agente: %s", c)
	}
}

func TestVariosRecusaOQueNaoServe(t *testing.T) {
	for nome, c := range map[string]struct {
		muda func(i int, k *Kit)
		diz  string
	}{
		"sem série":    {func(i int, k *Kit) { k.Serial = map[bool]string{false: k.Serial}[i == 1] }, "PC-041201: sem o número de série"},
		"mesma série":  {func(_ int, k *Kit) { k.Serial = "ABC" }, "a mesma série"},
		"mesmo nome":   {func(_ int, k *Kit) { k.Answer.Computer = "PC-1" }, "dão o nome PC-1"},
		"outra edição": {func(i int, k *Kit) { k.Answer.Edition = fmt.Sprint("Windows ", i) }, "uma imagem só"},
		"outro disco":  {func(i int, k *Kit) { k.Answer.WipeDisk0 = i == 0 }, "um modo só"},
		"série hostil": {func(_ int, k *Kit) { k.Serial += `" & del` }, "caractere que o instalador não entende"},
		"sem número":   {func(_ int, k *Kit) { k.Order = 0 }, "número de ficha"},
	} {
		if err := bancada(c.muda).Write(io.Discard, nil); err == nil || !strings.Contains(err.Error(), c.diz) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	if err := (Bench{}).Write(io.Discard, nil); err == nil {
		t.Error("sem ninguém")
	}
	quebra := errors.New("o agente não saiu")
	if err := bancada().Write(io.Discard, func(int) ([]byte, error) { return nil, quebra }); !errors.Is(err, quebra) {
		t.Errorf("%v", err)
	}
}
