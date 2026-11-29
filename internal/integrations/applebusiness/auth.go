// Package applebusiness implements the documented Apple Business JSON:API. It never
// sends MDM commands: software update policies are associated through Blueprints.
package applebusiness

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	APIBaseURL = "https://api-business.apple.com/v1/"
	// The official OAuth article specifies this audience; its token request example
	// uses the non-v2 URL below. Keep these separate, rather than guessing a URL.
	TokenAudience = "https://account.apple.com/auth/oauth2/v2/token" // #nosec G101 -- public OAuth audience, not a credential
	TokenEndpoint = "https://account.apple.com/auth/oauth2/token"    // #nosec G101 -- public OAuth endpoint, not a credential
	Scope         = "business.api"
	AssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
)

type Credentials struct {
	ClientID, KeyID string
	PrivateKey      *ecdsa.PrivateKey
}

// ParsePrivateKey accepts Apple's P-256 PEM, never returning the supplied content
// in an error. The caller seals the original bytes with the existing secret store.
func ParsePrivateKey(raw []byte) (*ecdsa.PrivateKey, error) {
	b, rest := pem.Decode(raw)
	if b == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, userError("chave PEM inválida: informe uma única chave privada P-256")
	}
	var value any
	var err error
	switch b.Type {
	case "PRIVATE KEY":
		value, err = x509.ParsePKCS8PrivateKey(b.Bytes)
	case "EC PRIVATE KEY":
		value, err = x509.ParseECPrivateKey(b.Bytes)
	default:
		return nil, userError("formato da chave PEM não suportado")
	}
	key, ok := value.(*ecdsa.PrivateKey)
	if err != nil || !ok || key.Curve != elliptic.P256() {
		return nil, userError("a chave deve ser EC P-256 para assinatura ES256")
	}
	return key, nil
}

func KeyFingerprint(key *ecdsa.PrivateKey) string {
	if key == nil {
		return ""
	}
	b, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

func ClientAssertion(c Credentials, now time.Time) (string, error) {
	if c.PrivateKey == nil || c.PrivateKey.Curve != elliptic.P256() || c.ClientID == "" || c.KeyID == "" {
		return "", userError("credenciais Apple Business incompletas ou inválidas")
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", userError("não foi possível gerar a identificação da autenticação")
	}
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": c.KeyID, "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{"iss": c.ClientID, "sub": c.ClientID, "aud": TokenAudience,
		"iat": now.Add(-30 * time.Second).Unix(), "exp": now.Add(5 * time.Minute).Unix(), "jti": hex.EncodeToString(id)})
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	hash := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, c.PrivateKey, hash[:])
	if err != nil {
		return "", userError("não foi possível assinar a autenticação Apple")
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

type tokenCache struct {
	mu                                  sync.Mutex
	value                               string
	expires, refreshAt, authenticatedAt time.Time
	refreshing                          chan struct{}
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	for {
		c.token.mu.Lock()
		if c.token.value != "" && c.now().Before(c.token.refreshAt) {
			value := c.token.value
			c.token.mu.Unlock()
			return value, nil
		}
		if ch := c.token.refreshing; ch != nil {
			c.token.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-ch:
				continue
			}
		}
		ch := make(chan struct{})
		c.token.refreshing = ch
		c.token.mu.Unlock()
		value, ttl, err := c.requestToken(ctx)
		c.token.mu.Lock()
		if err == nil {
			now := c.now()
			c.token.value = value
			c.token.expires = now.Add(ttl)
			c.token.refreshAt = c.token.expires.Add(-min(time.Minute, ttl/10))
			c.token.authenticatedAt = now
		}
		c.token.refreshing = nil
		close(ch)
		c.token.mu.Unlock()
		return value, err
	}
}

func (c *Client) invalidateToken(value string) {
	c.token.mu.Lock()
	defer c.token.mu.Unlock()
	if c.token.value == value {
		c.token.value = ""
		c.token.refreshAt = time.Time{}
	}
}

func (c *Client) AuthenticatedAt() time.Time {
	c.token.mu.Lock()
	defer c.token.mu.Unlock()
	return c.token.authenticatedAt
}

func (c *Client) requestToken(ctx context.Context) (string, time.Duration, error) {
	assertion, err := ClientAssertion(c.credentials, c.now())
	if err != nil {
		return "", 0, err
	}
	form := url.Values{"client_id": {c.credentials.ClientID}, "scope": {Scope}, "grant_type": {"client_credentials"},
		"client_assertion_type": {AssertionType}, "client_assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, userError("endereço de autenticação inválido")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", 0, transportError(ctx, err, false)
	}
	defer resp.Body.Close()
	if remote, e := http.ParseTime(resp.Header.Get("Date")); e == nil && absDuration(remote.Sub(c.now())) > 5*time.Minute {
		return "", 0, userError("horário do servidor difere da Apple em mais de 5 minutos; confira a sincronização NTP")
	}
	if resp.StatusCode != http.StatusOK {
		return "", 0, responseError(resp, false, c.now())
	}
	var result struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
		Scope       string `json:"scope"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil || result.AccessToken == "" ||
		!strings.EqualFold(result.TokenType, "Bearer") || result.ExpiresIn <= 0 || result.ExpiresIn > 86400 {
		return "", 0, userError("resposta de autenticação Apple inválida")
	}
	found := false
	for _, s := range strings.Fields(result.Scope) {
		found = found || s == Scope
	}
	if !found {
		return "", 0, userError("autenticação sem o escopo obrigatório " + Scope)
	}
	return result.AccessToken, time.Duration(result.ExpiresIn) * time.Second, nil
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
