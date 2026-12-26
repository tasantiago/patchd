package patch

import (
	"testing"
)

// FuzzSaidaDasFerramentasDoLinux: idem, para as leituras que só existem no Linux.
func FuzzSaidaDasFerramentasDoLinux(f *testing.F) {
	f.Add([]byte("Inst curl [8.5.0-2] (8.5.0-3 Ubuntu:24.04/noble-security [amd64])\nRemv libx [1]\nConf curl (8.5.0-3 Ubuntu:24.04)\n"))
	f.Add([]byte("Core libraries or services have been updated since boot-up:\n  * glibc\n  * kernel\n\nReboot is required to fully utilize these updates.\n"))
	f.Add([]byte("curl:\n  Installed: 1\n  Candidate: 2\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_ = aptCandidates(string(b))
		_ = summaryLine(b)
		for _, n := range []int{0, 1, 20} {
			_ = lastLines(b, n)
		}
		_, _, _ = parseNeedsRestarting(string(b))
		_ = aptRemovals(b)
		_ = dpkgStates(string(b))
		_ = rpmVersions(string(b))
	})
}
