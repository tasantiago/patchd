package sensor

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O que inicia sozinho (jobs.SensorAutostart): os programas que abrem com o computador ou com a
// conta. É onde um golpe se instala para voltar depois do reinício. Só leitura: o agente lê o
// registro, as pastas de inicialização e as tarefas; não roda nem abre nada do que acha.

// AutoEntry é um item de inicialização, como o sistema guarda.
type AutoEntry struct {
	Name    string
	Command string // o que roda, com os argumentos
	User    string // vazio: vale para todos
	Source  string // onde está ("Registro (Run)", "Tarefa agendada"...)
	When    string // "ao entrar", "ao ligar", "agendada"; vazio: ao entrar
	Off     bool   // desativado
	Home    string // a pasta do usuário, para reconhecer o que roda de dentro dela
}

const (
	maxAutoFiles = 500     // arquivos olhados por pasta
	maxAutoFile  = 1 << 20 // tarefa, atalho, .desktop, plist
)

// interpreters: programas que rodam o que vier nos argumentos. Deles, os argumentos interessam.
var interpreters = []string{"powershell", "pwsh", "cmd", "wscript", "cscript", "mshta", "rundll32", "regsvr32", "msiexec", "bitsadmin", "certutil", "curl", "wget",
	"python", "python3", "pythonw", "perl", "ruby", "node", "sh", "bash", "zsh", "dash", "osascript", "env", "java", "javaw"}

// autoSecret: o que parece senha num argumento não sai da máquina.
var autoSecret = regexp.MustCompile(`(?i)([-/]{0,2}[\w-]*(?:senha|passw(?:or)?d|pwd|secret|token|api[-_]?key|credential)[\w-]*(?:\s*[=:]\s*|\s+))("[^"]*"|\S+)`)

// autoURLPass: a senha dentro de um endereço (https://ana:senha@servidor).
var autoURLPass = regexp.MustCompile(`(://[^/\s:@"]*:)[^/\s@"]+@`)

func maskSecrets(s string) string {
	return autoURLPass.ReplaceAllString(autoSecret.ReplaceAllString(s, "${1}***"), "${1}***@")
}

// splitCommand separa o programa dos argumentos ("C:\Program Files\x.exe" -a; C:\x y\z.exe /b).
func splitCommand(cmd string) (exe, args string) {
	cmd = strings.TrimSpace(cmd)
	if strings.HasPrefix(cmd, `"`) {
		if i := strings.Index(cmd[1:], `"`); i >= 0 {
			return cmd[1 : i+1], strings.TrimSpace(cmd[i+2:])
		}
		return strings.Trim(cmd, `"`), ""
	}
	// Um interpretador conhecido na frente: o resto é argumento, mesmo que termine em .ps1 ou .exe.
	if first, rest, ok := strings.Cut(cmd, " "); ok && slices.Contains(interpreters, strings.TrimSuffix(strings.ToLower(baseName(first)), ".exe")) {
		return first, strings.TrimSpace(rest)
	}
	// Sem aspas e com espaço no caminho: vai até a extensão.
	low := strings.ToLower(cmd)
	for _, ext := range []string{".exe", ".com", ".bat", ".cmd", ".scr", ".vbs", ".js", ".ps1"} {
		if i := strings.Index(low, ext); i > 0 && (i+len(ext) == len(cmd) || cmd[i+len(ext)] == ' ') {
			return cmd[:i+len(ext)], strings.TrimSpace(cmd[i+len(ext):])
		}
	}
	exe, args, _ = strings.Cut(cmd, " ")
	return exe, strings.TrimSpace(args)
}

