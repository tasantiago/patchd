// Package provision tem as regras do provisionamento de computadores (docs/provisionamento.md): as imagens que a TI usa para formatar, a ficha de
// cada computador que vai ser formatado ou entregue, e os estados por que ela passa.
//
// O patchd não apaga disco nenhum. Ele diz qual imagem vai em qual computador, para onde ele vai, quem autorizou a formatação e até quando, e
// reconhece o computador quando ele volta com o agente.
package provision

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/patrimonio"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os estados da ficha, na ordem em que acontecem.
const (
	Prepared   = "preparada"  // tem imagem e destino; ninguém autorizou formatar
	Authorized = "autorizada" // pode formatar, até o prazo
	Installing = "instalando" // o instalador deu sinal
	Installed  = "instalada"  // o computador voltou, com o agente
	Delivered  = "entregue"
	Canceled   = "cancelada"
)

// States: todos, na ordem.
var States = []string{Prepared, Authorized, Installing, Installed, Delivered, Canceled}

// Open: a ficha ainda não acabou. Um computador só tem uma aberta por vez.
func Open(state string) bool {
	return state == Prepared || state == Authorized || state == Installing || state == Installed
}

// StateLabel: o estado para a tela.
func StateLabel(s string) string {
	switch s {
	case Prepared:
		return "falta autorizar"
	case Authorized:
		return "pode formatar"
	case Installing:
		return "instalando"
	case Installed:
		return "pronto para entregar"
	case Delivered:
		return "entregue"
	case Canceled:
		return "cancelada"
	}
	return s
}

// O sistema da imagem.
const (
	Windows = "windows"
	Linux   = "linux"
)

// O instalador de cada família: é ele que diz qual arquivo de resposta serve.
const (
	KindWindows   = "windows"   // o Setup do Windows (autounattend.xml)
	KindUbuntu    = "ubuntu"    // o Subiquity do Ubuntu (autoinstall)
	KindKickstart = "kickstart" // o Anaconda: Fedora, RHEL, Rocky, Alma, Oracle
	KindDebian    = "debian"    // o debian-installer (preseed)
	KindOther     = "outro"     // Clonezilla, FOG, WDS ou outro: o patchd acompanha, e não gera arquivo
)

// Kinds: as famílias, com o nome para a tela e o sistema (vazio: qualquer um).
var Kinds = []struct{ ID, OS, Label string }{
	{KindWindows, Windows, "Windows (instalador da Microsoft)"},
	{KindUbuntu, Linux, "Ubuntu e derivados com o instalador novo"},
	{KindKickstart, Linux, "Fedora, RHEL, Rocky, Alma ou Oracle"},
	{KindDebian, Linux, "Debian"},
	{KindOther, "", "Outra ferramenta (Clonezilla, FOG, WDS, imagem pronta)"},
}

// KindOS: o sistema que a família instala; vazio quando pode ser qualquer um, ou quando ela não existe.
func KindOS(kind string) string {
	for _, k := range Kinds {
		if k.ID == kind {
			return k.OS
		}
	}
	return ""
}

// KindLabel: a família para a tela.
func KindLabel(kind string) string {
	for _, k := range Kinds {
		if k.ID == kind {
			return k.Label
		}
	}
	return kind
}

// Limites dos textos, em caracteres.
const (
	MaxImageName = 80
	MaxVersion   = 60
	MaxSource    = 300
	MaxNotes     = 1000
	MaxPlace     = 200
	MaxPerson    = 120
	MaxTicket    = 60
	MaxReason    = 500
	MinReason    = 5
)

