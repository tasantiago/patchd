package store

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Cada trabalho tem a trava dele. Duas chaves iguais não dão erro: um trabalho para enquanto o outro roda.
func TestTravasNaoRepetemONumero(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	key := regexp.MustCompile(`(?m)^const (\w*[lL]ock\w*)(?: int64)? = (0x[0-9a-fA-F_]+|[0-9_]+)\b`)
	seen := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // os arquivos do próprio pacote
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range key.FindAllStringSubmatch(string(b), -1) {
			n := strings.ToLower(strings.ReplaceAll(m[2], "_", ""))
			if was := seen[n]; was != "" {
				t.Errorf("%s e %s usam a mesma trava, %s", was, m[1], n)
			}
			seen[n] = m[1]
		}
	}
	if len(seen) < 10 {
		t.Errorf("só %d travas achadas: a busca do teste envelheceu", len(seen))
	}
}

// O catálogo leva minutos para sincronizar, e as campanhas andam a cada minuto: uma coisa não espera a outra.
func TestCampanhasAndamDuranteOCatalogo(t *testing.T) {
	pg := NewPostgres(bancoDeTeste(t))
	ctx := context.Background()
	unlock, ok, err := pg.TryCatalogLock(ctx)
	if err != nil || !ok {
		t.Fatalf("a trava do catálogo: %v %v", ok, err)
	}
	defer unlock()
	// A trava é do banco inteiro, e outro teste pode estar com ela por um instante.
	for until := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		ok, err := pg.WithAdvisoryLock(ctx, LockCampaigns, func(context.Context) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return
		}
		if time.Now().After(until) {
			t.Fatal("as campanhas pararam com o catálogo sincronizando")
		}
	}
}
