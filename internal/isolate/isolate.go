package isolate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// firewall é o que muda de um sistema para o outro.
type firewall interface {
	// Refusal: por que esta máquina não pode ser isolada; "" se pode.
	Refusal() string
	// Apply troca o que é permitido. undo: o que o Remove precisa devolver a como estava.
	Apply(ctx context.Context, p Plan) (undo []string, err error)
	Remove(ctx context.Context, undo []string) error
	Active(ctx context.Context) bool
}

const (
	stateFile = "isolamento.json"
	// checkEvery: de quanto em quanto tempo o prazo, os endereços e as regras são conferidos.
	checkEvery = time.Minute
	// serverTries: as tentativas de falar com o servidor depois de isolar; sem nenhuma, desfaz.
	serverTries = 4
)

// state fica na pasta do agente: o prazo e o que desfazer sobrevivem ao reinício.
type state struct {
	JobID  int64     `json:"job_id"`
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
	Plan   Plan      `json:"plan"`
	Undo   []string  `json:"undo,omitempty"`
	Proven bool      `json:"proven"`
	Bait   bool      `json:"bait,omitempty"` // a isca isolou (docs/isca.md)
}

// Isolator isola e solta este computador.
type Isolator struct {
	fw   firewall
	dir  string
	now  func() time.Time
	warn func(msg string, args ...any)

	// Addrs: os endereços do servidor e do relé (nome ou IP, com a porta).
	Addrs func() []string
	// DNS: os servidores de DNS da máquina.
	DNS func() []string
	// Reach fala com o servidor numa conexão nova.
	Reach func(ctx context.Context) error

	resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	local   func() []netip.Addr
	blocked func(ctx context.Context, server netip.AddrPort) bool // uma conexão para fora é recusada pela própria máquina
	sleep   func(ctx context.Context, d time.Duration)

	mu  sync.Mutex
	cur *state
}

// New monta o isolador e lê o que ficou de antes do reinício. nil: este sistema não isola.
func New(dir string, warn func(msg string, args ...any)) *Isolator {
	fw := newFirewall()
	if fw == nil {
		return nil
	}
	i := newIsolator(fw, dir, warn)
	return i
}

func newIsolator(fw firewall, dir string, warn func(msg string, args ...any)) *Isolator {
	i := &Isolator{fw: fw, dir: dir, now: time.Now, warn: warn,
		resolve: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		local: localAddrs, blocked: outBlocked,
		sleep: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		}}
	if f, ok := fw.(pfFirewall); ok {
		i.blocked = func(ctx context.Context, server netip.AddrPort) bool {
			return f.Proven(ctx, server, func(ctx context.Context, addr string) { tryOut(ctx, addr) })
		}
	}
	raw, err := os.ReadFile(i.path()) // #nosec G304 -- a pasta de dados do próprio agente
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			warn("isolamento: ler o estado", "error", err)
		}
		return i
	}
	var s state
	if err := json.Unmarshal(raw, &s); err != nil || s.Until.IsZero() {
		// Sem saber o prazo, a máquina poderia ficar presa: conta como vencido, e o Tick solta.
		warn("isolamento: estado ilegível; será desfeito", "error", err)
		s = state{Until: time.Unix(0, 0)}
	}
	i.cur = &s
	return i
}

func (i *Isolator) path() string { return filepath.Join(i.dir, stateFile) }

func (i *Isolator) save(s state) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(i.path(), raw)
}

// Able: vale anunciar ao servidor. O Linux sem o nftables não isola; o que é recusa de um momento
// (uma política de grupo, as regras do pf trocadas) aparece no resultado do job.
func (i *Isolator) Able() bool {
	n, ok := i.fw.(nftFirewall)
	return !ok || n.exists()
}