func baseName(p string) string {
	return p[strings.LastIndexAny(p, `/\`)+1:]
}

// autoItem diz o que é o item e o que chama a atenção nele. attention: vale olhar.
func autoItem(e AutoEntry) (it protocol.AnswerItem, attention bool) {
	if e.Source == autoCron {
		return cronItem(e)
	}
	exe, args := splitCommand(e.Command)
	tool := strings.TrimSuffix(strings.ToLower(baseName(exe)), ".exe")
	isTool := slices.Contains(interpreters, tool)
	var notes []string
	low := strings.ToLower(strings.ReplaceAll(exe, `\`, "/"))
	within := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(low+"/", p) })
	}
	switch {
	case within("/temp/", "/tmp/", "/downloads/", "/dev/shm/", "/users/public/", "/programdata/temp/"):
		notes, attention = append(notes, "roda de uma pasta temporária ou de downloads"), true
	case e.Source == autoWinlogon:
		notes, attention = append(notes, "troca o que o Windows abre ao entrar"), true
	}
	if isTool && args != "" {
		notes, attention = append(notes, "chama o "+tool+" com um comando"), true
	}
	if e.When != "" {
		notes = append(notes, e.When)
	}
	if e.Off {
		notes, attention = append(notes, "desativado"), false
	}
	where := exe
	if isTool && args != "" { // só dos interpretadores: nos outros, o argumento pode ter dado de alguém
		where += " " + maskSecrets(args)
	}
	if attention {
		notes = append([]string{"atenção"}, notes...)
	}
	// A chave junta o mesmo programa em contas e máquinas diferentes: a pasta do usuário vira "~".
	key := low
	if h := strings.ToLower(strings.ReplaceAll(e.Home, `\`, "/")); h != "" && strings.HasPrefix(key, h+"/") {
		key = "~" + key[len(h):]
	}
	if key == "" || isTool {
		key = strings.ToLower(e.Name)
	}
	return protocol.AnswerItem{Key: key, Name: e.Name, User: e.User, Source: e.Source, Where: where, Note: strings.Join(notes, " · ")}, attention
}

const autoCron = "cron"

// cronItem: a linha do cron é um comando do shell: vai inteira, com as senhas cobertas.
func cronItem(e AutoEntry) (protocol.AnswerItem, bool) {
	line := maskSecrets(strings.TrimSpace(e.Command))
	low := " " + strings.ToLower(line)
	note, attention := e.When, false
	switch {
	case (strings.Contains(low, "curl ") || strings.Contains(low, "wget ")) && strings.Contains(low, "|"):
		note, attention = "atenção · baixa da internet e roda · "+note, true
	case strings.Contains(low, "/tmp/") || strings.Contains(low, "/dev/shm/"):
		note, attention = "atenção · usa uma pasta temporária · "+note, true
	case strings.Contains(low, "base64"):
		note, attention = "atenção · comando escondido em base64 · "+note, true
	}
	return protocol.AnswerItem{Key: strings.TrimSpace(low), Name: e.Name, User: e.User, Source: e.Source, Where: line, Note: note}, attention
}

func (s Sensors) autostart(ctx context.Context, filter string) jobs.QueryAnswer {
	if s.Autostart == nil {
		return jobs.QueryAnswer{Value: NotApplicable}
	}
	list, extra, err := s.Autostart(ctx)
	if err != nil {
		return jobs.QueryAnswer{Value: "erro ao listar", Extra: err.Error()}
	}
	needle := strings.ToLower(filter)
	var items []protocol.AnswerItem
	warn := 0
	seen := map[protocol.AnswerItem]bool{}
	for _, e := range list {
		if strings.TrimSpace(e.Command) == "" && e.Name == "" {
			continue
		}
		it, attention := autoItem(e)
		if seen[it] || needle != "" && !strings.Contains(strings.ToLower(it.Name+"\n"+it.Where), needle) {
			continue
		}
		seen[it] = true
		if attention {
			warn++
		}
		items = append(items, it)
	}
	slices.SortStableFunc(items, func(a, b protocol.AnswerItem) int { return strings.Compare(a.Key, b.Key) })
	out := jobs.QueryAnswer{Items: items, Extra: strings.TrimSuffix(fmt.Sprintf("%d item(ns), %d que merecem atenção; %s", len(items), warn, extra), "; ")}
	switch {
	case len(items) == 0 && needle != "":
		out.Value = "não encontrado"
	case len(items) == 0:
		out.Value = "nada inicia sozinho"
	case warn > 0:
		out.Value = jobs.AutostartAttention
	case needle != "":
		out.Value = "encontrado"
	default:
		out.Value = "nada fora do comum"
	}
	return out
}

// autoFiles: os arquivos comuns de uma pasta, sem seguir link (nome → conteúdo). A pasta é
// base/rel..., descida sem link: a do usuário é dele, e o agente é o sistema.
func autoFiles(base string, rel ...string) map[string][]byte {
	dir, info, err := descend(base, rel...)
	if len(rel) == 0 {
		dir = base
		info, err = os.Lstat(base) // #nosec G703 -- pasta de inicialização do sistema ou do perfil; só leitura
	}
	if err != nil || !info.IsDir() || !plain(info.Mode()) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string][]byte{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		b, err := readSmall(dir, e.Name(), maxAutoFile)
		if err != nil {
			b = nil // grande demais ou sem leitura: o nome já diz algo
		}
		if out[e.Name()] = b; len(out) >= maxAutoFiles {
			break
		}
	}
	return out
}

// --- Windows (a leitura do registro fica em autostart_windows.go) ------------------------

const (
	autoRun      = "Registro (Run)"
	autoRunOnce  = "Registro (RunOnce)"
	autoFolder   = "Pasta Inicializar"
	autoTask     = "Tarefa agendada"
	autoWinlogon = "Winlogon"
)

// startupFolder lê a pasta Inicializar: atalhos (o alvo) e programas soltos.
func startupFolder(user, home, base string, rel ...string) []AutoEntry {
	var out []AutoEntry
	for name, b := range autoFiles(base, rel...) {
		if strings.EqualFold(name, "desktop.ini") {
			continue
		}
		cmd := name
		if strings.EqualFold(filepath.Ext(name), ".lnk") {
			if t := lnkTarget(b); t != "" {
				cmd = t
			}
		} else {
			cmd = filepath.Join(append([]string{base}, append(rel, name)...)...)
		}
		out = append(out, AutoEntry{Name: name, Command: `"` + cmd + `"`, User: user, Home: home, Source: autoFolder})
	}
	return out
}

// lnkTarget lê o caminho do alvo de um atalho do Windows (MS-SHLLINK): o LocalBasePath do LinkInfo.
// Vazio: o atalho não tem caminho local (aponta para a rede ou para um item do sistema).
func lnkTarget(b []byte) string {
	if len(b) < 0x4c || binary.LittleEndian.Uint32(b) != 0x4c {
		return ""
	}
	flags := binary.LittleEndian.Uint32(b[0x14:])
	pos := 0x4c
	if flags&1 != 0 { // HasLinkTargetIDList
		if pos+2 > len(b) {
			return ""
		}
		pos += 2 + int(binary.LittleEndian.Uint16(b[pos:]))
	}
	if flags&2 == 0 || pos+0x1c > len(b) { // HasLinkInfo
		return ""
	}
	info := b[pos:]
	size := uint64(binary.LittleEndian.Uint32(info))
	if size > uint64(len(info)) || size < 0x1c {
		return ""
	}
	info = info[:size]
	header, base := binary.LittleEndian.Uint32(info[4:]), uint64(binary.LittleEndian.Uint32(info[0x10:]))
	if binary.LittleEndian.Uint32(info[8:])&1 == 0 {
		return ""
	}
	if header >= 0x24 && size >= 0x24 { // o caminho também em UTF-16
		if at := uint64(binary.LittleEndian.Uint32(info[0x1c:])); at >= 0x24 && at < size {
			if s := utf16Z(info[at:]); s != "" {
				return s
			}
		}
	}
	if base < 0x1c || base >= size {
		return ""
	}
	s, _, ok := bytes.Cut(info[base:], []byte{0})
	if !ok {
		return ""
	}
	return strings.ToValidUTF8(string(s), "?") // ANSI: os acentos viram "?"
}

func utf16Z(b []byte) string {
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// taskXML: o que interessa de uma tarefa agendada (o arquivo em System32\Tasks).
type taskXML struct {
	Triggers struct {
		Logon []struct {
			Enabled string `xml:"Enabled"`
		} `xml:"LogonTrigger"`
		Boot []struct{} `xml:"BootTrigger"`
	} `xml:"Triggers"`
	Principals struct {
		Principal []struct {
			UserID string `xml:"UserId"`
		} `xml:"Principal"`
	} `xml:"Principals"`
	Settings struct {
		Enabled string `xml:"Enabled"`
	} `xml:"Settings"`
	Actions struct {
		Exec []struct {
			Command   string `xml:"Command"`
			Arguments string `xml:"Arguments"`
		} `xml:"Exec"`
	} `xml:"Actions"`
}

// parseTask lê uma tarefa agendada. name: o caminho dela dentro de Tasks.
func parseTask(name string, b []byte) []AutoEntry {
	if len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, binary.LittleEndian.Uint16(b[i:]))
		}
		b = []byte(string(utf16.Decode(u)))
	}
	if i := bytes.Index(b, []byte("?>")); i >= 0 && bytes.HasPrefix(bytes.TrimSpace(b), []byte("<?xml")) {
		b = b[i+2:] // a declaração diz UTF-16, e o texto já está em UTF-8
	}
	var t taskXML
	if xml.Unmarshal(b, &t) != nil {
		return nil
	}
	when := "agendada"
	switch {
	case len(t.Triggers.Boot) > 0:
		when = "ao ligar"
	case len(t.Triggers.Logon) > 0:
		when = "ao entrar"
	}
	user := ""
	if p := t.Principals.Principal; len(p) > 0 && !strings.HasPrefix(p[0].UserID, "S-1-") {
		user = baseName(p[0].UserID)
	}
	var out []AutoEntry
	for _, x := range t.Actions.Exec {
		cmd := strings.TrimSpace(x.Command)
		if cmd == "" {
			continue
		}
		out = append(out, AutoEntry{Name: name, Command: `"` + strings.Trim(cmd, `"`) + `" ` + x.Arguments, User: user, Source: autoTask, When: when,
			Off: strings.EqualFold(strings.TrimSpace(t.Settings.Enabled), "false")})
	}
	return out
}

