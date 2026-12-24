//go:build !windows

package main

import (
	"errors"
	"io"
	"os"
)

// newSetupUI: o arquivo único é do Windows. No Mac há o .pkg, e no Linux o .deb e o .rpm.
func newSetupUI(quiet bool, out io.Writer) setupUI {
	return setupUI{Quiet: quiet, Out: out, Tell: func(string, bool) {}, Admin: func() bool { return os.Geteuid() == 0 },
		Elevate: func() (int, error) { return 0, errors.New("abra como root") }}
}
