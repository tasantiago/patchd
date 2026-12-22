package api

import (
	"errors"
	"io"
	"net/http"
	"strings"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

func (a *api) appleWebhookAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		signature := r.Header.Get("x-apple-signature")
		if !strings.HasPrefix(signature, "hmacsha256=") || a.apple == nil {
			http.Error(w, "Notificação não autenticada.", http.StatusUnauthorized)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "Notificação inválida.", http.StatusBadRequest)
			return
		}
		if err = a.apple.AcceptWebhook(r.Context(), raw, signature); err != nil {
			switch {
			case errors.Is(err, ab.ErrForbidden):
				http.Error(w, "Notificação recusada.", http.StatusUnauthorized)
			case ab.Refused(err):
				http.Error(w, "Notificação inválida.", http.StatusBadRequest)
			default: // falha daqui, não de quem mandou
				a.logger.Error("notificação da Apple não registrada", "error", err, "request_id", RequestID(r.Context()))
				http.Error(w, "Tente de novo em instantes.", http.StatusServiceUnavailable)
			}
			return
		}
		next(w, r)
	}
}
func (a *api) appleWebhook(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
