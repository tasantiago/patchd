package applebusiness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Resource struct {
	Type          string                  `json:"type"`
	ID            string                  `json:"id"`
	Attributes    json.RawMessage         `json:"attributes,omitempty"`
	Relationships map[string]Relationship `json:"relationships,omitempty"`
	Links         map[string]string       `json:"links,omitempty"`
}
type Relationship struct {
	Data  json.RawMessage   `json:"data,omitempty"`
	Links map[string]string `json:"links,omitempty"`
}
type Linkage struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
type ListResponse struct {
	Data  []Resource `json:"data"`
	Links struct {
		Self string `json:"self"`
		Next string `json:"next"`
	} `json:"links"`
	Meta struct {
		Paging struct {
			NextCursor string `json:"nextCursor"`
			Limit      int    `json:"limit"`
		} `json:"paging"`
	} `json:"meta"`
	Errors []json.RawMessage `json:"errors,omitempty"`
}
type ResourceResponse struct {
	Data   Resource          `json:"data"`
	Errors []json.RawMessage `json:"errors,omitempty"`
}

type OrgAttributes struct {
	SerialNumber   string     `json:"serialNumber"`
	DeviceModel    string     `json:"deviceModel"`
	ProductFamily  string     `json:"productFamily"`
	ProductType    string     `json:"productType"`
	DeviceCapacity string     `json:"deviceCapacity"`
	EthernetMAC    []string   `json:"ethernetMacAddress"`
	WiFiMAC        string     `json:"wifiMacAddress"`
	BluetoothMAC   string     `json:"bluetoothMacAddress"`
	AddedAt        *time.Time `json:"addedToOrgDateTime"`
	ReleasedAt     *time.Time `json:"releasedFromOrgDateTime"`
	UpdatedAt      *time.Time `json:"updatedDateTime"`
	Status         string     `json:"status"`
}
type MDMAttributes struct {
	DeviceName    string `json:"deviceName"`
	ProductFamily string `json:"productFamily"`
	SerialNumber  string `json:"serialNumber"`
}

// Only documented fields. Apple does not document an OS build or a Bootstrap
// Token status here. Missing booleans are unknown, never false.
type DetailAttributes struct {
	DeviceName   string     `json:"deviceName"`
	DeviceModel  string     `json:"deviceModel"`
	SerialNumber string     `json:"serialNumber"`
	Platform     string     `json:"platform"`
	OSVersion    string     `json:"osVersion"`
	FileVault    *bool      `json:"isFileVaultEnabled"`
	Firewall     *bool      `json:"isFirewallEnabled"`
	LastCheckIn  *time.Time `json:"lastCheckInDateTime"`
	StorageTotal *int64     `json:"storageTotalCapacity"`
	StorageFree  *int64     `json:"storageFreeCapacity"`
	EthernetMAC  string     `json:"ethernetMacAddress"`
	WiFiMAC      string     `json:"wifiMacAddress"`
	BluetoothMAC string     `json:"bluetoothMacAddress"`
}
type BlueprintAttributes struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	UpdatedAt   *time.Time `json:"updatedDateTime"`
	CreatedAt   *time.Time `json:"createdDateTime"`
}
type ConfigurationAttributes struct {
	Type           string          `json:"type"`
	Name           string          `json:"name"`
	Platforms      []string        `json:"configuredForPlatforms"`
	CustomSettings json.RawMessage `json:"customSettingsValues"`
}

