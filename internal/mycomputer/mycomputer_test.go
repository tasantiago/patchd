package mycomputer

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

const ana = `EXEMPLO\ana.souza`

var agora = time.Date(2026, 12, 22, 9, 0, 0, 0, time.FixedZone("local", -4*3600))

func em(d time.Duration) *time.Time { t := agora.Add(d).UTC(); return &t }

func itens(d protocol.Diagnosis, disks []protocol.Disk, os string) []string {
	var out []string
	for _, it := range judge(d, disks, ana, os, agora) {
		s := it.Level + " " + it.Title
		if it.Notify {
			s += " [avisa]"
		}
		out = append(out, s)
	}
	return out
}

func TestOQuePrecisaDeVoce(t *testing.T) {
	dia := 24 * time.Hour
	conta := func(x protocol.DiagAccount) protocol.Diagnosis {
		x.Account = `exemplo\ANA.souza`
		return protocol.Diagnosis{Accounts: []protocol.DiagAccount{{Account: `EXEMPLO\bia`, Locked: true}, x}}
	}
	cert := func(vence time.Duration) protocol.Diagnosis {
		return protocol.Diagnosis{Certs: []protocol.DiagCert{{Person: ana, Name: "ANA DE SOUZA", ICP: true, Until: *em(vence)}, {Person: `EXEMPLO\bia`, Name: "BIA", ICP: true, Until: *em(-dia)},
			{Name: "pc", Until: *em(-dia)}, {Person: ana, Name: "vpn", Issuer: "AC Interna", Until: *em(-dia)}}}
	}
	gb := func(livre, total uint64) []protocol.Disk {
		return []protocol.Disk{{Mount: "C:", FreeBytes: livre << 30, TotalBytes: total << 30}, {Mount: "Z:"}}
	}
	skew := func(s int64) protocol.Diagnosis {
		return protocol.Diagnosis{Server: &protocol.DiagServer{SkewSeconds: &s}}
	}
	for nome, c := range map[string]struct {
		d     protocol.Diagnosis
		disks []protocol.Disk
		quer  []string
	}{
		"nada lido":             {quer: nil},
		"senha longe":           {d: conta(protocol.DiagAccount{PasswordExpiresAt: em(40 * dia)}), quer: []string{"ok Sua senha vale até 31/01/2027"}},
		"senha em 3 dias":       {d: conta(protocol.DiagAccount{PasswordExpiresAt: em(3 * dia)}), quer: []string{"agir Sua senha vence em 3 dias [avisa]"}},
		"senha amanhã cedo":     {d: conta(protocol.DiagAccount{PasswordExpiresAt: em(16 * time.Hour)}), quer: []string{"agir Sua senha vence amanhã [avisa]"}},
		"senha hoje":            {d: conta(protocol.DiagAccount{PasswordExpiresAt: em(5 * time.Hour)}), quer: []string{"agir Sua senha vence hoje, às 14:00 [avisa]"}},
		"senha vencida":         {d: conta(protocol.DiagAccount{PasswordExpired: true}), quer: []string{"agir Sua senha venceu [avisa]"}},
		"não vence":             {d: conta(protocol.DiagAccount{}), quer: []string{"ok Sua senha está valendo"}},
		"bloqueada":             {d: conta(protocol.DiagAccount{Locked: true, PasswordExpired: true}), quer: []string{"agir Sua conta está bloqueada [avisa]"}},
		"conta acabou":          {d: conta(protocol.DiagAccount{Expired: true}), quer: []string{"agir A validade da sua conta acabou [avisa]"}},
		"certificado longe":     {d: cert(200 * dia), quer: []string{"ok Certificado digital de ANA DE SOUZA válido até 10/07/2027"}},
		"certificado em 30":     {d: cert(30 * dia), quer: []string{"agir O certificado digital de ANA DE SOUZA vence em 30 dias [avisa]"}},
		"certificado em 20":     {d: cert(20 * dia), quer: []string{"agir O certificado digital de ANA DE SOUZA vence em 20 dias"}},
		"certificado em 5":      {d: cert(5 * dia), quer: []string{"agir O certificado digital de ANA DE SOUZA vence em 5 dias [avisa]"}},
		"certificado vencido":   {d: cert(-dia), quer: []string{"agir O certificado digital de ANA DE SOUZA venceu em 21/12/2026 [avisa]"}},
		"vencido há mais tempo": {d: cert(-4 * dia), quer: []string{"agir O certificado digital de ANA DE SOUZA venceu em 18/12/2026"}},
		"disco folgado":         {disks: gb(120, 240), quer: []string{"ok Disco com espaço: 120 GB livres"}},
		"disco enchendo":        {disks: gb(20, 240), quer: []string{"atencao O disco está enchendo: restam 20 GB"}},
		"disco cheio":           {disks: gb(3, 240), quer: []string{"agir O disco está quase cheio: restam 3,0 GB"}},
		"disco enorme":          {disks: gb(90, 2000), quer: []string{"atencao O disco está enchendo: restam 90 GB"}}, // 4,5%, mas há muito espaço
		"outro disco":           {disks: []protocol.Disk{{Mount: "D:", FreeBytes: 500 << 20, TotalBytes: 100 << 30}}, quer: []string{"agir O disco D: está quase cheio: restam 500 MB"}},
		"relógio":               {d: skew(-120), quer: []string{"atencao O relógio deste computador está errado"}},
		"relógio certo":         {d: skew(3), quer: []string{"ok Relógio certo"}},
		"ligado há muito":       {d: protocol.Diagnosis{BootAt: em(-20 * dia)}, quer: []string{"atencao Ligado há 20 dias sem reiniciar"}},
		"bateria":               {d: protocol.Diagnosis{Battery: &protocol.DiagBattery{Health: 40}}, quer: []string{"atencao A bateria está gasta"}},
	} {
		if got := itens(c.d, c.disks, "windows"); !slices.Equal(got, c.quer) {
			t.Errorf("%s: %q, quero %q", nome, got, c.quer)
		}
	}
	if got := itens(protocol.Diagnosis{BootAt: em(-90 * dia)}, nil, "linux"); got != nil {
		t.Errorf("o Linux fica ligado: %q", got)
	}
	// O pior vem primeiro, e o texto não fala de ninguém além de quem perguntou.
	d := conta(protocol.DiagAccount{PasswordExpiresAt: em(60 * dia)})
	d.Certs = cert(-dia).Certs
	l := judge(d, gb(20, 240), ana, "windows", agora)
	if len(l) != 3 || l[0].ID != "certificado" || l[1].ID != "disco" || l[2].ID != "senha" {
		t.Errorf("%+v", l)
	}
	for _, it := range l {
		if strings.Contains(strings.ToLower(it.Title+it.Do), "bia") {
			t.Errorf("de outra pessoa: %+v", it)
		}
	}
}

