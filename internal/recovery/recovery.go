// Package recovery decide o que fazer quando o agente deixa de funcionar num computador (docs/recuperacao.md): alguém parou, desativou ou apagou o serviço, o
// executável sumiu, ou ele roda e não anda. Aqui ficam só as regras; quem mexe no sistema é o cmd/agent, em cada um dos três.
//
// O cuidado é não brigar. Quem para o agente de propósito diz isso (Pause). Se o executável some de novo logo depois de voltar, foi o antivírus, e insistir a cada
// minuto é o que faz um programa parecer vírus: uma vez por dia, e o servidor fica sabendo.
package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Service é o que o sistema diz do serviço do agente.
type Service struct {
	Program   bool // o executável está no lugar
	Installed bool // o serviço existe
	Blocked   bool // alguém o bloqueou de propósito (systemctl mask): só se avisa
	Enabled   bool // inicia com o computador
	Running   bool
	Busy      bool // iniciando ou parando
}

// Host é o sistema em que o agente roda.
type Host interface {
	Look(ctx context.Context) (Service, error)
	// PutProgram põe no lugar a cópia guardada, que é da última versão que falou com o servidor.
	PutProgram(ctx context.Context) error
	Version(ctx context.Context) string // a do executável que está no lugar; vazio: ele não diz
	Create(ctx context.Context) error   // o serviço, com as opções que ele tinha
	Enable(ctx context.Context) error
	Start(ctx context.Context) error
	Kill(ctx context.Context) error // o que travou; quem o inicia de novo é o Start
	// Why: o que o sistema sabe sobre o que houve desde since, em poucas palavras. Vazio: nada.
	Why(ctx context.Context, since time.Time) string
}

// Os tempos.
const (
	// Grace: quanto esperar antes de agir. Quem reinicia o serviço à mão, e o próprio sistema depois de uma queda, levam menos que isso.
	Grace = 5 * time.Minute
	// hangGrace: o agente que não anda há tanto tempo, com o computador ligado o tempo todo.
	hangGrace = 30 * time.Minute
	// programRetry: o executável que sumiu depois de posto de volta só volta no dia seguinte.
	programRetry = 24 * time.Hour
	// forget: um problema que acabou há tanto tempo não conta mais para o espaço entre tentativas.
	forget = 24 * time.Hour
	// settle: quanto esperar o serviço dizer que está de pé.
	settle = time.Minute
	// swapAfter: depois de tantas tentativas de iniciar o que está no lugar, vai a cópia guardada. É como se desfaz uma versão nova que não fica de pé.
	swapAfter = 2
	// shortRun e maxShort: a versão que cai logo depois de iniciar, tantas vezes seguidas, sem nunca falar com o servidor.
	shortRun = 10 * time.Minute
	maxShort = 4
	// rejectFor: por quanto tempo a versão desfeita não é instalada de novo.
	rejectFor = 7 * 24 * time.Hour
	// MaxPause: quem precisa de mais tempo desinstala.
	MaxPause = 30 * 24 * time.Hour
	// maxClosed: quantos problemas resolvidos ficam guardados, à espera de o servidor saber.
	maxClosed = 20
)

// tries: a espera antes de cada nova tentativa, quando o agente volta a parar.
var tries = []time.Duration{0, 15 * time.Minute, time.Hour, 6 * time.Hour}

// Record é o que fica guardado entre uma olhada e outra.
type Record struct {
	Seen   time.Time                   `json:"seen"`             // a última olhada
	Open   *protocol.RecoveryIncident  `json:"open,omitempty"`   // o problema de agora
	Busy   time.Time                   `json:"busy,omitzero"`    // desde quando ele está iniciando ou parando, sem acabar
	Last   time.Time                   `json:"last,omitzero"`    // a última tentativa
	Recent int                         `json:"recent,omitempty"` // quantas, sem um dia de sossego no meio
	Put    time.Time                   `json:"put,omitzero"`     // quando o executável foi posto de volta
	Closed []protocol.RecoveryIncident `json:"closed,omitempty"` // os que acabaram, e o servidor ainda não sabe
	Sent   *protocol.RecoveryIncident  `json:"sent,omitempty"`   // como o servidor conhece o de agora
}

// Keeper olha e conserta.
type Keeper struct {
	Host  Host
	Mine  string // a versão da cópia guardada, que é a deste processo
	Dir   string // a pasta de dados do agente
	Every time.Duration
	Now   func() time.Time
	Sleep func(context.Context, time.Duration)
	// Lock toma a trava da instalação; ok = false: há uma em andamento, e o serviço parado é dela.
	Lock func() (unlock func(), ok bool, err error)
	Log  func(msg string, args ...any)
	// Quiet: até quando não tentar contar ao servidor, depois de uma vez que não deu. Quem cuida dele é quem chama.
	Quiet time.Time
}

