package protocol

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// CapabilitySecurityFix (docs/seguranca-dispositivos.md): o agente faz as correções de segurança
// do catálogo do job correcao. Os anteriores recusam o nome.
const CapabilitySecurityFix = "correcao-seguranca-v1"

// Posture é a segurança de uma máquina (docs/seguranca-dispositivos.md): o que protege o
// computador da pessoa além das atualizações (cifra do disco, firewall, antivírus, quem é
// administrador, acesso remoto, protocolos velhos). Vai no estado do check-in; o servidor a
// guarda à parte e anota cada mudança.
//
// Só fatos: o que é problema, e o quanto, é o servidor que diz (internal/posture). Um ponteiro
// nil é "o agente não conseguiu saber, ou o sistema não tem". Nunca vai senha, hash ou chave:
// da senha do logon automático vai só o fato de ela estar gravada.
type Posture struct {
	CollectedAt time.Time        `json:"collected_at"`
	OS          string           `json:"os"`                // GOOS: windows, linux ou darwin
	Volumes     []PostureVolume  `json:"volumes,omitempty"` // os discos internos
	Firewall    *PostureFirewall `json:"firewall,omitempty"`
	Antivirus   []PostureAV      `json:"antivirus,omitempty"`
	AVKnown     bool             `json:"av_known,omitempty"` // o sistema informa os antivírus: a lista vazia é "nenhum"
	Admins      []PostureAdmin   `json:"admins,omitempty"`   // o grupo local de administradores
	AdminsKnown bool             `json:"admins_known,omitempty"`
	RDP         *bool            `json:"rdp,omitempty"` // a Área de Trabalho Remota aceita conexões
	NLA         *bool            `json:"nla,omitempty"` // e exige o login antes de abrir a sessão
	SSH         *bool            `json:"ssh,omitempty"` // o servidor SSH atende
	SSHRoot     *bool            `json:"ssh_root,omitempty"`
	SSHPassword *bool            `json:"ssh_password,omitempty"`
	AutoLogon   *bool            `json:"auto_logon,omitempty"`
	// AutoLogonPassword: há uma senha gravada em texto no Registro (só o fato).
	AutoLogonPassword *bool    `json:"auto_logon_password,omitempty"`
	Guest             *bool    `json:"guest,omitempty"` // a conta convidado está ligada
	NoPassword        []string `json:"no_password,omitempty"`
	SMB1              *bool    `json:"smb1,omitempty"`
	UAC               *bool    `json:"uac,omitempty"`
	WDigest           *bool    `json:"wdigest,omitempty"`   // o Windows guarda a senha em texto na memória
	LSA               *bool    `json:"lsa,omitempty"`       // o LSASS roda protegido
	LAPS              *bool    `json:"laps,omitempty"`      // a senha do administrador local é gerida
	LockSecs          *int     `json:"lock_secs,omitempty"` // política de bloqueio por inatividade (0: não há)
	SIP               *bool    `json:"sip,omitempty"`       // macOS: proteção da integridade do sistema
	Gatekeeper        *bool    `json:"gatekeeper,omitempty"`
	MAC               string   `json:"mac,omitempty"` // Linux: "SELinux", "AppArmor" ou "nenhum"
	// Startup: o que inicia sozinho e parece um golpe (só os suspeitos). StartupKnown: o agente
	// olhou; ausente, é anterior ou não conseguiu ler.
	Startup      []PostureStartup `json:"startup,omitempty"`
	StartupKnown bool             `json:"startup_known,omitempty"`
	// Guesses: de onde vieram senhas erradas demais nas últimas 24 h. GuessesKnown: o agente olhou;
	// ausente, é anterior ou não conseguiu ler.
	Guesses      []PostureGuess `json:"guesses,omitempty"`
	GuessesKnown bool           `json:"guesses_known,omitempty"`
	Errors       []string       `json:"errors,omitempty"`
}

// PostureGuess: senhas erradas demais vindas do mesmo lugar. Count vai arredondado para baixo (20, 50,
// 100, 500, 1000): a contagem exata mudaria a postura a cada coleta.
type PostureGuess struct {
	From     string   `json:"from,omitempty"` // o endereço; vazio: neste computador
	How      string   `json:"how,omitempty"`  // GuessRemote, GuessNetwork, GuessScreen ou GuessService
	Count    int      `json:"count"`
	Accounts []string `json:"accounts,omitempty"` // contas que existem; no máximo MaxGuessAccounts
	Many     bool     `json:"many,omitempty"`     // tentou várias contas
	Unknown  bool     `json:"unknown,omitempty"`  // e contas que não existem (o nome não vai: pode ser uma senha digitada no lugar errado)
}

// Por onde a senha errada chegou.
const (
	GuessRemote  = "remoto"  // Área de Trabalho Remota ou SSH
	GuessNetwork = "rede"    // pasta ou impressora compartilhada, outro serviço de rede
	GuessScreen  = "tela"    // alguém no teclado
	GuessService = "servico" // um serviço ou uma tarefa agendada
)

// PostureStartup: um item de inicialização suspeito. Where: o que roda, sem senhas.
type PostureStartup struct {
	Name   string `json:"name"`
	Source string `json:"source,omitempty"` // "Registro (Run)", "Tarefa agendada"...
	User   string `json:"user,omitempty"`   // vazio: vale para todos
	Where  string `json:"where,omitempty"`
	Why    string `json:"why,omitempty"`
}

