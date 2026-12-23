// assina: a mesma assinatura do patchd-release, para a sonda. Uso: assina SEMENTE ENTRADA SAIDA NOME
package main

import (
	"fmt"
	"os"

	"github.com/tasantiago/patchd/internal/macsign"
)

func main() {
	i, err := macsign.New([]byte(os.Args[1]))
	if err == nil {
		var b []byte
		if b, err = os.ReadFile(os.Args[2]); err == nil {
			if b, err = i.Sign(b, os.Args[4]); err == nil {
				_ = os.Remove(os.Args[3])
				err = os.WriteFile(os.Args[3], b, 0o755)
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(i.Requirement(os.Args[4]))
}
