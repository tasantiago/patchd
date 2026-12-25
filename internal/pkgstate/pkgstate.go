// Package pkgstate lê, no Linux, a saúde do gerenciador de pacotes (dpkg e apt, rpm e dnf ou zypper) e do /boot: o que trava toda instalação e
// toda atualização de um computador. Só lê. O diagnóstico mostra (internal/diag), e a correção rápida confere antes e depois
// (internal/quickfix). O código não depende do sistema em que compila, para ser testado em qualquer um.
package pkgstate

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/version"
)

// Os bancos de pacotes, como em inventory.DetectPackageManager.
const (
	Dpkg   = "dpkg"
	RPM    = "rpm"    // com o dnf
	Zypper = "zypper" // o rpm do openSUSE e do SUSE
)

// Tool: o programa que instala, para o texto; vazio: não se sabe.
func Tool(manager string) string {
	return map[string]string{Dpkg: "apt", RPM: "dnf", Zypper: "zypper"}[manager]
}

// State é a situação de agora.
type State struct {
	Broken     []string // pacotes pela metade (dpkg) ou em duas versões ao mesmo tempo (rpm)
	Missing    []string // dependências que faltam, uma por linha, como o gerenciador disse
	Problem    string   // o banco de pacotes não abre: o que ele respondeu
	Busy       *Busy    // alguém está instalando agora: com ele de pé, o resto não foi conferido
	Boot       *Space   // nil: o /boot não é uma partição à parte
	OldKernels []string // kernels instalados que podem sair: nem o que roda, nem o mais novo
}

// OK: nada impede instalar e atualizar.
func (s State) OK() bool { return len(s.Broken) == 0 && len(s.Missing) == 0 && s.Problem == "" }

// Busy é o programa que está com a trava do gerenciador.
type Busy struct {
	Name string
	PID  int
	For  time.Duration // desde que ele abriu
}

// Space é o espaço de uma partição, em bytes.
type Space struct{ Free, Total uint64 }

// Tight: o próximo kernel não cabe. Um kernel com o initrd passa de 100 MB (com o driver da NVIDIA, de 200).
func (s Space) Tight() bool { return s.Free < 250<<20 && s.Free*100 < s.Total*40 }

// Reader lê o estado.
type Reader struct {
	Run     platform.Runner
	Manager string // Dpkg, RPM ou Zypper
	Kernel  string // o que está rodando (uname -r)
	// Os testes trocam.
	Holder  func(manager string) *Busy
	Boot    func() *Space
	Kernels func() []string // os núcleos do /boot
}

// New monta o leitor deste computador.
func New(run platform.Runner, manager string) *Reader {
	return &Reader{Run: run, Manager: manager, Kernel: kernelRelease(), Holder: lockHolder, Boot: bootSpace, Kernels: bootKernels}
}

const (
	dpkgQuery = "/usr/bin/dpkg-query"
	aptGet    = "/usr/bin/apt-get"
	rpmBin    = "/usr/bin/rpm"
)

// Read confere tudo. Leva segundos.
func (r *Reader) Read(ctx context.Context) State {
	s := State{Boot: r.Boot()}
	if s.Busy = r.Holder(r.Manager); s.Busy != nil {
		return s
	}
	switch r.Manager {
	case Dpkg:
		out, err := r.Run.Run(ctx, dpkgQuery, "-W", "-f", "${db:Status-Abbrev}\t${Package}\n")
		if err != nil {
			s.Problem = short(err)
			return s
		}
		var kernels []string
		s.Broken, kernels = parseDpkg(string(out))
		s.OldKernels = OldKernels(kernels, r.Kernel, version.Dpkg)
		// Sem trava: a conferência só lê, e a trava é de quem instala.
		if out, err := r.Run.Run(ctx, aptGet, "check", "-qq", "-o", "Debug::NoLocking=true"); err != nil {
			if s.Missing = parseUnmet(string(out)); len(s.Missing) == 0 && len(s.Broken) == 0 {
				s.Problem = short(err)
			}
		}
	case RPM, Zypper:
		out, err := r.Run.Run(ctx, rpmBin, "-qa", "--qf", "%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n")
		if err != nil {
			s.Problem = short(err)
			return s
		}
		var kernels []string
		s.Broken, kernels = parseRPM(string(out))
		if r.Manager == Zypper && r.Kernels != nil { // o SUSE não dá ao pacote o nome do núcleo: 6.4.0-150600.23.100.1 traz o 6.4.0-150600.23.100-default
			kernels = r.Kernels()
		}
		s.OldKernels = OldKernels(kernels, r.Kernel, version.RPM)
		if out, err := r.Run.Run(ctx, rpmBin, "-Va", "--nofiles", "--nodigest", "--nosignature"); err != nil {
			s.Missing = parseUnsatisfied(string(out))
		}
	}
	return s
}

