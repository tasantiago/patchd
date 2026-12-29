// Package escrowcopy monta e confere a cópia de emergência da guarda (docs/bios-senha.md, seção 9): as senhas da BIOS e do administrador local que podem estar
// valendo, e as chaves do FileVault dos Macs, ainda fechadas para a chave de guarda. Sem a chave privada o arquivo não revela nada, então ele pode ir para qualquer cópia de segurança.
package escrowcopy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/biospw"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Format identifica o arquivo (e muda se o formato mudar). local_admin e filevault entraram depois, e quem não os conhece os ignora.
const Format = "patchd-bios-export-1"

// states: as que podem estar valendo. A pendente entra porque um job pode estar gravando-a agora; a que falhou e a substituída, não.
var states = []string{store.BIOSActive, store.BIOSUncertain, store.BIOSPending}

// File é o arquivo.
type File struct {
	Format     string     `json:"format"`
	CreatedAt  time.Time  `json:"created_at"`
	Note       string     `json:"note"`
	Passwords  []Row      `json:"passwords"`
	LocalAdmin []LocalRow `json:"local_admin,omitempty"`
	FileVault  []DiskRow  `json:"filevault,omitempty"`
}

// Row é uma senha da BIOS.
type Row struct {
	MachineID string    `json:"machine_id"`
	Hostname  string    `json:"hostname,omitempty"`
	Retired   bool      `json:"retired,omitempty"`
	Guard     int64     `json:"guard"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	Copy      string    `json:"copy"` // biospw.Copy
}

// LocalRow é uma senha do administrador local.
type LocalRow struct {
	MachineID string    `json:"machine_id"`
	Hostname  string    `json:"hostname,omitempty"`
	Retired   bool      `json:"retired,omitempty"`
	Account   string    `json:"account,omitempty"` // vazio: a conta de fábrica do Windows
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	KeyID     string    `json:"key_id"`
	SealedFor []string  `json:"sealed_for,omitempty"` // os registros incorporados a este: o envelope pode ser de um deles
	Escrow    []byte    `json:"escrow"`
}

// DiskRow é a chave de recuperação do FileVault de um Mac.
type DiskRow struct {
	MachineID string    `json:"machine_id"`
	Hostname  string    `json:"hostname,omitempty"`
	Retired   bool      `json:"retired,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	KeyID     string    `json:"key_id"`
	SealedFor []string  `json:"sealed_for,omitempty"`
	Escrow    []byte    `json:"escrow"`
}

// Store é o que a cópia lê.
type Store interface {
	Machines(ctx context.Context) ([]protocol.MachineSummary, error)
	RetiredMachines(ctx context.Context) ([]store.RetiredMachine, error)
	BIOSPasswords(ctx context.Context, machineID string) ([]store.BIOSPassword, error)
	LocalAdminLatest(ctx context.Context) ([]store.LocalAdminPassword, error)
	LocalAdminPasswords(ctx context.Context, machineID string) ([]store.LocalAdminPassword, error)
	ActiveDiskKeys(ctx context.Context) ([]store.DiskKey, error)
	DiskKeys(ctx context.Context, machineID string) ([]store.DiskKey, error)
	MachineMergeMembers(ctx context.Context, id string) ([]store.MachineMerge, error)
}

// Build lê a guarda inteira, inclusive a dos aposentados: a placa pode estar no estoque.
func Build(ctx context.Context, st Store, now time.Time) (File, error) {
	f := File{Format: Format, CreatedAt: now, Passwords: []Row{},
		Note: "Senhas da BIOS e do administrador local, e chaves do FileVault, fechadas para a chave de guarda; sem a chave privada não revelam nada. " +
			"Para revelar sem o servidor: patchd-server bios reveal -key CHAVE -file ESTE_ARQUIVO -machine ID_OU_NOME. " +
			"Para provar que a chave do cofre serve: patchd-server bios check -key CHAVE -file ESTE_ARQUIVO"}
	active, err := st.Machines(ctx)
	if err != nil {
		return f, err
	}
	retired, err := st.RetiredMachines(ctx)
	if err != nil {
		return f, err
	}
	latest, err := st.LocalAdminLatest(ctx)
	if err != nil {
		return f, err
	}
	disks, err := st.ActiveDiskKeys(ctx)
	if err != nil {
		return f, err
	}
	merges, err := st.MachineMergeMembers(ctx, "") // todas
	if err != nil {
		return f, err
	}
	local, disk, sources := map[string]bool{}, map[string]bool{}, map[string][]string{}
	for _, k := range disks {
		disk[k.MachineID] = true
	}
	for _, l := range latest {
		if slices.Contains(states, l.State) {
			local[l.MachineID] = true
		}
	}
	for _, m := range merges {
		if m.SourceID != m.TargetID {
			sources[m.TargetID] = append(sources[m.TargetID], m.SourceID)
		}
	}
	one := func(id, hostname string, retired bool) error {
		list, err := st.BIOSPasswords(ctx, id)
		if err != nil {
			return err
		}
		for _, b := range list {
			if !slices.Contains(states, b.State) {
				continue
			}
			c, err := biospw.Copy{MachineID: b.MachineID, Guard: b.ID, KeyID: b.EscrowKeyID, Escrow: b.Escrow}.Format()
			if err != nil {
				return fmt.Errorf("senha #%d da máquina %s: %w", b.ID, b.MachineID, err)
			}
			f.Passwords = append(f.Passwords, Row{MachineID: id, Hostname: hostname, Retired: retired, Guard: b.ID, State: b.State, CreatedAt: b.CreatedAt, Copy: c})
		}
		if disk[id] {
			keys, err := st.DiskKeys(ctx, id)
			if err != nil {
				return err
			}
			for _, k := range keys {
				if k.State == store.DiskKeyActive {
					f.FileVault = append(f.FileVault, DiskRow{MachineID: id, Hostname: hostname, Retired: retired, CreatedAt: k.CreatedAt, KeyID: k.EscrowKeyID, SealedFor: sources[id], Escrow: k.Escrow})
				}
			}
		}
		if !local[id] {
			return nil
		}
		admins, err := st.LocalAdminPasswords(ctx, id)
		if err != nil {
			return err
		}
		for _, l := range admins {
			if slices.Contains(states, l.State) {
				f.LocalAdmin = append(f.LocalAdmin, LocalRow{MachineID: id, Hostname: hostname, Retired: retired, Account: l.Account, State: l.State, CreatedAt: l.CreatedAt,
					KeyID: l.EscrowKeyID, SealedFor: sources[id], Escrow: l.Escrow})
			}
		}
		return nil
	}
	for _, m := range active {
		if err := one(m.ID, m.Hostname, false); err != nil {
			return f, err
		}
	}
	for _, m := range retired {
		if err := one(m.ID, m.Hostname, true); err != nil {
			return f, err
		}
	}
	return f, nil
}

