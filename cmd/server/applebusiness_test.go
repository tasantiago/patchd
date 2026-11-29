package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/machinebox"
)

func TestIntegrationKeygenProtectsExistingKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "integrations.key")
	var out, stderr bytes.Buffer
	if code := integrationKeygen([]string{"-out", path}, &out, &stderr); code != exitOK {
		t.Fatal(code, stderr.String())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = machinebox.ParsePrivate(string(raw)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "patchd_mbox_") || bytes.Contains(out.Bytes(), raw) {
		t.Fatal("master key printed")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("key permissions", info, err)
		}
	}
	if code := integrationKeygen([]string{"-out", path}, &out, &stderr); code != exitRuntime {
		t.Fatal("existing key overwritten", code)
	}
	again, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, again) {
		t.Fatal("existing key changed", err)
	}
}
