package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/escrowcopy"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/store"
)

// A cópia de emergência da guarda (docs/bios-senha.md, seção 9). O export tira do banco as
// senhas que podem estar valendo, ainda fechadas para a chave de guarda: o arquivo pode ir
// para qualquer cópia de segurança, porque sem a chave privada não revela nada. O reveal
// abre uma cópia (do arquivo ou do Registro da máquina) num computador qualquer, sem servidor
// e sem banco: é o caminho de quando o servidor caiu.

func runBiosExport(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bios export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "arquivo da cópia (substituído por inteiro a cada exportação)")
	if err := fs.Parse(args); err != nil || *out == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "patchd-server: informe -out ARQUIVO para a cópia das senhas cifradas")
		return exitConfig
	}
	cfg, err := loadServerConfig(nil, look, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(stderr, "patchd-server: o bios export exige o PostgreSQL (PATCHD_DATABASE_URL ou PATCHD_DATABASE_URL_FILE)")
		return exitConfig
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := store.Connect(ctx, cfg.DatabaseURL, 10*time.Second)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	defer pool.Close()
	file, err := biosExport(ctx, store.NewPostgres(pool), *out, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(stdout, "%d senhas cifradas de %d máquinas em %s (%d da BIOS, %d do administrador local, %d do FileVault)\n", file.Total(), file.Machines(), *out,
		len(file.Passwords), len(file.LocalAdmin), len(file.FileVault))
	return exitOK
}

// biosExport grava o arquivo: num temporário ao lado e depois renomeado, para uma exportação
// agendada nunca deixar meio arquivo no lugar da cópia boa.
func biosExport(ctx context.Context, st escrowcopy.Store, out string, now time.Time) (escrowcopy.File, error) {
	file, err := escrowcopy.Build(ctx, st, now)
	if err != nil {
		return file, err
	}
	data, err := file.Encode()
	if err != nil {
		return file, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".bios-export-*") // 0600
	if err != nil {
		return file, err
	}
	defer os.Remove(tmp.Name()) // sem efeito depois do Rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return file, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return file, err
	}
	if err := tmp.Close(); err != nil {
		return file, err
	}
	return file, os.Rename(tmp.Name(), out)
}

// biosStdin: de onde o reveal lê a chave com -key - (trocado nos testes).
var biosStdin io.Reader = os.Stdin

// runBiosReveal abre cópias com a chave privada de guarda. Não usa configuração nem banco.
func runBiosReveal(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bios reveal", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFile := fs.String("key", "", "arquivo da chave privada de guarda (- lê da entrada)")
	copyText := fs.String("copia", "", "a cópia lida no Registro da máquina (patchd-bios-1:...)")
	exportFile := fs.String("file", "", "o arquivo do bios export")
	machine := fs.String("machine", "", "com -file: o ID da máquina (ou o começo dele) ou o nome")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || *keyFile == "" ||
		(*copyText == "") == (*exportFile == "") || (*exportFile != "" && *machine == "") {
		fmt.Fprintln(stderr, "patchd-server: use -key CHAVE com -copia TEXTO, ou -key CHAVE -file EXPORT -machine ID_OU_NOME")
		return exitConfig
	}
	priv, err := readEscrowKey(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: chave de guarda: %v\n", err)
		return exitConfig
	}
	defer clear(priv)

	type item struct {
		label   string
		reveal  func([]byte) (string, error)
		grouped bool // a da BIOS sai em grupos; a do administrador local já tem os hífens dela
	}
	var items []item
	if *copyText != "" {
		label := "cópia do Registro"
		if c, err := biospw.ParseCopy(*copyText); err == nil {
			label += fmt.Sprintf(", guarda #%d", c.Guard)
		}
		items = []item{{label, escrowcopy.Row{Copy: *copyText}.Reveal, true}}
	} else {
		file, err := readExport(*exportFile)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitConfig
		}
		ids := map[string]bool{}
		match := func(id, hostname string) bool {
			ok := id == *machine || strings.HasPrefix(id, *machine) || strings.EqualFold(hostname, *machine)
			if ok {
				ids[id] = true
			}
			return ok
		}
		for _, r := range file.Passwords {
			if match(r.MachineID, r.Hostname) {
				items = append(items, item{fmt.Sprintf("%s (%s), %s, guarda #%d", dashed(r.Hostname), r.MachineID, r.State, r.Guard), r.Reveal, true})
			}
		}
		for _, r := range file.LocalAdmin {
			if match(r.MachineID, r.Hostname) {
				account := r.Account
				if account == "" {
					account = "Administrador"
				}
				items = append(items, item{fmt.Sprintf("%s (%s), administrador local (%s), %s", dashed(r.Hostname), r.MachineID, account, r.State), r.Reveal, false})
			}
		}
		for _, r := range file.FileVault {
			if match(r.MachineID, r.Hostname) {
				items = append(items, item{fmt.Sprintf("%s (%s), chave do FileVault", dashed(r.Hostname), r.MachineID), r.Reveal, false})
			}
		}
		switch {
		case len(ids) == 0:
			fmt.Fprintf(stderr, "patchd-server: nenhuma senha de %q no arquivo\n", *machine)
			return exitRuntime
		case len(ids) > 1:
			fmt.Fprintf(stderr, "patchd-server: %q casa com %d máquinas: use o ID inteiro\n", *machine, len(ids))
			return exitConfig
		}
	}
	code := exitOK
	for _, it := range items {
		pw, err := it.reveal(priv)
		if err == nil {
			if it.grouped {
				pw = biospw.Grouped(pw)
			}
			fmt.Fprintf(stdout, "%s: %s\n", it.label, pw)
			continue
		}
		fmt.Fprintf(stderr, "patchd-server: %s: %v\n", it.label, err)
		code = exitRuntime
	}
	fmt.Fprintln(stderr, "Revelação offline: não entra na trilha do patchd. Registre no chamado e, com o servidor de volta, "+
		"troque a senha pela guarda (Preparar senha nova).")
	return code
}

