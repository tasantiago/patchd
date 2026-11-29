package api

import (
	"io"
	"net/http"
	"strings"
)

func (a *api) appleWebhookAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		signature := r.Header.Get("x-apple-signature")
		if !strings.HasPrefix(signature, "hmacsha256=") || a.apple == nil {
			http.Error(w, "Notificação não autenticada.", 401)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "Notificação inválida.", 400)
			return
		}
		if err = a.apple.AcceptWebhook(r.Context(), raw, signature); err != nil {
			http.Error(w, "Notificação recusada.", 401)
			return
		}
		next(w, r)
	}
}
func (a *api) appleWebhook(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