// Image é uma imagem ou mídia de instalação que a TI usa. O arquivo fica onde sempre esteve (pasta da rede, pen drive, servidor de imagens): o
// patchd guarda o que é, onde está e a impressão dele.
type Image struct {
	ID       int64
	Name     string // "Windows 11 Pro 25H2, padrão"
	OS, Kind string
	Product  string // do catálogo (catalog.go); vazio nas de antes dele
	Version  string // "25H2"
	Edition  string // Windows: o nome da edição dentro da mídia ("Windows 11 Pro")
	Arch     string // "amd64" ou "arm64"
	Source   string // onde está: caminho, endereço ou "pen drive azul, gaveta 2"
	SHA256   string // opcional
	Media    string // o que a mídia diz dela, como a pessoa colou (media.go). Serve para conferir o cadastro, e não faz parte do que se instala
	Notes    string
	Answer   Answer // o que ela responde ao instalador, no pen drive
	Active   bool
	Uses     int // fichas com ela (só na leitura)
	// Proven: computadores entregues com a revisão de agora. Trying: os que estão autorizados ou instalando com ela (só na leitura).
	Proven, Trying int
	Revision       int // a versão de agora: muda quando muda o que se instala
	CreatedAt      time.Time
	CreatedBy      string
	UpdatedAt      time.Time
	UpdatedBy      string
}

