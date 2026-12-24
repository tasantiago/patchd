package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/bait"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/sensor"
)

// baitHomes: a pasta de cada usuário, com o dono (docs/isca.md). Uma pasta de sistema que alguém
// pôs como a de uma conta (/, /var) não ganha isca: no Unix, só a de quem é dono dela.
func baitHomes() ([]bait.Home, error) {
	list, err := sensor.Profiles()
	if err != nil {
		return nil, err
	}
	var out []bait.Home
	for _, p := range list {
		if uid, gid, ok := bait.OwnerOf(p.Home); ok && (uid != 0 || p.Home == "/root" || !unixOwners) {
			out = append(out, bait.Home{Dir: p.Home, UID: uid, GID: gid})
		}
	}
	return out, nil
}

// unixOwners: o sistema diz o dono da pasta.
const unixOwners = runtime.GOOS != "windows"

// baitElsewhere: o próprio agente, fora das proteções do serviço, onde /home aceita escrita (platform.Outside).
func baitElsewhere(op string, h bait.Home) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	_, err = platform.OutsideRunner{Timeout: time.Minute}.Run(context.Background(), self, "isca", op, h.Dir, strconv.Itoa(h.UID), strconv.Itoa(h.GID))
	return err
}

// runBait é o outro lado: "patchd-agent isca por /home/ana 1000 1000". Só o serviço o chama.
func runBait(args []string, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, "patchd-agent isca: uso interno do serviço (docs/isca.md)")
		return exitConfig
	}
	if len(args) != 4 || !filepath.IsAbs(args[1]) {
		return usage()
	}
	uid, err1 := strconv.Atoi(args[2])
	gid, err2 := strconv.Atoi(args[3])
	if err1 != nil || err2 != nil || uid < 0 || gid < 0 {
		return usage()
	}
	if err := bait.Do(args[0], bait.Home{Dir: args[1], UID: uid, GID: gid}); err != nil {
		fmt.Fprintf(stderr, "patchd-agent: isca: %v\n", err)
		return exitRuntime
	}
	return exitOK
}
