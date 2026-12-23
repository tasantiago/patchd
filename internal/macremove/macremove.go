// Package macremove tira um programa de um Mac a pedido da TI (o job desinstalar com o método app; docs/macos.md). Faz o que
// arrastar o aplicativo para o Lixo faz, e o resto: fecha com educação o que está aberto, desliga e apaga os serviços que eram
// só dele e esquece os recibos de instalação que ficaram sem nenhum arquivo. Os documentos e os ajustes das pessoas ficam.
//
// Recusa o que não sai assim: o que é do macOS, e o que traz extensão de sistema (antivírus, VPN), que só o desinstalador do
// fabricante tira inteira. Enquanto o aplicativo está no lugar, qualquer tropeço deixa o Mac como estava.
package macremove

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	launchctlPath = "/bin/launchctl"
	plutilPath    = "/usr/bin/plutil"
	pkgutilPath   = "/usr/sbin/pkgutil"
	psPath        = "/bin/ps"
	killPath      = "/bin/kill"

	appsDir    = "/Applications"
	helpersDir = "/Library/PrivilegedHelperTools/"

	notice   = time.Minute // do aviso na tela até pedir que o programa feche
	closing  = time.Minute // quanto ele tem para fechar
	stopping = 10 * time.Second
	poll     = 2 * time.Second

	// leaving é o nome que o aplicativo ganha, escondido, enquanto é apagado: some da pasta de uma vez, e não aos pedaços.
	leaving = ".patchd-removendo-"
)

// Title: o título da janela do aviso.
const Title = "A equipe de TI vai remover um programa"

// Remover tira programas do Mac. Os campos são injetáveis nos testes.
type Remover struct {
	Run platform.Runner
	Mac macsession.Mac
	// Tell mostra o recado na tela, sem esperar que o fechem.
	Tell func(ctx context.Context, title, text string) (string, error)
	// Sleep espera d; falso se ctx acabou antes.
	Sleep func(ctx context.Context, d time.Duration) bool
	// Root: onde começa o disco ("/"); os testes usam uma pasta.
	Root string
}

// untouched é o erro em que nada mudou no Mac. later: vale tentar depois.
type untouched struct {
	error
	later bool
}

func (e untouched) Unwrap() error { return e.error }
func (e untouched) Is(t error) bool {
	return t == jobs.ErrNotStarted || e.later && t == jobs.ErrRetry
}

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{jobs.ErrRefused}, a...)...)
}

func later(format string, a ...any) error { return untouched{fmt.Errorf(format, a...), true} }

func (r *Remover) disk(p string) string { return filepath.Join(r.Root, filepath.FromSlash(p)) }

// Remove tira o programa do pedido e diz o que fez. Com jobs.ErrRefused ou jobs.ErrNotStarted, nada mudou.
func (r *Remover) Remove(ctx context.Context, jobID int64, p jobs.UninstallParams) (string, error) {
	if p.Method != protocol.UninstallApp {
		return "", refuse("no Mac o patchd remove só o que está na pasta Aplicativos (método %q)", p.Method)
	}
	if err := p.Validate(); err != nil {
		return "", refuse("%w", err)
	}
	apps, err := os.OpenRoot(r.disk(appsDir)) // nada, nem um atalho, leva a remoção para fora desta pasta
	if err != nil {
		return "", untouched{err, false}
	}
	defer apps.Close()
	rel := strings.TrimPrefix(p.Key, appsDir+"/")
	id, err := r.check(ctx, apps, rel, p)
	if err != nil {
		return "", err
	}
	people, err := r.Mac.Sessions(ctx)
	if err != nil {
		return "", later("ver quem está usando o Mac: %w", err)
	}
	done := []string{strings.TrimSpace(p.Name+" "+p.Version) + " removido"}
	receipts, unread := r.receipts(ctx, p.Key) // leva alguns segundos: antes de fechar, para ninguém o reabrir no meio
	closed, err := r.close(ctx, people, p)
	if err != nil {
		return "", err
	}
	if closed {
		done = append(done, "estava aberto e fechou, com aviso")
	}

	services := r.services(ctx, apps, rel, p.Key, id)
	r.launchctl(ctx, people, services, "bootout")
	r.stop(ctx, p.Key)
	r.sweep(apps)
	gone := leaving + strconv.FormatInt(jobID, 10)
	if err := apps.Rename(rel, gone); err != nil {
		r.launchctl(ctx, people, services, "bootstrap")
		return "", untouched{explain(err), false}
	}
	if err := apps.RemoveAll(gone); err != nil {
		done = append(done, fmt.Sprintf("sobrou a pasta escondida %s/%s (%v)", appsDir, gone, err))
	}
	if n, left := r.clean(services); n > 0 || len(left) > 0 {
		if n > 0 {
			done = append(done, fmt.Sprintf("serviços dele apagados: %d", n))
		}
		done = append(done, left...)
	}
	return strings.Join(slices.Concat(done, unread, r.forget(ctx, receipts)), "; "), nil
}

