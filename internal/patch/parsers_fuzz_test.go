package patch

import (
	"testing"
)

// FuzzLeitoresDeAtualizacao: a saída das ferramentas do sistema, cortada ou estragada, não derruba o agente.
func FuzzLeitoresDeAtualizacao(f *testing.F) {
	f.Add([]byte("Inst curl [8.5.0-2] (8.5.0-3 Ubuntu:24.04/noble-security [amd64])\nRemv libx [1]\nConf curl (8.5.0-3 Ubuntu:24.04)\n"))
	f.Add([]byte("FEDORA-2026-1 Important/Sec. curl-8.5.0-3.fc42.x86_64\n"))
	f.Add([]byte("* Label: macOS 15.2-24C101\n\tTitle: macOS 15.2, Version: 15.2, Size: 6303344KiB, Recommended: YES, Action: restart,\n"))
	f.Add([]byte("<?xml version=\"1.0\"?><plist><array><dict><key>date</key><date>2026-01-01T00:00:00Z</date></dict></array></plist>"))
	f.Add([]byte("Date: Thu, 25 Dec 2026 10:00:00 UTC\n"))
	f.Add([]byte("20261225100000.500000-180"))
	f.Add([]byte("cpu 1\nbtime 1700000000\n"))
	f.Add([]byte("{ sec = 1700000000, usec = 1 } Thu"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = parseAptSimulation(b)
		_, _ = parseDnfAdvisories(b)
		_ = ParseSoftwareUpdateList(b, "15.1")
		if h, _ := parseInstallHistory(b, 5); len(h) > 5 {
			t.Fatalf("histórico passou do limite: %d", len(h))
		}
		_, _ = inReleaseDate(b)
		_, _ = parseCIMDateTime(string(b))
		_, _ = parseProcStatBtime(b)
		_, _ = parseKernBoottime(b)
		_ = parseRebootRequiredPkgs(b)
		_ = readRPMList(b)
		_ = parsePatchNeeds(string(b))
	})
}
