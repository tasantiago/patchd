package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// A chave de guarda nova abre tudo que a de antes abria, e nada mais muda: nem o estado, nem a idade, que é o que decide a próxima troca.
func TestTrocaDaChaveDeGuarda(t *testing.T) {
	url, ctx, dir := bancoDoTerminal(t), context.Background(), t.TempDir()
	pool, err := store.Connect(ctx, url, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	st := store.NewPostgres(pool)
	var priv, pub [3][]byte
	var arq, kid [3]string
	for i := range priv {
		priv[i], _ = machinebox.Generate()
		pub[i], _ = machinebox.Public(priv[i])
		kid[i], arq[i] = machinebox.KeyID(pub[i]), filepath.Join(dir, "guarda"+string(rune('0'+i))+".key")
		if err := os.WriteFile(arq[i], []byte(machinebox.EncodePrivate(priv[i])+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const id, outro = "60ef97e4-0001", "7aa604f7-0002"
	for _, m := range []string{id, outro} {
		if _, err := st.SaveInventory(ctx, m, protocol.InventoryReport{SchemaVersion: 1, Hash: m, OS: protocol.OSInfo{Hostname: "pc-" + m[:4]}}); err != nil {
			t.Fatal(err)
		}
	}
	velha := time.Now().UTC().AddDate(0, 0, -200).Truncate(time.Microsecond)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	bios, local, disco := "abcd2345efgh", adminpw.Generate(), "ABCD-EFGH-IJKL-MNOP-QRST-UVWX"
	env, _ := biospw.Seal(pub[0], id, bios)
	g, _, err := st.CreateBIOSPassword(ctx, store.BIOSPassword{MachineID: id, Escrow: env, EscrowKeyID: kid[0], CreatedAt: velha, CreatedBy: "ana"})
	ok(err)
	_, err = st.AttachBIOSJob(ctx, g.ID, 77, velha)
	ok(err)
	_, err = st.SettleBIOSPassword(ctx, g.ID, 77, store.BIOSActive, "teste", velha)
	ok(err)
	env, _ = biospw.Seal(pub[2], outro, bios) // de uma terceira chave: fica como está
	_, _, err = st.CreateBIOSPassword(ctx, store.BIOSPassword{MachineID: outro, Escrow: env, EscrowKeyID: kid[2], CreatedAt: velha, CreatedBy: "ana"})
	ok(err)
	env, _ = biospw.SealFleet(pub[0], "hp", "padrao1234")
	ok(st.SetBIOSFleetPassword(ctx, store.BIOSFleetPassword{Vendor: "hp", Escrow: env, EscrowKeyID: kid[0], SetAt: velha, SetBy: "ana"}))
	env, _ = adminpw.Seal(pub[0], id, local)
	_, _, err = st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: id, Escrow: env, EscrowKeyID: kid[0], CreatedAt: velha, CreatedBy: "automático"})
	ok(err)
	env, _ = adminpw.SealShared(pub[0], "suporte", "Senha-de-hoje-9")
	ok(st.SetMacSupportPassword(ctx, store.MacSupportPassword{Account: "suporte", Escrow: env, EscrowKeyID: kid[0], SetAt: velha, SetBy: "ana"}))
	env, err = diskkey.Seal(pub[0], id, disco)
	ok(err)
	_, err = st.AddDiskKey(ctx, store.DiskKey{MachineID: id, Escrow: env, EscrowKeyID: kid[0], JobID: 5, MadeAt: velha, CreatedAt: velha})
	ok(err)
	// A que o técnico ainda vai digitar, de uma ficha aberta.
	img, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Windows 11", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Active: true, UpdatedAt: velha, UpdatedBy: "ana"})
	ok(err)
	ficha, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: "41200", ImageID: img, ImageName: "Windows 11", Hostname: "PC-041200", CreatedAt: velha, CreatedBy: "ana"}, "")
	ok(err)
	digitada, _ := biospw.Seal(pub[0], "ficha:1", "bafetuka2749")
	_, _, err = st.CreateProvisionBIOS(ctx, store.ProvisionBIOS{OrderID: ficha, Escrow: digitada, EscrowKeyID: kid[0], CreatedAt: velha, CreatedBy: "ana"}, 0)
	ok(err)

	roda := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		look := func(k string) (string, bool) { return url, k == "PATCHD_DATABASE_URL" }
		code := runBios(append([]string{"rekey"}, args...), look, &o, &e)
		for _, s := range []string{bios, local, disco, "padrao1234", "Senha-de-hoje-9", "bafetuka2749"} {
			if strings.Contains(o.String()+e.String(), s) {
				t.Fatal("mostrou uma senha")
			}
		}
		return code, o.String(), e.String()
	}
	abre := func(i int) (n int) {
		l, _ := st.BIOSPasswords(ctx, id)
		if pw, err := biospw.Open(priv[i], id, l[0].Escrow); err == nil && pw == bios && l[0].EscrowKeyID == kid[i] {
			n++
		}
		if !l[0].UpdatedAt.Equal(velha) || l[0].State != store.BIOSActive {
			t.Errorf("a senha é a mesma, e a idade também: %+v", l[0])
		}
		f, _ := st.BIOSFleetPasswords(ctx)
		if pw, err := biospw.OpenFleet(priv[i], "hp", f[0].Escrow); err == nil && pw == "padrao1234" && f[0].EscrowKeyID == kid[i] {
			n++
		}
		a, _ := st.LocalAdminPasswords(ctx, id)
		if pw, err := adminpw.Open(priv[i], id, a[0].Escrow); err == nil && pw == local && a[0].EscrowKeyID == kid[i] {
			n++
		}
		m, _, _ := st.MacSupportPassword(ctx, "suporte")
		if pw, err := adminpw.OpenShared(priv[i], "suporte", m.Escrow); err == nil && pw == "Senha-de-hoje-9" && m.EscrowKeyID == kid[i] {
			n++
		}
		d, _ := st.DiskKeys(ctx, id)
		if k, err := diskkey.Open(priv[i], id, d[0].Escrow); err == nil && k == disco && d[0].EscrowKeyID == kid[i] {
			n++
		}
		b, _, _ := st.ProvisionBIOS(ctx, ficha)
		if pw, err := biospw.Open(priv[i], "ficha:1", b.Escrow); err == nil && pw == "bafetuka2749" && b.EscrowKeyID == kid[i] {
			n++
		}
		return n
	}
	if n := abre(0); n != 6 {
		t.Fatal("o teste começa com seis na chave de antes:", n)
	}
	if code, o, e := roda("-old-key", arq[0], "-new-key", arq[1]); code != exitOK || !strings.Contains(o, "ensaio: as 6 abrem") || !strings.Contains(e, "1 ficam como estão") || abre(0) != 6 {
		t.Fatalf("o ensaio não grava: %d %s%s", code, o, e)
	}
	if code, _, _ := roda("-old-key", arq[0], "-new-key", arq[0], "-apply"); code != exitConfig {
		t.Error("a mesma chave")
	}
	// Um envelope estragado: nada muda, nem os outros.
	if _, err := pool.Exec(ctx, `UPDATE disk_keys SET escrow = 'x'`); err != nil {
		t.Fatal(err)
	}
	if code, _, e := roda("-old-key", arq[0], "-new-key", arq[1], "-apply"); code != exitRuntime || !strings.Contains(e, "nada foi mudado") || !strings.Contains(e, "FileVault") || abre(0) != 5 {
		t.Errorf("tudo ou nada: %d %s", code, e)
	}
	if _, err := pool.Exec(ctx, `UPDATE disk_keys SET escrow = $1`, env); err != nil {
		t.Fatal(err)
	}
	if code, o, e := roda("-old-key", arq[0], "-new-key", arq[1], "-apply"); code != exitOK || !strings.Contains(o, "6 trocadas") || !strings.Contains(e, "troque também as senhas") || abre(1) != 6 || abre(0) != 0 {
		t.Errorf("%d %s%s", code, o, e)
	}
	l, _ := st.BIOSPasswords(ctx, outro)
	if pw, err := biospw.Open(priv[2], outro, l[0].Escrow); err != nil || pw != bios {
		t.Error("a da terceira chave não muda:", err)
	}
	if code, o, _ := roda("-old-key", arq[0], "-new-key", arq[1], "-apply"); code != exitOK || !strings.Contains(o, "0 trocadas") {
		t.Error("de novo: nada a fazer", o)
	}
	if a := cliAction([]string{"bios", "rekey", "-old-key", "x"}); a != "" {
		t.Error("o ensaio não entra na trilha:", a)
	}
	if a := cliAction([]string{"bios", "rekey", "-apply"}); a != "cli.bios.rekey" {
		t.Error(a)
	}
	if a := cliAction([]string{"bios", "export"}); a != "cli.bios.export" {
		t.Error(a)
	}
}
