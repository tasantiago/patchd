// Package posture diz o quanto um computador está protegido, a partir dos fatos que o agente
// manda (protocol.Posture) e do que o servidor já sabe da máquina (firmware, notebook ou não).
// É puro: sem banco e sem rede (docs/seguranca-dispositivos.md).
//
// Não muda o compliance nem a pontuação do Shield: é outra pergunta. "Não sei" nunca vira "em
// ordem": aparece como sem informação.
package posture

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Level: o resultado de uma conferência, do pior para o melhor.
type Level string

const (
	Bad     Level = "grave"   // deixa o computador exposto
	Warn    Level = "atencao" // vale corrigir
	Unknown Level = "sem_dado"
	OK      Level = "ok"
	NA      Level = "nao_se_aplica"
)

// Rank ordena: o pior primeiro.
func (l Level) Rank() int { return slices.Index([]Level{Bad, Warn, Unknown, OK, NA}, l) }

// Label é o nome para pessoas.
func (l Level) Label() string {
	switch l {
	case Bad:
		return "grave"
	case Warn:
		return "atenção"
	case OK:
		return "em ordem"
	case NA:
		return "não se aplica"
	}
	return "sem informação"
}

// Check descreve uma conferência.
type Check struct {
	ID, Label string
	Why       string // o risco, em uma frase
	How       string // como corrigir
	OS        []string
}

// Conferências, na ordem da tela.
const (
	Encryption  = "cifra"
	Firewall    = "firewall"
	Antivirus   = "antivirus"
	Signatures  = "assinaturas"
	Admins      = "administradores"
	NoPassword  = "sem-senha" // #nosec G101 -- nome de uma conferência, não uma senha
	AutoLogon   = "logon-automatico"
	Guest       = "convidado"
	RemoteLogin = "acesso-remoto"
	SMB1        = "smb1"
	UAC         = "uac"
	Memory      = "senha-na-memoria"
	AccessCtl   = "controle-de-acesso"
	Integrity   = "integridade"
	Boot        = "boot-seguro"
	Lock        = "bloqueio-de-tela"
	Startup     = "inicio-suspeito"
	Guesses     = "tentativas-de-senha" // #nosec G101 -- nome de uma conferência, não uma senha
)

var all = []string{"windows", "linux", "darwin"}

