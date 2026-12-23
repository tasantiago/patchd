package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestQuandoCuidarDaChaveDoDisco(t *testing.T) {
	agora := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	ha := func(d time.Duration) *time.Time { x := agora.Add(-d); return &x }
	const dia = 24 * time.Hour
	for nome, c := range map[string]struct {
		k    store.DiskKey
		quer string
	}{
		"nova":                              {store.DiskKey{CreatedAt: *ha(dia)}, ""},
		"um mês sem conferir":               {store.DiskKey{CreatedAt: *ha(30 * dia)}, jobs.FileVaultCheck},
		"antiga, conferida há pouco":        {store.DiskKey{CreatedAt: *ha(300 * dia), CheckedAt: ha(29 * dia)}, ""},
		"antiga, conferida há um mês":       {store.DiskKey{CreatedAt: *ha(300 * dia), CheckedAt: ha(30 * dia)}, jobs.FileVaultCheck},
		"revelada agora":                    {store.DiskKey{CreatedAt: *ha(dia), LastRevealedAt: ha(time.Hour)}, ""},
		"revelada há 8 h":                   {store.DiskKey{CreatedAt: *ha(dia), LastRevealedAt: ha(8 * time.Hour)}, jobs.FileVaultRotate},
		"revelada há pouco, sem conferir":   {store.DiskKey{CreatedAt: *ha(40 * dia), LastRevealedAt: ha(time.Hour)}, jobs.FileVaultCheck},
		"revelada há 8 h, conferida há uma": {store.DiskKey{CreatedAt: *ha(dia), LastRevealedAt: ha(9 * time.Hour), CheckedAt: ha(time.Hour)}, jobs.FileVaultRotate},
	} {
		if got := fileVaultDue(c.k, agora); got != c.quer {
			t.Errorf("%s: %q", nome, got)
		}
	}
}

