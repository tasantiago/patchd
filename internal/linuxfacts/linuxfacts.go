// Package linuxfacts lê, num Linux, o que a TI precisa saber para cuidar dele de longe (docs/linux.md): até quando a distribuição recebe
// correções, a área de trabalho e o que desenha a tela, se um aviso aparece, o domínio e o que está quebrado no gerenciador de pacotes. Só
// lê arquivos; o gerenciador de pacotes é conferido de tempos em tempos. O código não depende do sistema em que compila, para ser testado em
// qualquer um.
package linuxfacts

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/protocol"
)

// healthEvery: de quanto em quanto o gerenciador de pacotes é conferido, se nada mudou nele. A conferência leva um segundo ou dois.
const healthEvery = 6 * time.Hour

// Reader lê os fatos. Root é a raiz do sistema ("/").
type Reader struct {
	Root fs.FS
	// Health confere o gerenciador de pacotes; nil: não confere. Stamp muda quando o banco de pacotes muda.
	Health func(ctx context.Context) pkgstate.State
	Stamp  func() string
	Now    func() time.Time

	mu        sync.Mutex
	trouble   *protocol.LinuxPackageTrouble
	checked   time.Time
	checkedOn string
}

// New: o leitor deste computador.
func New(health func(ctx context.Context) pkgstate.State, stamp func() string) *Reader {
	return &Reader{Root: os.DirFS("/"), Health: health, Stamp: stamp, Now: time.Now}
}

// text lê um arquivo comum. Um canal, como os que o logind deixa ao lado das sessões, prenderia a leitura para sempre.
func (r *Reader) text(name string) string {
	if fi, err := fs.Stat(r.Root, name); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, err := fs.ReadFile(r.Root, name)
	if err != nil || len(b) > 1<<20 {
		return ""
	}
	return string(b)
}

func (r *Reader) has(name string) bool {
	_, err := fs.Stat(r.Root, name)
	return err == nil
}

// State lê tudo.
func (r *Reader) State(ctx context.Context) *protocol.LinuxState {
	s := &protocol.LinuxState{}
	rel := keyValues(r.text("etc/os-release"))
	s.Base = r.base(rel)
	r.support(s, rel)
	r.screen(s)
	r.domain(s)
	s.Packages = r.packages(ctx)
	return s
}

// base: de que Ubuntu ou Debian a distribuição é feita. O codinome vem do os-release (Mint, Zorin, Pop!_OS, elementary) ou, sem ele, da versão que o
// Debian escreve em /etc/debian_version; num derivado do Ubuntu, esse arquivo fala do Debian que o Ubuntu seguia, e não serve.
func (r *Reader) base(rel map[string]string) string {
	like := strings.Fields(rel["ID_LIKE"])
	switch {
	case rel["ID"] == "ubuntu" || rel["ID"] == "debian":
		return ""
	case rel["UBUNTU_CODENAME"] != "":
		return "ubuntu/" + rel["UBUNTU_CODENAME"]
	case rel["DEBIAN_CODENAME"] != "":
		return "debian/" + rel["DEBIAN_CODENAME"]
	case slices.Contains(like, "ubuntu"):
		if up := keyValues(r.text("etc/upstream-release/lsb-release")); up["DISTRIB_CODENAME"] != "" {
			return "ubuntu/" + up["DISTRIB_CODENAME"]
		}
	case slices.Contains(like, "debian"):
		major, _, _ := strings.Cut(strings.TrimSpace(r.text("etc/debian_version")), ".")
		if c := debianCodenames[major]; c != "" {
			return "debian/" + c
		}
	}
	return ""
}

var debianCodenames = map[string]string{"10": "buster", "11": "bullseye", "12": "bookworm", "13": "trixie", "14": "forky", "15": "duke"}

// support: o fim do suporte, pelo que a própria distribuição diz: o SUPPORT_END (Fedora, Rocky, Alma) ou as tabelas do distro-info
// (Ubuntu, Debian, Pop!_OS, elementary), que se atualizam com o sistema.
func (r *Reader) support(s *protocol.LinuxState, rel map[string]string) {
	s.SupportEnd = rel["SUPPORT_END"]
	if !distroID.MatchString(rel["ID"]) {
		return
	}
	end, extended := distroInfo(r.text("usr/share/distro-info/"+rel["ID"]+".csv"), rel["VERSION_CODENAME"])
	if s.SupportEnd == "" {
		s.SupportEnd = end
	}
	s.ExtendedEnd = extended
	if rel["ID"] == "ubuntu" {
		var pro struct {
			Attached *bool `json:"attached"`
		}
		if json.Unmarshal([]byte(r.text("var/lib/ubuntu-advantage/status.json")), &pro) == nil {
			s.Pro = pro.Attached
		}
	}
}

