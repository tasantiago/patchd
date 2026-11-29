package applebusiness

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testCredentials(t *testing.T) Credentials {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Credentials{ClientID: "BUSINESSAPI.test", KeyID: "test-key", PrivateKey: k}
}

func TestClientAssertion(t *testing.T) {
	c := testCredentials(t)
	now := time.Now().UTC().Truncate(time.Second)
	jwt, err := ClientAssertion(c, now)
	if err != nil {
		t.Fatal(err)
	}
	p := strings.Split(jwt, ".")
	if len(p) != 3 {
		t.Fatal("JWT segments")
	}
	decode := func(s string) map[string]any {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	h, claims := decode(p[0]), decode(p[1])
	if h["alg"] != "ES256" || h["kid"] != c.KeyID || claims["aud"] != TokenAudience || claims["iss"] != c.ClientID || claims["sub"] != c.ClientID || claims["jti"] == "" {
		t.Fatal("claims")
	}
	if claims["iat"] != float64(now.Add(-30*time.Second).Unix()) || claims["exp"] != float64(now.Add(5*time.Minute).Unix()) {
		t.Fatal("expiration")
	}
	sig, _ := base64.RawURLEncoding.DecodeString(p[2])
	sum := sha256.Sum256([]byte(p[0] + "." + p[1]))
	if len(sig) != 64 || !ecdsa.Verify(&c.PrivateKey.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("ES256 signature")
	}
	other, _ := ClientAssertion(c, now)
	if decode(strings.Split(other, ".")[1])["jti"] == claims["jti"] {
		t.Fatal("reused assertion")
	}
	der, _ := x509.MarshalPKCS8PrivateKey(c.PrivateKey)
	key, err := ParsePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil || KeyFingerprint(key) != KeyFingerprint(c.PrivateKey) {
		t.Fatal("PEM roundtrip", err)
	}
	if _, err := ParsePrivateKey([]byte("secret garbage")); err == nil || strings.Contains(err.Error(), "secret garbage") {
		t.Fatal("invalid PEM leaked")
	}
	if _, err := ClientAssertion(Credentials{}, now); err == nil {
		t.Fatal("empty credentials accepted")
	}
}

func mockClient(t *testing.T, handler http.HandlerFunc, now func() time.Time) *Client {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	c, err := NewClient(testCredentials(t), Options{HTTP: s.Client(), BaseURL: s.URL + "/v1/", TokenURL: s.URL + "/token", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	c.wait = func(context.Context, time.Duration) error { return nil }
	return c
}

func tokenResponse(w http.ResponseWriter) {
	fmt.Fprint(w, `{"access_token":"test-secret-token","token_type":"Bearer","expires_in":3600,"scope":"business.api"}`)
}

func TestTokenSingleFlightAndRefresh(t *testing.T) {
	var n atomic.Int32
	var clock atomic.Int64
	clock.Store(time.Now().Unix())
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Unix(clock.Load(), 0).UTC().Format(http.TimeFormat))
		if r.URL.Path == "/token" {
			n.Add(1)
			if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("scope") != Scope || r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_assertion_type") != AssertionType || r.Form.Get("client_assertion") == "" {
				t.Error("OAuth form")
			}
			tokenResponse(w)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-secret-token" {
			t.Error("bearer missing")
		}
		fmt.Fprint(w, `{"data":[]}`)
	}, func() time.Time { return time.Unix(clock.Load(), 0) })
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if _, e := c.OrgDevices(context.Background()); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Fatalf("%d token requests", n.Load())
	}
	clock.Add(3570)
	if _, e := c.OrgDevices(context.Background()); e != nil {
		t.Fatal(e)
	}
	if n.Load() != 2 {
		t.Fatal("token did not renew before expiry")
	}
}

