package diag

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wevt"
)

func quedas(d *protocol.DiagDrops) string {
	if d == nil {
		return "não leu"
	}
	s := fmt.Sprint(d.Count)
	for _, x := range d.List {
		s += fmt.Sprintf(" | %s %ds %s", x.At.Format("02 15:04"), x.Seconds, x.Name)
	}
	return s
}

func TestQuedasDaRedeNoWindows(t *testing.T) {
	h := func(s string) time.Time {
		at, err := time.Parse("2006-01-02 15:04:05", "2026-12-"+s)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	rede := func(quando string, id int64, nome string) winEvent {
		return winEvent{Provider: "Microsoft-Windows-NetworkProfile", ID: id, At: h(quando), Named: map[string]string{"Name": nome}}
	}
	energia := func(quando, origem string, id int64) winEvent {
		return winEvent{Provider: origem, ID: id, At: h(quando)}
	}
	const caiu, voltou = 10001, 10000
	const kp, kg = "Microsoft-Windows-Kernel-Power", "Microsoft-Windows-Kernel-General"
	for _, c := range []struct {
		nome, quer     string
		links, energia []winEvent
	}{
		{"nada", "0", nil, nil},
		{"caiu duas vezes", "2 | 22 14:00 12s Rede | 22 09:10 40s Rede",
			[]winEvent{rede("22 09:10:00", caiu, "Rede"), rede("22 09:10:40", voltou, "Rede"), rede("22 14:00:00", caiu, "Rede"), rede("22 14:00:12", voltou, "Rede")}, nil},
		{"fora de ordem, como o wevtutil manda", "1 | 22 09:10 40s Rede", []winEvent{rede("22 09:10:40", voltou, "Rede"), rede("22 09:10:00", caiu, "Rede")}, nil},
		{"levou para a reunião", "0", []winEvent{rede("22 09:00:00", caiu, "Rede"), rede("22 09:00:20", voltou, "Wi-Fi"), rede("22 11:00:00", voltou, "Rede")}, nil},
		{"passou do cabo para o Wi-Fi e voltou logo", "1 | 22 09:00 90s Rede", []winEvent{rede("22 09:00:00", caiu, "Rede"), rede("22 09:00:20", voltou, "Wi-Fi"), rede("22 09:01:30", voltou, "Rede")}, nil},
		{"suspendeu", "0", []winEvent{rede("22 12:00:05", caiu, "Rede"), rede("22 12:08:00", voltou, "Rede")}, []winEvent{energia("22 12:00:00", kp, 42), energia("22 12:07:50", kp, 107)}},
		{"a espera moderna acorda e dorme", "0", []winEvent{rede("22 12:30:00", caiu, "Wi-Fi"), rede("22 12:33:00", voltou, "Wi-Fi")}, []winEvent{energia("22 12:00:00", kp, 506), energia("22 14:00:00", kp, 507)}},
		{"reiniciou", "0", []winEvent{rede("22 18:00:10", caiu, "Rede"), rede("22 18:02:30", voltou, "Rede")}, []winEvent{energia("22 18:00:00", kg, 13), energia("22 18:01:30", kg, 12)}},
		{"o número é o mesmo, a origem não", "1 | 22 12:00 60s Rede", []winEvent{rede("22 12:00:00", caiu, "Rede"), rede("22 12:01:00", voltou, "Rede")}, []winEvent{energia("22 12:00:00", kg, 1), energia("22 11:59:00", "Outro", 42)}},
		{"anotada duas vezes", "1 | 22 09:10 38s Rede", []winEvent{rede("22 09:10:00", caiu, "Rede"), rede("22 09:10:02", caiu, "Rede"), rede("22 09:10:40", voltou, "Rede")}, nil},
		{"não voltou", "0", []winEvent{rede("22 09:10:00", caiu, "Rede")}, nil},
	} {
		if g := quedas(winDrops(c.links, c.energia)); g != c.quer {
			t.Errorf("%s: %s, quero %s", c.nome, g, c.quer)
		}
	}
	// Do texto do wevtutil até a conta.
	x := `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-NetworkProfile' Guid='{fbcfac3f-8459-419f-8e48-1f0b49cdb85e}'/><EventID>%d</EventID><Level>4</Level><TimeCreated SystemTime='2026-12-22T09:1%d:00.1234567Z'/></System><EventData><Data Name='Name'>Rede 2</Data><Data Name='Description'>Rede</Data><Data Name='Type'>0</Data></EventData></Event>`
	if g := quedas(winDrops(wevt.Parse(fmt.Sprintf(x, voltou, 3)+fmt.Sprintf(x, caiu, 1)), nil)); g != "1 | 22 09:11 120s Rede 2" {
		t.Error(g)
	}
}

func TestQuedasDaRedeNoLinux(t *testing.T) {
	base := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	linha := func(seg int, quem, texto string) string {
		return fmt.Sprintf("%d.250000 pc %s: %s", base.Unix()+int64(seg), quem, texto)
	}
	nm := func(seg int, dev, de, para, motivo string) string {
		return linha(seg, "NetworkManager[812]", fmt.Sprintf("<info>  [%d.2500] device (%s): state change: %s -> %s (reason '%s', managed-type: 'full')", base.Unix()+int64(seg), dev, de, para, motivo))
	}
	texto := strings.Join([]string{
		nm(0, "wlp2s0", "secondaries", "activated", "none"),
		nm(600, "wlp2s0", "activated", "failed", "ssid-not-found"), nm(601, "wlp2s0", "failed", "disconnected", "none"), nm(630, "wlp2s0", "secondaries", "activated", "none"),
		nm(1200, "wlp2s0", "activated", "deactivating", "user-requested"), nm(1230, "wlp2s0", "secondaries", "activated", "none"),
		nm(1800, "wlp2s0", "activated", "deactivating", "sleeping"), nm(1860, "wlp2s0", "secondaries", "activated", "none"),
		nm(2400, "enp1s0", "activated", "unavailable", "carrier-changed"), nm(9000, "enp1s0", "secondaries", "activated", "none"),
		linha(9100, "systemd-networkd[600]", "eno1: Lost carrier"), linha(9105, "systemd-networkd[600]", "eno1: Gained carrier"),
		"-- Boot 1234 --", "sem hora", "",
	}, "\n")
	if g := quedas(linuxDrops(texto)); g != "2 | 22 11:31 5s eno1 | 22 09:10 30s wlp2s0" {
		t.Error(g)
	}
	if g := quedas(linuxDrops("")); g != "0" {
		t.Error(g)
	}
}

func TestVelocidadeDoCabo(t *testing.T) {
	for texto, quer := range map[string]int{
		"en0: flags=8863<UP> mtu 1500\n\tmedia: autoselect (1000baseT <full-duplex,flow-control>)\n\tstatus: active\n": 1000, "\tmedia: autoselect (100baseTX <full-duplex>)": 100,
		"\tmedia: autoselect (2500Base-T <full-duplex>)": 2500, "\tmedia: autoselect (10Gbase-T <full-duplex>)": 10000, "\tmedia: autoselect": 0, "": 0,
	} {
		if g := macLink(texto); g != quer {
			t.Errorf("%q: %d", texto, g)
		}
	}
	d := protocol.Diagnosis{Network: &protocol.DiagNetwork{LinkMbps: -5, Internet: "lixo", Drops: &protocol.DiagDrops{Count: -1, List: make([]protocol.DiagDrop, 200)}}}
	d.Network.Drops.List[0] = protocol.DiagDrop{Name: "a\nb" + strings.Repeat("x", 900), Seconds: -3}
	if n := d.Clip().Network; n.LinkMbps != 0 || n.Internet != "" || len(n.Drops.List) != protocol.MaxDiagDrops || n.Drops.Count != protocol.MaxDiagDrops || n.Drops.List[0].Seconds != 0 || strings.Contains(n.Drops.List[0].Name, "\n") || len(n.Drops.List[0].Name) > 200 {
		t.Errorf("%+v", n.Drops)
	}
	if len(d.Network.Drops.List) != 200 {
		t.Error("o corte mexeu no original")
	}
}

func TestOQueONetworkManagerDiz(t *testing.T) {
	for out, quer := range map[string]string{"full\n": protocol.DiagInternetOK, "portal\n": protocol.DiagInternetPortal, "limited\n": protocol.DiagInternetNone, "none\n": protocol.DiagInternetNone, "unknown\n": "", "": "", "Error: x": ""} {
		got := parseConnectivity(out)
		if d := (protocol.Diagnosis{Network: &protocol.DiagNetwork{Internet: got}}); got != quer || d.Clip().Network.Internet != quer {
			t.Errorf("%q: %q", out, got)
		}
	}
}