var distroID = regexp.MustCompile(`^[a-z][a-z0-9._-]{1,30}$`)

// distroInfo lê as colunas eol e eol-esm (Ubuntu) ou eol-lts (Debian) da versão com aquele codinome.
func distroInfo(text, codename string) (end, extended string) {
	c := csv.NewReader(strings.NewReader(text))
	c.FieldsPerRecord = -1
	rows, err := c.ReadAll()
	if err != nil || len(rows) == 0 || codename == "" {
		return "", ""
	}
	col := func(row []string, names ...string) string {
		for _, n := range names {
			if i := slices.Index(rows[0], n); i >= 0 && i < len(row) {
				return row[i]
			}
		}
		return ""
	}
	for _, row := range rows[1:] {
		if col(row, "series") == codename {
			return col(row, "eol"), col(row, "eol-esm", "eol-lts")
		}
	}
	return "", ""
}

// desktops: as áreas de trabalho pelo nome do arquivo de sessão, na ordem em que valem quando o computador tem mais de uma e ninguém está
// na tela para dizer qual usa.
var desktops = []struct{ prefix, label string }{
	{"ubuntu", "GNOME"}, {"gnome", "GNOME"}, {"pop", "GNOME"}, {"zorin", "GNOME"}, {"plasma", "KDE Plasma"}, {"kde", "KDE Plasma"}, {"cinnamon", "Cinnamon"}, {"mate", "MATE"}, {"xfce", "Xfce"},
	{"xubuntu", "Xfce"}, {"rpd", "Raspberry Pi Desktop"}, {"budgie", "Budgie"}, {"pantheon", "Pantheon"}, {"deepin", "Deepin"}, {"cosmic", "COSMIC"}, {"lxqt", "LXQt"}, {"lubuntu", "LXQt"}, {"lxde", "LXDE"}, {"i3", "i3"}, {"sway", "Sway"},
	{"hyprland", "Hyprland"}, {"openbox", "Openbox"},
}

// desktopLabel: o nome para pessoas; name é o do arquivo de sessão ("ubuntu-xorg"), o que o logind guarda, ou o caminho dele.
func desktopLabel(name string) (label string, order int) {
	name = strings.TrimSuffix(path.Base(strings.ToLower(name)), ".desktop")
	for i, d := range desktops {
		if strings.HasPrefix(name, d.prefix) {
			return d.label, i
		}
	}
	return "", len(desktops)
}

// screen: a área de trabalho, o que desenha a tela de quem está nela e se há como mostrar um aviso.
func (r *Reader) screen(s *protocol.LinuxState) {
	files, _ := fs.Glob(r.Root, "run/systemd/sessions/*")
	used := ""
	for _, f := range files {
		if strings.Contains(path.Base(f), ".") { // o <id>.ref de cada sessão é um canal, e não um arquivo
			continue
		}
		kv := keyValues(r.text(f))
		if kv["CLASS"] != "user" || kv["ACTIVE"] == "0" || kv["STATE"] == "closing" || kv["REMOTE"] == "1" || kv["TYPE"] != protocol.LinuxX11 && kv["TYPE"] != protocol.LinuxWayland {
			continue
		}
		s.Display = kv["TYPE"]
		used, _ = desktopLabel(kv["DESKTOP"])
	}
	best := len(desktops) + 1
	for _, dir := range []string{"usr/share/wayland-sessions/*.desktop", "usr/share/xsessions/*.desktop"} {
		found, _ := fs.Glob(r.Root, dir)
		for _, f := range found {
			label, order := desktopLabel(f)
			if label == "" { // uma que não se conhece: vale o nome do arquivo
				label = strings.TrimSuffix(path.Base(f), ".desktop")
			}
			if order < best {
				s.Desktop, best = label, order
			}
		}
	}
	if used != "" {
		s.Desktop = used
	}
	if s.Display == protocol.LinuxWayland {
		s.ScreenBlock = r.waylandBlock(s.Desktop)
	}
	if s.Desktop != "" || s.Display != "" {
		s.CanTell = new(r.has("usr/bin/zenity") || r.has("usr/local/bin/zenity"))
	}
}

