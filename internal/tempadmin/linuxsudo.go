package tempadmin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// O administrador por tempo limitado no Linux: uma regra do sudo para a pessoa, com o prazo dentro dela, e outra do polkit, para as janelas
// que pedem a senha de administrador. Não é o grupo sudo ou wheel: ele só vale depois de sair da conta, e o sudo não o desfaz sozinho se o
// agente parar. O código não depende do sistema em que compila, para ser testado em qualquer um.

const (
	sudoPath   = "/usr/bin/sudo"
	idPath     = "/usr/bin/id"
	sudoersDir = "etc/sudoers.d"
	// O polkit de hoje lê regras em JavaScript; o do Ubuntu 22.04 e do Debian 11 (0.105), uma lista de quem é administrador.
	polkitDir  = "etc/polkit-1/rules.d"
	polkitList = "etc/polkit-1/localauthority.conf.d"
	sudoPrefix = "patchd-tempo-" // sem ponto: o sudo pula os nomes com ponto
	listFile   = "99-patchd-tempo.conf"
	// As contas das pessoas começam aqui; as do domínio têm números muito maiores.
	linuxFirstUID, linuxNobody, linuxNobody16 = 1000, 65534, 65535
)

// SystemArg é o subcomando do agente que escreve as regras no /etc.
const SystemArg = "admin-tempo-sistema"

// visudoPaths: quem confere a regra antes de ela valer.
var visudoPaths = []string{"/usr/sbin/visudo", "/sbin/visudo", "/usr/bin/visudo"}

// linuxAdmins é o group do Linux. id: "1001 ana.souza".
type linuxAdmins struct {
	run    platform.Runner                       // fora das proteções do serviço: preso a elas, o sudo se recusa a rodar
	system func(op string, args ...string) error // o subcomando do agente que escreve no /etc (Sudo)
}

func (g linuxAdmins) Person(account string) (id, refusal string, err error) {
	out, err := g.run.Run(context.Background(), idPath, "-u", "--", account)
	uid, perr := strconv.Atoi(strings.TrimSpace(string(out)))
	switch {
	case err != nil || perr != nil:
		return "", "a conta " + account + " não existe neste computador", nil
	case uid < linuxFirstUID || uid == linuxNobody || uid == linuxNobody16:
		return "", account + " não é a conta de uma pessoa", nil
	}
	name, err := g.run.Run(context.Background(), idPath, "-un", "--", account)
	if err != nil {
		return "", "", err
	}
	return strconv.Itoa(uid) + " " + strings.TrimSpace(string(name)), "", nil
}

// sudoAll: a linha do "sudo -l" de quem pode tudo: "(ALL : ALL) ALL", "(ALL) NOPASSWD: ALL", com o prazo ou sem ele.
var sudoAll = regexp.MustCompile(`^\s*\((ALL|root)\s*(:\s*\S+\s*)?\)(\s\S+)*\sALL\s*$`)

// Sudoer diz se a conta manda em tudo pelo sudo. Presa às proteções do serviço, a pergunta falha: run é um platform.OutsideRunner.
func Sudoer(ctx context.Context, run platform.Runner, name string) (bool, error) {
	out, err := run.Run(ctx, sudoPath, "-n", "-l", "-U", name)
	if slices.ContainsFunc(strings.Split(string(out), "\n"), sudoAll.MatchString) {
		return true, nil
	}
	if err != nil && !strings.Contains(string(out)+err.Error(), "not allowed to run sudo") { // o sudo-rs sai com erro quando a resposta é não
		return false, fmt.Errorf("ver o que %s pode pelo sudo: %w", name, err)
	}
	return false, nil
}

func splitID(id string) (uid, name string) {
	uid, name, _ = strings.Cut(id, " ")
	return uid, name
}

func (g linuxAdmins) Has(id string) (bool, error) {
	_, name := splitID(id)
	return Sudoer(context.Background(), g.run, name)
}

func (g linuxAdmins) Add(id string, until time.Time) error {
	uid, name := splitID(id)
	return g.system("dar", uid, name, strconv.FormatInt(until.Unix(), 10))
}

func (g linuxAdmins) Remove(id string) error {
	uid, _ := splitID(id)
	return g.system("tirar", uid)
}

// Sudo escreve e apaga as regras no /etc. Quem o chama é o subcomando do agente, fora das proteções do serviço.
type Sudo struct {
	Root string // "/"; os testes trocam
	Run  platform.Runner
}

// SystemCommand é o subcomando: "dar <número> <nome> <fim>" ou "tirar <número>".
func (s Sudo) SystemCommand(ctx context.Context, args []string) error {
	bad := errors.New("uso interno do serviço")
	if len(args) < 2 {
		return bad
	}
	uid, err := strconv.Atoi(args[1])
	if err != nil || uid < linuxFirstUID {
		return bad
	}
	switch {
	case args[0] == "tirar" && len(args) == 2:
		return s.Deny(uid)
	case args[0] == "dar" && len(args) == 4 && args[2] != "" && !strings.ContainsAny(args[2], "\n\r\x00"):
		until, err := strconv.ParseInt(args[3], 10, 64)
		if err != nil {
			return bad
		}
		return s.Allow(ctx, uid, args[2], time.Unix(until, 0).UTC())
	}
	return bad
}

func (s Sudo) path(parts ...string) string {
	return filepath.Join(append([]string{s.Root}, parts...)...)
}

func (s Sudo) has(dir string) bool {
	fi, err := os.Stat(s.path(dir))
	return err == nil && fi.IsDir()
}

