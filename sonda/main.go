// Sonda temporária: roda como LaunchDaemon (o mesmo lugar do agente) os comandos de uma lista e
// grava o que cada um respondeu. Sai antes da PR.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type item struct {
	Nome  string   `json:"nome"`
	Args  []string `json:"args"`
	Seg   int      `json:"seg"`
	Stdin string   `json:"stdin"`
}

func main() {
	dir := os.Args[1]
	raw, err := os.ReadFile(dir + "/comandos.json")
	if err != nil {
		panic(err)
	}
	var list []item
	if err := json.Unmarshal(raw, &list); err != nil {
		panic(err)
	}
	out, err := os.Create(dir + "/daemon.log")
	if err != nil {
		panic(err)
	}
	for _, it := range list {
		if it.Seg == 0 {
			it.Seg = 60
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(it.Seg)*time.Second)
		cmd := exec.CommandContext(ctx, it.Args[0], it.Args[1:]...)
		cmd.WaitDelay = 5 * time.Second
		var b bytes.Buffer
		cmd.Stdout, cmd.Stderr = &b, &b
		if it.Stdin != "" {
			cmd.Stdin = strings.NewReader(it.Stdin)
		}
		start := time.Now()
		err := cmd.Run()
		cancel()
		text := b.String()
		if len(text) > 12000 {
			text = text[:6000] + "\n[...]\n" + text[len(text)-6000:]
		}
		fmt.Fprintf(out, "### %s\n$ %s\n%s\n[erro=%v; %v]\n\n", it.Nome, strings.Join(it.Args, " "), text, err, time.Since(start).Round(100*time.Millisecond))
		_ = out.Sync()
	}
	fmt.Fprintln(out, "FIM")
	_ = out.Close()
}