// taskFolder lê as tarefas de root, menos as que vêm com o Windows (a pasta Microsoft).
func taskFolder(root string) (out []AutoEntry, unread int) {
	n := 0
	// #nosec G703 -- root é a pasta de tarefas do Windows (fixa em autostart_windows); só leitura, sem seguir link
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, p)
		switch {
		case err != nil:
			unread++
			return nil
		case d.IsDir():
			if rel == "Microsoft" {
				return fs.SkipDir
			}
			return nil
		case !d.Type().IsRegular():
			return nil
		}
		if n++; n > maxAutoFiles {
			return fs.SkipAll
		}
		b, err := readSmall(filepath.Dir(p), d.Name(), maxAutoFile)
		if err != nil {
			unread++
			return nil
		}
		out = append(out, parseTask(rel, b)...)
		return nil
	})
	return out, unread
}

// --- Linux e macOS -------------------------------------------------------------------------

// desktopEntry lê um .desktop de autostart.
func desktopEntry(file string, b []byte) (e AutoEntry, ok bool) {
	e.Name = strings.TrimSuffix(file, ".desktop")
	in := false
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			in = line == "[Desktop Entry]"
			continue
		}
		k, v, found := strings.Cut(line, "=")
		if !in || !found {
			continue
		}
		switch v = strings.TrimSpace(v); strings.TrimSpace(k) {
		case "Name":
			e.Name = v
		case "Exec":
			e.Command = v
		case "Hidden":
			e.Off = e.Off || v == "true"
		case "X-GNOME-Autostart-enabled":
			e.Off = e.Off || v == "false"
		}
	}
	return e, e.Command != ""
}

