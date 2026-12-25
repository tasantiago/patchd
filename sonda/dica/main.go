// dica: imprime o comando que o painel mostra na Descoberta para um endereço e um método.
package main

import (
	"fmt"
	"os"

	"github.com/tasantiago/patchd/internal/descoberta"
)

func main() {
	for _, h := range descoberta.InstallHints(os.Args[1], os.Args[2]) {
		if h.Method == os.Args[3] {
			fmt.Println(h.Command)
		}
	}
}