// kernelNames: os núcleos de uma pasta como o /boot, com o nome que o uname -r dá.
func kernelNames(files []string) (out []string) {
	for _, f := range files {
		if v, ok := strings.CutPrefix(f, "vmlinuz-"); ok && v != "" && !strings.Contains(v, "rescue") {
			out = append(out, v)
		}
	}
	return out
}

func short(err error) string {
	s := err.Error()
	if i := strings.Index(s, "(stderr: "); i >= 0 { // o que o programa disse, sem o caminho dele e o código
		if m := strings.TrimSuffix(s[i+len("(stderr: "):], ")"); m != "" {
			s = m
		}
	}
	return texto.Clip(strings.Join(strings.Fields(s), " "), 300)
}

var dpkgKernel = regexp.MustCompile(`^linux-image-(?:unsigned-)?([0-9].*?)(?:-unsigned)?$`)

// parseDpkg lê "ii \tnome": os pacotes pela metade e os kernels instalados.
func parseDpkg(text string) (broken, kernels []string) {
	for line := range strings.Lines(text) {
		st, name, ok := strings.Cut(strings.TrimRight(line, "\n"), "\t")
		if !ok || len(st) != 3 || name == "" {
			continue
		}
		// O segundo caractere é o estado: U desempacotado, F e H pela metade, W e t gatilho por rodar. O terceiro, R: reinstalar.
		if strings.ContainsRune("UFHWt", rune(st[1])) || st[2] == 'R' {
			broken = append(broken, name)
		}
		if m := dpkgKernel.FindStringSubmatch(name); m != nil && st[1] != 'n' && st[1] != 'c' && !slices.Contains(kernels, m[1]) {
			kernels = append(kernels, m[1])
		}
	}
	return broken, kernels
}

var unmet = regexp.MustCompile(`^\s*(\S+) : ((?:Pre-?)?Depends: .+)$`)

// parseUnmet lê o apt-get check: " foo : Depends: bar (>= 2) but it is not installed".
func parseUnmet(text string) (out []string) {
	for line := range strings.Lines(text) {
		if m := unmet.FindStringSubmatch(strings.TrimRight(line, "\r\n")); m != nil {
			out = append(out, m[1]+": "+strings.Join(strings.Fields(m[2]), " "))
		}
	}
	return out
}

// installOnly: os que o dnf e o zypper guardam em mais de uma versão, de propósito: o núcleo e os módulos dele.
var installOnly = regexp.MustCompile(`^(kernel|kmod-|gpg-pubkey|akmod-)|-kmp(-|$)`)

var rpmKernel = regexp.MustCompile(`^kernel(-uek|-rt|-64k)?-core$`)

func parseRPM(text string) (duplicated, kernels []string) {
	seen := map[string]bool{}
	for line := range strings.Lines(text) {
		f := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if len(f) != 3 {
			continue
		}
		if rpmKernel.MatchString(f[0]) {
			kernels = append(kernels, f[1]+"."+f[2])
		}
		if installOnly.MatchString(f[0]) {
			continue
		}
		if k := f[0] + "." + f[2]; !seen[k] {
			seen[k] = true
		} else if !slices.Contains(duplicated, f[0]) {
			duplicated = append(duplicated, f[0])
		}
	}
	return duplicated, kernels
}

// parseUnsatisfied lê o rpm -Va: "\tbar >= 2 is needed by (installed) foo-1.0-1.x86_64".
func parseUnsatisfied(text string) (out []string) {
	for line := range strings.Lines(text) {
		if need, who, ok := strings.Cut(strings.TrimSpace(line), " is needed by (installed) "); ok {
			out = append(out, who+": falta "+need)
		}
	}
	return out
}

// OldKernels: os que podem sair, do mais velho para o mais novo. Ficam o que está rodando e o mais novo; se o que roda não está na lista,
// ficam os dois mais novos.
func OldKernels(installed []string, running string, scheme version.Scheme) []string {
	list := slices.Clone(installed)
	slices.SortFunc(list, func(a, b string) int {
		c, err := version.Compare(scheme, a, b)
		if err != nil {
			c = strings.Compare(a, b)
		}
		return cmp.Or(c, strings.Compare(a, b))
	})
	keep := 1
	if !slices.Contains(list, running) {
		keep = 2
	}
	if len(list) <= keep {
		return nil
	}
	return slices.DeleteFunc(list[:len(list)-keep], func(k string) bool { return k == running })
}

// String: "unattended-upgrade (processo 812), há 12 min".
func (b Busy) String() string {
	s := fmt.Sprintf("%s (processo %d)", b.Name, b.PID)
	switch d := b.For; {
	case d >= 2*time.Hour:
		s += fmt.Sprintf(", há %d horas", int(d.Hours()))
	case d >= time.Minute:
		s += fmt.Sprintf(", há %d min", int(d.Minutes()))
	}
	return s
}
