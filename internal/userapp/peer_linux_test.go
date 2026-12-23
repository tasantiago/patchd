package userapp

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/tasantiago/patchd/internal/localapi"
)

// clienteTCP: este mesmo teste, rodando como outro usuário, tenta ler a página com o endereço certo.
const clienteTCP = "PATCHD_TESTE_CLIENTE"

func TestMain(m *testing.M) {
	if u := os.Getenv(clienteTCP); u != "" {
		r, err := (&http.Client{Timeout: 5 * time.Second}).Get(u)
		if err != nil {
			_, _ = io.WriteString(os.Stdout, "RECUSADO")
			os.Exit(0)
		}
		_ = r.Body.Close()
		_, _ = io.WriteString(os.Stdout, r.Status)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestPaginaSoParaODono(t *testing.T) {
	a := New(func(context.Context, localapi.Request) (localapi.Response, error) { return localapi.Response{}, nil })
	ln, err := a.Listen()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = a.Serve(ctx, ln) }()
	css := a.URL() + "estilo.css"

	r, err := http.Get(css)
	if err != nil || r.StatusCode != http.StatusOK {
		t.Fatalf("a própria pessoa: %v %v", r, err)
	}
	_ = r.Body.Close()

	// O navegador que usa um socket IPv6 para tudo, com o endereço IPv4 mapeado.
	c := http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		return dialMapped(a.Addr)
	}}}
	r, err = c.Get(css)
	switch {
	case errors.Is(err, syscall.EAFNOSUPPORT):
		t.Log("sem IPv6 nesta máquina: esse caso não rodou")
	case err != nil:
		t.Fatalf("socket IPv6: %v", err)
	default:
		_ = r.Body.Close()
	}

	if os.Getuid() != 0 {
		t.Skip("sem root, não dá para fingir ser outro usuário")
	}
	if out := outroUsuario(t, css); out != "RECUSADO" {
		t.Errorf("outro usuário com o endereço copiado do ps: %q", out)
	}
}

// outroUsuario roda este teste como nobody, com o endereço na mão.
func outroUsuario(t *testing.T, u string) string {
	t.Helper()
	bin, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	// A pasta do go test é só do root: uma cópia num lugar que o outro usuário alcança.
	f, err := os.CreateTemp("/tmp", "patchd-cliente-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(bin); err == nil {
		err = f.Chmod(0o755)
	}
	if cerr := f.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	cmd := exec.Command(f.Name())
	cmd.Dir, cmd.Env = "/", []string{clienteTCP + "=" + u}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("cliente: %v", err)
	}
	return string(out)
}

// dialMapped conecta por um socket IPv6 a um endereço IPv4 (::ffff:127.0.0.1), como alguns navegadores.
func dialMapped(addr string) (net.Conn, error) {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "mapeado")
	defer f.Close()
	_ = unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 0)
	if err := unix.Connect(fd, &unix.SockaddrInet6{Port: int(ap.Port()), Addr: netip.AddrFrom16(ap.Addr().As16()).As16()}); err != nil {
		return nil, err
	}
	return net.FileConn(f)
}

func TestDonoDaConexao(t *testing.T) {
	const tabela = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 4100 1 0 100 0 0 10 0
   1: 0100007F:C350 0100007F:1F90 01 00000000:00000000 00:00000000 00000000  1001        0 4200 1 0 20 4 30 10 -1
   2: 0100007F:C351 0100007F:1F90 05 00000000:00000000 00:00000000 00000000     0        0 0 1 0 20 4 30 10 -1
   3: 0000000000000000FFFF00000100007F:C352 0000000000000000FFFF00000100007F:1F90 01 00000000:00000000 00:00000000 00000000  1002        0 4300 1
lixo
`
	srv := netip.MustParseAddrPort("127.0.0.1:8080")
	for _, c := range []struct {
		local string
		uid   int
		ok    bool
	}{
		{"127.0.0.1:50000", 1001, true},
		{"127.0.0.1:50001", 0, false}, // já fechada pelo processo: não vale como root
		{"127.0.0.1:50002", 1002, true},
		{"127.0.0.1:50003", 0, false},
	} {
		uid, ok := socketOwner(strings.NewReader(tabela), netip.MustParseAddrPort(c.local), srv)
		if uid != c.uid || ok != c.ok {
			t.Errorf("%s: %d %v", c.local, uid, ok)
		}
	}
}