// sweep apaga o que ficou de uma remoção interrompida no meio (o Mac desligou enquanto o agente apagava).
func (r *Remover) sweep(apps *os.Root) {
	entries, _ := os.ReadDir(r.disk(appsDir))
	for _, e := range entries {
		if n, ok := strings.CutPrefix(e.Name(), leaving); ok && n != "" && strings.Trim(n, "0123456789") == "" {
			_ = apps.RemoveAll(e.Name())
		}
	}
}

// explain diz o que fazer quando o macOS não deixa tirar o aplicativo do lugar.
func explain(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("o macOS não deixou; nada foi removido: dê ao agente do patchd o Acesso Total ao Disco (docs/macos.md), ou, se o programa está bloqueado no Finder, desmarque Bloqueado em Obter Informações (%w)", err)
	}
	return fmt.Errorf("nada foi removido: %w", err)
}

// info lê um valor do Info.plist do aplicativo; "" se não tem.
func (r *Remover) info(ctx context.Context, app, key string) string {
	out, err := r.Run.Run(ctx, plutilPath, "-extract", key, "raw", "-o", "-", "--", app+"/Contents/Info.plist")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// check confere que o que está no lugar é o programa do pedido, e um que sai assim. Devolve o identificador dele.
func (r *Remover) check(ctx context.Context, apps *os.Root, rel string, p jobs.UninstallParams) (string, error) {
	st, err := apps.Lstat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", refuse("%s não está mais na pasta Aplicativos (já saiu?)", p.Name)
	case err != nil:
		return "", refuse("ler %s: %w", p.Key, err)
	case !st.IsDir():
		return "", refuse("%s é um atalho: o programa fica em outro lugar, ou é do macOS", p.Key)
	}
	id := r.info(ctx, p.Key, "CFBundleIdentifier")
	if id == "" {
		return "", refuse("%s não se identifica como um programa de Mac (os de iPhone e iPad são assim): tire pelo Finder", p.Name)
	}
	if _, err := apps.Lstat(rel + "/Contents/_MASReceipt/receipt"); err != nil && strings.HasPrefix(strings.ToLower(id), "com.apple.") {
		return "", refuse("%s é da Apple e não veio da App Store: pode ser parte do macOS", p.Name)
	}
	if ext := names(apps, rel+"/Contents/Library/SystemExtensions"); len(ext) > 0 {
		return "", refuse("%s tem uma extensão de sistema (%s), que ficaria para trás: use o desinstalador do fabricante", p.Name, ext[0])
	}
	if p.Version != "" {
		short, build := r.info(ctx, p.Key, "CFBundleShortVersionString"), r.info(ctx, p.Key, "CFBundleVersion")
		if p.Version != short && p.Version != build {
			return "", refuse("a versão instalada de %s é %s, não a %s do pedido", p.Name, cmp.Or(short, build, "desconhecida"), p.Version)
		}
	}
	return id, nil
}

// names: o que há numa pasta do aplicativo; vazio se ela não existe.
func names(apps *os.Root, dir string) []string {
	f, err := apps.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	list, _ := f.Readdirnames(-1)
	list = slices.DeleteFunc(list, func(n string) bool { return strings.HasPrefix(n, ".") })
	slices.Sort(list)
	return list
}

// close avisa quem está usando o programa e pede que ele feche. Falso: não estava aberto. O programa que continua aberto tem
// algo por salvar: nada é removido, e o pedido volta para outra hora.
func (r *Remover) close(ctx context.Context, people []macsession.Session, p jobs.UninstallParams) (bool, error) {
	each := func(f func(context.Context, macsession.Session, string) ([]macsession.App, error)) (list []macsession.App, err error) {
		for _, s := range people {
			l, err := f(ctx, s, p.Key)
			if err != nil {
				return nil, later("%w; nada foi removido", err)
			}
			list = append(list, l...)
		}
		return list, nil
	}
	open, err := each(r.Mac.Inside)
	if err != nil || len(open) == 0 {
		return false, err
	}
	// Sem ninguém na tela, não há a quem avisar; fechar com educação continua valendo.
	_, _ = r.Tell(ctx, Title, fmt.Sprintf("O programa %s vai ser removido deste Mac e fecha sozinho em 1 minuto.\n\nSalve agora o que estiver aberto nele. Os seus arquivos continuam no lugar.", p.Name))
	if !r.Sleep(ctx, notice) {
		return false, later("%w; nada foi removido", ctx.Err())
	}
	asked, err := each(r.Mac.QuitInside)
	if err != nil {
		return false, err
	}
	for waited := time.Duration(0); ; waited += poll {
		now, err := each(r.Mac.Inside)
		if err != nil {
			return false, err
		}
		// Só conta quem recebeu o pedido: um serviço pode reabrir o programa, e esse outro não tem nada por salvar.
		now = slices.DeleteFunc(now, func(a macsession.App) bool {
			return !slices.ContainsFunc(asked, func(b macsession.App) bool { return a.PID == b.PID })
		})
		switch {
		case len(now) == 0:
			return true, nil
		case waited >= closing:
			return false, later("%s continuou aberto, e pode haver algo por salvar; nada foi removido", macsession.Names(now))
		case !r.Sleep(ctx, poll):
			return false, later("%w; nada foi removido", ctx.Err())
		}
	}
}

