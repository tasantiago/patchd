package protocol

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/texto"
)

// CapabilityDiagnose (docs/diagnostico.md): o agente entende o job diagnostico (só leitura) e
// devolve o Diagnosis em JobResult.Diagnosis. Os anteriores recusam o job: o servidor não o
// manda a eles.
const CapabilityDiagnose = "diagnostico-v1"

// CapabilityQuickFix (docs/correcoes-rapidas.md): o agente entende o job correcao (o catálogo
// fechado das correções do atendimento). Os anteriores recusam o job.
const CapabilityQuickFix = "correcao-rapida-v1"

// CapabilityLinuxFixes: o agente do Linux conhece as correções que só o Linux tem (jobs.LinuxFixes). Os anteriores recusam o job.
const CapabilityLinuxFixes = "correcao-linux-v1"

// CapabilityLockScreen: o agente sabe bloquear a tela (a correção bloquear-tela do mesmo job). Os
// anteriores recusam o nome.
const CapabilityLockScreen = "correcao-bloquear-v1"

// Diagnosis é o retrato de uma máquina para o atendimento (N1 e N2): o que costuma explicar um
// chamado (rede, DNS, relógio, domínio, serviços, impressão, erros recentes, quedas, o que
// pesa agora, saúde do disco e da bateria). Só fatos: quem diz se é problema e o que fazer é o
// servidor (internal/diagnose), para a regra mudar sem atualizar o agente.
//
// Um bloco nil não foi coletado (o sistema não informa, ou falhou: Errors diz qual e por quê).
// Nada aqui traz conteúdo de documento, nome de quem imprimiu, título de janela ou linha de
// comando de processo.
type Diagnosis struct {
	CollectedAt time.Time       `json:"collected_at"`
	BootAt      *time.Time      `json:"boot_at,omitempty"`
	Network     *DiagNetwork    `json:"network,omitempty"`
	Server      *DiagServer     `json:"server,omitempty"`
	Domain      *DiagDomain     `json:"domain,omitempty"`
	Accounts    []DiagAccount   `json:"accounts,omitempty"` // a conta de quem está conectado
	Certs       []DiagCert      `json:"certs,omitempty"`    // os certificados digitais, do computador e da pessoa
	Services    []DiagService   `json:"services,omitempty"` // automáticos que não estão rodando, ou em falha
	Printing    *DiagPrinting   `json:"printing,omitempty"`
	Shares      []DiagShare     `json:"shares,omitempty"`  // as pastas de rede de quem está conectado
	Events      []DiagEvent     `json:"events,omitempty"`  // erros das últimas 24 h, agrupados
	Crashes     []DiagCrash     `json:"crashes,omitempty"` // quedas do sistema e programas que fecharam sozinhos (7 dias)
	Processes   []DiagProcess   `json:"processes,omitempty"`
	DiskHealth  []DiagDisk      `json:"disk_health,omitempty"`
	Battery     *DiagBattery    `json:"battery,omitempty"`
	Load        *DiagLoad       `json:"load,omitempty"`
	Boot        *DiagBoot       `json:"boot,omitempty"`  // quanto demora para ligar (docs/lentidao.md)
	Linux       *DiagLinux      `json:"linux,omitempty"` // o que só o Linux tem (docs/linux.md)
	Errors      []string        `json:"errors,omitempty"`
	Done        map[string]bool `json:"done,omitempty"` // blocos coletados (uma lista vazia coletada é "nada encontrado")
}

// Blocos da coleta (Diagnosis.Done).
const (
	DiagBlockNetwork   = "rede"
	DiagBlockServer    = "servidor"
	DiagBlockDomain    = "dominio"
	DiagBlockAccounts  = "contas"
	DiagBlockCerts     = "certificados"
	DiagBlockServices  = "servicos"
	DiagBlockPrinting  = "impressao"
	DiagBlockEvents    = "eventos"
	DiagBlockCrashes   = "quedas"
	DiagBlockProcesses = "processos"
	DiagBlockDisks     = "discos"
	DiagBlockBattery   = "bateria"
	DiagBlockBoot      = "partida"
	DiagBlockShares    = "pastas"
	DiagBlockLinux     = "linux"
)

