package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/tasantiago/patchd/internal/protocol"
)

// TypeUninstall (Inventário › Programas instalados): o agente remove em silêncio um programa
// instalado para a máquina toda. No Windows, o job leva a entrada de Programas e Recursos
// (nome, versão, a subchave Uninstall do HKLM e o método: msi, quiet ou inno), a mesma da
// regularização (ReplaceEntry); o comando sai do registro da própria máquina, lido na hora, e o
// agente confere que a entrada ainda é do programa (o nome) antes de executar. No Linux, o
// pacote (método pacote); no macOS, o aplicativo (método app, e Key é o caminho dele).
// Instalação por usuário não sai (o agente roda como SYSTEM ou root). Só vai a agentes que
// anunciam protocol.CapabilityUninstall.
const TypeUninstall = "desinstalar"

// UninstallParams: a entrada a remover.
type UninstallParams struct {
	ReplaceEntry
}

// Validate confere a entrada. O pacote do Linux (método pacote) tem a sua conferência: a
// regularização (ReplaceEntry) é só do Windows.
func (p UninstallParams) Validate() error {
	switch p.Method {
	case protocol.UninstallPackage:
	case protocol.UninstallApp:
		return p.validateApp()
	default:
		return p.ReplaceEntry.Validate()
	}
	switch {
	case p.Key != protocol.SourceDpkg && p.Key != protocol.SourceRPM:
		return errors.New("remoção: o pacote vem do dpkg ou do rpm")
	case !packageName.MatchString(p.Name):
		return errors.New("remoção: nome de pacote inválido")
	case p.Version != "" && (len(p.Version) > 128 || strings.ContainsFunc(p.Version, func(r rune) bool { return r <= ' ' || r == 0x7f })):
		return errors.New("remoção: versão do pacote inválida")
	case p.ProductCode != "":
		return errors.New("remoção: ProductCode só no msi")
	case ProtectedLinuxPackage(p.Name):
		return fmt.Errorf("remoção: %s é parte do sistema e não sai pelo patchd", p.Name)
	}
	return nil
}

// validateApp confere o aplicativo do Mac: Key é o caminho dele. Alguns nomes trazem marcas invisíveis (o do WhatsApp
// começa com uma), e valem; caractere de controle, não.
func (p UninstallParams) validateApp() error {
	bad := func(s string, max int) bool { return len(s) > max || strings.ContainsFunc(s, unicode.IsControl) }
	switch {
	case strings.TrimSpace(p.Name) == "" || bad(p.Name, 260):
		return errors.New("remoção: nome do programa inválido")
	case bad(p.Version, 128):
		return errors.New("remoção: versão do programa inválida")
	case !protocol.MacApp(p.Key):
		return errors.New("remoção: no Mac, só o que está na pasta Aplicativos")
	case p.ProductCode != "":
		return errors.New("remoção: ProductCode só no msi")
	}
	return nil
}

// Os pacotes do Linux que o patchd não remove: o que mantém a máquina de pé, o acesso a ela
// (a rede, o login, o domínio, a tela de login) e o próprio patchd. A conferência de
// dependências (nada sai junto) pega o resto, mas o kernel em uso e os metapacotes (como o
// linux-generic, que traz os kernels novos) não são dependência de ninguém.
var (
	protectedLinuxExact = []string{"apt", "dpkg", "rpm", "dnf", "yum", "microdnf", "sudo", "bash", "dash", "coreutils", "util-linux",
		"login", "passwd", "shadow-utils", "base-files", "base-passwd", "init", "init-system-helpers", "procps", "procps-ng", "kmod", "udev",
		"dbus", "openssh-server", "network-manager", "NetworkManager", "netplan.io", "ca-certificates", "python3", "python3-minimal",
		"python3-libs", "platform-python", "tar", "gzip", "zenity", "e2fsprogs", "xfsprogs", "lvm2", "cryptsetup",
		"openssl", "polkit", "policykit-1", "iproute2", "iproute", "ifupdown", "isc-dhcp-client", "dhcpcd", "dhcpcd5", "wpasupplicant",
		"wpa_supplicant", "realmd", "adcli", "winbind", "krb5-user", "krb5-workstation", "efibootmgr", "mokutil",
		"gdm", "gdm3", "lightdm", "sddm", "gnome-shell", "xwayland", "xserver-xorg-core", "xorg-x11-server-Xorg",
		"ubuntu-minimal", "ubuntu-standard", "ubuntu-server", "ubuntu-desktop", "ubuntu-desktop-minimal"}
	protectedLinuxPrefix = []string{"linux-", "kernel", "grub", "shim", "systemd", "glibc", "libc6", "libc-bin", "patchd",
		"selinux-policy", "apparmor", "initramfs", "dracut", "sssd", "libnss-", "libpam", "pam", "libssl", "openssl-libs",
		"fedora-release", "redhat-release", "centos-", "rocky-release", "almalinux-release", "oraclelinux-release"}
)

// ProtectedLinuxPackage: o pacote é parte do sistema que o patchd não remove.
func ProtectedLinuxPackage(name string) bool {
	if slices.Contains(protectedLinuxExact, name) {
		return true
	}
	return slices.ContainsFunc(protectedLinuxPrefix, func(p string) bool { return strings.HasPrefix(name, p) })
}

// ParseUninstallParams lê e confere os parâmetros.
func ParseUninstallParams(raw json.RawMessage) (UninstallParams, error) {
	var p UninstallParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros da remoção ilegíveis: %w", err)
	}
	return p, p.Validate()
}

// UninstallParamsFor: os parâmetros do job para a entrada do inventário, ou por que ela não
// sai pelo patchd (instalação por usuário, componente do sistema, sem desinstalação silenciosa).
func UninstallParamsFor(s protocol.Software) (UninstallParams, error) {
	if s.Source == protocol.SourceDpkg || s.Source == protocol.SourceRPM {
		// Linux: o pacote, pelo gerenciador da distribuição.
		if ProtectedLinuxPackage(s.Name) {
			return UninstallParams{}, errors.New("parte do sistema (kernel, inicialização, gerenciador de pacotes, acesso remoto ou o próprio patchd): não sai pelo patchd")
		}
		p := UninstallParams{ReplaceEntry: ReplaceEntry{Name: s.Name, Version: s.Version, Key: s.Source, Method: protocol.UninstallPackage}}
		return p, p.Validate()
	}
	switch {
	case s.Scope != "machine":
		return UninstallParams{}, errors.New("instalação por usuário: o patchd remove só o que está instalado para a máquina toda")
	case s.SystemComponent || s.IsUpdate:
		return UninstallParams{}, errors.New("componente do sistema ou atualização: sai com o programa principal")
	case s.Uninstall == "" && strings.HasPrefix(s.Source, "/"): // o caminho de um aplicativo do Mac
		return UninstallParams{}, errors.New("no Mac, sai pelo patchd só o programa da pasta Aplicativos que não é da Apple (ou o agente ainda não informou que ele sai)")
	case s.Uninstall == "":
		return UninstallParams{}, errors.New("o programa não registrou desinstalação silenciosa (ou o agente ainda não informou como ele sai)")
	}
	p := UninstallParams{ReplaceEntry: ReplaceEntry{Name: strings.TrimSpace(s.Name), Version: s.Version, Key: s.Source, Method: s.Uninstall}}
	if s.Uninstall == protocol.UninstallMSI {
		p.ProductCode = s.ProductCode
	}
	return p, p.Validate()
}