// cronEntries lê um crontab. system: a sexta coluna é o usuário (/etc/crontab, /etc/cron.d).
func cronEntries(name string, b []byte, system bool) []AutoEntry {
	var out []AutoEntry
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		skip, when := 5, "agendada"
		if strings.HasPrefix(f[0], "@") {
			skip = 1
			if f[0] == "@reboot" {
				when = "ao ligar"
			}
		} else if strings.Contains(f[0], "=") || !strings.ContainsAny(f[0][:1], "*0123456789") {
			continue // MAILTO=, PATH=
		}
		user := ""
		if system {
			skip++
		}
		if len(f) <= skip {
			continue
		}
		if system {
			user = f[skip-1]
		}
		out = append(out, AutoEntry{Name: name, Command: strings.Join(f[skip:], " "), User: user, Source: autoCron, When: when})
	}
	return out
}

// unitEntry lê uma unidade do systemd posta à mão (/etc/systemd/system): as dos pacotes ficam em
// /usr/lib e não entram.
func unitEntry(file string, b []byte) (e AutoEntry, ok bool) {
	e.Name, e.Source, e.When = file, "systemd", "ao ligar"
	for line := range strings.Lines(string(b)) {
		if k, v, found := strings.Cut(strings.TrimSpace(line), "="); found && k == "ExecStart" && e.Command == "" {
			e.Command = strings.TrimLeft(strings.TrimSpace(v), "@-:+!")
		}
	}
	return e, e.Command != ""
}

