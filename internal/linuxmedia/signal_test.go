package linuxmedia

import (
	"encoding/pem"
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
	"time"
)

// Os sinais, com o sh, o curl e o wget de verdade contra um servidor de verdade, com CA própria.
func TestSinalDoPenDrive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	var mu sync.Mutex
	var pedidos, partidas, discos []string
	responde := "pode\n"
	com := func(f func()) { mu.Lock(); defer mu.Unlock(); f() }
	chegaram := func() (l []string) { com(func() { l, pedidos = pedidos, nil }); return l }
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		com(func() {
			pedidos = append(pedidos, r.Header.Get("Authorization")+" "+r.PostFormValue("etapa")+" "+r.PostFormValue("serie"))
			partidas = append(partidas, r.PostFormValue("apaga")+" "+r.PostFormValue("partida"))
			discos = append(discos, r.PostFormValue("disco")+"|"+r.PostFormValue("modelo")+"|"+r.PostFormValue("tamanho")+"|"+r.PostFormValue("vazio"))
			_, _ = io.WriteString(w, responde)
		})
	}))
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	monta := func(url string) (raiz string, roda func(path, arquivo string, args ...string) string) {
		k := kit(Ubuntu)
		k.Signal, k.Token, k.CA = url, "patchd_enr_teste", ca
		raiz = t.TempDir()
		for n, d := range pacote(t, k) {
			if strings.HasSuffix(n, ".sh") {
				d = strings.NewReplacer("/tmp/patchd", raiz+"/patchd", "/dev/tty8 /dev/tty1 /dev/console", raiz+"/tela", "/sys/class/dmi/id/product_serial", raiz+"/serie").Replace(d)
			}
			escreve(t, raiz, map[string]string{n: d})
		}
		escreve(t, raiz, map[string]string{"serie": "ABC 1200\n", "bin/sleep": "#!/bin/sh\n[ \"$1\" = 60 ] && kill $PPID\nexit 0\n", "bin/chvt": "#!/bin/sh\n"})
		return raiz, func(path, arquivo string, args ...string) string {
			c := exec.Command("/bin/sh", append([]string{filepath.Join(raiz, "patchd", arquivo)}, args...)...)
			c.Env = append(os.Environ(), "D_ID=t10.ATA KINGSTON", "D_MODELO=KINGSTON SA 400", "D_BYTES=512", "D_VAZIO=nao", "PATH="+raiz+"/bin:"+path, "no_proxy=127.0.0.1")
			o, _ := c.CombinedOutput()
			return string(o)
		}
	}
	_, roda := monta(srv.URL + "/api/v1/provision/stage")
	if _, err := exec.LookPath("curl"); err == nil {
		o, l := roda(os.Getenv("PATH"), "sinal.sh", "comecou", "A&B 1"), chegaram()
		if strings.TrimSpace(o) != "pode" || len(l) != 1 || l[0] != "Bearer patchd_enr_teste comecou A&B 1" {
			t.Errorf("curl: %q %q", o, l)
		}
	}
	if w, err := exec.LookPath("wget"); err == nil { // o instalador do Debian não tem o curl
		so := t.TempDir()
		for _, x := range []string{"cat", "dirname", "tr"} {
			p, _ := exec.LookPath(x)
			_ = os.Symlink(p, filepath.Join(so, x))
		}
		_ = os.Symlink(w, filepath.Join(so, "wget"))
		o, l := roda(so, "sinal.sh", "comecou", "A&B 1/2"), chegaram()
		if strings.TrimSpace(o) != "pode" || len(l) != 1 || l[0] != "Bearer patchd_enr_teste comecou AB 12" {
			t.Errorf("wget: %q %q", o, l)
		}
	}
	// Quem apaga sem perguntar diz isso, e em que partida o computador está: a mesma, por mais que ele repita o pedido.
	esta, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	roda(os.Getenv("PATH"), "sinal.sh", "comecou", "A", "apaga")
	com(func() {
		if l := partidas; len(esta) == 0 || l[len(l)-1] != "sim "+strings.TrimSpace(string(esta)) || !strings.HasPrefix(l[0], "nao ") {
			t.Errorf("a partida: %q", l)
		}
		for _, d := range discos { // com o curl e com o wget
			if d != "t10.ATA KINGSTON|KINGSTON SA 400|512|nao" {
				t.Errorf("o disco: %q", d)
			}
		}
	})
	chegaram()
	// A conferência pergunta antes de liberar o disco.
	if o := roda(os.Getenv("PATH"), "confere.sh"); o != "" {
		t.Errorf("autorizada: %s", o)
	}
	com(func() { responde = "nao\n" })
	if o := roda(os.Getenv("PATH"), "confere.sh"); !strings.Contains(o, "NAO ESTA MAIS AUTORIZADA") {
		t.Errorf("desfeita: %s", o)
	}
	// Sem servidor, ele segue: a rede pode não estar pronta, e a autorização já foi dada.
	srv.Close()
	inicio := time.Now()
	if o := roda(os.Getenv("PATH"), "confere.sh"); o != "" || time.Since(inicio) > 20*time.Second {
		t.Errorf("sem servidor: %s em %s", o, time.Since(inicio))
	}
}