// Checks é a lista fechada das conferências.
var Checks = []Check{
	{Encryption, "Cifra do disco", "Quem levar o computador ou o disco lê tudo o que está nele.", "Ligue o BitLocker (Windows), o FileVault (macOS) ou reinstale com LUKS (Linux). Guarde a chave de recuperação.", all},
	{Firewall, "Firewall", "Sem ele, qualquer programa que escute na rede fica ao alcance dos outros computadores.", "Ligue o firewall nas três redes (domínio, privada e pública), de preferência por política.", all},
	{Antivirus, "Antivírus", "Um arquivo malicioso roda sem que nada o pare.", "Confira o antivírus da instituição; se ele saiu, reinstale ou ligue o Microsoft Defender.", []string{"windows"}},
	{Signatures, "Assinaturas do antivírus", "Um antivírus com assinaturas velhas não conhece os ataques novos.", "Confira se a máquina alcança o servidor de assinaturas e peça a atualização.", []string{"windows"}},
	{Admins, "Administradores locais", "Com conta de administrador, um clique errado instala qualquer coisa, inclusive o que rouba senha.", "Tire a conta do grupo Administradores (no Linux, sudo ou wheel); use uma conta separada para administrar.", all},
	{Startup, "Início suspeito", "Um programa que volta sozinho depois do reinício, de uma pasta temporária ou por um comando escondido, é como um golpe costuma ficar no computador.", "Se ninguém da TI pôs, tire o computador da rede e passe o antivírus antes de apagar o item. Se é da instituição, ponha o nome em Inícios esperados (Parâmetros).", all},
	{Guesses, "Tentativas de senha", "Muitas senhas erradas do mesmo lugar são alguém testando senhas, ou uma senha velha gravada que vai travando a conta da pessoa.", "Se o endereço é de fora ou de um computador que ninguém reconhece, bloqueie-o no firewall e investigue a origem. Se é da casa, procure nela a senha antiga: unidade de rede, tarefa agendada, serviço, celular.", []string{"windows", "linux"}},
	{NoPassword, "Contas sem senha", "Qualquer pessoa na frente do computador entra nessas contas.", "Defina uma senha ou bloqueie a conta.", []string{"linux"}},
	{AutoLogon, "Logon automático", "O computador liga já aberto; no Windows, a senha pode ficar gravada em texto no Registro.", "Desligue o logon automático e troque a senha da conta usada nele.", all},
	{Guest, "Conta convidado", "Dá acesso sem senha e sem dizer quem foi.", "Desligue a conta convidado.", []string{"windows", "darwin"}},
	{RemoteLogin, "Acesso remoto", "Um acesso remoto sem exigir o login antes, ou direto como root, é a porta mais tentada.", "Na Área de Trabalho Remota, exija a autenticação em nível de rede (NLA); no SSH, PermitRootLogin no (ou prohibit-password).", all},
	{SMB1, "SMBv1", "Protocolo dos anos 80, por onde o WannaCry se espalhou.", "Remova o recurso SMB 1.0/CIFS. Confira antes se alguma impressora ou servidor antigo depende dele.", []string{"windows"}},
	{UAC, "Controle de Conta de Usuário (UAC)", "Sem o UAC, todo programa aberto por um administrador roda com poder total.", "Ligue o UAC (EnableLUA) e reinicie.", []string{"windows"}},
	{Memory, "Senha na memória", "O WDigest guarda a senha em texto na memória, onde as ferramentas de ataque a leem.", "Tire o valor UseLogonCredential do WDigest.", []string{"windows"}},
	{AccessCtl, "SELinux ou AppArmor", "Limita o estrago de um serviço invadido.", "Ligue o SELinux (enforcing) ou o AppArmor.", []string{"linux"}},
	{Integrity, "Proteções do macOS", "O SIP e o Gatekeeper impedem que o sistema seja alterado e que um programa sem assinatura rode.", "Religue: csrutil enable (na recuperação) e spctl --master-enable.", []string{"darwin"}},
	{Boot, "Secure Boot", "Sem ele, um programa pode se instalar antes do Windows e ficar invisível.", "Ligue o Secure Boot na BIOS (a aba BIOS da máquina mostra se dá para fazer por aqui).", []string{"windows"}},
	{Lock, "Bloqueio por inatividade", "A tela aberta e sem ninguém é acesso livre.", "Defina por política o limite de inatividade do computador (InactivityTimeoutSecs), até 15 minutos.", []string{"windows"}},
}

// ByID: a conferência pelo nome.
func ByID(id string) (Check, bool) {
	i := slices.IndexFunc(Checks, func(c Check) bool { return c.ID == id })
	if i < 0 {
		return Check{}, false
	}
	return Checks[i], true
}

// Policy: as escolhas da instituição (Configuração › Parâmetros › Segurança dos dispositivos).
type Policy struct {
	Off    []string // conferências que não contam
	Admins []string // quem pode estar no grupo de administradores; aceita * no fim ou no começo
	// Support: a conta de suporte de que o patchd cuida, por sistema: darwin e linux (docs/admin-local.md).
	Support map[string]string
	Startup []string // itens de inicialização que são da instituição; aceita *
}

