package applebusiness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/campaign"
)

type CampaignSpec struct {
	Name           string    `json:"name"`
	BlueprintID    string    `json:"blueprint_id"`
	MinimumVersion string    `json:"minimum_version"`
	MinimumBuild   string    `json:"minimum_build"`
	StartsAt       time.Time `json:"starts_at"`
	Deadline       time.Time `json:"deadline"`
	DeviceIDs      []string  `json:"device_ids"`
	PilotIDs       []string  `json:"pilot_ids"`
	ExceptionIDs   []string  `json:"exception_ids"`
	BatchSize      int       `json:"batch_size"`
	ObserveHours   int       `json:"observe_hours"`
	Selection      string    `json:"selection"` // resolved group/building/floor labels, for audit
}

func (c CampaignSpec) Validate(now time.Time) error {
	if strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > 100 || !ValidID(c.BlueprintID) { // em caracteres, como o maxlength do formulário
		return userError("informe nome e Blueprint da campanha")
	}
	if c.BatchSize < 1 || c.BatchSize > 100 || c.ObserveHours < 0 || c.ObserveHours > 720 {
		return userError("lote deve ficar entre 1 e 100 e observação entre 0 e 720 horas")
	}
	if len(c.DeviceIDs) == 0 || len(c.DeviceIDs) > 10000 {
		return userError("selecione de 1 a 10000 dispositivos")
	}
	if c.Deadline.Sub(c.StartsAt) < time.Second || !c.Deadline.After(now) || c.Deadline.Sub(c.StartsAt) > 90*24*time.Hour {
		return userError("prazo de acompanhamento inválido (máximo 90 dias)")
	}
	p := CompliancePolicy{MinimumVersion: c.MinimumVersion, MinimumBuild: c.MinimumBuild, MaxAgeHours: 48}
	if c.MinimumVersion == "" {
		return userError("informe a versão desejada")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	selected := map[string]bool{}
	for _, id := range c.DeviceIDs {
		if !ValidID(id) || selected[id] {
			return userError("dispositivo inválido ou repetido")
		}
		selected[id] = true
	}
	for _, id := range append(slices.Clone(c.PilotIDs), c.ExceptionIDs...) {
		if !selected[id] {
			return userError("piloto ou exceção fora dos alvos")
		}
	}
	return nil
}

type CampaignDevice struct {
	DeviceID           string     `json:"device_id"`
	MachineID          string     `json:"machine_id"`
	Name               string     `json:"name"`
	Serial             string     `json:"serial"`
	OrgID              string     `json:"org_id"`
	Status             string     `json:"status"`
	Reason             string     `json:"reason"`
	OriginalBlueprints []string   `json:"original_blueprints"`
	Evidence           *Evidence  `json:"evidence,omitempty"`
	Pilot              bool       `json:"pilot"`
	AttemptedAt        *time.Time `json:"attempted_at,omitempty"`
	AssociatedAt       *time.Time `json:"associated_at,omitempty"`
	LastPoll           *time.Time `json:"last_poll,omitempty"`
	Uncertain          bool       `json:"uncertain"`
	Late               bool       `json:"late"`
}

type Preview struct {
	Spec         CampaignSpec     `json:"spec"`
	Devices      []CampaignDevice `json:"devices"`
	Counts       map[string]int   `json:"counts"`
	Hash         string           `json:"hash"`
	Revision     int64            `json:"revision"`
	GeneratedAt  time.Time        `json:"generated_at"`
	WriteAllowed bool             `json:"write_allowed"`
}

type CatalogVersion struct {
	Version, Build      string
	Posting, Expiration *time.Time
	Models              []string
}

type CampaignRepository interface {
	AppleCampaigns(context.Context) ([]campaign.Campaign, error)
	CreateAppleCampaign(context.Context, campaign.Campaign, []CampaignDevice) (int64, error)
	AppleCampaignDevices(context.Context, int64) ([]CampaignDevice, error)
	SaveAppleCampaignDevice(context.Context, int64, CampaignDevice, string) error
	ChangeAppleCampaign(context.Context, int64, string, string, string) error
	AppleCatalog(context.Context) ([]CatalogVersion, *time.Time, error)
}

func compatibility(d Device, target, build string, entries []CatalogVersion, now time.Time) (bool, bool) {
	if d.ModelID == "" {
		return false, false
	}
	available, hasModels := false, false
	for _, v := range entries {
		met, known := AtLeast(Evidence{Version: v.Version, Build: v.Build}, target, build)
		if !known || !met || v.Posting != nil && v.Posting.After(now) || v.Expiration != nil && !v.Expiration.After(now) {
			continue
		}
		available = true
		if len(v.Models) > 0 {
			hasModels = true
		}
		if slices.Contains(v.Models, d.ModelID) {
			return true, true
		}
	}
	if available && hasModels {
		return false, true
	}
	return false, false
}

func (s *Service) campaignPreview(ctx context.Context, spec CampaignSpec, remote bool) (Preview, error) {
	p := Preview{Spec: spec, Counts: map[string]int{}, GeneratedAt: s.Now()}
	validationTime := s.Now()
	if !validationTime.Before(spec.Deadline) {
		validationTime = spec.Deadline.Add(-time.Second)
	}
	if err := spec.Validate(validationTime); err != nil {
		return p, err
	}
	c, err := s.Repo.Integration(ctx)
	if err != nil {
		return p, err
	}
	if !c.Enabled {
		return p, ErrDisabled
	}
	p.Revision = c.Revision
	repo, ok := s.Repo.(CampaignRepository)
	if !ok {
		return p, userError("campanhas Apple indisponíveis")
	}
	snapshot, err := s.Repo.Snapshot(ctx)
	if err != nil {
		return p, err
	}
	if remote {
		client, e := s.getClient(c)
		if e != nil {
			return p, e
		}
		// Read the actual complete policy assignment set before showing/authorizing
		// changes. External Blueprints and their links are never rewritten.
		resources, e := client.Blueprints(ctx)
		if e != nil {
			return p, e
		}
		local := map[string]Blueprint{}
		for _, b := range snapshot.Blueprints {
			local[b.ID] = b
		}
		var bps []Blueprint
		for _, r := range resources {
			b := local[r.ID]
			b.ID = r.ID
			if b.Attributes, e = attributes[BlueprintAttributes](r); e != nil {
				return p, e
			}
			members, e := client.BlueprintMembers(ctx, r.ID, "orgDevices")
			if e != nil {
				return p, e
			}
			b.DeviceIDs = []string{}
			for _, m := range members {
				b.DeviceIDs = append(b.DeviceIDs, m.ID)
			}
			configs, e := client.BlueprintMembers(ctx, r.ID, "configurations")
			if e != nil {
				return p, e
			}
			b.Configurations = configs
			b.RelationsComplete = true
			bps = append(bps, b)
		}
		snapshot.Blueprints = bps
		if snapshot.Configurations, err = client.Configurations(ctx); err != nil {
			return p, err
		}
	}
	var target *Blueprint
	for i := range snapshot.Blueprints {
		if snapshot.Blueprints[i].ID == spec.BlueprintID {
			target = &snapshot.Blueprints[i]
		}
	}
	if target == nil {
		return p, userError("Blueprint de destino não encontrado")
	}
	if !target.Authorized {
		return p, userError("autorize este Blueprint explicitamente antes de usá-lo")
	}
	configTypes := map[string]string{}
	configAttributes := map[string]ConfigurationAttributes{}
	for _, r := range snapshot.Configurations {
		a, e := attributes[ConfigurationAttributes](r)
		if e == nil {
			configTypes[r.ID] = a.Type
			configAttributes[r.ID] = a
		}
	}
	updateIDs := func(b Blueprint) ([]string, bool) {
		ids := []string{}
		known := b.RelationsComplete
		for _, r := range b.Configurations {
			typ, ok := configTypes[r.ID]
			if !ok {
				known = false
			}
			if typ == "SOFTWARE_UPDATE" {
				platforms := configAttributes[r.ID].Platforms
				if len(platforms) == 0 {
					known = false
				} else if slices.Contains(platforms, "PLATFORM_MACOS") {
					ids = append(ids, r.ID)
				}
			}
		}
		slices.Sort(ids)
		return ids, known
	}
	targetPolicies, targetKnown := updateIDs(*target)
	if !targetKnown || len(targetPolicies) == 0 {
		return p, userError("o Blueprint precisa ter configuração SOFTWARE_UPDATE para macOS importada; configure a política no portal da Apple")
	}
	versions, fetched, err := repo.AppleCatalog(ctx)
	if err != nil {
		return p, err
	}
	catalogFresh := fetched != nil && s.Now().Sub(*fetched) <= 48*time.Hour
	devices := map[string]Device{}
	for _, d := range snapshot.Devices {
		devices[d.ID] = d
	}
	for _, id := range spec.DeviceIDs {
		d, found := devices[id]
		row := CampaignDevice{DeviceID: id, MachineID: d.MachineID, OrgID: d.OrgID, Name: d.Name, Serial: d.Serial, Pilot: slices.Contains(spec.PilotIDs, id), Status: StatusAssociation}
		row.Evidence = d.Evidence(s.Now(), time.Duration(c.Policy.MaxAgeHours)*time.Hour)
		for _, b := range snapshot.Blueprints {
			if slices.Contains(b.DeviceIDs, d.OrgID) {
				row.OriginalBlueprints = append(row.OriginalBlueprints, b.ID)
			}
		}
		slices.Sort(row.OriginalBlueprints)
		switch {
		case d.Retired:
			row.Status = StatusOutOfScope
			row.Reason = "equipamento aposentado no PatchD"
		case !found:
			row.Status = StatusUnknown
			row.Reason = "dispositivo não encontrado"
		case slices.Contains(spec.ExceptionIDs, id) || d.Exception != nil && s.Now().Before(d.Exception.Until):
			row.Status = StatusException
			row.Reason = "exceção autorizada na seleção"
		case !d.IsMac():
			row.Status = StatusIncompatible
			row.Reason = "a campanha é para macOS"
		case d.Conflict != "":
			row.Status = StatusPolicyConflict
			row.Reason = d.Conflict
		case d.Managed == nil:
			row.Status = StatusUnknown
			row.Reason = "situação do MDM desconhecida"
		case !*d.Managed:
			row.Status = StatusNoMDM
			row.Reason = "sem gerenciamento MDM ativo na Apple"
		case d.OrgID == "" || d.OrgPresent == nil:
			row.Status = StatusUnknown
			row.Reason = "MDM presente, mas o vínculo com a organização não está confirmado"
		case !*d.OrgPresent:
			row.Status = StatusOutOfScope
			row.Reason = "dispositivo não encontrado na organização na última consulta completa"
		case c.LastSync == nil || s.Now().Sub(*c.LastSync) > time.Duration(c.SyncMinutes)*2*time.Minute || row.Evidence == nil:
			row.Status = StatusStale
			row.Reason = "sincronize o inventário e aguarde comunicação recente do dispositivo"
		default:
			met, known := AtLeast(*row.Evidence, spec.MinimumVersion, spec.MinimumBuild)
			if met && known {
				row.Status = StatusUpdated
				break
			}
			if !known {
				row.Status = StatusUnknown
				row.Reason = "build instalada não disponível para comparação"
				break
			}
			if !catalogFresh {
				row.Status = StatusUnknown
				row.Reason = "catálogo Apple ausente ou desatualizado"
				break
			}
			compatible, known := compatibility(d, spec.MinimumVersion, spec.MinimumBuild, versions, s.Now())
			if !known {
				row.Status = StatusUnknown
				row.Reason = "catálogo não confirma a compatibilidade deste modelo com a versão desejada"
				break
			}
			if !compatible {
				row.Status = StatusIncompatible
				row.Reason = "modelo fora da lista de compatibilidade da versão"
				break
			}
			for _, b := range snapshot.Blueprints {
				if b.ID == spec.BlueprintID || !slices.Contains(b.DeviceIDs, d.OrgID) {
					continue
				}
				ids, known := updateIDs(b)
				if !known || len(ids) > 0 && !slices.Equal(ids, targetPolicies) || blueprintConfigurationConflict(*target, b, configAttributes) {
					row.Status = StatusPolicyConflict
					row.Reason = "outro Blueprint contém política de atualização ou configuração desconhecida"
					break
				}
			}
			if row.Status == StatusAssociation && slices.Contains(row.OriginalBlueprints, spec.BlueprintID) {
				row.Status = StatusAssociated
				row.Reason = "política já associada; aguardar evidência de versão"
			}
		}
		p.Devices = append(p.Devices, row)
		p.Counts[row.Status]++
	}
	p.WriteAllowed = !c.ReadOnly && c.BlueprintsEnabled && c.CampaignsEnabled
	// Hash only the decision inputs, not changing wall-clock/evaluation timestamps.
	type decision struct {
		ID, Status, Version, Build string
		Blueprints                 []string
	}
	var decisions []decision
	for _, r := range p.Devices {
		d := decision{ID: r.DeviceID, Status: r.Status, Blueprints: r.OriginalBlueprints}
		if r.Evidence != nil {
			d.Version, d.Build = r.Evidence.Version, r.Evidence.Build
		}
		decisions = append(decisions, d)
	}
	raw, _ := json.Marshal(struct {
		Spec     CampaignSpec
		Revision int64
		Devices  []decision
		Policies []string
	}{spec, c.Revision, decisions, targetPolicies})
	hash := sha256.Sum256(raw)
	p.Hash = hex.EncodeToString(hash[:])
	return p, nil
}

func blueprintConfigurationConflict(target, other Blueprint, configurations map[string]ConfigurationAttributes) bool {
	types := map[string][]string{}
	for _, r := range target.Configurations {
		a, ok := configurations[r.ID]
		if !ok || a.Type == "" {
			return true
		}
		if len(a.Platforms) > 0 && !slices.Contains(a.Platforms, "PLATFORM_MACOS") {
			continue
		}
		types[a.Type] = append(types[a.Type], r.ID)
	}
	for _, r := range other.Configurations {
		a, ok := configurations[r.ID]
		if !ok || a.Type == "" {
			return true
		}
		if len(a.Platforms) > 0 && !slices.Contains(a.Platforms, "PLATFORM_MACOS") {
			continue
		}
		if ids := types[a.Type]; len(ids) > 0 && !slices.Contains(ids, r.ID) {
			return true
		}
	}
	return false
}

func pilotCanAdvance(spec CampaignSpec, rows []CampaignDevice, current map[string]CampaignDevice, now time.Time) bool {
	if len(spec.PilotIDs) == 0 {
		return true
	}
	confirmed := 0
	var latest time.Time
	for _, row := range rows {
		if !row.Pilot {
			continue
		}
		live, ok := current[row.DeviceID]
		if ok && live.Status == StatusException {
			continue
		}
		if !ok || row.Status != StatusUpdated || live.Status != StatusUpdated || row.LastPoll == nil {
			return false
		}
		confirmed++
		if row.LastPoll.After(latest) {
			latest = *row.LastPoll
		}
	}
	if confirmed == 0 {
		return false
	}
	if spec.StartsAt.After(latest) {
		latest = spec.StartsAt
	}
	return !now.Before(latest.Add(time.Duration(spec.ObserveHours) * time.Hour))
}

func (s *Service) PreviewCampaign(ctx context.Context, spec CampaignSpec) (Preview, error) {
	if err := spec.Validate(s.Now()); err != nil {
		return Preview{}, err
	}
	return s.campaignPreview(ctx, spec, true)
}

func (s *Service) CreateCampaign(ctx context.Context, spec CampaignSpec, hash, by string) (int64, error) {
	var id int64
	err := s.Repo.WithAppleLock(ctx, func(ctx context.Context) error {
		p, err := s.PreviewCampaign(ctx, spec)
		if err != nil {
			return err
		}
		if !p.WriteAllowed {
			return ErrReadOnly
		}
		for i := range p.Devices {
			if p.Devices[i].Status == StatusUpdated {
				at := p.GeneratedAt
				p.Devices[i].LastPoll = &at
			}
		}
		if hash == "" || hash != p.Hash {
			return ErrConflict
		}
		repo := s.Repo.(CampaignRepository)
		raw, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		id, err = repo.CreateAppleCampaign(ctx, campaign.Campaign{Name: spec.Name, Type: "macos_blueprint", Provider: "apple_business", ProviderSpec: raw, CreatedBy: by, State: campaign.StateRunning, TTL: spec.Deadline.Sub(spec.StartsAt)}, p.Devices)
		return err
	})
	if err == nil {
		s.signal()
	}
	return id, err
}

func (s *Service) advanceCampaigns(ctx context.Context, repo CampaignRepository) error {
	c, err := s.Repo.Integration(ctx)
	if err != nil {
		return err
	}
	if !c.Enabled || !c.CampaignsEnabled {
		return nil
	}
	return s.Repo.WithAppleLock(ctx, func(ctx context.Context) error {
		campaigns, err := repo.AppleCampaigns(ctx)
		if err != nil {
			return err
		}
		// Cada campanha por si: a que não anda (ilegível, ou a Apple recusando algo dela) entra
		// no erro do fim, e as outras seguem. Antes, a primeira com problema parava todas.
		var errs []error
		for _, cp := range campaigns {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if cp.State != campaign.StateRunning && cp.State != campaign.StatePaused {
				continue
			}
			var spec CampaignSpec
			if json.Unmarshal(cp.ProviderSpec, &spec) != nil {
				errs = append(errs, userError(fmt.Sprintf("campanha Apple %d ilegível", cp.ID)))
				continue
			}
			if s.Now().Before(spec.StartsAt) {
				continue
			}
			rows, err := repo.AppleCampaignDevices(ctx, cp.ID)
			if err == nil {
				err = s.advanceOne(ctx, repo, c, cp, spec, rows)
			}
			if err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	})
}

func terminalCampaignStatus(status string) bool {
	return slices.Contains([]string{StatusOutOfScope, StatusUpdated, StatusIncompatible, StatusNoMDM, StatusException, StatusCancelled, StatusOverdue}, status)
}

func (s *Service) advanceOne(ctx context.Context, repo CampaignRepository, c Integration, cp campaign.Campaign, spec CampaignSpec, rows []CampaignDevice) error {
	// Pause/cancel are read from SQL again immediately before every remote change.
	p, err := s.campaignPreview(ctx, spec, true)
	if err != nil {
		return err
	}
	client, err := s.getClient(c)
	if err != nil {
		return err
	}
	byID := map[string]CampaignDevice{}
	for _, r := range p.Devices {
		byID[r.DeviceID] = r
	}
	pilotReady := pilotCanAdvance(spec, rows, byID, s.Now())
	launched := 0
	allDone := true
	for _, row := range rows {
		// Temporary local exceptions must be evaluated again until expiry;
		// only exceptions frozen explicitly in this campaign are terminal.
		if terminalCampaignStatus(row.Status) && !(row.Status == StatusException && !slices.Contains(spec.ExceptionIDs, row.DeviceID)) {
			continue
		}
		allDone = false
		now := s.Now()
		if row.LastPoll != nil && now.Sub(*row.LastPoll) < 15*time.Minute {
			continue
		}
		current, ok := byID[row.DeviceID]
		if !ok {
			continue
		}
		oldStatus := row.Status
		row.LastPoll = &now
		row.Evidence = current.Evidence
		if current.Status == StatusUpdated {
			// The installed version is the evidence. HTTP 204 never reaches here.
			row.Status = StatusUpdated
			row.Reason = "versão instalada confirmada por " + current.Evidence.Source
		} else if now.After(spec.Deadline) {
			row.Status = StatusOverdue
			row.Late = true
			row.Reason = "prazo local de acompanhamento encerrado"
		} else if current.Status == StatusException {
			row.Status, row.Reason = current.Status, current.Reason
		} else if slices.Contains(current.OriginalBlueprints, spec.BlueprintID) {
			row.Status = StatusPending
			row.Reason = "Blueprint associado; aguardando versão instalada"
			if row.AssociatedAt == nil {
				row.AssociatedAt = &now
			}
			row.Uncertain = false
		} else if row.Uncertain || oldStatus == StatusAssociating {
			row.Status = StatusValidation
			row.Uncertain = true
			row.Reason = "resultado anterior desconhecido; confira a Apple antes de autorizar nova tentativa"
		} else if current.Status != StatusAssociation {
			row.Status, row.Reason = current.Status, current.Reason
		} else if p.WriteAllowed && cp.State == campaign.StateRunning && launched < spec.BatchSize && (row.Pilot || pilotReady) {
			// Durably record intent before sending, so a restart cannot blindly repeat.
			row.Status = StatusAssociating
			row.AttemptedAt = &now
			if err = repo.SaveAppleCampaignDevice(ctx, cp.ID, row, oldStatus); err != nil {
				return err
			}
			oldStatus = StatusAssociating
			// Validate flags, revision, authorization and campaign state immediately
			// before mutation. External policy changes were checked by this preview.
			latest, e := s.Repo.Integration(ctx)
			if e != nil {
				return e
			}
			if latest.Revision != c.Revision || latest.ReadOnly || !latest.Enabled || !latest.CampaignsEnabled || !latest.BlueprintsEnabled {
				return ErrConflict
			}
			all, e := repo.AppleCampaigns(ctx)
			if e != nil {
				return e
			}
			running := false
			for _, v := range all {
				if v.ID == cp.ID && v.State == campaign.StateRunning {
					running = true
				}
			}
			if !running {
				return nil
			}
			snapshot, e := s.Repo.Snapshot(ctx)
			if e != nil {
				return e
			}
			authorized := false
			for _, b := range snapshot.Blueprints {
				if b.ID == spec.BlueprintID && b.Authorized {
					authorized = true
				}
			}
			if !authorized {
				return ErrForbidden
			}
			status, writeErr := client.AssociateDevicesReceipt(ctx, spec.BlueprintID, []string{row.OrgID})
			err = writeErr
			launched++
			row.Status = StatusAssociated
			row.AssociatedAt = &now
			row.Reason = "associação solicitada; instalação ainda não confirmada"
			if err != nil {
				row.Status = StatusAssociationFailed
				row.Reason = safeError(err)
				var ae *APIError
				if errors.As(err, &ae) && ae.Uncertain {
					row.Uncertain = true
					row.Status = StatusValidation
				}
				// Reconcile unknown writes through a read, without ever resending them.
				if members, e := client.BlueprintMembers(ctx, spec.BlueprintID, "orgDevices"); e == nil {
					for _, m := range members {
						if m.ID == row.OrgID {
							row.Status = StatusAssociated
							row.Uncertain = false
							row.Reason = "associação confirmada após falha de comunicação"
						}
					}
				}
			}
			var ae *APIError
			if errors.As(err, &ae) {
				status = ae.Status
			}
			if e := s.Repo.Audit(ctx, Audit{By: "scheduler", Operation: "associate_blueprint", Target: row.DeviceID, CampaignID: cp.ID, Result: row.Status, HTTPStatus: status, From: current.OriginalBlueprints, To: []string{spec.BlueprintID}}); e != nil {
				return e
			}
		} else {
			continue
		}
		if err = repo.SaveAppleCampaignDevice(ctx, cp.ID, row, oldStatus); err != nil {
			return err
		}
	}
	if allDone && cp.State == campaign.StateRunning {
		return repo.ChangeAppleCampaign(ctx, cp.ID, campaign.StateRunning, campaign.StateDone, "scheduler")
	}
	// Request fresh observations for active campaigns. The queue coalesces them.
	if c.LastSync == nil || s.Now().Sub(*c.LastSync) >= 15*time.Minute {
		return s.Repo.QueueSync(ctx, "campaign_monitor")
	}
	return nil
}
