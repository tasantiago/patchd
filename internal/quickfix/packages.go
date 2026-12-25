package quickfix

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/version"
	"github.com/tasantiago/patchd/internal/zypper"
)

// Reparar o gerenciador de pacotes do Linux (docs/correcoes-rapidas.md). O computador que desligou no meio de uma instalação, o /boot
// cheio de kernel velho ou uma dependência que ficou para trás travam tudo o que vem depois: nenhuma atualização e nenhum programa entram.
//
// Nada é tomado de quem está instalando agora, e nenhum pacote sai sem alguém decidir: só os kernels antigos, quando o /boot não tem
// lugar para o próximo.

const (
	dpkgBin   = "/usr/bin/dpkg"
	dpkgQuery = "/usr/bin/dpkg-query"
	aptGetBin = "/usr/bin/apt-get"
	dnfBin    = "/usr/bin/dnf"
	rpmBin    = "/usr/bin/rpm"
	rpmdbBin  = "/usr/bin/rpmdb"
)

// busyWait: quanto se espera por quem está instalando. busyLook: de quanto em quanto se olha.
var busyWait, busyLook = 4 * time.Minute, 5 * time.Second

func (f *Fixer) repairPackages(ctx context.Context) (string, error) {
	if f.Packages == nil {
		return "", ErrNotHere
	}
	r := f.Packages()
	if r == nil {
		return "", ErrNotHere
	}
	s := r.Read(ctx)
	for start := time.Now(); s.Busy != nil; s = r.Read(ctx) {
		if time.Since(start) >= busyWait {
			return "", fmt.Errorf("%s está usando o gerenciador de pacotes: espere terminar e peça de novo. Parado há horas, costuma ser uma pergunta à espera de resposta: encerre-o pelo terminal (kill %d)", s.Busy, s.Busy.PID)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(busyLook):
		}
	}
	// Daqui em diante, o que começou termina, mesmo que o agente pare: um dpkg interrompido é justamente o defeito.
	ctx = context.WithoutCancel(ctx)
	var did []string
	if s.Problem != "" && r.Manager == pkgstate.Dpkg && strings.Contains(s.Problem, "/var/lib/dpkg/status'") {
		from, err := f.restoreStatus(ctx)
		if err != nil {
			return "", err
		}
		did = append(did, "a lista de pacotes instalados estava estragada e voltou da cópia "+from)
		s = r.Read(ctx)
	}
	if s.Boot != nil && s.Boot.Tight() && len(s.OldKernels) > 0 {
		text, err := f.dropKernels(ctx, r, s)
		if err != nil {
			return strings.Join(did, "; "), err
		}
		did = append(did, text)
	}
	var log string
	if r.Manager == pkgstate.Dpkg {
		text, why, err := f.repairApt(ctx, s)
		if err != nil {
			return strings.Join(append(did, text...), "; "), err
		}
		did, log = append(did, text...), why
	} else {
		if s.Problem != "" {
			if _, err := f.Outside.Run(ctx, rpmdbBin, "--rebuilddb"); err != nil {
				return strings.Join(did, "; "), fmt.Errorf("refazer o banco de pacotes: %w", err)
			}
			did = append(did, "banco de pacotes refeito")
			s = r.Read(ctx)
		}
		if r.Manager == pkgstate.Zypper && len(s.Broken) > 0 {
			if err := f.finishZypper(ctx, s.Broken); err != nil {
				return strings.Join(did, "; "), stillBroken(r.Manager, s, err.Error())
			}
			now := r.Read(ctx)
			if len(now.Broken) > 0 { // a versão instalada não está mais nos repositórios: não há de onde a pôr de novo
				return strings.Join(did, "; "), stillBroken(r.Manager, now, "")
			}
			s.Missing = now.Missing // o que faltava podia ser só à versão velha
		}
		if r.Manager == pkgstate.Zypper && len(s.Missing) > 0 {
			if err := f.repairZypper(ctx); err != nil {
				return strings.Join(did, "; "), err
			}
		}
	}

	after := r.Read(ctx)
	if !after.OK() {
		return strings.Join(did, "; "), stillBroken(r.Manager, after, log)
	}
	if len(s.Broken) > 0 {
		did = append(did, "instalação terminada: "+joinSome(s.Broken, 8))
	}
	if len(s.Missing) > 0 {
		did = append(did, "dependências acertadas")
	}
	if len(did) == 0 {
		did = append(did, "nada estava quebrado")
	}
	if bad := f.checkRepos(ctx, r.Manager); bad != "" {
		did = append(did, "um repositório não responde, e o que vem dele não atualiza: "+bad)
	} else {
		did = append(did, "os repositórios respondem")
	}
	return "gerenciador de pacotes em ordem: " + strings.Join(did, "; "), nil
}

