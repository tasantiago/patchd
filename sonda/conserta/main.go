// Sonda temporária: uma correção rápida, pela mesma função do agente.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/quickfix"
)

func main() {
	for _, id := range os.Args[1:] {
		ini := time.Now()
		d, err := quickfix.New().Fix(context.Background(), jobs.QuickFixParams{Fix: id})
		fmt.Printf("%s: %q erro=%v em %s\n", id, d, err, time.Since(ini).Round(100*time.Millisecond))
	}
}
