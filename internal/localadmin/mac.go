package localadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// macSupport cuida da conta de suporte de um Mac: a que a TI escolheu (Configuração › Parâmetros), porque o macOS não tem um
// administrador de fábrica. As senhas só passam pela entrada dos comandos, nunca pelos argumentos, que qualquer pessoa do Mac
// lê no ps. O código não depende do sistema em que compila, para ser testado em qualquer um.
type macSupport struct {
	// exec roda o comando com a entrada dada e devolve o que ele escreveu, nas duas saídas.
	exec  func(ctx context.Context, stdin, name string, args ...string) (string, error)
	users func(ctx context.Context) ([]protocol.LoggedUser, error)
}

const (
	macIDPath     = "/usr/bin/id"
	dsclPath      = "/usr/bin/dscl"
	dsGroupPath   = "/usr/sbin/dseditgroup"
	sysadminPath  = "/usr/sbin/sysadminctl"
	osascriptPath = "/usr/bin/osascript"
	firstMacUID   = 501
	macSupportGCN = "Suporte de TI"
)

func macRefuse(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{jobs.ErrRefused}, a...)...)
}

// dscl roda um comando no modo interativo do dscl, que o lê da entrada. Ele sai com 0 mesmo quando falha, e diz o erro no
// texto.
func (m macSupport) dscl(ctx context.Context, line string) error {
	out, err := m.exec(ctx, line+"\nquit\n", dsclPath, ".")
	for l := range strings.Lines(out) {
		if low := strings.ToLower(l); strings.Contains(low, "ds error") || strings.Contains(low, "failed") || strings.Contains(low, "denied") {
			return errors.New("o macOS recusou: " + strings.TrimSpace(l))
		}
	}
	return err
}

// works: a senha abre a conta.
func (m macSupport) works(ctx context.Context, account, pw string) error {
	return m.dscl(ctx, "authonly "+account+" "+pw)
}

// valid: works, para quem vem de fora do pacote: a linha do dscl só recebe o que é do formato.
func (m macSupport) valid(ctx context.Context, account, pw string) error {
	if !protocol.ValidMacSupport(account) || adminpw.Check(pw) != nil {
		return errors.New("conta ou senha fora do formato")
	}
	return m.works(ctx, account, pw)
}

// odScript confere ou troca a senha pelo OpenDirectory, que é o que o dscl usa por dentro. Serve para a senha que uma pessoa
// escolheu: espaço, aspas e acento não cabem na linha do dscl. O script inteiro vai pela entrada, com os valores em JSON.
const odScript = `ObjC.import('OpenDirectory');
const e = Ref(), node = $.ODNode.nodeWithSessionTypeError($.ODSession.defaultSession, $.kODNodeTypeLocalNodes, e);
const rec = node.recordWithRecordTypeNameAttributesError($.kODRecordTypeUsers, P.account, null, e);
let out = 'sem a conta';
if (!rec.isNil()) {
	const ok = P.pw ? rec.changePasswordToPasswordError(P.old, P.pw, e) : rec.verifyPasswordError(P.old, e);
	out = ok ? 'feito' : e[0].isNil() ? 'recusado' : ObjC.unwrap(e[0].localizedDescription);
}
out;
`

func (m macSupport) od(ctx context.Context, account, old, pw string) error {
	values, err := json.Marshal(map[string]string{"account": account, "old": old, "pw": pw})
	if err != nil {
		return err
	}
	out, err := m.exec(ctx, "const P = "+string(values)+";\n"+odScript, osascriptPath, "-l", "JavaScript", "-")
	if out = strings.TrimSpace(out); err == nil && out != "feito" {
		err = errors.New("o macOS recusou: " + out)
	}
	return err
}

// opens: a senha de antes vale agora.
func (m macSupport) opens(ctx context.Context, account, old string) bool {
	if adminpw.Check(old) == nil {
		return m.works(ctx, account, old) == nil
	}
	return m.od(ctx, account, old, "") == nil
}

