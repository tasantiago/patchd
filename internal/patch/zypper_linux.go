package patch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/version"
	"github.com/tasantiago/patchd/internal/zypper"
)

// transactionalBin existe onde o sistema é uma imagem só de leitura (o MicroOS, o Aeon, o Leap Micro).
const transactionalBin = "/usr/sbin/transactional-update"

// rpmListFormat: o nome, a versão ([época:]versão-release) e a arquitetura.
const rpmListFormat = "%{NAME}\t%{EVR}\t%{ARCH}\n"

// zypperMissing: o que falta neste computador, das listas que ele tem.
func zypperMissing(ctx context.Context, run platform.Runner) ([]protocol.MissingUpdate, error) {
	patches, err := zypper.Query(ctx, run, "list-patches")
	if err != nil {
		return nil, err
	}
	packages, err := zypper.Query(ctx, run, "list-updates")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, u := range slices.Concat(patches.Updates, patches.Blocked) {
		if u.Kind == "patch" && !slices.Contains(names, u.Name) {
			names = append(names, u.Name)
		}
	}
	needs, installed := map[string][]patchNeed{}, map[string]rpmPackage{}
	if len(names) > 0 {
		out, err := run.Run(ctx, rpmPath, "-qa", "--qf", rpmListFormat)
		if err != nil {
			return nil, err
		}
		installed = readRPMList(out)
		text, err := run.Run(ctx, zypper.Env, zypper.Args(append([]string{"--quiet", "--no-refresh", "info", "-t", "patch"}, names...)...)...)
		if code := zypper.Code(err); err != nil && code != zypper.RepoSkipped {
			return nil, err
		}
		if needs = parsePatchNeeds(string(text)); len(needs) == 0 {
			return nil, fmt.Errorf("o zypper listou %d avisos e não disse de que pacotes são", len(names))
		}
	}
	return zypperMissingFrom(patches, packages, needs, installed), nil
}

// scanZypper busca o que falta no openSUSE e no SUSE. A renovação das listas roda fora das proteções do serviço: o zypper refaz os arquivos dos
// repositórios que vêm de um serviço (o Leap 16), em /etc.
func (s linuxScanner) scanZypper(ctx context.Context) protocol.ScanResult {
	start := time.Now()
	r := protocol.ScanResult{Source: SourceZypper}
	zypper.AskPackageKit(ctx, s.run)
	outside := s.outside
	if outside == nil {
		outside = s.run
	}
	dead, err := zypper.Refresh(func(cmd ...string) ([]byte, error) { return outside.Run(ctx, cmd[0], cmd[1:]...) })
	if err == nil && dead == nil {
		now := time.Now().UTC()
		r.CatalogCheckedAt = &now
	}
	if err == nil {
		r.Missing, err = zypperMissing(ctx, s.run)
	}
	r.DurationMS = time.Since(start).Milliseconds()
	if err := errors.Join(err, dead); err != nil {
		r.Error = err.Error()
	}
	r.NoSecurityRepo = snapshotRelease(inventory.OSRelease(s.readFile)["VERSION_ID"])
	return r
}

// imageOnly: por que este computador não recebe pacotes: a raiz é uma imagem só de leitura, e quem a troca é o transactional-update. Vazio: recebe.
func imageOnly() string {
	var fs syscall.Statfs_t
	if _, err := os.Stat(transactionalBin); err != nil || syscall.Statfs("/", &fs) != nil || fs.Flags&syscall.MS_RDONLY == 0 {
		return ""
	}
	return "este sistema é uma imagem só de leitura (MicroOS, Aeon ou Leap Micro), que se atualiza sozinha pelo transactional-update e troca no reinício; o patchd não instala nada nele"
}

// refuseImage recusa o pedido num sistema desses. image nil: não confere (testes).
func refuseImage(image func() string) error {
	if image != nil {
		if why := image(); why != "" {
			return fmt.Errorf("%w: %s", jobs.ErrRefused, why)
		}
	}
	return nil
}

