package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/window"
)

func TestJobKeygenECreate(t *testing.T) {
	dir := t.TempDir()
	arq := filepath.Join(dir, "jobs.key")
	var out, errOut bytes.Buffer
	if code := runJob([]string{"keygen", "-out", arq}, lookMap(nil), &out, &errOut); code != exitOK {
		t.Fatalf("keygen: %d %s", code, errOut.String())
	}
	pub, err := jobs.ParsePublicKey(out.String())
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(arq); fi.Mode().Perm() != 0o600 {
		t.Errorf("permissão: %v", fi.Mode())
	}
	if code := runJob([]string{"keygen", "-out", arq}, lookMap(nil), &bytes.Buffer{}, &bytes.Buffer{}); code != exitRuntime {
		t.Error("não sobrescreve uma chave existente")
	}
	key, err := jobSigningKey(lookMap(map[string]string{"PATCHD_JOB_SIGNING_KEY_FILE": arq}))
	if err != nil {
		t.Fatal(err)
	}
	if k, err := jobSigningKey(lookMap(nil)); k != nil || err != nil {
		t.Errorf("sem a variável, sem chave e sem erro (painel sem jobs): %v %v", k, err)
	}
	ruim := filepath.Join(dir, "ruim.key")
	_ = os.WriteFile(ruim, []byte("patchd_jobkey_curta"), 0o600)
	if _, err := jobSigningKey(lookMap(map[string]string{"PATCHD_JOB_SIGNING_KEY_FILE": ruim})); err == nil {
		t.Error("chave ilegível é erro")
	}
	// pubkey devolve a mesma chave pública do keygen, e o create sem chave explica o que fazer.
	var po, pe bytes.Buffer
	if code := runJob([]string{"pubkey"}, lookMap(map[string]string{"PATCHD_JOB_SIGNING_KEY_FILE": arq}), &po, &pe); code != exitOK ||
		strings.TrimSpace(po.String()) != strings.TrimSpace(out.String()) || !strings.Contains(pe.String(), jobs.KeyID(pub)) {
		t.Errorf("pubkey: %d %q %s", code, po.String(), pe.String())
	}
	if code := runJob([]string{"pubkey"}, lookMap(nil), &bytes.Buffer{}, &pe); code != exitConfig || !strings.Contains(pe.String(), "job keygen") {
		t.Errorf("pubkey sem chave: %d %s", code, pe.String())
	}

	ctx := context.Background()
	mem := store.NewMemory()
	for _, id := range []string{"60ef97e4-0001", "7aa604f7-0002"} {
		_, _ = mem.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
	}
	_, _ = mem.RetireMachine(ctx, "7aa604f7-0002", "antiga", "teste")
	st := memoriaComPrefixo{mem}
	agora := time.Now().UTC()
	roda := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		code := jobCommand(ctx, st, key, args, agora, &o, &e)
		return code, o.String(), e.String()
	}

	code, o, e := roda("create", "-machine", "60ef", "-type", "rescan")
	if code != exitOK || strings.TrimSpace(o) != "1" || !strings.Contains(e, "job 1 (rescan) criado para a máquina 60ef97e4") {
		t.Fatalf("create: %d %q %s", code, o, e)
	}
	// O envelope gravado confere com a chave pública do keygen e é desta máquina.
	env, _ := mem.DeliverJobs(ctx, "60ef97e4-0001", agora)
	if len(env) != 1 {
		t.Fatal("entrega")
	}
	if j, err := jobs.Verify(pub, env[0], "60ef97e4-0001", agora, 0); err != nil || j.Type != jobs.TypeRescan || j.NotAfter.Sub(j.IssuedAt) != 24*time.Hour {
		t.Errorf("assinatura: %+v %v", j, err)
	}

	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"create", "-machine", "60ef", "-type", "shell"}, exitConfig, "-type"},
		{[]string{"create", "-machine", "60ef", "-type", "thirdparty"}, exitConfig, "use package install"},
		{[]string{"create", "-machine", "60ef", "-type", "rescan", "-ttl", "500h"}, exitConfig, "-ttl"},
		{[]string{"create", "-machine", "7aa6", "-type", "rescan"}, exitRuntime, "aposentada"},
		{[]string{"create", "-machine", "ffff", "-type", "rescan"}, exitRuntime, "nenhuma máquina"},
		{[]string{"cancel", "-id", "1"}, exitRuntime, "não está pendente"},
		{[]string{"apagar"}, exitConfig, "desconhecido"},
	} {
		if code, _, e := roda(c.args...); code != c.code || !strings.Contains(e, c.msg) {
			t.Errorf("%v: %d %s", c.args, code, e)
		}
	}
	roda("create", "-machine", "60ef", "-type", "rescan")
	if code, _, e := roda("cancel", "-id", "2"); code != exitOK || !strings.Contains(e, "cancelado") {
		t.Errorf("cancel: %d %s", code, e)
	}
	_, o, _ = roda("list", "-machine", "60ef")
	if !strings.Contains(o, "2   60ef97e4  rescan  cancelado") || !strings.Contains(o, "1   60ef97e4  rescan  entregue") || !strings.Contains(o, "2 job(s)") {
		t.Errorf("list:\n%s", o)
	}

	// -window: a janela do prédio da máquina (o tombo no nome, o prédio no patrimônio).
	if code, _, e := roda("create", "-machine", "60ef", "-type", "rescan", "-window"); code != exitRuntime || !strings.Contains(e, "não tem prédio identificado") {
		t.Errorf("sem prédio: %d %s", code, e)
	}
	_, _ = mem.SaveInventory(ctx, "60ef97e4-0001", protocol.InventoryReport{SchemaVersion: 1, Hash: "h2", OS: protocol.OSInfo{Hostname: "pc-1001"}})
	if err := mem.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "1001", Building: "PREDIO SEDE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	if code, _, e := roda("create", "-machine", "60ef", "-type", "rescan", "-window"); code != exitRuntime || !strings.Contains(e, "o prédio PREDIO SEDE (máquina 60ef97e4) não tem janela ativa") {
		t.Errorf("prédio sem janela: %d %s", code, e)
	}
	bs, _ := mem.Buildings(ctx)
	w := window.Window{Days: window.AllDays, Start: 2 * time.Hour, Duration: 2 * time.Hour, Location: time.UTC}
	if err := mem.SetBuildingWindows(ctx, []int64{bs[0].ID}, w, "t"); err != nil {
		t.Fatal(err)
	}
	if code, _, e := roda("create", "-machine", "60ef", "-type", "rescan", "-window"); code != exitOK || !strings.Contains(e, "na janela do prédio PREDIO SEDE") {
		t.Fatalf("na janela: %d %s", code, e)
	}
	if l, _ := mem.Jobs(ctx, "60ef97e4-0001", 1); len(l) != 1 || l[0].NotBefore == nil || l[0].NotBefore.UTC().Hour() != 2 {
		t.Errorf("o job na janela: %+v", l)
	}
	if code, _, e := roda("create", "-ring", "1", "-type", "rescan"); code != exitConfig || !strings.Contains(e, "-ring") {
		t.Errorf("-ring: %d %s", code, e)
	}
}