// DiagNetwork: o caminho para fora da máquina.
type DiagNetwork struct {
	Gateway string    `json:"gateway,omitempty"` // o IPv4 do roteador; vazio: sem rota padrão
	Ping    *DiagPing `json:"ping,omitempty"`    // do gateway; nil: não testado
	DNS     []DiagDNS `json:"dns,omitempty"`
	WiFi    *DiagWiFi `json:"wifi,omitempty"`  // só com Wi-Fi conectado
	Proxy   string    `json:"proxy,omitempty"` // o proxy do sistema, sem usuário nem senha
	// LinkMbps: a velocidade do cabo que leva ao roteador; 0: é Wi-Fi, ou não se sabe.
	LinkMbps int        `json:"link_mbps,omitempty"`
	Drops    *DiagDrops `json:"drops,omitempty"` // nil: não deu para ler
	// Internet: o que o próprio sistema acha da saída para a internet (DiagInternet*). Vazio: ele não diz.
	Internet string `json:"internet,omitempty"`
}

// O sistema confere sozinho a saída para a internet, a cada mudança de rede: aqui vai só o que ele achou.
const (
	DiagInternetOK     = "ok"
	DiagInternetPortal = "portal" // a rede pede uma confirmação antes: hotel, aeroporto, visitantes, firewall
	DiagInternetNone   = "sem"    // está na rede, e ela não leva à internet
)

// DiagDropDays: de quantos dias são as quedas.
const DiagDropDays = 7

// DiagDrops: as vezes em que a rede caiu e voltou logo. Suspender, desligar e sair do lugar não contam.
type DiagDrops struct {
	Count int        `json:"count"`
	List  []DiagDrop `json:"list,omitempty"` // as mais novas, até MaxDiagDrops
}

// DiagDrop é uma queda.
type DiagDrop struct {
	At      time.Time `json:"at"`
	Seconds int       `json:"seconds"`        // até voltar
	Name    string    `json:"name,omitempty"` // a rede ou a placa
}

// DiagPing: a resposta a um ping. O silêncio não prova queda (há roteador que não responde).
type DiagPing struct {
	OK     bool    `json:"ok"`
	Millis float64 `json:"ms,omitempty"`
}

// DiagDNS: a resolução do nome do servidor do patchd por um servidor de DNS da máquina.
type DiagDNS struct {
	Addr   string  `json:"addr"`
	OK     bool    `json:"ok"`
	Millis float64 `json:"ms,omitempty"`
	Error  string  `json:"error,omitempty"`
}

// DiagWiFi: o sinal da rede sem fio, em %.
type DiagWiFi struct {
	SSID   string `json:"ssid,omitempty"`
	Signal int    `json:"signal"`
}

// DiagServer: o servidor do patchd visto da máquina. SkewSeconds: o relógio da máquina menos o
// do servidor (positivo: a máquina está adiantada).
type DiagServer struct {
	OK          bool    `json:"ok"`
	Millis      float64 `json:"ms,omitempty"`
	SkewSeconds *int64  `json:"skew_seconds,omitempty"`
	Relay       bool    `json:"relay,omitempty"` // falando pelo relé (fora da rede da instituição)
	Error       string  `json:"error,omitempty"`
}

// DiagDomain: a máquina no domínio e o canal seguro com o controlador (nil: não se sabe).
type DiagDomain struct {
	Joined        bool   `json:"joined"`
	Name          string `json:"name,omitempty"`
	SecureChannel *bool  `json:"secure_channel,omitempty"`
	Detail        string `json:"detail,omitempty"`
}

