package jobs

import (
	"encoding/json"
	"testing"
)

func TestParametrosDeLigarOAdministradorLocal(t *testing.T) {
	for raw, ok := range map[string]bool{`{"guard":7,"seconds":300}`: true, `{"guard":7,"seconds":600}`: true, `{"guard":7,"seconds":601}`: false, `{"guard":7,"seconds":0}`: false,
		`{"guard":7,"seconds":-1}`: false, `{"guard":0,"seconds":300}`: false, `{"guard":7,"seconds":300,"account":"x"}`: false, `{}`: false, `x`: false} {
		if _, err := ParseLocalAdminOnParams(json.RawMessage(raw)); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if !KnownType(TypeLocalAdminOn) {
		t.Error("tipo desconhecido")
	}
}
