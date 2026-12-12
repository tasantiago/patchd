package localapi

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Um grupo com nome longo demais (um nome de 200 caracteres com acentos passa de 256
// bytes) fica de fora; a identidade continua valendo, com os outros grupos. Antes, o
// servidor recusava a identidade inteira e o app do usuário e o Shield paravam para
// essa pessoa.
func TestGrupoForaDoFormatoFicaDeFora(t *testing.T) {
	longo := `EXEMPLO\` + strings.Repeat("Coordenação ", 20)
	id, err := IdentityFrom(tokenDe(`EXEMPLO\ana.souza`, interativo,
		TokenGroup{SID: "S-1-5-21-1-2-3-513", Attrs: ligado, Name: `EXEMPLO\Domain Users`},
		TokenGroup{SID: "S-1-5-21-1-2-3-2004", Attrs: ligado, Name: longo},
		TokenGroup{SID: "S-1-5-21-1-2-3-2005", Attrs: ligado, Name: "EXEMPLO\\com\ncontrole"},
	))
	if err != nil {
		t.Fatal(err)
	}
	if len(id.Groups) != 1 || id.Groups[0] != `EXEMPLO\Domain Users` || id.Unresolved != 2 {
		t.Fatalf("identidade = %+v; quer só Domain Users e 2 de fora", id)
	}
	u := protocol.SelfServiceUser{Account: id.Account, SID: id.SID, Groups: id.Groups}
	if err := u.Check(); err != nil {
		t.Errorf("o servidor recusaria a identidade: %v", err)
	}
	if protocol.ValidSelfServiceGroup(longo) {
		t.Errorf("o nome de teste deveria passar de 256 bytes (%d)", len(longo))
	}
}
