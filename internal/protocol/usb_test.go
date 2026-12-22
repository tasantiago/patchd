package protocol

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestLimitesDosPenDrives(t *testing.T) {
	agora := time.Date(2026, 12, 22, 9, 0, 0, 5, time.UTC)
	l := []USBDevice{{Name: "sem hora"}, {Name: " \x01 ", LastAt: agora}, {Name: "a\nb", Serial: strings.Repeat("9", 500), LastAt: agora.AddDate(5, 0, 0)}, {Name: "ok", FirstAt: agora, LastAt: agora.Add(-time.Hour)}}
	for i := range 40 {
		l = append(l, USBDevice{Name: fmt.Sprint(i), LastAt: agora})
	}
	out := ClipUSBDevices(l, agora)
	if len(out) != MaxUSBDevices || out[0].Name != "a b" || len(out[0].Serial) != maxUSBText || out[0].LastAt.After(agora) || out[0].FirstAt != out[0].LastAt || out[1].FirstAt.After(out[1].LastAt) {
		t.Errorf("%+v", out[:2])
	}
}
