package sound

import (
	"errors"
	"os"
	"slices"
	"testing"
	"unsafe"

	"github.com/tasantiago/patchd/internal/wincom"
)

// Deixa mudo o aparelho e o programa (este mesmo) no mixer, lê que está mudo, e o Unmute resolve os dois.
func TestMudoDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("muda o volume do computador: PATCHD_TEST_CORRECOES=1")
	}
	if s := Read(t.Context()); s.Out == nil {
		t.Skip("sem saída de som")
	}
	programas, guarda := 0, false
	err := wincom.Do(t.Context(), func() error {
		e, err := enumerator()
		if err != nil {
			return err
		}
		defer e.release()
		d, err := endpoint(e, flowOut)
		if err != nil {
			return err
		}
		defer d.release()
		v, err := activate(d, iidVolume)
		if err != nil {
			return err
		}
		defer v.release()
		for _, quer := range []int32{0, 1} { // no mesmo objeto, até o Wine guarda
			m := int32(-1)
			if err := errors.Join(v.call(14, uintptr(quer), 0), v.call(15, uintptr(unsafe.Pointer(&m)))); err != nil {
				return err
			}
			if m != quer {
				t.Errorf("SetMute(%d): leu %d", quer, m)
			}
		}
		for range 5 {
			_ = v.call(18, 0) // VolumeStepDown
		}
		guarda, _, _ = volumeOf(d)
		if err := sessions(d, func(pid uint32, vol *object) {
			programas++
			t.Logf("no mixer: %d %s", pid, exeOf(pid))
			_ = vol.call(5, 1, 0) // SetMute(TRUE)
		}); err != nil {
			t.Logf("sem o mixer: %v", err) // o Wine não tem
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !guarda {
		t.Skip("este sistema não guarda o mudo (o Wine)")
	}
	s := Read(t.Context())
	t.Logf("%+v, no mixer: %v", s.Out, s.MutedApps)
	if !s.Out.Muted {
		t.Error("não leu que está mudo")
	}
	if err := Unmute(t.Context(), Out); err != nil {
		t.Fatal(err)
	}
	if s := Read(t.Context()); s.Out.Muted || s.Out.Volume < Audible || len(s.MutedApps) > 0 {
		t.Errorf("continua mudo: %+v %v", s.Out, s.MutedApps)
	}
	t.Logf("%d programa(s) no mixer", programas)
	if slices.Contains(s.MutedApps, "") {
		t.Error("programa sem nome")
	}
}
