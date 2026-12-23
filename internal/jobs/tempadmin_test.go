package jobs

import (
	"encoding/json"
	"testing"
)

func TestParametrosDoAdminTemporario(t *testing.T) {
	for raw, ok := range map[string]bool{`{"account":"EXEMPLO\\ana.souza","minutes":60}`: true, `{"account":"SALA-01\\ana","minutes":0}`: true, `{"account":"ana.souza","minutes":60}`: true, `{"account":"_www","minutes":60}`: false, `{"account":"-a","minutes":60}`: false, `{"account":"ana souza","minutes":60}`: false,
		`{"account":"EXEMPLO\\ana","minutes":481}`: false, `{"account":"EXEMPLO\\ana","minutes":-1}`: false, `{"account":"EXEMPLO\\ana\\x","minutes":1}`: false, `{"account":"EXEMPLO\\a\nb","minutes":1}`: false,
		`{"account":"EXEMPLO\\ana ","minutes":1}`: false, `{"account":"EXEMPLO\\ana","minutes":1,"group":"x"}`: false, `{}`: false, `x`: false} {
		if _, err := ParseTempAdminParams(json.RawMessage(raw)); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if !KnownType(TypeTempAdmin) {
		t.Error("tipo desconhecido")
	}
}