// DiagAccount: a situação da conta de quem está conectado, como o controlador de domínio (ou a própria
// máquina, na conta local) responde. Nada de senha: só se ela venceu e quando vence.
type DiagAccount struct {
	Account           string     `json:"account"` // DOMINIO\usuario
	Local             bool       `json:"local,omitempty"`
	Locked            bool       `json:"locked,omitempty"`   // senhas erradas demais
	Disabled          bool       `json:"disabled,omitempty"` // desativada por um administrador
	Expired           bool       `json:"expired,omitempty"`  // a validade da conta acabou
	PasswordExpired   bool       `json:"password_expired,omitempty"`
	PasswordExpiresAt *time.Time `json:"password_expires_at,omitempty"` // nil: não vence, ou não se sabe
}

// DiagCert: um certificado digital instalado. O nome vai sem o CPF ou o CNPJ.
type DiagCert struct {
	Person string    `json:"person,omitempty"` // DOMINIO\usuario; vazio: do computador
	Name   string    `json:"name"`
	Issuer string    `json:"issuer,omitempty"`
	ICP    bool      `json:"icp,omitempty"` // da ICP-Brasil (o e-CPF, o e-CNPJ)
	From   time.Time `json:"from"`
	Until  time.Time `json:"until"`
}

// DiagService: um serviço automático que não está rodando (Windows) ou em falha (Linux).
type DiagService struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	State    string `json:"state"`
	ExitCode int64  `json:"exit_code,omitempty"`
}

// DiagLinux: o que trava um Linux e não aparece para quem usa: o gerenciador de pacotes parado no meio, o /boot cheio de kernel antigo,
// o disco que o sistema passou para só leitura.
type DiagLinux struct {
	Packages    string   `json:"packages,omitempty"` // apt, dnf ou zypper; vazio: a distribuição não tem nenhum deles
	Broken      []string `json:"broken,omitempty"`   // pacotes instalados pela metade
	Missing     []string `json:"missing,omitempty"`  // dependências que faltam
	Problem     string   `json:"problem,omitempty"`  // o banco de pacotes não abre: o que ele disse
	Busy        string   `json:"busy,omitempty"`     // quem está instalando agora: o resto não foi conferido
	BusyMinutes int      `json:"busy_minutes,omitempty"`
	BootFreeMB  int      `json:"boot_free_mb,omitempty"`
	BootTotalMB int      `json:"boot_total_mb,omitempty"` // 0: o /boot não é uma partição à parte
	BootTight   bool     `json:"boot_tight,omitempty"`    // o próximo kernel não cabe
	OldKernels  int      `json:"old_kernels,omitempty"`   // os que podem sair
	ReadOnly    []string `json:"read_only,omitempty"`     // partições que o sistema passou para só leitura
	NoInodes    []string `json:"no_inodes,omitempty"`     // há espaço, e não cabe mais nenhum arquivo
}

func (l DiagLinux) clip() *DiagLinux {
	lines := func(in []string, n, size int) (out []string) {
		for _, s := range clipList(in, n) {
			out = append(out, diagLine(s, size))
		}
		return out
	}
	l.Packages, l.Problem, l.Busy = diagLine(l.Packages, 20), diagLine(l.Problem, maxDiagText), diagLine(l.Busy, maxDiagName)
	l.Broken, l.Missing = lines(l.Broken, MaxDiagPackages, maxDiagName), lines(l.Missing, MaxDiagPackages, maxDiagText)
	l.ReadOnly, l.NoInodes = lines(l.ReadOnly, MaxDiagDisks, maxDiagName), lines(l.NoInodes, MaxDiagDisks, maxDiagName)
	l.BusyMinutes, l.BootFreeMB, l.BootTotalMB, l.OldKernels = max(l.BusyMinutes, 0), max(l.BootFreeMB, 0), max(l.BootTotalMB, 0), max(l.OldKernels, 0)
	return &l
}

// DiagPrinting: o serviço de impressão e a fila.
type DiagPrinting struct {
	Running       *bool         `json:"running,omitempty"` // o serviço (spooler, cups)
	Jobs          int           `json:"jobs"`              // na fila
	OldestMinutes int           `json:"oldest_minutes,omitempty"`
	Printers      []DiagPrinter `json:"printers,omitempty"`
}

