package applebusiness

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 16 << 20

type Options struct {
	Timeout    time.Duration
	Concurrent int
	HTTP       *http.Client
	// Alternate HTTPS loopback endpoints are exclusively for isolated simulated tests.
	// They are never supplied by the panel, database, environment or an Apple response.
	BaseURL, TokenURL string
	Now               func() time.Time
}

type Client struct {
	credentials Credentials
	http        *http.Client
	base        *url.URL
	tokenURL    string
	semaphore   chan struct{}
	token       tokenCache
	now         func() time.Time
	wait        func(context.Context, time.Duration) error
}

func NewClient(credentials Credentials, options Options) (*Client, error) {
	if credentials.ClientID == "" || credentials.KeyID == "" || credentials.PrivateKey == nil {
		return nil, userError("credenciais Apple incompletas")
	}
	if options.Timeout == 0 {
		options.Timeout = 30 * time.Second
	}
	if options.Timeout < time.Second || options.Timeout > 5*time.Minute {
		return nil, userError("timeout deve ficar entre 1 segundo e 5 minutos")
	}
	if options.Concurrent == 0 {
		options.Concurrent = 4
	}
	if options.Concurrent < 1 || options.Concurrent > 32 {
		return nil, userError("concorrência deve ficar entre 1 e 32")
	}
	base, err := endpoint(options.BaseURL, APIBaseURL)
	if err != nil {
		return nil, err
	}
	token, err := endpoint(options.TokenURL, TokenEndpoint)
	if err != nil {
		return nil, err
	}
	var hc http.Client
	if options.HTTP != nil {
		hc = *options.HTTP
	} else {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		hc.Transport = t
	}
	if t, ok := hc.Transport.(*http.Transport); ok && t.TLSClientConfig != nil && t.TLSClientConfig.InsecureSkipVerify {
		return nil, userError("validação TLS não pode ser desabilitada")
	}
	hc.Timeout = options.Timeout
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &Client{credentials: credentials, http: &hc, base: base, tokenURL: token.String(), semaphore: make(chan struct{}, options.Concurrent), now: now, wait: waitContext}, nil
}

func endpoint(value, official string) (*url.URL, error) {
	if value == "" {
		value = official
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, userError("endereço Apple inválido: HTTPS obrigatório")
	}
	if value != official {
		ip := net.ParseIP(u.Hostname())
		if ip == nil || !ip.IsLoopback() {
			return nil, userError("endereço alternativo permitido apenas em testes HTTPS locais")
		}
	}
	return u, nil
}

// APIError intentionally excludes remote response messages, URLs containing query
// strings, tokens, JWTs and credentials. Unknown writes require reconciliation.
type APIError struct {
	Status               int
	Code                 string
	RetryAfter           time.Duration
	Temporary, Uncertain bool
}

func (e *APIError) Error() string {
	if e.Uncertain {
		return "Apple Business: resultado da alteração não confirmado; sincronize antes de repetir"
	}
	if e.Status == 0 {
		return "Apple Business: falha de comunicação; confira DNS, conexão e TLS"
	}
	return fmt.Sprintf("Apple Business: HTTP %d (%s)", e.Status, e.Code)
}

func transportError(ctx context.Context, err error, write bool) error {
	if ctx.Err() != nil {
		return &APIError{Code: "INTERRUPTED", Temporary: true, Uncertain: write}
	}
	return &APIError{Code: "NETWORK_OR_TLS", Temporary: true, Uncertain: write}
}

func responseError(resp *http.Response, write bool, now time.Time) error {
	e := &APIError{Status: resp.StatusCode, Code: http.StatusText(resp.StatusCode), Temporary: resp.StatusCode == 429 || resp.StatusCode >= 500,
		Uncertain: write && resp.StatusCode >= 500}
	// Never copy remote error fields: even a code can contain an echoed secret.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
		e.RetryAfter = time.Duration(min(n, 86400)) * time.Second
	} else if at, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil && at.After(now) {
		e.RetryAfter = min(at.Sub(now), 24*time.Hour)
	}
	return e
}

func waitContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func jitter(attempt int) time.Duration {
	var n [4]byte
	_, _ = rand.Read(n[:])
	base := 250 * time.Millisecond * time.Duration(1<<min(max(attempt, 0), 3))
	return base + time.Duration(binary.BigEndian.Uint32(n[:]))%(base+1)
}