// PostureVolume: um volume interno e a cifra dele.
type PostureVolume struct {
	Mount     string `json:"mount"`
	System    bool   `json:"system,omitempty"`
	Encrypted *bool  `json:"encrypted,omitempty"` // cifrado e com a proteção ligada
	Detail    string `json:"detail,omitempty"`    // "BitLocker suspenso", "cifrando"
}

// PostureFirewall: o firewall do sistema. Off: os perfis desligados (Windows).
type PostureFirewall struct {
	Name    string   `json:"name,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
	Off     []string `json:"off,omitempty"`
}

// PostureAV: um antivírus registrado no sistema.
type PostureAV struct {
	Name    string `json:"name"`
	Active  *bool  `json:"active,omitempty"`   // a proteção em tempo real
	Updated *bool  `json:"updated,omitempty"`  // as assinaturas
	AgeDays *int   `json:"age_days,omitempty"` // a idade das assinaturas
}

// PostureAdmin: um membro do grupo local de administradores.
type PostureAdmin struct {
	Name     string `json:"name"`               // DOMINIO\nome (Windows) ou nome
	Group    bool   `json:"group,omitempty"`    // um grupo, não uma conta
	Builtin  bool   `json:"builtin,omitempty"`  // o administrador de fábrica (RID 500, root)
	Disabled bool   `json:"disabled,omitempty"` // conta desligada
	Local    bool   `json:"local,omitempty"`    // conta da própria máquina
	Temp     bool   `json:"temp,omitempty"`     // por tempo limitado, dado pelo patchd: sai sozinho
	SID      string `json:"sid,omitempty"`      // Windows: o número da conta, que não depende de o domínio responder
	Stale    bool   `json:"stale,omitempty"`    // o servidor marca: nesta leitura o Windows não soube o nome, e este é o da anterior
}

// Limites da postura: o agente e o servidor cortam (Clip).
const (
	MaxPostureVolumes = 16
	MaxPostureAV      = 8
	MaxPostureAdmins  = 64
	MaxPostureNames   = 32
	MaxPostureStartup = 20
	MaxPostureGuesses = 10
	MaxGuessAccounts  = 5
	maxPostureText    = 200
)

// Clip corta listas e textos nos limites, tira caracteres de controle e ordena o que não tem
// ordem (para a mesma postura ser sempre igual).
func (p Posture) Clip() Posture {
	line := func(s string) string { return diagLine(s, maxPostureText) }
	p.Volumes = append([]PostureVolume(nil), clipList(p.Volumes, MaxPostureVolumes)...)
	for i := range p.Volumes {
		p.Volumes[i].Mount, p.Volumes[i].Detail = line(p.Volumes[i].Mount), line(p.Volumes[i].Detail)
	}
	if p.Firewall != nil {
		f := *p.Firewall
		f.Name = line(f.Name)
		f.Off = append([]string(nil), clipList(f.Off, MaxPostureNames)...)
		for i := range f.Off {
			f.Off[i] = line(f.Off[i])
		}
		p.Firewall = &f
	}
	p.Antivirus = append([]PostureAV(nil), clipList(p.Antivirus, MaxPostureAV)...)
	for i := range p.Antivirus {
		p.Antivirus[i].Name = line(p.Antivirus[i].Name)
	}
	slices.SortStableFunc(p.Antivirus, func(a, b PostureAV) int { return strings.Compare(a.Name, b.Name) })
	p.Admins = append([]PostureAdmin(nil), clipList(p.Admins, MaxPostureAdmins)...)
	for i := range p.Admins {
		p.Admins[i].Name, p.Admins[i].SID, p.Admins[i].Stale = line(p.Admins[i].Name), line(p.Admins[i].SID), false
	}
	slices.SortStableFunc(p.Admins, func(a, b PostureAdmin) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	p.NoPassword = append([]string(nil), clipList(p.NoPassword, MaxPostureNames)...)
	for i := range p.NoPassword {
		p.NoPassword[i] = line(p.NoPassword[i])
	}
	slices.Sort(p.NoPassword)
	p.Startup = append([]PostureStartup(nil), p.Startup...)
	for i, x := range p.Startup {
		p.Startup[i] = PostureStartup{Name: line(x.Name), Source: line(x.Source), User: line(x.User), Where: line(x.Where), Why: line(x.Why)}
	}
	slices.SortStableFunc(p.Startup, func(a, b PostureStartup) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Source, b.Source), strings.Compare(a.User, b.User), strings.Compare(a.Where, b.Where))
	})
	p.Startup = clipList(p.Startup, MaxPostureStartup)
	p.Guesses = append([]PostureGuess(nil), clipList(p.Guesses, MaxPostureGuesses)...)
	for i := range p.Guesses {
		g := &p.Guesses[i]
		g.From, g.How, g.Count = line(g.From), line(g.How), max(g.Count, 0)
		g.Accounts = append([]string(nil), clipList(g.Accounts, MaxGuessAccounts)...)
		for k := range g.Accounts {
			g.Accounts[k] = line(g.Accounts[k])
		}
	}
	p.MAC = line(p.MAC)
	p.Errors = append([]string(nil), clipList(p.Errors, MaxDiagErrors)...)
	for i := range p.Errors {
		p.Errors[i] = line(p.Errors[i])
	}
	return p
}
