package delivery

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

var agora = time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)

func leva(typ string, params any) string {
	raw, _ := json.Marshal(params)
	b, _ := json.Marshal(jobs.Job{ID: 1, MachineID: "m1", Type: typ, Params: raw})
	return string(b)
}

func pacotes(nomes ...string) string {
	var p jobs.UpdateParams
	for _, n := range nomes {
		nome, versao, _ := strings.Cut(n, " ")
		p.Packages = append(p.Packages, jobs.Package{Name: nome, MinVersion: versao})
	}
	return leva(jobs.TypeUpdate, p)
}

// passado: um job da entrega que acabou há esse tempo.
func passado(id int64, estado string, ha time.Duration, detalhe string, nomes ...string) store.DeliveryJob {
	fim := agora.Add(-ha)
	return store.DeliveryJob{JobRow: store.JobRow{ID: id, MachineID: "m1", Type: jobs.TypeUpdate, State: estado, CreatedBy: store.DeliveryAuthor,
		CreatedAt: fim.Add(-10 * time.Minute), FinishedAt: &fim, NotAfter: fim.Add(TTL), Detail: detalhe, Payload: pacotes(nomes...)}}
}

func TestQuandoAEntregaSai(t *testing.T) {
	const curl, bash = "curl 8.5.0-2ubuntu10.7", "bash 5.2-3"
	aberto := passado(9, jobs.StateDelivered, 0, "", curl)
	aberto.CreatedBy = "rui.lima"
	fechou := passado(5, jobs.StatePostponed, 10*time.Minute, "programa aberto (firefox)", curl)
	solto := agora.Add(-time.Minute)
	liberado := fechou
	liberado.Unblocked = &solto
	muitos := []store.DeliveryJob{}
	for i := range campaign.MaxAttempts {
		muitos = append(muitos, passado(int64(100-i), jobs.StatePostponed, time.Duration(2+i)*time.Hour, "programa aberto", curl))
	}
	fechouNoFim := slices.Clone(muitos)
	fechouNoFim[0].Unblocked = &solto
	falha := func(id int64, ha time.Duration) store.DeliveryJob {
		return passado(id, jobs.StateFailed, ha, "sem rede", curl)
	}
	for nome, c := range map[string]struct {
		past  []store.DeliveryJob
		since time.Duration // há quanto tempo foi aprovado
		diz   string        // vazio: sai agora
		stop  bool
	}{
		"nunca tentou":                         {nil, time.Hour, "", false},
		"alguém já pediu":                      {[]store.DeliveryJob{aberto}, time.Hour, "o job 9 está em andamento", false},
		"deu certo, e a pendência ficou":       {[]store.DeliveryJob{passado(3, jobs.StateDone, time.Hour, "", curl, bash)}, 5 * time.Hour, "o job 3 terminou", false},
		"deu certo ontem, e a pendência ficou": {[]store.DeliveryJob{passado(3, jobs.StateDone, 25*time.Hour, "", curl, bash)}, 50 * time.Hour, "", false},
		"deu certo, e apareceu outra":          {[]store.DeliveryJob{passado(3, jobs.StateDone, time.Hour, "", curl)}, 5 * time.Hour, "", false},
		"falhou há pouco":                      {[]store.DeliveryJob{falha(3, time.Hour)}, 5 * time.Hour, "o job 3 não deu certo: sem rede", false},
		"falhou ontem":                         {[]store.DeliveryJob{falha(3, 25*time.Hour)}, 50 * time.Hour, "", false},
		"falhou, e veio aprovação nova":        {[]store.DeliveryJob{falha(3, time.Hour)}, time.Minute, "", false},
		"falhou três vezes":                    {[]store.DeliveryJob{falha(5, 25*time.Hour), falha(4, 50*time.Hour), falha(3, 75*time.Hour)}, 100 * time.Hour, "não deu certo 3 vezes", true},
		"falhou antes de dar certo": {[]store.DeliveryJob{falha(6, 25*time.Hour), passado(5, jobs.StateDone, 48*time.Hour, "", bash), falha(4, 72*time.Hour), falha(3, 96*time.Hour)},
			200 * time.Hour, "", false},
		"desligou no meio":                      {[]store.DeliveryJob{passado(3, jobs.StateExpired, time.Minute, "prazo vencido", curl)}, 50 * time.Hour, "", false},
		"adiado há pouco":                       {[]store.DeliveryJob{fechou}, 5 * time.Hour, "adiado: programa aberto (firefox)", false},
		"adiado, e já fechou":                   {[]store.DeliveryJob{liberado}, 5 * time.Hour, "", false},
		"adiado sem parar, vai uma vez por dia": {muitos, 100 * time.Hour, "adiado 24 vezes; a última: programa aberto", false},
		"adiado sem parar, e já fechou":         {fechouNoFim, 100 * time.Hour, "", false},
		"cancelado por alguém":                  {[]store.DeliveryJob{passado(3, jobs.StateCanceled, time.Hour, "cancelado por rui.lima", curl)}, 5 * time.Hour, "o job 3 foi cancelado por rui.lima", true},
		"cancelado pela aprovação":              {[]store.DeliveryJob{passado(3, jobs.StateCanceled, time.Hour, store.DeliveryChanged, curl)}, 5 * time.Hour, "", false},
	} {
		d := Decide(c.past, []string{curl, bash}, agora.Add(-c.since), agora)
		if (c.diz == "") != (d.Why == "") || !strings.Contains(d.Why, c.diz) || d.Stop != c.stop {
			t.Errorf("%s: %+v", nome, d)
		}
		if d.Why != "" && !d.Stop && !d.At.After(agora) {
			t.Errorf("%s: espera sem dizer até quando: %+v", nome, d)
		}
	}
}

