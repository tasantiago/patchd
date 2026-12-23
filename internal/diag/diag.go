// Package diag coleta o diagnóstico de uma máquina para o atendimento (job diagnostico,
// docs/diagnostico.md): rede, DNS, relógio, domínio, serviços, impressão, erros recentes,
// quedas, o que pesa agora e a saúde do disco e da bateria. Só leitura, com uma lista fixa de
// consultas: nada vem do servidor além do pedido.
//
// Os blocos rodam ao mesmo tempo, cada um com o seu prazo; o que falha vira uma linha em
// Errors e não segura os outros. As leituras de cada sistema ficam em blocks_*.go; os textos
// dos comandos são interpretados em funções sem dependência do sistema (parse*.go), testadas
// em qualquer um.
package diag

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/netshare"
	"github.com/tasantiago/patchd/internal/perf"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	// blockTimeout: o prazo de cada bloco. O diagnóstico inteiro leva o do bloco mais lento.
	blockTimeout = 40 * time.Second
	dnsTimeout   = 3 * time.Second
	eventWindow  = 24 * time.Hour
	crashWindow  = 7 * 24 * time.Hour
	bootWindow   = 30 * 24 * time.Hour
	sampleGap    = time.Second
	topEach      = 6 // os maiores em CPU e os maiores em memória
)

// Collector faz a coleta. Os campos são injetáveis nos testes.
type Collector struct {
	// ServerURL é o endereço do servidor do patchd (o nome é o que o DNS resolve).
	ServerURL string
	// HTTP é o cliente do agente (com a CA e o relé dele); nil: sem o bloco do servidor.
	HTTP *http.Client
	// ViaRelay diz se o agente está falando pelo relé.
	ViaRelay func() bool
	Run      platform.Runner
	Now      func() time.Time
	timeout  time.Duration
	// serverWait: zero: serverLimit; os testes encurtam.
	serverWait time.Duration
	list       []block
}

// block é um pedaço da coleta: devolve a função que põe o achado no diagnóstico.
type block struct {
	name string
	fn   func(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error)
}

// errNotHere: o sistema não tem este dado (não é falha).
var errNotHere = errors.New("não se aplica neste sistema")

// New monta o coletor deste sistema.
func New(serverURL string, client *http.Client, viaRelay func() bool) *Collector {
	c := &Collector{ServerURL: serverURL, HTTP: client, ViaRelay: viaRelay, Run: platform.ExecRunner{Timeout: blockTimeout - 5*time.Second},
		Now: time.Now, timeout: blockTimeout}
	c.list = append([]block{{protocol.DiagBlockServer, serverBlock}, {protocol.DiagBlockProcesses, processBlock}}, systemBlocks...)
	return c
}

// Only: um coletor só com estes blocos (o tempo ligado vem sempre).
func (c *Collector) Only(blocks ...string) *Collector {
	n := *c
	n.list = slices.DeleteFunc(slices.Clone(c.list), func(b block) bool { return !slices.Contains(blocks, b.name) })
	return &n
}

// Collect roda os blocos e junta. Nunca falha inteiro: devolve o que deu para ler.
func (c *Collector) Collect(ctx context.Context) protocol.Diagnosis {
	out := protocol.Diagnosis{CollectedAt: c.Now().UTC().Truncate(time.Second), Done: map[string]bool{}}
	if up, err := uptime(); err == nil && up > 0 {
		at := c.Now().Add(-up).UTC().Truncate(time.Second)
		out.BootAt = &at
	}
	type result struct {
		name  string
		apply func(*protocol.Diagnosis)
		err   error
	}
	// Com espaço para todos: o bloco que passa do prazo (uma chamada COM presa) termina
	// depois, sem travar, e o resultado dele é descartado.
	ch := make(chan result, len(c.list))
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	for _, b := range c.list {
		go func() {
			defer func() {
				if p := recover(); p != nil {
					ch <- result{b.name, nil, fmt.Errorf("falha interna: %v", p)}
				}
			}()
			apply, err := b.fn(ctx, c)
			ch <- result{b.name, apply, err}
		}()
	}
	waiting := map[string]bool{}
	for _, b := range c.list {
		waiting[b.name] = true
	}
	for len(waiting) > 0 {
		select {
		case r := <-ch:
			delete(waiting, r.name)
			if r.apply != nil {
				r.apply(&out)
			}
			switch {
			case r.err == nil:
				out.Done[r.name] = true
			case !errors.Is(r.err, errNotHere):
				out.Fail(r.name, r.err)
			}
		case <-ctx.Done():
			// Uma última olhada no que já chegou; o resto passou do prazo.
			if len(ch) > 0 {
				continue
			}
			var late []string
			for n := range waiting {
				late = append(late, n)
			}
			slices.Sort(late)
			for _, n := range late {
				out.Fail(n, errors.New("prazo esgotado"))
			}
			waiting = nil
		}
	}
	slices.Sort(out.Errors)
	return out.Clip()
}

