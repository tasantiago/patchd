package diagnose

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestPastasDeRede(t *testing.T) {
	julga := func(l ...protocol.DiagShare) (out []Finding) {
		for _, f := range Judge(protocol.Diagnosis{CollectedAt: time.Now(), Shares: l}, Context{Now: time.Now(), OS: "windows"}) {
			if f.Area == "Pastas de rede" {
				out = append(out, f)
			}
		}
		return out
	}
	if l := julga(); len(l) != 0 {
		t.Errorf("sem pasta, nada a dizer: %+v", l)
	}
	ana := func(letra, path, problema string) protocol.DiagShare {
		return protocol.DiagShare{Person: `EXEMPLO\ana`, Drive: letra, Path: path, Problem: problema}
	}
	if l := julga(ana("M:", `\\arq01\x`, ""), ana("N:", `\\arq01\y`, "")); len(l) != 1 || l[0].Level != LevelOK || l[0].Detail != "2 pastas conferidas" {
		t.Errorf("tudo abre: %+v", l)
	}
	// O servidor fora é um achado só, com as pastas dele.
	l := julga(ana("M:", `\\arq01\x`, protocol.ShareNoServer), ana("N:", `\\ARQ01\y`, protocol.ShareNoServer), ana("P:", `\\arq02\z`, ""))
	if len(l) != 1 || l[0].Title != "O servidor arq01 não responde" || l[0].Detail != "não abrem: M:, N:" {
		t.Errorf("servidor: %+v", l)
	}
	if l := julga(ana("M:", `\\arq01\x`, protocol.ShareNoName)); len(l) != 1 || l[0].Fix != FixDNS || !strings.Contains(l[0].Title, "arq01") {
		t.Errorf("nome: %+v", l)
	}
	if l := julga(protocol.DiagShare{Drive: "/srv", Path: "arq02:/export", Problem: protocol.ShareNoServer}); len(l) != 1 || l[0].Title != "O servidor arq02 não responde" {
		t.Errorf("NFS: %+v", l)
	}
	for _, p := range []string{protocol.ShareGone, protocol.ShareDenied, protocol.SharePassword, protocol.ShareExpired, protocol.ShareLocked, protocol.ShareConflict, protocol.ShareClock, protocol.ShareNoDomain, protocol.ShareSlow, protocol.ShareOther} {
		if l := julga(ana("M:", `\\arq01\x`, p)); len(l) != 1 || l[0].Level != LevelError || !strings.HasPrefix(l[0].Title, "M: ") || !strings.Contains(l[0].Detail, `EXEMPLO\ana`) || l[0].Do == "" {
			t.Errorf("%s: %+v", p, l)
		}
	}
	if l := julga(ana("M:", `\\arq01\x`, "motivo novo")); len(l) != 1 || l[0].Title != "M: não abre" {
		t.Errorf("motivo de um agente mais novo: %+v", l)
	}
	lenta := ana("M:", `\\arq01\x`, "")
	lenta.Millis = 4200
	if l := julga(lenta); len(l) != 1 || l[0].Level != LevelWarn || l[0].Title != "M: demora para abrir: 4 s" {
		t.Errorf("lenta: %+v", l)
	}
}
