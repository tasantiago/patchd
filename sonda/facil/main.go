// facil: lê e muda o teclado, o som, as quedas e as telas de configuração pelos pacotes da Central, sem a Central.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/deskset"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/ease"
	"github.com/tasantiago/patchd/internal/linuxfacts"
	"github.com/tasantiago/patchd/internal/linuxrestart"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/sound"
)

func main() {
	ctx := context.Background()
	mostra := func(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
	switch a := os.Args[1:]; a[0] {
	case "le":
		mostra(ease.Read(ctx))
	case "usa":
		fmt.Println("troca:", ease.Use(ctx, a[1]))
	case "desliga":
		fmt.Println("desliga:", ease.Off(ctx, a[1]))
	case "som":
		mostra(sound.Read(ctx))
	case "abre":
		fmt.Println("tem:", deskset.Has(a[1]), "abre:", deskset.Open(a[1]))
	case "reinicia": // o reinício do agente, com o aviso na tela
		min, _ := strconv.Atoi(a[1])
		screen := askscreen.New()
		screen.Run = platform.ExecRunner{Timeout: askscreen.TellFor + time.Minute}
		r := &linuxrestart.Restarter{Run: platform.ExecRunner{}, Now: time.Now, Log: func(m string, a ...any) { fmt.Println("LOG", m, a) },
			Scheduled: func() bool { _, err := os.Stat(linuxrestart.ScheduledFile); return err == nil },
			Tell: func(ctx context.Context, titulo, texto string) (string, error) {
				who, err := screen.Tell(ctx, titulo, texto)
				fmt.Printf("%s aviso para %q: %v: %q\n", time.Now().Format("15:04:05"), who, err, texto)
				return who, err
			}}
		fmt.Println(time.Now().Format("15:04:05"), "marcado:", r.Schedule(ctx, 1, time.Duration(min)*time.Minute))
		time.Sleep(time.Duration(min) * time.Minute)
	case "bloqueio":
		fmt.Printf("tela: %q\n", linuxfacts.New(nil, nil).ScreenBlock())
	case "quedas":
		d := diag.New("", nil, nil).Only(protocol.DiagBlockCrashes).Collect(ctx)
		fmt.Println("soube:", d.Done[protocol.DiagBlockCrashes], d.Errors)
		for _, c := range d.Crashes {
			mostra(c)
		}
	}
}