// DiagPrinter: uma impressora da máquina.
type DiagPrinter struct {
	Name    string `json:"name"`
	Default bool   `json:"default,omitempty"`
	Problem string `json:"problem,omitempty"` // vazio: sem problema informado
	Jobs    int    `json:"jobs,omitempty"`
}

// VirtualPrinter: a que um programa cria, e não gasta papel.
func VirtualPrinter(name string) bool {
	n := strings.ToLower(name)
	for _, v := range []string{"print to pdf", "xps document", "onenote", "fax", "pdfcreator", "pdf24", "cutepdf"} {
		if strings.Contains(n, v) {
			return true
		}
	}
	return false
}

// DiagShare: uma pasta de rede da pessoa (a unidade mapeada) ou montada no sistema, e se ela abre. Nada do
// que há dentro.
type DiagShare struct {
	Person  string  `json:"person,omitempty"`  // DOMINIO\usuario; vazio: do computador
	Drive   string  `json:"drive,omitempty"`   // "M:", ou onde está montada
	Path    string  `json:"path"`              // \\servidor\pasta
	Problem string  `json:"problem,omitempty"` // Share*; vazio: abre
	Detail  string  `json:"detail,omitempty"`
	Millis  float64 `json:"ms,omitempty"` // quanto demorou para abrir
}

// Por que uma pasta de rede não abre.
const (
	ShareNoName   = "nome"       // o nome do servidor não é encontrado
	ShareNoServer = "servidor"   // o servidor não responde
	ShareGone     = "nao-existe" // a pasta não existe mais ali
	ShareDenied   = "permissao"
	SharePassword = "senha"         // a senha guardada, ou a da sessão, não serve
	ShareExpired  = "senha-vencida" // a senha da conta venceu, ou precisa ser trocada
	ShareLocked   = "conta"         // a conta está bloqueada ou desativada
	ShareConflict = "outra-conta"   // o Windows já está nesse servidor com outra conta
	ShareClock    = "relogio"       // o relógio está longe do servidor
	ShareNoDomain = "dominio"       // nenhum controlador de domínio respondeu
	ShareSlow     = "prazo"         // não respondeu no prazo
	ShareOther    = "outro"
)

// DiagEvent: um erro do log do sistema, com quantas vezes apareceu.
type DiagEvent struct {
	Log     string    `json:"log,omitempty"` // System, Application, journal
	Source  string    `json:"source"`
	ID      int64     `json:"id,omitempty"`
	Level   string    `json:"level"` // DiagCritical ou DiagError
	Count   int       `json:"count"`
	Last    time.Time `json:"last"`
	Message string    `json:"message,omitempty"`
}

// Níveis dos eventos.
const (
	DiagCritical = "critico"
	DiagError    = "erro"
)

// DiagCrash: uma queda.
type DiagCrash struct {
	Kind    string    `json:"kind"`              // DiagCrash*
	Name    string    `json:"name,omitempty"`    // o programa; o código da tela azul
	Version string    `json:"version,omitempty"` // a do programa; cada versão é uma linha
	Count   int       `json:"count"`
	Last    time.Time `json:"last"`
	Detail  string    `json:"detail,omitempty"`
}

// Tipos de queda.
const (
	DiagCrashSystem = "sistema"     // tela azul, kernel panic
	DiagCrashPower  = "energia"     // a máquina desligou sem encerrar o sistema
	DiagCrashApp    = "programa"    // o programa fechou sozinho
	DiagCrashHang   = "travou"      // o programa parou de responder e foi fechado
	DiagCrashOOM    = "memoria"     // o sistema matou o programa por falta de memória
	DiagCrashDisk   = "disco"       // erro de leitura ou escrita no disco
	DiagCrashFiles  = "arquivos"    // erro no sistema de arquivos
	DiagCrashDriver = "video"       // o driver de vídeo parou e voltou
	DiagCrashHeat   = "temperatura" // desligou ou reduziu a velocidade por calor
)

