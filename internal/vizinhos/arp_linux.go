package vizinhos

import (
	"context"
	"os"
)

// readARP: o /proc/net/arp (sem processo novo).
func readARP(context.Context) ([]Entry, error) {
	f, err := os.Open("/proc/net/arp")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseProcARP(f), nil
}
