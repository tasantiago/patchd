package siem

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// Store é o que o envio lê e guarda.
type Store interface {
	AuditEventsAfter(ctx context.Context, id int64, limit int) ([]store.AuditEvent, error)
	SecurityEventsAfter(ctx context.Context, id int64, limit int) ([]store.SecurityEvent, error)
	SIEMState(ctx context.Context) (store.SIEMState, bool, error)
	StartSIEM(ctx context.Context) error
	SaveSIEM(ctx context.Context, s store.SIEMState) error
	StopSIEM(ctx context.Context) error
	PruneSecurity(ctx context.Context, sent int64, now time.Time) error
}

// Every: de quanto em quanto tempo a fila é olhada.
const Every = 5 * time.Second

const (
	batch     = 200
	maxWait   = 2 * time.Minute  // a maior espera entre duas tentativas, com o SIEM fora do ar
	namesFor  = 10 * time.Minute // quanto a lista de nomes dos computadores vale
	pruneFor  = time.Hour
	beatEvery = time.Hour
	lastFlush = 10 * time.Second // quanto se insiste no destino antigo, ao trocar
)

// Shipper manda os eventos, do mais antigo para o mais novo, e guarda até onde foi. Cada um vai ao menos uma vez: se a conexão cair no meio, o lote vai
// de novo, com os mesmos números.
type Shipper struct {
	Store   Store
	Config  func() Config
	Names   func(ctx context.Context) (map[string]string, error) // o nome de cada computador, pelo ID
	Label   func(action string) string                           // o das ações da trilha
	Host    string                                               // este servidor
	Version string
	CA      []byte
	Logger  *slog.Logger
	Now     func() time.Time
	Dial    func(ctx context.Context, network, addr string) (net.Conn, error) // os testes trocam

	conn    conn
	names   map[string]string
	namesAt time.Time
	pruned  time.Time
	beatAt  time.Time
	wait    time.Duration
	retryAt time.Time
}

// Close fecha a conexão.
func (s *Shipper) Close() { s.conn.close() }

// Step é uma passada.
func (s *Shipper) Step(ctx context.Context) error {
	cfg, now := s.Config(), s.Now()
	st, started, err := s.Store.SIEMState(ctx)
	if err != nil {
		return err
	}
	if old := s.conn.cfg; old.On() && old != cfg && started { // o destino antigo ainda recebe que ele foi trocado, e por quem
		last, cancel := context.WithTimeout(ctx, lastFlush)
		_ = s.drain(last, &st)
		cancel()
		s.conn.close()
		s.wait, s.retryAt, s.beatAt = 0, time.Time{}, time.Time{}
	}
	s.conn = conn{cfg: cfg, c: s.conn.c, dial: s.Dial, ca: s.CA}
	if !cfg.On() {
		if started {
			return s.Store.StopSIEM(ctx)
		}
		return nil
	}
	if now.Before(s.retryAt) {
		return nil
	}
	if !started {
		if err := s.Store.StartSIEM(ctx); err != nil {
			return err
		}
		if st, started, err = s.Store.SIEMState(ctx); err != nil || !started {
			return err
		}
	}
	if now.Sub(s.pruned) >= pruneFor { // antes de mandar: com o SIEM fora do ar por semanas, a fila não cresce sem fim
		s.pruned = now
		if err := s.Store.PruneSecurity(ctx, st.SecurityID, now); err != nil {
			return err
		}
	}
	if err := s.beat(ctx, st, now); err != nil {
		return s.failed(ctx, st, now, err)
	}
	if err := s.drain(ctx, &st); err != nil {
		return s.failed(ctx, st, now, err)
	}
	if st.Failing != nil {
		s.Logger.Info("SIEM: o envio voltou", "destino", cfg.String(), "parado_desde", st.Failing.Format(time.RFC3339))
		st.Failing, st.Problem = nil, ""
		if err := s.Store.SaveSIEM(ctx, st); err != nil {
			return err
		}
	}
	s.wait, s.retryAt = 0, time.Time{}
	return nil
}

