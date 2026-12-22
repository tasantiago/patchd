package visionone

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/machinebox"
)

// LockKey: a trava da sincronização (um servidor por vez).
const LockKey int64 = 7_243_042_040

// tokenPurpose: a finalidade do envelope do token (não abre com a chave de outro segredo).
const tokenPurpose = "visionone-token"

// Store: o que o serviço lê e grava (store.Postgres).
type Store interface {
	VisionOneConfig(ctx context.Context) (Config, error)
	SaveVisionOneConfig(ctx context.Context, enabled bool, region string, interval int, sealed []byte, by string) error
	ClearVisionOneToken(ctx context.Context, by string) error
	RequestVisionOneSync(ctx context.Context) error
	SaveVisionOneSync(ctx context.Context, s SyncResult) error
	WithAdvisoryLock(ctx context.Context, key int64, fn func(context.Context) error) (bool, error)
}

// Service guarda o token selado, testa a conexão e sincroniza.
type Service struct {
	Store  Store
	Master []byte // a chave mestra das integrações (PATCHD_INTEGRATIONS_KEY_FILE)
	// MasterProblem: por que a chave mestra não carregou (sem o conteúdo), para o painel.
	MasterProblem string
	Machines      func(context.Context) ([]Machine, error)
	HTTP          *http.Client
	BaseURL       string // testes
	Now           func() time.Time
	Wait          func(context.Context, time.Duration) error
}

// ErrNoMaster: sem a chave mestra das integrações, o token não se guarda nem se abre.
var ErrNoMaster = errors.New("a chave mestra das integrações (PATCHD_INTEGRATIONS_KEY_FILE) não está configurada ou é inválida")

// ErrStorage: o banco falhou. A causa vai para o log, nunca para a tela.
var ErrStorage = errors.New("a configuração do Vision One não pôde ser lida ou gravada")

// ErrNotConfigured: a sincronização pedida antes da primeira configuração.
var ErrNotConfigured = errors.New("integração Vision One ainda não configurada")

// storage marca o erro do banco.
func storage(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrStorage, err)
}

// noMaster: o erro com o motivo, quando se sabe.
func (s *Service) noMaster() error {
	if s.MasterProblem != "" {
		return fmt.Errorf("%w: %s", ErrNoMaster, s.MasterProblem)
	}
	return ErrNoMaster
}

// Ready: a chave mestra está pronta.
func (s *Service) Ready() bool { _, err := machinebox.Public(s.Master); return err == nil }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}

// Save grava a configuração; token vazio mantém o guardado. O token é selado aqui e não
// volta para lugar nenhum.
func (s *Service) Save(ctx context.Context, enabled bool, region string, interval int, token, by string) error {
	if _, ok := RegionByID(region); !ok || interval < 1 || interval > 168 {
		return errors.New("escolha a região e um intervalo de 1 a 168 horas")
	}
	var sealed []byte
	if token = strings.TrimSpace(token); token != "" {
		if _, err := NewClient(region, token, Options{BaseURL: s.BaseURL}); err != nil {
			return err
		}
		pub, err := machinebox.Public(s.Master)
		if err != nil {
			return s.noMaster()
		}
		if sealed, err = machinebox.Seal(pub, tokenPurpose, []byte(token)); err != nil {
			return err
		}
	}
	if enabled {
		c, err := s.Store.VisionOneConfig(ctx)
		if err != nil {
			return storage(err)
		}
		if !c.HasToken && sealed == nil {
			return errors.New("informe o token da API para ligar a integração")
		}
	}
	return storage(s.Store.SaveVisionOneConfig(ctx, enabled, region, interval, sealed, by))
}

// client: o cliente com o token guardado.
func (s *Service) client(c Config) (*Client, error) {
	if !c.HasToken {
		return nil, errors.New("sem token da API guardado")
	}
	if !s.Ready() {
		return nil, s.noMaster()
	}
	raw, err := machinebox.Open(s.Master, tokenPurpose, c.SealedToken)
	if err != nil {
		return nil, errors.New("o token guardado não abre com a chave mestra atual (a chave foi trocada?): cole o token de novo")
	}
	defer clear(raw)
	return NewClient(c.Region, string(raw), Options{HTTP: s.HTTP, BaseURL: s.BaseURL, Wait: s.Wait})
}

// Test confere o token guardado com uma consulta leve.
func (s *Service) Test(ctx context.Context) error {
	c, err := s.Store.VisionOneConfig(ctx)
	if err != nil {
		return storage(err)
	}
	cl, err := s.client(c)
	if err != nil {
		return err
	}
	return cl.Test(ctx)
}

