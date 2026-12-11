package applebusiness

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/management"
)

const keyPurpose = "apple-business-key"
const webhookPurpose = "apple-business-webhook"

type Service struct {
	Repo   Repository
	Master []byte
	Now    func() time.Time
	// Factory is an in-process test seam, never configurable through HTTP or SQL.
	Factory  func(Credentials, Options) (*Client, error)
	mu       sync.Mutex
	client   *Client
	revision int64
	wake     chan struct{}
}

func NewService(repo Repository, master []byte) *Service {
	return &Service{Repo: repo, Master: append([]byte(nil), master...), Now: func() time.Time { return time.Now().UTC() }, Factory: NewClient, wake: make(chan struct{}, 1)}
}
func (*Service) ID() management.ProviderID { return management.AppleBusiness }
func (*Service) Capabilities() management.Capabilities {
	return management.Capabilities{Inventory: true, PolicyAssociation: true, UpdateEvidence: true}
}
func (s *Service) Refresh(ctx context.Context) error { return s.Sync(ctx, "scheduler") }
func (s *Service) Ready() bool                       { _, err := machinebox.Public(s.Master); return err == nil }

func (s *Service) SaveConfiguration(ctx context.Context, c Integration, pemKey, webhookSecret []byte, by string) error {
	old, err := s.Repo.Integration(ctx)
	if err != nil {
		return err
	}
	if old.Revision != c.Revision {
		return ErrConflict
	}
	c.SealedKey, c.SealedWebhookSecret = old.SealedKey, old.SealedWebhookSecret
	c.Fingerprint = old.Fingerprint
	c.AuthenticatedAt, c.LastSync, c.NextSync, c.LastError = old.AuthenticatedAt, old.LastSync, old.NextSync, old.LastError
	if len(pemKey) > 0 {
		if !s.Ready() {
			return userError("configure PATCHD_INTEGRATIONS_KEY_FILE para proteger as credenciais")
		}
		key, e := ParsePrivateKey(pemKey)
		if e != nil {
			return e
		}
		pub, _ := machinebox.Public(s.Master)
		c.SealedKey, e = machinebox.Seal(pub, keyPurpose, pemKey)
		if e != nil {
			return userError("não foi possível cifrar a chave")
		}
		c.Fingerprint = KeyFingerprint(key)
		c.AuthenticatedAt = nil
	} else if (c.ClientID != old.ClientID || c.KeyID != old.KeyID) && len(old.SealedKey) > 0 {
		return userError("ao substituir Client ID ou Key ID, informe também a chave PEM correspondente")
	}
	if len(webhookSecret) > 0 {
		if len(webhookSecret) < 32 || len(webhookSecret) > 256 {
			return userError("segredo do webhook deve ter entre 32 e 256 bytes")
		}
		pub, e := machinebox.Public(s.Master)
		if e != nil {
			return userError("chave mestra indisponível")
		}
		c.SealedWebhookSecret, e = machinebox.Seal(pub, webhookPurpose, webhookSecret)
		if e != nil {
			return userError("não foi possível cifrar o segredo do webhook")
		}
	}
	c.HasCredentials = len(c.SealedKey) > 0
	if err = c.Validate(); err != nil {
		return err
	}
	if c.Enabled && !s.Ready() {
		return userError("chave mestra indisponível; configure PATCHD_INTEGRATIONS_KEY_FILE")
	}
	if err = s.Repo.SaveIntegration(ctx, c, c.Revision, by); err != nil {
		return err
	}
	s.mu.Lock()
	s.client = nil
	s.mu.Unlock()
	s.signal()
	return nil
}

func (s *Service) getClient(c Integration) (*Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil && s.revision == c.Revision {
		return s.client, nil
	}
	if !c.Enabled {
		return nil, ErrDisabled
	}
	raw, err := machinebox.Open(s.Master, keyPurpose, c.SealedKey)
	if err != nil {
		return nil, userError("não foi possível abrir a credencial; confira a chave mestra e a rotação")
	}
	defer clear(raw)
	key, err := ParsePrivateKey(raw)
	if err != nil {
		return nil, err
	}
	client, err := s.Factory(Credentials{ClientID: c.ClientID, KeyID: c.KeyID, PrivateKey: key}, Options{Timeout: time.Duration(c.TimeoutSeconds) * time.Second, Concurrent: c.Concurrent})
	if err != nil {
		return nil, err
	}
	s.client, s.revision = client, c.Revision
	return client, nil
}