// Total conta o que o arquivo guarda.
func (f File) Total() int { return len(f.Passwords) + len(f.LocalAdmin) + len(f.FileVault) }

// Machines conta os computadores com alguma senha no arquivo.
func (f File) Machines() int {
	ids := map[string]bool{}
	for _, r := range f.Passwords {
		ids[r.MachineID] = true
	}
	for _, r := range f.LocalAdmin {
		ids[r.MachineID] = true
	}
	for _, r := range f.FileVault {
		ids[r.MachineID] = true
	}
	return len(ids)
}

// Encode escreve o arquivo.
func (f File) Encode() ([]byte, error) {
	b, err := json.MarshalIndent(f, "", "  ")
	return append(b, '\n'), err
}

// Parse lê o arquivo.
func Parse(raw []byte) (File, error) {
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return f, fmt.Errorf("não é um arquivo do bios export: %w", err)
	}
	if f.Format != Format {
		return f, fmt.Errorf("formato %q, esperava %q", f.Format, Format)
	}
	return f, nil
}

// Reveal abre a senha com a chave privada de guarda.
func (r Row) Reveal(priv []byte) (string, error) {
	c, err := biospw.ParseCopy(r.Copy)
	if err != nil {
		return "", err
	}
	return c.Reveal(priv)
}

// Reveal abre a senha, também a que veio de um registro incorporado a este.
func (r LocalRow) Reveal(priv []byte) (string, error) {
	return reveal(priv, r.KeyID, append([]string{r.MachineID}, r.SealedFor...), adminpw.ErrOtherMachine, func(id string) (string, error) { return adminpw.Open(priv, id, r.Escrow) })
}

// Reveal abre a chave, também a que veio de um registro incorporado a este.
func (r DiskRow) Reveal(priv []byte) (string, error) {
	return reveal(priv, r.KeyID, append([]string{r.MachineID}, r.SealedFor...), diskkey.ErrOtherMachine, func(id string) (string, error) { return diskkey.Open(priv, id, r.Escrow) })
}

// reveal tenta os registros do computador, até o do envelope.
func reveal(priv []byte, keyID string, ids []string, other error, open func(id string) (string, error)) (pw string, err error) {
	pub, err := machinebox.Public(priv)
	if err != nil {
		return "", err
	}
	if id := machinebox.KeyID(pub); id != keyID {
		return "", fmt.Errorf("%w (%s; esta chave é %s)", biospw.ErrOtherKey, keyID, id)
	}
	for _, id := range ids {
		if pw, err = open(id); !errors.Is(err, other) {
			break
		}
	}
	return pw, err
}

// Problem é uma senha que a chave não abriu.
type Problem struct{ What, Why string }

// Check abre todas com a chave e joga fora o que leu: prova que a chave do cofre serve, sem mostrar nenhuma.
func (f File) Check(priv []byte) (ok int, bad []Problem) {
	try := func(what string, reveal func([]byte) (string, error)) {
		if _, err := reveal(priv); err != nil {
			bad = append(bad, Problem{what, err.Error()})
			return
		}
		ok++
	}
	for _, r := range f.Passwords {
		try(fmt.Sprintf("BIOS de %s (%s), guarda #%d", name(r.Hostname), r.MachineID, r.Guard), r.Reveal)
	}
	for _, r := range f.LocalAdmin {
		try(fmt.Sprintf("administrador local de %s (%s)", name(r.Hostname), r.MachineID), r.Reveal)
	}
	for _, r := range f.FileVault {
		try(fmt.Sprintf("FileVault de %s (%s)", name(r.Hostname), r.MachineID), r.Reveal)
	}
	return ok, bad
}

func name(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "—"
	}
	return s
}