type httpResult struct{ status int }

func (c *Client) request(ctx context.Context, method, path string, body any, out any) error {
	var metadata *httpResult
	if capture, ok := out.(*httpResult); ok {
		metadata = capture
		out = nil
	}
	u, err := url.Parse(path)
	if err != nil {
		return userError("caminho Apple inválido")
	}
	u = c.base.ResolveReference(u)
	if u.Scheme != c.base.Scheme || u.Host != c.base.Host || u.User != nil || u.Fragment != "" || !strings.HasPrefix(u.Path, c.base.Path) {
		return userError("link de paginação fora da origem Apple recusado")
	}
	var payload []byte
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return userError("solicitação Apple inválida")
		}
	}
	select {
	case c.semaphore <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.semaphore }()
	write := method != http.MethodGet
	for attempt := 0; attempt < 4; attempt++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(payload))
		if err != nil {
			return userError("requisição Apple inválida")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			err = transportError(ctx, err, write)
		} else {
			if metadata != nil {
				metadata.status = resp.StatusCode
			}
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusNoContent || out == nil {
					_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
					return nil
				}
				data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
				if readErr != nil || len(data) > maxResponseBytes || json.Unmarshal(data, out) != nil {
					return &APIError{Code: "INVALID_RESPONSE", Uncertain: write}
				}
				return nil
			}
			err = responseError(resp, write, c.now())
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusUnauthorized {
				c.invalidateToken(token)
				if !write && attempt == 0 {
					continue
				}
			}
		}
		var apiErr *APIError
		if write || !errors.As(err, &apiErr) || !apiErr.Temporary || attempt == 3 {
			return err
		}
		delay := max(jitter(attempt), apiErr.RetryAfter)
		// Do not silently ignore Retry-After or block the integration worker for hours.
		// Its persisted scheduler will pick up the next run after this date.
		if delay > 30*time.Second {
			return err
		}
		if err := c.wait(ctx, delay); err != nil {
			return err
		}
	}
	return userError("Apple Business: tentativas esgotadas")
}

// List follows links or the documented opaque cursor, detects loops, malformed
// pages and duplicates. A caller only commits absence/removal after full success.
func (c *Client) List(ctx context.Context, path string) ([]Resource, error) {
	var all []Resource
	seenPages := map[string]bool{}
	seenIDs := map[string]bool{}
	for page := 0; path != ""; page++ {
		if page >= 10000 || seenPages[path] {
			return nil, userError("Apple Business: paginação incompleta ou repetida")
		}
		seenPages[path] = true
		var response ListResponse
		if err := c.request(ctx, http.MethodGet, path, nil, &response); err != nil {
			return nil, err
		}
		if response.Data == nil || len(response.Errors) > 0 {
			return nil, userError("Apple Business: página sem dados válidos")
		}
		for _, r := range response.Data {
			if !ValidID(r.ID) || r.Type == "" || seenIDs[r.Type+":"+r.ID] {
				return nil, userError("Apple Business: identificador repetido ou inválido na paginação")
			}
			seenIDs[r.Type+":"+r.ID] = true
			all = append(all, r)
		}
		next := response.Links.Next
		if next == "" && response.Meta.Paging.NextCursor != "" {
			u, err := url.Parse(path)
			if err != nil {
				return nil, userError("cursor Apple inválido")
			}
			q := u.Query()
			q.Set("cursor", response.Meta.Paging.NextCursor)
			u.RawQuery = q.Encode()
			next = u.String()
		}
		if next != "" && len(response.Data) == 0 {
			return nil, userError("Apple Business: página vazia com continuação")
		}
		path = next
	}
	return all, nil
}

func (c *Client) Get(ctx context.Context, path string) (Resource, error) {
	var r ResourceResponse
	err := c.request(ctx, http.MethodGet, path, nil, &r)
	if err == nil && (!ValidID(r.Data.ID) || len(r.Errors) > 0) {
		err = userError("Apple Business: recurso inválido")
	}
	return r.Data, err
}

func (c *Client) TestConnection(ctx context.Context) error {
	_, err := c.List(ctx, "orgDevices")
	return err
}
