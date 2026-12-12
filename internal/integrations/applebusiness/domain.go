package applebusiness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/management"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/version"
)

var (
	ErrConflict  = userError("os dados mudaram; recarregue a página e confira novamente")
	ErrDisabled  = userError("integração Apple Business desabilitada")
	ErrReadOnly  = userError("a integração está em modo somente leitura")
	ErrForbidden = userError("operação não autorizada")
	ErrBusy      = userError("já existe uma operação Apple Business em andamento")
)

const (
	PermissionView            = "apple.view"
	PermissionConfigure       = "apple.configure"
	PermissionInventory       = "apple.inventory"
	PermissionSync            = "apple.sync"
	PermissionBlueprintView   = "apple.blueprints.view"
	PermissionBlueprintManage = "apple.blueprints.manage"
	PermissionAssociate       = "apple.devices.associate"
	PermissionCampaignCreate  = "apple.campaigns.create"
	PermissionCampaignRun     = "apple.campaigns.run"
	PermissionCampaignCancel  = "apple.campaigns.cancel"
	PermissionCompliance      = "apple.compliance"
	PermissionExport          = "apple.export"
	PermissionAudit           = "apple.audit"
)

var Permissions = []string{PermissionView, PermissionConfigure, PermissionInventory, PermissionSync, PermissionBlueprintView,
	PermissionBlueprintManage, PermissionAssociate, PermissionCampaignCreate, PermissionCampaignRun, PermissionCampaignCancel, PermissionCompliance, PermissionExport, PermissionAudit}

type Integration struct {
	Revision            int64            `json:"revision"`
	Enabled             bool             `json:"enabled"`
	Name                string           `json:"name"`
	ClientID            string           `json:"client_id"`
	KeyID               string           `json:"key_id"`
	Fingerprint         string           `json:"fingerprint"`
	HasCredentials      bool             `json:"has_credentials"`
	SyncMinutes         int              `json:"sync_minutes"`
	TimeoutSeconds      int              `json:"timeout_seconds"`
	Concurrent          int              `json:"concurrent"`
	Automatic           bool             `json:"automatic"`
	BlueprintsEnabled   bool             `json:"blueprints_enabled"`
	CampaignsEnabled    bool             `json:"campaigns_enabled"`
	ReadOnly            bool             `json:"read_only"`
	Policy              CompliancePolicy `json:"policy"`
	AuthenticatedAt     *time.Time       `json:"authenticated_at,omitempty"`
	LastSync            *time.Time       `json:"last_sync,omitempty"`
	NextSync            *time.Time       `json:"next_sync,omitempty"`
	LastError           string           `json:"last_error,omitempty"`
	SealedKey           []byte           `json:"-"`
	SealedWebhookSecret []byte           `json:"-"`
}

func DefaultIntegration() Integration {
	return Integration{Name: "Apple Business", ReadOnly: true, SyncMinutes: 60, TimeoutSeconds: 30, Concurrent: 4, Policy: CompliancePolicy{MaxAgeHours: 48}}
}

func (c Integration) Validate() error {
	if len(strings.TrimSpace(c.Name)) == 0 || utf8.RuneCountInString(c.Name) > 100 { // em caracteres, como o maxlength do formulário
		return userError("informe um nome de até 100 caracteres")
	}
	if c.SyncMinutes < 5 || c.SyncMinutes > 10080 || c.TimeoutSeconds < 1 || c.TimeoutSeconds > 300 || c.Concurrent < 1 || c.Concurrent > 32 {
		return userError("confira intervalo (5–10080 min), timeout (1–300 s) e concorrência (1–32)")
	}
	if len(c.ClientID) > 255 || len(c.KeyID) > 255 || strings.ContainsAny(c.ClientID+c.KeyID, "\r\n") {
		return userError("identificadores de credenciais inválidos")
	}
	if c.Enabled && (c.ClientID == "" || c.KeyID == "" || !c.HasCredentials) {
		return userError("cadastre as credenciais antes de habilitar")
	}
	return c.Policy.Validate()
}

