package linuxmedia

import (
	"io"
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

// Quando o instalador falha, o patchd fica sabendo do motivo, e nada que pareça senha sai do computador.
func TestInstaladorQueFalhaAvisa(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	var mu sync.Mutex
	var motivos []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		motivos = append(motivos, r.PostFormValue("etapa")+"|"+r.PostFormValue("motivo"))
		_, _ = io.WriteString(w, "pode\n")
	}))
	defer srv.Close()
	chegaram := func() (l []string) { mu.Lock(); defer mu.Unlock(); l, motivos = motivos, nil; return l }
	for _, f := range []Family{Ubuntu, Kickstart, Debian} {
		t.Run(string(f), func(t *testing.T) {
			k := kit(f)
			k.Signal, k.Token = srv.URL, "patchd_enr_teste"
			raiz := t.TempDir()
			p := pacote(t, k)
			for n, d := range p {
				if strings.HasSuffix(n, ".sh") {
					d = strings.NewReplacer("/var/log/", raiz+"/log/", "/tmp/", raiz+"/tmp/", "/sys/class/dmi/id/product_serial", raiz+"/serie", " /target/", " "+raiz+"/target/").Replace(d)
				}
				escreve(t, raiz, map[string]string{n: d})
			}
			registro := map[Family]string{Ubuntu: "log/installer/curtin-install.log", Kickstart: "tmp/storage.log", Debian: "log/syslog"}[f]
			escreve(t, raiz, map[string]string{"serie": "ABC1200\n", "bin/sleep": "#!/bin/sh\nn=$(cat " + raiz + "/voltas 2>/dev/null); n=$((n+1)); echo $n > " + raiz + "/voltas; [ $n -lt 12 ]\n",
				registro: "tudo bem\nERROR: mkfs failed: No space left on device\nerror: password $6$abc$def failed\nerror for user --token patchd_enr_segredo\ndepois\n"})
			roda := func(arquivo string, args ...string) {
				c := exec.Command("/bin/sh", append([]string{filepath.Join(raiz, "patchd", arquivo)}, args...)...)
				c.Env = append(os.Environ(), "PATH="+raiz+"/bin:"+os.Getenv("PATH"), "no_proxy=127.0.0.1")
				if o, err := c.CombinedOutput(); err != nil && arquivo == "falhou.sh" {
					t.Errorf("%s: %v %s", arquivo, err, o)
				}
			}
			roda("falhou.sh")
			l := chegaram()
			if len(l) != 1 || !strings.HasPrefix(l[0], "falhou|") || !strings.Contains(l[0], "mkfs failed: No space left") {
				t.Fatalf("o aviso: %q", l)
			}
			for _, segredo := range []string{"abc", "segredo", "patchd_enr", "$6$"} {
				if strings.Contains(l[0], segredo) {
					t.Errorf("o aviso leva %q: %q", segredo, l[0])
				}
			}
			// O agente que não chega ao sistema novo também é falha: antes, ninguém ficava sabendo.
			roda("agente.sh", raiz+"/nao-existe", "PC-1")
			if l := chegaram(); len(l) != 1 || !strings.Contains(l[0], "agente: nao achei o sistema novo") {
				t.Errorf("o agente que não chega: %q", l)
			}
			// Cada instalador chama o script no gancho dele.
			gancho := map[Family][2]string{Ubuntu: {"user-data", "  error-commands:\n    - \"sh /run/patchd/patchd/falhou.sh\"\n"}, Kickstart: {"ks.cfg", "%onerror\nsh /run/patchd/patchd/falhou.sh\n%end"},
				Debian: {"preseed.cfg", "vigia.sh </dev/null >/dev/null 2>&1 3>&- &\n"}}[f]
			if !strings.Contains(p[gancho[0]], gancho[1]) {
				t.Errorf("%s não tem o gancho:\n%s", gancho[0], p[gancho[0]])
			}
			if f != Debian {
				return
			}
			// O Debian: sem falha, calado; com a falha que continua, um aviso só; com o agente já no disco, nenhum.
			roda("vigia.sh")
			if l := chegaram(); len(l) != 0 {
				t.Errorf("avisou sem o menu dizer que falhou: %q", l)
			}
			falha := "Dec 29 12:00:00 main-menu[212]: WARNING **: Configuring 'bootstrap-base' failed with error code 1\n"
			escreve(t, raiz, map[string]string{registro: falha, "voltas": "0"})
			roda("vigia.sh")
			if l := chegaram(); len(l) != 1 || !strings.Contains(l[0], "passo bootstrap-base failed with error code 1") {
				t.Errorf("a falha do Debian: %q", l)
			}
			escreve(t, raiz, map[string]string{"target/usr/lib/patchd-primeira-partida/x": "", "voltas": "0"})
			roda("vigia.sh")
			if l := chegaram(); len(l) != 0 {
				t.Errorf("avisou com o agente já no disco: %q", l)
			}
		})
	}
}
