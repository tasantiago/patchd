package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoImpressoras interface {
	Printers(ctx context.Context) ([]Printer, error)
	PrinterCount(ctx context.Context, goos string) (int, error)
	SavePrinters(ctx context.Context, list []Printer) error
	DeletePrinter(ctx context.Context, id int64) (bool, error)
}

// A mesma fila troca os dados, sem repetir; a lista entra inteira ou não entra.
func testarImpressoras(t *testing.T, st contratoImpressoras) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	p := func(nome, fila, predio, andar string) Printer {
		return Printer{Name: nome, Path: `\\srv\` + fila, Building: predio, Floor: andar, UpdatedAt: agora, UpdatedBy: "ana"}
	}
	if err := st.SavePrinters(ctx, []Printer{p("Cor", "a", "SEDE", "2º andar"), p("Preta", "b", "SEDE", "1º andar"), p("Geral\x00", "c", "", "")}); err != nil {
		t.Fatal(err)
	}
	nova := p("Colorida", "A", "ANEXO", "")
	nova.Note = "ao lado da copa"
	if err := st.SavePrinters(ctx, []Printer{nova}); err != nil {
		t.Fatal(err)
	}
	l, err := st.Printers(ctx)
	if err != nil || len(l) != 3 || l[0].Name != "Geral\uFFFD" || l[1].Name != "Colorida" || l[1].Note != "ao lado da copa" || l[1].Path != `\\srv\A` || l[2].Name != "Preta" || !l[2].UpdatedAt.Equal(agora) || l[2].UpdatedBy != "ana" {
		t.Fatalf("%+v %v", l, err)
	}
	var muitas []Printer
	for i := range protocol.MaxPrinters - 2 {
		muitas = append(muitas, p("x", fmt.Sprint("m", i), "", ""))
	}
	if err := st.SavePrinters(ctx, muitas); !errors.Is(err, ErrPrintersFull) {
		t.Errorf("limite: %v", err)
	}
	if n, err := st.PrinterCount(ctx, "windows"); n != 3 || err != nil {
		t.Errorf("nada da lista grande entrou: %d %v", n, err)
	}
	rede := p("Colorida", "", "ANEXO", "")
	rede.Path = "ipp://192.0.2.10/ipp/print"
	if err := st.SavePrinters(ctx, []Printer{rede}); err != nil {
		t.Fatal(err)
	}
	for sistema, quer := range map[string]int{"windows": 3, "linux": 1} {
		if n, err := st.PrinterCount(ctx, sistema); n != quer || err != nil {
			t.Errorf("%s: %d %v; quero %d", sistema, n, err, quer)
		}
	}
	if ok, err := st.DeletePrinter(ctx, l[1].ID); !ok || err != nil {
		t.Error("apagar", err)
	}
	if ok, _ := st.DeletePrinter(ctx, l[1].ID); ok {
		t.Error("de novo")
	}
}

func TestImpressorasMemoria(t *testing.T) { testarImpressoras(t, NewMemory()) }

func TestImpressorasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarImpressoras(t, NewPostgres(pool))
}
