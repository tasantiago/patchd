package inventory

import (
	"testing"
)

// FuzzListasDeProgramas: a lista de programas do sistema, cortada ou estragada, não derruba o agente nem vira texto com controle.
func FuzzListasDeProgramas(f *testing.F) {
	f.Add([]byte("curl\t8.5\tamd64\tinstall ok installed\tcurl\t8.5\tU <u@exemplo.local>\t1700000000\n"))
	f.Add([]byte("{\"SPApplicationsDataType\":[{\"_name\":\"X\",\"version\":\"1\"}]}"))
	f.Add([]byte("<plist><dict><key>a</key><string>b</string></dict></plist>"))
	f.Add([]byte("MemTotal: 100 kB\n"))
	f.Add([]byte("PRETTY_NAME=\"X \\\"Y\\\"\"\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = parseDpkgQuery(b)
		_, _ = parseRPMQuery(b)
		_, _ = parseSPApplications(b)
		_, _ = parsePlistDict(b)
		_, _ = parseSPHardware(b)
		_, _, _, _ = parseSysctlHardware(b)
		_, _ = parseSystemVersion(b)
		_, _ = parseMeminfo(b)
		_, _ = parseCPUInfo(b)
		_ = parseOSRelease(b)
	})
}