// Content é o que se instala com uma imagem: a parte dela que a autorização congela. Mudar as observações, ou tirá-la de uso, não muda o que vai no pen
// drive, e não cria versão.
type Content struct {
	Name    string `json:"nome"`
	OS      string `json:"sistema"`
	Kind    string `json:"instalador"`
	Product string `json:"produto,omitempty"`
	Version string `json:"versao,omitempty"`
	Edition string `json:"edicao,omitempty"`
	Arch    string `json:"arquitetura"`
	Source  string `json:"origem,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Answer  Answer `json:"respostas"`
}

// Content: o que se instala com a imagem.
func (i Image) Content() Content {
	return Content{i.Name, i.OS, i.Kind, i.Product, i.Version, i.Edition, i.Arch, i.Source, i.SHA256, i.Answer}
}

// With devolve a imagem com o conteúdo de uma versão dela.
func (i Image) With(r Revision) Image {
	c := r.Content
	i.Name, i.OS, i.Kind, i.Product, i.Version, i.Edition, i.Arch, i.Source, i.SHA256, i.Answer = c.Name, c.OS, c.Kind, c.Product, c.Version, c.Edition, c.Arch, c.Source, c.SHA256, c.Answer
	i.Revision = r.Number
	return i
}

// Revision é uma versão da imagem. Nunca é alterada: voltar a uma antiga cria outra, igual a ela.
type Revision struct {
	Number  int
	At      time.Time
	By      string
	Content Content
}

// Changes: o que mudou de uma versão para outra, em palavras.
func (c Content) Changes(old Content) (out []string) {
	yes := map[bool]string{true: "sim", false: "não"}
	add := func(label, before, now string) {
		if before != now {
			out = append(out, fmt.Sprintf("%s: %s → %s", label, cmp.Or(before, "nada"), cmp.Or(now, "nada")))
		}
	}
	add("nome", old.Name, c.Name)
	add("instalador", KindLabel(old.Kind), KindLabel(c.Kind))
	if c.Kind == KindOther || old.Kind == KindOther {
		add("sistema", old.OS, c.OS)
	}
	product := func(id string) string {
		p, _ := ProductOf(id)
		return p.Label
	}
	add("sistema da imagem", product(old.Product), product(c.Product))
	add("versão", old.Version, c.Version)
	add("edição", old.Edition, c.Edition)
	add("processador", old.Arch, c.Arch)
	add("onde está", old.Source, c.Source)
	add("SHA-256", clipHash(old.SHA256), clipHash(c.SHA256))
	a, b := old.Answer, c.Answer
	add("idioma", a.Language, b.Language)
	add("teclado", a.Keyboard, b.Keyboard)
	add("conta de administrador", a.Account, b.Account)
	add("chave pública de volume", yes[a.KMS], yes[b.KMS])
	add("imagem da casa", yes[a.Own], yes[b.Own])
	if a.Own && b.Own {
		add("número no .wim", fmt.Sprint(a.Index), fmt.Sprint(b.Index))
	}
	add("espelho dos pacotes", a.Mirror, b.Mirror)
	add("domínio", a.Domain, b.Domain)
	add("unidade organizacional", a.Unit, b.Unit)
	return out
}

// clipHash: o começo da impressão, que é o que alguém compara com os olhos.
func clipHash(s string) string {
	if len(s) > 12 {
		return s[:12] + "…"
	}
	return s
}

// Answer é o que a imagem responde ao instalador, no pen drive (docs/provisionamento.md). Nada aqui é segredo.
type Answer struct {
	Language string `json:"idioma,omitempty"`  // o da mídia
	Keyboard string `json:"teclado,omitempty"` // Windows: "0416:00010416"
	Account  string `json:"conta,omitempty"`   // a conta local de administrador; vazio: o instalador pergunta
	KMS      bool   `json:"kms,omitempty"`     // Windows: a chave pública da edição, para quem ativa por volume
	Domain   string `json:"dominio,omitempty"` // Windows: o domínio em que o computador entra ("exemplo.local"); vazio: quem põe é o técnico
	Own      bool   `json:"propria,omitempty"` // Windows: a imagem é a da casa, um .wim capturado, no lugar do da Microsoft
	Index    int    `json:"indice,omitempty"`  // o número dela dentro do .wim, a partir de 1
	Mirror   string `json:"espelho,omitempty"` // Linux: de onde vêm os pacotes; vazio: os da mídia, ou da distribuição
	Unit     string `json:"ou,omitempty"`      // e em que unidade organizacional ("OU=Computadores,DC=exemplo,DC=local"); vazio: a de sempre
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// text confere um campo de uma linha.
func text(what, s string, least, most int) error {
	n := utf8.RuneCountInString(s)
	switch {
	case n < least && least > 0 && n == 0:
		return fmt.Errorf("preencha %s", what)
	case n < least:
		return fmt.Errorf("%s: no mínimo %d caracteres", what, least)
	case n > most:
		return fmt.Errorf("%s: no máximo %d caracteres", what, most)
	}
	return nil
}

// Line limpa um campo de uma linha: sem controles, espaços repetidos viram um.
func Line(s string) string {
	return strings.Join(strings.FieldsFunc(texto.Clean(s), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

// Normalize limpa os campos da imagem.
func (i *Image) Normalize() {
	for _, p := range []*string{&i.Name, &i.Version, &i.Edition, &i.Source} {
		*p = Line(*p)
	}
	i.SHA256 = strings.ToLower(strings.Join(strings.Fields(i.SHA256), ""))
	i.Notes, i.Media = protocol.CleanText(i.Notes), strings.TrimSpace(protocol.CleanText(i.Media))
	if i.Arch == "" {
		i.Arch = "amd64"
	}
	i.fromMedia()
	if i.Product == "" {
		i.Product = guessProduct(i.Kind, i.Name, i.Edition)
	}
}

// Validate confere a imagem, já normalizada. A mensagem vai para a tela.
func (i Image) Validate() error {
	if err := errors.Join(text("o nome da imagem", i.Name, 3, MaxImageName), text("a versão", i.Version, 0, MaxVersion), text("a edição", i.Edition, 0, MaxVersion),
		text("onde está o arquivo", i.Source, 0, MaxSource), text("as observações", i.Notes, 0, MaxNotes), text("o que a mídia diz", i.Media, 0, MaxMedia)); err != nil {
		return err
	}
	switch {
	case i.OS != Windows && i.OS != Linux:
		return errors.New("escolha o sistema: Windows ou Linux")
	case i.Arch != "amd64" && i.Arch != "arm64":
		return errors.New("escolha a arquitetura da lista")
	case i.Answer.Own && (i.Kind != KindWindows || i.Answer.Index < 1 || i.Answer.Index > 99):
		return errors.New("o número da imagem dentro do .wim vai de 1 a 99")
	case i.SHA256 != "" && !sha256Hex.MatchString(i.SHA256):
		return errors.New("o SHA-256 tem 64 letras e números, de 0 a 9 e de a a f")
	}
	for _, k := range Kinds {
		if k.ID == i.Kind {
			if k.OS != "" && k.OS != i.OS {
				return fmt.Errorf("o instalador %q não é do sistema escolhido", k.Label)
			}
			return cmp.Or(i.checkProduct(), i.checkMedia())
		}
	}
	return errors.New("escolha o instalador da lista")
}

// Order é a ficha de um computador a formatar.
type Order struct {
	ID    int64
	State string
	// Quem é o computador: o tombo, a série ou os dois. MachineID é o registro dele de antes, se já tinha o agente.
	Tombo, Serial, MachineID string
	ImageID                  int64
	ImageName                string // o nome na hora em que a ficha foi feita
	ImageOS                  string // da imagem, na leitura
	ImageKind                string // idem
	ImageRevision            int    // a versão da imagem que foi autorizada; zero: ninguém autorizou, ou foi antes de existirem versões
	ImageLatest              int    // e a de agora, na leitura
	// O que ele vai ser: o nome na rede e para onde vai.
	Hostname, Building, Room, Unit, Person string
	Ticket, Reason                         string
	CreatedAt                              time.Time
	CreatedBy                              string
	UpdatedAt                              time.Time
	Previous                               string // o que ele era quando a ficha foi feita
	// A volta: o registro novo do computador, e quando ele chegou.
	NewMachineID string
	InstalledAt  *time.Time
	// A autorização para formatar, com o prazo.
	AuthorizedAt        *time.Time
	AuthorizedBy        string
	ExpiresAt           *time.Time
	ClosedAt            *time.Time  // entregue ou cancelada
	Delivery            *Delivery   // o relatório da entrega
	Channel             ChannelPost // a mensagem dela no canal do Telegram
	Stage               string      // o último sinal que o pen drive deu, e quando
	StageAt             *time.Time
	WipeAt              *time.Time // quando o pen drive gastou a permissão de apagar sem perguntar, e em que partida do computador
	WipeBoot            string
	Disks               []Disk  // os que o parque conhecia no computador, quando a formatação foi autorizada
	DiskID              string  // o que o pen drive pode apagar sem perguntar: o da primeira vez, ou o que alguém liberou. Vazio: ainda nenhum
	DiskSeen            *Disk   // o que ele encontrou
	Steps               []Tick  // os passos do roteiro da casa já feitos
	ReplacesID          string  // a troca: o registro do computador que este substitui
	Replaces            string  // e o que ele era quando a ficha foi feita
	Standards           []int64 // os grupos da Padronização em que ele entra quando volta
	ClosedBy, CloseNote string
}

// ChannelPost é a mensagem da ficha no canal: onde está, o estado que mostra e a mudança que ela já conta.
type ChannelPost struct {
	Chat, Msg int64
	State     string
	At        *time.Time
}

// Event é uma linha da história da ficha.
type Event struct {
	ID, OrderID      int64
	At               time.Time
	Kind, Detail, By string
}

// Os acontecimentos.
const (
	EventCreated    = "criada"
	EventChanged    = "alterada"
	EventCanceled   = "cancelada"
	EventAuthorized = "autorizada"
	EventRevoked    = "desautorizada"
	EventArrived    = "instalada"
	EventDelivered  = "entregue"
	EventSteps      = "roteiro"
	EventImage      = "imagem"   // a imagem da ficha mudou antes de alguém autorizar
	EventReleased   = "liberada" // apagar sem perguntar, mais uma vez
)

// Os sinais que o pen drive da ficha dá durante a instalação. Guardados com o prefixo EventStage.
const (
	StageStarted = "comecou"          // é o computador certo, e o disco vai ser usado
	StageCopied  = "copiado"          // o sistema está no disco; falta a primeira partida
	StageWrong   = "outro-computador" // a série não é a da ficha: parou sem tocar no disco
	StageHalted  = "parou"            // não dava para apagar sem perguntar: parou sem tocar no disco
	// O servidor guarda este no lugar do "comecou" quando o pen drive de apagar sem perguntar já apagou este computador uma vez.
	StageAgain = "repetida"
	// Idem, quando o disco não é o que se conhecia no computador, ou não é o que este pen drive já tinha apagado.
	StageDisk = "outro-disco"
	// Idem, quando a formatação já não estava autorizada.
	StageDenied = "sem-autorizacao"
	// O instalador parou com erro. O disco pode estar pela metade.
	StageFailed = "falhou"

	EventStage = "etapa:"
)

// StagePath é onde o pen drive dá o sinal. O servidor responde StageMay ou StageMayNot.
const (
	StagePath   = "/api/v1/provision/stage"
	StageMay    = "pode"
	StageMayNot = "nao"
	// StageMayOnce: o pen drive já apagou uma vez. Só para os que disseram que apagam sem perguntar: os de antes não conhecem esta resposta.
	StageMayOnce = "repetida"
	// StageMayDisk: o disco é outro.
	StageMayDisk = "disco"
)

// Signal é o que o pen drive conta.
type Signal struct {
	Stage, Detail string
	Wipe          bool   // ele vai apagar o disco sem perguntar a ninguém
	Boot          string // a partida do computador: o mesmo pedido, repetido por falta de resposta, vem com a mesma
	Disk          Disk   // o que ele vai apagar sem perguntar
}

// Held: o pen drive está parado, com o disco como estava, à espera de alguém liberar.
func Held(stage string) bool { return stage == StageAgain || stage == StageDisk }

// Troubled: o pen drive parou, e alguém precisa ver.
func Troubled(stage string) bool {
	return Held(stage) || stage == StageWrong || stage == StageHalted || stage == StageFailed || stage == StageDenied
}

// Touched: pela história, o disco pode ter sido tocado. Falso: nenhum sinal chegou de que a instalação tenha começado.
func Touched(events []Event) bool {
	return slices.ContainsFunc(events, func(e Event) bool {
		return e.Kind == EventStage+StageStarted || e.Kind == EventStage+StageCopied || e.Kind == EventStage+StageFailed || e.Kind == EventArrived
	})
}

// signalAgain: o mesmo sinal só conta de novo depois deste tempo: a instalação refeita aparece, e a repetição, não.
const signalAgain = 10 * time.Minute

// Take aplica à ficha um sinal do pen drive dela. alive: o token dele ainda vale. answer: o que se responde. stage: o que vai para a história (vazio: nada).
//
// Apagar sem perguntar vale uma vez: a permissão é gasta antes de o disco ser tocado. Se a energia cai no meio, ou se o pen drive fica esquecido no computador, a
// partida seguinte é outra, e ele não apaga de novo sem alguém liberar. E vale para um disco: o que o parque conhecia no computador ou, depois da primeira vez, o mesmo.
func (o *Order) Take(s Signal, alive bool, at time.Time) (answer, stage string) {
	if !alive {
		return StageMayNot, ""
	}
	if answer = StageMayNot; o.MayFormat(at) {
		answer = StageMay
	}
	stage = s.Stage
	if answer == StageMay && s.Wipe && stage == StageStarted {
		switch {
		case o.WipeAt != nil && (s.Boot == "" || s.Boot != o.WipeBoot):
			answer, stage = StageMayOnce, StageAgain
		case !s.Disk.Empty && o.DiskID != "" && s.Disk.key() != o.DiskID, o.DiskID == "" && !Expected(s.Disk, o.Disks):
			answer, stage = StageMayDisk, StageDisk
			o.DiskSeen = &s.Disk
		case o.WipeAt == nil:
			o.WipeAt, o.WipeBoot, o.DiskID, o.DiskSeen = &at, s.Boot, s.Disk.key(), &s.Disk
		}
	}
	if answer == StageMayNot && stage == StageStarted {
		stage = StageDenied
	}
	if o.ClosedAt != nil || o.Stage == stage && o.StageAt != nil && (Held(stage) || at.Sub(*o.StageAt) < signalAgain) {
		return answer, ""
	}
	if o.State == Authorized && o.MayFormat(at) && (stage == StageStarted || stage == StageCopied || stage == StageFailed) {
		o.State = Installing
	}
	o.Stage, o.StageAt, o.UpdatedAt = stage, &at, at
	return answer, stage
}

// Stages: os sinais que valem.
var Stages = []string{StageStarted, StageCopied, StageWrong, StageHalted, StageFailed}

// Release dá ao pen drive mais uma permissão de apagar sem perguntar. Se ele parou por causa do disco, é aquele que fica liberado. false: não há o que liberar.
func (o *Order) Release(at time.Time) bool {
	if !o.MayFormat(at) || o.WipeAt == nil && o.Stage != StageDisk {
		return false
	}
	if o.Stage == StageDisk && o.DiskSeen != nil {
		o.DiskID = o.DiskSeen.key()
	}
	o.WipeAt, o.WipeBoot, o.Stage, o.StageAt, o.UpdatedAt = nil, "", "", nil, at
	return true
}

// NewStick: outro pen drive é outra permissão para apagar. Quem o baixou confirmou de novo de que computador é.
func (o *Order) NewStick() {
	if o.WipeAt, o.WipeBoot, o.DiskID, o.DiskSeen = nil, "", "", nil; Held(o.Stage) || o.Stage == StageFailed || o.Stage == StageDenied {
		o.Stage, o.StageAt = "", nil
	}
}

// StageLabel: o sinal para a tela.
func StageLabel(stage string) string {
	switch stage {
	case StageStarted:
		return "A instalação começou"
	case StageCopied:
		return "O sistema está no disco"
	case StageWrong:
		return "O pen drive foi ligado em outro computador"
	case StageHalted:
		return "O pen drive parou antes de tocar no disco"
	case StageFailed:
		return "O instalador parou com erro"
	case StageAgain:
		return "O pen drive ia apagar o computador outra vez, e parou"
	case StageDisk:
		return "O disco não é o que se esperava, e o pen drive parou"
	case StageDenied:
		return "O pen drive foi ligado sem autorização valendo, e parou"
	}
	return stage
}

// MayFormat: a autorização ainda vale para o pen drive que pergunta. Depois da volta, dentro do prazo, refazer a instalação não pede outra ficha.
func (o Order) MayFormat(now time.Time) bool {
	return (o.State == Authorized || o.State == Installing || o.State == Installed) && o.ExpiresAt != nil && now.Before(*o.ExpiresAt)
}

// EventLabel: o acontecimento para a tela.
func EventLabel(kind string) string {
	switch kind {
	case EventCreated:
		return "Ficha aberta"
	case EventAuthorized:
		return "Formatação autorizada"
	case EventRevoked:
		return "Autorização desfeita"
	case EventArrived:
		return "O computador voltou"
	case EventDelivered:
		return "Entregue"
	case EventSteps:
		return "Roteiro da casa"
	case EventImage:
		return "A imagem mudou"
	case EventReleased:
		return "Liberado para apagar outra vez"
	}
	if s, ok := strings.CutPrefix(kind, EventStage); ok {
		return StageLabel(s)
	}
	return "Ficha " + kind
}

// Terms: por quantos dias a autorização pode valer. O primeiro é o de fábrica.
var Terms = []int{3, 1, 7, 15}

// Expired: a autorização venceu sem o computador dar sinal; formatar pede outra.
func (o Order) Expired(now time.Time) bool {
	return o.State == Authorized && o.ExpiresAt != nil && !now.Before(*o.ExpiresAt)
}

// Editable: ninguém está contando com o que a ficha diz, e ela pode mudar.
func (o Order) Editable(now time.Time) bool { return o.State == Prepared || o.Expired(now) }

// windowsName: até 15 caracteres, letras, números e hífen, sem hífen nas pontas (o limite do NetBIOS).
var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?$`)