// ParseOff lê a lista de conferências desligadas; nome desconhecido é erro.
func ParseOff(v string) ([]string, error) {
	var out []string
	for _, id := range split(v) {
		id = strings.ToLower(id)
		if _, ok := ByID(id); !ok {
			return nil, fmt.Errorf("conferência desconhecida %q (use %s)", id, strings.Join(IDs(), ", "))
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// ParseAdmins lê a lista dos administradores esperados.
func ParseAdmins(v string) ([]string, error) {
	return parseNames(v, "%q aceitaria qualquer administrador")
}

// ParseStartup lê a lista dos itens de inicialização da instituição.
func ParseStartup(v string) ([]string, error) { return parseNames(v, "%q aceitaria qualquer item") }

func parseNames(v, wide string) ([]string, error) {
	var out []string
	for _, a := range split(v) {
		switch {
		case len(a) > 200:
			return nil, fmt.Errorf("nome longo demais: %.40s…", a)
		case strings.Trim(a, "*") == "":
			return nil, fmt.Errorf(wide, a)
		case strings.ContainsAny(a, "?[]"):
			return nil, fmt.Errorf("%q: só o * vale como curinga", a)
		}
		out = append(out, a)
	}
	if len(out) > 100 {
		return nil, fmt.Errorf("%d nomes (máximo 100)", len(out))
	}
	return out, nil
}

// IDs: os nomes das conferências.
func IDs() []string {
	out := make([]string, len(Checks))
	for i, c := range Checks {
		out[i] = c.ID
	}
	return out
}

func split(v string) []string {
	var out []string
	for _, s := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Allowed diz se o membro está na lista dos esperados. Vale o nome inteiro (DOMINIO\nome) ou só
// o que vem depois da barra, sem diferença de maiúsculas.
func (p Policy) Allowed(name string) bool {
	full := strings.ToLower(name)
	_, short, ok := strings.Cut(full, `\`)
	for _, a := range p.Admins {
		a = strings.ToLower(a)
		if match(a, full) || ok && !strings.Contains(a, `\`) && match(a, short) {
			return true
		}
	}
	return false
}

func match(pattern, name string) bool {
	// path.Match trata a barra invertida como escape: ela vira um caractere comum.
	esc := func(s string) string { return strings.NewReplacer(`\`, "\x00", "/", "\x01").Replace(s) }
	ok, err := path.Match(esc(pattern), esc(name))
	return err == nil && ok
}

// Machine é o que o servidor sabe além da postura.
type Machine struct {
	OS         string // windows, linux ou darwin
	Laptop     bool
	SecureBoot *bool
	Legacy     bool // BIOS legado, sem Secure Boot
	Virtual    bool
}

// Result é o resultado de uma conferência.
type Result struct {
	Check  Check
	Level  Level
	Detail string
	Names  []string // os administradores fora do esperado (Admins), os itens suspeitos (Startup) ou as origens (Guesses)
}

// Evaluate faz as conferências que servem ao sistema da máquina, fora as desligadas.
func Evaluate(p protocol.Posture, m Machine, pol Policy) []Result {
	var out []Result
	for _, c := range Checks {
		if !slices.Contains(c.OS, m.OS) || slices.Contains(pol.Off, c.ID) {
			continue
		}
		level, detail := judge(c.ID, p, m, pol)
		if level == NA {
			continue
		}
		r := Result{Check: c, Level: level, Detail: detail}
		if c.ID == Admins && level == Warn {
			r.Names = Unexpected(p, pol)
		}
		if c.ID == Startup && level == Warn {
			for _, x := range SuspectStartup(p, pol) {
				r.Names = append(r.Names, StartupName(x))
			}
		}
		if c.ID == Guesses && level != OK { // uma origem a mais é notícia, mesmo com o nível igual
			for _, g := range p.Guesses {
				r.Names = append(r.Names, strings.TrimSpace(g.From+" "+g.How))
			}
			slices.Sort(r.Names)
		}
		out = append(out, r)
	}
	return out
}

// Worst: o pior nível da lista (vazia: sem informação).
func Worst(list []Result) Level {
	w := Unknown
	for i, r := range list {
		if i == 0 || r.Level.Rank() < w.Rank() {
			w = r.Level
		}
	}
	return w
}

// Count: quantas conferências em cada nível.
func Count(list []Result) map[Level]int {
	out := map[Level]int{}
	for _, r := range list {
		out[r.Level]++
	}
	return out
}

// Sorted: as piores primeiro, mantendo a ordem da lista dentro do nível.
func Sorted(list []Result) []Result {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b Result) int { return cmp.Compare(a.Level.Rank(), b.Level.Rank()) })
	return out
}

const (
	staleSignatures = 7   // dias
	maxLockSecs     = 900 // 15 min
)

func judge(id string, p protocol.Posture, m Machine, pol Policy) (Level, string) {
	// want: o valor que protege; bad: o nível quando é o contrário.
	flag := func(v *bool, want bool, bad Level, good, wrong string) (Level, string) {
		switch {
		case v == nil:
			return Unknown, ""
		case *v == want:
			return OK, good
		}
		return bad, wrong
	}
	switch id {
	case Encryption:
		return judgeEncryption(p, m)
	case Firewall:
		if p.Firewall == nil {
			return Unknown, ""
		}
		wrong := "desligado"
		if len(p.Firewall.Off) > 0 {
			wrong = "desligado: " + strings.Join(p.Firewall.Off, ", ")
		}
		return flag(p.Firewall.Enabled, true, Bad, p.Firewall.Name, wrong)
	case Antivirus:
		if !p.AVKnown {
			return Unknown, ""
		}
		var on, off []string
		for _, a := range p.Antivirus {
			if a.Active != nil && *a.Active {
				on = append(on, a.Name)
			} else {
				off = append(off, a.Name)
			}
		}
		switch {
		case len(on) > 0:
			return OK, strings.Join(on, ", ")
		case len(off) > 0:
			return Bad, "sem proteção em tempo real: " + strings.Join(off, ", ")
		}
		return Bad, "nenhum antivírus"
	case Signatures:
		if !p.AVKnown {
			return Unknown, ""
		}
		level, detail := NA, ""
		for _, a := range p.Antivirus {
			if a.Active == nil || !*a.Active {
				continue // o desligado conta na conferência do antivírus
			}
			switch {
			case a.AgeDays != nil && *a.AgeDays > staleSignatures:
				return Warn, fmt.Sprintf("%s: assinaturas de %d dias atrás", a.Name, *a.AgeDays)
			case a.AgeDays == nil && a.Updated != nil && !*a.Updated:
				return Warn, a.Name + ": assinaturas vencidas"
			case a.AgeDays != nil || a.Updated != nil:
				level, detail = OK, a.Name
			case level == NA:
				level = Unknown
			}
		}
		return level, detail
	case Admins:
		return judgeAdmins(p, pol)
	case Startup:
		if !p.StartupKnown {
			return NA, "" // agente anterior: não conta como falta de informação
		}
		list := SuspectStartup(p, pol)
		if len(list) == 0 {
			return OK, "nada fora do comum"
		}
		return Warn, joinSome(startupTexts(list), 3)
	case Guesses:
		return judgeGuesses(p)
	case NoPassword:
		if !p.AdminsKnown {
			return Unknown, ""
		}
		if len(p.NoPassword) > 0 {
			return Bad, strings.Join(p.NoPassword, ", ")
		}
		return OK, "nenhuma"
	case AutoLogon:
		if p.AutoLogonPassword != nil && *p.AutoLogonPassword {
			return Bad, "a senha de uma conta está gravada em texto no Registro"
		}
		return flag(p.AutoLogon, false, Bad, "desligado", "o computador entra sozinho numa conta")
	case Guest:
		return flag(p.Guest, false, Warn, "desligada", "ligada")
	case RemoteLogin:
		return judgeRemote(p)
	case SMB1:
		return flag(p.SMB1, false, Bad, "desligado", "o protocolo ainda está instalado")
	case UAC:
		return flag(p.UAC, true, Bad, "ligado", "desligado")
	case Memory:
		return flag(p.WDigest, false, Bad, "não fica gravada", "o WDigest guarda a senha em texto")
	case AccessCtl:
		switch p.MAC {
		case "":
			return Unknown, ""
		case "nenhum":
			return Warn, "nenhum dos dois ligado"
		}
		return OK, p.MAC
	case Integrity:
		var off []string
		if p.SIP != nil && !*p.SIP {
			off = append(off, "SIP desligado")
		}
		if p.Gatekeeper != nil && !*p.Gatekeeper {
			off = append(off, "Gatekeeper desligado")
		}
		switch {
		case len(off) > 0:
			return Bad, strings.Join(off, ", ")
		case p.SIP == nil || p.Gatekeeper == nil:
			return Unknown, ""
		}
		return OK, "SIP e Gatekeeper ligados"
	case Boot:
		switch {
		case m.Virtual:
			return NA, ""
		case m.Legacy:
			return Warn, "a máquina usa o modo legado da BIOS"
		}
		return flag(m.SecureBoot, true, Warn, "ligado", "desligado")
	case Lock:
		switch {
		case p.LockSecs == nil:
			return Unknown, ""
		case *p.LockSecs <= 0:
			return Warn, "sem política de bloqueio"
		case *p.LockSecs > maxLockSecs:
			return Warn, fmt.Sprintf("só depois de %d minutos", *p.LockSecs/60)
		}
		return OK, fmt.Sprintf("em %d minutos", max(*p.LockSecs/60, 1))
	}
	return Unknown, ""
}

// judgeEncryption: no notebook, o disco sem cifra é grave (ele sai do prédio); no de mesa,
// atenção; na máquina virtual, o disco é do servidor: não se aplica.
func judgeEncryption(p protocol.Posture, m Machine) (Level, string) {
	if m.Virtual {
		return NA, ""
	}
	bad := Warn
	if m.Laptop {
		bad = Bad
	}
	var open, unknown, good []string
	for _, v := range p.Volumes {
		name := v.Mount
		if v.Detail != "" {
			name += " (" + v.Detail + ")"
		}
		switch {
		case v.Encrypted == nil:
			unknown = append(unknown, name)
		case *v.Encrypted:
			good = append(good, name)
		default:
			open = append(open, name)
		}
	}
	switch {
	case len(open) > 0:
		return bad, "sem cifra: " + strings.Join(open, ", ")
	case len(good) == 0:
		return Unknown, strings.Join(unknown, ", ")
	}
	return OK, strings.Join(good, ", ")
}

// Unexpected: os administradores fora da lista da instituição. Sem lista, as contas de pessoa
// (grupos e a conta de fábrica não entram).
func Unexpected(p protocol.Posture, pol Policy) []string {
	var out []string
	for _, a := range p.Admins {
		if _, none := Nameless(a.Name); none || a.Disabled || a.Temp || pol.Allowed(a.Name) || a.Builtin || a.Name != "" && a.Name == pol.Support[p.OS] {
			continue
		}
		if len(pol.Admins) == 0 && a.Group {
			continue
		}
		out = append(out, a.Name)
	}
	return out
}

// SuspectStartup: os itens suspeitos fora da lista da instituição. O nome da lista vale para o nome
// do item ou para o que ele roda.
func SuspectStartup(p protocol.Posture, pol Policy) []protocol.PostureStartup {
	var out []protocol.PostureStartup
	for _, x := range p.Startup {
		if !slices.ContainsFunc(pol.Startup, func(a string) bool {
			a = strings.ToLower(a)
			return match(a, strings.ToLower(x.Name)) || match(a, strings.ToLower(x.Where))
		}) {
			out = append(out, x)
		}
	}
	return out
}

func startupTexts(list []protocol.PostureStartup) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = StartupName(x) + ": " + x.Why
	}
	return out
}

// guessBad: a partir daqui, de outro computador, é ataque e não engano.
const guessBad = 100

func judgeGuesses(p protocol.Posture) (Level, string) {
	if !p.GuessesKnown {
		return NA, "" // agente anterior: não conta como falta de informação
	}
	level, texts := OK, []string{}
	for _, g := range p.Guesses {
		if g.From != "" && (g.Count >= guessBad || g.Many) {
			level = Bad
		} else if level == OK {
			level = Warn
		}
		texts = append(texts, GuessText(g))
	}
	if level == OK {
		return OK, "nada fora do comum em 24 h"
	}
	return level, joinSome(texts, 3)
}

var guessHow = map[string]string{protocol.GuessRemote: "pelo acesso remoto", protocol.GuessNetwork: "pela rede", protocol.GuessScreen: "no teclado", protocol.GuessService: "por um serviço ou tarefa agendada"}

// GuessText: de onde vieram as senhas erradas, numa linha.
func GuessText(g protocol.PostureGuess) string {
	s := fmt.Sprintf("%d ou mais senhas erradas em 24 h", g.Count)
	if how := guessHow[g.How]; how != "" {
		s += " " + how
	}
	if g.From != "" {
		s += ", de " + g.From
	}
	who := strings.Join(g.Accounts, ", ")
	switch {
	case g.Many && who != "":
		who += " e outras"
	case g.Many:
		who = "várias contas"
	}
	if g.Unknown {
		who = strings.TrimPrefix(who+", contas que não existem", ", ")
	}
	if who != "" {
		s += " (" + who + ")"
	}
	return s
}

// StartupWhy: os itens com esses nomes (StartupName) e o motivo de cada um.
func StartupWhy(p protocol.Posture, names []string) []string {
	return startupTexts(slices.DeleteFunc(slices.Clone(p.Startup), func(x protocol.PostureStartup) bool { return !slices.Contains(names, StartupName(x)) }))
}

// StartupName identifica o item: dois com o mesmo nome em lugares diferentes são dois.
func StartupName(x protocol.PostureStartup) string {
	if x.Source == "" {
		return x.Name
	}
	return x.Name + " (" + x.Source + ")"
}

func judgeAdmins(p protocol.Posture, pol Policy) (Level, string) {
	if !p.AdminsKnown {
		return Unknown, ""
	}
	extra := Unexpected(p, pol)
	if len(extra) == 0 {
		if slices.ContainsFunc(p.Admins, func(a protocol.PostureAdmin) bool { _, none := Nameless(a.Name); return none }) {
			return Unknown, ""
		}
		return OK, "só os esperados"
	}
	return Warn, joinSome(extra, 5)
}

func judgeRemote(p protocol.Posture) (Level, string) {
	var bad, info []string
	level := OK
	switch {
	case p.RDP != nil && *p.RDP && p.NLA != nil && !*p.NLA:
		bad, level = append(bad, "Área de Trabalho Remota sem a autenticação em nível de rede (NLA)"), Bad
	case p.RDP != nil && *p.RDP:
		info = append(info, "Área de Trabalho Remota ligada, com NLA")
	}
	if p.SSH != nil && *p.SSH {
		if p.SSHRoot != nil && *p.SSHRoot {
			bad = append(bad, "SSH aceita root com senha")
			level = Bad
		} else {
			info = append(info, "SSH ligado")
		}
	}
	switch {
	case level != OK:
		return level, strings.Join(bad, "; ")
	case p.RDP == nil && p.SSH == nil:
		return Unknown, ""
	case len(info) == 0:
		return OK, "nenhum ligado"
	}
	return OK, strings.Join(info, "; ")
}

func joinSome(l []string, n int) string {
	if len(l) <= n {
		return strings.Join(l, ", ")
	}
	return strings.Join(l[:n], ", ") + fmt.Sprintf(" e mais %d", len(l)-n)
}

// Known é o último resultado conhecido de uma conferência (o que não se leu não o apaga).
type Known struct {
	Level Level    `json:"level"`
	Names []string `json:"names,omitempty"`
}

// Change é uma conferência que mudou.
type Change struct {
	Check    string
	From, To Level
	Detail   string   // o de agora
	Added    []string // administradores ou itens de inicialização que entraram
}

// Worse: a mudança piorou: um problema que não havia, um que ficou mais grave, ou um
// administrador a mais.
func (c Change) Worse() bool {
	return (c.To == Bad || c.To == Warn) && (c.To.Rank() < c.From.Rank() || len(c.Added) > 0)
}

// Update compara os resultados de agora com os últimos conhecidos e devolve as mudanças e os
// conhecidos novos. A primeira avaliação de uma conferência só a registra: não é mudança. O que
// agora é sem informação também não é: fica o último conhecido, e uma leitura que falha uma vez
// não vira dois avisos.
func Update(known map[string]Known, now []Result) ([]Change, map[string]Known) {
	next := map[string]Known{}
	for k, v := range known {
		next[k] = v
	}
	var out []Change
	for _, r := range now {
		if r.Level == Unknown {
			continue
		}
		b, ok := known[r.Check.ID]
		next[r.Check.ID] = Known{Level: r.Level, Names: r.Names}
		if !ok {
			continue
		}
		var added []string
		for _, n := range r.Names {
			if !slices.Contains(b.Names, n) {
				added = append(added, n)
			}
		}
		if b.Level != r.Level || !slices.Equal(b.Names, r.Names) {
			out = append(out, Change{Check: r.Check.ID, From: b.Level, To: r.Level, Detail: r.Detail, Added: added})
		}
	}
	return out, next
}
