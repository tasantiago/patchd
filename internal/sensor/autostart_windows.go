package sensor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	runKey32    = `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\`
	winlogonKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`
	maxRun      = 200 // valores por chave
)

var startMenu = []string{"Microsoft", "Windows", "Start Menu", "Programs", "Startup"}

// readAutostart lê o que abre com o computador e com cada conta. As chaves Run de uma conta só
// existem no registro enquanto ela está com a sessão aberta: das outras, vão a pasta Inicializar e
// as tarefas, e o detalhe diz quantas ficaram assim.
func readAutostart(context.Context) ([]AutoEntry, string, error) {
	var out []AutoEntry
	for _, k := range []struct{ key, approved, source string }{{runKey, "Run", autoRun}, {runKey32, "Run32", autoRun}, {runKey + "Once", "", autoRunOnce}, {runKey32 + "Once", "", autoRunOnce}} {
		out = append(out, runEntries(registry.LOCAL_MACHINE, k.key, k.approved, k.source, "", "")...)
	}
	if v, keyFound, found, err := readRegistry(winlogonKey, "Shell"); err == nil && keyFound && found && !strings.EqualFold(strings.TrimSpace(v), "explorer.exe") {
		out = append(out, AutoEntry{Name: "Shell", Command: v, Source: autoWinlogon})
	}
	userinit := filepath.Join(os.Getenv("SystemRoot"), "system32", "userinit.exe")
	if v, _, found, err := readRegistry(winlogonKey, "Userinit"); err == nil && found && !strings.EqualFold(strings.TrimRight(strings.TrimSpace(v), ", "), userinit) &&
		!strings.EqualFold(strings.TrimRight(strings.TrimSpace(v), ", "), "userinit.exe") {
		out = append(out, AutoEntry{Name: "Userinit", Command: v, Source: autoWinlogon})
	}
	out = append(out, startupFolder("", "", os.Getenv("ProgramData"), startMenu...)...)
	list, err := profiles()
	if err != nil {
		return nil, "", err
	}
	closed := 0
	homes := profileSIDs()
	for _, p := range list {
		out = append(out, startupFolder(p.User, p.Home, p.Home, append([]string{"AppData", "Roaming"}, startMenu...)...)...)
		sid := homes[strings.ToLower(p.Home)]
		k, err := registry.OpenKey(registry.USERS, sid+`\Software`, registry.QUERY_VALUE)
		if sid == "" || err != nil {
			closed++
			continue
		}
		_ = k.Close()
		out = append(out, runEntries(registry.USERS, sid+`\`+runKey, sid+`\`+approvedKey+"Run", autoRun, p.User, p.Home)...)
		out = append(out, runEntries(registry.USERS, sid+`\`+runKey+"Once", "", autoRunOnce, p.User, p.Home)...)
	}
	tasks, unread := taskFolder(filepath.Join(os.Getenv("SystemRoot"), "System32", "Tasks"))
	out = append(out, tasks...)
	var extra []string
	if closed > 0 {
		extra = append(extra, fmt.Sprintf("%d conta(s) sem sessão aberta: delas, só a pasta Inicializar e as tarefas", closed))
	}
	if unread > 0 {
		extra = append(extra, fmt.Sprintf("%d tarefa(s) sem leitura", unread))
	}
	return out, strings.Join(extra, "; "), nil
}

// profileSIDs: a pasta de cada conta (em minúsculas) → o SID.
func profileSIDs() map[string]string {
	out := map[string]string{}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, profileListKey, registry.ENUMERATE_SUB_KEYS|registry.WOW64_64KEY)
	if err != nil {
		return out
	}
	defer k.Close()
	sids, _ := k.ReadSubKeyNames(-1)
	for _, sid := range sids {
		pk, err := registry.OpenKey(registry.LOCAL_MACHINE, profileListKey+`\`+sid, registry.QUERY_VALUE|registry.WOW64_64KEY)
		if err != nil {
			continue
		}
		if path, _, err := pk.GetStringValue("ProfileImagePath"); err == nil {
			if x, err := registry.ExpandString(path); err == nil {
				path = x
			}
			out[strings.ToLower(path)] = sid
		}
		_ = pk.Close()
	}
	return out
}

// runEntries lê uma chave Run. approved: a chave que guarda o que a pessoa desativou no Gerenciador
// de Tarefas (no HKLM, só o último nome).
func runEntries(root registry.Key, path, approved, source, user, home string) []AutoEntry {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(maxRun)
	var ap registry.Key
	if approved != "" {
		if root == registry.LOCAL_MACHINE {
			approved = approvedKey + approved
		}
		if ap, err = registry.OpenKey(root, approved, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
			defer ap.Close()
		} else {
			ap = 0
		}
	}
	var out []AutoEntry
	for _, n := range names {
		v, typ, err := k.GetStringValue(n)
		if err != nil {
			continue
		}
		if typ == registry.EXPAND_SZ {
			if x, err := registry.ExpandString(v); err == nil {
				v = x
			}
		}
		e := AutoEntry{Name: n, Command: v, User: user, Home: home, Source: source}
		if ap != 0 {
			if b, _, err := ap.GetBinaryValue(n); err == nil && len(b) > 0 {
				e.Off = b[0]&1 != 0 // 02 e 06: ligado; 03 e 07: desativado
			}
		}
		out = append(out, e)
	}
	return out
}