const (
	recordFile = "recuperacao.json"
	pauseFile  = "recuperacao-pausa.json"
	offFile    = "recuperacao-desligada.json"
	rejectFile = "recuperacao-versao.json"
	aliveFile  = "vivo.json"
)

// Step é uma olhada. Devolve o que o servidor ainda não sabe.
func (k *Keeper) Step(ctx context.Context) ([]protocol.RecoveryIncident, error) {
	now, rec := k.Now().UTC().Truncate(time.Second), k.load() // o segundo basta, e é igual depois de ir ao disco e voltar
	gap := now.Sub(rec.Seen)
	rec.Seen = now
	idle := func() { // o serviço parado tem dono: a conta começa depois
		if rec.Open != nil && rec.Open.Tries == 0 {
			rec.Open = nil
		}
	}
	if _, on := Paused(k.Dir, now); on || Off(k.Dir) {
		idle()
		return rec.news(), k.save(rec)
	}
	unlock, free, err := k.Lock()
	if err != nil {
		return nil, fmt.Errorf("a trava da instalação: %w", err)
	}
	if !free { // atualizando
		idle()
		return rec.news(), k.save(rec)
	}
	defer unlock()

	s, err := k.Host.Look(ctx)
	if err != nil {
		return nil, fmt.Errorf("olhar o serviço: %w", err)
	}
	// O computador dormiu, ou estava desligado: o tempo que passou não é do problema. Quem ainda não foi mexido recomeça a conta.
	slept := gap > 3*max(k.Every, time.Minute) || gap < 0
	switch {
	case !s.Busy:
		rec.Busy = time.Time{}
	case rec.Busy.IsZero() || slept:
		rec.Busy = now
	}
	problem := k.problem(s, now)
	if stuck := s.Busy && now.Sub(rec.Busy) >= hangGrace; stuck && problem == "" { // preso em "parando": o Windows espera para sempre
		problem = protocol.RecoveryHung
		if rec.Open == nil {
			rec.Open = &protocol.RecoveryIncident{Since: rec.Busy, Problem: problem}
		}
	}
	if problem == "" {
		if rec.Open != nil && !s.Busy {
			// O que cai logo depois de abrir, e o sistema abre de novo, também é visto de pé por um instante.
			if rec.Open.Tries == 0 || k.up(ctx) == nil {
				rec.close(k.Now().UTC().Truncate(time.Second))
			}
		}
		return rec.news(), k.save(rec)
	}
	if rec.Open == nil || slept && rec.Open.Tries == 0 {
		rec.Open = &protocol.RecoveryIncident{Since: now, Problem: problem}
	}
	if rec.Open.Problem != problem && worse(problem, rec.Open.Problem) { // parado, e agora sem o executável
		rec.Open.Problem = problem
	}
	if wait := rec.wait(problem, now); wait > 0 {
		return rec.news(), k.save(rec)
	}
	k.repair(ctx, &rec, s, problem, now)
	return rec.news(), k.save(rec)
}

// problem: o que está errado, o mais grave primeiro. Vazio: nada.
func (k *Keeper) problem(s Service, now time.Time) string {
	switch {
	case s.Blocked:
		return protocol.RecoveryBlocked
	case !s.Program:
		return protocol.RecoveryNoProgram
	case !s.Installed:
		return protocol.RecoveryNoService
	case s.Busy:
		return ""
	case !s.Enabled:
		return protocol.RecoveryDisabled
	case !s.Running:
		return protocol.RecoveryStopped
	}
	switch a, ok := ReadAlive(k.Dir); {
	case !ok:
	case a.Short >= maxShort && k.Mine != "" && a.Version != k.Mine:
		return protocol.RecoveryUpdate
	case !a.Next.IsZero() && now.After(a.Next.Add(Grace)):
		return protocol.RecoveryHung
	}
	return ""
}

var order = []string{protocol.RecoveryHung, protocol.RecoveryUpdate, protocol.RecoveryStopped, protocol.RecoveryDisabled, protocol.RecoveryNoService, protocol.RecoveryNoProgram, protocol.RecoveryBlocked}

func worse(a, b string) bool { return rank(a) > rank(b) }

func rank(p string) int {
	for i, o := range order {
		if o == p {
			return i
		}
	}
	return -1
}

