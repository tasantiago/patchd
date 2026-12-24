//go:build !windows

package sensor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// As contas do domínio pelo Winbind moram em /home/DOMÍNIO/pessoa. Sem olhar lá dentro, as perguntas por usuário, as iscas e os programas do
// Flatpak daquelas pessoas ficavam de fora, e o domínio aparecia como se fosse uma delas.
func TestPastasDasPessoasDoDominio(t *testing.T) {
	home := t.TempDir()
	donos := map[string]int{"ana": 1000, "EXEMPLO": 0, "EXEMPLO/rui.lima": 1105201, "EXEMPLO/bia.reis": 1105300, "EXEMPLO/modelos": 0, "comum": 0, "comum/projetos": 0, "lost+found": 0, ".antiga": 1003}
	for p := range donos {
		if err := os.MkdirAll(filepath.Join(home, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "EXEMPLO", "leia-me.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var tem []string
	for _, p := range linuxHomes(home, func(p string) int { return donos[strings.TrimPrefix(p, home+"/")] }) {
		tem = append(tem, p.User+" "+strings.TrimPrefix(p.Home, home+"/"))
	}
	slices.Sort(tem)
	if quer := []string{"ana ana", "bia.reis EXEMPLO/bia.reis", "comum comum", "rui.lima EXEMPLO/rui.lima"}; !slices.Equal(tem, quer) {
		t.Errorf("%q; quero %q", tem, quer)
	}
	if linuxHomes(filepath.Join(home, "nao-ha"), ownerOf) != nil {
		t.Error("sem a pasta")
	}
	if ownerOf(home) != os.Getuid() || ownerOf(filepath.Join(home, "nao-ha")) != -1 {
		t.Errorf("o dono: %d", ownerOf(home))
	}
}
