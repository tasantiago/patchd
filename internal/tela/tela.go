// Package tela guarda as sessões da Tela remota no servidor (docs/tela-remota.md): o último
// quadro de cada uma, a fila de cliques e teclas para o agente, os prazos e os limites. Tudo
// na memória do processo: nada da tela das pessoas vai para o banco ou para o disco.
package tela

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Os estados da sessão.
const (
	StateWaiting = "aguardando" // o job saiu; a máquina ainda não respondeu (ou a pessoa ainda não aceitou)
	StateActive  = "ativa"
	StateRefused = "recusada"
	StateEnded   = "encerrada"
	StateError   = "erro"
)

// Limites.
const (
	// PerAdmin: sessões abertas ao mesmo tempo por admin.
	PerAdmin = 3
	// maxInputs: a fila de entradas para o agente (um admin não enche a memória clicando).
	maxInputs = 64
	// WaitFor: o tempo para a máquina pegar o job e a pessoa responder (o job vale 10 min, a
	// pergunta 1 min).
	WaitFor = 12 * time.Minute
	// AgentSilence: o agente que some por esse tempo encerra a sessão.
	AgentSilence = 30 * time.Second
	// ViewerSilence: sem ninguém olhando (nem o vídeo nem a página) por esse tempo, encerra.
	ViewerSilence = 2 * time.Minute
	// keepEnded: a sessão encerrada fica para a página mostrar como acabou.
	keepEnded = 10 * time.Minute
)

// Os erros.
var (
	ErrNotFound    = errors.New("sessão da tela não encontrada")
	ErrMachineBusy = errors.New("a máquina já tem uma sessão da tela aberta")
	ErrAdminLimit  = errors.New("limite de sessões da tela abertas por admin")
	ErrNotActive   = errors.New("a sessão não está ativa")
	ErrViewOnly    = errors.New("a sessão é só para ver")
	ErrQueueFull   = errors.New("cliques demais esperando a máquina")
	ErrNoFrame     = errors.New("ainda não chegou nenhum quadro")
)

// Info: a foto de uma sessão (para a página e a auditoria).
type Info struct {
	ID, MachineID, Admin, Reason string
	// Source e Remote: de onde o admin entrou (para a auditoria do fim).
	Source, Remote               string
	Control                      bool
	Width                        int
	Created, Until               time.Time
	JobID                        int64
	Exception                    int64  // a exceção com que foi pedida (docs/excecoes.md); 0: a pergunta vai para a tela
	Unasked                      string // a conta com que abriu sem a pergunta; vazio: a pessoa aceitou
	Talk                         int64  // a conversa em que foi pedida (docs/conversa.md); 0: nenhuma
	State, Detail                string
	Started, Ended               time.Time // zero: ainda não
	EndedBy                      string    // "admin", "supervisor", "pessoa", "prazo", "agente", "visualizador", "maquina"
	FrameW, FrameH               int
	ScreenW, ScreenH             int
	Seq                          uint64
	Clicks, Keys, Chars, Scrolls int
}

// Open: a sessão ainda pode ficar ativa (aguardando ou ativa).
func (i Info) Open() bool { return i.State == StateWaiting || i.State == StateActive }

type session struct {
	Info
	frame      []byte
	inputs     []protocol.ScreenInput
	lastAgent  time.Time
	lastViewer time.Time
	changed    chan struct{} // fechado (e trocado) a cada mudança
}

func (s *session) bump() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Hub: as sessões.
type Hub struct {
	mu       sync.Mutex
	sessions map[string]*session
	// Now: o relógio (os testes trocam).
	Now func() time.Time
	// OnEnd: chamado uma vez quando a sessão termina (fora da trava), para a auditoria.
	OnEnd func(Info)
}

// New cria o hub.
func New() *Hub { return &Hub{sessions: map[string]*session{}, Now: time.Now} }

func (h *Hub) now() time.Time { return h.Now() }

// NewID: 128 bits aleatórios em hexadecimal.
func NewID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Request: o pedido de sessão.
type Request struct {
	MachineID, Admin, Reason string
	Source, Remote           string
	Control                  bool
	Duration                 time.Duration
	Width                    int
	Talk                     int64
	Exception                int64
}

// Create abre a sessão (aguardando a máquina).
func (h *Hub) Create(r Request) (Info, error) {
	id, err := NewID()
	if err != nil {
		return Info{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, s := range h.sessions {
		if !s.Open() {
			continue
		}
		if s.MachineID == r.MachineID {
			return Info{}, ErrMachineBusy
		}
		if s.Admin == r.Admin {
			n++
		}
	}
	if n >= PerAdmin {
		return Info{}, ErrAdminLimit
	}
	now := h.now()
	s := &session{Info: Info{ID: id, MachineID: r.MachineID, Admin: r.Admin, Reason: r.Reason, Source: r.Source, Remote: r.Remote, Control: r.Control, Width: r.Width, Talk: r.Talk, Exception: r.Exception,
		Created: now, Until: now.Add(r.Duration), State: StateWaiting}, lastViewer: now, changed: make(chan struct{})}
	h.sessions[id] = s
	return s.Info, nil
}

// SetJob anota o job da sessão.
func (h *Hub) SetJob(id string, job int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.sessions[id]; s != nil {
		s.JobID = job
	}
}

// Get devolve a foto da sessão.
func (h *Hub) Get(id string) (Info, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[id]
	if s == nil {
		return Info{}, false
	}
	return s.Info, true
}

// ForMachine: a sessão aberta da máquina, se houver.
func (h *Hub) ForMachine(machineID string) (Info, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.sessions {
		if s.MachineID == machineID && s.Open() {
			return s.Info, true
		}
	}
	return Info{}, false
}

// Open: as sessões abertas agora (aguardando ou ativas), das mais antigas para as mais novas.
func (h *Hub) Open() []Info {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Info
	for _, s := range h.sessions {
		if s.Open() {
			out = append(out, s.Info)
		}
	}
	slices.SortFunc(out, func(a, b Info) int { return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID)) })
	return out
}