// wait: quanto falta para agir. 0: agora.
func (r *Record) wait(problem string, now time.Time) time.Duration {
	if now.Sub(r.Last) >= forget || now.Before(r.Last) {
		r.Recent = 0
	}
	first := Grace
	if problem == protocol.RecoveryHung {
		first = hangGrace
	}
	at := r.Open.Since.Add(first)
	if r.Recent > 0 {
		if next := r.Last.Add(tries[min(r.Recent, len(tries)-1)]); next.After(at) {
			at = next
		}
	}
	if problem == protocol.RecoveryNoProgram && !r.Put.IsZero() && !now.Before(r.Put) {
		if next := r.Put.Add(programRetry); next.After(at) {
			at = next
		}
	}
	return max(0, at.Sub(now))
}

// repair faz o que falta, na ordem, e confere.
func (k *Keeper) repair(ctx context.Context, rec *Record, s Service, problem string, now time.Time) {
	in := rec.Open
	if why := k.why(ctx, problem, in.Since); why != "" {
		in.Why = texto.Clip(why, protocol.MaxStateText)
	}
	if problem == protocol.RecoveryBlocked {
		in.Failure = "o serviço foi bloqueado de propósito neste computador"
		in.Tries = max(in.Tries, 1)
		rec.Last, rec.Recent = now, rec.Recent+1
		return
	}
	in.Tries++
	rec.Last, rec.Recent = now, rec.Recent+1
	k.Log("o agente não está funcionando; pondo de volta", "problema", problem, "desde", in.Since, "tentativa", in.Tries, "motivo", in.Why)
	err := func() error {
		swap := problem == protocol.RecoveryUpdate || in.Tries > swapAfter && in.Tries%swapAfter == 1
		if s.Program && swap {
			if v := k.Host.Version(ctx); v != "" && v != k.Mine && k.Mine != "" {
				in.Problem, in.Why = protocol.RecoveryUpdate, fmt.Sprintf("a versão %s não ficou de pé; voltou a %s", v, k.Mine)
				if err := reject(k.Dir, v, now); err != nil {
					return err
				}
			}
			if err := k.Host.Kill(ctx); err != nil {
				return fmt.Errorf("encerrar o agente: %w", err)
			}
		}
		if !s.Program {
			rec.Put = now
		}
		if !s.Program || swap {
			if err := k.Host.PutProgram(ctx); err != nil {
				return fmt.Errorf("pôr o executável de volta: %w", err)
			}
		}
		if !s.Installed {
			if err := k.Host.Create(ctx); err != nil {
				return fmt.Errorf("criar o serviço: %w", err)
			}
		} else if !s.Enabled {
			if err := k.Host.Enable(ctx); err != nil {
				return fmt.Errorf("ligar o serviço com o computador: %w", err)
			}
		}
		if problem == protocol.RecoveryHung {
			if err := k.Host.Kill(ctx); err != nil {
				return fmt.Errorf("encerrar o processo travado: %w", err)
			}
		}
		if err := k.Host.Start(ctx); err != nil {
			return fmt.Errorf("iniciar o serviço: %w", err)
		}
		return k.up(ctx)
	}()
	if err != nil {
		in.Failure = texto.Clip(err.Error(), protocol.MaxStateText)
		k.Log("o agente não voltou", "problema", problem, "erro", err)
		return
	}
	in.Failure = ""
	k.Log("o agente voltou", "problema", problem, "parado", k.Now().Sub(in.Since).Round(time.Minute).String())
	in.Ours = true
	rec.close(k.Now().UTC().Truncate(time.Second))
}

// why: o que o próprio agente anotou ao sair, e o que o sistema registrou.
func (k *Keeper) why(ctx context.Context, problem string, since time.Time) string {
	var l []string
	if a, ok := ReadAlive(k.Dir); ok && rank(problem) >= rank(protocol.RecoveryStopped) {
		if a.Stopped {
			l = append(l, "alguém, ou outro programa, pediu ao sistema para parar o serviço")
		} else {
			l = append(l, "o processo terminou sem ninguém pedir a parada: foi encerrado à força, ou caiu")
		}
	}
	if w := k.Host.Why(ctx, since.Add(-Grace)); w != "" {
		l = append(l, w)
	}
	return strings.Join(l, "; ")
}

// up espera o serviço de pé, e de pé dez segundos depois: o que cai logo não voltou.
func (k *Keeper) up(ctx context.Context) error {
	const step = 5 * time.Second
	good := 0
	for waited := time.Duration(0); waited <= settle && ctx.Err() == nil; waited += step {
		s, err := k.Host.Look(ctx)
		switch {
		case err != nil:
			return err
		case !s.Program:
			return errors.New("o executável foi posto de volta e sumiu de novo; em geral é o antivírus")
		case s.Running:
			if good++; good >= 3 {
				return nil
			}
		default:
			good = 0
		}
		k.Sleep(ctx, step)
	}
	return errors.New("o serviço iniciou e não ficou de pé")
}