var resourceID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$`)

func ValidID(id string) bool { return resourceID.MatchString(id) && !strings.Contains(id, "..") }
func resourcePath(kind, id string) (string, error) {
	if !ValidID(id) {
		return "", userError("identificador Apple inválido")
	}
	return kind + "/" + url.PathEscape(id), nil
}

func (c *Client) OrgDevices(ctx context.Context) ([]Resource, error) {
	return c.List(ctx, "orgDevices")
}
func (c *Client) MDMDevices(ctx context.Context) ([]Resource, error) {
	return c.List(ctx, "mdmDevices")
}
func (c *Client) Blueprints(ctx context.Context) ([]Resource, error) {
	return c.List(ctx, "blueprints")
}
func (c *Client) Configurations(ctx context.Context) ([]Resource, error) {
	return c.List(ctx, "configurations")
}
func (c *Client) Device(ctx context.Context, id string) (Resource, error) {
	p, e := resourcePath("orgDevices", id)
	if e != nil {
		return Resource{}, e
	}
	return c.Get(ctx, p)
}
func (c *Client) Details(ctx context.Context, id string) (Resource, error) {
	p, e := resourcePath("mdmDevices", id)
	if e != nil {
		return Resource{}, e
	}
	return c.Get(ctx, p+"/details")
}
func (c *Client) Warranty(ctx context.Context, id string) ([]Resource, error) {
	p, e := resourcePath("orgDevices", id)
	if e != nil {
		return nil, e
	}
	return c.List(ctx, p+"/appleCareCoverage")
}
func (c *Client) Blueprint(ctx context.Context, id string) (Resource, error) {
	p, e := resourcePath("blueprints", id)
	if e != nil {
		return Resource{}, e
	}
	return c.Get(ctx, p)
}
func (c *Client) Configuration(ctx context.Context, id string) (Resource, error) {
	p, e := resourcePath("configurations", id)
	if e != nil {
		return Resource{}, e
	}
	return c.Get(ctx, p)
}

var relationshipTypes = map[string]string{"orgDevices": "orgDevices", "configurations": "configurations", "apps": "apps", "packages": "packages"}

func (c *Client) BlueprintMembers(ctx context.Context, id, kind string) ([]Resource, error) {
	if relationshipTypes[kind] == "" {
		return nil, userError("relacionamento Apple não suportado")
	}
	p, e := resourcePath("blueprints", id)
	if e != nil {
		return nil, e
	}
	return c.List(ctx, p+"/relationships/"+kind)
}

// These methods do not grant authorization. The orchestration service must first
// enforce local permissions, read-only mode, Blueprint authorization and preview.
func (c *Client) CreateBlueprint(ctx context.Context, name, description string) (Resource, error) {
	var r ResourceResponse
	body := map[string]any{"data": map[string]any{"type": "blueprints", "attributes": map[string]string{"name": name, "description": description}}}
	err := c.request(ctx, http.MethodPost, "blueprints", body, &r)
	if err == nil && !ValidID(r.Data.ID) {
		err = &APIError{Code: "INVALID_RESPONSE", Uncertain: true}
	}
	return r.Data, err
}
func (c *Client) UpdateBlueprint(ctx context.Context, id, name, description string) error {
	p, e := resourcePath("blueprints", id)
	if e != nil {
		return e
	}
	body := map[string]any{"data": map[string]any{"type": "blueprints", "id": id, "attributes": map[string]string{"name": name, "description": description}}}
	return c.request(ctx, http.MethodPatch, p, body, nil)
}
func (c *Client) AssociateDevices(ctx context.Context, id string, ids []string) error {
	return c.changeRelationship(ctx, id, "orgDevices", ids, http.MethodPost)
}
func (c *Client) RemoveDevices(ctx context.Context, id string, ids []string) error {
	return c.changeRelationship(ctx, id, "orgDevices", ids, http.MethodDelete)
}
func (c *Client) AssociateConfigurations(ctx context.Context, id string, ids []string) error {
	return c.changeRelationship(ctx, id, "configurations", ids, http.MethodPost)
}
func (c *Client) AssociateDevicesReceipt(ctx context.Context, id string, ids []string) (int, error) {
	capture := &httpResult{}
	err := c.changeRelationship(ctx, id, "orgDevices", ids, http.MethodPost, capture)
	return capture.status, err
}
func (c *Client) RemoveDevicesReceipt(ctx context.Context, id string, ids []string) (int, error) {
	capture := &httpResult{}
	err := c.changeRelationship(ctx, id, "orgDevices", ids, http.MethodDelete, capture)
	return capture.status, err
}

func (c *Client) changeRelationship(ctx context.Context, id, kind string, ids []string, method string, status ...*httpResult) error {
	p, e := resourcePath("blueprints", id)
	if e != nil {
		return e
	}
	if len(ids) == 0 || len(ids) > 100 {
		return userError("associe de 1 a 100 recursos por operação")
	}
	data := make([]Linkage, 0, len(ids))
	for _, id := range ids {
		if !ValidID(id) {
			return userError("identificador de relacionamento inválido")
		}
		data = append(data, Linkage{Type: kind, ID: id})
	}
	var capture any
	if len(status) > 0 {
		capture = status[0]
	}
	return c.request(ctx, method, p+"/relationships/"+kind, map[string]any{"data": data}, capture)
}

// ValidatePermissions only probes documented GETs. It never claims that successful
// reads prove write permission, nor does it mutate an organization to test access.
func (c *Client) ValidatePermissions(ctx context.Context) map[string]error {
	result := map[string]error{}
	for _, kind := range []string{"orgDevices", "mdmDevices", "blueprints", "configurations"} {
		var page ListResponse
		err := c.request(ctx, http.MethodGet, kind+"?limit=1", nil, &page)
		if err == nil && (page.Data == nil || len(page.Errors) > 0) {
			err = userError("resposta de permissões Apple inválida")
		}
		result[kind] = err
	}
	return result
}