// ScreenBlock: por que a sessão que está na tela agora não deixa vê-la de longe (protocol.ScreenBlock*); vazio: deixa, ou ninguém está nela.
func (r *Reader) ScreenBlock() string {
	s := &protocol.LinuxState{}
	r.screen(s)
	return s.ScreenBlock
}

// waylandBlock: por que a tela de uma sessão Wayland não pode ser vista de longe; vazio: pode. Só o GNOME oferece a imagem a quem não é um
// programa de compartilhamento dele, e quem a lê é o gst-launch, com três partes dele: a que fala com o PipeWire, a que converte as cores e a que
// separa uma imagem da outra (internal/mutter).
func (r *Reader) waylandBlock(desktop string) string {
	if desktop != "GNOME" {
		return protocol.ScreenBlockWayland
	}
	if !r.has("usr/bin/gst-launch-1.0") {
		return protocol.ScreenBlockReader
	}
	for _, part := range []string{"pipewire", "videoconvert*", "multipart"} {
		if !slices.ContainsFunc([]string{"usr/lib/*/", "usr/lib64/", "usr/lib/"}, func(dir string) bool {
			l, _ := fs.Glob(r.Root, dir+"gstreamer-1.0/libgst"+part+".so")
			return len(l) > 0
		}) {
			return protocol.ScreenBlockReader
		}
	}
	return ""
}

// domain: o domínio do Active Directory, pelo arquivo de quem cuida do login.
func (r *Reader) domain(s *protocol.LinuxState) {
	if d := iniValue(r.text("etc/sssd/sssd.conf"), "sssd", "domains"); d != "" {
		first, _, _ := strings.Cut(d, ",")
		s.Domain, s.DomainBy = strings.ToLower(strings.TrimSpace(first)), "sssd"
		return
	}
	if smb := r.text("etc/samba/smb.conf"); strings.EqualFold(iniValue(smb, "global", "security"), "ads") {
		if realm := iniValue(smb, "global", "realm"); realm != "" {
			s.Domain, s.DomainBy = strings.ToLower(realm), "winbind"
		}
	}
}

// packages: o que está quebrado, pela última conferência. Refaz quando o banco de pacotes muda ou depois de healthEvery.
func (r *Reader) packages(ctx context.Context) *protocol.LinuxPackageTrouble {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Health == nil {
		return nil
	}
	stamp := ""
	if r.Stamp != nil {
		stamp = r.Stamp()
	}
	now := r.Now()
	if !r.checked.IsZero() && stamp == r.checkedOn && now.Sub(r.checked) < healthEvery {
		return r.trouble
	}
	h := r.Health(ctx)
	if h.Busy != nil { // alguém está instalando: vale a de antes, e a próxima confere
		return r.trouble
	}
	r.checked, r.checkedOn = now, stamp
	if ctx.Err() != nil { // o prazo acabou: a leitura pela metade não vale, e não se insiste a cada contato
		return r.trouble
	}
	r.trouble = nil
	if !h.OK() {
		r.trouble = &protocol.LinuxPackageTrouble{Broken: h.Broken[:min(len(h.Broken), protocol.MaxLinuxBroken)], Missing: len(h.Missing), Problem: h.Problem}
	}
	return r.trouble
}

// keyValues lê NOME=valor, com ou sem aspas (os-release, as sessões do logind).
func keyValues(text string) map[string]string {
	out := map[string]string{}
	for line := range strings.Lines(text) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && !strings.HasPrefix(k, "#") {
			out[k] = strings.Trim(v, `"'`)
		}
	}
	return out
}

// iniValue lê a chave de uma seção; a última linha vale, como nos dois programas.
func iniValue(text, section, key string) (value string) {
	in := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || line[0] == '#' || line[0] == ';':
		case line[0] == '[':
			in = strings.ToLower(strings.TrimSpace(strings.Trim(line, "[]")))
		case in == section:
			if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), key) {
				value = strings.TrimSpace(v)
			}
		}
	}
	return value
}