// quiet roda o comando fora das proteções do serviço e sem perguntas: o arquivo de configuração que alguém mudou fica como está.
func (f *Fixer) quiet(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f.Outside.Run(ctx, "/usr/bin/env", append([]string{"DEBIAN_FRONTEND=noninteractive", name}, args...)...)
}

func (f *Fixer) repairApt(ctx context.Context, s pkgstate.State) (did []string, log string, err error) {
	if s.OK() {
		return nil, "", nil
	}
	if f.Full != nil && f.Full() { // com o disco cheio, o dpkg para no meio de novo
		_, _ = f.Run.Run(ctx, aptGetBin, "clean")
		if f.Full() {
			return nil, "", errors.New("o disco do sistema está cheio, e nada se instala sem espaço: libere (Alertas › disco) e peça de novo")
		}
		did = append(did, "pacotes baixados apagados para abrir espaço")
	}
	if len(s.Broken) > 0 {
		out, err := f.quiet(ctx, dpkgBin, "--force-confdef", "--force-confold", "--configure", "-a")
		log = dpkgSays(string(out), err)
	}
	// O que falta vem dos repositórios. Se o acerto pedir para tirar algum programa, quem atende é que decide.
	sim, err := f.Run.Run(ctx, aptGetBin, "-s", "-f", "install")
	if err != nil {
		return did, log, fmt.Errorf("o apt não achou como acertar as dependências: %w", err)
	}
	if out := aptRemovals(string(sim)); len(out) > 0 {
		return did, log, fmt.Errorf("para acertar as dependências, o apt quer tirar: %s. Decida com quem usa o computador e, se for isso, rode no terminal: apt-get -y -f install", joinSome(out, 8))
	}
	if n, pending := aptInstalls(string(sim)); n+pending > 0 {
		out, err := f.quiet(ctx, aptGetBin, "-y", "-f", "install", "-o", "DPkg::Lock::Timeout=300", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold")
		if err != nil {
			log = dpkgSays(string(out), err)
		} else if n > 0 {
			did = append(did, plural(n, "pacote que faltava instalado", "pacotes que faltavam instalados"))
		}
	}
	return did, log, nil
}

// finishZypper termina a atualização interrompida, que deixa o pacote em duas versões: a mais nova das duas é instalada de novo, e a velha sai.
func (f *Fixer) finishZypper(ctx context.Context, twins []string) error {
	zypper.AskPackageKit(ctx, f.Run)
	args := []string{"install", "--force"}
	for _, name := range twins {
		out, err := f.Run.Run(ctx, rpmBin, "-q", "--qf", "%{VERSION}-%{RELEASE}\n", name)
		if err != nil {
			return fmt.Errorf("as versões do %s: %w", name, err)
		}
		all := strings.Fields(string(out))
		if len(all) == 0 {
			return fmt.Errorf("o rpm não disse as versões do %s", name)
		}
		args = append(args, name+"="+slices.MaxFunc(all, func(a, b string) int {
			c, _ := version.CompareRPM(a, b)
			return c
		}))
	}
	out, err := f.Outside.Run(ctx, zypper.Env, zypper.Args(append([]string{"--quiet", "--xmlout", "install", "--dry-run"}, args[1:]...)...)...)
	r, _ := zypper.Read(out)
	if _, err := zypper.Outcome(r.Prompt, err); err != nil {
		return err
	}
	for _, p := range r.Remove {
		if !slices.Contains(twins, p.Name) {
			return fmt.Errorf("o zypper quer tirar %s", p.Name)
		}
	}
	out, err = f.Outside.Run(ctx, zypper.Env, zypper.Args(args...)...)
	_, err = zypper.Outcome(string(out), err)
	return err
}

// repairZypper instala o que falta aos programas instalados. O dnf não tem quem faça isso sozinho; o zypper tem.
func (f *Fixer) repairZypper(ctx context.Context) error {
	zypper.AskPackageKit(ctx, f.Run)
	out, err := f.Outside.Run(ctx, zypper.Env, zypper.Args("--quiet", "--xmlout", "verify", "--dry-run")...)
	r, _ := zypper.Read(out)
	if _, err := zypper.Outcome(r.Prompt, err); err != nil {
		return fmt.Errorf("acertar as dependências: %w", err)
	}
	if len(r.Remove) > 0 {
		var names []string
		for _, p := range r.Remove {
			names = append(names, p.Name)
		}
		return fmt.Errorf("para acertar as dependências, o zypper quer tirar: %s. Decida com quem usa o computador e, se for isso, rode no terminal: zypper verify", joinSome(names, 8))
	}
	out, err = f.Outside.Run(ctx, zypper.Env, zypper.Args("verify")...)
	if _, err := zypper.Outcome(string(out), err); err != nil {
		return fmt.Errorf("acertar as dependências: %w", err)
	}
	return nil
}

// twice: como se tira a versão velha do pacote que ficou em duas.
var twice = map[string]string{pkgstate.RPM: "dnf remove --duplicates", pkgstate.Zypper: "zypper install --force e o nome dele"}

func stillBroken(manager string, s pkgstate.State, log string) error {
	var parts []string
	if s.Problem != "" {
		parts = append(parts, s.Problem)
	}
	if len(s.Broken) > 0 {
		what := "não terminam de instalar: "
		if cmd := twice[manager]; cmd != "" {
			what = "estão em duas versões ao mesmo tempo (uma atualização interrompida; no terminal, " + cmd + "): "
		}
		parts = append(parts, what+joinSome(s.Broken, 8))
	}
	if len(s.Missing) > 0 {
		parts = append(parts, "falta dependência: "+joinSome(s.Missing, 4))
	}
	if log != "" {
		parts = append(parts, "o que o sistema disse: "+log)
	}
	return errors.New("o gerenciador de pacotes continua com defeito: " + strings.Join(parts, "; "))
}

// dropKernels tira os kernels antigos do /boot: nunca o que está rodando nem o mais novo (pkgstate.OldKernels).
func (f *Fixer) dropKernels(ctx context.Context, r *pkgstate.Reader, s pkgstate.State) (string, error) {
	for _, k := range s.OldKernels {
		var err error
		switch r.Manager {
		case pkgstate.Dpkg:
			// Pelo dpkg, e não pelo apt: com um pacote pela metade, o apt se recusa a tirar qualquer coisa.
			var out []byte
			if out, err = f.Run.Run(ctx, dpkgQuery, "-W", "-f", "${db:Status-Abbrev}\t${Package}\n", "linux-*"+k+"*"); err == nil {
				if names := kernelPackages(string(out), k); len(names) > 0 {
					_, err = f.quiet(ctx, dpkgBin, append([]string{"--purge"}, names...)...)
				}
			}
		case pkgstate.Zypper:
			// O pacote do SUSE não tem o nome do núcleo: quem diz qual é, é o dono do arquivo. Os dois lugares, porque o do /boot pode ser só um atalho.
			out, _ := f.Run.Run(ctx, rpmBin, "-qf", "--qf", "%{NAME}=%{VERSION}-%{RELEASE}\n", "/usr/lib/modules/"+k+"/vmlinuz", "/boot/vmlinuz-"+k)
			m := suseKernel.FindString(string(out))
			if m == "" {
				continue
			}
			_, err = f.Outside.Run(ctx, zypper.Env, zypper.Args("remove", m)...)
			_, err = zypper.Outcome("", err)
		default:
			name := "kernel-core-" + k
			if out, err := f.Run.Run(ctx, rpmBin, "-qa", "kernel-uek-core", "kernel-rt-core", "kernel-64k-core"); err == nil { // o kernel de outro nome: o do Oracle, o de tempo real
				for l := range strings.Lines(string(out)) {
					if l = strings.TrimSpace(l); strings.HasSuffix(l, "-core-"+k) {
						name = l
					}
				}
			}
			_, err = f.Outside.Run(ctx, dnfBin, "-y", "remove", name)
		}
		if err != nil {
			return "", fmt.Errorf("tirar o kernel antigo %s do /boot: %w", k, err)
		}
	}
	text := plural(len(s.OldKernels), "kernel antigo removido", "kernels antigos removidos") + " do /boot"
	if now := r.Boot(); now != nil {
		text += fmt.Sprintf(" (livre: %d MB → %d MB)", s.Boot.Free>>20, now.Free>>20)
	}
	return text, nil
}

var suseKernel = regexp.MustCompile(`(?m)^kernel-[a-z0-9-]+=\S+$`)

// kernelPackages: os pacotes instalados desta versão do kernel (a imagem, os módulos, os cabeçalhos).
func kernelPackages(text, release string) (names []string) {
	for line := range strings.Lines(text) {
		st, name, ok := strings.Cut(strings.TrimRight(line, "\n"), "\t")
		if ok && len(st) == 3 && st[1] != 'n' && st[1] != 'c' && (strings.HasSuffix(name, "-"+release) || strings.HasSuffix(name, "-"+release+"-unsigned")) {
			names = append(names, name)
		}
	}
	return names
}

// dpkgSays: o erro do pacote que não termina, na linha em que o dpkg o diz.
func dpkgSays(out string, err error) string {
	if err == nil {
		return ""
	}
	text := out + "\n" + err.Error()
	if m := dpkgError.FindString(text); m != "" {
		return texto.Clip(strings.Join(strings.Fields(m), " "), 300)
	}
	return texto.Clip(strings.Join(strings.Fields(err.Error()), " "), 300)
}

var dpkgError = regexp.MustCompile(`(?:dpkg: error processing package [^\n]*\n[^\n]*|E: [^\n]*|[^\n]*No space left on device[^\n]*)`)

func aptRemovals(sim string) (out []string) {
	for line := range strings.Lines(sim) {
		if f := strings.Fields(line); len(f) >= 2 && (f[0] == "Remv" || f[0] == "Purg") {
			out = append(out, f[1])
		}
	}
	return out
}

// aptInstalls: quantos pacotes o apt instalaria, e quantos terminaria de configurar.
func aptInstalls(sim string) (install, configure int) {
	for line := range strings.Lines(sim) {
		switch {
		case strings.HasPrefix(line, "Inst "):
			install++
		case strings.HasPrefix(line, "Conf "):
			configure++
		}
	}
	return install, configure
}

// repoLine: a linha em que o apt ou o dnf conta qual repositório falhou, e por quê.
var repoLine = regexp.MustCompile(`(?m)^(?:E: |W: |Error: |Err:\d+ )(.*(?:repository|Release|repo|fetch|GPG|signature).*)$`)

// checkRepos renova as listas e diz qual repositório falhou. Um repositório de fora com a chave vencida não é defeito do gerenciador.
func (f *Fixer) checkRepos(ctx context.Context, manager string) string {
	var err error
	switch manager {
	case pkgstate.Dpkg:
		_, err = f.Run.Run(ctx, aptGetBin, "update", "-qq", "-o", "DPkg::Lock::Timeout=60")
	case pkgstate.Zypper:
		dead, err := zypper.Refresh(func(cmd ...string) ([]byte, error) { return f.Outside.Run(ctx, cmd[0], cmd[1:]...) })
		if err := cmp.Or(err, dead); err != nil {
			return texto.Clip(err.Error(), 250)
		}
		return ""
	default:
		_, err = f.Run.Run(ctx, dnfBin, "-q", "makecache", "--refresh")
	}
	if err == nil {
		return ""
	}
	if m := repoLine.FindStringSubmatch(strings.TrimSuffix(strings.TrimPrefix(afterStderr(err.Error()), "\n"), ")")); m != nil {
		return texto.Clip(m[1], 250)
	}
	return texto.Clip(strings.Join(strings.Fields(err.Error()), " "), 250)
}

func afterStderr(s string) string {
	if i := strings.Index(s, "(stderr: "); i >= 0 {
		return s[i+len("(stderr: "):]
	}
	return s
}

// statusCopies: as cópias que o próprio dpkg guarda da lista de pacotes: a de antes da última operação e a do dia.
var statusCopies = []string{"/var/lib/dpkg/status-old", "/var/backups/dpkg.status.0"}

// restoreStatus devolve a lista de pacotes instalados a partir da cópia mais nova que ainda se lê. A estragada fica guardada ao lado.
func (f *Fixer) restoreStatus(ctx context.Context) (string, error) {
	status := filepath.Join(f.Root, "/var/lib/dpkg/status")
	for _, c := range statusCopies {
		data, err := os.ReadFile(filepath.Join(f.Root, c)) // #nosec G304 -- caminhos fixos
		if err != nil || strings.Count(string(data), "\nStatus: install ok installed\n") < 50 {
			continue
		}
		// O próprio dpkg confere a cópia, numa pasta à parte, antes de ela entrar no lugar.
		dir, err := os.MkdirTemp("", "patchd-dpkg-")
		if err != nil {
			return "", err
		}
		err = os.WriteFile(filepath.Join(dir, "status"), data, 0o600) // #nosec G703 -- uma pasta temporária nova, só do agente
		if err == nil {
			_, err = f.Run.Run(ctx, dpkgQuery, "--admindir="+dir, "-W", "-f", "")
		}
		_ = os.RemoveAll(dir)
		if err != nil {
			continue
		}
		if err := os.Rename(status, status+".estragado-"+time.Now().Format("20060102-150405")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return c, os.WriteFile(status, data, 0o644) // #nosec G306 G703 -- caminho fixo; a permissão é a que o dpkg dá a ele
	}
	return "", errors.New("a lista de pacotes instalados (/var/lib/dpkg/status) está estragada, e nenhuma cópia dela se lê: é caso de reinstalar o sistema, depois de guardar os arquivos da pessoa")
}

func joinSome(l []string, n int) string {
	if len(l) <= n {
		return strings.Join(l, ", ")
	}
	return strings.Join(l[:n], ", ") + fmt.Sprintf(" e mais %d", len(l)-n)
}