// service é um serviço do launchd que era só do programa.
type service struct {
	label  string
	daemon bool   // roda pelo sistema; senão, na sessão de cada pessoa
	file   string // o plist a apagar; "" se está dentro do aplicativo
	helper string // o executável dele, fora do aplicativo
}

// Untouchable: o serviço com este nome é do macOS ou do próprio patchd, e nenhum programa o leva embora. Um programa mal-intencionado
// pode trazer dentro dele um serviço com um desses nomes, para desligar o agente que o remove.
func Untouchable(label string) bool {
	return slices.ContainsFunc([]string{"com.apple.", "com.patchd.", "io.github.tasantiago.patchd."}, func(p string) bool { return strings.HasPrefix(label, p) })
}

// services acha os serviços do programa: os que rodam algo de dentro dele e os que se declaram só dele.
func (r *Remover) services(ctx context.Context, apps *os.Root, rel, app, id string) (out []service) {
	others := map[string]bool{} // os nomes dos serviços de outros programas
	read := func(file string) (s service, mine bool) {
		b, err := r.Run.Run(ctx, plutilPath, "-convert", "json", "-r", "-o", "-", "--", file)
		var pl struct {
			Label, Program   string
			ProgramArguments []string
			Associated       any `json:"AssociatedBundleIdentifiers"`
		}
		if err != nil || json.Unmarshal(b, &pl) != nil || pl.Label == "" || Untouchable(pl.Label) {
			return s, false
		}
		program := pl.Program
		if program == "" && len(pl.ProgramArguments) > 0 {
			program = pl.ProgramArguments[0]
		}
		s = service{label: pl.Label}
		if strings.HasPrefix(program, app+"/") {
			return s, true
		}
		if strings.HasPrefix(program, helpersDir) && path.Clean(program) == program {
			s.helper = program
		}
		return s, onlyOf(pl.Associated, id)
	}
	for _, d := range []struct {
		dir    string
		daemon bool
	}{{"LaunchDaemons", true}, {"LaunchAgents", false}} {
		entries, _ := os.ReadDir(r.disk("/Library/" + d.dir))
		for _, e := range entries {
			file := "/Library/" + d.dir + "/" + e.Name()
			if !strings.HasSuffix(e.Name(), ".plist") || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			s, mine := read(file)
			if !mine {
				others[s.label] = true
				continue
			}
			s.daemon, s.file = d.daemon, file
			out = append(out, s)
		}
		for _, n := range names(apps, rel+"/Contents/Library/"+d.dir) {
			if s, _ := read(app + "/Contents/Library/" + d.dir + "/" + n); s.label != "" {
				out = append(out, service{label: s.label, daemon: d.daemon})
			}
		}
	}
	// Trazer dentro dele um serviço com o nome do de outro não dá a este programa o direito de desligá-lo.
	return slices.DeleteFunc(out, func(s service) bool { return s.file == "" && others[s.label] })
}

// onlyOf: o serviço se declara de um programa só, o de identificador id.
func onlyOf(v any, id string) bool {
	switch v := v.(type) {
	case string:
		return v == id
	case []any:
		return len(v) > 0 && !slices.ContainsFunc(v, func(x any) bool { return x != any(id) })
	}
	return false
}

// launchctl desliga (bootout) ou volta a ligar (bootstrap) os serviços, no sistema e na sessão de cada pessoa. O que não
// estava ligado dá erro, e tudo bem: quem confere o resultado é quem chama.
func (r *Remover) launchctl(ctx context.Context, people []macsession.Session, list []service, verb string) {
	do := func(domain string, s service) {
		args := []string{verb, domain + "/" + s.label}
		if verb == "bootstrap" {
			if s.file == "" {
				return // o macOS liga de novo os de dentro do aplicativo
			}
			args = []string{verb, domain, s.file}
		}
		_, _ = r.Run.Run(ctx, launchctlPath, args...)
	}
	for _, s := range list {
		if s.daemon {
			do("system", s)
			continue
		}
		for _, p := range people {
			do("gui/"+p.UID, s)
		}
	}
}