// DiagBoot: quanto o computador demora para ligar, como o próprio sistema mede. O Windows mede quase
// toda partida, do botão até parar de trabalhar sozinho; o Linux, a última.
type DiagBoot struct {
	Seconds int            `json:"seconds"`           // a última partida medida
	Typical int            `json:"typical"`           // a do meio, entre as medidas (até 10, em 30 dias)
	Desktop int            `json:"desktop,omitempty"` // a do meio, até a área de trabalho aparecer (Windows)
	Samples int            `json:"samples"`
	Last    time.Time      `json:"last"`
	Slow    []DiagBootSlow `json:"slow,omitempty"` // o que mais atrasa, do maior para o menor
}

// DiagBootSlow: algo que o sistema apontou como demorado na partida.
type DiagBootSlow struct {
	Kind    string `json:"kind"` // BootSlow*
	Name    string `json:"name,omitempty"`
	Seconds int    `json:"seconds"` // em média, quando apareceu
	Count   int    `json:"count"`   // em quantas das partidas medidas
}

// O que atrasa uma partida.
const (
	BootSlowApp     = "programa"  // abre junto com o sistema
	BootSlowService = "servico"   // um serviço
	BootSlowDriver  = "driver"    // um driver ou um dispositivo
	BootSlowPolicy  = "politica"  // as políticas de grupo
	BootSlowProfile = "perfil"    // o perfil de quem entra
	BootSlowSystem  = "sistema"   // o próprio sistema
	maxBootSeconds  = 6 * 60 * 60 // mais que isso não é uma partida
)

// Experience é o que atrapalha o dia de quem usa: a demora para ligar e os programas que fecham
// sozinhos (docs/lentidao.md). Vai no check-in, lido a cada 6 horas; o diagnóstico lê o mesmo na hora.
type Experience struct {
	CollectedAt time.Time   `json:"collected_at"`
	Boot        *DiagBoot   `json:"boot,omitempty"`    // nil: o sistema não mede, ou ainda não mediu
	Crashes     []DiagCrash `json:"crashes,omitempty"` // 7 dias
}

// Clip corta os textos e as listas no tamanho que o servidor guarda.
func (e Experience) Clip() Experience {
	d := Diagnosis{Boot: e.Boot, Crashes: e.Crashes}.Clip()
	e.Boot, e.Crashes = d.Boot, d.Crashes
	return e
}

func (b DiagBoot) clip() *DiagBoot {
	secs := func(n int) int { return min(max(n, 0), maxBootSeconds) }
	b.Seconds, b.Typical, b.Desktop, b.Samples = secs(b.Seconds), secs(b.Typical), secs(b.Desktop), min(max(b.Samples, 1), MaxDiagBoots)
	b.Slow = append([]DiagBootSlow(nil), clipList(b.Slow, MaxDiagBootSlow)...)
	for i := range b.Slow {
		s := &b.Slow[i]
		s.Kind, s.Name, s.Seconds, s.Count = diagLine(s.Kind, maxDiagName), diagLine(s.Name, maxDiagName), secs(s.Seconds), min(max(s.Count, 1), b.Samples)
	}
	return &b
}

// DiagProcess: um processo que pesa agora (os maiores em CPU ou memória). Só o nome do
// executável.
type DiagProcess struct {
	Name   string  `json:"name"`
	PID    int64   `json:"pid"`
	CPU    float64 `json:"cpu"` // % da máquina inteira (0 a 100)
	Memory uint64  `json:"memory"`
}

// DiagLoad: a CPU e a memória no momento da coleta, em %.
type DiagLoad struct {
	CPU    float64 `json:"cpu"`
	Memory float64 `json:"memory"`
}

// DiagDisk: a saúde de um disco físico como ele mesmo informa.
type DiagDisk struct {
	Model   string `json:"model"`
	Kind    string `json:"kind,omitempty"` // SSD, HDD, NVMe
	Failing *bool  `json:"failing,omitempty"`
	Status  string `json:"status,omitempty"`
	Wear    *int   `json:"wear,omitempty"` // % de vida gasta (SSD)
	TempC   *int   `json:"temp_c,omitempty"`
}