// rule: a regra da pessoa, pelo número da conta: o nome pode ter barra, arroba e espaço. timed: com o prazo dentro dela, que o próprio sudo
// cumpre.
func rule(uid int, name string, until time.Time, timed bool) string {
	limit := ""
	if timed {
		limit = "NOTAFTER=" + until.UTC().Format("20060102150405") + "Z "
	}
	return fmt.Sprintf("# patchd: %s é administrador deste computador por tempo limitado, até %s UTC.\n# O agente apaga este arquivo no fim do prazo.\n#%d ALL=(ALL:ALL) %sALL\n",
		strings.ToValidUTF8(name, "?"), until.UTC().Format("02/01/2006 15:04"), uid, limit)
}

// polkitRule: a janela que pede a senha de um administrador aceita a da própria pessoa, até o prazo.
func polkitRule(uid int, name string, until time.Time) string {
	quoted, _ := json.Marshal(name)
	return fmt.Sprintf("// patchd: administrador por tempo limitado, até %s UTC. O agente apaga este arquivo no fim do prazo.\npolkit.addAdminRule(function(action, subject) {\n"+
		"    if (subject.user == %s && Date.now() < %d) {\n        return [\"unix-user:%d\"];\n    }\n});\n", until.UTC().Format("02/01/2006 15:04"), quoted, until.UnixMilli(), uid)
}

// Allow põe a regra do sudo, confere que ela vale e põe a do polkit.
func (s Sudo) Allow(ctx context.Context, uid int, name string, until time.Time) error {
	if !s.has(sudoersDir) {
		return errors.New("o sudo deste computador não tem a pasta /etc/sudoers.d")
	}
	visudo := ""
	for _, p := range visudoPaths {
		if _, err := os.Stat(s.path(p)); err == nil {
			visudo = p
			break
		}
	}
	if visudo == "" {
		return errors.New("falta o visudo, que confere a regra antes de ela valer")
	}
	final := s.path(sudoersDir, sudoPrefix+strconv.Itoa(uid))
	draft := s.path(sudoersDir, "."+sudoPrefix+strconv.Itoa(uid)+".novo") // com ponto no nome: o sudo não o lê
	defer os.Remove(draft)
	var why error
	for _, timed := range []bool{true, false} { // um sudo que não conheça o prazo fica com o do agente
		if err := writeMode(draft, rule(uid, name, until, timed), 0o440); err != nil {
			return err
		}
		if _, why = s.Run.Run(ctx, visudo, "-cf", draft); why == nil {
			break
		}
	}
	if why != nil {
		return fmt.Errorf("o sudo não aceita a regra: %w", why)
	}
	if err := os.Rename(draft, final); err != nil {
		return err
	}
	ok, err := Sudoer(ctx, s.Run, name)
	if err == nil && !ok {
		err = errors.New("o sudo deste computador não usou a regra: confira se o /etc/sudoers tem a linha @includedir /etc/sudoers.d")
	}
	if err == nil && s.has(polkitDir) {
		err = writeMode(s.path(polkitDir, "49-"+sudoPrefix+strconv.Itoa(uid)+".rules"), polkitRule(uid, name, until), 0o644)
	}
	if err == nil {
		err = s.oldPolkit()
	}
	if err != nil {
		return errors.Join(err, s.Deny(uid))
	}
	return nil
}

// Deny apaga as regras da pessoa. O que não existe já está apagado.
func (s Sudo) Deny(uid int) error {
	n := strconv.Itoa(uid)
	var errs []error
	for _, p := range []string{s.path(sudoersDir, sudoPrefix+n), s.path(polkitDir, "49-"+sudoPrefix+n+".rules")} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(append(errs, s.oldPolkit())...)
}

// oldPolkit refaz a lista de administradores do polkit 0.105: os que já valiam e quem tem a regra do sudo agora. O último arquivo da pasta
// manda, e por isso ele repete os outros.
func (s Sudo) oldPolkit() error {
	if !s.has(polkitList) || s.has(polkitDir) {
		return nil
	}
	mine := s.path(polkitList, listFile)
	granted, _ := filepath.Glob(s.path(sudoersDir, sudoPrefix+"*"))
	if len(granted) == 0 {
		if err := os.Remove(mine); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	ids := ""
	files, _ := filepath.Glob(s.path(polkitList, "*.conf"))
	slices.Sort(files)
	for _, f := range files {
		b, err := os.ReadFile(f) // #nosec G304 -- os arquivos da pasta do polkit
		if err != nil || f == mine {
			continue
		}
		for line := range strings.Lines(string(b)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "AdminIdentities="); ok {
				ids = v
			}
		}
	}
	list := []string{cmp.Or(strings.Trim(ids, "; "), "unix-user:0")}
	for _, g := range granted {
		list = append(list, "unix-user:"+strings.TrimPrefix(filepath.Base(g), sudoPrefix))
	}
	return writeMode(mine, "# patchd: administrador por tempo limitado. O agente apaga este arquivo no fim do prazo.\n[Configuration]\nAdminIdentities="+strings.Join(list, ";")+"\n", 0o644)
}

// writeMode grava com a permissão certa desde o começo, por um arquivo com ponto no nome.
func writeMode(path, text string, mode os.FileMode) error {
	tmp := filepath.Join(filepath.Dir(path), "."+strings.TrimPrefix(filepath.Base(path), ".")+".parte")
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) // #nosec G304 -- pastas fixas do /etc
	if err != nil {
		return err
	}
	defer os.Remove(tmp) // sem efeito depois da troca de nome
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chmod(mode), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