func TestParadaPorMuitasFalhas(t *testing.T) {
	const curl = "curl 8.5.0-2ubuntu10.7"
	lista := func(falhas, certos int, o string) (l []store.DeliveryJob) {
		for i := range falhas + certos {
			j := passado(int64(1000-i), jobs.StateDone, time.Hour, "", o)
			j.MachineID = fmt.Sprintf("m%d", i)
			if i%2 == 0 && falhas > i/2 || i-min(i, 2*falhas) >= certos {
				j.State, j.Detail = jobs.StateFailed, "dependência que não se resolve"
			}
			l = append(l, j)
		}
		return l
	}
	conta := func(l []store.DeliveryJob, since time.Duration) Brake {
		return Check(Results(l), func(k []string) bool { return slices.Contains(k, curl) }, agora.Add(-since))
	}
	if b := conta(lista(4, 0, curl), 5*time.Hour); b.Held || b.Failed != 4 {
		t.Errorf("quatro falhas ainda não param: %+v", b)
	}
	b := conta(lista(6, 5, curl), 5*time.Hour)
	if !b.Held || b.Failed != 6 || b.Total != 11 || b.Reason != "dependência que não se resolve" || !strings.Contains(StopText(b.DeliveryStop), "6 dos últimos 11 computadores") {
		t.Errorf("mais da metade: %+v", b)
	}
	if b := conta(lista(6, 40, curl), 5*time.Hour); b.Held || b.Total != brakeWindow {
		t.Errorf("a minoria não para: %+v", b)
	}
	if b := conta(lista(9, 0, "bash 5.2-3"), 5*time.Hour); b.Held || b.Total != 0 {
		t.Errorf("de outra correção: %+v", b)
	}
	if b := conta(lista(9, 0, curl), time.Minute); b.Held {
		t.Errorf("retomada: as falhas de antes não contam: %+v", b)
	}
	// Dois computadores que falharam três dias seguidos são dois, e não seis; o que conseguiu depois conta como conseguiu.
	var insistem []store.DeliveryJob
	for i := range 6 {
		j := passado(int64(1000-i), jobs.StateFailed, time.Hour, "sem espaço", curl)
		j.MachineID = fmt.Sprintf("m%d", i%2)
		insistem = append(insistem, j)
	}
	if b := conta(insistem, 5*time.Hour); b.Held || b.Failed != 2 || b.Total != 2 {
		t.Errorf("os mesmos dois: %+v", b)
	}
	insistem[0].State = jobs.StateDone
	if b := conta(insistem, 5*time.Hour); b.Failed != 1 || b.Total != 2 {
		t.Errorf("um conseguiu na última: %+v", b)
	}
}

