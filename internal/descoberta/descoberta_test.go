package descoberta

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseSpec(t *testing.T) {
	casos := []struct {
		in    string
		text  string
		count uint64
	}{
		{"10.0.0.0/24", "10.0.0.0/24", 256},
		{"10.0.0.0/30", "10.0.0.0/30", 4},
		{"10.1.0.0/16", "10.1.0.0/16", 65536},
		{"172.16.5.3", "172.16.5.3", 1},
		{"192.168.1.10-20", "192.168.1.10-192.168.1.20", 11},
		{"192.168.1.10-192.168.1.12", "192.168.1.10-192.168.1.12", 3},
		{"  10.0.0.1/32 ", "10.0.0.1/32", 1},
	}
	for _, c := range casos {
		sp, err := ParseSpec(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if sp.Text != c.text || sp.Count() != c.count {
			t.Errorf("%s: %q count=%d; queria %q/%d", c.in, sp.Text, sp.Count(), c.text, c.count)
		}
	}
}

func TestParseSpecRecusa(t *testing.T) {
	for _, in := range []string{"", "lixo", "10.0.0.0/8", "::1/64", "10.0.0.5-10.0.0.1", "10.0.0.10-5", "256.1.1.1", "10.0.0.0/33"} {
		if sp, err := ParseSpec(in); err == nil {
			t.Errorf("%q devia recusar; passou como %q", in, sp.Text)
		}
	}
}

func TestScan(t *testing.T) {
	// Falso: .10 é Windows (445, 3389), .22 é SSH (22), .99 não atende. O resto é vazio.
	dial := func(_ context.Context, ip netip.Addr, port int) bool {
		b := ip.As4()
		switch {
		case b[3] == 10:
			return port == 445 || port == 3389
		case b[3] == 22:
			return port == 22
		}
		return false
	}
	a, _ := ParseSpec("10.0.0.0/24")
	b, _ := ParseSpec("10.0.0.8-10.0.0.24") // sobrepõe .10 e .22: não conta duas vezes
	found, scanned, partial := Scan(context.Background(), []Spec{a, b}, Options{Dial: dial, Concurrency: 32})
	if partial || scanned != 256 {
		t.Fatalf("sondados=%d parcial=%v", scanned, partial)
	}
	if len(found) != 2 {
		t.Fatalf("achou %d: %+v", len(found), found)
	}
	if found[0].IP.String() != "10.0.0.10" || found[0].OS != "windows" || !slices.Equal(found[0].Ports, []int{445, 3389}) {
		t.Errorf("primeiro: %+v", found[0])
	}
	if found[1].IP.String() != "10.0.0.22" || found[1].OS != "ssh" {
		t.Errorf("segundo: %+v", found[1])
	}
}

func TestScanCanceledCountsCompletedAddresses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sp, _ := ParseSpec("192.0.2.0/24")
	found, scanned, _ := Scan(ctx, []Spec{sp}, Options{Dial: func(context.Context, netip.Addr, int) bool { t.Error("canceled scan dialed"); return false }})
	if len(found) != 0 || scanned != 0 {
		t.Fatalf("canceled scan: %d findings, %d completed", len(found), scanned)
	}
}

func TestScanTeto(t *testing.T) {
	sp, _ := ParseSpec("10.0.0.0/16")
	var dialed atomic.Int64
	dial := func(_ context.Context, _ netip.Addr, _ int) bool { dialed.Add(1); return false }
	_, scanned, partial := Scan(context.Background(), []Spec{sp}, Options{Dial: dial, Concurrency: 64, Ports: []int{445}})
	if !partial || scanned != MaxScanHosts {
		t.Fatalf("sondados=%d parcial=%v (queria %d/true)", scanned, partial, MaxScanHosts)
	}
	if got := dialed.Load(); got != MaxScanHosts {
		t.Fatalf("sondagens=%d; esperado %d", got, MaxScanHosts)
	}
}

func TestInstallHints(t *testing.T) {
	win := InstallHints("10.0.0.10", "", "windows")
	if len(win) != 3 {
		t.Fatalf("windows: %d dicas", len(win))
	}
	metodos := []string{win[0].Method, win[1].Method, win[2].Method}
	if !slices.Equal(metodos, []string{"powershell", "gpo", "ferramenta"}) {
		t.Errorf("métodos: %v", metodos)
	}
	for _, h := range win {
		if !strings.Contains(h.Command, "msiexec") || !strings.Contains(h.Command, " /qn") || !strings.Contains(h.Command, "patchd-agente-") {
			t.Errorf("%s sem o instalador calado: %s", h.Method, h.Command)
		}
		// A GPO e a ferramenta miram muitas máquinas, não um IP.
		if h.Method == "powershell" && !strings.Contains(h.Command, "10.0.0.10") {
			t.Errorf("%s sem IP: %s", h.Method, h.Command)
		}
		// O que os antivírus acusam não entra (docs/antivirus.md).
		for _, ruim := range []string{"psexec", "bypass", "encodedcommand", "schtasks", "wmic"} {
			if strings.Contains(strings.ToLower(h.Command+h.Note), ruim) {
				t.Errorf("%s com %q: %s", h.Method, ruim, h.Command)
			}
		}
		for _, separado := range []string{"patchd-token.txt", "ca.crt", "-enroll-token-file"} { // um arquivo só
			if strings.Contains(h.Command, separado) {
				t.Errorf("%s pede o %s à parte", h.Method, separado)
			}
		}
	}
	if ssh := InstallHints("10.0.0.22", "", "ssh"); len(ssh) != 1 || ssh[0].Method != "ssh" || !strings.Contains(ssh[0].Command, "ip=10.0.0.22\n") {
		t.Fatalf("ssh: %+v", ssh)
	}
	if amb := InstallHints("10.0.0.5", "", ""); len(amb) != 4 { // sem palpite: os dois lados
		t.Fatalf("ambíguo: %d", len(amb))
	}
}

