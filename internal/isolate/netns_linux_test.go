package isolate

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// O nftables de verdade, numa rede só do teste (unshare -n): as regras nunca tocam na máquina que
// roda os testes. Precisa de root e do nft; sem eles, pula.
func TestNftablesDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TESTE_NETNS") == "1" {
		dentroDaRede(t)
		return
	}
	if os.Geteuid() != 0 {
		t.Skip("precisa de root")
	}
	if !newFirewall().(nftFirewall).exists() {
		t.Skip("sem o nft")
	}
	cmd := exec.Command("unshare", "-n", os.Args[0], "-test.run=^TestNftablesDeVerdade$", "-test.v")
	cmd.Env = append(os.Environ(), "PATCHD_TESTE_NETNS=1")
	out, err := cmd.CombinedOutput()
	if err != nil && (strings.Contains(string(out), "unshare failed") || strings.Contains(string(out), "SEM_NFT")) {
		t.Skipf("esta máquina não deixa criar a rede do teste: %s", out)
	}
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}

// ligar dá um endereço a uma placa da rede do teste e a liga (sem depender do comando ip).
func ligar(t *testing.T, name, addr string) {
	t.Helper()
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	r, err := unix.NewIfreq(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetInet4Addr(netip.MustParseAddr(addr).AsSlice()); err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlIfreq(fd, unix.SIOCSIFADDR, r); err != nil {
		t.Fatalf("endereço em %s: %v", name, err)
	}
	r, _ = unix.NewIfreq(name)
	r.SetUint16(unix.IFF_UP | unix.IFF_RUNNING)
	if err := unix.IoctlIfreq(fd, unix.SIOCSIFFLAGS, r); err != nil {
		t.Fatalf("ligar %s: %v", name, err)
	}
}

// ponte cria uma ponte vazia, que faz as vezes da placa de rede. "": o núcleo não a tem.
func ponte(t *testing.T) string {
	t.Helper()
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	name, err := unix.BytePtrFromString("pteste0")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.SIOCBRADDBR, uintptr(unsafe.Pointer(name))); e != 0 {
		t.Logf("sem a ponte: %v", e)
		return ""
	}
	return "pteste0"
}

func dentroDaRede(t *testing.T) {
	list, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range list {
		if i.Flags&net.FlagUp != 0 {
			t.Fatalf("isto não é a rede do teste: a placa %s está ligada", i.Name)
		}
	}
	fw, ctx := newFirewall().(nftFirewall), context.Background()
	if err := fw.Remove(ctx, nil); err != nil { // apagar o que não existe não é erro; e o núcleo tem o nftables?
		t.Logf("SEM_NFT %v", err)
		os.Exit(3)
	}
	if fw.Active(ctx) {
		t.Fatal("ativo sem nenhuma regra")
	}
	ligar(t, "lo", "127.0.0.1")
	placa := ponte(t)
	if placa != "" {
		ligar(t, placa, "198.51.100.77")
		// Sem saída para a internet, a rota falta antes de o firewall olhar: a prova vai ao servidor.
		s := ap("198.51.100.10:8443")
		if outBlocked(ctx, s) {
			t.Error("sem regra nenhuma, disse que bloqueia")
		}
		if _, err := fw.Apply(ctx, Plan{Servers: []netip.AddrPort{s}}); err != nil {
			t.Fatal(err)
		}
		if !outBlocked(ctx, s) {
			t.Error("sem rota para a internet, a prova não viu o bloqueio")
		}
		ligar(t, placa, "192.0.2.77")
	}
	// Recusada na hora é a regra; a que espera a resposta de um vizinho que não existe passou por ela.
	passa := func(network, addr string) bool {
		c, err := net.DialTimeout(network, addr, 400*time.Millisecond)
		if err == nil {
			defer c.Close()
			_, err = c.Write([]byte("x"))
		}
		return err == nil || !refusedHere(err)
	}
	p := Plan{Servers: []netip.AddrPort{ap("192.0.2.10:8443")}, DNS: []netip.Addr{ip("192.0.2.53"), ip("2001:db8::53")}}.Normalize()
	for range 2 { // a segunda troca a tabela que já existe
		if _, err := fw.Apply(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if !fw.Active(ctx) {
		t.Fatal("as regras não estão lá")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if !passa("tcp", l.Addr().String()) {
		t.Error("o próprio computador ficou sem falar consigo")
	}
	if placa == "" {
		t.Log("sem placa nesta rede: só a gramática das regras foi conferida")
		return
	}
	for addr, want := range map[string]bool{"tcp 192.0.2.10:8443": true, "tcp 192.0.2.10:445": false, "tcp 192.0.2.99:443": false,
		"udp 192.0.2.53:53": true, "tcp 192.0.2.53:53": true, "tcp 192.0.2.53:445": false, "udp 192.0.2.99:53": false} {
		network, dst, _ := strings.Cut(addr, " ")
		if got := passa(network, dst); got != want {
			t.Errorf("isolado, %s: passa=%v, quero %v", addr, got, want)
		}
	}
	servidor := p.Servers[0]
	if !outBlocked(ctx, servidor) {
		t.Error("a conferência do bloqueio não o viu")
	}
	if err := fw.Remove(ctx, nil); err != nil || fw.Active(ctx) {
		t.Fatalf("voltar à rede: %v", err)
	}
	if !passa("tcp", "192.0.2.99:443") || outBlocked(ctx, servidor) {
		t.Error("de volta à rede, e continua bloqueado")
	}
}
