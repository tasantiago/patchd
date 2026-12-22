package posturescan

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A leitura dos textos, sem depender do sistema: testada em qualquer um.

// avState abre o productState da Central de Segurança do Windows: no segundo byte, 0x10 é a
// proteção ligada; no último, 0x00 são as assinaturas em dia e 0x10 as vencidas.
func avState(state int64) (active, updated bool) {
	return state>>8&0xf0 == 0x10, state&0xf0 == 0
}

// --- Linux ----------------------------------------------------------------------------

// linuxAdmins: as contas do UID 0 e os membros dos grupos que viram root pelo sudo.
func linuxAdmins(passwd, group string) []protocol.PostureAdmin {
	var out []protocol.PostureAdmin
	add := func(name string, builtin bool) {
		if name != "" && !slices.ContainsFunc(out, func(a protocol.PostureAdmin) bool { return a.Name == name }) {
			out = append(out, protocol.PostureAdmin{Name: name, Builtin: builtin, Local: true})
		}
	}
	gid := map[string][]string{} // o grupo principal de cada conta também conta
	for _, l := range strings.Split(passwd, "\n") {
		f := strings.Split(l, ":")
		if len(f) < 7 {
			continue
		}
		if f[2] == "0" {
			add(f[0], f[0] == "root")
		}
		gid[f[3]] = append(gid[f[3]], f[0])
	}
	for _, l := range strings.Split(group, "\n") {
		f := strings.Split(l, ":")
		if len(f) < 4 || !slices.Contains([]string{"sudo", "wheel", "admin"}, f[0]) {
			continue
		}
		for _, m := range append(strings.Split(f[3], ","), gid[f[2]]...) {
			add(strings.TrimSpace(m), m == "root")
		}
	}
	return out
}

// emptyPasswords: as contas com o campo da senha vazio no /etc/shadow. Só os nomes saem daqui.
func emptyPasswords(shadow string) []string {
	var out []string
	for _, l := range strings.Split(shadow, "\n") {
		if f := strings.SplitN(l, ":", 3); len(f) == 3 && f[0] != "" && f[1] == "" {
			out = append(out, f[0])
		}
	}
	return out
}

// sshdOption: uma linha do "sshd -T" (a configuração que vale, em minúsculas).
func sshdOption(text, key string) string {
	for _, l := range strings.Split(text, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && strings.EqualFold(f[0], key) {
			return strings.ToLower(f[1])
		}
	}
	return ""
}

// iniValue: chave=valor de um arquivo de configuração (section vazia: qualquer uma).
func iniValue(text, section, key string) string {
	cur, out := "", ""
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l[0] == '#' || l[0] == ';' {
			continue
		}
		if l[0] == '[' {
			cur = strings.Trim(l, "[]")
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), key) && (section == "" || strings.EqualFold(cur, section)) {
			out = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return out
}

func isTrue(s string) bool {
	return slices.Contains([]string{"true", "yes", "1", "on"}, strings.ToLower(s))
}

// mountSource: o dispositivo montado em mount, do /proc/self/mountinfo.
func mountSource(mountinfo, mount string) string {
	src := ""
	for _, l := range strings.Split(mountinfo, "\n") {
		// 36 35 98:0 /raiz /ponto opções - tipo origem superopções
		left, right, ok := strings.Cut(l, " - ")
		f, r := strings.Fields(left), strings.Fields(right)
		if ok && len(f) >= 5 && len(r) >= 2 && f[4] == mount {
			src = r[1] // a última montagem no ponto é a que vale
		}
	}
	return src
}

// --- macOS ----------------------------------------------------------------------------

var (
	macFirewallState = regexp.MustCompile(`State = (\d)`)
	macMembers       = regexp.MustCompile(`(?m)^GroupMembership:\s*(.*)$`)
)

// macFirewall: "socketfilterfw --getglobalstate".
func macFirewall(text string) *bool {
	if m := macFirewallState.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		return ptr(n > 0)
	}
	switch low := strings.ToLower(text); {
	case strings.Contains(low, "enabled"):
		return ptr(true)
	case strings.Contains(low, "disabled"):
		return ptr(false)
	}
	return nil
}

// macAdmins: "dscl . -read /Groups/admin GroupMembership". O root e as contas de serviço (_x)
// são de fábrica.
func macAdmins(text string) []protocol.PostureAdmin {
	m := macMembers.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	var out []protocol.PostureAdmin
	for _, n := range strings.Fields(m[1]) {
		out = append(out, protocol.PostureAdmin{Name: n, Builtin: n == "root" || strings.HasPrefix(n, "_"), Local: true})
	}
	return out
}

// onOff: a resposta de um comando do macOS que diz enabled/disabled ou On/Off.
func onOff(text string, on, off string) *bool {
	switch {
	case strings.Contains(text, off):
		return ptr(false)
	case strings.Contains(text, on):
		return ptr(true)
	}
	return nil
}
