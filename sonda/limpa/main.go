// Sonda temporária: a limpeza de temporários, pela mesma função do agente.
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/tasantiago/patchd/internal/cleanup"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

func main() {
	fmt.Println(cleanup.New("/var/lib/patchd", platform.SilentRunner{Timeout: 15 * time.Minute}).Clean(context.Background(), jobs.CleanupParams{Items: []string{jobs.CleanupSystemTemp}}))
}
