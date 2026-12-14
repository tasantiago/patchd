package store

import (
	"context"
	"testing"
	"time"
)

type contratoEtiquetas interface {
	DeviceLabels(ctx context.Context) (map[string]DeviceLabel, error)
	SetDeviceLabel(ctx context.Context, l DeviceLabel) error
	DeleteDeviceLabel(ctx context.Context, key string) (bool, error)
}

func testarEtiquetas(t *testing.T, st contratoEtiquetas) {
	ctx := context.Background()
	agora := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if err := st.SetDeviceLabel(ctx, DeviceLabel{Key: "mac:00:50:04:aa:bb:cc", Kind: "ap", Note: "AP 3Com do 2º andar", SetBy: "admin", SetAt: agora}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDeviceLabel(ctx, DeviceLabel{Key: "ip:192.0.2.10", Kind: "impressora", SetBy: "admin", SetAt: agora}); err != nil {
		t.Fatal(err)
	}
	// Trocar mantém uma só.
	if err := st.SetDeviceLabel(ctx, DeviceLabel{Key: "mac:00:50:04:aa:bb:cc", Kind: "rede", Note: "switch", SetBy: "outro", SetAt: agora.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	m, err := st.DeviceLabels(ctx)
	if err != nil || len(m) != 2 {
		t.Fatalf("lista: %+v %v", m, err)
	}
	if l := m["mac:00:50:04:aa:bb:cc"]; l.Kind != "rede" || l.Note != "switch" || l.SetBy != "outro" || !l.SetAt.Equal(agora.Add(time.Hour)) {
		t.Errorf("troca: %+v", l)
	}
	if ok, err := st.DeleteDeviceLabel(ctx, "ip:192.0.2.10"); !ok || err != nil {
		t.Fatalf("apagar: %v %v", ok, err)
	}
	if ok, _ := st.DeleteDeviceLabel(ctx, "ip:192.0.2.10"); ok {
		t.Error("apagou duas vezes")
	}
	if m, _ := st.DeviceLabels(ctx); len(m) != 1 {
		t.Errorf("depois de apagar: %+v", m)
	}
}

func TestEtiquetasMemoria(t *testing.T) { testarEtiquetas(t, NewMemory()) }

func TestEtiquetasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarEtiquetas(t, st)
	// O banco recusa a chave fora do formato (o painel já confere antes).
	if err := st.SetDeviceLabel(context.Background(), DeviceLabel{Key: "qualquer", Kind: "ap", SetBy: "x", SetAt: time.Now()}); err == nil {
		t.Error("chave fora do formato aceita no banco")
	}
}