// zypperLocks: dos pacotes pedidos, os que alguém travou neste computador (zypper addlock).
func zypperLocks(ctx context.Context, run platform.Runner, names []string) ([]string, error) {
	r, err := zypper.Query(ctx, run, "locks")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range r.Locks {
		if l.Type != "" && l.Type != "package" {
			continue
		}
		for _, n := range names {
			if ok, _ := path.Match(l.Name, n); ok && !slices.Contains(out, n) { // "kernel*" também trava
				out = append(out, n)
			}
		}
	}
	return out, nil
}

// installZypper atualiza os pacotes pedidos. No Tumbleweed, que se publica inteiro por dia, o pedido que leva tudo o que falta vai com o "dup", o jeito
// que a distribuição recomenda.
func (l linuxInstaller) installZypper(ctx context.Context, unit func(suffix string, cmd ...string) ([]byte, error), pkgs []jobs.Package) (string, error) {
	if err := refuseImage(l.image); err != nil {
		return "", err
	}
	zypper.AskPackageKit(ctx, l.run)
	dead, err := zypper.Refresh(func(cmd ...string) ([]byte, error) { return unit("-listas", append([]string{"--"}, cmd...)...) })
	if err != nil {
		return "", err
	}
	pending, err := zypperMissing(ctx, l.run)
	if err != nil {
		return "", l.sick.with(ctx, "zypper", fmt.Errorf("conferir pendências: %w", errors.Join(err, dead)))
	}
	if err := checkPending(pkgs, pending, version.CompareRPM); err != nil {
		return "", errors.Join(err, dead)
	}
	names := make([]string, len(pkgs))
	for i, p := range pkgs {
		names[i] = p.Name
	}
	locked, err := zypperLocks(ctx, l.run, names)
	if err != nil {
		return "", fmt.Errorf("conferir os pacotes travados: %w", err)
	}
	if len(locked) > 0 {
		return "", fmt.Errorf("%w: alguém travou neste computador: %s. Se for para atualizar, solte no terminal: zypper removelock %s", jobs.ErrRefused, strings.Join(locked, ", "), strings.Join(locked, " "))
	}
	command := append([]string{"--no-refresh", "update", "--auto-agree-with-licenses"}, names...)
	if snapshotRelease(inventory.OSRelease(l.readFile)["VERSION_ID"]) && coversAll(names, pending) {
		command = []string{"--no-refresh", "dup", "--auto-agree-with-licenses", "--no-allow-vendor-change"}
	}
	out, err := unit("", append([]string{"--", zypper.Env}, zypper.Args(command...)...)...)
	note, err := zypper.Outcome(string(out), err)
	if err != nil {
		return lastLines(out, 3), l.sick.with(ctx, "zypper", err)
	}
	// O zypper que não consegue trocar um pacote (só outro fornecedor o tem, por exemplo) diz "Nothing to do" e sai como se tudo tivesse dado certo.
	list, err := l.run.Run(ctx, rpmPath, "-qa", "--qf", rpmListFormat)
	if err != nil {
		return "", fmt.Errorf("conferir o que foi instalado: %w", err)
	}
	installed := readRPMList(list)
	if len(installed) == 0 {
		return "", errors.New("conferir o que foi instalado: o rpm não listou pacote nenhum")
	}
	var left []string
	for _, p := range pkgs {
		now, ok := installed[p.Name]
		if !ok {
			continue // trocado por outro, de nome novo: era um dos que faltavam, então estava instalado
		}
		if c, err := version.CompareRPM(now.evr, p.MinVersion); err != nil || c < 0 {
			left = append(left, p.Name+" "+now.evr)
		}
	}
	if len(left) > 0 {
		return lastLines(out, 3), fmt.Errorf("o zypper terminou, mas não trocou %s: nenhum repositório do mesmo fornecedor tem a versão pedida", strings.Join(left, ", "))
	}
	detail := fmt.Sprintf("zypper: %d pacote(s) pedidos (%s); %s", len(pkgs), strings.Join(names, ", "), zypper.Done(string(out)))
	if note != "" {
		detail += "; atenção: " + note
	}
	if dead != nil {
		detail += "; atenção: " + dead.Error()
	}
	return detail, nil
}

// coversAll: o pedido leva todos os pacotes que faltam.
func coversAll(names []string, pending []protocol.MissingUpdate) bool {
	return !slices.ContainsFunc(pending, func(u protocol.MissingUpdate) bool { return !slices.Contains(names, u.Package) })
}