// --- servidor -------------------------------------------------------------------------

// serverLimit: quanto se espera pelo servidor. Sem um prazo próprio, o servidor mudo gastaria o da coleta inteira, e o achado
// se perderia; a pessoa que confere a rede na Central esperaria junto.
const serverLimit = 8 * time.Second

// serverBlock: o /healthz do servidor pelo cliente do agente: responde? em quanto tempo? o
// relógio da máquina bate com o dele?
func serverBlock(ctx context.Context, c *Collector) (func(*protocol.Diagnosis), error) {
	if c.HTTP == nil || c.ServerURL == "" {
		return nil, errNotHere
	}
	s := protocol.DiagServer{Relay: c.ViaRelay != nil && c.ViaRelay()}
	set := func(d *protocol.Diagnosis) { d.Server = &s }
	limit := cmp.Or(c.serverWait, serverLimit)
	ask, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ask, http.MethodGet, strings.TrimRight(c.ServerURL, "/")+"/healthz", nil)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if s.Error = err.Error(); ask.Err() != nil && ctx.Err() == nil {
			s.Error = fmt.Sprintf("não respondeu em %.0f segundos", limit.Seconds())
		}
		return set, nil // não responder é o achado, não uma falha da coleta
	}
	took := time.Since(start)
	_ = resp.Body.Close()
	s.OK, s.Millis = resp.StatusCode < 500, millis(took)
	if !s.OK {
		s.Error = fmt.Sprintf("o servidor respondeu %d", resp.StatusCode)
	}
	if at, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
		// O Date tem precisão de 1 s: um desvio menor que isso não aparece.
		skew := int64(math.Round(c.Now().Sub(at.Add(took / 2)).Seconds()))
		s.SkewSeconds = &skew
	}
	return set, nil
}

func millis(d time.Duration) float64 {
	return math.Round(float64(d.Microseconds())/100) / 10
}

// sharesBlock: as pastas de rede (internal/netshare).
func sharesBlock(ctx context.Context, _ *Collector) (func(*protocol.Diagnosis), error) {
	list, err := netshare.Read(ctx)
	return func(d *protocol.Diagnosis) { d.Shares = list }, err
}

// --- processos ------------------------------------------------------------------------

// proc é a leitura de um processo: o tempo de CPU acumulado e a memória em uso.
type proc struct {
	name string
	pid  int64
	cpu  time.Duration
	pct  float64 // já pronta (macOS); senão, a diferença entre duas leituras
	mem  uint64
	own  uint64 // só dele, sem o que divide com outros; 0: o sistema não diz
	born uint64 // quando nasceu, na conta do sistema; 0: ele não diz
	mine bool   // da pessoa: da conta (Linux e macOS) ou da sessão (Windows) de quem lê
}

// same: o mesmo processo nas duas leituras, e não outro com o PID reaproveitado. O nome não basta: o núcleo do
// Linux troca o dos trabalhadores dele no meio do caminho.
func (p proc) same(b proc) bool {
	if p.born != 0 || b.born != 0 {
		return p.born == b.born
	}
	return p.name == b.name
}

func processBlock(ctx context.Context, _ *Collector) (func(*protocol.Diagnosis), error) {
	var load *protocol.DiagLoad
	var wg sync.WaitGroup
	wg.Go(func() {
		if s, err := perf.New().Sample(ctx, time.Now(), nil); err == nil {
			load = &protocol.DiagLoad{CPU: s.CPU, Memory: s.Mem}
		}
	})
	list, err := topProcesses(ctx)
	wg.Wait()
	set := func(d *protocol.Diagnosis) { d.Load, d.Processes = load, list }
	return set, err
}