// running: os processos que rodam de dentro do aplicativo.
func (r *Remover) running(ctx context.Context, app string) (pids []string) {
	out, _ := r.Run.Run(ctx, psPath, "-axo", "pid=,comm=")
	for line := range strings.Lines(string(out)) {
		pid, program, _ := strings.Cut(strings.TrimSpace(line), " ")
		if n, err := strconv.Atoi(pid); err == nil && n > 1 && strings.HasPrefix(strings.TrimSpace(program), app+"/") {
			pids = append(pids, pid)
		}
	}
	return pids
}

// stop encerra o que sobrou em segundo plano depois de o programa fechar: ajudantes sem janela, sem nada por salvar.
func (r *Remover) stop(ctx context.Context, app string) {
	for _, signal := range []string{"-TERM", "-KILL"} {
		pids := r.running(ctx, app)
		if len(pids) == 0 {
			return
		}
		_, _ = r.Run.Run(ctx, killPath, append([]string{signal}, pids...)...)
		for waited := time.Duration(0); waited < stopping && len(r.running(ctx, app)) > 0; waited += poll {
			if !r.Sleep(ctx, poll) {
				return
			}
		}
	}
}

// clean apaga os arquivos dos serviços. left: o que não deu para apagar.
func (r *Remover) clean(list []service) (n int, left []string) {
	for _, s := range list {
		if s.file == "" {
			continue
		}
		if err := os.Remove(r.disk(s.file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			left = append(left, fmt.Sprintf("sobrou o serviço %s (%v)", s.file, err))
			continue
		}
		n++
		if s.helper == "" {
			continue
		}
		if err := os.Remove(r.disk(s.helper)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			left = append(left, fmt.Sprintf("sobrou o ajudante %s (%v)", s.helper, err))
		}
	}
	return n, left
}

var (
	packagePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,254}$`)
	locationPattern = regexp.MustCompile(`(?m)^location: (.*)$`)
)

// receipt é o recibo de um instalador, e o que ele pôs no disco.
type receipt struct {
	id    string
	files []string
}

// receipts: os recibos (pkgutil) dos instaladores que puseram algo dentro do aplicativo. Lê um por um, porque o --file-info, que
// responderia de uma vez, não acha o arquivo que um pacote acabou de pôr.
func (r *Remover) receipts(ctx context.Context, app string) (found []receipt, notes []string) {
	out, err := r.Run.Run(ctx, pkgutilPath, "--pkgs")
	if err != nil {
		return nil, []string{"não deu para ler os recibos de instalação: o inventário pode continuar mostrando o pacote"}
	}
	for id := range strings.Lines(string(out)) {
		id = strings.TrimSpace(id)
		if !packagePattern.MatchString(id) || strings.HasPrefix(id, "com.apple.") {
			continue
		}
		info, _ := r.Run.Run(ctx, pkgutilPath, "--pkg-info", id)
		m := locationPattern.FindSubmatch(info)
		if m == nil {
			continue
		}
		at := path.Join("/", strings.TrimSpace(string(m[1])))
		if !under(app, at) && !under(at, app) {
			continue
		}
		list, err := r.Run.Run(ctx, pkgutilPath, "--only-files", "--files", id)
		if err != nil {
			notes = append(notes, "não deu para ler o recibo "+id)
			continue
		}
		rc, its := receipt{id: id}, false
		for f := range strings.Lines(string(list)) {
			if f = strings.TrimSpace(f); f != "" {
				rc.files = append(rc.files, path.Join(at, f))
				its = its || under(path.Join(at, f), app)
			}
		}
		if its {
			found = append(found, rc)
		}
	}
	return found, notes
}

// under: p é a pasta dir, ou está dentro dela. O disco do Mac não distingue maiúsculas.
func under(p, dir string) bool {
	dir = strings.TrimSuffix(dir, "/")
	return strings.EqualFold(p, dir) || len(p) > len(dir) && p[len(dir)] == '/' && strings.EqualFold(p[:len(dir)], dir)
}

// forget esquece os recibos que ficaram sem nenhum arquivo no disco; do que ainda tem, diz qual. Sem isto, o inventário
// continuaria mostrando um programa que já saiu.
func (r *Remover) forget(ctx context.Context, list []receipt) (notes []string) {
	for _, rc := range list {
		if i := slices.IndexFunc(rc.files, func(f string) bool { _, err := os.Lstat(r.disk(f)); return err == nil }); i >= 0 {
			notes = append(notes, fmt.Sprintf("o instalador %s pôs mais coisas no Mac, que ficaram (%s)", rc.id, rc.files[i]))
			continue
		}
		if _, err := r.Run.Run(ctx, pkgutilPath, "--forget", rc.id); err != nil {
			notes = append(notes, "não deu para esquecer o recibo "+rc.id)
		}
	}
	return notes
}
