package campaign_test

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
)

// O nome da campanha conta em caracteres, como o maxlength="100" do formulário (e como diz a
// mensagem): 100 com acento passam (são mais de 100 bytes), 101 não. A campanha do Apple
// Business também passa por aqui.
func TestNomeDaCampanhaEmCaracteres(t *testing.T) {
	c := campaign.Campaign{Name: strings.Repeat("ç", 100), Type: jobs.TypeRescan, Scope: etapas(0), TTL: time.Hour, CreatedBy: "t"}
	if err := c.Validate(); err != nil {
		t.Fatalf("100 caracteres com acento: %v", err)
	}
	c.Name += "ç"
	if c.Validate() == nil {
		t.Error("101 caracteres: aceito")
	}
}