func (m macSupport) change(ctx context.Context, account, old, pw string) error {
	if adminpw.Check(old) == nil {
		return m.dscl(ctx, "passwd /Users/"+account+" "+old+" "+pw)
	}
	return m.od(ctx, account, old, pw)
}

func (m macSupport) uid(ctx context.Context, account string) (int, bool) {
	out, err := m.exec(ctx, "", macIDPath, "-u", account)
	n, perr := strconv.Atoi(strings.TrimSpace(out))
	return n, err == nil && perr == nil
}

// hasToken: a conta abre o disco (tem o token seguro): a senha dela é também a do FileVault.
func (m macSupport) hasToken(ctx context.Context, account string) (bool, error) {
	out, err := m.exec(ctx, "", dsclPath, ".", "-read", "/Users/"+account, "AuthenticationAuthority")
	if err != nil {
		return false, err
	}
	return strings.Contains(out, ";SecureToken;"), nil
}

// set põe a senha na conta; sem a conta, cria. old: as que podem estar valendo.
func (m macSupport) set(ctx context.Context, account, pw string, old []string) (string, error) {
	// A nova vai numa linha do dscl: só entra a do sorteio, sem espaço nem aspas. A de antes pode ser a que uma pessoa escolheu.
	if !protocol.ValidMacSupport(account) || adminpw.Check(pw) != nil || slices.ContainsFunc(old, func(s string) bool { return adminpw.CheckOld(s) != nil }) {
		return "", macRefuse("conta ou senha fora do formato")
	}
	n, exists := m.uid(ctx, account)
	if !exists {
		return m.create(ctx, account, pw)
	}
	if n < firstMacUID {
		return "", macRefuse("%s é uma conta do sistema", account)
	}
	if out, _ := m.exec(ctx, "", dsGroupPath, "-o", "checkmember", "-m", account, "admin"); !strings.HasPrefix(strings.TrimSpace(out), "yes") {
		return "", macRefuse("a conta %s já existe neste Mac e não é administradora: pode ser de uma pessoa", account)
	}
	users, err := m.users(ctx)
	if err != nil {
		return "", macRefuse("não deu para ver quem está usando o Mac: %w", err)
	}
	if slices.ContainsFunc(users, func(u protocol.LoggedUser) bool { return strings.EqualFold(u.Account, account) }) {
		return "", macRefuse("a conta %s está com a sessão aberta neste Mac", account)
	}
	for _, o := range old {
		if !m.opens(ctx, account, o) {
			continue
		}
		if err := m.change(ctx, account, o, pw); err != nil {
			return "", err
		}
		return m.confirm(ctx, account, pw, "senha de "+account+" trocada")
	}
	token, err := m.hasToken(ctx, account)
	if err != nil {
		return "", macRefuse("não deu para ler a conta %s: %w", account, err)
	}
	if token { // o macOS recusa: sem a de antes, a conta deixaria de abrir o disco
		return "", macRefuse("a conta %s abre o disco deste Mac, e a senha dela só se troca com a de agora, que o patchd não tem: veja docs/admin-local.md", account)
	}
	if err := m.dscl(ctx, "passwd /Users/"+account+" "+pw); err != nil {
		return "", err
	}
	return m.confirm(ctx, account, pw, "o patchd assumiu a conta "+account)
}

func (m macSupport) create(ctx context.Context, account, pw string) (string, error) {
	out, err := m.exec(ctx, pw+"\n", sysadminPath, "-addUser", account, "-fullName", macSupportGCN, "-password", "-", "-admin")
	if _, ok := m.uid(ctx, account); !ok {
		return "", errors.Join(fmt.Errorf("a conta %s não foi criada: %s", account, lastLine(out)), err)
	}
	return m.confirm(ctx, account, pw, "conta "+account+" criada, administradora")
}

// confirm: só vale o que o macOS confirma.
func (m macSupport) confirm(ctx context.Context, account, pw, done string) (string, error) {
	if err := m.works(ctx, account, pw); err != nil {
		return "", fmt.Errorf("a senha nova não abre a conta %s: %w", account, err)
	}
	return done, nil
}

func lastLine(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(l[len(l)-1])
}
