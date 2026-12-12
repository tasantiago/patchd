package shield

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O slogan vale em caracteres no painel (120) e em bytes na Central (400): 120 caracteres só
// passam dos 400 bytes com muitos emojis, e então a Central recusava a "Minha Proteção"
// inteira. A gravação recusa esse slogan; os textos normais (com acentos e símbolos) passam.
func TestSloganCabeNaCentral(t *testing.T) {
	p := Default()
	p.Brand.Slogan = strings.Repeat("\U0001F6E1", 110) // 110 escudos: 440 bytes
	if err := p.Validate(); err == nil || !strings.Contains(err.Error(), "slogan") {
		t.Errorf("slogan de %d bytes aceito: %v", len(p.Brand.Slogan), err)
	}
	for _, s := range []string{
		strings.Repeat("ç", 120),                          // 240 bytes
		strings.Repeat("€", 120),                          // 360 bytes
		strings.Repeat("ã", 100) + "\U0001F6E1\U0001F6E1", // com emoji
	} {
		p := Default()
		p.Brand.Slogan = s
		if err := p.Validate(); err != nil {
			t.Errorf("slogan de %d bytes recusado: %v", len(s), err)
		}
		v := protocol.ShieldView{Brand: p.Brand.Name, Mission: p.Brand.Mission, Slogan: p.Brand.Slogan}
		if err := v.Check(); err != nil {
			t.Errorf("a Central recusaria o slogan aceito (%d bytes): %v", len(s), err)
		}
	}
}

// A política gravada antes do limite, com um slogan longo demais, continua valendo: só o
// slogan volta ao padrão.
func TestSloganLongoGravadoAntes(t *testing.T) {
	p := Default()
	p.Brand.Name = "PREDIO TESTE Seguro"
	p.Brand.Slogan = strings.Repeat("\U0001F6E1", 110)
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	lida, err := Parse(b)
	if err != nil {
		t.Fatalf("a política gravada deixou de valer: %v", err)
	}
	if lida.Brand.Slogan != Default().Brand.Slogan || lida.Brand.Name != "PREDIO TESTE Seguro" {
		t.Errorf("marca lida: %+v", lida.Brand)
	}
}
