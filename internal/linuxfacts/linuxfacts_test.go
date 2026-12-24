package linuxfacts

import (
	"context"
	"encoding/json"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/protocol"
)

func arquivos(m map[string]string) fstest.MapFS {
	out := fstest.MapFS{}
	for k, v := range m {
		out[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return out
}

const (
	ubuntuCSV = "version,codename,series,created,release,eol,eol-server,eol-esm,eol-legacy\n" +
		"21.10,Impish Indri,impish,2021-04-22,2021-10-14,2022-07-14\n22.04 LTS,Jammy Jellyfish,jammy,2021-10-14,2022-04-21,2027-06-01,2027-06-01,2032-04-21,2037-04-30\n"
	debianCSV = "version,codename,series,created,release,eol,eol-lts,eol-elts\n12,Bookworm,bookworm,2021-08-14,2023-06-10,2026-07-11,2028-06-30,2033-06-30\n14,Forky,forky,2025-08-09\n"
)

func TestFatosDoLinux(t *testing.T) {
	for nome, c := range map[string]struct {
		fs   map[string]string
		quer string
	}{
		"nada": {nil, `{}`},
		"Rocky, servidor no domínio pelo SSSD": {map[string]string{"etc/os-release": "ID=\"rocky\"\nVERSION_ID=\"9.9\"\nSUPPORT_END=\"2032-05-31\"\n",
			"etc/sssd/sssd.conf": "# domains = velho.local\n[sssd]\nservices = nss, pam\ndomains = Exemplo.Local, outro.local\n[domain/exemplo.local]\ndomains = nada\n"},
			`{"support_end":"2032-05-31","domain":"exemplo.local","domain_by":"sssd"}`},
		"Ubuntu 22.04 com o Pro, GNOME no Wayland": {map[string]string{"etc/os-release": "ID=ubuntu\nVERSION_CODENAME=jammy\n", "usr/share/distro-info/ubuntu.csv": ubuntuCSV,
			"var/lib/ubuntu-advantage/status.json": `{"attached": true, "services": []}`, "usr/share/wayland-sessions/ubuntu.desktop": "", "usr/share/xsessions/ubuntu-xorg.desktop": "",
			"usr/bin/zenity": "", "run/systemd/sessions/2": "USER=ana\nCLASS=user\nTYPE=wayland\nACTIVE=1\nDESKTOP=ubuntu\n", "run/systemd/sessions/c1": "USER=gdm\nCLASS=greeter\nTYPE=x11\nACTIVE=1\n"},
			`{"support_end":"2027-06-01","extended_end":"2032-04-21","pro":true,"desktop":"GNOME","display":"wayland","screen_block":"gstreamer","can_tell":true}`},
		"Ubuntu que saiu sem prazo estendido": {map[string]string{"etc/os-release": "ID=ubuntu\nVERSION_CODENAME=impish\n", "usr/share/distro-info/ubuntu.csv": ubuntuCSV,
			"var/lib/ubuntu-advantage/status.json": `{"attached": false}`}, `{"support_end":"2022-07-14","pro":false}`},
		"Debian 12, Xfce sem o zenity, Winbind": {map[string]string{"etc/os-release": "ID=debian\nVERSION_CODENAME=bookworm\n", "usr/share/distro-info/debian.csv": debianCSV,
			"usr/share/xsessions/xfce.desktop": "", "etc/samba/smb.conf": "[global]\n  security = ADS\n  realm = EXEMPLO.LOCAL\n[pasta]\nrealm = X\n"},
			`{"support_end":"2026-07-11","extended_end":"2028-06-30","desktop":"Xfce","can_tell":false,"domain":"exemplo.local","domain_by":"winbind"}`},
		"Samba sem domínio": {map[string]string{"etc/samba/smb.conf": "[global]\nsecurity = user\nrealm = X\n"}, `{}`},
		"duas instaladas, a pessoa usa o KDE": {map[string]string{"usr/share/xsessions/gnome.desktop": "", "usr/share/xsessions/plasmax11.desktop": "", "usr/bin/zenity": "",
			"run/systemd/sessions/5": "CLASS=user\nTYPE=x11\nACTIVE=1\nDESKTOP=plasmax11\n"}, `{"desktop":"KDE Plasma","display":"x11","can_tell":true}`},
		"duas instaladas, ninguém na tela": {map[string]string{"usr/share/xsessions/i3.desktop": "", "usr/share/xsessions/cinnamon.desktop": "", "usr/local/bin/zenity": "",
			"run/systemd/sessions/9": "CLASS=user\nTYPE=tty\nREMOTE=1\nACTIVE=1\n", "run/systemd/sessions/7": "CLASS=user\nTYPE=x11\nACTIVE=0\nDESKTOP=i3\n"}, `{"desktop":"Cinnamon","can_tell":true}`},
		"GNOME no Wayland, com quem lê a imagem": {map[string]string{"usr/share/wayland-sessions/gnome.desktop": "", "usr/bin/zenity": "", "usr/bin/gst-launch-1.0": "", "usr/lib64/gstreamer-1.0/libgstpipewire.so": "",
			"usr/lib64/gstreamer-1.0/libgstvideoconvertscale.so": "", "usr/lib64/gstreamer-1.0/libgstmultipart.so": "",
			"run/systemd/sessions/3": "CLASS=user\nTYPE=wayland\nACTIVE=1\nDESKTOP=gnome\n"}, `{"desktop":"GNOME","display":"wayland","can_tell":true}`},
		"GNOME no Wayland, sem o leitor do PipeWire": {map[string]string{"usr/share/wayland-sessions/ubuntu.desktop": "", "usr/bin/zenity": "", "usr/bin/gst-launch-1.0": "", "usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstvideoconvert.so": "", "usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstmultipart.so": "",
			"run/systemd/sessions/3": "CLASS=user\nTYPE=wayland\nACTIVE=1\nDESKTOP=ubuntu\n"}, `{"desktop":"GNOME","display":"wayland","screen_block":"gstreamer","can_tell":true}`},
		"KDE no Wayland": {map[string]string{"usr/share/wayland-sessions/plasma.desktop": "", "usr/bin/zenity": "", "usr/bin/gst-launch-1.0": "", "usr/lib64/gstreamer-1.0/libgstpipewire.so": "",
			"run/systemd/sessions/3": "CLASS=user\nTYPE=wayland\nACTIVE=1\nDESKTOP=plasma\n"}, `{"desktop":"KDE Plasma","display":"wayland","screen_block":"wayland","can_tell":true}`},
		// Os derivados do Debian e do Ubuntu, como cada um se apresentava em 24/12/2026.
		"Zorin OS 18.2": {map[string]string{"etc/os-release": "PRETTY_NAME=\"Zorin OS 18.2\"\nNAME=\"Zorin OS\"\nVERSION_ID=\"18\"\nVERSION_CODENAME=noble\nID=zorin\nID_LIKE=\"ubuntu debian\"\nUBUNTU_CODENAME=noble\n",
			"etc/debian_version": "trixie/sid\n", "usr/share/wayland-sessions/zorin-wayland.desktop": "", "usr/bin/zenity": ""}, `{"base":"ubuntu/noble","desktop":"GNOME","can_tell":true}`},
		"Pop!_OS 26.04, com a tabela dele": {map[string]string{"etc/os-release": "NAME=\"Pop!_OS\"\nID=pop\nID_LIKE=\"ubuntu debian\"\nVERSION_ID=\"26.04\"\nVERSION_CODENAME=resolute\nUBUNTU_CODENAME=resolute\n",
			"usr/share/distro-info/pop.csv": "version,codename,series,created,release,eol\n26.04 LTS,Resolute Raccoon,resolute,2026-04-23,2026-11-24,2031-05-29\n", "usr/share/wayland-sessions/cosmic.desktop": ""},
			`{"base":"ubuntu/resolute","support_end":"2031-05-29","desktop":"COSMIC","can_tell":false}`},
		"LMDE 7":                         {map[string]string{"etc/os-release": "NAME=\"LMDE\"\nID=linuxmint\nID_LIKE=debian\nVERSION_CODENAME=gigi\nDEBIAN_CODENAME=trixie\n", "etc/debian_version": "13.0\n"}, `{"base":"debian/trixie"}`},
		"Mint, só pelo upstream-release": {map[string]string{"etc/os-release": "ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n", "etc/upstream-release/lsb-release": "DISTRIB_ID=Ubuntu\nDISTRIB_RELEASE=22.04\nDISTRIB_CODENAME=jammy\n", "etc/debian_version": "bookworm/sid\n"}, `{"base":"ubuntu/jammy"}`},
		"Parrot 7.5":                     {map[string]string{"etc/os-release": "NAME=\"Parrot Security\"\nVERSION_CODENAME=echo\nID=parrot\nID_LIKE=debian\n", "etc/debian_version": "13.6\n"}, `{"base":"debian/trixie"}`},
		"Kali":                           {map[string]string{"etc/os-release": "ID=kali\nID_LIKE=debian\nVERSION_CODENAME=kali-rolling\n", "etc/debian_version": "kali-rolling\n"}, `{}`},
		"Deepin 25":                      {map[string]string{"etc/os-release": "NAME=\"Deepin\"\nVERSION_CODENAME=crimson\nID=deepin\nVERSION_ID=\"25\"\n", "etc/debian_version": "bookworm/sid\n"}, `{}`},
		"Raspberry Pi OS": {map[string]string{"etc/os-release": "NAME=\"Debian GNU/Linux\"\nVERSION_CODENAME=trixie\nID=debian\n", "usr/share/wayland-sessions/labwc.desktop": "", "usr/share/wayland-sessions/rpd-labwc.desktop": "", "usr/share/xsessions/openbox.desktop": "",
			"usr/share/xsessions/rpd-x.desktop": "", "usr/bin/zenity": ""}, `{"desktop":"Raspberry Pi Desktop","can_tell":true}`},
		"uma que não se conhece":   {map[string]string{"usr/share/xsessions/qtile.desktop": ""}, `{"desktop":"qtile","can_tell":false}`},
		"tabela estragada":         {map[string]string{"etc/os-release": "ID=debian\nVERSION_CODENAME=bookworm\n", "usr/share/distro-info/debian.csv": "a\"b,c\n\"x"}, `{}`},
		"versão fora da tabela":    {map[string]string{"etc/os-release": "ID=debian\nVERSION_CODENAME=forky\n", "usr/share/distro-info/debian.csv": debianCSV}, `{}`},
		"Debian sid, sem a versão": {map[string]string{"etc/os-release": "ID=debian\n", "usr/share/distro-info/debian.csv": debianCSV + ",Sid,,1993-08-16\n"}, `{}`},
	} {
		r := &Reader{Root: arquivos(c.fs), Now: time.Now}
		b, _ := json.Marshal(r.State(t.Context()))
		if string(b) != c.quer {
			t.Errorf("%s:\ntem   %s\nquero %s", nome, b, c.quer)
		}
		if st := r.State(t.Context()); r.ScreenBlock() != st.ScreenBlock {
			t.Errorf("%s: o motivo da tela sozinho: %q", nome, r.ScreenBlock())
		}
		st := protocol.MachineState{Linux: r.State(t.Context())}
		st.NormalizeTexts()
		if d, _ := json.Marshal(st.Linux); string(d) != c.quer {
			t.Errorf("%s: o servidor muda o que o agente mandou: %s", nome, d)
		}
	}
}

// O gerenciador de pacotes é conferido quando algo muda nele, ou de tempos em tempos; com alguém instalando, vale a leitura anterior.
func TestSaudeDosPacotesDeTemposEmTempos(t *testing.T) {
	agora, carimbo, vezes := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC), "a", 0
	var estado pkgstate.State
	r := &Reader{Root: fstest.MapFS{}, Now: func() time.Time { return agora }, Stamp: func() string { return carimbo },
		Health: func(context.Context) pkgstate.State { vezes++; return estado }}
	le := func(quer string, quantas int) {
		t.Helper()
		b, _ := json.Marshal(r.State(t.Context()).Packages)
		if string(b) != quer || vezes != quantas {
			t.Errorf("%s, %d vezes; quero %s, %d", b, vezes, quer, quantas)
		}
	}
	le("null", 1)
	estado = pkgstate.State{Broken: []string{"antigo"}, Missing: []string{"x", "y"}}
	le("null", 1) // nada mudou no banco: não confere de novo
	carimbo = "b"
	le(`{"broken":["antigo"],"missing":2}`, 2)
	estado = pkgstate.State{Busy: &pkgstate.Busy{Name: "apt"}}
	carimbo = "c"
	le(`{"broken":["antigo"],"missing":2}`, 3)
	le(`{"broken":["antigo"],"missing":2}`, 4) // ainda ocupado: tenta de novo na próxima
	estado = pkgstate.State{Problem: "a lista não abre"}
	le(`{"problem":"a lista não abre"}`, 5)
	estado = pkgstate.State{}
	agora = agora.Add(healthEvery - time.Minute)
	le(`{"problem":"a lista não abre"}`, 5)
	agora = agora.Add(2 * time.Minute)
	le("null", 6)
}