// Aula 16.1: o windows_update sai da busca atual da máquina; o KB vira o UpdateID dela.
func TestJobWindowsUpdatePorKB(t *testing.T) {
	_, key, _ := jobs.GenerateKey()
	pub := key.Public().(ed25519.PublicKey)
	ctx := context.Background()
	mem := store.NewMemory()
	const cu = "0b9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2c"
	for _, id := range []string{"60ef97e4-0001", "8bb71e2a-0003", "9cc8a1b2-0004"} {
		_, _ = mem.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
	}
	_ = mem.SaveScan(ctx, "60ef97e4-0001", protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC(),
		Scans: []protocol.ScanResult{{Source: "wua-default", Missing: []protocol.MissingUpdate{{ID: cu, KBs: []string{"5127648"}, Source: "wua-default"}}}}})
	// Aula 16.2: o WSUS recusa a busca dessa máquina; o KB está só no catálogo offline.
	_ = mem.SaveScan(ctx, "9cc8a1b2-0004", protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC(),
		Scans: []protocol.ScanResult{{Source: "wua-default", Error: "busca no WUA: Search: HRESULT 0x80244007"},
			{Source: "wua-offline", Missing: []protocol.MissingUpdate{{ID: cu, KBs: []string{"5127648"}, Source: "wua-offline"}}}}})
	st := memoriaComPrefixo{mem}
	agora := time.Now().UTC()
	roda := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		code := jobCommand(ctx, st, key, args, agora, &o, &e)
		return code, o.String(), e.String()
	}
	code, o, e := roda("create", "-machine", "60ef", "-type", "windows_update", "-kb", "KB5127648, 5999999")
	if code != exitOK || strings.TrimSpace(o) != "1" || !strings.Contains(e, "não mostra pendente: KB5999999") {
		t.Fatalf("create: %d %q %s", code, o, e)
	}
	env, _ := mem.DeliverJobs(ctx, "60ef97e4-0001", agora)
	j, err := jobs.Verify(pub, env[0], "60ef97e4-0001", agora, 0)
	p, _ := jobs.ParseWinUpdateParams(j.Params)
	if err != nil || j.Type != jobs.TypeWinUpdate || len(p.Updates) != 1 || p.Updates[0].ID != cu || p.Updates[0].KB != "5127648" {
		t.Errorf("job: %+v %+v %v", j, p, err)
	}
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"create", "-machine", "60ef", "-type", "windows_update"}, exitConfig, "-kb vai com -type windows_update"},
		{[]string{"create", "-machine", "60ef", "-type", "rescan", "-kb", "5127648"}, exitConfig, "-kb vai com"},
		{[]string{"create", "-machine", "60ef", "-type", "windows_update", "-kb", "5999999"}, exitRuntime, "nenhum job criado"},
		{[]string{"create", "-machine", "8bb7", "-type", "windows_update", "-kb", "5127648"}, exitRuntime, "ainda não enviou busca"},
		{[]string{"create", "-machine", "9cc8", "-type", "windows_update", "-kb", "5127648"}, exitRuntime, "falhou: busca no WUA: Search: HRESULT 0x80244007 (WU_E_PT_SOAPCLIENT_SOAPFAULT"},
	} {
		if code, _, e := roda(c.args...); code != c.code || !strings.Contains(e, c.msg) {
			t.Errorf("%v: %d %s", c.args, code, e)
		}
	}
}
