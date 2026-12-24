// Sonda temporária: o recado na tela, pelo mesmo caminho do agente.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
)

func main() {
	a := askscreen.New()
	fmt.Println("dá para perguntar:", a.Available())
	ini := time.Now()
	quem, err := a.Tell(context.Background(), "Aviso da TI", "patchd: "+os.Args[1])
	fmt.Printf("%s: quem=%q erro=%v em %s\n", os.Args[1], quem, err, time.Since(ini).Round(time.Millisecond))
	time.Sleep(3 * time.Second) // a janela é filha deste processo: a unidade morre com ele
	out, _ := os.ReadFile("/proc/self/mountinfo")
	_ = out
}