func topProcesses(ctx context.Context) ([]protocol.DiagProcess, error) {
	before, err := readProcesses(ctx)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	select {
	case <-time.After(sampleGap):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	after, err := readProcesses(ctx)
	if err != nil {
		return nil, err
	}
	return top(before, after, time.Since(start), cpuCount()), nil
}

// top escolhe os maiores em CPU (na janela entre as duas leituras) e em memória. O que nasceu no meio
// conta o que gastou.
func top(before, after []proc, window time.Duration, cpus int) []protocol.DiagProcess {
	prev := map[int64]proc{}
	for _, p := range before {
		prev[p.pid] = p
	}
	all := make([]protocol.DiagProcess, 0, len(after))
	for _, p := range after {
		all = append(all, protocol.DiagProcess{Name: p.name, PID: p.pid, CPU: math.Round(min(usage(p, prev, window, cpus), 100)*10) / 10, Memory: p.mem})
	}
	slices.SortStableFunc(all, func(a, b protocol.DiagProcess) int {
		if a.CPU != b.CPU {
			return int(math.Copysign(1, b.CPU-a.CPU))
		}
		return compareMem(a, b)
	})
	out := []protocol.DiagProcess{}
	for _, p := range all {
		if len(out) == topEach || p.CPU < 0.5 {
			break
		}
		out = append(out, p)
	}
	slices.SortStableFunc(all, compareMem)
	n := 0
	for _, p := range all {
		if n == topEach || p.Memory == 0 {
			break
		}
		n++
		if !slices.ContainsFunc(out, func(o protocol.DiagProcess) bool { return o.PID == p.PID }) {
			out = append(out, p)
		}
	}
	return out
}

// usage: a parte da máquina, em %, que o processo gastou na janela.
func usage(p proc, prev map[int64]proc, window time.Duration, cpus int) float64 {
	if p.cpu <= 0 || window <= 0 || cpus <= 0 {
		return p.pct
	}
	used := p.cpu
	if b, ok := prev[p.pid]; ok && p.same(b) && b.cpu <= p.cpu {
		used -= b.cpu
	}
	return float64(used) * 100 / (float64(window) * float64(cpus))
}

func compareMem(a, b protocol.DiagProcess) int {
	switch {
	case a.Memory > b.Memory:
		return -1
	case a.Memory < b.Memory:
		return 1
	}
	return 0
}

// --- rede -----------------------------------------------------------------------------

// probeDNS pergunta o nome a cada servidor de DNS da máquina, um por vez para cada servidor e
// todos juntos: um DNS morto no meio da lista é a causa clássica do "a rede está lenta".
func probeDNS(ctx context.Context, servers []string, name string) []protocol.DiagDNS {
	servers = uniq(servers)
	if len(servers) > protocol.MaxDiagDNS {
		servers = servers[:protocol.MaxDiagDNS]
	}
	out := make([]protocol.DiagDNS, len(servers))
	var wg sync.WaitGroup
	for i, addr := range servers {
		wg.Go(func() { out[i] = askDNS(ctx, addr, name) })
	}
	wg.Wait()
	return out
}

func askDNS(ctx context.Context, addr, name string) protocol.DiagDNS {
	res := protocol.DiagDNS{Addr: addr}
	target := addr
	if _, _, err := net.SplitHostPort(addr); err != nil {
		target = net.JoinHostPort(addr, "53")
	}
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: dnsTimeout}).DialContext(ctx, network, target)
	}}
	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	start := time.Now()
	_, err := r.LookupNetIP(ctx, "ip", name+".")
	res.Millis = millis(time.Since(start))
	var de *net.DNSError
	switch {
	case err == nil:
		res.OK = true
	case errors.As(err, &de) && de.IsNotFound:
		// Respondeu, mas não conhece o nome: um DNS de fora da instituição na lista, ou o nome errado.
		res.Error = "não conhece " + name
	case errors.As(err, &de) && de.IsTimeout || errors.Is(err, context.DeadlineExceeded):
		res.Millis, res.Error = 0, "não respondeu"
	default:
		res.Error = "falhou: " + err.Error()
	}
	return res
}

// lookupName: o nome a perguntar ao DNS: o do servidor do patchd; com o servidor por IP, o
// domínio da máquina; "" quando não há nome nenhum.
func lookupName(serverURL, domain string) string {
	if u, err := url.Parse(serverURL); err == nil && u.Hostname() != "" {
		if _, err := netip.ParseAddr(u.Hostname()); err != nil && strings.Contains(u.Hostname(), ".") {
			return strings.TrimSuffix(u.Hostname(), ".")
		}
	}
	if strings.Contains(domain, ".") {
		return domain
	}
	return ""
}

func uniq(l []string) []string {
	var out []string
	for _, s := range l {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// networkBlock junta o que os sistemas têm em comum: o roteador, o ping dele e os DNS.
func (c *Collector) network(ctx context.Context, gateway string, dns []string, domain, pingExe string, pingArgs ...string) protocol.DiagNetwork {
	n := protocol.DiagNetwork{Gateway: gateway}
	var wg sync.WaitGroup
	if ip, err := netip.ParseAddr(gateway); err == nil && pingExe != "" {
		wg.Go(func() {
			out, _ := c.Run.Run(ctx, pingExe, append(slices.Clone(pingArgs), ip.String())...) // sem resposta: código de erro
			n.Ping = parsePing(string(out))
		})
	}
	if name := lookupName(c.ServerURL, domain); name != "" {
		wg.Go(func() { n.DNS = probeDNS(ctx, dns, name) })
	} else {
		for _, a := range uniq(dns) {
			n.DNS = append(n.DNS, protocol.DiagDNS{Addr: a, OK: true, Error: "não testado"})
		}
	}
	wg.Wait()
	return n
}