// Report: a situação, para o estado do check-in. nil: não está isolada.
func (i *Isolator) Report() *protocol.Isolation {
	if i == nil {
		return nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.cur == nil {
		return nil
	}
	return &protocol.Isolation{JobID: i.cur.JobID, Since: i.cur.Since, Until: i.cur.Until, Proven: i.cur.Proven, Bait: i.cur.Bait}
}

// BaitHours: o prazo do isolamento que a isca faz sozinha.
const BaitHours = 24 * time.Hour

// Bait isola porque uma isca foi mexida (docs/isca.md), sem esperar o servidor. Já isolado: fica
// como está.
func (i *Isolator) Bait(ctx context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.cur != nil {
		return nil
	}
	_, err := i.isolate(ctx, 0, i.now().Add(BaitHours))
	if err != nil {
		return err
	}
	i.cur.Bait = true
	return i.save(*i.cur)
}

// Do faz o que o job pede.
func (i *Isolator) Do(ctx context.Context, jobID int64, p jobs.IsolateParams) (string, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if p.Release {
		if i.cur == nil && !i.fw.Active(ctx) {
			return "este computador não estava isolado", nil
		}
		if err := i.release(ctx); err != nil {
			return "", err
		}
		return "de volta à rede", nil
	}
	return i.isolate(ctx, jobID, p.Until)
}

func (i *Isolator) isolate(ctx context.Context, jobID int64, until time.Time) (string, error) {
	now := i.now()
	if !until.After(now) {
		return "", fmt.Errorf("%w: o prazo do isolamento já passou", jobs.ErrRefused)
	}
	if limit := now.Add(jobs.MaxIsolation); until.After(limit) {
		until = limit
	}
	if why := i.fw.Refusal(); why != "" {
		return "", fmt.Errorf("%w: %s", jobs.ErrRefused, why)
	}
	plan, err := i.plan(ctx)
	if err != nil {
		return "", err
	}
	// O próprio servidor do patchd: isolado, ele tiraria o contato de todos os computadores.
	mine := i.local()
	for _, s := range plan.Servers {
		if s.Addr().IsLoopback() || slices.Contains(mine, s.Addr()) {
			return "", fmt.Errorf("%w: este computador é o servidor do patchd (ou o relé)", jobs.ErrRefused)
		}
	}
	prev := i.cur
	s := state{JobID: jobID, Since: now.UTC(), Until: until.UTC(), Plan: plan}
	if prev != nil { // prorrogar: continua valendo o começo e o que desfazer
		s.Since, s.Undo = prev.Since, prev.Undo
	}
	// O prazo vai para o disco antes das regras: se o agente cair no meio, ele sabe desfazer.
	if err := i.save(s); err != nil {
		return "", fmt.Errorf("guardar o prazo do isolamento: %w", err)
	}
	undo, err := i.fw.Apply(ctx, plan)
	s.Undo = append(s.Undo, undo...)
	i.cur = &s
	if err != nil {
		return "", errors.Join(err, i.release(context.WithoutCancel(ctx)))
	}
	if err := i.reach(ctx); err != nil {
		if e := i.release(context.WithoutCancel(ctx)); e != nil {
			return "", errors.Join(fmt.Errorf("isolado, o computador deixou de alcançar o servidor (%w), e o isolamento não foi desfeito", err), e)
		}
		return "", fmt.Errorf("isolado, o computador deixou de alcançar o servidor; o isolamento foi desfeito: %w", err)
	}
	s.Proven = i.blocked(ctx, plan.Servers[0])
	i.cur = &s
	if err := i.save(s); err != nil {
		i.warn("isolamento: guardar o estado", "error", err)
	}
	detail := "isolado da rede; o servidor continua ao alcance"
	if !s.Proven {
		detail += ". A conferência não confirmou o bloqueio (pode haver outro firewall no lugar do sistema): confira na máquina"
	}
	return detail, nil
}

// reach tenta falar com o servidor algumas vezes: as regras acabaram de mudar.
func (i *Isolator) reach(ctx context.Context) error {
	if i.Reach == nil {
		return nil
	}
	var err error
	for n := range serverTries {
		if n > 0 {
			i.sleep(ctx, 5*time.Second)
		}
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = i.Reach(c)
		cancel()
		if err == nil || ctx.Err() != nil {
			return err
		}
	}
	return err
}

// release apaga as regras e devolve o que mudou. Só esquece o isolamento quando deu certo.
func (i *Isolator) release(ctx context.Context) error {
	var undo []string
	if i.cur != nil {
		undo = i.cur.Undo
	}
	if err := i.fw.Remove(ctx, undo); err != nil {
		return err
	}
	if err := os.Remove(i.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	i.cur = nil
	return nil
}

// plan resolve os endereços do servidor e do relé, e junta o DNS.
func (i *Isolator) plan(ctx context.Context) (Plan, error) {
	var p Plan
	var errs []error
	for _, d := range i.DNS() {
		if a, err := netip.ParseAddr(d); err == nil {
			p.DNS = append(p.DNS, a)
		}
	}
	for _, addr := range i.Addrs() {
		host, portText, err := net.SplitHostPort(addr)
		port, perr := strconv.ParseUint(portText, 10, 16)
		if err != nil || perr != nil {
			errs = append(errs, fmt.Errorf("endereço %q inválido", addr))
			continue
		}
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		ips, err := i.lookup(c, host)
		cancel()
		if err != nil { // fora da rede, o nome interno não resolve; o relé, sim
			errs = append(errs, err)
			continue
		}
		for _, ip := range ips {
			p.Servers = append(p.Servers, netip.AddrPortFrom(ip, uint16(port))) // #nosec G115 -- lido com 16 bits
		}
	}
	p = p.Normalize()
	if len(p.Servers) == 0 {
		return p, fmt.Errorf("descobrir o endereço do servidor: %w", errors.Join(errs...))
	}
	return p, nil
}

func (i *Isolator) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	return i.resolve(ctx, host)
}

// Tick confere o isolamento: solta no fim do prazo, repõe as regras que alguém tirou (ou que o
// reinício levou) e acompanha a troca de rede e de endereço do servidor. changed: a máquina
// acabou de ser solta, e o servidor deve saber logo.
func (i *Isolator) Tick(ctx context.Context) (changed bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.cur == nil {
		return false
	}
	if now := i.now(); !now.Before(i.cur.Until) || now.Before(i.cur.Since.Add(-24*time.Hour)) {
		if err := i.release(ctx); err != nil {
			i.warn("isolamento vencido, mas não desfeito; tento de novo em um minuto", "error", err)
			return false
		}
		i.warn("isolamento da rede desfeito: o prazo acabou")
		return true
	}
	// O administrador do computador desfez pelo comando, que apaga o estado: não se repõe.
	if _, err := os.Stat(i.path()); errors.Is(err, os.ErrNotExist) {
		if err := i.release(ctx); err != nil {
			i.warn("isolamento desfeito no computador, mas as regras não saíram", "error", err)
			return false
		}
		i.warn("isolamento da rede desfeito no próprio computador")
		return true
	}
	plan, err := i.plan(ctx)
	if err == nil {
		// O DNS pode dar um endereço diferente a cada pergunta: os que já valiam continuam, até
		// a rede mudar (outro DNS).
		if slices.Equal(plan.DNS, i.cur.Plan.DNS) {
			plan.Servers = append(plan.Servers, i.cur.Plan.Servers...)
			plan = plan.Normalize()
		}
	} else {
		plan = i.cur.Plan // sem rede agora: fica o que valia
	}
	if len(plan.Servers) > maxServers {
		plan.Servers = plan.Servers[:maxServers]
	}
	if plan.Equal(i.cur.Plan) && i.fw.Active(ctx) {
		return false
	}
	undo, err := i.fw.Apply(ctx, plan)
	for _, u := range undo {
		if !slices.Contains(i.cur.Undo, u) {
			i.cur.Undo = append(i.cur.Undo, u)
		}
	}
	if err != nil {
		i.warn("isolamento: repor as regras", "error", err)
		return false
	}
	i.cur.Plan = plan
	i.warn("isolamento: regras repostas", "permitido", plan.String())
	if err := i.save(*i.cur); err != nil {
		i.warn("isolamento: guardar o estado", "error", err)
	}
	return false
}

// maxServers: o teto de endereços do servidor guardados (o DNS que troca a cada pergunta).
const maxServers = 32

// Watch confere na partida e a cada minuto. released: a máquina acabou de voltar à rede.
func (i *Isolator) Watch(ctx context.Context, released func()) {
	for {
		if i.Tick(ctx) {
			released()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(checkEvery):
		}
	}
}

// Undo desfaz o isolamento por quem está no próprio computador, como administrador (o comando
// "patchd-agent isolamento -desfazer", e a remoção do agente). found: havia o que desfazer.
func Undo(ctx context.Context, dir string, warn func(msg string, args ...any)) (found bool, err error) {
	i := New(dir, warn)
	if i == nil {
		return false, nil
	}
	found = i.cur != nil || i.fw.Active(ctx)
	if !found {
		return false, nil
	}
	return true, i.release(ctx)
}

// ServerAddr: o nome e a porta do endereço do servidor.
func ServerAddr(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func localAddrs() []netip.Addr {
	list, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, a := range list {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			out = append(out, p.Addr().Unmap())
		}
	}
	return out
}

// outBlocked tenta uma conexão para um endereço de documentação (192.0.2.1, que não existe): o
// firewall da própria máquina a recusa na hora, com "sem permissão"; sem o bloqueio, ela espera. Na
// rede sem saída para a internet, a rota falta antes de o firewall olhar: aí a prova é numa porta do
// servidor que não é a do patchd.
func outBlocked(ctx context.Context, server netip.AddrPort) bool {
	refused, noRoute := tryOut(ctx, "192.0.2.1:443")
	if noRoute && server.IsValid() && server.Port() != probePort {
		refused, _ = tryOut(ctx, netip.AddrPortFrom(server.Addr(), probePort).String())
	}
	return refused
}

// probePort: a porta "discard", que ninguém usa.
const probePort = 9

func tryOut(ctx context.Context, addr string) (refused, noRoute bool) {
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		_ = c.Close()
		return false, false
	}
	return refusedHere(err), noRouteHere(err)
}
