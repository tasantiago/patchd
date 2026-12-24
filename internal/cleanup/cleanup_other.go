//go:build !windows

package cleanup

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"

	"golang.org/x/sys/unix"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxapps"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/zypper"
)

func systemFree() int64 {
	var st unix.Statfs_t
	if unix.Statfs("/", &st) != nil {
		return -1
	}
	// #nosec G115 -- trusted kernel Statfs counts for the local filesystem, not untrusted input
	return int64(st.Bavail) * int64(st.Bsize) //nolint:unconvert // Bsize muda de tipo entre sistemas
}

// isLink: no Unix, só o link simbólico (a varredura não entra nem apaga).
func isLink(_ string, d fs.DirEntry) bool { return d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 }

// lookTool acha a ferramenta do item (os testes trocam).
var lookTool = firstExisting

// firstExisting: o primeiro caminho que existe (o binário pode estar em /usr/bin ou /bin).
func firstExisting(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (c *Cleaner) runTool(ctx context.Context, rep *itemReport, timeout time.Duration, name string, args ...string) {
	before := c.free()
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if _, err := c.Run.Run(rctx, name, args...); err != nil {
		rep.say(err.Error())
	}
	if after := c.free(); before >= 0 && after > before {
		rep.freed += after - before
	}
}

// say junta uma observação às que já há.
func (r *itemReport) say(s string) {
	if r.note != "" {
		s = r.note + "; " + s
	}
	r.note = s
}

// cleanStores tira o que as lojas do Linux guardam sem uso: a revisão antiga de cada programa do Snap (que ele mantém para voltar atrás) e
// as peças do Flatpak que nenhum programa usa mais. Num Ubuntu, é comum serem alguns gigabytes.
func (c *Cleaner) cleanStores(ctx context.Context, rep *itemReport) {
	if c.Stores.Snapd.Present() {
		list, err := c.Stores.Snapd.List(ctx, true)
		if err != nil {
			rep.say(err.Error())
		}
		n := 0
		for _, s := range list {
			if s.Active() || !jobs.ValidSnap(s.Name) || !snapRevision.MatchString(s.Revision) {
				continue
			}
			c.runTool(ctx, rep, 5*time.Minute, linuxapps.SnapPath, "remove", s.Name, "--revision="+s.Revision)
			n++
		}
		if n > 0 {
			rep.say(fmt.Sprintf("%d versão(ões) antiga(s) de programas do Snap", n))
		}
		rep.freed += dropSnapCache(c.SnapCache)
	}
	if c.Stores.HasFlatpak() {
		// Fora das proteções do serviço: o Flatpak refaz o menu e os ícones num processo isolado.
		o := platform.Outside(platform.Unit{Timeout: 15 * time.Minute}, linuxapps.FlatpakPath, "uninstall", "--system", "--unused", "-y", "--noninteractive")
		c.runTool(ctx, rep, 16*time.Minute, o.Name, o.Args...)
	}
}

// dropSnapCache apaga da pasta de downloads do Snap o que não está mais instalado. Cada arquivo dela é o mesmo do programa instalado, com
// dois nomes: enquanto sobra um, a versão que saiu continua ocupando o disco.
func dropSnapCache(dir string) (freed int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		var st unix.Stat_t
		if !e.Type().IsRegular() || unix.Lstat(path, &st) != nil || st.Nlink != 1 {
			continue
		}
		if os.Remove(path) == nil {
			freed += st.Size
		}
	}
	return freed
}

// snapRevision: um número, ou x e um número na instalada de um arquivo.
var snapRevision = regexp.MustCompile(`^x?[0-9]{1,10}$`)

func (c *Cleaner) item(ctx context.Context, item string) itemReport {
	rep := itemReport{item: item}
	linux := runtime.GOOS == "linux"
	switch {
	case item == jobs.CleanupPatchd:
		// A pasta de dados é só do root: nenhum usuário planta link nela.
		for _, d := range c.patchdDirs() {
			c.sweep(&rep, d, os.Remove)
		}
	case !linux:
		rep.note = "não se aplica neste sistema"
	case item == jobs.CleanupSystemTemp:
		// O systemd-tmpfiles limpa /tmp e /var/tmp pela idade, com a regra do próprio sistema,
		// e é feito para rodar como root sem seguir links.
		if t := lookTool("/usr/bin/systemd-tmpfiles", "/bin/systemd-tmpfiles"); t != "" {
			// Fora das proteções do serviço: lá dentro, o /tmp é só do agente, e está vazio.
			o := platform.Outside(platform.Unit{Timeout: 10 * time.Minute}, t, "--clean")
			c.runTool(ctx, &rep, 11*time.Minute, o.Name, o.Args...)
		} else {
			rep.note = "sem o systemd-tmpfiles"
		}
	case item == jobs.CleanupUserTemp:
		rep.note = "não se aplica no Linux (os temporários são o /tmp, no item do sistema)"
	case item == jobs.CleanupUpdateCache:
		switch {
		case lookTool("/usr/bin/apt-get") != "":
			c.runTool(ctx, &rep, 10*time.Minute, "/usr/bin/apt-get", "clean")
		case lookTool(zypper.Path) != "": // antes do dnf, que o openSUSE também oferece
			c.runTool(ctx, &rep, 10*time.Minute, zypper.Env, zypper.Args("clean")...)
		case lookTool("/usr/bin/dnf") != "":
			c.runTool(ctx, &rep, 10*time.Minute, "/usr/bin/dnf", "clean", "packages")
		default:
			rep.note = "sem apt, dnf nem zypper"
		}
	case item == jobs.CleanupComponents:
		if j := lookTool("/usr/bin/journalctl", "/bin/journalctl"); j != "" {
			c.runTool(ctx, &rep, 10*time.Minute, j, "--vacuum-size=200M")
		} else {
			rep.note = "sem o journalctl"
		}
		c.cleanStores(ctx, &rep)
	}
	return rep
}
