package linuxmedia

import (
	"archive/zip"
	"bytes"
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

func pacote(t *testing.T, k Kit) map[string]string {
	t.Helper()
	var b bytes.Buffer
	if err := k.Write(&b); err != nil {
		t.Fatal(err)
	}
	return abre(t, b.Bytes())
}

func abre(t *testing.T, dados []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(dados), int64(len(dados)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		d, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(d)
	}
	return out
}

func kit(f Family) Kit {
	k := Kit{Answer: Answer{Family: f, Computer: "PC-041200", Language: "pt_BR", Keyboard: "br", TimeZone: "America/Porto_Velho", Account: "suporte", PasswordHash: HashPassword("senha-de-teste")},
		Password: "senha-de-teste", Order: 7, Tombo: "41200", Serial: "ABC 1200", Image: "Linux", Agent: []byte("pacote"), Format: "deb", Signal: "https://patchd.exemplo.local/api/v1/provision/stage", Token: "patchd_enr_teste", At: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	if f == Kickstart {
		k.Format = "rpm"
	}
	return k
}

func tem(t *testing.T, onde, s string, quer ...string) {
	t.Helper()
	for _, q := range quer {
		if !strings.Contains(s, q) {
			t.Errorf("%s: sem %q\n%s", onde, q, s)
		}
	}
}

func TestPacotesDoLinux(t *testing.T) {
	apaga := map[Family]string{Ubuntu: "  storage:", Kickstart: "%include /tmp/patchd-disco.ks", Debian: "partman-auto/method"}
	resposta := map[Family]string{Ubuntu: "user-data", Kickstart: "ks.cfg", Debian: "preseed.cfg"}
	for f, arquivo := range resposta {
		k := kit(f)
		p := pacote(t, k)
		r := p[arquivo]
		tem(t, arquivo, r, "PC-041200", "pt_BR.UTF-8", "America/Porto_Velho", "suporte", k.Answer.PasswordHash, "sh /run/patchd/patchd/confere.sh", "sh /run/patchd/patchd/agente.sh")
		if strings.Contains(r, k.Password) || strings.Contains(r, apaga[f]) || strings.Contains(r, onlyArg) {
			t.Errorf("%s: a senha em claro, ou o disco apagado sem ninguém pedir\n%s", arquivo, r)
		}
		if f == Ubuntu && !strings.HasPrefix(p["meta-data"], "instance-id: ") { // sem ele, o NoCloud ignora a resposta inteira
			t.Errorf("meta-data: %q", p["meta-data"])
		}
		if p["patchd/agente."+k.Format] != "pacote" {
			t.Errorf("%s: sem o pacote do agente", f)
		}
		tem(t, "LEIA-ME", p["patchd/LEIA-ME.txt"], k.Password, "ficha nº 7", "ABC 1200", "Escolha na tela o disco")
		tem(t, "confere.sh", p["patchd/confere.sh"], "CERTA='ABC 1200'", "A ficha e do PC-041200")
		for nome, d := range p {
			if strings.HasSuffix(nome, ".sh") && (strings.Contains(d, "{{") || strings.Contains(d, "\r")) {
				t.Errorf("%s: sobrou uma marca ou um CR", nome)
			}
		}
		k.Answer.WipeOnlyDisk = true
		p = pacote(t, k)
		tem(t, arquivo, p[arquivo], apaga[f], "confere.sh um-disco")
		tem(t, "LEIA-ME", p["patchd/LEIA-ME.txt"], "APAGADO INTEIRO")
		k.Serial = ""
		if err := k.Write(io.Discard); err == nil {
			t.Errorf("%s: apagaria sem conferir o computador", f)
		}
	}
	// Sem conta, o instalador pergunta.
	k := kit(Ubuntu)
	k.Answer.Account, k.Answer.PasswordHash = "", ""
	tem(t, "sem conta", pacote(t, k)["user-data"], "    - identity\n", "    - storage\n")
	for _, s := range []string{"A'B", `A"B`, "A$B", "A`B", "A\nB", "SÉRIE", `A\B`, "{{FICHA}}"} {
		k := kit(Ubuntu)
		k.Serial = s
		if err := k.Write(io.Discard); err == nil {
			t.Errorf("aceitou a série %q dentro do script", s)
		}
	}
}

func TestRespostaRecusaOQueNaoServe(t *testing.T) {
	for nome, muda := range map[string]func(*Answer){
		"instalador": func(a *Answer) { a.Family = "suse" }, "nome": func(a *Answer) { a.Computer = "PC 1" }, "idioma": func(a *Answer) { a.Language = "pt-BR" },
		"teclado": func(a *Answer) { a.Keyboard = "br'" }, "fuso": func(a *Answer) { a.TimeZone = "x y" }, "conta sem senha": func(a *Answer) { a.PasswordHash = "" },
		"senha em claro": func(a *Answer) { a.PasswordHash = "senha" }, "root": func(a *Answer) { a.Account = "root" }, "conta": func(a *Answer) { a.Account = "Suporte" },
		"grupo": func(a *Answer) { a.Environment = "Windows 11 Pro" },
	} {
		a := kit(Kickstart).Answer
		if muda(&a); a.Validate() == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	if l, k := FromScreen("", ""); l != "pt_BR" || k != "br" {
		t.Error(l, k)
	}
	if l, k := FromScreen("en-US", "0409:00020409"); l != "en_US" || k != "us:intl" {
		t.Error(l, k)
	}
}

// O user-data é YAML: quem sabe ler confere (o python dos runners tem o módulo; sem ele, a máquina virtual é que provou).
func TestOYAMLSeLe(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil || exec.Command(py, "-c", "import yaml").Run() != nil {
		t.Skip("sem o python com yaml")
	}
	k := kit(Ubuntu)
	k.Answer.WipeOnlyDisk, k.Answer.Keyboard = true, "us:intl"
	c := exec.Command(py, "-I", "-c", `import sys, yaml
a = yaml.safe_load(sys.stdin)["autoinstall"]
print(a["identity"]["hostname"], a["keyboard"]["variant"], a["storage"]["layout"]["match"]["path"], len(a["early-commands"]), a["late-commands"][0], a["timezone"])`)
	c.Stdin = strings.NewReader(pacote(t, k)["user-data"])
	o, err := c.CombinedOutput()
	if g := strings.TrimSpace(string(o)); err != nil || g != "PC-041200 intl PATCHD_DISCO 3 sh /run/patchd/patchd/agente.sh /target 'PC-041200' America/Porto_Velho" {
		t.Errorf("%v: %s", err, g)
	}
}

func escreve(t *testing.T, raiz string, m map[string]string) {
	t.Helper()
	for n, d := range m {
		p := filepath.Join(raiz, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// A conferência, rodada de verdade no sh, com um /sys de mentira. Quando ela para, espera ser desligada: aqui, o sleep de mentira a derruba.
func TestConferencia(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	k := kit(Ubuntu)
	k.Answer.WipeOnlyDisk, k.Until = true, time.Now().Add(-2*time.Hour) // venceu há pouco: dentro da folga do relógio
	script := pacote(t, k)["patchd/confere.sh"]
	k.Until = time.Now().Add(-25 * time.Hour)
	vencido := pacote(t, k)["patchd/confere.sh"]
	sata, usb := "../devices/pci0/ata1/block/", "../devices/pci0/usb1/1-1/block/"
	for nome, c := range map[string]struct {
		serie  string
		discos map[string][3]string // nome: onde, removível, tamanho
		arg    string
		quer   string // o disco escolhido; vazio com aviso: parou
		aviso  string
	}{
		"certo":                 {"abc  1200 \n", map[string][3]string{"sda": {sata, "0", "1000"}, "sdb": {usb, "1", "50"}, "sdc": {usb, "0", "50"}, "sr0": {sata, "1", "9"}, "loop0": {sata, "0", "9"}}, "um-disco", "/dev/sda", ""},
		"outra série":           {"XYZ", map[string][3]string{"sda": {sata, "0", "1000"}}, "um-disco", "", "ESTE NAO E O COMPUTADOR"},
		"sem série":             {"", map[string][3]string{"sda": {sata, "0", "1000"}}, "um-disco", "", "Este computador diz: nada"},
		"dois discos":           {"ABC 1200", map[string][3]string{"sda": {sata, "0", "1000"}, "nvme0n1": {sata, "0", "1000"}}, "um-disco", "", "tem 2 discos internos"},
		"nenhum disco":          {"ABC 1200", map[string][3]string{"sdb": {usb, "0", "50"}, "sda": {sata, "0", "0"}}, "um-disco", "", "NAO ENXERGA NENHUM DISCO"},
		"vencida":               {"ABC 1200", map[string][3]string{"sda": {sata, "0", "1000"}}, "vencida", "", "VENCEU"},
		"dois discos, escolher": {"ABC 1200", map[string][3]string{"sda": {sata, "0", "1000"}, "sdb": {sata, "0", "1000"}}, "", "", ""},
	} {
		t.Run(nome, func(t *testing.T) {
			raiz := t.TempDir()
			m := map[string]string{"sys/class/dmi/id/product_serial": c.serie, "bin/sleep": "#!/bin/sh\nkill $PPID\n", "bin/chvt": "#!/bin/sh\n", "tmp/x": ""}
			for d, x := range c.discos {
				p := filepath.Join("sys/block", x[0], d)
				m[p+"/removable"], m[p+"/size"] = x[1]+"\n", x[2]+"\n"
			}
			escreve(t, raiz, m)
			_ = os.MkdirAll(filepath.Join(raiz, "sys/block"), 0o755)
			for d, x := range c.discos {
				if err := os.Symlink(x[0]+d, filepath.Join(raiz, "sys/block", d)); err != nil {
					t.Fatal(err)
				}
			}
			s := strings.NewReplacer("/sys/", raiz+"/sys/", "/tmp/", raiz+"/tmp/", "/dev/tty8 /dev/tty1 /dev/console", raiz+"/tmp/tela").Replace(map[bool]string{true: vencido, false: script}[c.arg == "vencida"])
			escreve(t, raiz, map[string]string{"confere.sh": s, "sinal.sh": "#!/bin/sh\necho pode\n"})
			cmd := exec.Command("sh", filepath.Join(raiz, "confere.sh"), c.arg)
			cmd.Env = append(os.Environ(), "PATH="+raiz+"/bin:"+os.Getenv("PATH"))
			o, err := cmd.CombinedOutput()
			disco, _ := os.ReadFile(filepath.Join(raiz, "tmp/patchd-disco"))
			if g := strings.TrimSpace(string(disco)); g != c.quer {
				t.Errorf("disco %q, quero %q\n%s", g, c.quer, o)
			}
			if (err != nil) != (c.aviso != "") || !strings.Contains(string(o), c.aviso) {
				t.Errorf("%v\n%s", err, o)
			}
			if tela, _ := os.ReadFile(filepath.Join(raiz, "tmp/tela")); c.aviso != "" && !strings.Contains(string(tela), "Nada foi apagado") {
				t.Error("o aviso não foi à tela")
			}
		})
	}
}

// O que fica no sistema novo, e o que a primeira partida faz com ele.
func TestPrimeiraPartida(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	for _, f := range []Family{Ubuntu, Kickstart} {
		raiz := t.TempDir()
		k := kit(f)
		k.Signal = "" // aqui não há servidor a quem contar
		p := pacote(t, k)
		for n, d := range p {
			escreve(t, filepath.Join(raiz, "pendrive"), map[string]string{n: d})
		}
		alvo := filepath.Join(raiz, "alvo")
		if o, err := exec.Command("sh", filepath.Join(raiz, "pendrive/patchd/agente.sh"), alvo, "PC-041200").CombinedOutput(); err == nil {
			t.Errorf("sem o sistema novo montado: %s", o)
		}
		escreve(t, alvo, map[string]string{"etc/systemd/system/x": "", "etc/hostname": "", "bin/systemctl": "#!/bin/sh\necho \"$@\" >> " + raiz + "/systemctl\n", "bin/sleep": "#!/bin/sh\n",
			"bin/dpkg": "#!/bin/sh\nn=$(cat " + raiz + "/vezes 2>/dev/null)\necho x$n > " + raiz + "/vezes\n[ \"$n\" = xx ] && echo \"$@\" > " + raiz + "/instalou\n"})
		if err := os.Rename(filepath.Join(alvo, "bin/dpkg"), filepath.Join(alvo, "bin", map[string]string{"deb": "dpkg", "rpm": "dnf"}[k.Format])); err != nil {
			t.Fatal(err)
		}
		if o, err := exec.Command("sh", filepath.Join(raiz, "pendrive/patchd/agente.sh"), alvo, "PC-041200").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, o)
		}
		if b, _ := os.ReadFile(filepath.Join(alvo, "etc/hostname")); string(b) != "PC-041200\n" {
			t.Errorf("o nome: %q", b)
		}
		pasta := filepath.Join(alvo, firstDir)
		if i, err := os.Stat(pasta); err != nil || i.Mode().Perm() != 0o700 {
			t.Errorf("a pasta com o token: %v %v", i, err)
		}
		if l, err := os.Readlink(filepath.Join(alvo, "etc/systemd/system/multi-user.target.wants/patchd-primeira-partida.service")); err != nil || l != "/etc/systemd/system/patchd-primeira-partida.service" {
			t.Errorf("a unidade não foi ligada: %q %v", l, err)
		}
		s, _ := os.ReadFile(filepath.Join(pasta, "instalar.sh"))
		escreve(t, raiz, map[string]string{"i.sh": strings.NewReplacer(firstDir, pasta, "/etc/systemd", alvo+"/etc/systemd").Replace(string(s))})
		c := exec.Command("sh", filepath.Join(raiz, "i.sh"))
		c.Env = append(os.Environ(), "PATH="+alvo+"/bin:"+os.Getenv("PATH"))
		if o, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, o)
		}
		// O gerenciador de pacotes estava ocupado duas vezes; na terceira instalou, e nada ficou para trás.
		if b, _ := os.ReadFile(filepath.Join(raiz, "instalou")); !strings.Contains(string(b), "./agente."+k.Format) {
			t.Errorf("instalou: %q", b)
		}
		for _, x := range []string{pasta, filepath.Join(alvo, "etc/systemd/system/patchd-primeira-partida.service")} {
			if _, err := os.Stat(x); err == nil {
				t.Errorf("sobrou %s", x)
			}
		}
	}
}

// Para o scripts/antivirus.sh: os arquivos do pen drive, soltos numa pasta.
func TestPenDriveParaOsAntivirus(t *testing.T) {
	dir := os.Getenv("PATCHD_TEST_PENDRIVE")
	if dir == "" {
		t.Skip("PATCHD_TEST_PENDRIVE não definido: é do scripts/antivirus.sh")
	}
	for _, f := range []Family{Ubuntu, Kickstart, Debian} {
		k := kit(f)
		k.Answer.WipeOnlyDisk, k.Until, k.Signal, k.Token, k.CA = true, time.Now().Add(72*time.Hour), "https://patchd.exemplo/api/v1/provision/stage", "patchd_enr_exemplo", []byte("ca")
		for nome, d := range pacote(t, k) {
			escreve(t, filepath.Join(dir, string(f)), map[string]string{nome: d})
		}
		escreve(t, filepath.Join(dir, string(f)+"-varios"), pacoteDeVarios(t, bancada(f)))
	}
}

// Apagar sem perguntar só com um "pode" do servidor: enquanto ele não responde, ou diz que já foi, o pen drive avisa, espera e pergunta de novo. Quem escolhe o disco na
// tela não espera por ninguém.
func TestApagarEsperaOServidor(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	k := kit(Debian)
	k.Answer.WipeOnlyDisk = true
	script := pacote(t, k)["patchd/confere.sh"]
	for nome, c := range map[string]struct {
		arg       string
		respostas []string // uma por pergunta; acabaram: "nao"
		segue     bool
		perguntas int
		tela      []string
	}{
		"pode":                     {"um-disco", []string{"pode"}, true, 1, nil},
		"sem resposta, e volta":    {"um-disco", []string{"", "", "pode"}, true, 3, []string{"NAO RESPONDE", "chvt 3"}},
		"já apagou, e liberam":     {"um-disco", []string{"repetida", "repetida", "pode"}, true, 3, []string{"JA APAGOU ESTE COMPUTADOR UMA VEZ", "libere na ficha 7"}},
		"já apagou, e desfazem":    {"um-disco", []string{"repetida"}, false, 2, []string{"NAO ESTA MAIS AUTORIZADA"}},
		"uma página no meio":       {"um-disco", []string{"<html>entre na rede</html>", "nao"}, false, 2, []string{"NAO RESPONDE", "NAO ESTA MAIS AUTORIZADA"}},
		"outro disco, e liberam":   {"um-disco", []string{"disco", "pode"}, true, 2, []string{"O DISCO NAO E O QUE SE ESPERAVA", "KINGSTON SA400, 512 GB", "libere na ficha 7"}},
		"escolher, sem resposta":   {"", []string{""}, true, 1, nil},
		"escolher, não autorizada": {"", []string{"nao"}, false, 1, []string{"NAO ESTA MAIS AUTORIZADA"}},
	} {
		t.Run(nome, func(t *testing.T) {
			raiz := t.TempDir()
			m := map[string]string{"sys/class/dmi/id/product_serial": "ABC 1200\n", "sys/class/tty/tty0/active": "tty3\n", "tmp/x": "", "n": "0",
				"bin/sleep": "#!/bin/sh\n[ $1 = 60 ] && kill $PPID\nexit 0\n", "bin/chvt": "#!/bin/sh\necho chvt $1\n",
				"sys/block/sda/removable": "0\n", "sys/block/sda/size": "1000215216\n", "sys/block/sda/device/wwid": "t10.ATA     KINGSTON SA400 'x'\n", "sys/block/sda/device/model": "KINGSTON SA400  \n",
				"dev/sda":  strings.Repeat("\x00", 1<<20),
				"sinal.sh": "#!/bin/sh\nN=$(cat RAIZ/n); N=$((N + 1)); echo $N > RAIZ/n\necho \"$*\" >> RAIZ/pedidos\necho \"$D_ID|$D_MODELO|$D_BYTES|$D_VAZIO\" >> RAIZ/disco\n[ -f RAIZ/r$N ] && cat RAIZ/r$N || echo nao\n"}
			for i, r := range c.respostas {
				m[fmt.Sprintf("r%d", i+1)] = r
			}
			m["sinal.sh"] = strings.ReplaceAll(m["sinal.sh"], "RAIZ", raiz)
			m["confere.sh"] = strings.NewReplacer("/sys/", raiz+"/sys/", "/tmp/", raiz+"/tmp/", "/dev/tty8 /dev/tty1 /dev/console", raiz+"/tmp/tela", "DISCO=/dev/$n", "DISCO="+raiz+"/dev/$n", "${DISCO#/dev/}", "${DISCO##*/}").Replace(script)
			escreve(t, raiz, m)
			cmd := exec.Command("sh", filepath.Join(raiz, "confere.sh"), c.arg)
			cmd.Env = append(os.Environ(), "PATH="+raiz+"/bin:"+os.Getenv("PATH"))
			o, err := cmd.CombinedOutput()
			if (err == nil) != c.segue {
				t.Errorf("segue: %v\n%s", err, o)
			}
			n, _ := os.ReadFile(filepath.Join(raiz, "n"))
			if strings.TrimSpace(string(n)) != fmt.Sprint(c.perguntas) {
				t.Errorf("perguntou %s vezes, quero %d", n, c.perguntas)
			}
			tem(t, "a tela", string(o), c.tela...)
			if n := strings.Count(string(o), "JA APAGOU"); n > 1 {
				t.Errorf("o mesmo aviso saiu %d vezes", n)
			}
			quer := "comecou ABC 1200"
			if c.arg != "" {
				quer += " apaga"
				if d, _ := os.ReadFile(filepath.Join(raiz, "disco")); !strings.HasPrefix(string(d), "t10.ATA KINGSTON SA400 x|KINGSTON SA400|512110190592|sim\n") {
					t.Errorf("o disco: %s", d)
				}
			}
			if p, _ := os.ReadFile(filepath.Join(raiz, "pedidos")); !strings.HasPrefix(string(p), quer+"\n") {
				t.Errorf("o pedido: %s", p)
			}
		})
	}
	k.Signal = ""
	if err := k.Write(io.Discard); err == nil || !strings.Contains(err.Error(), "não tem a quem perguntar") {
		t.Errorf("sem servidor: %v", err)
	}
}

// O servidor que não responde: o aviso diz o que dá para ver dali, e muda quando a causa muda.
func TestDizPorQueOServidorNaoResponde(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("o script é do Linux")
	}
	const endereco, rota = "2: eth0: <UP>\n    link/ether 00:00:5e:00:53:01\n    inet 192.0.2.77/24 brd 192.0.2.255 scope global eth0\n", "default via 192.0.2.1 dev eth0\n192.0.2.0/24 dev eth0 scope link\n"
	const lo = "1: lo: <LOOPBACK>\n    inet 127.0.0.1/8 scope host lo\n"
	k := kit(Ubuntu)
	k.Answer.WipeOnlyDisk = true
	script := pacote(t, k)["patchd/confere.sh"]
	for nome, c := range map[string]struct {
		addr, route, data string
		diz               string
	}{
		"sem endereço":     {lo, "", "", "nao recebeu endereco de rede"},
		"só o automático":  {lo + "    inet 169.254.10.2/16 scope link eth0\n", "", "", "nao recebeu endereco de rede"},
		"relógio atrasado": {lo + endereco, rota, "2015-01-01", "marca 01/01/2015, e por isso o certificado do servidor e recusado"},
		"não alcança":      {lo + endereco, rota, "", "tem o endereco 192.0.2.77, e sai por 192.0.2.1. Veja se patchd.exemplo.local abre desta rede."},
		"sem roteador":     {lo + endereco, "192.0.2.0/24 dev eth0 scope link\n", "", "sai por nenhum roteador"},
	} {
		t.Run(nome, func(t *testing.T) {
			raiz := t.TempDir()
			m := map[string]string{"sys/class/dmi/id/product_serial": "ABC 1200\n", "sys/class/tty/tty0/active": "tty1\n", "tmp/x": "", "n": "0", "addr": c.addr, "route": c.route,
				"sys/block/sda/removable": "0\n", "sys/block/sda/size": "1000\n", "dev/sda": "x",
				"bin/sleep": "#!/bin/sh\nexit 0\n", "bin/chvt": "#!/bin/sh\n", "bin/ip": "#!/bin/sh\ncat " + raiz + "/$1\n",
				// Pergunta três vezes sem resposta, e então pode: o aviso igual não se repete.
				"sinal.sh": "#!/bin/sh\nN=$(cat " + raiz + "/n); N=$((N + 1)); echo $N > " + raiz + "/n\n[ $N -gt 3 ] && echo pode\nexit 0\n"}
			if c.data != "" {
				m["bin/date"] = "#!/bin/sh\nexec /bin/date -d '" + c.data + " 12:00' \"$@\"\n"
			}
			m["confere.sh"] = strings.NewReplacer("/sys/", raiz+"/sys/", "/tmp/", raiz+"/tmp/", "/dev/tty8 /dev/tty1 /dev/console", raiz+"/tmp/tela", "DISCO=/dev/$n", "DISCO="+raiz+"/dev/$n", "${DISCO#/dev/}", "${DISCO##*/}").Replace(script)
			escreve(t, raiz, m)
			cmd := exec.Command("sh", filepath.Join(raiz, "confere.sh"), "um-disco")
			cmd.Env = append(os.Environ(), "PATH="+raiz+"/bin:"+os.Getenv("PATH"))
			o, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(o), c.diz) || strings.Count(string(o), "NAO RESPONDE") != 1 {
				t.Errorf("%v\n%s", err, o)
			}
		})
	}
}