// linuxAutostart junta os três sistemas de início do Linux. root: "/" (outro nos testes).
func linuxAutostart(root string, profiles []Profile) []AutoEntry {
	var out []AutoEntry
	at := func(p string) string { return filepath.Join(root, p) }
	desktops := func(user, home, source string, files map[string][]byte) {
		for name, b := range files {
			if !strings.HasSuffix(name, ".desktop") {
				continue
			}
			if e, ok := desktopEntry(name, b); ok {
				e.User, e.Home, e.Source = user, home, source
				out = append(out, e)
			}
		}
	}
	desktops("", "", "Início da sessão", autoFiles(at("/etc/xdg/autostart")))
	for _, p := range profiles {
		desktops(p.User, p.Home, "Início da conta", autoFiles(p.Home, ".config", "autostart"))
		for name, b := range autoFiles(p.Home, ".config", "systemd", "user") {
			if e, ok := unitEntry(name, b); ok && strings.HasSuffix(name, ".service") {
				e.User, e.Home, e.When = p.User, p.Home, "ao entrar"
				out = append(out, e)
			}
		}
	}
	for name, b := range autoFiles(at("/etc/systemd/system")) {
		if e, ok := unitEntry(name, b); ok && strings.HasSuffix(name, ".service") {
			out = append(out, e)
		}
	}
	if b, err := readSmall(at("/etc"), "crontab", maxAutoFile); err == nil {
		out = append(out, cronEntries("crontab", b, true)...)
	}
	for name, b := range autoFiles(at("/etc/cron.d")) {
		out = append(out, cronEntries(name, b, true)...)
	}
	for _, dir := range []string{"/var/spool/cron/crontabs", "/var/spool/cron"} {
		for user, b := range autoFiles(at(dir)) {
			for _, e := range cronEntries("crontab de "+user, b, false) {
				e.User = user
				out = append(out, e)
			}
		}
	}
	return out
}

// launchPlist: o que interessa de um LaunchAgent ou LaunchDaemon (já em JSON, pelo plutil).
type launchPlist struct {
	Label            string
	Program          string
	ProgramArguments []string
	RunAtLoad        any
	Disabled         bool
}

func (p launchPlist) entry(file, user, home, source string) AutoEntry {
	e := AutoEntry{Name: p.Label, User: user, Home: home, Source: source, Off: p.Disabled, When: "ao entrar"}
	if e.Name == "" {
		e.Name = file
	}
	if source == autoDaemon {
		e.When = "ao ligar"
	}
	args := p.ProgramArguments
	if p.Program != "" && len(args) > 0 {
		args = args[1:] // o primeiro é o nome com que o Program se apresenta
	}
	if p.Program != "" {
		args = append([]string{p.Program}, args...)
	}
	if len(args) > 0 {
		e.Command = `"` + args[0] + `" ` + strings.Join(args[1:], " ")
	}
	return e
}

const (
	autoDaemon = "LaunchDaemon"
	autoAgent  = "LaunchAgent"
)
