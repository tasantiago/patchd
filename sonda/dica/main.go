// Descartável: o comando pronto da Descoberta para o Windows, como a página o mostra.
package main

import (
	"fmt"
	"os"

	"github.com/tasantiago/patchd/internal/descoberta"
)

func main() {
	h := descoberta.InstallHints(os.Args[1], os.Args[2], "windows")[0]
	fmt.Println(h.Command)
	fmt.Fprintln(os.Stderr, h.Note)
}