type Device struct {
	Retired      bool              `json:"retired"`
	ID           string            `json:"id"` // stable local identity, also for MDM-only devices
	MachineID    string            `json:"machine_id,omitempty"`
	OrgID        string            `json:"org_id,omitempty"`
	MDMID        string            `json:"mdm_id,omitempty"`
	Serial       string            `json:"serial"`
	Name         string            `json:"name"`
	Model        string            `json:"model"`
	ModelID      string            `json:"model_id"`
	Family       string            `json:"family"`
	Platform     string            `json:"platform"`
	OrgPresent   *bool             `json:"org_present"`
	Managed      *bool             `json:"managed"`
	Org          *OrgAttributes    `json:"organization,omitempty"`
	Details      *DetailAttributes `json:"details,omitempty"`
	Warranty     []Resource        `json:"warranty,omitempty"`
	WarrantyAt   *time.Time        `json:"warranty_at,omitempty"`
	BlueprintIDs []string          `json:"blueprint_ids"`
	Conflict     string            `json:"conflict,omitempty"`
	Source       string            `json:"source"`
	SyncedAt     time.Time         `json:"synced_at"`
	DetailsAt    *time.Time        `json:"details_at,omitempty"`
	Agent        *Evidence         `json:"agent,omitempty"`
	HasAgent     bool              `json:"has_agent"`
	Evaluation   Evaluation        `json:"evaluation"`
	Exception    *Exception        `json:"exception,omitempty"`
}

type Evidence struct {
	FileVaultSource    string     `json:"filevault_source,omitempty"`
	FirewallSource     string     `json:"firewall_source,omitempty"`
	SecurityObservedAt *time.Time `json:"security_observed_at,omitempty"`
	Version            string     `json:"version"`
	Build              string     `json:"build"`
	Source             string     `json:"source"`
	ObservedAt         time.Time  `json:"observed_at"`
	FileVault          *bool      `json:"filevault,omitempty"`
	Firewall           *bool      `json:"firewall,omitempty"`
}

type Exception struct {
	Reason, By string
	Until      time.Time
}

type Blueprint struct {
	Present           bool                `json:"present"`
	ID                string              `json:"id"`
	Attributes        BlueprintAttributes `json:"attributes"`
	Authorized        bool                `json:"authorized"`
	CreatedByPatchD   bool                `json:"created_by_patchd"`
	PolicyMetadata    string              `json:"policy_metadata"` // administrator declaration, not Apple's policy content
	DeviceIDs         []string            `json:"device_ids"`
	Configurations    []Resource          `json:"configurations"`
	Apps              []Resource          `json:"apps"`
	Packages          []Resource          `json:"packages"`
	RelationsComplete bool                `json:"relations_complete"`
	SyncedAt          time.Time           `json:"synced_at"`
}

type Snapshot struct {
	Devices        []Device    `json:"devices"`
	Blueprints     []Blueprint `json:"blueprints"`
	Configurations []Resource  `json:"configurations"`
}

