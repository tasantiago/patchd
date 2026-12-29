// Sonda: o reinício que para na tela da BIOS, chamado direto.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/linuxrestart"
	"github.com/tasantiago/patchd/internal/platform"
)

func main() {
	run, ctx := platform.ExecRunner{}, context.Background()
	fmt.Println("FATO a placa aceita:", linuxrestart.CanOpenBIOS(ctx, run))
	r := &linuxrestart.Restarter{Run: run, Now: time.Now, Tell: func(_ context.Context, a, b string) (string, error) { fmt.Println("AVISO", a, b); return "", nil },
		Scheduled: func() bool { return true }, Log: func(string, ...any) {}}
	switch os.Args[1] {
	case "marca":
		fmt.Println("FATO marcar:", r.ScheduleInto(ctx, 7, map[bool]time.Duration{true: 2 * time.Minute, false: 20 * time.Minute}[len(os.Args) < 3], "bios"))
	case "cancela":
		fmt.Println("FATO cancelar:", r.Abort(ctx), r.StayOut(ctx, "bios"))
	}
	time.Sleep(time.Second)
}