// CheckHostname confere o nome do computador para o sistema da imagem.
func CheckHostname(name, os string) error {
	limit := 63
	if os == Windows {
		limit = 15
	}
	switch {
	case name == "":
		return errors.New("preencha o nome do computador")
	case len(name) > limit:
		return fmt.Errorf("o nome do computador tem no máximo %d caracteres no %s", limit, map[string]string{Windows: "Windows", Linux: "Linux"}[os])
	case !hostName.MatchString(name):
		return errors.New("o nome do computador só tem letras sem acento, números e hífen, sem hífen nas pontas")
	case strings.Trim(name, "0123456789") == "":
		return errors.New("o nome do computador não pode ser só de números")
	}
	return nil
}

// Normalize limpa a ficha: o tombo sem zeros à esquerda e a série como o agente a compara.
func (o *Order) Normalize() {
	for _, p := range []*string{&o.Hostname, &o.Building, &o.Room, &o.Unit, &o.Person, &o.Ticket} {
		*p = Line(*p)
	}
	o.Reason = protocol.CleanText(o.Reason)
	if t := patrimonio.Normalize(o.Tombo); t != "" {
		o.Tombo = t
	}
	if s, ok := identity.NormalizeSerial(o.Serial); ok {
		o.Serial = s
	} else {
		o.Serial = Line(o.Serial)
	}
}

