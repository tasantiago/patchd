package localadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

const (
	switchFile = "admin-local-ligada.json"
	// switchEvery: de quanto em quanto o prazo é conferido.
	switchEvery = 10 * time.Second
	// clockBack: o relógio que voltou mais que isto acabou com o prazo (voltar o relógio não o estica).
	clockBack = 5 * time.Minute
)

// turned: a conta que o patchd ligou, e até quando.
type turned struct {
	JobID   int64     `json:"job_id"`
	Account string    `json:"account"`
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
}

type switchState struct {
	Rotated int64   `json:"rotated"` // a última guarda cuja senha foi posta: um pedido de ligar mais antigo chegou tarde
	On      *turned `json:"on,omitempty"`
}

// Switch liga a conta de fábrica do Windows durante um atendimento e a desliga depois. Só desliga a que ele mesmo ligou. O prazo fica num
// arquivo do agente, gravado antes de ligar: vale depois de reiniciar e sem o servidor.
type Switch struct {
	dir     string
	refusal func() string
	account func() (name string, off bool, err error)
	turn    func(on bool) error
	now     func() time.Time
	warn    func(msg string, args ...any)
	Changed func() // a conta foi ligada ou desligada

	mu sync.Mutex
	st switchState
}

func newSwitch(dir string, warn func(string, ...any)) *Switch {
	s := &Switch{dir: dir, now: time.Now, warn: warn}
	raw, err := os.ReadFile(s.path()) // #nosec G304 -- a pasta de dados do próprio agente
	if err == nil {
		err = json.Unmarshal(raw, &s.st)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		warn("administrador local ligado para o atendimento: ler o estado", "error", err)
	}
	return s
}

func (s *Switch) path() string { return filepath.Join(s.dir, switchFile) }

func (s *Switch) save() error {
	raw, err := json.Marshal(s.st)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(s.path(), raw)
}

func (s *Switch) changed() {
	if s.Changed != nil {
		s.Changed()
	}
}

// TurnOn atende o job.
func (s *Switch) TurnOn(_ context.Context, jobID int64, p jobs.LocalAdminOnParams) (string, error) {
	if err := p.Validate(); err != nil {
		return "", refuse("%s", err)
	}
	if why := s.refusal(); why != "" {
		return "", refuse("%s", why)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Guard < s.st.Rotated {
		return "", refuse("a senha já foi trocada: exiba a de agora")
	}
	name, off, err := s.account()
	if err != nil {
		return "", err
	}
	before := s.st.On
	if before == nil && !off { // desligá-la depois mudaria o que a instituição escolheu
		return jobs.LocalAdminWasOn + ", e continua assim", nil
	}
	now := s.now().UTC()
	on := turned{JobID: jobID, Account: name, Since: now, Until: now.Add(time.Duration(p.Seconds) * time.Second)}
	if before != nil && before.Until.Before(on.Until) { // pedir de novo não estica o prazo
		on.Since, on.Until = before.Since, before.Until
	}
	s.st.On = &on
	if err := s.save(); err != nil {
		s.st.On = before
		return "", fmt.Errorf("gravar o prazo: %w", err)
	}
	if off {
		err := s.turn(true)
		if err == nil {
			if _, still, cerr := s.account(); cerr == nil && still {
				err = errors.New("o Windows aceitou, mas a conta continua desligada: pode haver uma política que a desliga")
			}
		}
		if err != nil { // na dúvida, a anotação fica, e o prazo a desliga
			if _, still, cerr := s.account(); cerr == nil && still {
				s.st.On = nil
				err = errors.Join(err, s.save())
			}
			return "", err
		}
		s.changed()
	}
	return fmt.Sprintf("conta %s ligada, até a troca da senha ou por %d segundos", name, int(on.Until.Sub(now)/time.Second)), nil
}

// Rotating: a senha da guarda guard vai ser posta agora. was: o patchd tinha ligado a conta. O que falhar fica para o Tick.
func (s *Switch) Rotating(guard int64) (was bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Rotated = max(s.st.Rotated, guard)
	if s.st.On == nil {
		if err := s.save(); err != nil { // sem a anotação, um pedido de ligar atrasado passaria; o prazo dele ainda vale
			s.warn("administrador local ligado para o atendimento: gravar o estado", "error", err)
		}
		return false, nil
	}
	return true, s.off()
}

// Off desliga agora a conta que o patchd ligou: o agente vai ser desinstalado, e ninguém mais conferiria o prazo.
func (s *Switch) Off() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.On == nil {
		return nil
	}
	return s.off()
}

// off desliga a conta e só então esquece que a ligou.
func (s *Switch) off() error {
	_, off, err := s.account()
	if err != nil {
		return err
	}
	if !off {
		if err := s.turn(false); err != nil {
			return err
		}
		s.changed()
	}
	s.st.On = nil
	return s.save()
}

// Tick desliga a conta cujo prazo acabou. O que falhar fica para a próxima.
func (s *Switch) Tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	on, now := s.st.On, s.now()
	if on == nil || now.Before(on.Until) && !now.Before(on.Since.Add(-clockBack)) {
		return
	}
	if err := s.off(); err != nil {
		s.warn("administrador local ligado para o atendimento: não desligou; tento de novo", "conta", on.Account, "error", err)
		return
	}
	s.warn("administrador local ligado para o atendimento: o prazo acabou, e a conta foi desligada", "conta", on.Account)
}

// Run confere o prazo até ctx acabar.
func (s *Switch) Run(ctx context.Context) {
	t := time.NewTicker(switchEvery)
	defer t.Stop()
	for {
		s.Tick()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