func (r *Record) close(at time.Time) {
	if r.Open.Tries > 0 || at.Sub(r.Open.Since) >= Grace { // o que voltou antes de alguém mexer não é notícia
		done := *r.Open
		done.FixedAt = &at
		r.Closed = append(r.Closed, done)
		if n := len(r.Closed); n > maxClosed {
			r.Closed = r.Closed[n-maxClosed:]
		}
	}
	r.Open, r.Sent = nil, nil
}

// news: o que o servidor ainda não sabe. O problema em aberto só depois da primeira tentativa.
func (r *Record) news() []protocol.RecoveryIncident {
	out := append([]protocol.RecoveryIncident(nil), r.Closed...)
	if r.Open != nil && r.Open.Tries > 0 && (r.Sent == nil || *r.Sent != *r.Open) {
		out = append(out, *r.Open)
	}
	return out
}

// Told anota que o servidor recebeu told.
func (k *Keeper) Told(told []protocol.RecoveryIncident) error {
	rec := k.load()
	for _, t := range told {
		if t.FixedAt == nil {
			t := t
			rec.Sent = &t
			continue
		}
		for i, c := range rec.Closed {
			if c.Since.Equal(t.Since) && c.Problem == t.Problem {
				rec.Closed = append(rec.Closed[:i], rec.Closed[i+1:]...)
				break
			}
		}
	}
	return k.save(rec)
}

func (k *Keeper) load() (r Record) {
	if readJSON(filepath.Join(k.Dir, recordFile), &r) != nil {
		return Record{}
	}
	return r
}

func (k *Keeper) save(r Record) error { return writeJSON(filepath.Join(k.Dir, recordFile), r) }

// Alive é o sinal de vida que o agente deixa a cada volta do laço.
type Alive struct {
	At      time.Time `json:"at"`
	Next    time.Time `json:"next,omitzero"` // até quando ele deve dar outro; zero: não se sabe
	Version string    `json:"version"`
	Short   int       `json:"short,omitempty"`   // partidas seguidas desta versão que duraram pouco, sem falar com o servidor
	Stopped bool      `json:"stopped,omitempty"` // saiu porque o sistema pediu, e não porque caiu
}

// Started é o sinal de vida de quem acaba de iniciar.
func Started(dir, version string, now time.Time) error {
	old, ok := ReadAlive(dir)
	a := Alive{At: now, Version: version}
	if ok && old.Version == version && !old.Stopped && now.Sub(old.At) < shortRun {
		a.Short = old.Short + 1
	}
	return WriteAlive(dir, a)
}

// SetOff liga e desliga a recuperação neste computador, como o servidor pediu.
func SetOff(dir string, off bool) error {
	if off {
		return writeJSON(filepath.Join(dir, offFile), struct{}{})
	}
	return remove(filepath.Join(dir, offFile))
}

// Off diz se o servidor a desligou.
func Off(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, offFile))
	return err == nil
}

type rejected struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

func reject(dir, version string, now time.Time) error {
	return writeJSON(filepath.Join(dir, rejectFile), rejected{version, now})
}

// Rejected: a versão não ficou de pé neste computador há pouco, e a anterior voltou.
func Rejected(dir, version string, now time.Time) bool {
	var r rejected
	return readJSON(filepath.Join(dir, rejectFile), &r) == nil && r.Version == version && now.Sub(r.At).Abs() < rejectFor
}

// WriteAlive grava o sinal de vida.
func WriteAlive(dir string, a Alive) error { return writeJSON(filepath.Join(dir, aliveFile), a) }

// ReadAlive lê o último sinal de vida.
func ReadAlive(dir string) (Alive, bool) {
	var a Alive
	err := readJSON(filepath.Join(dir, aliveFile), &a)
	return a, err == nil && !a.At.IsZero()
}

type pause struct {
	Until time.Time `json:"until"`
}

// Pause: até lá, o agente parado fica parado.
func Pause(dir string, until time.Time) error {
	return writeJSON(filepath.Join(dir, pauseFile), pause{until.UTC()})
}

// Resume encerra a pausa.
func Resume(dir string) error { return remove(filepath.Join(dir, pauseFile)) }

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Paused diz se há uma pausa valendo. Uma que passa de MaxPause (o relógio estava errado, ou alguém editou o arquivo) não vale.
func Paused(dir string, now time.Time) (time.Time, bool) {
	var p pause
	if readJSON(filepath.Join(dir, pauseFile), &p) != nil {
		return time.Time{}, false
	}
	return p.Until, now.Before(p.Until) && p.Until.Sub(now) <= MaxPause
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path) // #nosec G304 -- nomes fixos, na pasta de dados do agente
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON troca o arquivo de uma vez, sem esperar o disco: isto é gravado a cada olhada, e perder o último numa queda de energia só recomeça a conta.
func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
