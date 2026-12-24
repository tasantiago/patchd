// Package cups põe uma impressora de rede no Linux (docs/impressoras.md): o agente cria a fila, porque isso pede administrador, e a pessoa escolhe a
// padrão dela. A impressora é das que se entendem sem driver (IPP Everywhere e AirPrint, quase todas as de rede desde 2012): é ela quem diz o que
// sabe fazer.
package cups

import (
	"cmp"
	"context"
	"errors"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Por que não deu, nas palavras de quem usa.
var (
	ErrNoCUPS   = errors.New("este computador não tem o serviço de impressão (o pacote cups)")
	ErrStopped  = errors.New("o serviço de impressão deste computador está parado")
	ErrNoAnswer = errors.New("a impressora não respondeu: ela pode estar desligada, ou não ser alcançada desta rede")
	ErrDriver   = errors.New("esta impressora precisa de um driver, e não se instala sozinha")
	errNotAdded = errors.New("esta impressora ainda não foi adicionada")
)

// CUPS fala com o serviço de impressão pelos comandos dele.
type CUPS struct {
	Run    platform.Runner
	Exists func(path string) bool                          // nil: o disco
	Answer func(ctx context.Context, address string) error // a impressora atende neste endereço (host:porta)? nil: pergunta de verdade
}

// Queue é uma fila do computador: o nome e o endereço da impressora.
type Queue struct{ Name, URI string }

func (c *CUPS) exists(path string) bool {
	if c.Exists != nil {
		return c.Exists(path)
	}
	_, err := os.Stat(path)
	return err == nil
}

func (c *CUPS) tool(name string) (string, error) {
	for _, dir := range []string{"/usr/bin/", "/usr/sbin/"} {
		if c.exists(dir + name) {
			return dir + name, nil
		}
	}
	return "", ErrNoCUPS
}

var (
	deviceLine  = regexp.MustCompile(`(?m)^device for ([^:\s]+): (\S+)$`)
	defaultLine = regexp.MustCompile(`(?m)^system default destination: (\S+)$`)
)

// Queues lê as filas e a padrão de quem pergunta.
func (c *CUPS) Queues(ctx context.Context) (list []Queue, standard string, err error) {
	lpstat, err := c.tool("lpstat")
	if err != nil {
		return nil, "", err
	}
	out, err := c.Run.Run(ctx, lpstat, "-v", "-d") // sem fila nenhuma, sai com erro
	for _, m := range deviceLine.FindAllStringSubmatch(string(out), -1) {
		list = append(list, Queue{m[1], m[2]})
	}
	if m := defaultLine.FindStringSubmatch(string(out)); m != nil {
		standard = m[1]
	}
	if err != nil && strings.Contains(err.Error(), "not running") {
		return nil, "", ErrStopped
	}
	return list, standard, nil
}

// queueOf: o nome da fila que já leva a este endereço; "" se não há.
func queueOf(list []Queue, uri string) string {
	if i := slices.IndexFunc(list, func(q Queue) bool { return strings.EqualFold(q.URI, uri) }); i >= 0 {
		return list[i].Name
	}
	return ""
}

// Add cria a fila de uma impressora, e a deixa pronta para todos do computador. Se já há uma para o mesmo endereço, vale ela.
func (c *CUPS) Add(ctx context.Context, p protocol.SelfServicePrinter) (queue string, err error) {
	if !protocol.ValidPrinterURI(p.Path) {
		return "", errors.New("o endereço da impressora não é válido")
	}
	lpadmin, err := c.tool("lpadmin")
	if err != nil {
		return "", err
	}
	list, _, err := c.Queues(ctx)
	if err != nil {
		return "", err
	}
	uri := protocol.PrinterPath(p.Path)
	if q := queueOf(list, uri); q != "" {
		return q, nil
	}
	answer := c.Answer
	if answer == nil {
		answer = dial
	}
	if err := answer(ctx, address(uri)); err != nil {
		return "", ErrNoAnswer
	}
	queue = freeName(p.Name, list)
	_, err = c.Run.Run(ctx, lpadmin, "-p", queue, "-E", "-v", uri, "-m", "everywhere", "-D", oneLine(p.Name), "-L", oneLine(p.Place), "-o", "printer-is-shared=false")
	if err == nil && c.exists(describedIn(queue)) {
		return queue, nil
	}
	// O CUPS cria a fila antes de perguntar à impressora o que ela sabe fazer, e o do Ubuntu 22.04 ainda diz que deu certo. Sem a resposta dela, a
	// fila nunca imprimiria.
	_, _ = c.Run.Run(context.WithoutCancel(ctx), lpadmin, "-x", queue)
	if err == nil {
		return "", ErrDriver
	}
	return "", reason(ctx, err)
}

// describedIn: onde o CUPS guarda o que a impressora contou de si.
func describedIn(queue string) string { return "/etc/cups/ppd/" + queue + ".ppd" }

const (
	ippPort    = "631"
	answerTime = 8 * time.Second
)

// address: host e porta de um endereço que já passou por protocol.PrinterPath.
func address(uri string) string {
	_, rest, _ := strings.Cut(uri, "://")
	host, _, _ := strings.Cut(rest, "/")
	if strings.Contains(host, ":") {
		return host
	}
	return host + ":" + ippPort
}

func dial(ctx context.Context, address string) error {
	c, err := (&net.Dialer{Timeout: answerTime}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return c.Close()
}

// reason traduz o que o lpadmin disse.
func reason(ctx context.Context, err error) error {
	text := strings.ToLower(err.Error())
	for _, x := range []struct {
		says string
		why  error
	}{{"scheduler", ErrStopped}, {"unable to connect to server", ErrStopped}, {"unable to connect", ErrNoAnswer}, {"timed out", ErrNoAnswer},
		{"unable to create ppd", ErrDriver}, {"not supported", ErrDriver}, {"does not support", ErrDriver}} {
		if strings.Contains(text, x.says) {
			return x.why
		}
	}
	if ctx.Err() != nil {
		return ErrNoAnswer
	}
	return err
}

// SetDefault faz da impressora a padrão de quem chama: fica na conta dele, sem administrador.
func (c *CUPS) SetDefault(ctx context.Context, uri string) error {
	lpoptions, err := c.tool("lpoptions")
	if err != nil {
		return err
	}
	list, _, err := c.Queues(ctx)
	if err != nil {
		return err
	}
	q := queueOf(list, protocol.PrinterPath(uri))
	if q == "" {
		return errNotAdded
	}
	_, err = c.Run.Run(ctx, lpoptions, "-d", q)
	return err
}

const maxQueueName = 60

// freeName: o nome da fila, que é o que a pessoa vê ao mandar imprimir. O CUPS não aceita espaço nem barra, e há programa antigo que se perde com
// acento: "Colorida do 3º andar" vira "Colorida_do_3o_andar".
func freeName(name string, list []Queue) string {
	var b strings.Builder
	gap := false
	for _, r := range norm.NFKD.String(name) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
		default:
			gap = true
		}
	}
	base := cmp.Or(strings.TrimRight(b.String()[:min(b.Len(), maxQueueName)], "_"), "impressora")
	free := func(n string) bool {
		return !slices.ContainsFunc(list, func(q Queue) bool { return strings.EqualFold(q.Name, n) })
	}
	for n, try := 2, base; ; n++ {
		if free(try) {
			return try
		}
		try = base + "_" + strconv.Itoa(n)
	}
}

// oneLine: um texto da lista da TI como argumento: nunca começa com traço, que o lpadmin leria como opção.
func oneLine(s string) string {
	return strings.TrimLeft(strings.Join(strings.Fields(s), " "), "- ")
}