// Update: o que o agente manda.
type Update struct {
	State, Detail    string
	Frame            []byte // nil: sem quadro novo
	FrameW, FrameH   int
	ScreenW, ScreenH int
}

// Agent recebe o envio do agente e devolve o que ele deve fazer. Sem quadro novo e sem
// entrada na fila, segura por até hold esperando um clique (a resposta rápida com a tela parada).
func (h *Hub) Agent(ctx context.Context, id, machineID string, up Update, hold time.Duration) (protocol.ScreenReply, error) {
	h.mu.Lock()
	s := h.sessions[id]
	if s == nil || s.MachineID != machineID {
		h.mu.Unlock()
		return protocol.ScreenReply{}, ErrNotFound
	}
	if !s.Open() {
		reply := protocol.ScreenReply{End: true, Reason: s.Detail}
		h.mu.Unlock()
		return reply, nil
	}
	now := h.now()
	s.lastAgent = now
	var ended *Info
	switch up.State {
	case protocol.ScreenStateActive:
		if s.State == StateWaiting {
			s.State, s.Started, s.lastViewer = StateActive, now, now
			if account, ok := strings.CutPrefix(up.Detail, protocol.ScreenUnasked); ok && s.Exception > 0 {
				s.Unasked = account
			}
			s.bump()
		}
		if up.Frame != nil {
			s.frame, s.FrameW, s.FrameH, s.ScreenW, s.ScreenH = up.Frame, up.FrameW, up.FrameH, up.ScreenW, up.ScreenH
			s.Seq++
			s.bump()
		}
	case protocol.ScreenStateRefused:
		ended = h.endLocked(s, StateRefused, "pessoa", detailOr(up.Detail, "quem está na máquina não aceitou"))
	case protocol.ScreenStateEnded:
		ended = h.endLocked(s, StateEnded, "pessoa", detailOr(up.Detail, "quem está na máquina encerrou"))
	default:
		ended = h.endLocked(s, StateError, "maquina", detailOr(up.Detail, "a máquina não conseguiu abrir a tela"))
	}
	if ended != nil {
		h.mu.Unlock()
		h.ended(*ended)
		return protocol.ScreenReply{End: true, Reason: ended.Detail}, nil
	}
	if len(s.inputs) == 0 && up.Frame == nil && hold > 0 {
		ch := s.changed
		h.mu.Unlock()
		t := time.NewTimer(hold)
		select {
		case <-ch:
		case <-t.C:
		case <-ctx.Done():
		}
		t.Stop()
		h.mu.Lock()
	}
	reply := protocol.ScreenReply{Inputs: s.inputs}
	s.inputs = nil
	if !s.Open() {
		reply = protocol.ScreenReply{End: true, Reason: s.Detail}
	}
	h.mu.Unlock()
	return reply, nil
}

func detailOr(d, def string) string {
	if d == "" {
		return def
	}
	return d
}

// Frame espera um quadro depois de after (ou o fim, ou ctx). Conta como alguém olhando.
func (h *Hub) Frame(ctx context.Context, id, admin string, after uint64) (frame []byte, seq uint64, open bool, err error) {
	for {
		h.mu.Lock()
		s := h.sessions[id]
		if s == nil || s.Admin != admin {
			h.mu.Unlock()
			return nil, 0, false, ErrNotFound
		}
		s.lastViewer = h.now()
		if s.Seq > after && s.frame != nil {
			f, q, o := s.frame, s.Seq, s.Open()
			h.mu.Unlock()
			return f, q, o, nil
		}
		if !s.Open() {
			h.mu.Unlock()
			return nil, s.Seq, false, nil
		}
		ch := s.changed
		h.mu.Unlock()
		t := time.NewTimer(20 * time.Second) // volta de tempos em tempos para marcar que alguém olha
		select {
		case <-ch:
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return nil, after, true, ctx.Err()
		}
		t.Stop()
	}
}

// Touch marca que alguém olha a página da sessão.
func (h *Hub) Touch(id, admin string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.sessions[id]; s != nil && s.Admin == admin {
		s.lastViewer = h.now()
	}
}

