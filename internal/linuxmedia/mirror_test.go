package linuxmedia

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestEspelhoNasRespostas(t *testing.T) {
	com := func(f Family, m string) map[string]string {
		k := kit(f)
		k.Answer.Mirror = m
		return pacote(t, k)
	}
	for f, c := range map[Family]struct{ arquivo, espelho, tem, sem string }{
		Ubuntu:    {"user-data", "http://espelho.exemplo.local/ubuntu/", "        - uri: \"http://espelho.exemplo.local/ubuntu\"\n    fallback: abort\n", "mirror-selection"},
		Kickstart: {"ks.cfg", "https://espelho.exemplo.local/rocky/9/os", "url --url=https://espelho.exemplo.local/rocky/9/os --sslcacert=file:///tmp/patchd-ca.pem\n", "url --url"},
		Debian:    {"preseed.cfg", "https://espelho.exemplo.local:8443/debian", "d-i mirror/protocol string https\nd-i mirror/https/hostname string espelho.exemplo.local:8443\nd-i mirror/https/directory string /debian\n", "mirror/protocol"},
	} {
		if s := com(f, c.espelho)[c.arquivo]; !strings.Contains(s, c.tem) {
			t.Errorf("%s, com o espelho:\n%s", f, s)
		}
		p := com(f, "")
		if strings.Contains(p[c.arquivo], c.sem) || p["patchd/espelho.sh"] != "" {
			t.Errorf("%s, sem espelho, fala de um", f)
		}
		if f == Debian && !strings.Contains(p[c.arquivo], "d-i mirror/http/hostname string deb.debian.org\nd-i mirror/http/directory string /debian\n") {
			t.Error("o Debian sem espelho ficou sem o da distribuição")
		}
		// Nenhuma resposta desliga a conferência para o espelho funcionar.
		for _, nunca := range []string{"noverifyssl", "nogpgcheck", "gpgcheck=0", "allow_unauthenticated", "trusted=yes", "allow-unauthenticated", "disable_suites", "-k ", "--insecure", "no-check-certificate"} {
			for n, d := range com(f, c.espelho) {
				if strings.Contains(d, nunca) {
					t.Errorf("%s: %s tem %q", f, n, nunca)
				}
			}
		}
	}
	for _, ruim := range []string{"espelho.exemplo.local/debian", "ftp://x/y", "http://ana:senha@x/y", "http://x/y?z", "http://x/y'; reboot #", "http://x/a b", "http://x/\nd-i x", "http://x/$(id)"} {
		if CheckMirror(Debian, ruim) == nil {
			t.Errorf("aceita %q", ruim)
		}
	}
	if CheckMirror(Kickstart, "http://espelho.exemplo.local/x") == nil || CheckMirror(Ubuntu, "http://espelho.exemplo.local/x") != nil {
		t.Error("sem https, só onde a assinatura é conferida")
	}
}

// O espelho conferido de verdade: com o certificado da CA da casa passa; com o de outra, ou negando o acesso, para antes do disco e conta por quê.
func TestEspelhoQueNaoResponde(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("sem o curl")
	}
	var mu sync.Mutex
	var sinais []string
	codigo := http.StatusOK
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/sinal" {
			sinais = append(sinais, r.PostFormValue("etapa")+"|"+r.PostFormValue("motivo"))
			_, _ = w.Write([]byte("pode\n"))
			return
		}
		if r.URL.Path != "/os/.treeinfo" {
			t.Errorf("pediu %s", r.URL.Path)
		}
		w.WriteHeader(codigo)
	}))
	defer srv.Close()
	roda := func(ca []byte) string {
		k := kit(Kickstart)
		k.Answer.Mirror, k.Signal, k.Token, k.CA = srv.URL+"/os/", srv.URL+"/sinal", "patchd_enr_teste", ca
		raiz := t.TempDir()
		for n, d := range pacote(t, k) {
			if strings.HasSuffix(n, ".sh") {
				d = strings.NewReplacer("/tmp/patchd", raiz+"/patchd", "/dev/tty8 /dev/tty1 /dev/console", raiz+"/tela", "/etc/pki/", raiz+"/pki/").Replace(d)
			}
			escreve(t, raiz, map[string]string{n: d})
		}
		escreve(t, raiz, map[string]string{"bin/sleep": "#!/bin/sh\n[ \"$1\" = 60 ] && kill $PPID\nexit 0\n", "bin/chvt": "#!/bin/sh\n"})
		c := exec.Command("/bin/sh", filepath.Join(raiz, "patchd", "espelho.sh"))
		c.Env = append(os.Environ(), "PATH="+raiz+"/bin:"+os.Getenv("PATH"), "no_proxy=127.0.0.1")
		o, _ := c.CombinedOutput()
		return string(o)
	}
	nossa := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if o := roda(nossa); o != "" {
		t.Errorf("o espelho bom: %s", o)
	}
	mu.Lock()
	codigo = http.StatusForbidden
	mu.Unlock()
	if o := roda(nossa); !strings.Contains(o, "O ESPELHO DOS PACOTES NAO RESPONDEU") || !strings.Contains(o, "403") || !strings.Contains(o, "Nada foi apagado") {
		t.Errorf("acesso negado: %s", o)
	}
	mu.Lock()
	codigo = http.StatusOK
	if len(sinais) != 1 || !strings.HasPrefix(sinais[0], "parou|espelho dos pacotes: ") || !strings.Contains(sinais[0], "403") {
		t.Errorf("o sinal: %q", sinais)
	}
	mu.Unlock()
	if o := roda(nil); !strings.Contains(o, "NAO RESPONDEU") || !strings.Contains(strings.ToLower(o), "certificate") {
		t.Errorf("certificado de CA desconhecida: %s", o)
	}
}
