package applebusiness

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/machinebox"
)

type WebhookRepository interface {
	QueueAppleWebhook(context.Context, string, time.Time) (bool, error)
}

// AcceptWebhook supports the documented WebhookDelivery resource, authenticating
// the exact bytes. Notifications only request a refresh; they never prove an OS
// update was installed. Polling remains independent of this optional receiver.
func (s *Service) AcceptWebhook(ctx context.Context, raw []byte, signature string) error {
	if len(raw) == 0 || len(raw) > 1<<20 {
		return ErrForbidden
	}
	c, err := s.Repo.Integration(ctx)
	if err != nil {
		return err
	}
	if !c.Enabled || len(c.SealedWebhookSecret) == 0 {
		return ErrForbidden
	}
	secret, err := machinebox.Open(s.Master, webhookPurpose, c.SealedWebhookSecret)
	if err != nil {
		return ErrForbidden
	}
	defer clear(secret)
	prefix, mac, ok := strings.Cut(signature, "=")
	if !ok || prefix != "hmacsha256" {
		return ErrForbidden
	}
	provided, err := hex.DecodeString(mac)
	if err != nil || len(provided) != sha256.Size {
		return ErrForbidden
	}
	h := hmac.New(sha256.New, secret)
	_, _ = h.Write(raw)
	if !hmac.Equal(provided, h.Sum(nil)) {
		return ErrForbidden
	}
	var body struct {
		Data struct {
			ID         string `json:"id"`
			Type       string `json:"type"`
			Attributes struct {
				SentAt    *time.Time `json:"sentDateTime"`
				CreatedAt *time.Time `json:"createdDateTime"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &body) != nil || !ValidID(body.Data.ID) || body.Data.Type != "webhookDeliveries" {
		return errors.New("notificação Apple sem WebhookDelivery válido")
	}
	at := body.Data.Attributes.SentAt
	if at == nil {
		at = body.Data.Attributes.CreatedAt
	}
	if at == nil || absDuration(s.Now().Sub(*at)) > 5*time.Minute {
		return ErrForbidden
	}
	repo, ok := s.Repo.(WebhookRepository)
	if !ok {
		return errors.New("persistência de webhook indisponível")
	}
	if _, err = repo.QueueAppleWebhook(ctx, body.Data.ID, s.Now().Add(7*24*time.Hour)); err != nil {
		return err
	}
	s.signal()
	return nil
}
