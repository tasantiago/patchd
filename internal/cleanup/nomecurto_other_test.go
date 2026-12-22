//go:build !windows

package cleanup

import "testing"

func semNomeCurto(_ *testing.T, dir string) string { return dir }
