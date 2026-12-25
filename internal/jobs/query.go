package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/bioslegacy"
	"github.com/tasantiago/patchd/internal/protocol"
)

// TypeQuery (perguntas ao parque): o agente responde a uma pergunta de um catálogo fechado de
// sensores, só de leitura. Nada de código livre: o job leva o sensor e o argumento, conferidos
// aqui dos dois lados; o agente lê e devolve a resposta curta (QueryAnswer) no detalhe do
// resultado. Com o canal em tempo real, a resposta volta em segundos.
const TypeQuery = "pergunta"

// Sensores do catálogo.
const (
	SensorFile     = "arquivo"  // existe? versão (Windows), tamanho, data, SHA-256
	SensorProcess  = "processo" // rodando? quantos, em que sessões
	SensorService  = "servico"  // estado e início (Windows; systemd no Linux)
	SensorRegistry = "registro" // valor de uma chave do HKLM (Windows)
	SensorProgram  = "programa" // instalado? versões (a lista de software do inventário)
	// Em cada usuário da máquina (resposta em lista, QueryAnswer.Items); só para agentes com
	// protocol.CapabilityUserQueries.
	SensorExtensions = "extensoes"       // extensões dos navegadores, em todos os perfis
	SensorUserFile   = "arquivo-usuario" // um arquivo (ou pasta) dentro da pasta de cada usuário
	// As pastas compartilhadas da máquina (Windows, Linux e Mac), sem as administrativas; resposta em lista,
	// só para agentes com protocol.CapabilityShareQueries.
	SensorShares = "compartilhamentos"
	// O que inicia sozinho com o computador ou com a conta; resposta em lista, só para agentes com
	// protocol.CapabilityAutostartQueries.
	SensorAutostart = "inicializacao"
	// Os certificados digitais, do computador e de quem está com a sessão aberta (Windows); resposta em
	// lista, só para agentes com protocol.CapabilityCertQueries.
	SensorCerts = "certificados"
	// O que só existe neste computador (docs/antes-de-formatar.md); resposta em lista, de um computador por vez, só para agentes com
	// protocol.CapabilityOnlyHereQueries. Não entra no catálogo da tela das perguntas (Sensors): tem página própria.
	SensorOnlyHere = "so-aqui"
)

// As respostas à pergunta do que só existe no computador, e o tipo de cada item (AnswerItem.Key). Version é o tamanho em bytes, e Source,
// quantos arquivos.
const (
	HereSome = "há o que guardar"
	HereNone = "nada só aqui"

	HereFolder = "pasta"       // uma pasta da conta
	HereMail   = "correio"     // um .pst
	HereBase   = "banco"       // um banco do Access ou do Firebird
	HereRoot   = "fora"        // uma pasta fora das contas
	HereCert   = "certificado" // da pessoa
	HereRemote = "rede"        // a pasta da conta mora na rede: não se perde
)

// As respostas da máquina à pergunta dos certificados, da pior para a melhor.
const (
	CertsExpired = "com certificado vencido"
	CertsSoon    = "com certificado vencendo"
	CertsFine    = "nada vencendo"
	CertsNone    = "nenhum certificado"
)

// AutostartAttention: a resposta da máquina com algo que vale olhar (a tela a destaca).
const AutostartAttention = "com item que merece atenção"

// Sensors: o catálogo, na ordem da tela.
var Sensors = []string{SensorFile, SensorProcess, SensorService, SensorRegistry, SensorProgram, SensorShares, SensorAutostart, SensorCerts, SensorExtensions, SensorUserFile}

// ListSensor: a pergunta responde em lista (itens): as de cada usuário, as pastas compartilhadas, o
// que inicia sozinho e os certificados.
func ListSensor(sensor string) bool {
	return UserSensor(sensor) || sensor == SensorShares || sensor == SensorAutostart || sensor == SensorCerts || sensor == SensorOnlyHere
}

// UserSensor: a pergunta olha a pasta de cada usuário da máquina.
func UserSensor(sensor string) bool {
	return sensor == SensorExtensions || sensor == SensorUserFile
}

// SensorCapability: a capacidade que o agente anuncia para responder ao sensor ("": todos os
// agentes com perguntas respondem). O agente anterior recusaria o sensor novo.
func SensorCapability(sensor string) string {
	switch {
	case UserSensor(sensor):
		return protocol.CapabilityUserQueries
	case sensor == SensorShares:
		return protocol.CapabilityShareQueries
	case sensor == SensorAutostart:
		return protocol.CapabilityAutostartQueries
	case sensor == SensorCerts:
		return protocol.CapabilityCertQueries
	case sensor == SensorOnlyHere:
		return protocol.CapabilityOnlyHereQueries
	}
	return ""
}