// Click põe um clique na fila; x e y estão em pixels do quadro (o que o navegador mostra) e
// viram pixels da tela de verdade aqui.
func (h *Hub) Click(id, admin string, x, y int, button string) error {
	return h.input(id, admin, func(s *session) (protocol.ScreenInput, error) {
		if s.FrameW == 0 || s.FrameH == 0 || s.ScreenW == 0 || s.ScreenH == 0 {
			return protocol.ScreenInput{}, ErrNoFrame
		}
		x, y = min(max(x, 0), s.FrameW-1), min(max(y, 0), s.FrameH-1)
		s.Clicks++
		return protocol.ScreenInput{Kind: protocol.ScreenClick, X: x * s.ScreenW / s.FrameW, Y: y * s.ScreenH / s.FrameH, Button: button}, nil
	})
}

// Key põe uma tecla na fila.
func (h *Hub) Key(id, admin, key string) error {
	return h.input(id, admin, func(s *session) (protocol.ScreenInput, error) {
		s.Keys++
		return protocol.ScreenInput{Kind: protocol.ScreenKey, Key: key}, nil
	})
}

// Text põe um texto na fila (a contagem de caracteres vai para a auditoria; o texto, não).
func (h *Hub) Text(id, admin, text string) error {
	return h.input(id, admin, func(s *session) (protocol.ScreenInput, error) {
		s.Chars += len([]rune(text))
		return protocol.ScreenInput{Kind: protocol.ScreenText, Text: text}, nil
	})
}

// Scroll põe uma rolagem na fila.
func (h *Hub) Scroll(id, admin string, delta int) error {
	return h.input(id, admin, func(s *session) (protocol.ScreenInput, error) {
		s.Scrolls++
		return protocol.ScreenInput{Kind: protocol.ScreenScroll, Delta: delta}, nil
	})
}

func (h *Hub) input(id, admin string, build func(*session) (protocol.ScreenInput, error)) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[id]
	switch {
	case s == nil || s.Admin != admin:
		return ErrNotFound
	case s.State != StateActive:
		return ErrNotActive
	case !s.Control:
		return ErrViewOnly
	case len(s.inputs) >= maxInputs:
		return ErrQueueFull
	}
	before := s.Info
	in, err := build(s)
	if err == nil {
		err = in.Check()
	}
	if err != nil {
		s.Info = before // a contagem não conta o que não foi
		return err
	}
	s.inputs = append(s.inputs, in)
	s.lastViewer = h.now()
	s.bump()
	return nil
}

// End encerra pelo admin (ou pelo servidor: by e detail dizem).
func (h *Hub) End(id, admin, by, detail string) error {
	h.mu.Lock()
	s := h.sessions[id]
	if s == nil || (admin != "" && s.Admin != admin) {
		h.mu.Unlock()
		return ErrNotFound
	}
	if !s.Open() {
		h.mu.Unlock()
		return nil
	}
	i := h.endLocked(s, StateEnded, by, detail)
	h.mu.Unlock()
	h.ended(*i)
	return nil
}

// endLocked fecha a sessão (com a trava); o chamador chama ended depois de soltar.
func (h *Hub) endLocked(s *session, state, by, detail string) *Info {
	if !s.Open() {
		return nil
	}
	s.State, s.EndedBy, s.Detail, s.Ended = state, by, detail, h.now()
	s.inputs = nil
	s.bump()
	i := s.Info
	return &i
}

func (h *Hub) ended(i Info) {
	if h.OnEnd != nil {
		h.OnEnd(i)
	}
}

// Sweep encerra as sessões vencidas e esquece as encerradas há tempo.
func (h *Hub) Sweep() {
	h.mu.Lock()
	now := h.now()
	var done []Info
	for id, s := range h.sessions {
		var i *Info
		switch {
		case !s.Open():
			if now.Sub(s.Ended) > keepEnded {
				delete(h.sessions, id)
			}
			continue
		case !now.Before(s.Until):
			i = h.endLocked(s, StateEnded, "prazo", "o prazo da sessão acabou")
		case s.State == StateWaiting && now.Sub(s.Created) > WaitFor:
			i = h.endLocked(s, StateError, "maquina", "a máquina não respondeu (desligada, sem o canal em tempo real ou agente antigo)")
		case s.State == StateActive && now.Sub(s.lastAgent) > AgentSilence:
			i = h.endLocked(s, StateError, "agente", "a máquina parou de mandar a tela")
		case now.Sub(s.lastViewer) > ViewerSilence:
			i = h.endLocked(s, StateEnded, "visualizador", "ninguém olhando a sessão por 2 minutos")
		}
		if i != nil {
			done = append(done, *i)
		}
	}
	h.mu.Unlock()
	for _, i := range done {
		h.ended(i)
	}
}

// Run varre a cada 5 segundos até ctx acabar; no fim, encerra todas (o servidor parando).
func (h *Hub) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			h.mu.Lock()
			var done []Info
			for _, s := range h.sessions {
				if i := h.endLocked(s, StateEnded, "servidor", "o servidor foi reiniciado"); i != nil {
					done = append(done, *i)
				}
			}
			h.mu.Unlock()
			for _, i := range done {
				h.ended(i)
			}
			return
		case <-t.C:
			h.Sweep()
		}
	}
}
