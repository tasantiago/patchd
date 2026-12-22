package applebusiness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// afterWrite é o contexto do que vem depois de uma escrita na Apple: quem pediu pode ter
// fechado a aba, mas a mudança já saiu, e o registro e a auditoria têm de ficar.
func afterWrite(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
}

func (s *Service) writable(ctx context.Context) (Integration, *Client, error) {
	c, err := s.Repo.Integration(ctx)
	if err != nil {
		return c, nil, err
	}
	if !c.Enabled {
		return c, nil, ErrDisabled
	}
	if c.ReadOnly || !c.BlueprintsEnabled {
		return c, nil, ErrReadOnly
	}
	client, err := s.getClient(c)
	return c, client, err
}

func (s *Service) SaveBlueprint(ctx context.Context, id, name, description string, authorize bool, by string) (Resource, error) {
	var result Resource
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 255 || utf8.RuneCountInString(description) > 4000 { // em caracteres, como o maxlength do formulário
		return result, userError("informe nome de até 255 caracteres e descrição de até 4000")
	}
	err := s.Repo.WithAppleLock(ctx, func(ctx context.Context) error {
		_, client, err := s.writable(ctx)
		if err != nil {
			return err
		}
		operation := "create_blueprint"
		if id == "" {
			existing, e := client.Blueprints(ctx)
			if e != nil {
				return e
			}
			for _, r := range existing {
				a, e := attributes[BlueprintAttributes](r)
				if e != nil {
					return e
				}
				if strings.EqualFold(strings.TrimSpace(a.Name), name) {
					return userError("já existe um Blueprint com esse nome; sincronize e confira o cadastro antes de repetir a criação")
				}
			}
			if err = s.Repo.Audit(ctx, Audit{By: by, Operation: "create_blueprint_requested", Target: "blueprints", Result: "requested"}); err != nil {
				return err
			}
			result, err = client.CreateBlueprint(ctx, name, description)
		} else {
			operation = "edit_blueprint"
			snapshot, e := s.Repo.Snapshot(ctx)
			if e != nil {
				return e
			}
			allowed := false
			for _, b := range snapshot.Blueprints {
				if b.ID == id && b.Authorized {
					allowed = true
				}
			}
			if !allowed {
				return ErrForbidden
			}
			if _, err = client.Blueprint(ctx, id); err != nil {
				return err
			}
			err = client.UpdateBlueprint(ctx, id, name, description)
		}
		ctx, cancel := afterWrite(ctx)
		defer cancel()
		if err == nil {
			if id == "" {
				id = result.ID
			}
			result, err = s.confirmBlueprint(ctx, client, id, name, description, operation == "create_blueprint", authorize, by)
		}
		if err != nil {
			_ = s.Repo.Audit(ctx, Audit{By: by, Operation: operation, Target: id, Result: safeError(err)})
			return err
		}
		return s.Repo.Audit(ctx, Audit{By: by, Operation: operation, Target: id, Result: "confirmed"})
	})
	if err == nil {
		after, cancel := afterWrite(ctx)
		defer cancel()
		_ = s.RequestSync(after, by)
	}
	return result, err
}

// confirmBlueprint relê na Apple o que acabou de ser gravado: só vale o que ela devolve.
func (s *Service) confirmBlueprint(ctx context.Context, client *Client, id, name, description string, created, authorize bool, by string) (Resource, error) {
	result, err := client.Blueprint(ctx, id)
	if err != nil {
		return result, err
	}
	a, err := attributes[BlueprintAttributes](result)
	if err != nil {
		return result, err
	}
	if a.Name != name || a.Description != description {
		return result, ErrConflict
	}
	if created {
		err = s.Repo.RecordBlueprint(ctx, Blueprint{ID: id, Attributes: a, Authorized: authorize, CreatedByPatchD: true, SyncedAt: s.Now()}, by)
	}
	return result, err
}

type AssociationPreview struct {
	BlueprintID string           `json:"blueprint_id"`
	Mode        string           `json:"mode"`
	Devices     []CampaignDevice `json:"devices"`
	Hash        string           `json:"preview_hash"`
	Executed    bool             `json:"executed"`
}

