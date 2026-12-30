package api

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/metrics"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Limite de requisições por máquina (Aula 20.5, S6). A credencial de uma máquina
// comprometida (T3) é válida, e até aqui ela podia mandar quantos inventários quisesse:
// cada um com hash novo vira uma linha nova no banco, de até 32 MB descomprimido. O limite é
// por máquina (não por IP: atrás de NAT, muitas máquinas dividem um endereço) e em duas
// classes, com folga larga para o agente normal, que faz um check-in por hora:
//
//   - relatório (inventário e busca): 10 de uma vez, depois 1 a cada 3 minutos (20 por hora), mais os que os pedidos da TI provocam (owe);
//   - o resto (check-in, jobs, downloads, autoatendimento): 60 de uma vez, depois 1 a cada
//     5 segundos (720 por hora);
//   - o canal em tempo real, a conversa com a pessoa e a Tela remota aberta, cada um com o seu.
//
// Acima disso, 429 com Retry-After. O agente trata o 429 como erro passageiro e tenta de novo
// mais tarde (Aula 4.x). O limite é da memória do processo: com dois servidores, cada um
// conta o seu, o que ainda limita.

type limitClass struct {
	name  string
	burst float64       // requisições de uma vez
	every time.Duration // uma a mais a cada
}

var (
	limitReports = limitClass{"relatorio", 10, 3 * time.Minute}
	limitGeneral = limitClass{"geral", 60, 5 * time.Second}
	// O canal em tempo real: uma espera a cada ~45 s (80 por hora), mais as que voltam na hora
	// com aviso. Classe à parte, para não gastar as fichas do check-in e dos downloads.
	limitChannel = limitClass{"canal", 20, 10 * time.Second}
	// A Tela remota (docs/tela-remota.md): até uns 4 quadros por segundo, mais as respostas aos cliques. Só com uma sessão aberta daquela
	// máquina, que é um administrador quem abre; sem ela, vale o limite geral.
	limitScreen = limitClass{"tela", 60, 100 * time.Millisecond}
	// A conversa com a pessoa (docs/conversa.md): a página aberta pergunta a cada 2 s. À parte, para não gastar as fichas do check-in.
	limitTalk = limitClass{"conversa", 60, time.Second}
)

// agentLimiter: um balde de fichas por máquina e classe.
type agentLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	warned  map[string]time.Time // último aviso no log por máquina (um a cada 10 min)
	swept   time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

// find devolve o balde desta máquina nesta classe, com o que já entrou de ficha. Com l.mu na mão.
func (l *agentLimiter) find(machine string, c limitClass, now time.Time) *bucket {
	if l.buckets == nil {
		l.buckets, l.warned = map[string]*bucket{}, map[string]time.Time{}
	}
	l.sweep(now)
	key := c.name + "|" + machine
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: c.burst, at: now}
		l.buckets[key] = b
	}
	b.refill(c, now)
	return b
}

const (
	// owedReports: os relatórios que um pedido da TI faz o computador mandar: o inventário de antes, o de depois e a busca que confere.
	owedReports = 3
	// maxOwed: as fichas a mais que um computador junta, no máximo.
	maxOwed = 60
)

// owe dá ao computador as fichas dos relatórios que os pedidos entregues agora vão provocar. Sem elas, quem atendia alguém e fazia uns cinco pedidos
// seguidos no mesmo computador via os próximos presos em "entregue": o resultado espera o inventário, e o inventário esperava a ficha. A credencial
// de uma máquina comprometida não ganha nada com isto: quem cria pedido é o servidor.
func (l *agentLimiter) owe(machine string, jobs int, now time.Time) {
	if jobs <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.find(machine, limitReports, now)
	b.tokens = math.Min(limitReports.burst+maxOwed, b.tokens+float64(jobs*owedReports))
}

// allow gasta uma ficha; sem ficha, diz quanto falta para a próxima.
func (l *agentLimiter) allow(machine string, c limitClass, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.find(machine, c, now)
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	return false, time.Duration((1 - b.tokens) * float64(c.every))
}

func (b *bucket) refill(c limitClass, now time.Time) {
	if d := now.Sub(b.at); d > 0 {
		if b.tokens < c.burst { // acima disso estão as fichas a mais (owe): não crescem com o tempo, nem somem
			b.tokens = math.Min(c.burst, b.tokens+float64(d)/float64(c.every))
		}
		b.at = now
	}
}

// sweep esquece, a cada 10 minutos, os baldes que já encheram de novo (máquinas quietas).
func (l *agentLimiter) sweep(now time.Time) {
	if now.Sub(l.swept) < 10*time.Minute {
		return
	}
	l.swept = now
	for k, b := range l.buckets {
		c := limitGeneral
		switch {
		case strings.HasPrefix(k, limitReports.name+"|"):
			c = limitReports
		case strings.HasPrefix(k, limitChannel.name+"|"):
			c = limitChannel
		case strings.HasPrefix(k, limitScreen.name+"|"):
			c = limitScreen
		case strings.HasPrefix(k, limitTalk.name+"|"):
			c = limitTalk
		}
		if b.refill(c, now); b.tokens >= c.burst {
			delete(l.buckets, k)
		}
	}
	for k, t := range l.warned {
		if now.Sub(t) >= 10*time.Minute {
			delete(l.warned, k)
		}
	}
}

// warn diz se é hora de registrar o excesso desta máquina no log (um aviso a cada 10
// minutos: uma máquina insistindo não enche o log).
func (l *agentLimiter) warn(machine string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t, ok := l.warned[machine]; ok && now.Sub(t) < 10*time.Minute {
		return false
	}
	l.warned[machine] = now
	return true
}

// limitFor: a classe da requisição.
func limitFor(r *http.Request) limitClass {
	if r.URL.Path == protocol.ChannelPath {
		return limitChannel
	}
	if r.URL.Path == protocol.TalkPath {
		return limitTalk
	}
	if r.Method == http.MethodPost && (r.URL.Path == "/api/v1/agent/inventory" || r.URL.Path == "/api/v1/agent/scan") {
		return limitReports
	}
	return limitGeneral
}

// checkAgentLimit responde 429 e devolve false quando a máquina passou do limite.
func (a *api) checkAgentLimit(w http.ResponseWriter, r *http.Request, machine string) bool {
	c, now := limitFor(r), a.now()
	if a.screen != nil && strings.HasPrefix(r.URL.Path, protocol.ScreenPath) {
		if _, open := a.screen.ForMachine(machine); open {
			c = limitScreen
		}
	}
	ok, wait := a.agentLimits.allow(machine, c, now)
	if ok {
		return true
	}
	secs := int(math.Ceil(wait.Seconds()))
	a.count(agentLimitsOf, c.name)
	if a.agentLimits.warn(machine, now) {
		a.logger.Warn("máquina acima do limite de requisições", "machine_id", machine, "classe", c.name,
			"proxima_em_s", secs, "path", r.URL.Path, "request_id", RequestID(r.Context()), "remote", r.RemoteAddr)
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeError(w, http.StatusTooManyRequests, "rate_limited",
		"requisições demais desta máquina; tente de novo em "+strconv.Itoa(secs)+" s")
	return false
}

func agentLimitsOf(m *Metrics) *metrics.CounterVec { return m.agentLimits }
