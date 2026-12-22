package main

import (
	"runtime"

	"github.com/tasantiago/patchd/internal/bait"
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
