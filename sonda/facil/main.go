// facil: lê e muda o teclado, o som, as quedas e as telas de configuração pelos pacotes da Central, sem a Central.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/tasantiago/patchd/internal/deskset"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/ease"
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
	case "quedas":
		d := diag.New("", nil, nil).Only(protocol.DiagBlockCrashes).Collect(ctx)
		fmt.Println("soube:", d.Done[protocol.DiagBlockCrashes], d.Errors)
		for _, c := range d.Crashes {
			mostra(c)
		}
	}
}
