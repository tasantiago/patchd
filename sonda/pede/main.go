// pede: cria um job de cada linha da entrada (nome | tipo | parâmetros em JSON) para uma máquina, pelo mesmo caminho do servidor, e
// mostra como cada um terminou. Só para a sonda.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/store"
)

func main() {
	ctx := context.Background()
	maquina, chave := os.Args[1], os.Args[2]
	raw, err := os.ReadFile(chave)
	sai(err)
	key, err := jobs.ParsePrivateKey(string(raw))
	sai(err)
	pool, err := store.Connect(ctx, os.Getenv("PATCHD_DATABASE_URL"), 10*time.Second)
	sai(err)
	defer pool.Close()
	st := store.NewPostgres(pool)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		p := strings.SplitN(in.Text(), " | ", 3)
		if len(p) != 3 {
			continue
		}
		params := json.RawMessage(p[2])
		if p[2] == "" {
			params = nil
		}
		ini := time.Now()
		rec, err := jobs.Issue(ctx, st, key, jobs.Request{MachineID: maquina, Type: p[1], TTL: time.Hour, By: "sonda", Params: params}, time.Now())
		if err != nil {
			fmt.Printf("%-34s NÃO CRIOU: %v\n", p[0], err)
			continue
		}
		var estado, detalhe string
		for time.Since(ini) < 15*time.Minute {
			sai(pool.QueryRow(ctx, "SELECT state, coalesce(detail, '') FROM jobs WHERE id = $1", rec.ID).Scan(&estado, &detalhe))
			if jobs.Final(estado) || estado == jobs.StatePostponed {
				break
			}
			time.Sleep(time.Second)
		}
		if len(detalhe) > 420 {
			detalhe = detalhe[:420] + "…"
		}
		fmt.Printf("%-34s %-10s %4.0fs  %s\n", p[0], estado, time.Since(ini).Seconds(), strings.ReplaceAll(detalhe, "\n", " ⏎ "))
	}
}

func sai(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