func dashed(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// readEscrowKey lê a chave privada de um arquivo, ou da entrada com "-" (colada do cofre de
// senhas, sem passar pelo disco).
func readEscrowKey(path string) ([]byte, error) {
	var raw []byte
	var err error
	if path == "-" {
		line, rerr := bufio.NewReader(io.LimitReader(biosStdin, 4096)).ReadString('\n')
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, rerr
		}
		raw = []byte(line)
	} else if raw, err = os.ReadFile(path); err != nil { // #nosec G304 -- arquivo da chave informado pelo operador
		return nil, err
	}
	defer clear(raw)
	priv, err := machinebox.ParsePrivate(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, err
	}
	return priv, nil
}

func readExport(path string) (escrowcopy.File, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- arquivo do export informado pelo operador
	if err != nil {
		return escrowcopy.File{}, err
	}
	f, err := escrowcopy.Parse(raw)
	if err != nil {
		return f, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

// runBiosCheck prova que a chave guardada no cofre abre a cópia inteira, sem mostrar nenhuma senha. Sem configuração e sem banco: é o ensaio de quando o
// servidor caiu.
func runBiosCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bios check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFile := fs.String("key", "", "arquivo da chave privada de guarda (- lê da entrada)")
	exportFile := fs.String("file", "", "o arquivo do bios export, ou o baixado do painel")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || *keyFile == "" || *exportFile == "" {
		fmt.Fprintln(stderr, "patchd-server: use -key CHAVE -file EXPORT")
		return exitConfig
	}
	priv, err := readEscrowKey(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: chave de guarda: %v\n", err)
		return exitConfig
	}
	defer clear(priv)
	file, err := readExport(*exportFile)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitConfig
	}
	ok, bad := file.Check(priv)
	pub, _ := machinebox.Public(priv)
	fmt.Fprintf(stdout, "chave %s, cópia de %s UTC: %d de %d senhas abrem\n", machinebox.KeyID(pub), file.CreatedAt.UTC().Format("02/01/2006 15:04"), ok, ok+len(bad))
	for i, b := range bad {
		if i == 20 {
			fmt.Fprintf(stderr, "patchd-server: e mais %d\n", len(bad)-i)
			break
		}
		fmt.Fprintf(stderr, "patchd-server: não abre: %s: %s\n", b.What, b.Why)
	}
	switch {
	case len(bad) > 0:
		return exitRuntime
	case ok == 0:
		fmt.Fprintln(stderr, "patchd-server: a cópia está vazia: nada foi provado")
		return exitRuntime
	}
	return exitOK
}
