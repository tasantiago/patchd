package linuxapps

import (
	"bytes"
	"testing"
)

// FuzzProgramasDaPessoa: a ficha de um programa, que a própria pessoa pode escrever na pasta dela, não derruba o agente.
func FuzzProgramasDaPessoa(f *testing.F) {
	f.Add([]byte("[Desktop Entry]\nName=X\nName[pt_BR]=Y\n"))
	f.Add([]byte("<component><name>X</name><releases><release version=\"1\"/></releases></component>"))
	f.Add([]byte("{\"result\":[{\"name\":\"x\",\"version\":\"1\"}]}"))
	f.Add([]byte("org.x.Y\t1.0\tX\tstable\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_ = menuName(b)
		_ = parseDpkgOwners(b)
		_ = parseRPMOwners(b)
		_ = parseFlatpaks(string(b))
		_, _ = parseMetainfo(bytes.NewReader(b))
		_, _ = parseSnapd(bytes.NewReader(b))
	})
}