// QueryParams: a pergunta.
type QueryParams struct {
	Sensor string `json:"sensor"`
	Arg    string `json:"arg"`            // o caminho, o processo, o serviço, a chave, o programa
	Name   string `json:"name,omitempty"` // registro: o nome do valor (vazio: o padrão)
}

// QueryAnswer: a resposta, no detalhe do resultado (JSON). Value agrupa as máquinas na tela
// ("2.1.3", "não existe", "rodando"); Extra é o detalhe da máquina. Items (só das perguntas
// em lista) vai à parte, no JobResult.Items: não cabe no detalhe do job.
type QueryAnswer struct {
	Value string                `json:"value"`
	Extra string                `json:"extra,omitempty"`
	Items []protocol.AnswerItem `json:"-"`
}

// Limites da resposta (o detalhe do job tem 2000 caracteres).
const (
	MaxAnswerValue = 200
	MaxAnswerExtra = 1200
)

var (
	queryProcess = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._+-]{0,63}$`)
	queryService = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._@-]{0,79}$`)
	// Caminho: absoluto no Windows (C:\...) ou no Unix (/...), ou começando por uma pasta
	// conhecida do Windows. Nada de UNC (\\servidor: o SYSTEM se autenticaria na rede), nem
	// curingas, nem "..".
	queryFileWin  = regexp.MustCompile(`^[A-Za-z]:\\`)
	queryFileVars = []string{`%ProgramFiles%\`, `%ProgramFiles(x86)%\`, `%ProgramData%\`, `%SystemRoot%\`, `%SystemDrive%\`}
	// Arquivo na pasta de cada usuário: sempre relativo ao perfil ("~/" vale em todo sistema).
	UserFileVars = []string{`~/`, `~\`, `%USERPROFILE%\`, `%APPDATA%\`, `%LOCALAPPDATA%\`}
	// Registro: só o HKLM, e fora do SAM e do SECURITY (o agente é SYSTEM e leria segredos).
	queryRegPrefix = regexp.MustCompile(`(?i)^(HKLM|HKEY_LOCAL_MACHINE)\\`)
	queryRegDenied = regexp.MustCompile(`(?i)^(HKLM|HKEY_LOCAL_MACHINE)\\(SAM|SECURITY)(\\|$)`)
)

// RegistryPath tira o "HKLM\" do começo: o caminho dentro do HKEY_LOCAL_MACHINE.
func RegistryPath(arg string) string {
	return queryRegPrefix.ReplaceAllString(arg, "")
}

// SecretName: o nome do valor parece de senha ou chave; o agente não devolve o conteúdo.
func SecretName(name string) bool {
	n := strings.ToLower(name)
	for _, w := range []string{"password", "passwd", "senha", "secret", "token", "credential", "privatekey", "private_key", "apikey", "api_key"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

func printable(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

// ParseQueryParams lê e confere a pergunta.
func ParseQueryParams(raw json.RawMessage) (QueryParams, error) {
	var p QueryParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros da pergunta ilegíveis: %w", err)
	}
	return p, p.Validate()
}

// Validate confere a pergunta.
func (p QueryParams) Validate() error {
	arg := p.Arg
	if arg == "" && (p.Sensor == SensorExtensions || p.Sensor == SensorShares || p.Sensor == SensorAutostart || p.Sensor == SensorCerts || p.Sensor == SensorOnlyHere) {
		arg = "*" // sem filtro: todas as extensões, todos os compartilhamentos
	}
	if arg == "" || strings.TrimSpace(arg) != arg || !printable(arg) || !printable(p.Name) {
		return errors.New("o argumento da pergunta é obrigatório, sem espaços nas pontas nem caracteres de controle")
	}
	if p.Name != "" && p.Sensor != SensorRegistry {
		return errors.New("só a pergunta de registro leva o nome do valor")
	}
	switch p.Sensor {
	case SensorFile:
		ok := len(arg) <= 260 && (queryFileWin.MatchString(arg) || strings.HasPrefix(arg, "/"))
		for _, v := range queryFileVars {
			ok = ok || len(arg) <= 260 && strings.HasPrefix(strings.ToLower(arg), strings.ToLower(v))
		}
		switch {
		case !ok:
			return errors.New(`o caminho do arquivo é absoluto (C:\..., /..., ou %ProgramFiles%\..., %SystemRoot%\...), até 260 caracteres`)
		case strings.HasPrefix(arg, `\\`) || strings.HasPrefix(arg, "//"):
			return errors.New("caminho de rede (UNC) não: o agente não sai da máquina")
		case strings.ContainsAny(arg, "*?\"<>|"):
			return errors.New("o caminho não leva curingas nem aspas")
		case strings.Contains(strings.ReplaceAll(arg, `\`, "/"), "/../") || strings.HasSuffix(arg, ".."):
			return errors.New(`o caminho não leva ".."`)
		}
	case SensorProcess:
		if !queryProcess.MatchString(arg) {
			return errors.New("o processo é o nome do executável (firefox.exe, sshd), até 64 caracteres")
		}
	case SensorService:
		if !queryService.MatchString(arg) {
			return errors.New("o serviço é o nome curto (Spooler, ssh), até 80 caracteres")
		}
	case SensorRegistry:
		switch {
		case len(arg) > 255 || !queryRegPrefix.MatchString(arg):
			return errors.New(`a chave começa por HKLM\ (só o HKEY_LOCAL_MACHINE), até 255 caracteres`)
		case queryRegDenied.MatchString(arg):
			return errors.New(`HKLM\SAM e HKLM\SECURITY não: guardam as senhas do Windows`)
		case bioslegacy.InPath(arg):
			return errors.New("essa chave guarda a senha da BIOS que o .bat deixou legível; o patchd não a lê pelo painel")
		case strings.Contains(arg, `\\`) || strings.HasSuffix(arg, `\`):
			return errors.New("a chave não termina em barra nem tem barras repetidas")
		case utf8.RuneCountInString(p.Name) > 128: // em caracteres, como o formulário e a mensagem
			return errors.New("o nome do valor tem até 128 caracteres")
		}
	case SensorProgram:
		if len(arg) < 2 || len(arg) > 100 {
			return errors.New("o programa é um pedaço do nome como aparece em Software (2 a 100 caracteres)")
		}
	case SensorShares:
		if len(p.Arg) > 100 {
			return errors.New("o filtro dos compartilhamentos é um pedaço do nome ou do caminho (até 100 caracteres); vazio: todos")
		}
	case SensorAutostart:
		if len(p.Arg) > 100 {
			return errors.New("o filtro é um pedaço do nome ou do caminho (até 100 caracteres); vazio: tudo")
		}
	case SensorCerts:
		if len(p.Arg) > 100 {
			return errors.New("o filtro é um pedaço do nome ou de quem emitiu (até 100 caracteres); vazio: todos")
		}
	case SensorOnlyHere:
		if p.Arg != "" {
			return errors.New("a pergunta do que só existe no computador não leva filtro")
		}
	case SensorExtensions:
		if len(p.Arg) > 100 {
			return errors.New("o filtro das extensões é um pedaço do nome ou o ID (até 100 caracteres); vazio: todas")
		}
	case SensorUserFile:
		rel, ok := UserFileRel(arg)
		switch {
		case !ok || rel == "" || len(arg) > 260 || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`):
			return errors.New(`o caminho começa na pasta do usuário: ~/..., %USERPROFILE%\..., %APPDATA%\... ou %LOCALAPPDATA%\... (até 260 caracteres)`)
		case strings.ContainsAny(arg, "*?\"<>|") || strings.Contains(rel, ":") || strings.Contains(rel, "%"):
			return errors.New("o caminho não leva curingas, aspas, dois-pontos nem outra variável")
		case slices.Contains(strings.Split(strings.ReplaceAll(rel, `\`, "/"), "/"), "..") || strings.Contains(strings.ReplaceAll(rel, `\`, "/"), "//"):
			return errors.New(`o caminho não leva ".." nem barras repetidas`)
		}
	default:
		return fmt.Errorf("sensor desconhecido %q", p.Sensor)
	}
	return nil
}

// UserFileRel separa o caminho de SensorUserFile: o que vem depois da pasta do usuário, e se
// o começo é um dos aceitos (UserFileVars).
func UserFileRel(arg string) (rel string, ok bool) {
	for _, v := range UserFileVars {
		if len(arg) >= len(v) && strings.EqualFold(arg[:len(v)], v) {
			return arg[len(v):], true
		}
	}
	return "", false
}

// Clip encurta a resposta aos limites.
func (a QueryAnswer) Clip() QueryAnswer {
	items, cut := protocol.ClipAnswerItems(a.Items)
	if len(a.Items) == 0 {
		items = nil
	}
	extra := a.Extra
	if cut {
		extra = strings.TrimPrefix(extra+"; lista cortada em "+fmt.Sprint(protocol.MaxAnswerItems)+" itens", "; ")
	}
	return QueryAnswer{Value: clipRunes(a.Value, MaxAnswerValue), Extra: clipRunes(extra, MaxAnswerExtra), Items: items}
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ParseAnswer lê a resposta do detalhe do resultado; um detalhe que não é resposta (o erro do
// agente) vira o valor, encurtado.
func ParseAnswer(detail string) QueryAnswer {
	var a QueryAnswer
	if err := json.Unmarshal([]byte(detail), &a); err != nil || a.Value == "" {
		return QueryAnswer{Value: clipRunes(detail, MaxAnswerValue)}
	}
	return a.Clip()
}
