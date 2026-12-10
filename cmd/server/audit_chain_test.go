package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// "patchd-server audit -verify" e a âncora no log (migração 0097).
func TestConferenciaEAncoraDaTrilha(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	for _, a := range []string{"patch.aprovar", "job.criar", "maquina.acesso_remoto"} {
		if err := st.RecordAudit(ctx, store.AuditEvent{Username: "thyago", Action: a}); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb bytes.Buffer
	if code := auditCommand(ctx, st, []string{"-verify"}, time.Now(), &out, &errb); code != exitOK ||
		!strings.Contains(out.String(), "trilha íntegra: 3 eventos encadeados (do 1 ao 3)") || !strings.Contains(out.String(), "último: id 3, hash ") {
		t.Fatalf("verify: %d %q %q", code, out.String(), errb.String())
	}
	var log bytes.Buffer
	logAuditAnchor(ctx, slog.New(slog.NewTextHandler(&log, nil)), st)
	_, hash, _ := st.AuditAnchor(ctx)
	if !strings.Contains(log.String(), "auditoria: âncora") || !strings.Contains(log.String(), "ultimo_id=3") || !strings.Contains(log.String(), hash) {
		t.Fatalf("âncora: %s", log.String())
	}
	// Trilha vazia: nada no log.
	log.Reset()
	logAuditAnchor(ctx, slog.New(slog.NewTextHandler(&log, nil)), store.NewMemory())
	if log.Len() != 0 {
		t.Fatalf("âncora sem eventos: %s", log.String())
	}
}