func (s *Service) TestConnection(ctx context.Context, by string) (map[string]string, error) {
	c, err := s.Repo.Integration(ctx)
	if err != nil {
		return nil, err
	}
	client, err := s.getClient(c)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for kind, e := range client.ValidatePermissions(ctx) {
		if e == nil {
			result[kind] = "leitura permitida"
		} else {
			result[kind] = safeError(e)
		}
	}
	if err = s.Repo.Audit(ctx, Audit{By: by, Operation: "validate_permissions", Result: "read_probes_only"}); err != nil {
		return nil, err
	}
	if writer, ok := s.Repo.(interface {
		RecordAuthentication(context.Context, int64, time.Time) error
	}); ok {
		if at := client.AuthenticatedAt(); !at.IsZero() {
			if err = writer.RecordAuthentication(ctx, c.Revision, at); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

func (s *Service) RequestSync(ctx context.Context, by string) error {
	c, err := s.Repo.Integration(ctx)
	if err != nil {
		return err
	}
	if !c.Enabled {
		return ErrDisabled
	}
	if err = s.Repo.QueueSync(ctx, by); err != nil {
		return err
	}
	s.signal()
	return nil
}
func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run shares the server's cancellation lifecycle. Failed calls never stop the
// inventory/jobs of the other providers. Queued manual work survives a restart.
func (s *Service) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		c, err := s.Repo.Integration(ctx)
		if err == nil && c.Enabled {
			requested, e := s.Repo.SyncRequested(ctx)
			if e == nil && (requested || c.Automatic && (c.NextSync == nil || !s.Now().Before(*c.NextSync))) {
				work, cancel := context.WithTimeout(ctx, 30*time.Minute)
				err = s.Sync(work, "scheduler")
				cancel()
				if err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
					logger.Warn("sincronização Apple Business não concluída", "error", safeError(err))
				}
			}
		}
		if runner, ok := s.Repo.(CampaignRepository); ok {
			work, cancel := context.WithTimeout(ctx, 10*time.Minute)
			err = s.advanceCampaigns(work, runner)
			cancel()
			if err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
				logger.Warn("campanhas Apple Business aguardando", "error", safeError(err))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

func safeError(err error) string {
	if err == nil {
		return ""
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Error()
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "operação interrompida ou timeout"
	}
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrDisabled) || errors.Is(err, ErrReadOnly) || errors.Is(err, ErrBusy) {
		return err.Error()
	}
	return PublicMessage(err)
}

func (s *Service) Sync(ctx context.Context, by string) error {
	return s.Repo.WithAppleLock(ctx, func(ctx context.Context) (result error) {
		c, err := s.Repo.Integration(ctx)
		if err != nil {
			return err
		}
		if !c.Enabled {
			return ErrDisabled
		}
		history, err := s.Repo.SyncHistory(ctx, 100)
		if err != nil {
			return err
		}
		for _, r := range history {
			if r.State == "queued" {
				by = r.By
			}
		}
		run := SyncRun{StartedAt: s.Now(), State: "running", By: by, Errors: []string{}}
		if run.ID, err = s.Repo.StartSync(ctx, run); err != nil {
			return err
		}
		defer func() {
			if result != nil {
				now := s.Now()
				run.FinishedAt = &now
				run.State = "failed"
				run.Errors = append(run.Errors, safeError(result))
				clean, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = s.Repo.FinishSync(clean, run)
			}
		}()
		// A credencial abre depois de a execução estar registrada: a que não abre (chave mestra
		// trocada) vira uma execução com falha, com o motivo no painel e a próxima tentativa
		// adiada, e o "Sincronizar agora" sai da fila (antes, ficava nela e o laço tentava a cada
		// minuto, sem nada no painel).
		client, err := s.getClient(c)
		if err != nil {
			return err
		}
		old, err := s.Repo.Snapshot(ctx)
		if err != nil {
			return err
		}
		snapshot := s.fetchSnapshot(ctx, client, old, &run)
		if !run.OrgComplete && !run.MDMComplete {
			return userError("não foi possível sincronizar nenhum dos inventários Apple")
		}
		finished := s.Now()
		run.FinishedAt = &finished
		auth := client.AuthenticatedAt()
		if !auth.IsZero() {
			run.AuthenticatedAt = &auth
		}
		run.State = "complete"
		if len(run.Errors) > 0 {
			run.State = "partial"
		}
		for i := range snapshot.Devices {
			snapshot.Devices[i].Evaluation = Evaluate(snapshot.Devices[i], c.Policy, finished)
		}
		if err = s.Repo.SaveSnapshot(ctx, snapshot, c.Revision, run); err != nil {
			return err
		}
		return s.Repo.Audit(ctx, Audit{By: by, At: finished, Operation: "sync", Target: fmt.Sprint(run.ID), Result: run.State})
	})
}

func (s *Service) fetchSnapshot(ctx context.Context, client *Client, old Snapshot, run *SyncRun) Snapshot {
	now := s.Now()
	out := old
	byOrg, byMDM := map[string]int{}, map[string]int{}
	for i, d := range out.Devices {
		if d.OrgID != "" {
			byOrg[d.OrgID] = i
		}
		if d.MDMID != "" {
			byMDM[d.MDMID] = i
		}
	}
	errNote := func(phase string, err error) {
		var ae *APIError
		if errors.As(err, &ae) && ae.RetryAfter > 0 {
			at := s.Now().Add(ae.RetryAfter)
			if run.RetryAt == nil || at.After(*run.RetryAt) {
				run.RetryAt = &at
			}
		}
		if len(run.Errors) < 100 {
			run.Errors = append(run.Errors, phase+": "+safeError(err))
		}
	}
	orgs, err := client.OrgDevices(ctx)
	if err != nil {
		errNote("dispositivos da organização", err)
	} else {
		valid := true
		for _, r := range orgs {
			if _, e := attributes[OrgAttributes](r); r.Type != "orgDevices" || e != nil {
				valid = false
			}
		}
		if !valid {
			errNote("dispositivos da organização", userError("resposta inválida"))
		} else {
			run.OrgComplete = true
			present := map[string]bool{}
			for _, r := range orgs {
				a, _ := attributes[OrgAttributes](r)
				present[r.ID] = true
				i, exists := byOrg[r.ID]
				if !exists && NormalizeSerial(a.SerialNumber) != "" {
					candidates := []int{}
					for idx, d := range out.Devices {
						if d.OrgID == "" && d.Conflict == "" && d.Serial == NormalizeSerial(a.SerialNumber) && (d.Family == "" || strings.EqualFold(d.Family, a.ProductFamily)) {
							candidates = append(candidates, idx)
						}
					}
					if len(candidates) == 1 {
						i, exists = candidates[0], true
					}
				}
				if !exists {
					i = len(out.Devices)
					out.Devices = append(out.Devices, Device{ID: identity.NewMachineID(), OrgID: r.ID})
					byOrg[r.ID] = i
					run.New++
				} else {
					run.Updated++
				}
				d := &out.Devices[i]
				d.OrgID = r.ID
				byOrg[r.ID] = i
				d.Org = &a
				serial := NormalizeSerial(a.SerialNumber)
				if d.Serial != "" && serial != "" && d.Serial != serial {
					d.Conflict = "serial da organização mudou; associação deve ser conferida"
				} else {
					d.Serial = serial
				}
				d.Model, d.ModelID, d.Family = a.DeviceModel, a.ProductType, a.ProductFamily
				d.OrgPresent = boolPtr(true)
				d.Source = "apple_business"
				d.SyncedAt = now
				// Warranty is optional. A lack of permission leaves it unknown.
				if d.WarrantyAt == nil || now.Sub(*d.WarrantyAt) >= 24*time.Hour {
					if coverage, e := client.Warranty(ctx, r.ID); e == nil {
						d.Warranty = coverage
						d.WarrantyAt = &now
					} else {
						var ae *APIError
						if !errors.As(e, &ae) || ae.Status != 403 && ae.Status != 404 {
							errNote("garantia "+r.ID, e)
						}
					}
				}
			}
			for i := range out.Devices {
				d := &out.Devices[i]
				if d.OrgID != "" && !present[d.OrgID] {
					d.OrgPresent = boolPtr(false)
					d.SyncedAt = now
				}
				if d.OrgID == "" && d.Source == "patchd_agent" {
					d.OrgPresent = boolPtr(false)
				}
			}
		}
	}
	serials := func() map[string][]int {
		m := map[string][]int{}
		for i, d := range out.Devices {
			if d.Serial != "" {
				m[d.Serial] = append(m[d.Serial], i)
			}
		}
		return m
	}
	bySerial := serials()
	for _, indices := range bySerial {
		if len(indices) > 1 {
			for _, i := range indices {
				out.Devices[i].Conflict = "número de série duplicado nas fontes Apple; associação manual necessária"
			}
		}
	}
	mdms, err := client.MDMDevices(ctx)
	if err != nil {
		errNote("dispositivos com MDM", err)
	} else {
		valid := true
		for _, r := range mdms {
			if _, e := attributes[MDMAttributes](r); r.Type != "mdmDevices" || e != nil {
				valid = false
			}
		}
		if !valid {
			errNote("dispositivos com MDM", userError("resposta inválida"))
		} else {
			run.MDMComplete = true
			present := map[string]bool{}
			for _, r := range mdms {
				present[r.ID] = true
			}
			for _, r := range mdms {
				a, _ := attributes[MDMAttributes](r)
				serial := NormalizeSerial(a.SerialNumber)
				present[r.ID] = true
				i, exists := byMDM[r.ID]
				if !exists && serial != "" && len(bySerial[serial]) == 1 {
					candidate := bySerial[serial][0]
					d := out.Devices[candidate]
					if (d.MDMID == "" || !present[d.MDMID]) && (d.Family == "" || strings.EqualFold(d.Family, a.ProductFamily)) {
						i, exists = candidate, true
					}
				}
				if !exists {
					i = len(out.Devices)
					out.Devices = append(out.Devices, Device{ID: identity.NewMachineID()})
					run.New++
				}
				d := &out.Devices[i]
				d.MDMID = r.ID
				byMDM[r.ID] = i
				d.Managed = boolPtr(true)
				d.Name = a.DeviceName
				d.Source = "apple_business"
				d.SyncedAt = now
				if d.Serial != "" && serial != "" && d.Serial != serial {
					d.Conflict = "serial do MDM diverge da organização"
				} else if d.Serial == "" {
					d.Serial = serial
				}
				if d.Family == "" {
					d.Family = a.ProductFamily
				}
				raw, e := client.Details(ctx, r.ID)
				if e != nil {
					errNote("detalhes "+r.ID, e)
					continue
				}
				details, e := attributes[DetailAttributes](raw)
				if e != nil {
					errNote("detalhes "+r.ID, e)
					continue
				}
				if v := NormalizeSerial(details.SerialNumber); v != "" && v != d.Serial {
					d.Conflict = "serial dos detalhes MDM diverge do inventário"
					continue
				}
				d.Details = &details
				d.DetailsAt = &now
				d.Platform = details.Platform
				if d.Model == "" {
					d.Model = details.DeviceModel
				}
				if details.DeviceName != "" {
					d.Name = details.DeviceName
				}
			}
			for i := range out.Devices {
				d := &out.Devices[i]
				if d.MDMID != "" && !present[d.MDMID] {
					d.Managed = boolPtr(false)
					d.SyncedAt = now
				}
				if d.MDMID == "" && d.Source == "patchd_agent" {
					d.Managed = boolPtr(false)
				}
			}
		}
	}
	bySerial = serials()
	for _, indices := range bySerial {
		if len(indices) > 1 {
			for _, i := range indices {
				out.Devices[i].Conflict = "número de série duplicado nas fontes Apple; associação manual necessária"
			}
		}
	}
	configs, err := client.Configurations(ctx)
	if err != nil {
		errNote("configurações", err)
	} else {
		valid := true
		for _, r := range configs {
			if _, e := attributes[ConfigurationAttributes](r); r.Type != "configurations" || e != nil {
				valid = false
			}
		}
		if valid {
			out.Configurations = configs
			run.ConfigurationsComplete = true
		} else {
			errNote("configurações", userError("resposta de configurações inválida"))
		}
	}
	resources, err := client.Blueprints(ctx)
	if err != nil {
		errNote("Blueprints", err)
	} else {
		oldBP := map[string]Blueprint{}
		for _, b := range old.Blueprints {
			oldBP[b.ID] = b
		}
		all := true
		var blueprints []Blueprint
		for _, r := range resources {
			a, e := attributes[BlueprintAttributes](r)
			if e != nil || r.Type != "blueprints" {
				all = false
				errNote("Blueprint", userError("resposta inválida"))
				continue
			}
			b := oldBP[r.ID]
			b.Present = true
			b.ID, b.Attributes, b.SyncedAt = r.ID, a, now
			b.RelationsComplete = false
			members := map[string][]Resource{}
			complete := true
			for _, kind := range []string{"orgDevices", "configurations", "apps", "packages"} {
				items, e := client.BlueprintMembers(ctx, r.ID, kind)
				if e != nil {
					complete = false
					errNote("Blueprint "+r.ID+" / "+kind, e)
				} else {
					members[kind] = items
				}
			}
			if complete {
				b.RelationsComplete = true
				b.DeviceIDs = []string{}
				for _, m := range members["orgDevices"] {
					b.DeviceIDs = append(b.DeviceIDs, m.ID)
				}
				b.Configurations, b.Apps, b.Packages = members["configurations"], members["apps"], members["packages"]
			}
			all = all && complete
			blueprints = append(blueprints, b)
		}
		if all || len(blueprints) == len(resources) {
			out.Blueprints = blueprints
		}
		run.BlueprintsComplete = all
	}
	for i := range out.Devices {
		d := &out.Devices[i]
		if d.Serial == "" {
			d.Conflict = "a Apple não informou um número de série utilizável"
		}
		if run.BlueprintsComplete {
			d.BlueprintIDs = []string{}
			for _, b := range out.Blueprints {
				if slices.Contains(b.DeviceIDs, d.OrgID) {
					d.BlueprintIDs = append(d.BlueprintIDs, b.ID)
				}
			}
		}
	}
	return out
}

func boolPtr(b bool) *bool { return &b }
