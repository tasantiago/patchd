// Sonda: a ordem da placa e a próxima partida, pelo código do agente.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/linuxrestart"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/uefiboot"
)

func main() {
	v, err := uefiboot.System()
	if err != nil {
		fmt.Println("FATO sem UEFI:", err)
		return
	}
	ctx := context.Background()
	r := &linuxrestart.Restarter{Run: platform.ExecRunner{}, Now: time.Now, Tell: func(_ context.Context, a, b string) (string, error) { fmt.Println("AVISO", a, b); return "", nil },
		Scheduled: func() bool { return true }, Log: func(string, ...any) {}}
	switch os.Args[1] {
	case "ordem":
		now, changed, err := uefiboot.SetOrder(v, strings.Split(os.Args[2], ","), "", func() error { return nil })
		fmt.Println("FATO gravar a ordem:", uefiboot.Names(now), changed, err)
	case "uma":
		e, err := uefiboot.SetNext(v, os.Args[2])
		fmt.Println("FATO uma vez por:", e, err)
		fmt.Println("FATO marcar:", r.ScheduleWhy(ctx, 7, 2*time.Minute, "e iniciar uma vez por outro lugar"))
	case "cancela":
		fmt.Println("FATO cancelar:", r.Abort(ctx), uefiboot.ClearNext(v))
	}
	c, err := uefiboot.Read(v)
	fmt.Printf("FATO placa: atual %s; %v; %v\n", c.Current, refs(c.Entries), err)
	if b, err := v.Read("BootNext"); err == nil {
		fmt.Printf("FATO recado para a próxima partida: %x\n", b)
	} else {
		fmt.Println("FATO sem recado para a próxima partida")
	}
}

func refs[E any](l []E) string { return fmt.Sprintf("%+v", l) }
