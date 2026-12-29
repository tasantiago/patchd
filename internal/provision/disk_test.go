package provision

import (
	"testing"
	"time"
)

func TestDiscoEsperado(t *testing.T) {
	const gb = 1e9
	conhecido := []Disk{{Model: "NVMe SAMSUNG MZVLB512HBJQ-000L7", Bytes: 511 * gb}}
	for nome, c := range map[string]struct {
		d     Disk
		known []Disk
		quer  bool
	}{
		"o mesmo, como o Linux o chama":    {Disk{Model: "SAMSUNG MZVLB512HBJQ-000L7", Bytes: 512 * gb}, conhecido, true},
		"cortado em 16 letras, no SATA":    {Disk{Model: "Samsung SSD 870", Bytes: 500 * gb}, []Disk{{Model: "Samsung SSD 870 EVO 500GB", Bytes: 499 * gb}}, true},
		"outro modelo":                     {Disk{Model: "KINGSTON SA400S37240G", Bytes: 512 * gb}, conhecido, false},
		"o mesmo modelo, menor":            {Disk{Model: "SAMSUNG MZVLB512HBJQ-000L7", Bytes: 256 * gb}, conhecido, false},
		"outro, mas vazio":                 {Disk{Model: "KINGSTON SA400S37240G", Bytes: 240 * gb, Empty: true}, conhecido, true},
		"computador novo":                  {Disk{Model: "KINGSTON SA400S37240G", Bytes: 240 * gb}, nil, true},
		"sem o modelo no parque":           {Disk{Model: "KINGSTON SA400S37240G", Bytes: 240 * gb}, []Disk{{Bytes: 230 * gb}}, true},
		"sem o modelo, e não caberia":      {Disk{Model: "KINGSTON SA400S37240G", Bytes: 240 * gb}, []Disk{{Bytes: 900 * gb}}, false},
		"um dos dois conhecidos":           {Disk{Model: "WDC WD10EZEX-08W", Bytes: 1000 * gb}, append(conhecido, Disk{Model: "WDC WD10EZEX-08WN4A0", Bytes: 999 * gb}), true},
		"o pen drive não soube dizer":      {Disk{}, conhecido, true},
		"o pen drive só soube o tamanho":   {Disk{Bytes: 512 * gb}, conhecido, true},
		"nome curto não prova que é outro": {Disk{Model: "SSD", Bytes: 512 * gb}, conhecido, true},
	} {
		if g := Expected(c.d, c.known); g != c.quer {
			t.Errorf("%s: %v", nome, g)
		}
	}
}

// A permissão é de um disco: trocado depois da autorização, o pen drive para, e o que se libera é aquele que ele encontrou, e não qualquer um (T03).
func TestPermissaoEDeUmDisco(t *testing.T) {
	at := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	fim := at.Add(24 * time.Hour)
	certo, trocado := Disk{ID: "eui.1", Model: "SAMSUNG MZVLB512HBJQ", Bytes: 512e9}, Disk{ID: "naa.2", Model: "KINGSTON SA400S37240G", Bytes: 240e9}
	terceiro := Disk{ID: "naa.3", Model: "KINGSTON SA400S37240G", Bytes: 240e9}
	o := Order{State: Authorized, ExpiresAt: &fim, Disks: []Disk{{Model: "NVMe SAMSUNG MZVLB512HBJQ", Bytes: 500e9}}}
	pede := func(d Disk, partida, quer string) {
		t.Helper()
		at = at.Add(time.Minute)
		if g, _ := o.Take(Signal{Stage: StageStarted, Wipe: true, Boot: partida, Disk: d}, true, at); g != quer {
			t.Errorf("%v na partida %s: %q, quero %q", d, partida, g, quer)
		}
	}
	pede(trocado, "a", StageMayDisk)
	if o.Stage != StageDisk || o.WipeAt != nil || o.State != Authorized || o.DiskSeen == nil || o.DiskSeen.ID != "naa.2" {
		t.Fatalf("parado por causa do disco: %+v", o)
	}
	if !o.Release(at) {
		t.Fatal("não liberou")
	}
	pede(terceiro, "b", StageMayDisk) // trocado outra vez, depois de liberar
	pede(trocado, "c", StageMay)
	pede(trocado, "c", StageMay)
	pede(certo, "c", StageMayDisk) // o mesmo pedido, com outro disco
	pede(trocado, "d", StageMayOnce)
	if !o.Release(at) {
		t.Fatal("não liberou a segunda vez")
	}
	pede(terceiro, "e", StageMayDisk)
	vazio := terceiro
	vazio.Empty = true
	pede(vazio, "e", StageMay) // o disco deu defeito, e o novo não tem nada para perder
	o.NewStick()
	pede(certo, "f", StageMay)
}

// Com a autorização vencida, o pen drive ouve que não e para: a ficha não pode dizer que a instalação começou.
func TestSinalSemAutorizacaoNaoEComeco(t *testing.T) {
	agora := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	venceu := agora.Add(-time.Minute)
	for _, apaga := range []bool{true, false} {
		o := Order{State: Authorized, ExpiresAt: &venceu}
		r, etapa := o.Take(Signal{Stage: StageStarted, Wipe: apaga, Boot: "a"}, true, agora)
		if r != StageMayNot || etapa != StageDenied || o.Stage != StageDenied || o.State != Authorized || o.WipeAt != nil || !Troubled(o.Stage) || Touched([]Event{{Kind: EventStage + etapa}}) {
			t.Errorf("apaga=%v: respondeu %s, guardou %q: %+v", apaga, r, etapa, o)
		}
		// A que já estava em andamento quando venceu continua contando o que faz.
		o = Order{State: Installing, Stage: StageStarted, StageAt: &venceu, ExpiresAt: &venceu}
		if _, etapa := o.Take(Signal{Stage: StageCopied}, true, agora); etapa != StageCopied {
			t.Errorf("copiado depois do prazo: %q", etapa)
		}
	}
}
