// Package mycomputer diz a quem usa o computador o que está para atrapalhar o trabalho dela
// (docs/meu-computador.md): a senha que vence, o certificado digital, o disco cheio, o relógio, a
// bateria. Roda no agente e responde só à própria pessoa; nada vai ao servidor.
package mycomputer

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/certs"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	keep         = 10 * time.Minute // a mesma leitura serve por este tempo (ela pergunta ao controlador de domínio)
	passwordSoon = 7 * 24 * time.Hour
	certSoon     = 30 * 24 * time.Hour
	diskWarn     = 10.0 // % livre
	diskAct      = 5.0
	diskActGB    = 5
	uptimeDays   = 14
	batteryLow   = 50
	skewWarn     = 60 // segundos
)

// Reader junta as leituras. Os campos são as do agente; os testes trocam.
type Reader struct {
	Diagnose func(ctx context.Context) protocol.Diagnosis // só os blocos que interessam aqui
	Disks    func(ctx context.Context) []protocol.Disk
	OS       string // GOOS
	Now      func() time.Time

	mu    sync.Mutex
	at    time.Time
	diag  protocol.Diagnosis
	disks []protocol.Disk
}

// Read responde a account (DOMINIO\usuario, do token de quem chamou): só o que é dela e o que é do
// computador. O de outra pessoa com a sessão aberta não aparece.
func (r *Reader) Read(ctx context.Context, account string) protocol.MyComputer {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	if age := now.Sub(r.at); r.at.IsZero() || age >= keep || age < 0 {
		d, disks := r.Diagnose(ctx), r.Disks(ctx)
		if ctx.Err() == nil { // a leitura cortada no meio não vale pelos próximos minutos
			r.at, r.diag, r.disks = now, d, disks
		} else {
			return protocol.MyComputer{At: now.UTC(), Items: judge(d, disks, account, r.OS, now)}
		}
	}
	return protocol.MyComputer{At: r.at.UTC(), Items: judge(r.diag, r.disks, account, r.OS, now)}
}

func judge(d protocol.Diagnosis, disks []protocol.Disk, account, os string, now time.Time) []protocol.MyItem {
	var out []protocol.MyItem
	add := func(id, level, title, do, tab string) {
		out = append(out, protocol.MyItem{ID: id, Level: level, Title: title, Do: do, Tab: tab})
	}
	for _, x := range d.Accounts {
		if strings.EqualFold(x.Account, account) {
			password(x, os, now, add)
		}
	}
	certificate(d.Certs, account, now, add)
	disk(disks, os, add)
	if s := d.Server; s != nil && s.SkewSeconds != nil {
		if k := *s.SkewSeconds; k > skewWarn || k < -skewWarn {
			add("relogio", protocol.MyWarn, "O relógio deste computador está errado", "Com a hora errada, sites e sistemas recusam a entrada. Peça ajuda à equipe de TI, ou use “Tente resolver agora”, se aparecer lá.", "ajuda")
		} else {
			add("relogio", protocol.MyFine, "Relógio certo", "", "")
		}
	}
	if d.BootAt != nil && os != "linux" {
		if days := int(now.Sub(*d.BootAt) / (24 * time.Hour)); days > uptimeDays {
			add("ligado", protocol.MyWarn, fmt.Sprintf("Ligado há %d dias sem reiniciar", days), "Reiniciar resolve boa parte da lentidão. Salve o trabalho e escolha Reiniciar, não Desligar.", "reinicio")
		}
	}
	if b := d.Battery; b != nil && b.Health > 0 {
		if b.Health < batteryLow {
			add("bateria", protocol.MyWarn, "A bateria está gasta", fmt.Sprintf("Ela segura %d%% da carga de quando era nova. Fique perto da tomada e peça a troca à equipe de TI.", b.Health), "ajuda")
		} else {
			add("bateria", protocol.MyFine, "Bateria em bom estado", "", "")
		}
	}
	for i := range out {
		out[i].Notify = notifyToday(out[i], d.Certs, account, now)
	}
	slices.SortStableFunc(out, func(a, b protocol.MyItem) int { return cmp.Compare(rank(a.Level), rank(b.Level)) })
	return out
}

// notifyToday: a conta e a senha avisam todo dia (faltam poucos, ou já parou); o certificado, perto de
// 30 e de 15 dias, na última semana e, vencido, uma vez por semana; o disco, a cada três dias.
func notifyToday(it protocol.MyItem, list []protocol.DiagCert, account string, now time.Time) bool {
	if it.Level != protocol.MyAct {
		return false
	}
	switch it.ID {
	case "conta", "senha":
		return true
	case "disco":
		return now.YearDay()%3 == 0
	case "certificado":
		for _, c := range certs.Current(list) {
			if !c.ICP || !strings.EqualFold(c.Person, account) {
				continue
			}
			switch n := calendarDays(c.Until, now); {
			case n < 0:
				return -n%7 == 1
			case n <= 7, n >= 13 && n <= 15, n >= 28 && n <= 30:
				return true
			}
		}
	}
	return false
}