// Manual association/removal is a separate operation with its own preview. A
// campaign cancellation never calls this, and never removes any other Blueprint.
func (s *Service) Associate(ctx context.Context, blueprint string, ids []string, mode, hash string, execute bool, by string) (AssociationPreview, error) {
	result := AssociationPreview{BlueprintID: blueprint, Mode: mode}
	if !ValidID(blueprint) || len(ids) == 0 || len(ids) > 100 || mode != "add" && mode != "remove" {
		return result, userError("informe Blueprint, modo add/remove e de 1 a 100 dispositivos")
	}
	err := s.Repo.WithAppleLock(ctx, func(ctx context.Context) error {
		c, err := s.Repo.Integration(ctx)
		if err != nil {
			return err
		}
		client, err := s.getClient(c)
		if err != nil {
			return err
		}
		if execute && (c.ReadOnly || !c.BlueprintsEnabled) {
			return ErrReadOnly
		}
		snapshot, err := s.Repo.Snapshot(ctx)
		if err != nil {
			return err
		}
		authorized := false
		for _, b := range snapshot.Blueprints {
			if b.ID == blueprint && b.Authorized {
				authorized = true
			}
		}
		if !authorized {
			return ErrForbidden
		}
		members, err := client.BlueprintMembers(ctx, blueprint, "orgDevices")
		if err != nil {
			return err
		}
		present := map[string]bool{}
		for _, m := range members {
			present[m.ID] = true
		}
		var remoteIDs []string
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] {
				return userError("dispositivo repetido")
			}
			seen[id] = true
			var d *Device
			for i := range snapshot.Devices {
				if snapshot.Devices[i].ID == id {
					d = &snapshot.Devices[i]
				}
			}
			if d == nil || !ValidID(d.OrgID) || d.Conflict != "" {
				return userError("dispositivo sem organização ou com conflito de identidade")
			}
			if mode == "add" && (d.OrgPresent == nil || !*d.OrgPresent) {
				return userError("confirme o vínculo do dispositivo com a organização antes de associar um Blueprint")
			}
			row := CampaignDevice{DeviceID: d.ID, OrgID: d.OrgID, Name: d.Name, Serial: d.Serial, Status: StatusAssociation, OriginalBlueprints: slices.Clone(d.BlueprintIDs)}
			if mode == "add" && present[d.OrgID] || mode == "remove" && !present[d.OrgID] {
				row.Status = StatusAssociated
				row.Reason = "nenhuma alteração necessária"
			} else {
				remoteIDs = append(remoteIDs, d.OrgID)
			}
			result.Devices = append(result.Devices, row)
		}
		// Detect conflicting configuration types from the current remote membership
		// set; unknown configuration content blocks an automatic addition.
		if mode == "add" && len(remoteIDs) > 0 {
			configs, err := client.Configurations(ctx)
			if err != nil {
				return err
			}
			types := map[string]string{}
			for _, r := range configs {
				a, e := attributes[ConfigurationAttributes](r)
				if e != nil {
					return e
				}
				types[r.ID] = a.Type
			}
			targetConfigs, err := client.BlueprintMembers(ctx, blueprint, "configurations")
			if err != nil {
				return err
			}
			targetTypes := map[string]string{}
			for _, r := range targetConfigs {
				typ := types[r.ID]
				if typ == "" {
					return userError("configuração do destino desconhecida")
				}
				targetTypes[typ] = r.ID
			}
			blueprints, err := client.Blueprints(ctx)
			if err != nil {
				return err
			}
			for _, b := range blueprints {
				if b.ID == blueprint {
					continue
				}
				devices, e := client.BlueprintMembers(ctx, b.ID, "orgDevices")
				if e != nil {
					return e
				}
				intersects := false
				for _, d := range devices {
					if slices.Contains(remoteIDs, d.ID) {
						intersects = true
					}
				}
				if !intersects {
					continue
				}
				configs, e := client.BlueprintMembers(ctx, b.ID, "configurations")
				if e != nil {
					return e
				}
				for _, r := range configs {
					typ := types[r.ID]
					if typ == "" || targetTypes[typ] != "" && targetTypes[typ] != r.ID {
						return userError("conflito entre configurações dos Blueprints; ajuste a política antes de associar")
					}
				}
			}
		}
		raw, _ := json.Marshal(struct {
			Blueprint, Mode string
			Revision        int64
			Rows            []CampaignDevice
		}{blueprint, mode, c.Revision, result.Devices})
		sum := sha256.Sum256(raw)
		result.Hash = hex.EncodeToString(sum[:])
		if !execute {
			return nil
		}
		if hash == "" || hash != result.Hash {
			return ErrConflict
		}
		httpStatus := 0
		if len(remoteIDs) > 0 {
			if mode == "add" {
				httpStatus, err = client.AssociateDevicesReceipt(ctx, blueprint, remoteIDs)
			} else {
				httpStatus, err = client.RemoveDevicesReceipt(ctx, blueprint, remoteIDs)
			}
		}
		ctx, cancel := afterWrite(ctx)
		defer cancel()
		status := "acknowledged"
		if err != nil {
			status = safeError(err)
		}
		if e := s.Repo.Audit(ctx, Audit{By: by, Operation: "blueprint_devices_" + mode, HTTPStatus: httpStatus, Target: blueprint, Result: status, To: remoteIDs}); e != nil {
			return e
		}
		// No retry after an uncertain response. The next preview must query state.
		if err != nil {
			return err
		}
		result.Executed = true
		return nil
	})
	if err == nil && execute {
		after, cancel := afterWrite(ctx)
		defer cancel()
		_ = s.RequestSync(after, by)
	}
	return result, err
}
