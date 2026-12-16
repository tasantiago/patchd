package api

import "testing"

func TestMacOSName(t *testing.T) {
	for name, want := range map[string]bool{"macOS": true, "Mac OS X": true, " macos 26": true, "Ubuntu": false, "Windows 11 Pro": false, "": false} {
		if macOSName(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}
