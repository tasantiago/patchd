package winpkg

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var dados = Setup{Server: "https://patchd.exemplo:8443", Token: "patchd_enr_x", CA: "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n", Relay: "203.0.113.10:8443"}

func monta(t *testing.T, agente string, s Setup) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := Write(&b, strings.NewReader(agente), s); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestInstaladorLevaOAgenteInteiroEOsDados(t *testing.T) {
	agente := "MZ" + strings.Repeat("programa\x00", 500)
	b := monta(t, agente, dados)
	if !bytes.HasPrefix(b, []byte(agente)) {
		t.Fatal("o agente mudou")
	}
	s, size, err := Read(bytes.NewReader(b), int64(len(b)))
	if err != nil || s == nil || *s != dados || size != int64(len(agente)) {
		t.Fatalf("%+v %d %v", s, size, err)
	}
	p := filepath.Join(t.TempDir(), "patchd-agente.exe")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	f, so, s, err := Agent(p)
	if err != nil || *s != dados {
		t.Fatalf("%+v %v", s, err)
	}
	defer f.Close()
	if got, _ := io.ReadAll(so); string(got) != agente {
		t.Errorf("o agente de dentro tem %d bytes, e não %d", len(got), len(agente))
	}
}

// O agente comum não tem dados; o instalador cortado no meio também não os mostra, e aí nem o programa abre.
func TestOQueNaoEInstalador(t *testing.T) {
	b := monta(t, "MZ"+strings.Repeat("x", 300), dados)
	for nome, c := range map[string][]byte{"agente comum": []byte("MZ" + strings.Repeat("x", 300)), "vazio": {}, "curto": []byte("MZ"), "só a marca": []byte(mark), "cortado": b[:len(b)-7]} {
		if s, size, err := Read(bytes.NewReader(c), int64(len(c))); s != nil || err != nil || size != int64(len(c)) {
			t.Errorf("%s: %+v %d %v", nome, s, size, err)
		}
	}
	muda := func(i int) []byte { c := bytes.Clone(b); c[i] ^= 1; return c }
	for nome, c := range map[string][]byte{"dado trocado": muda(310), "conferência trocada": muda(len(b) - tail + 3), "tamanho trocado": muda(len(b) - len(mark) - 1), "sem o agente": b[302:]} {
		if s, _, err := Read(bytes.NewReader(c), int64(len(c))); s != nil || !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %+v %v", nome, s, err)
		}
	}
	for nome, s := range map[string]Setup{"sem servidor": {Token: "x"}, "sem token": {Server: "https://x"}, "grande demais": {Server: "https://x", Token: "x", CA: strings.Repeat("A", maxSetup)}} {
		if err := Write(io.Discard, strings.NewReader("MZ"), s); err == nil {
			t.Errorf("%s: montou", nome)
		}
	}
	if err := Write(io.Discard, strings.NewReader(""), dados); err == nil {
		t.Error("montou sem o agente")
	}
	if _, _, _, err := Agent(filepath.Join(t.TempDir(), "nao-ha.exe")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%v", err)
	}
}

func FuzzRead(f *testing.F) {
	var b bytes.Buffer
	_ = Write(&b, strings.NewReader("MZ programa"), dados)
	f.Add(b.Bytes())
	f.Add([]byte(mark))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, size, err := Read(bytes.NewReader(data), int64(len(data)))
		if size < 0 || size > int64(len(data)) || s != nil && (err != nil || s.Server == "" || s.Token == "" || size == 0) {
			t.Fatalf("%+v %d %v", s, size, err)
		}
	})
}
