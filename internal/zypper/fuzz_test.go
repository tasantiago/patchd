package zypper

import (
	"errors"
	"testing"
)

// FuzzRespostas: a resposta do zypper, cortada ou estragada, não derruba o agente.
func FuzzRespostas(f *testing.F) {
	f.Add([]byte("<?xml version='1.0'?><stream><message type=\"error\">x</message><update-status version=\"0.6\"><update-list><update name=\"a\" edition=\"1\"/></update-list></update-status></stream>"))
	f.Add([]byte("Problem: nothing provides x\n Solution 1: deinstallation of a-1.x86_64\nChoose from above solutions by number or cancel [1/c/d/?] (c): c\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = Read(b)
		_ = Busy(string(b))
		_, _ = Outcome(string(b), nil)
		_, _ = Outcome(string(b), errors.New("exit status 4"))
		_, _ = Problem(string(b))
		_ = Done(string(b))
	})
}
