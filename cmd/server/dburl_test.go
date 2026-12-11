package main

import (
	"strings"
	"testing"
)

// A URL do banco no log "servidor iniciado": nenhuma senha aparece (nem a do usuário, nem a
// do parâmetro password, nem a da chave do certificado do cliente, sslpassword), e o resto
// fica para ajudar no diagnóstico.
func TestURLDoBancoNoLog(t *testing.T) {
	casos := []struct{ url, sem, com string }{
		{"postgres://patchd:segredo1@db.exemplo.local:5432/patchd?sslmode=require", "segredo1", "db.exemplo.local:5432"},
		{"postgres://patchd@db.exemplo.local/patchd?password=segredo2&sslmode=disable", "segredo2", "sslmode=disable"},
		{"postgresql://patchd@db.exemplo.local/patchd?sslmode=verify-full&sslkey=/run/k.pem&sslpassword=segredo3", "segredo3", "sslkey="},
		{"postgres://patchd@db.exemplo.local/patchd?Password=segredo4", "segredo4", "patchd@db.exemplo.local"},
	}
	for _, c := range casos {
		got := redactDatabaseURL(c.url)
		if strings.Contains(got, c.sem) || !strings.Contains(got, c.com) {
			t.Errorf("%s → %s", c.url, got)
		}
	}
	if got := redactDatabaseURL("postgres://patchd@db.exemplo.local/patchd"); got != "postgres://patchd@db.exemplo.local/patchd" {
		t.Errorf("sem senha mudou: %s", got)
	}
	if redactDatabaseURL("") != "" || redactDatabaseURL("postgres://a b\x7f:segredo5@x") == "postgres://a b\x7f:segredo5@x" {
		t.Error("vazia ou inválida")
	}
}

// A conferência da URL: só postgres:// ou postgresql://, com host; o erro não repete a URL
// (que pode ter a senha).
func TestConferenciaDaURLDoBanco(t *testing.T) {
	for _, ok := range []string{"postgres://u:p@h/db", "postgresql://h:5432/db?sslmode=require"} {
		if err := validateDatabaseURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, ruim := range []string{"mysql://u:segredo6@h/db", "postgres:///db", "host=h password=segredo6", "postgres://u:segredo6@h:porta/db"} {
		err := validateDatabaseURL(ruim)
		if err == nil {
			t.Errorf("%s: aceita", ruim)
			continue
		}
		if strings.Contains(err.Error(), "segredo6") {
			t.Errorf("o erro repete a senha: %v", err)
		}
	}
	if !isDigits("2026") || isDigits("") || isDigits("20a6") || isDigits("-1") {
		t.Error("isDigits")
	}
}