// calendarDays: quantos dias faltam, pelo calendário de quem lê (negativo: já passou).
func calendarDays(at, now time.Time) int {
	midnight := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	return int(midnight(at.In(now.Location())).Sub(midnight(now)) / (24 * time.Hour))
}

func rank(level string) int {
	return slices.Index([]string{protocol.MyAct, protocol.MyWarn, protocol.MyFine}, level)
}

type adder = func(id, level, title, do, tab string)

func password(x protocol.DiagAccount, os string, now time.Time, add adder) {
	how := "Aperte Ctrl+Alt+Del e escolha Alterar uma senha."
	if os != "windows" {
		how = "Troque nas configurações de usuário do sistema."
	}
	if !x.Local {
		how += " Fora da instituição, ligue a VPN antes. Depois, troque também no celular."
	}
	switch {
	case x.Disabled || x.Expired:
		add("conta", protocol.MyAct, "A validade da sua conta acabou", "O que está aberto continua, mas você pode não conseguir entrar de novo. Fale com a equipe de TI.", "ajuda")
		return
	case x.Locked:
		add("conta", protocol.MyAct, "Sua conta está bloqueada", "A senha foi digitada errada vezes demais, por você ou por um aparelho que guardou a senha antiga. Pastas e impressoras param de funcionar. Peça o desbloqueio à equipe de TI.", "ajuda")
		return
	case x.PasswordExpired || x.PasswordExpiresAt != nil && !now.Before(*x.PasswordExpiresAt):
		add("senha", protocol.MyAct, "Sua senha venceu", "Pastas, impressoras e o próximo login vão recusar você. "+how, "")
		return
	}
	if x.PasswordExpiresAt == nil {
		add("senha", protocol.MyFine, "Sua senha está valendo", "", "")
		return
	}
	if at := *x.PasswordExpiresAt; at.Sub(now) <= passwordSoon {
		add("senha", protocol.MyAct, "Sua senha vence "+when(at, now), how, "")
	} else {
		add("senha", protocol.MyFine, "Sua senha vale até "+at.In(now.Location()).Format("02/01/2006"), "", "")
	}
}

func certificate(list []protocol.DiagCert, account string, now time.Time, add adder) {
	for _, c := range certs.Current(list) {
		if !c.ICP || !strings.EqualFold(c.Person, account) {
			continue
		}
		day := c.Until.In(now.Location()).Format("02/01/2006")
		switch left := c.Until.Sub(now); {
		case left <= 0:
			add("certificado", protocol.MyAct, "O certificado digital de "+c.Name+" venceu em "+day, "Ele não assina mais nem entra nos sistemas que pedem certificado. Se já renovou, ligue o token novo; se não, procure a autoridade certificadora ou a equipe de TI.", "ajuda")
		case left <= certSoon:
			add("certificado", protocol.MyAct, "O certificado digital de "+c.Name+" vence "+when(c.Until, now), "Renove antes: enquanto ele vale, a renovação costuma ser pela internet; depois, pede nova identificação.", "")
		default:
			add("certificado", protocol.MyFine, "Certificado digital de "+c.Name+" válido até "+day, "", "")
		}
	}
}

func disk(disks []protocol.Disk, os string, add adder) {
	fine := ""
	for _, d := range disks {
		if d.TotalBytes == 0 {
			continue
		}
		free, name := float64(d.FreeBytes)*100/float64(d.TotalBytes), "O disco "+d.Mount
		if d.Mount == "/" || strings.EqualFold(strings.TrimSuffix(d.Mount, `\`), "C:") {
			name = "O disco"
		}
		left, do := size(d.FreeBytes), "Esvazie a Lixeira, apague o que não usa em Downloads e guarde os arquivos do trabalho na rede. Se não bastar, peça ajuda à equipe de TI."
		switch {
		case free < diskAct && d.FreeBytes < 4*diskActGB<<30 || d.FreeBytes < diskActGB<<30 && free < diskWarn:
			add("disco", protocol.MyAct, name+" está quase cheio: restam "+left, "Sem espaço, programas travam e as atualizações param. "+do, "ajuda")
		case free < diskWarn:
			add("disco", protocol.MyWarn, name+" está enchendo: restam "+left, do, "")
		case fine == "" && name == "O disco":
			fine = left
		}
	}
	if fine != "" {
		add("disco", protocol.MyFine, "Disco com espaço: "+fine+" livres", "", "")
	}
}

func size(b uint64) string {
	gb := float64(b) / (1 << 30)
	switch {
	case gb >= 10:
		return fmt.Sprintf("%.0f GB", gb)
	case gb >= 1:
		return strings.Replace(fmt.Sprintf("%.1f GB", gb), ".", ",", 1)
	}
	return fmt.Sprintf("%d MB", b>>20)
}

// when: "hoje", "amanhã" ou "em 5 dias", pelo calendário de quem lê.
func when(at, now time.Time) string {
	switch days := calendarDays(at, now); days {
	case 0:
		return "hoje, às " + at.In(now.Location()).Format("15:04")
	case 1:
		return "amanhã"
	default:
		return fmt.Sprintf("em %d dias", days)
	}
}