// Validate confere a ficha, já normalizada, para uma imagem do sistema os.
func (o Order) Validate(os string) error {
	if o.Tombo == "" && o.Serial == "" {
		return errors.New("diga o tombo ou o número de série do computador")
	}
	if o.Tombo != "" && patrimonio.Normalize(o.Tombo) == "" {
		return errors.New("o tombo só tem números")
	}
	if o.Serial != "" {
		if _, ok := identity.NormalizeSerial(o.Serial); !ok {
			return errors.New("o número de série não serve para reconhecer o computador: é um texto de fábrica, igual em muitos. Use o tombo")
		}
	}
	if err := CheckHostname(o.Hostname, os); err != nil {
		return err
	}
	// Sem a série, o computador só é reconhecido na volta pelo tombo no nome.
	if o.Serial == "" {
		found := false
		for _, t := range patrimonio.Tombos(o.Hostname) {
			found = found || t == o.Tombo
		}
		if !found {
			return errors.New("sem o número de série, o nome do computador precisa ter o tombo: é por ele que o patchd o reconhece quando ele voltar")
		}
	}
	return errors.Join(o.CheckPlace(), text("o chamado", o.Ticket, 0, MaxTicket), text("o motivo", o.Reason, 0, MaxReason))
}

// CheckPlace confere para onde o computador vai.
func (o Order) CheckPlace() error {
	return errors.Join(text("o prédio", o.Building, 0, MaxPlace), text("a sala", o.Room, 0, MaxPlace), text("o setor", o.Unit, 0, MaxPlace),
		text("quem vai usar", o.Person, 0, MaxPerson))
}

// Recognizes diz se o computador que se registrou é o desta ficha. A série decide, quando os dois lados a têm; sem ela, vale o tombo no nome, e por
// último o nome escolhido na ficha. É o que o computador declara: serve para acompanhar, e não dá acesso a nada.
func (o Order) Recognizes(serial, hostname string) bool {
	if s, ok := identity.NormalizeSerial(serial); ok && o.Serial != "" {
		return s == o.Serial
	}
	name, _, _ := strings.Cut(strings.TrimSpace(hostname), ".")
	if o.Tombo != "" && slices.Contains(patrimonio.Tombos(name), o.Tombo) {
		return true
	}
	return o.Hostname != "" && strings.EqualFold(name, o.Hostname)
}

// Label: como a ficha chama o computador.
func (o Order) Label() string {
	if o.Hostname != "" {
		return o.Hostname
	}
	if o.Tombo != "" {
		return "tombo " + o.Tombo
	}
	return "série " + o.Serial
}