// DiagBattery: a bateria do notebook. Health: a carga cheia de hoje em % da de fábrica.
type DiagBattery struct {
	Health int `json:"health,omitempty"` // 0: não informada
	Charge int `json:"charge,omitempty"`
	Cycles int `json:"cycles,omitempty"`
}

// Limites do diagnóstico: o agente corta antes de mandar; o servidor corta de novo antes de
// guardar (Clip), e recusa só o que não tem data.
const (
	MaxDiagDNS       = 6
	MaxDiagDrops     = 30
	MaxDiagAccounts  = 6
	MaxDiagCerts     = 30
	MaxDiagServices  = 40
	MaxDiagPrinters  = 30
	MaxDiagEvents    = 40
	MaxDiagCrashes   = 20
	MaxDiagProcesses = 12
	MaxDiagDisks     = 16
	MaxDiagErrors    = 16
	MaxDiagShares    = 20
	MaxDiagBoots     = 10
	MaxDiagBootSlow  = 8
	MaxDiagPackages  = 20
	maxDiagText      = 300
	maxDiagName      = 160
)

// Check: o mínimo para o diagnóstico valer.
func (d Diagnosis) Check() error {
	if d.CollectedAt.IsZero() {
		return errors.New("diagnóstico sem a data da coleta")
	}
	return nil
}

func diagLine(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)), " ")
	return texto.Clip(s, n)
}

func clipList[T any](l []T, n int) []T {
	if len(l) > n {
		return l[:n]
	}
	return l
}

func diagPct(v float64) float64 {
	if v != v || v < 0 {
		return 0
	}
	return min(v, 100)
}

