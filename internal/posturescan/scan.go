// Package posturescan coleta, no agente, a segurança da máquina (protocol.Posture,
// docs/seguranca-dispositivos.md): cifra do disco, firewall, antivírus, administradores locais,
// acesso remoto, logon automático, protocolos velhos. Só leitura. Nunca lê o valor de uma
// senha: do logon automático, só se ela existe; do /etc/shadow, só se o campo está vazio.
//
// Cada leitura falha sozinha (vai para Errors) e o campo dela fica sem valor: "não sei" não é
// "está bem" nem "está mal".
package posturescan

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	// Every: a coleta vale por este tempo; o check-in no meio leva a mesma.
	Every       = 4 * time.Hour
	scanTimeout = time.Minute
	stepTimeout = 30 * time.Second
)

// Scanner guarda a última coleta.
type Scanner struct {
	run     platform.Runner
	collect func(ctx context.Context, run platform.Runner, p *protocol.Posture) []error
	now     func() time.Time
	// Startup lista o que inicia sozinho e é suspeito (sensor.Sensors.Suspicious); nil: não olha.
	Startup func(ctx context.Context) (list []protocol.PostureStartup, known bool, err error)

	mu   sync.Mutex
	last *protocol.Posture
	at   time.Time
}

// New monta o coletor deste sistema.
func New() *Scanner {
	return &Scanner{run: platform.ExecRunner{Timeout: stepTimeout}, collect: collect, now: time.Now}
}

// Collect lê agora.
func (s *Scanner) Collect(ctx context.Context) protocol.Posture {
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	p := protocol.Posture{CollectedAt: s.now().UTC().Truncate(time.Second), OS: runtime.GOOS}
	for _, err := range s.collect(ctx, s.run, &p) {
		p.Errors = append(p.Errors, err.Error())
	}
	if s.Startup != nil {
		for _, err := range steps(map[string]func() error{"inicialização": func() (err error) {
			p.Startup, p.StartupKnown, err = s.Startup(ctx)
			return err
		}}) {
			p.Errors = append(p.Errors, err.Error())
		}
	}
	slices.Sort(p.Errors)
	return p.Clip()
}

// Report devolve a última coleta, refazendo-a quando passou de Every (o relógio que voltou
// também refaz).
func (s *Scanner) Report(ctx context.Context) *protocol.Posture {
	s.mu.Lock()
	defer s.mu.Unlock()
	if age := s.now().Sub(s.at); s.last == nil || age >= Every || age < 0 {
		p := s.Collect(ctx)
		if ctx.Err() != nil && s.last != nil {
			return s.last // interrompida no meio (o agente parando): fica a anterior
		}
		s.last, s.at = &p, s.now()
	}
	return s.last
}

// Refresh faz a próxima chamada coletar de novo (depois de uma correção de segurança).
func (s *Scanner) Refresh() {
	s.mu.Lock()
	s.at = time.Time{}
	s.mu.Unlock()
}

// steps roda as leituras e junta as falhas; uma com pânico não derruba as outras.
func steps(list map[string]func() error) []error {
	var errs []error
	for name, fn := range list {
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("falha interna: %v", r)
				}
			}()
			return fn()
		}()
		if err != nil && !errors.Is(err, errAbsent) {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errs
}

// errAbsent: o sistema não tem o que a leitura procura (não é falha).
var errAbsent = errors.New("não existe neste sistema")

func ptr[T any](v T) *T { return &v }
