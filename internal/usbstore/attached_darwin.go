package usbstore

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// last: a última leitura. O diskutil custa um processo, e só roda quando os discos do /dev mudaram.
var last struct {
	sync.Mutex
	nodes string
	list  []Device
	read  bool
}

func attached(ctx context.Context) ([]Device, error) {
	found, err := filepath.Glob("/dev/disk*")
	if err != nil {
		return nil, err
	}
	nodes := strings.Join(found, " ")
	last.Lock()
	defer last.Unlock()
	if last.read && last.nodes == nodes {
		return last.list, nil
	}
	l, err := ask(ctx)
	if err != nil {
		return nil, err
	}
	last.nodes, last.list, last.read = nodes, l, true
	return l, nil
}

func ask(ctx context.Context) (out []Device, err error) {
	b, err := exec.CommandContext(ctx, "/usr/sbin/diskutil", "list", "-plist", "external", "physical").Output()
	if err != nil {
		return nil, fmt.Errorf("diskutil list: %w", err)
	}
	for _, id := range wholeDisks(b) {
		// #nosec G204 -- o disco vem do próprio diskutil, e wholeDisks só aceita diskN
		b, err := exec.CommandContext(ctx, "/usr/sbin/diskutil", "info", "-plist", id).Output()
		if err != nil {
			continue // tirado no meio
		}
		if d, ok := diskInfo(b); ok {
			out = append(out, d)
		}
	}
	return out, nil
}