func TestPaginationAndOriginProtection(t *testing.T) {
	for _, mode := range []string{"next", "cursor", "loop", "foreign", "invalid", "duplicate", "empty"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					tokenResponse(w)
					return
				}
				calls.Add(1)
				if r.URL.Query().Get("cursor") == "opaque" {
					fmt.Fprint(w, `{"data":[{"type":"orgDevices","id":"two"}]}`)
					return
				}
				switch mode {
				case "next":
					fmt.Fprint(w, `{"data":[{"type":"orgDevices","id":"one"}],"links":{"next":"orgDevices?cursor=opaque"}}`)
				case "cursor":
					fmt.Fprint(w, `{"data":[{"type":"orgDevices","id":"one"}],"meta":{"paging":{"nextCursor":"opaque"}}}`)
				case "foreign":
					fmt.Fprint(w, `{"data":[{"type":"orgDevices","id":"one"}],"links":{"next":"https://evil.example/v1/orgDevices"}}`)
				case "loop":
					fmt.Fprint(w, `{"data":[{"type":"orgDevices","id":"one"}],"links":{"next":"orgDevices"}}`)
				case "duplicate":
					fmt.Fprint(w, `{"data":[{"type":"orgDevices","id":"one"},{"type":"orgDevices","id":"one"}]}`)
				case "empty":
					fmt.Fprint(w, `{"data":[],"links":{"next":"orgDevices?cursor=opaque"}}`)
				case "invalid":
					fmt.Fprint(w, `{"data":null}`)
				}
			}, nil)
			got, err := c.OrgDevices(context.Background())
			if mode == "next" || mode == "cursor" {
				if err != nil || len(got) != 2 {
					t.Fatal(got, err)
				}
			} else if err == nil || got != nil {
				t.Fatal("incomplete pagination accepted", got, err)
			}
			if mode == "foreign" && calls.Load() != 1 {
				t.Fatal("followed foreign origin")
			}
		})
	}
}

func TestRetryAndUnknownWrites(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 409, 422, 429, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					tokenResponse(w)
					return
				}
				calls.Add(1)
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"errors":[{"code":"DENIED","detail":"test-secret-token private-key JWT"}]}`)
			}, nil)
			var delays []time.Duration
			c.wait = func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil }
			_, err := c.OrgDevices(context.Background())
			var ae *APIError
			if !errors.As(err, &ae) || ae.Status != status || strings.Contains(err.Error(), "test-secret-token") {
				t.Fatal(err)
			}
			want := int32(1)
			if status == 401 {
				want = 2
			}
			if status == 429 || status >= 500 {
				want = 4
			}
			if calls.Load() != want {
				t.Fatalf("GET calls %d want %d", calls.Load(), want)
			}
			for _, d := range delays {
				if d < 2*time.Second {
					t.Fatal("ignored Retry-After")
				}
			}
			calls.Store(0)
			err = c.AssociateDevices(context.Background(), "bp", []string{"dev"})
			if !errors.As(err, &ae) || calls.Load() != 1 || ae.Uncertain != (status >= 500) {
				t.Fatal("write repeated or uncertainty lost", calls.Load(), err)
			}
		})
	}
}

func TestAssociation204IsOnlyAcknowledgement(t *testing.T) {
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			tokenResponse(w)
			return
		}
		if r.URL.Path != "/v1/blueprints/bp/relationships/orgDevices" || r.Method != "POST" {
			t.Error("wrong endpoint")
		}
		var b struct{ Data []Linkage }
		if json.NewDecoder(r.Body).Decode(&b) != nil || len(b.Data) != 1 || b.Data[0].Type != "orgDevices" || b.Data[0].ID != "mac" {
			t.Error("wrong linkage")
		}
		w.WriteHeader(204)
	}, nil)
	if err := c.AssociateDevices(context.Background(), "bp", []string{"mac"}); err != nil {
		t.Fatal(err)
	}
	var d DetailAttributes
	if json.Unmarshal([]byte(`{"osVersion":"26.1"}`), &d) != nil || d.FileVault != nil || d.Firewall != nil || d.LastCheckIn != nil {
		t.Fatal("missing values became false")
	}
}

func TestTLSClockAndMalformedResponses(t *testing.T) {
	h := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // #nosec G402 -- verify insecure clients are rejected
	if _, e := NewClient(testCredentials(t), Options{HTTP: h}); e == nil {
		t.Fatal("disabled TLS accepted")
	}
	if _, e := NewClient(testCredentials(t), Options{BaseURL: "https://evil.example/v1/"}); e == nil {
		t.Fatal("untrusted endpoint")
	}
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(10*time.Minute).UTC().Format(http.TimeFormat))
		tokenResponse(w)
	}, nil)
	if _, e := c.OrgDevices(context.Background()); e == nil || !strings.Contains(e.Error(), "NTP") {
		t.Fatal("clock skew not reported", e)
	}
	c = mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			tokenResponse(w)
			return
		}
		fmt.Fprint(w, "<html>test-secret-token</html>")
	}, nil)
	if _, e := c.OrgDevices(context.Background()); e == nil || strings.Contains(e.Error(), "test-secret-token") {
		t.Fatal("invalid response accepted or leaked", e)
	}
}