// A passada, com cada tipo de Mac: o que se faz sozinho depende do que a TI escolheu, e um pedido por dia basta.
func TestPassadaDoFileVault(t *testing.T) {
	ctx := t.Context()
	guarda, _ := machinebox.Generate()
	guardaPub, _ := machinebox.Public(guarda)
	caixa, _ := machinebox.Generate()
	pub, _ := machinebox.Public(caixa)
	_, priv, _ := jobs.GenerateKey()
	sim, nao := true, false
	type mac struct {
		ligado  *bool
		donos   []string
		espera  *protocol.MacFileVault
		suporte bool // a senha da conta de suporte está na guarda
		chave   *store.DiskKey
		velha   bool // a chave não abre mais
	}
	ana, comSuporte := []string{"ana.souza"}, []string{"ana.souza", "suporte"}
	comeco := time.Now().UTC()
	mes := comeco.AddDate(0, 0, -31)
	frota := map[string]mac{
		"sem-cifra":      {ligado: &nao, donos: ana},
		"sem-dono":       {ligado: &nao, donos: []string{}},
		"dono-ignorado":  {ligado: &nao},
		"nao-disse":      {donos: ana},
		"esperando":      {ligado: &nao, donos: ana, espera: &protocol.MacFileVault{JobID: 1, Waiting: protocol.FileVaultLogin, Since: comeco}},
		"desfeito":       {ligado: &nao, donos: ana, espera: &protocol.MacFileVault{JobID: 1, Waiting: protocol.FileVaultLogin, Since: comeco, Problem: "alguém o desfez"}},
		"suporte":        {ligado: &nao, donos: comSuporte, suporte: true},
		"ligado-a-mao":   {ligado: &sim, donos: ana},
		"ligado-suporte": {ligado: &sim, donos: comSuporte, suporte: true},
		"alguem-trocou":  {ligado: &sim, donos: comSuporte, suporte: true, chave: &store.DiskKey{CreatedAt: mes}, velha: true},
		"em-dia":         {ligado: &sim, donos: ana, chave: &store.DiskKey{CreatedAt: comeco.AddDate(0, 0, -3)}},
		"conferir":       {ligado: &sim, donos: ana, chave: &store.DiskKey{CreatedAt: mes}},
		"revelada":       {ligado: &sim, donos: ana, chave: &store.DiskKey{CreatedAt: comeco.AddDate(0, 0, -3), LastRevealedBy: "bia"}},
	}
	for _, c := range []struct {
		modo string
		quer []string
	}{
		{"", []string{"conferir: conferir", "revelada: trocar"}},
		{"lixo", []string{"conferir: conferir", "revelada: trocar"}},
		{FileVaultAsk, []string{"conferir: conferir", "desfeito: ligar", "ligado-suporte: guardar com suporte", "revelada: trocar", "sem-cifra: ligar", "suporte: ligar com suporte"}},
		{FileVaultRequire, []string{"conferir: conferir", "desfeito: ligar 3", "ligado-suporte: guardar com suporte", "revelada: trocar", "sem-cifra: ligar 3", "suporte: ligar com suporte"}},
	} {
		st, agora := store.NewMemory(), comeco
		relogio := func() time.Time { return agora }
		st.SetClock(relogio)
		a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: relogio, params: parametros{LocalAdminMacKey: "suporte", FileVaultKey: c.modo}, jobKey: priv}
		if n, err := a.fileVaultPass(ctx); n != 0 || err != nil {
			t.Fatal("sem a chave de guarda: ", n, err)
		}
		WithBIOSEscrow(guarda)(a)
		contatam := func() {
			t.Helper()
			for id, m := range frota {
				if _, err := st.CheckInAll(ctx, id, store.Checkin{Capabilities: []string{protocol.CapabilityFileVault}, At: agora, State: &protocol.MachineState{CollectedAt: agora, BoxKey: machinebox.EncodePublic(pub),
					Mac: &protocol.MacState{Owners: m.donos, FileVault: m.espera}}}); err != nil {
					t.Fatal(err)
				}
			}
		}
		for id, m := range frota {
			_, _ = st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
			a.savePosture(ctx, id, protocol.Posture{CollectedAt: agora, OS: "darwin", Volumes: []protocol.PostureVolume{{Mount: "/", System: true, Encrypted: m.ligado}}})
			if m.suporte {
				env, _ := adminpw.Seal(guardaPub, id, adminpw.Generate())
				n, _, err := st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: id, Account: "suporte", Escrow: env, EscrowKeyID: machinebox.KeyID(guardaPub), CreatedAt: agora, CreatedBy: "x"})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := st.SettleLocalAdmin(ctx, n, 0, store.BIOSActive, "", agora); err != nil {
					t.Fatal(err)
				}
			}
			if m.chave == nil {
				continue
			}
			env, _ := diskkey.Seal(guardaPub, id, "AAAA-BBBB-CCCC-DDDD-EEEE-FFFF")
			if _, err := st.AddDiskKey(ctx, store.DiskKey{MachineID: id, Escrow: env, EscrowKeyID: machinebox.KeyID(guardaPub), JobID: 1, MadeAt: m.chave.CreatedAt, CreatedAt: m.chave.CreatedAt}); err != nil {
				t.Fatal(err)
			}
			l, _ := st.DiskKeys(ctx, id)
			if m.velha {
				_ = st.MarkDiskKeyChecked(ctx, id, l[0].ID, false, agora)
			}
			if m.chave.LastRevealedBy != "" {
				_ = st.MarkDiskKeyRevealed(ctx, l[0].ID, "bia", agora.Add(-9*time.Hour))
			}
		}
		// passa devolve o que pediu, a quem, tantas horas depois da última vez.
		passa := func(horas int) (fez []string) {
			t.Helper()
			agora = agora.Add(time.Duration(horas) * time.Hour)
			antes := map[string]int{}
			for id := range frota {
				l, _ := st.Jobs(ctx, id, 50)
				antes[id] = len(l)
			}
			n, err := a.fileVaultPass(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for id := range frota {
				l, _ := st.Jobs(ctx, id, 50)
				if len(l) == antes[id] {
					continue
				}
				j, _, _ := st.JobForMachine(ctx, id, l[0].ID)
				var job jobs.Job
				_ = json.Unmarshal([]byte(j.Payload), &job)
				p, err := jobs.ParseFileVaultParams(job.Params)
				if err != nil || j.CreatedBy != fileVaultAuto || len(l) != antes[id]+1 {
					t.Errorf("%s: %+v %v", id, j, err)
				}
				s := id + ": " + p.Action
				if p.Force > 0 {
					s += fmt.Sprintf(" %d", p.Force)
				}
				if p.Account != "" {
					s += " com " + p.Account
				}
				fez = append(fez, s)
			}
			slices.Sort(fez)
			if n != len(fez) {
				t.Errorf("modo %q: contou %d, fez %d", c.modo, n, len(fez))
			}
			return fez
		}
		contatam()
		// O pedido que uma pessoa fez hoje, e um job de outro tipo a caminho, não seguram a passada.
		for id, j := range map[string]jobs.Request{"conferir": {Type: jobs.TypeFileVault, Params: json.RawMessage(`{"action":"cancelar"}`)}, "revelada": {Type: jobs.TypeRescan}} {
			j.MachineID, j.TTL, j.By = id, time.Hour, "bia"
			rec, err := jobs.Issue(ctx, st, priv, j, agora)
			if err != nil {
				t.Fatal(err)
			}
			if j.Type == jobs.TypeFileVault {
				_, _ = st.FinishJob(ctx, rec.ID, jobs.StateDone, "", agora)
			}
		}
		if fez := passa(0); !slices.Equal(fez, c.quer) {
			t.Errorf("modo %q:\n%q\nqueria:\n%q", c.modo, fez, c.quer)
		}
		if fez := passa(1); len(fez) > 0 {
			t.Errorf("modo %q: pediu de novo, com o pedido a caminho: %q", c.modo, fez)
		}
		// Os pedidos falham. No mesmo dia, o Mac não é incomodado outra vez; no seguinte, sim, se ainda fala com o servidor.
		for id := range frota {
			l, _ := st.Jobs(ctx, id, 50)
			for _, j := range l {
				if _, err := st.FinishJob(ctx, j.ID, jobs.StateFailed, "não deu", agora); err != nil {
					t.Fatal(err)
				}
			}
		}
		if fez := passa(22); len(fez) > 0 {
			t.Errorf("modo %q: insistiu no mesmo dia: %q", c.modo, fez)
		}
		if fez := passa(2); len(fez) > 0 {
			t.Errorf("modo %q: pediu a quem não fala com o servidor há um dia: %q", c.modo, fez)
		}
		contatam()
		if fez := passa(0); !slices.Equal(fez, c.quer) {
			t.Errorf("modo %q, no dia seguinte: %q", c.modo, fez)
		}
	}
}
