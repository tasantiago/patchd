package api

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Todas as capacidades que existem cabem no que o servidor guarda. Até dezembro de 2026 o
// limite era 16, e o agente do Windows passou a anunciar 17: a última da lista (desligar-v1)
// sumia em silêncio, e o servidor deixava de mandar o job desligar a essas máquinas.
func TestTodasAsCapacidadesCabem(t *testing.T) {
	files, _ := filepath.Glob("../protocol/*.go")
	re := regexp.MustCompile(`(?m)^(?:const )?\s*Capability\w+\s*=\s*"([a-z0-9-]+)"`)
	var all []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			all = append(all, m[1])
		}
	}
	if len(all) < 17 {
		t.Fatalf("só %d capacidades achadas no protocolo: a leitura mudou?", len(all))
	}
	if len(all) > protocol.MaxCapabilities-8 {
		t.Errorf("%d capacidades, perto do limite de %d: suba protocol.MaxCapabilities", len(all), protocol.MaxCapabilities)
	}
	// Na ordem em que o agente anuncia, desligar-v1 vem por último.
	order := append(slices.DeleteFunc(slices.Clone(all), func(c string) bool { return c == protocol.CapabilityShutdown }), protocol.CapabilityShutdown)
	got := agentCaps(order)
	if len(got) != len(all) || !slices.Contains(got, protocol.CapabilityShutdown) || !slices.Contains(got, protocol.CapabilityScreen) {
		t.Fatalf("guardadas %d de %d: %v", len(got), len(all), got)
	}
}
