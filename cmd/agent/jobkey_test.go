package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// A chave de jobs embutida no build: vazia ou inválida desliga os jobs (nil) com o motivo no
// log; válida é aceita. A seguinte, inválida, fica de fora sem derrubar a atual.
func TestChavesDeJobsDoBuild(t *testing.T) {
	atual, seguinte := jobs.PublicKey, jobs.NextPublicKey
	t.Cleanup(func() { jobs.PublicKey, jobs.NextPublicKey = atual, seguinte })
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))

	jobs.PublicKey, jobs.NextPublicKey = "", ""
	if jobKey(logger) != nil || jobKeyNext(logger) != nil || !strings.Contains(log.String(), "jobs desligados") {
		t.Errorf("sem chave: %s", log.String())
	}
	jobs.PublicKey, jobs.NextPublicKey = "não-é-base64", "curta"
	if jobKey(logger) != nil || jobKeyNext(logger) != nil || !strings.Contains(log.String(), "chave de jobs seguinte ignorada") {
		t.Errorf("chaves inválidas: %s", log.String())
	}
	pub, _, err := jobs.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub2, _, _ := jobs.GenerateKey()
	jobs.PublicKey, jobs.NextPublicKey = jobs.EncodePublicKey(pub), jobs.EncodePublicKey(pub2)
	a, b := jobKey(logger), jobKeyNext(logger)
	if !a.Equal(pub) || !b.Equal(pub2) {
		t.Fatal("chaves válidas não aceitas")
	}
	if ids := keyIDs(jobs.KeyID, a, nil, b); len(ids) != 2 || ids[0] != jobs.KeyID(pub) || ids[1] == ids[0] {
		t.Errorf("impressões: %v", ids)
	}
}

// O repo-cache: sem comando ou com comando desconhecido, o uso (sem mexer no sistema). Os
// comandos que gravam (apply, remove) não entram aqui: mexeriam no /etc da máquina do teste.
func TestRepoCacheUsoErrado(t *testing.T) {
	for _, args := range [][]string{nil, {"outro"}, {"apply", "-flag-que-nao-existe"}} {
		var out, errb bytes.Buffer
		code := runRepoCache(args, &out, &errb)
		if code != exitConfig || errb.Len() == 0 {
			t.Errorf("%v: código %d, erro %q", args, code, errb.String())
		}
	}
	if orNone(nil) == "" || orNone([]string{"apt", "dnf5"}) != "apt, dnf5" {
		t.Error("orNone")
	}
}