// Sync lê as três seções e grava o retrato das que deram certo.
func (s *Service) Sync(ctx context.Context) (Status, error) {
	c, err := s.Store.VisionOneConfig(ctx)
	if err != nil {
		return Status{}, err
	}
	cl, err := s.client(c)
	if err != nil {
		return Status{}, err
	}
	ms, err := s.Machines(ctx)
	if err != nil {
		return Status{}, err
	}
	m := NewMatcher(ms)
	res := SyncResult{Status: Status{Started: s.now()}}
	fail := func(sec *Section, err error) { sec.Error = err.Error() }
	if eps, err := cl.Endpoints(ctx); err != nil {
		fail(&res.Status.Endpoints, err)
	} else {
		names := make([]string, 0, len(eps))
		for _, e := range eps {
			names = append(names, RowOf(e).Name)
		}
		m.CountNames(names) // vale também para as CVEs e o risco, lidos depois
		res.Endpoints = make([]EndpointRow, 0, len(eps))
		for _, e := range eps {
			r := RowOf(e)
			if r.AgentGUID == "" {
				continue
			}
			r.MachineID, r.Via = m.Match(r.Name, r.IPs)
			if r.MachineID != "" {
				res.Status.Endpoints.Matched++
			}
			res.Endpoints = append(res.Endpoints, r)
		}
		res.Status.Endpoints.OK, res.Status.Endpoints.Count = true, len(res.Endpoints)
	}
	if devs, err := cl.VulnerableDevices(ctx); err != nil {
		fail(&res.Status.CVEs, err)
	} else {
		res.CVEs = CVERowsOf(devs, m)
		if res.CVEs == nil {
			res.CVEs = []CVERow{}
		}
		res.Status.CVEs.OK, res.Status.CVEs.Count = true, len(res.CVEs)
		for _, d := range devs {
			if id, _ := m.Match(d.DeviceName, d.IP); id != "" {
				res.Status.CVEs.Matched++
			}
		}
	}
	if risk, err := cl.HighRiskDevices(ctx); err != nil {
		fail(&res.Status.Risk, err)
	} else {
		res.Risk = make([]RiskRow, 0, len(risk))
		for _, d := range risk {
			r := RiskRow{DeviceID: d.ID, DeviceName: d.DeviceName, OS: d.OS, Score: d.RiskScore}
			r.MachineID, r.Via = m.Match(d.DeviceName, d.IP)
			if r.MachineID != "" {
				res.Status.Risk.Matched++
			}
			res.Risk = append(res.Risk, r)
		}
		res.Status.Risk.OK, res.Status.Risk.Count = true, len(res.Risk)
	}
	res.Status.Finished = s.now()
	return res.Status, s.Store.SaveVisionOneSync(ctx, res)
}

// due: a sincronização está pedida ou vencida.
func (s *Service) due(c Config) bool {
	if !c.Enabled || !c.HasToken {
		return false
	}
	if c.SyncRequested != nil || c.LastSync == nil {
		return true
	}
	return s.now().Sub(*c.LastSync) >= time.Duration(c.IntervalHours)*time.Hour
}

// Run confere a cada minuto se é hora de sincronizar (pedida no painel ou vencida), com a
// trava: um servidor por vez.
func (s *Service) Run(ctx context.Context, logger *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if c, err := s.Store.VisionOneConfig(ctx); err == nil && s.due(c) && s.Ready() {
			_, _ = s.Store.WithAdvisoryLock(ctx, LockKey, func(lctx context.Context) error {
				// De novo dentro da trava: outro servidor pode ter acabado de sincronizar.
				if c, err := s.Store.VisionOneConfig(lctx); err != nil || !s.due(c) {
					return err
				}
				work, cancel := context.WithTimeout(lctx, 30*time.Minute)
				defer cancel()
				st, err := s.Sync(work)
				switch {
				case err != nil:
					// Grava a falha: o pedido sai e a próxima tentativa fica para o intervalo.
					now := s.now()
					if e := s.Store.SaveVisionOneSync(lctx, SyncResult{Status: Status{Started: now, Finished: now, Error: err.Error()}}); e != nil {
						logger.Warn("Vision One: falha não gravada", "error", e)
					}
					logger.Warn("Vision One: sincronização não feita", "error", err)
				default:
					logger.Info("Vision One: sincronizado", "endpoints", st.Endpoints.Count, "cves", st.CVEs.Count, "risco", st.Risk.Count,
						"erro_endpoints", st.Endpoints.Error, "erro_cves", st.CVEs.Error, "erro_risco", st.Risk.Error)
				}
				return nil
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