func ObservationDigest(d Device) string {
	d.SyncedAt = time.Time{}
	d.DetailsAt = nil
	d.WarrantyAt = nil
	d.Evaluation = Evaluation{}
	raw, _ := json.Marshal(d)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type SyncRun struct {
	ConfigurationsComplete                       bool       `json:"configurations_complete"`
	RetryAt                                      *time.Time `json:"retry_at,omitempty"`
	ID                                           int64      `json:"id"`
	StartedAt                                    time.Time  `json:"started_at"`
	FinishedAt                                   *time.Time `json:"finished_at,omitempty"`
	State                                        string     `json:"state"`
	By                                           string     `json:"by"`
	New, Updated, Unchanged                      int
	OrgComplete, MDMComplete, BlueprintsComplete bool
	Errors                                       []string   `json:"errors"`
	AuthenticatedAt                              *time.Time `json:"authenticated_at,omitempty"`
}

type Audit struct {
	ID                            int64
	At                            time.Time
	By, Operation, Target, Result string
	CampaignID                    int64
	HTTPStatus                    int
	From, To                      []string
}

// Repository owns all transactions and cross-replica serialization. A sync is
// committed only while its credential/configuration revision is still current.
type Repository interface {
	Integration(context.Context) (Integration, error)
	SaveIntegration(context.Context, Integration, int64, string) error
	Snapshot(context.Context) (Snapshot, error)
	SaveSnapshot(context.Context, Snapshot, int64, SyncRun) error
	StartSync(context.Context, SyncRun) (int64, error)
	QueueSync(context.Context, string) error
	SyncRequested(context.Context) (bool, error)
	FinishSync(context.Context, SyncRun) error
	SyncHistory(context.Context, int) ([]SyncRun, error)
	WithAppleLock(context.Context, func(context.Context) error) error
	AuthorizeBlueprint(context.Context, string, bool, string, string) error
	RecordBlueprint(context.Context, Blueprint, string) error
	Audit(context.Context, Audit) error
	Audits(context.Context, int) ([]Audit, error)
	HasPermission(context.Context, string, string) (bool, error)
	SetPermissions(context.Context, string, []string, string) error
	LinkDevice(context.Context, string, string, string) error
}

type CompliancePolicy struct {
	MinimumVersion   string `json:"minimum_version"`
	MinimumBuild     string `json:"minimum_build"`
	MaxAgeHours      int    `json:"max_age_hours"`
	RequireFileVault bool   `json:"require_filevault"`
	RequireFirewall  bool   `json:"require_firewall"`
}

var dottedVersion = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3}){0,3}$`)
var appleBuild = regexp.MustCompile(`^([0-9]{1,3})([A-Z])([0-9]{1,6})$`)

func (p CompliancePolicy) Validate() error {
	if p.MinimumVersion != "" && !dottedVersion.MatchString(p.MinimumVersion) {
		return userError("versão mínima inválida (ex.: 26.1)")
	}
	if p.MinimumBuild != "" && (p.MinimumVersion == "" || !appleBuild.MatchString(p.MinimumBuild)) {
		return userError("a build mínima exige versão mínima e uma build estável Apple, como 25B78")
	}
	if p.MaxAgeHours < 1 || p.MaxAgeHours > 2160 {
		return userError("comunicação recente deve ficar entre 1 e 2160 horas")
	}
	return nil
}

const (
	StatusOutOfScope        = "fora_do_parque"
	StatusWaiting           = "aguardando_inicio"
	StatusValidation        = "aguardando_validacao"
	StatusAssociation       = "aguardando_associacao"
	StatusAssociating       = "associacao_em_andamento"
	StatusAssociated        = "blueprint_associado"
	StatusPending           = "atualizacao_pendente"
	StatusUpdated           = "atualizado"
	StatusIncompatible      = "incompativel"
	StatusNoMDM             = "sem_mdm"
	StatusStale             = "inventario_desatualizado"
	StatusPolicyConflict    = "conflito_de_politicas"
	StatusCommunication     = "falha_de_comunicacao"
	StatusAssociationFailed = "falha_de_associacao"
	StatusOverdue           = "fora_do_prazo"
	StatusCancelled         = "cancelado"
	StatusException         = "excecao_autorizada"
	StatusUnknown           = "desconhecido"
)

type Evaluation struct {
	Policy   CompliancePolicy `json:"policy"`
	Status   string           `json:"status"`
	Reasons  []string         `json:"reasons"`
	Evidence *Evidence        `json:"evidence,omitempty"`
	At       time.Time        `json:"at"`
	Eligible bool             `json:"eligible"`
}

// NormalizeSerial uses the same generic-value filtering as agent enrollment.
func NormalizeSerial(s string) string {
	k, _ := identity.Normalize(protocol.IdentityEvidence{Serial: s})
	return k.Serial
}

func (d Device) IsMac() bool {
	return strings.EqualFold(d.Family, "Mac") || strings.EqualFold(d.Platform, "macOS") || strings.EqualFold(d.Platform, "PLATFORM_MACOS")
}

func (d Device) Evidence(now time.Time, maxAge time.Duration) *Evidence {
	var best *Evidence
	if d.Details != nil && d.Details.LastCheckIn != nil && d.DetailsAt != nil {
		// A recently fetched response does not make an old device check-in fresh.
		best = &Evidence{Version: d.Details.OSVersion, Source: string(management.AppleBusiness), ObservedAt: *d.Details.LastCheckIn, FileVault: d.Details.FileVault, Firewall: d.Details.Firewall}
	}
	if d.Agent != nil && (best == nil || d.Agent.ObservedAt.After(best.ObservedAt)) {
		v := *d.Agent
		best = &v
	}
	if best == nil || best.Version == "" || !dottedVersion.MatchString(best.Version) || best.ObservedAt.IsZero() || best.ObservedAt.After(now.Add(5*time.Minute)) || now.Sub(best.ObservedAt) > maxAge {
		return nil
	}
	if d.Details != nil && d.Details.LastCheckIn != nil && d.DetailsAt != nil && now.Sub(*d.Details.LastCheckIn) <= maxAge && !d.Details.LastCheckIn.After(now.Add(5*time.Minute)) {
		best.FileVault, best.Firewall = d.Details.FileVault, d.Details.Firewall
		best.FileVaultSource, best.FirewallSource = "apple_business", "apple_business"
		best.SecurityObservedAt = d.Details.LastCheckIn
	}
	return best
}

// AtLeast compares stable Apple builds by train, letter and number, only within
// exactly the requested OS version. Unrecognized/beta builds remain unknown.
func AtLeast(e Evidence, minimum, build string) (met, known bool) {
	if !dottedVersion.MatchString(e.Version) || !dottedVersion.MatchString(minimum) {
		return false, false
	}
	n, err := version.CompareDotted(e.Version, minimum)
	if err != nil {
		return false, false
	}
	if n != 0 {
		return n > 0, true
	}
	if build == "" {
		return true, true
	}
	a, b := appleBuild.FindStringSubmatch(e.Build), appleBuild.FindStringSubmatch(build)
	if a == nil || b == nil {
		return false, false
	}
	for _, i := range []int{1, 2, 3} {
		var cmp int
		if i == 2 {
			cmp = strings.Compare(a[i], b[i])
		} else {
			cmp, _ = version.CompareDotted(a[i], b[i])
		}
		if cmp != 0 {
			return cmp > 0, true
		}
	}
	return true, true
}

func Evaluate(d Device, p CompliancePolicy, now time.Time) Evaluation {
	e := Evaluation{Status: StatusUnknown, At: now, Policy: p}
	if d.Retired {
		e.Status = StatusOutOfScope
		e.Reasons = []string{"equipamento aposentado no PatchD"}
		return e
	}
	if !d.IsMac() {
		e.Status = StatusIncompatible
		e.Reasons = []string{"a política é para macOS"}
		return e
	}
	if d.Exception != nil && now.Before(d.Exception.Until) {
		e.Status = StatusException
		e.Reasons = []string{d.Exception.Reason}
		return e
	}
	if d.Conflict != "" {
		e.Status = StatusPolicyConflict
		e.Reasons = []string{d.Conflict}
		return e
	}
	e.Evidence = d.Evidence(now, time.Duration(p.MaxAgeHours)*time.Hour)
	if e.Evidence == nil {
		e.Status = StatusStale
		e.Reasons = []string{"não há versão com evidência de comunicação recente"}
		return e
	}
	if p.MinimumVersion == "" {
		e.Reasons = []string{"defina a versão mínima institucional"}
		return e
	}
	met, known := AtLeast(*e.Evidence, p.MinimumVersion, p.MinimumBuild)
	if !known {
		e.Reasons = []string{"build instalada insuficiente para comparar"}
		return e
	}
	if p.RequireFileVault && (e.Evidence.FileVault == nil) || p.RequireFirewall && (e.Evidence.Firewall == nil) {
		e.Reasons = []string{"faltam dados de segurança exigidos"}
		return e
	}
	e.Eligible = true
	e.Status = StatusUpdated
	if !met {
		e.Status = StatusPending
		e.Reasons = append(e.Reasons, "versão inferior à mínima exigida")
	}
	if p.RequireFileVault && !*e.Evidence.FileVault {
		e.Status = StatusPending
		e.Reasons = append(e.Reasons, "FileVault desabilitado")
	}
	if p.RequireFirewall && !*e.Evidence.Firewall {
		e.Status = StatusPending
		e.Reasons = append(e.Reasons, "firewall desabilitado")
	}
	return e
}

func attributes[T any](r Resource) (T, error) {
	var a T
	if len(r.Attributes) == 0 {
		return a, userError("recurso Apple sem atributos")
	}
	return a, json.Unmarshal(r.Attributes, &a)
}