// A mesma leitura serve por dez minutos, para qualquer pessoa; a cortada no meio não fica.
func TestGuardaALeitura(t *testing.T) {
	n, hora := 0, agora
	r := &Reader{OS: "windows", Now: func() time.Time { return hora }, Disks: func(context.Context) []protocol.Disk { return nil },
		Diagnose: func(context.Context) protocol.Diagnosis {
			n++
			return protocol.Diagnosis{Accounts: []protocol.DiagAccount{{Account: ana}, {Account: `EXEMPLO\bia`, Locked: true}}}
		}}
	cortado, cancela := context.WithCancel(t.Context())
	cancela()
	r.Read(cortado, ana)
	a, b := r.Read(t.Context(), ana), r.Read(t.Context(), `EXEMPLO\bia`)
	if n != 2 || len(a.Items) != 1 || a.Items[0].ID != "senha" || len(b.Items) != 1 || b.Items[0].ID != "conta" {
		t.Errorf("%d leituras: %+v %+v", n, a, b)
	}
	hora = hora.Add(keep)
	if r.Read(t.Context(), ana); n != 3 {
		t.Errorf("%d leituras", n)
	}
	if c := r.Read(t.Context(), `EXEMPLO\desconhecida`); len(c.Items) != 0 {
		t.Errorf("%+v", c)
	}
}