func TestOQueOJobLeva(t *testing.T) {
	win := leva(jobs.TypeWinUpdate, jobs.WinUpdateParams{Updates: []jobs.WinUpdate{{ID: "0b9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2c", KB: "5127648"}}})
	mac := leva(jobs.TypeMacUpdate, jobs.MacUpdateParams{Updates: []jobs.MacUpdate{{Label: "macOS Tahoe 26.1-25B78", Version: "26.1"}}})
	for _, c := range []struct {
		item, fix, tipo string
		carga           string
		leva            bool
	}{
		{"CVE-2026-1", "26300.9711 (KB5127648)", jobs.TypeWinUpdate, win, true},
		{"CVE-2026-1", "26300.9800 (KB5130000)", jobs.TypeWinUpdate, win, false},
		{"CVE-2026-2", "26.1", jobs.TypeMacUpdate, mac, true},
		{"CVE-2026-2", "26.2", jobs.TypeMacUpdate, mac, false},
		{"curl", "8.5.0-2ubuntu10.7", jobs.TypeUpdate, pacotes("libcurl4t64 8.5.0-2ubuntu10.7"), true},
		{"curl", "8.5.0-2ubuntu10.70", jobs.TypeUpdate, pacotes("libcurl4t64 8.5.0-2ubuntu10.7"), false},
		{"curl", "", jobs.TypeUpdate, pacotes("libcurl4t64 8.5.0-2ubuntu10.7"), false},
		{"sudo", "1:1.9.16p2~rc1-3+deb13u9", jobs.TypeUpdate, pacotes("sudo 1:1.9.16p2~rc1-3+deb13u9"), true},
		{"CVE-2026-1", "KB5130000, KB5127648", jobs.TypeWinUpdate, win, true},
	} {
		if got := TypeOf(c.item, c.fix); got != c.tipo {
			t.Errorf("%s %s: %s", c.item, c.fix, got)
		}
		j := store.DeliveryJob{JobRow: store.JobRow{Type: c.tipo, Payload: c.carga}}
		if got := Covers(c.item, c.fix, KeysOf(&j)); got != c.leva {
			t.Errorf("%s %s: %v %v", c.item, c.fix, got, KeysOf(&j))
		}
		if c.leva && !strings.Contains(c.carga, Mark(c.fix)) { // o banco acha o pedido por esse pedaço
			t.Errorf("%s: %q não está em %s", c.fix, Mark(c.fix), c.carga)
		}
	}
	tp := store.DeliveryJob{JobRow: store.JobRow{Type: jobs.TypeThirdParty, Payload: leva(jobs.TypeThirdParty, jobs.ThirdPartyParams{App: "google-chrome", Version: "142.0",
		SHA256: strings.Repeat("a", 64), Size: 10, Installer: "msi", Args: []string{"/quiet"}, Signer: "Google LLC"})}}
	if k := KeysOf(&tp); len(k) != 1 || k[0] != "google-chrome 142.0" {
		t.Errorf("programa: %v", k)
	}
	if k := KeysOf(&store.DeliveryJob{JobRow: store.JobRow{Type: jobs.TypeUpdate, Payload: "{"}}); k != nil {
		t.Errorf("ilegível: %v", k)
	}
}
