package cleanup

import (
	"testing"

	"golang.org/x/sys/windows"
)

// semNomeCurto troca C:\Users\RUNNER~1 pelo nome inteiro: a limpeza só entra na pasta cujo caminho é o de
// verdade, e a pasta temporária do CI vem com o nome curto.
func semNomeCurto(t *testing.T, dir string) string {
	t.Helper()
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(p, &buf[0], uint32(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	return windows.UTF16ToString(buf[:n])
}
