package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
)

type contratoProvisionamento interface {
	SaveProvisionImage(ctx context.Context, i provision.Image) (int64, bool, error)
	ProvisionImages(ctx context.Context) ([]provision.Image, error)
	CreateProvisionOrder(ctx context.Context, o provision.Order, detail string) (int64, error)
	UpdateProvisionOrder(ctx context.Context, o provision.Order, detail, by string) (bool, error)
	CancelProvisionOrder(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	ProvisionOrders(ctx context.Context, f ProvisionFilter) ([]provision.Order, error)
	ProvisionEvents(ctx context.Context, order int64) ([]provision.Event, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}

func testarProvisionamento(t *testing.T, st contratoProvisionamento, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	registra("velha")
	registra("nova")
	imagem := func(i provision.Image) int64 {
		t.Helper()
		i.UpdatedAt, i.UpdatedBy = agora, "ana"
		id, ok, err := st.SaveProvisionImage(ctx, i)
		if err != nil || !ok {
			t.Fatalf("imagem: %t %v", ok, err)
		}
		return id
	}
	win := imagem(provision.Image{Name: "Windows 11 Pro 25H2", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Source: "\x00pen drive", Active: true})
	lin := imagem(provision.Image{Name: "ubuntu 26.04", OS: provision.Linux, Kind: provision.KindUbuntu, Arch: "amd64", Active: true})
	if _, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "WINDOWS 11 PRO 25H2", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", UpdatedAt: agora}); !errors.Is(err, ErrProvisionName) {
		t.Errorf("nome repetido: %v", err)
	}
	if _, ok, err := st.SaveProvisionImage(ctx, provision.Image{ID: 99, Name: "não existe", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", UpdatedAt: agora}); ok || err != nil {
		t.Errorf("imagem que não existe: %t %v", ok, err)
	}
	cria := func(o provision.Order) (int64, error) {
		o.CreatedAt, o.CreatedBy = agora, "rui"
		return st.CreateProvisionOrder(ctx, o, "ficha nova")
	}
	a, err := cria(provision.Order{Tombo: "41200", Serial: "ABC123", MachineID: "velha", ImageID: win, ImageName: "Windows 11 Pro 25H2", Hostname: "PC-041200", Unit: "Protocolo", Reason: "disco trocado"})
	if err != nil {
		t.Fatal(err)
	}
	for nome, o := range map[string]provision.Order{
		"mesmo tombo": {Tombo: "41200", Hostname: "PC-X"}, "mesma série": {Serial: "ABC123", Hostname: "PC-Y"}, "mesmo nome": {Tombo: "9", Hostname: "pc-041200"},
	} {
		o.ImageID, o.ImageName = win, "x"
		if _, err := cria(o); !errors.Is(err, ErrProvisionBusy) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	b, err := cria(provision.Order{Tombo: "41201", ImageID: lin, ImageName: "ubuntu 26.04", Hostname: "PC-041201"})
	if err != nil {
		t.Fatal(err)
	}
	fichas := func(f ProvisionFilter) []provision.Order {
		t.Helper()
		l, err := st.ProvisionOrders(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := fichas(ProvisionFilter{ID: a}); len(l) != 1 || l[0].State != provision.Prepared || l[0].MachineID != "velha" || l[0].ImageOS != provision.Windows || l[0].ImageKind != provision.KindWindows ||
		l[0].Unit != "Protocolo" || !l[0].CreatedAt.Equal(agora) || l[0].CreatedBy != "rui" || l[0].ClosedAt != nil {
		t.Fatalf("ficha: %+v", l)
	}
	for nome, f := range map[string]ProvisionFilter{"tombo": {Tombo: "41200"}, "série": {Serial: "ABC123"}, "nome": {Hostname: "pc-041200"}, "máquina": {MachineID: "velha"}} {
		if l := fichas(f); len(l) != 1 || l[0].ID != a {
			t.Errorf("pelo %s: %+v", nome, l)
		}
	}
	// Alterar: o mesmo computador pode, o de outra ficha não.
	o := fichas(ProvisionFilter{ID: a})[0]
	o.Room, o.UpdatedAt, o.ImageID, o.ImageName = "712", agora.Add(time.Minute), lin, "ubuntu 26.04"
	if ok, err := st.UpdateProvisionOrder(ctx, o, "sala 712", "ana"); !ok || err != nil {
		t.Fatalf("alterar: %t %v", ok, err)
	}
	o.Hostname = "PC-041201"
	if ok, err := st.UpdateProvisionOrder(ctx, o, "", "ana"); ok || !errors.Is(err, ErrProvisionBusy) {
		t.Errorf("nome de outra: %t %v", ok, err)
	}
	if l := fichas(ProvisionFilter{ID: a}); l[0].Room != "712" || l[0].ImageOS != provision.Linux || l[0].Hostname != "PC-041200" || !l[0].UpdatedAt.Equal(agora.Add(time.Minute)) {
		t.Errorf("alterada: %+v", l)
	}
	img, err := st.ProvisionImages(ctx)
	if err != nil || len(img) != 2 || img[0].ID != lin || img[0].Uses != 2 || img[1].Source != "\uFFFDpen drive" || img[1].CreatedBy != "ana" {
		t.Errorf("imagens: %+v %v", img, err)
	}
	// Cancelar libera o computador.
	if ok, err := st.CancelProvisionOrder(ctx, b, "ana", "desistiram", agora.Add(time.Hour)); !ok || err != nil {
		t.Fatalf("cancelar: %t %v", ok, err)
	}
	if ok, _ := st.CancelProvisionOrder(ctx, b, "ana", "de novo", agora); ok {
		t.Error("cancelada duas vezes")
	}
	if ok, err := st.UpdateProvisionOrder(ctx, provision.Order{ID: b, Tombo: "41201", ImageID: lin, ImageName: "x", Hostname: "PC-041201", UpdatedAt: agora}, "", "ana"); ok || err != nil {
		t.Errorf("alterar a cancelada: %t %v", ok, err)
	}
	c, err := cria(provision.Order{Tombo: "41201", ImageID: win, ImageName: "Windows 11 Pro 25H2", Hostname: "PC-041201"})
	if err != nil {
		t.Fatal(err)
	}
	if l := fichas(ProvisionFilter{}); len(l) != 3 || l[0].ID != c || l[1].ID != a || l[2].ID != b || l[2].ClosedBy != "ana" || l[2].CloseNote != "desistiram" {
		t.Errorf("ordem: %+v", l)
	}
	if l := fichas(ProvisionFilter{Open: true, Limit: 1}); len(l) != 1 || l[0].ID != c {
		t.Errorf("limite: %+v", l)
	}
	ev, err := st.ProvisionEvents(ctx, a)
	if err != nil || len(ev) != 2 || ev[0].Kind != provision.EventCreated || ev[0].By != "rui" || ev[1].Kind != provision.EventChanged || ev[1].Detail != "sala 712" || !ev[1].At.Equal(agora.Add(time.Minute)) {
		t.Errorf("história: %+v %v", ev, err)
	}
	// A imagem que sai de uso continua nas fichas, e vai para o fim da lista.
	i := img[0]
	i.Active, i.UpdatedAt, i.UpdatedBy = false, agora.Add(time.Hour), "bia"
	if _, ok, err := st.SaveProvisionImage(ctx, i); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if img, _ = st.ProvisionImages(ctx); img[1].ID != lin || img[1].Active || img[1].CreatedBy != "ana" || img[1].UpdatedBy != "bia" {
		t.Errorf("fora de uso: %+v", img)
	}
	// Na mescla, a ficha segue com o equipamento.
	if err := st.MergeMachines(ctx, "velha", "nova", "mesmo equipamento, reinstalado", AuditEvent{Username: "ana", Source: "local", At: agora}); err != nil {
		t.Fatal(err)
	}
	if l := fichas(ProvisionFilter{MachineID: "nova"}); len(l) != 1 || l[0].ID != a {
		t.Errorf("mescla: %+v", l)
	}
}

func TestProvisionamentoMemoria(t *testing.T) {
	st := NewMemory()
	testarProvisionamento(t, st, registraMaquinas(t, st))
}

func TestProvisionamentoPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarProvisionamento(t, st, registraMaquinas(t, st))
}
