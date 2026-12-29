package linuxmedia

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// O pacote como saiu do painel segue; com o agente cortado, a resposta mudada ou um arquivo a menos, para antes do disco e diz qual.
func TestPenDriveInteiro(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	roda := func(t *testing.T, raiz, pasta string) string {
		s := filepath.Join(raiz, pasta, "patchd")
		b, err := os.ReadFile(filepath.Join(s, wholeScript))
		if err != nil {
			t.Fatal(err)
		}
		// O script de verdade, com a tela e o /tmp daqui: uma cópia ao lado, para o do pacote continuar o mesmo.
		novo := strings.NewReplacer("/tmp/patchd", raiz+"/patchd-", "/dev/tty8 /dev/tty1 /dev/console", raiz+"/tela").Replace(string(b))
		escreve(t, raiz, map[string]string{filepath.Join(pasta, "patchd", "daqui.sh"): novo, "bin/sleep": "#!/bin/sh\nkill $PPID\n", "bin/chvt": "#!/bin/sh\n"})
		c := exec.Command("sh", filepath.Join(s, "daqui.sh"))
		c.Env = append(os.Environ(), "PATH="+raiz+"/bin:"+os.Getenv("PATH"))
		o, _ := c.CombinedOutput()
		return string(o)
	}
	for _, f := range []Family{Ubuntu, Kickstart, Debian} {
		resposta := map[Family]string{Ubuntu: "user-data", Kickstart: "ks.cfg", Debian: "preseed.cfg"}[f]
		k := kit(f)
		k.Signal = "" // sem a quem contar: aqui só interessa a tela
		p := pacote(t, k)
		if !strings.Contains(p[resposta], wholeScript+" && sh /run/patchd/patchd/confere.sh") {
			t.Errorf("%s: a resposta não confere os arquivos antes do computador", f)
		}
		agente := "patchd/agente.deb"
		if _, ok := p[agente]; !ok {
			agente = "patchd/agente.rpm"
		}
		for nome, c := range map[string]struct {
			muda func(m map[string]string)
			diz  string
		}{
			"inteiro":           {func(map[string]string) {}, ""},
			"o LEIA-ME anotado": {func(m map[string]string) { m["patchd/LEIA-ME.txt"] += "x" }, ""},
			"o agente cortado":  {func(m map[string]string) { m[agente] = m[agente][:1] }, agente},
			"a resposta mudada": {func(m map[string]string) { m[resposta] += "\n" }, resposta},
			"um a menos":        {func(m map[string]string) { delete(m, "patchd/sinal.sh") }, "patchd/sinal.sh"},
			"sem a lista":       {func(m map[string]string) { delete(m, "patchd/"+wholeList) }, wholeList},
		} {
			t.Run(string(f)+" "+nome, func(t *testing.T) {
				m := maps.Clone(p)
				c.muda(m)
				raiz := t.TempDir()
				escreve(t, raiz, m)
				o := roda(t, raiz, ".")
				if c.diz == "" && strings.TrimSpace(o) != "" || !strings.Contains(o, c.diz) || c.diz != "" && !strings.Contains(o, "Nada foi apagado") {
					t.Errorf("%s", o)
				}
			})
		}
	}
	// No de vários, cada ficha confere a pasta dela.
	k := kit(Ubuntu)
	k.Agent, k.Signal = nil, ""
	var b bytes.Buffer
	if err := (Bench{Kits: []Kit{k}, At: time.Now()}).Write(&b, func(int) ([]byte, error) { return []byte("agente de verdade"), nil }); err != nil {
		t.Fatal(err)
	}
	m := abre(t, b.Bytes())
	raiz := t.TempDir()
	escreve(t, raiz, m)
	pasta := "patchd/fichas/" + filepath.Base(filepath.Dir(filepath.Dir(achaUm(t, m, "/patchd/"+wholeList))))
	if o := roda(t, raiz, pasta); strings.TrimSpace(o) != "" {
		t.Errorf("no de vários: %s", o)
	}
}

func achaUm(t *testing.T, m map[string]string, fim string) string {
	t.Helper()
	for n := range m {
		if strings.HasSuffix(n, fim) {
			return n
		}
	}
	t.Fatal("não há " + fim)
	return ""
}