// Clip corta listas e textos nos limites e tira caracteres de controle. Vale dos dois lados: o
// agente antes de mandar, e o servidor antes de guardar (uma máquina adulterada manda o que quiser).
func (d Diagnosis) Clip() Diagnosis {
	if d.Network != nil {
		n := *d.Network
		n.Gateway, n.Proxy = diagLine(n.Gateway, maxDiagName), diagLine(n.Proxy, maxDiagText)
		n.DNS = append([]DiagDNS(nil), clipList(n.DNS, MaxDiagDNS)...)
		for i := range n.DNS {
			n.DNS[i].Addr, n.DNS[i].Error = diagLine(n.DNS[i].Addr, maxDiagName), diagLine(n.DNS[i].Error, maxDiagText)
		}
		if n.WiFi != nil {
			w := *n.WiFi
			w.SSID, w.Signal = diagLine(w.SSID, maxDiagName), min(max(w.Signal, 0), 100)
			n.WiFi = &w
		}
		if n.LinkMbps < 0 || n.LinkMbps > 1_000_000 {
			n.LinkMbps = 0
		}
		if n.Internet != DiagInternetOK && n.Internet != DiagInternetPortal && n.Internet != DiagInternetNone {
			n.Internet = ""
		}
		if n.Drops != nil {
			w := *n.Drops
			w.List = append([]DiagDrop(nil), clipList(w.List, MaxDiagDrops)...)
			for i := range w.List {
				w.List[i].Name, w.List[i].Seconds = diagLine(w.List[i].Name, maxDiagName), max(w.List[i].Seconds, 0)
			}
			w.Count = min(max(w.Count, len(w.List)), 100_000)
			n.Drops = &w
		}
		d.Network = &n
	}
	if d.Server != nil {
		s := *d.Server
		s.Error = diagLine(s.Error, maxDiagText)
		d.Server = &s
	}
	if d.Domain != nil {
		m := *d.Domain
		m.Name, m.Detail = diagLine(m.Name, maxDiagName), diagLine(m.Detail, maxDiagText)
		d.Domain = &m
	}
	d.Accounts = append([]DiagAccount(nil), clipList(d.Accounts, MaxDiagAccounts)...)
	for i := range d.Accounts {
		d.Accounts[i].Account = diagLine(d.Accounts[i].Account, maxDiagName)
	}
	d.Certs = append([]DiagCert(nil), clipList(d.Certs, MaxDiagCerts)...)
	for i := range d.Certs {
		c := &d.Certs[i]
		c.Person, c.Name, c.Issuer = diagLine(c.Person, maxDiagName), diagLine(c.Name, maxDiagName), diagLine(c.Issuer, maxDiagName)
	}
	d.Services = append([]DiagService(nil), clipList(d.Services, MaxDiagServices)...)
	for i := range d.Services {
		s := &d.Services[i]
		s.Name, s.Label, s.State = diagLine(s.Name, maxDiagName), diagLine(s.Label, maxDiagName), diagLine(s.State, maxDiagName)
	}
	if d.Printing != nil {
		p := *d.Printing
		p.Jobs, p.OldestMinutes = max(p.Jobs, 0), max(p.OldestMinutes, 0)
		p.Printers = append([]DiagPrinter(nil), clipList(p.Printers, MaxDiagPrinters)...)
		for i := range p.Printers {
			p.Printers[i].Name, p.Printers[i].Problem = diagLine(p.Printers[i].Name, maxDiagName), diagLine(p.Printers[i].Problem, maxDiagText)
		}
		d.Printing = &p
	}
	d.Events = append([]DiagEvent(nil), clipList(d.Events, MaxDiagEvents)...)
	for i := range d.Events {
		e := &d.Events[i]
		e.Log, e.Source, e.Message = diagLine(e.Log, maxDiagName), diagLine(e.Source, maxDiagName), diagLine(e.Message, maxDiagText)
		e.Count = max(e.Count, 1)
		if e.Level != DiagCritical {
			e.Level = DiagError
		}
	}
	d.Crashes = append([]DiagCrash(nil), clipList(d.Crashes, MaxDiagCrashes)...)
	for i := range d.Crashes {
		c := &d.Crashes[i]
		c.Kind, c.Name, c.Detail, c.Count = diagLine(c.Kind, maxDiagName), diagLine(c.Name, maxDiagName), diagLine(c.Detail, maxDiagText), max(c.Count, 1)
		c.Version = diagLine(c.Version, maxDiagName)
	}
	d.Shares = append([]DiagShare(nil), clipList(d.Shares, MaxDiagShares)...)
	for i := range d.Shares {
		x := &d.Shares[i]
		x.Person, x.Drive, x.Path, x.Problem, x.Detail = diagLine(x.Person, maxDiagName), diagLine(x.Drive, maxDiagName), diagLine(x.Path, maxDiagText), diagLine(x.Problem, maxDiagName), diagLine(x.Detail, maxDiagText)
	}
	if d.Boot != nil {
		d.Boot = d.Boot.clip()
	}
	if d.Linux != nil {
		d.Linux = d.Linux.clip()
	}
	d.Processes = append([]DiagProcess(nil), clipList(d.Processes, MaxDiagProcesses)...)
	for i := range d.Processes {
		d.Processes[i].Name, d.Processes[i].CPU = diagLine(d.Processes[i].Name, maxDiagName), diagPct(d.Processes[i].CPU)
	}
	d.DiskHealth = append([]DiagDisk(nil), clipList(d.DiskHealth, MaxDiagDisks)...)
	for i := range d.DiskHealth {
		h := &d.DiskHealth[i]
		h.Model, h.Kind, h.Status = diagLine(h.Model, maxDiagName), diagLine(h.Kind, maxDiagName), diagLine(h.Status, maxDiagText)
	}
	if d.Load != nil {
		d.Load = &DiagLoad{CPU: diagPct(d.Load.CPU), Memory: diagPct(d.Load.Memory)}
	}
	d.Errors = append([]string(nil), clipList(d.Errors, MaxDiagErrors)...)
	for i := range d.Errors {
		d.Errors[i] = diagLine(d.Errors[i], maxDiagText)
	}
	if len(d.Done) > 2*MaxDiagErrors {
		d.Done = nil
	}
	return d
}

// Fail anota a falha de um bloco.
func (d *Diagnosis) Fail(block string, err error) {
	d.Errors = append(d.Errors, fmt.Sprintf("%s: %v", block, err))
}
