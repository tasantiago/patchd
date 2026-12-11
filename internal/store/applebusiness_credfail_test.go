package store

import (
	"context"
	"strings"
	"testing"
	"time"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/machinebox"
)

// A credencial guardada que não abre (a chave mestra trocada): a sincronização fica registrada
// como falha, com o motivo para o painel e a próxima tentativa adiada; o "Sincronizar agora"
// sai da fila. Antes, a falha vinha antes de registrar a execução: o pedido ficava na fila para
// sempre e o laço tentava a cada minuto, sem nada no painel.
func TestAppleCredencialQueNaoAbreFicaRegistrada(t *testing.T) {
	pg, _, _, _ := newAppleTest(t)
	ctx := context.Background()
	outra, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	svc := ab.NewService(pg, outra)
	if err := svc.RequestSync(ctx, "test-admin"); err != nil {
		t.Fatal(err)
	}
	antes := time.Now().UTC()
	if err := svc.Sync(ctx, "scheduler"); err == nil || !strings.Contains(err.Error(), "credencial") {
		t.Fatalf("sync com a credencial que não abre: %v", err)
	}
	if pedido, err := pg.SyncRequested(ctx); err != nil || pedido {
		t.Errorf("o pedido ficou na fila: %v %v", pedido, err)
	}
	runs, err := pg.SyncHistory(ctx, 10)
	if err != nil || len(runs) == 0 || runs[0].State != "failed" || runs[0].By != "test-admin" || len(runs[0].Errors) == 0 ||
		!strings.Contains(runs[0].Errors[len(runs[0].Errors)-1], "credencial") {
		t.Fatalf("execução: %+v %v", runs, err)
	}
	c, err := pg.Integration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.LastError, "credencial") || c.NextSync == nil || c.NextSync.Before(antes.Add(10*time.Minute)) {
		t.Errorf("painel: último erro %q, próxima %v", c.LastError, c.NextSync)
	}
}