// beat: de hora em hora, um sinal de vida. Sem ele, o SIEM não saberia separar um dia calmo de um servidor que alguém parou, ou de um envio cortado no
// firewall. O primeiro diz que o envio foi ligado.
func (s *Shipper) beat(ctx context.Context, st store.SIEMState, now time.Time) error {
	if now.Sub(s.beatAt) < beatEvery {
		return nil
	}
	action := Alive
	if st.Sent == 0 {
		action = Started
	}
	err := s.conn.send(ctx, [][]byte{s.line(Event{ID: "siem-" + now.UTC().Format("20060102T150405.000"), At: now, Action: action, Label: Labels[action],
		Detail: fmt.Sprintf("%d eventos mandados até aqui; a trilha está no número %d", st.Sent, st.AuditID), Target: s.Host, kind: kindOf(action)})})
	if err == nil {
		s.beatAt = now
	}
	return err
}

func (s *Shipper) line(e Event) []byte { return e.Line(s.conn.cfg.Format, s.Host, s.Version) }

// failed guarda que não deu, e desde quando. A próxima tentativa espera cada vez mais, até dois minutos.
func (s *Shipper) failed(ctx context.Context, st store.SIEMState, now time.Time, err error) error {
	if ctx.Err() != nil {
		return nil // o servidor está parando
	}
	s.wait = min(max(2*s.wait, Every), maxWait)
	s.retryAt = now.Add(s.wait)
	why := Explain(err)
	if st.Failing == nil || st.Problem != why {
		s.Logger.Warn("SIEM: não consigo mandar os eventos; eles esperam", "destino", s.conn.cfg.String(), "motivo", why, "error", err)
	}
	st.Failing, st.Problem = cmp.Or(st.Failing, &now), why
	return s.Store.SaveSIEM(ctx, st)
}

// drain manda tudo o que está na fila, um lote por vez.
func (s *Shipper) drain(ctx context.Context, st *store.SIEMState) error {
	for ctx.Err() == nil {
		audit, err := s.Store.AuditEventsAfter(ctx, st.AuditID, batch)
		if err != nil {
			return err
		}
		security, err := s.Store.SecurityEventsAfter(ctx, st.SecurityID, batch)
		if err != nil {
			return err
		}
		if len(audit)+len(security) == 0 {
			return nil
		}
		names := s.machineNames(ctx)
		lines := make([][]byte, 0, len(audit)+len(security))
		next := *st
		for _, e := range audit {
			lines, next.AuditID = append(lines, s.line(FromAudit(e, names, s.Label))), e.ID
		}
		for _, e := range security {
			lines, next.SecurityID = append(lines, s.line(FromSecurity(e, names))), e.ID
		}
		if err := s.conn.send(ctx, lines); err != nil {
			return err
		}
		now := s.Now().UTC()
		next.Sent, next.SentAt = next.Sent+int64(len(lines)), &now
		if err := s.Store.SaveSIEM(ctx, next); err != nil {
			return err
		}
		*st = next
	}
	return ctx.Err()
}

// machineNames: sem a lista, o evento vai só com o ID.
func (s *Shipper) machineNames(ctx context.Context) map[string]string {
	if now := s.Now(); s.Names != nil && (s.names == nil || now.Sub(s.namesAt) > namesFor) {
		if l, err := s.Names(ctx); err == nil {
			s.names, s.namesAt = maps.Clone(l), now
		}
	}
	return s.names
}

// Test manda um evento de teste por uma conexão à parte e diz se deu.
func Test(ctx context.Context, cfg Config, ca []byte, host, version, who string, now time.Time) error {
	c := conn{cfg: cfg, ca: ca}
	defer c.close()
	e := Event{ID: "siem-teste-" + now.UTC().Format("20060102T150405.000"), At: now, Action: Tested, Label: Labels[Tested], User: who, Target: host, Detail: "se chegou, os eventos do patchd chegam", kind: kindOf(Tested)}
	return c.send(ctx, [][]byte{e.Line(cfg.Format, host, version)})
}
