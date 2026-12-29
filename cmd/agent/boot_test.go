package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

type placaDeTeste map[string][]byte

func (p placaDeTeste) Read(n string) ([]byte, error) {
	if b, ok := p[n]; ok {
		return b, nil
	}
	return nil, fs.ErrNotExist
}
func (p placaDeTeste) Write(n string, b []byte) error { p[n] = b; return nil }
func (p placaDeTeste) Delete(n string) error          { delete(p, n); return nil }

func entradaDeTeste(nome string, no byte) []byte {
	b := []byte{1, 0, 0, 0, 8, 0}
	for _, r := range nome {
		b = binary.LittleEndian.AppendUint16(b, uint16(r))
	}
	return append(b, 0, 0, no, 5, 4, 0, 0x7f, 0xff, 4, 0)
}

type bitlockerDeTeste struct {
	ligado, suspenso bool
	falha            error
}

func (b *bitlockerDeTeste) Protected(context.Context) (bool, error) {
	return b.ligado && !b.suspenso, nil
}
func (b *bitlockerDeTeste) SuspendOneReboot(context.Context) error {
	b.suspenso = b.falha == nil
	return b.falha
}
func (b *bitlockerDeTeste) Resume(context.Context) error { b.suspenso = false; return nil }

func TestInicializacaoDoAgente(t *testing.T) {
	nova := func() placaDeTeste {
		return placaDeTeste{"BootOrder": {3, 0, 0, 0}, "Boot0003": entradaDeTeste("Pendrive", 3), "Boot0000": entradaDeTeste("Windows Boot Manager", 9)}
	}
	ctx, log := t.Context(), slog.New(slog.DiscardHandler)
	bl := &bitlockerDeTeste{ligado: true}
	b := &bootControl{vars: nova(), bitlocker: bl, logger: log}
	d, err := b.Order(ctx, 1, jobs.BIOSBootParams{First: "disco"})
	if err != nil || !bl.suspenso || !strings.Contains(d, "Windows Boot Manager → Pendrive") || !strings.Contains(d, "BitLocker suspenso") {
		t.Errorf("%q %v %+v", d, err, bl)
	}
	bl.suspenso = false
	if d, err := b.Order(ctx, 2, jobs.BIOSBootParams{First: "disco"}); err != nil || bl.suspenso || !strings.Contains(d, "já estava") {
		t.Errorf("sem o que mudar, o BitLocker fica como está: %q %v", d, err)
	}
	// O que a placa não tem, e o BitLocker que não se deixa suspender: recusa, com a placa intacta.
	if _, err := b.Order(ctx, 3, jobs.BIOSBootParams{First: "rede"}); !errors.Is(err, jobs.ErrRefused) {
		t.Error(err)
	}
	b = &bootControl{vars: nova(), bitlocker: &bitlockerDeTeste{ligado: true, falha: errors.New("não")}, logger: log}
	if _, err := b.Order(ctx, 4, jobs.BIOSBootParams{First: "disco"}); !errors.Is(err, jobs.ErrRefused) || b.vars.(placaDeTeste)["BootOrder"][0] != 3 {
		t.Error(err)
	}
	// Sem BitLocker (Linux).
	b = &bootControl{vars: nova(), logger: log}
	if d, err := b.Order(ctx, 5, jobs.BIOSBootParams{Order: []string{"0000:disco", "0003:usb"}}); err != nil || strings.Contains(d, "BitLocker") {
		t.Errorf("%q %v", d, err)
	}

	// Só na próxima vez.
	p := nova()
	b = &bootControl{vars: p, logger: log}
	var disse string
	var falha error
	tela := ""
	into, out := b.wrap(func(_ context.Context, _ int64, _ time.Duration, why string) error { disse = why; return falha },
		func(_ context.Context, _ int64, _ time.Duration, s string) error { tela = s; return nil }, func(context.Context, string) error { tela = "limpa"; return nil })
	if err := into(ctx, 6, time.Minute, jobs.RebootNext("usb")); err != nil || !strings.Contains(disse, "pen drive") || p["BootNext"][0] != 3 || tela != "" {
		t.Errorf("%v %q %v", err, disse, p["BootNext"])
	}
	if err := out(ctx, jobs.RebootNext("usb")); err != nil || p["BootNext"] != nil || tela != "" {
		t.Errorf("o reinício cancelado deixou a escolha na placa: %v", err)
	}
	if err := into(ctx, 7, time.Minute, jobs.RebootNext("rede")); !errors.Is(err, jobs.ErrRefused) || p["BootNext"] != nil {
		t.Error(err)
	}
	falha = errors.New("o shutdown recusou")
	if err := into(ctx, 8, time.Minute, jobs.RebootNext("0003:usb")); !errors.Is(err, falha) || p["BootNext"] != nil {
		t.Errorf("não marcou o reinício, e a escolha ficou na placa: %v", err)
	}
	// A tela da BIOS segue pelo caminho de sempre.
	if err := into(ctx, 9, time.Minute, jobs.RebootIntoBIOS); err != nil || tela != jobs.RebootIntoBIOS {
		t.Errorf("%v %q", err, tela)
	}
	if err := out(ctx, jobs.RebootIntoBIOS); err != nil || tela != "limpa" {
		t.Errorf("%v %q", err, tela)
	}
	into, out = b.wrap(nil, nil, nil)
	if err := into(ctx, 10, time.Minute, jobs.RebootIntoBIOS); !errors.Is(err, jobs.ErrRefused) || out(ctx, jobs.RebootIntoBIOS) != nil {
		t.Error("a placa que não abre a BIOS a pedido")
	}
}
