// Package visionone lê a API do Trend Vision One (docs/visionone.md): o inventário de
// endpoints da proteção (o agente do antivírus e o sensor), as CVEs vistas em cada
// dispositivo, com as correções que a Trend indica (KBs do Windows, pacotes do Linux), e o
// risco de cada dispositivo. Só leitura: nenhuma chamada muda nada no Vision One.
package visionone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Region é uma região da API do Vision One (a da conta: o endereço do console mostra).
type Region struct {
	ID, Label, Host string
}

// Regions: as regiões da documentação oficial. O host vem só daqui: nem o painel nem uma
// resposta da API escolhem para onde o token vai.
var Regions = []Region{
	{"us", "Estados Unidos", "api.xdr.trendmicro.com"},
	{"eu", "Alemanha", "api.eu.xdr.trendmicro.com"},
	{"sg", "Singapura", "api.sg.xdr.trendmicro.com"},
	{"jp", "Japão", "api.xdr.trendmicro.co.jp"},
	{"au", "Austrália", "api.au.xdr.trendmicro.com"},
	{"in", "Índia", "api.in.xdr.trendmicro.com"},
	{"mea", "Emirados Árabes Unidos", "api.mea.xdr.trendmicro.com"},
	{"uk", "Reino Unido", "api.uk.xdr.trendmicro.com"},
	{"ca", "Canadá", "api.ca.xdr.trendmicro.com"},
}

// RegionByID: a região pelo identificador ("us", "eu"...).
func RegionByID(id string) (Region, bool) {
	for _, r := range Regions {
		if r.ID == id {
			return r, true
		}
	}
	return Region{}, false
}

// Erros que o painel explica.
var (
	ErrUnauthorized = errors.New("o Vision One recusou o token (expirado, revogado ou de outra região)")
	ErrForbidden    = errors.New("o token não tem permissão para esta consulta, ou a conta não tem créditos alocados ao Cyber Risk Exposure Management")
)

// Limites de uma leitura: páginas, itens e o tamanho de cada resposta.
const (
	maxPages         = 400
	maxItems         = 200000
	maxResponseBytes = 32 << 20
	maxRetryWait     = 60 * time.Second
	maxTokenLen      = 8192
)

// Options: o cliente HTTP e, só nos testes, outro endereço (https em loopback).
type Options struct {
	HTTP    *http.Client
	BaseURL string // testes
	Wait    func(context.Context, time.Duration) error
}

// Client fala com a API de uma região.
type Client struct {
	base  *url.URL
	token string
	http  *http.Client
	wait  func(context.Context, time.Duration) error
}

// NewClient: o cliente da região com o token (Bearer). O token nunca entra em URL, erro ou log.
func NewClient(region, token string, o Options) (*Client, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > maxTokenLen || strings.ContainsAny(token, "\r\n\t ") {
		return nil, errors.New("token do Vision One ausente ou fora do formato")
	}
	var base *url.URL
	switch {
	case o.BaseURL != "":
		u, err := url.Parse(o.BaseURL)
		if err != nil || u.Scheme != "https" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
			return nil, errors.New("endereço alternativo só para testes (https em loopback)")
		}
		base = u
	default:
		r, ok := RegionByID(region)
		if !ok {
			return nil, fmt.Errorf("região %q desconhecida", region)
		}
		base = &url.URL{Scheme: "https", Host: r.Host}
	}
	hc := o.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	// Sem seguir redirecionamento: o token iria junto para outro lugar.
	cp := *hc
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	wait := o.Wait
	if wait == nil {
		wait = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	return &Client{base: base, token: token, http: &cp, wait: wait}, nil
}

// page é uma página de lista do Vision One.
type page[T any] struct {
	Items    []T    `json:"items"`
	NextLink string `json:"nextLink"`
}

// list lê todas as páginas de path, seguindo o nextLink só no mesmo host e no mesmo caminho.
func list[T any](ctx context.Context, c *Client, path string, query url.Values) ([]T, error) {
	u := *c.base
	u.Path = path
	u.RawQuery = query.Encode()
	next := u.String()
	var out []T
	for pages := 0; next != ""; pages++ {
		if pages >= maxPages {
			return out, fmt.Errorf("%s: mais de %d páginas", path, maxPages)
		}
		var p page[T]
		if err := c.get(ctx, next, &p); err != nil {
			return out, err
		}
		out = append(out, p.Items...)
		if len(out) > maxItems {
			return out, fmt.Errorf("%s: mais de %d itens", path, maxItems)
		}
		next = ""
		if link := strings.TrimSpace(p.NextLink); link != "" {
			n, err := url.Parse(link)
			if err != nil || n.Scheme != c.base.Scheme || n.Host != c.base.Host || n.Path != path || n.User != nil {
				return out, fmt.Errorf("%s: o nextLink aponta para outro endereço; leitura interrompida", path)
			}
			next = n.String()
		}
	}
	return out, nil
}

// get faz o GET com o token, esperando o Retry-After nas respostas 429 e 503 (até 3 vezes).
func (c *Client) get(ctx context.Context, link string, v any) error {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "patchd")
		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("vision one: %w", err) // a URL não tem o token: ele vai só no cabeçalho
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		_ = resp.Body.Close()
		switch {
		case (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < 3:
			d := 5 * time.Second << attempt
			if s, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && s >= 0 {
				d = time.Duration(s) * time.Second
			}
			if err := c.wait(ctx, min(d, maxRetryWait)); err != nil {
				return err
			}
			continue
		case resp.StatusCode == http.StatusUnauthorized:
			return ErrUnauthorized
		case resp.StatusCode == http.StatusForbidden:
			return ErrForbidden
		case resp.StatusCode != http.StatusOK:
			return fmt.Errorf("vision one: HTTP %d em %s", resp.StatusCode, req.URL.Path)
		case readErr != nil:
			return fmt.Errorf("vision one: %w", readErr)
		case len(body) > maxResponseBytes:
			return fmt.Errorf("vision one: resposta de %s maior que %d MiB", req.URL.Path, maxResponseBytes>>20)
		}
		if err := json.Unmarshal(body, v); err != nil {
			return fmt.Errorf("vision one: resposta de %s ilegível: %w", req.URL.Path, err)
		}
		return nil
	}
}

// Endpoints: o inventário de endpoints (o agente de proteção e o sensor), 1000 por página.
func (c *Client) Endpoints(ctx context.Context) ([]Endpoint, error) {
	return list[Endpoint](ctx, c, "/v3.0/endpointSecurity/endpoints", url.Values{"top": {"1000"}})
}

// VulnerableDevices: os dispositivos com CVEs detectadas, com as correções indicadas.
func (c *Client) VulnerableDevices(ctx context.Context) ([]VulnerableDevice, error) {
	return list[VulnerableDevice](ctx, c, "/v3.0/asrm/vulnerableDevices", url.Values{"top": {"200"}, "cveDetectionStatus": {"affected"}})
}

// HighRiskDevices: os dispositivos com o índice de risco.
func (c *Client) HighRiskDevices(ctx context.Context) ([]RiskDevice, error) {
	return list[RiskDevice](ctx, c, "/v3.0/asrm/highRiskDevices", url.Values{"top": {"1000"}})
}

// Test confere o token com a consulta mais leve (uma página de 10 endpoints).
func (c *Client) Test(ctx context.Context) error {
	u := *c.base
	u.Path = "/v3.0/endpointSecurity/endpoints"
	u.RawQuery = url.Values{"top": {"10"}}.Encode()
	var p page[Endpoint]
	return c.get(ctx, u.String(), &p)
}
