package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/store"
)

// A troca da própria chave de guarda (docs/bios-senha.md, seção 14): quando ela vazou, ou quando saiu alguém que a tinha. As senhas são as mesmas; muda a chave
// que as fecha.

// escrowPurposes: os propósitos que a chave de guarda fecha, por tipo (store.EscrowKinds). A ordem é a de lá.
var escrowPurposes = []string{biospw.PurposeEscrow, biospw.PurposeFleet, adminpw.PurposeEscrow, adminpw.PurposeShared, diskkey.PurposeEscrow, biospw.PurposeEscrow}

// resealer abre com a chave de antes, fecha com a nova e confere que a nova abre o mesmo.
func resealer(oldPriv, newPriv []byte) (func(string, []byte) ([]byte, error), error) {
	newPub, err := machinebox.Public(newPriv)
	if err != nil {
		return nil, err
	}
	purposes := map[string]string{}
	for i, k := range store.EscrowKinds {
		purposes[k.Kind] = escrowPurposes[i]
	}
	return func(kind string, sealed []byte) ([]byte, error) {
		plain, err := machinebox.Open(oldPriv, purposes[kind], sealed)
		if err != nil {
			return nil, fmt.Errorf("a chave de antes não abre: %w", err)
		}
		defer clear(plain)
		out, err := machinebox.Seal(newPub, purposes[kind], plain)
		if err != nil {
			return nil, err
		}
		back, err := machinebox.Open(newPriv, purposes[kind], out)
		defer clear(back)
		if err != nil || !bytes.Equal(back, plain) {
			return nil, errors.New("a chave nova não abriu o que acabou de fechar")
		}
		return out, nil
	}, nil
}

func runBiosRekey(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bios rekey", flag.ContinueOnError)
	fs.SetOutput(stderr)
	oldFile := fs.String("old-key", "", "arquivo da chave de guarda de antes")
	newFile := fs.String("new-key", "", "arquivo da chave nova (patchd-server bios keygen)")
	apply := fs.Bool("apply", false, "grava; sem ela, só ensaia")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || *oldFile == "" || *newFile == "" || *oldFile == "-" || *newFile == "-" {
		fmt.Fprintln(stderr, "patchd-server: use -old-key ARQUIVO -new-key ARQUIVO, e -apply para gravar")
		return exitConfig
	}
	var keys [2][]byte
	var ids [2]string
	for i, f := range []string{*oldFile, *newFile} {
		priv, err := readEscrowKey(f)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: chave de guarda %s: %v\n", f, err)
			return exitConfig
		}
		defer clear(priv)
		pub, err := machinebox.Public(priv)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: chave de guarda %s: %v\n", f, err)
			return exitConfig
		}
		keys[i], ids[i] = priv, machinebox.KeyID(pub)
	}
	if ids[0] == ids[1] {
		fmt.Fprintf(stderr, "patchd-server: as duas são a mesma chave (%s)\n", ids[0])
		return exitConfig
	}
	reseal, err := resealer(keys[0], keys[1])
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitConfig
	}
	cfg, err := loadServerConfig(nil, look, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(stderr, "patchd-server: o bios rekey exige o PostgreSQL (PATCHD_DATABASE_URL ou PATCHD_DATABASE_URL_FILE)")
		return exitConfig
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	pool, err := store.Connect(ctx, cfg.DatabaseURL, 10*time.Second)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	defer pool.Close()
	list, err := store.NewPostgres(pool).RekeyEscrow(ctx, ids[0], ids[1], *apply, reseal)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: nada foi mudado: %v\n", err)
		return exitRuntime
	}
	total, other := 0, 0
	fmt.Fprintf(stdout, "da chave %s para a %s:\n", ids[0], ids[1])
	for _, r := range list {
		fmt.Fprintf(stdout, "  %6d  %s\n", r.Moved, r.Kind)
		total, other = total+r.Moved, other+r.Other
	}
	if other > 0 {
		fmt.Fprintf(stderr, "patchd-server: aviso: %d ficam como estão, fechados com uma terceira chave\n", other)
	}
	if !*apply {
		fmt.Fprintf(stdout, "ensaio: as %d abrem e fecham de novo; nada foi gravado. Com o servidor parado, repita com -apply.\n", total)
		return exitOK
	}
	fmt.Fprintf(stdout, "%d trocadas. Agora ponha a chave nova em PATCHD_BIOS_ESCROW_KEY_FILE e suba o servidor.\n", total)
	fmt.Fprintf(stderr, "Guarde a chave de antes (%s) por enquanto: as cópias de emergência antigas e a do Registro de cada computador só abrem com ela.\n"+
		"Se ela vazou, trocar a chave não basta: troque também as senhas (Rotação das senhas), que é o que invalida essas cópias.\n", ids[0])
	return exitOK
}
