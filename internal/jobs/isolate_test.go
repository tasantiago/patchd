package jobs

import "testing"

func TestParseIsolateParams(t *testing.T) {
	for in, ok := range map[string]bool{`{"until":"2026-12-23T12:00:00Z"}`: true, `{"release":true}`: true, `{}`: false, ``: false,
		`{"release":true,"until":"2026-12-23T12:00:00Z"}`: false, `{"release":true,"allow":["192.0.2.1"]}`: false} {
		if _, err := ParseIsolateParams([]byte(in)); (err == nil) != ok {
			t.Errorf("%s: %v", in, err)
		}
	}
}