// Pelo nome, o WinRM do domínio funciona direto; o IP precisaria estar nos hosts confiáveis. O nome vem da rede: só entra o que é um nome.
func TestInstallHintsPeloNome(t *testing.T) {
	ps := InstallHints("192.0.2.5", "pc-sala-12.exemplo.local", "windows")[0]
	if !strings.Contains(ps.Command, "$pc = 'pc-sala-12.exemplo.local'   # 192.0.2.5\n") || strings.Contains(ps.Note, "TrustedHosts") {
		t.Errorf("%s\n%s", ps.Command, ps.Note)
	}
	for _, ruim := range []string{"", "x'; Remove-Item C:\\ -Recurse #", "pc\nmal", "pc sala", "-ruim", "$(mal)", strings.Repeat("a", 300)} {
		ps := InstallHints("192.0.2.5", ruim, "windows")[0]
		if !strings.Contains(ps.Command, "$pc = '192.0.2.5'   # ") || (ruim != "" && strings.Contains(ps.Command, ruim)) || !strings.Contains(ps.Note, "TrustedHosts 192.0.2.5.") {
			t.Errorf("%q: %s\n%s", ruim, ps.Command, ps.Note)
		}
	}
}

// Nomes fixos numa pasta em que qualquer usuário cria arquivos deixariam alguém da máquina trocar o
// instalador que o administrador vai rodar, ou ler o token.
func TestInstallHintsSemNomeFixoEmPastaDeTodos(t *testing.T) {
	for _, h := range InstallHints("192.0.2.5", "", "") {
		for _, ruim := range []string{`Temp\patchd-agent`, `Temp\instalador`, "/tmp/"} {
			if strings.Contains(h.Command, ruim) {
				t.Errorf("%s: %q em\n%s", h.Method, ruim, h.Command)
			}
		}
	}
}

// O comando do SSH rodado de verdade, com ssh, scp, sudo e instaladores de mentira nesta máquina.
func TestComandoSSHRoda(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("sem bash")
	}
	for arquivo, quer := range map[string]string{
		"patchd-agente_0.90.0_amd64.deb":  "apt-get install -y ./patchd-agente_0.90.0_amd64.deb",
		"patchd-agente-0.90.0.x86_64.rpm": "zypper -n install --allow-unsigned-rpm ./patchd-agente-0.90.0.x86_64.rpm",
		"patchd-0.90.0.pkg":               "installer -pkg ./patchd-0.90.0.pkg -target /",
	} {
		bin, work, remote := t.TempDir(), t.TempDir(), t.TempDir()
		write := func(dir, name, text string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		write(bin, "ssh", "#!/bin/bash\n[ \"$1\" = -t ] && shift\nshift\nexec bash -c \"$*\"\n")
		write(bin, "scp", "#!/bin/bash\na=(\"$@\"); n=$((${#a[@]}-1)); exec cp \"${a[@]:0:$n}\" \"${a[$n]#*:}\"\n")
		write(bin, "sudo", "#!/bin/bash\nexec \"$@\"\n")
		write(bin, "mktemp", "#!/bin/bash\nexec /usr/bin/mktemp -d "+remote+"/XXXXXX\n") // o do macOS não olha o TMPDIR
		// O instalador de mentira anota o que recebeu, a permissão da pasta e o que leu.
		for _, n := range []string{"apt-get", "zypper", "installer"} {
			write(bin, n, "#!/bin/bash\necho \""+n+" $*\" > "+work+"/opcoes\nls -ld \"$PWD\" | cut -c1-10 > "+work+"/pasta\ncat ./patchd-* > "+work+"/lido\nexit 1\n")
		}
		write(work, arquivo, "o instalador")
		cmd := exec.Command(bash, "-c", InstallHints("192.0.2.5", "", "ssh")[0].Command)
		cmd.Dir, cmd.Env = work, append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		read := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(work, name))
			return strings.TrimSpace(string(b))
		}
		if o := read("opcoes"); o != quer {
			t.Errorf("%s: %q", arquivo, o)
		}
		if p := read("pasta"); p != "drwx------" {
			t.Errorf("pasta de passagem: %q", p)
		}
		if read("lido") != "o instalador" {
			t.Error("o instalador não chegou")
		}
		if rest, _ := os.ReadDir(remote); len(rest) != 0 {
			t.Error("a pasta com o token ficou, mesmo com a instalação falhando")
		}
	}
}
