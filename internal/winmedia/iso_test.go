package winmedia

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"
)

func pacoteISO(t *testing.T, b Boot) map[string]string {
	t.Helper()
	var z bytes.Buffer
	if err := b.Write(&z); err != nil {
		t.Fatal(err)
	}
	return abre(t, z.Bytes())
}

// O pacote da ISO é igual para todos, sem segredo, e tudo o que o roteiro usa está nele.
func TestPacoteDaISO(t *testing.T) {
	if (Boot{Server: "http://patchd.exemplo"}).Write(&bytes.Buffer{}) == nil {
		t.Error("montou uma ISO que fala sem https")
	}
	f := pacoteISO(t, Boot{Server: "https://patchd.exemplo:8443", At: time.Unix(0, 0)})
	for _, n := range []string{"LEIA-ME.txt", "monta-iso.cmd", "patchd/startnet.cmd", "patchd/inicio.ps1", "patchd/servidor.json"} {
		if f[n] == "" {
			t.Errorf("falta %s", n)
		}
	}
	for n, c := range f {
		if strings.HasSuffix(n, ".cmd") || strings.HasSuffix(n, ".ps1") {
			// O WinPE lê estes arquivos na página de código do sistema: com acento, sairiam trocados.
			if i := strings.IndexFunc(c, func(r rune) bool { return r > 0x7e }); i >= 0 {
				t.Errorf("%s tem o que não é ASCII, em %d", n, i)
			}
			if strings.Contains(strings.ReplaceAll(c, "\r\n", ""), "\n") {
				t.Errorf("%s tem linha sem CR", n)
			}
		}
		if strings.Contains(c, "{{") {
			t.Errorf("%s tem uma lacuna sem preencher", n)
		}
	}
	// O roteiro que monta não apaga nada do computador de quem o roda.
	if m := regexp.MustCompile(`(?im)^\s*(rd|rmdir|del|erase|format|diskpart)\b.*`).FindString(f["monta-iso.cmd"]); m != "" {
		t.Errorf("monta-iso.cmd apaga: %s", m)
	}
}

// O disco sai igual ao do pen drive: as mesmas partições, com o mesmo identificador na de recuperação.
func TestISOPreparaODiscoComoOPenDrive(t *testing.T) {
	ps := pacoteISO(t, Boot{Server: "https://patchd.exemplo:8443"})["patchd/inicio.ps1"]
	k := Kit{Answer: resposta(), Order: 7, Serial: "ABC1200", Image: "Windows 11 da casa", Own: true, Agent: []byte("msi")}
	k.Answer.Index, k.Answer.WipeDisk0 = 2, true
	pen := pacote(t, k)["patchd/aplica.cmd"]
	for _, q := range []string{"convert gpt", "create partition efi size=", "create partition msr size=", "create partition primary", "shrink minimum=", "de94bba4-06d1-4d40-a16a-bfd50179d6ac", "gpt attributes=0x8000000000000001"} {
		if !strings.Contains(pen, q) || !strings.Contains(ps, q) {
			t.Errorf("%q: no pen drive %v, na ISO %v", q, strings.Contains(pen, q), strings.Contains(ps, q))
		}
	}
	// A ordem que importa: confere, pede para apagar, apaga.
	antes := -1
	for _, q := range []string{"/Get-ImageInfo", "'comecou'", "'diskpart.exe' @(", "/Apply-Image", "bcdboot.exe", "'copiado'"} {
		i := strings.Index(ps, q)
		if i <= antes {
			t.Errorf("%s fora de ordem ou ausente (%d depois de %d)", q, i, antes)
		}
		antes = i
	}
}
