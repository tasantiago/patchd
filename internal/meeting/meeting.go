// Package meeting diz se quem usa o computador está numa reunião (microfone ou câmera em uso) ou
// com uma apresentação em tela cheia (docs/nao-atrapalhar.md). A resposta é só sim ou não: o
// programa não sai daqui.
package meeting

import (
	"strings"
	"time"
)

// maxUse: um uso contínuo mais longo que isto não é reunião. É um programa que nunca solta o
// microfone, ou o registro que ficou aberto quando o programa caiu.
const maxUse = 12 * time.Hour

// active julga um registro de uso do Windows: começou, não terminou, foi depois que o computador
// ligou e não dura horas demais.
func active(start, stop uint64, boot, now time.Time) bool {
	if start == 0 || stop != 0 {
		return false
	}
	t := fileTime(start)
	return !t.Before(boot) && !t.After(now.Add(time.Minute)) && now.Sub(t) <= maxUse
}

// fileTime: o FILETIME do Windows (intervalos de 100 ns desde 1601).
func fileTime(v uint64) time.Time {
	const epoch = 116444736000000000 // 1970 em FILETIME
	if v < epoch || v > epoch+1<<62/100 {
		return time.Time{}
	}
	return time.Unix(0, int64(v-epoch)*100)
}

// userSID: a chave de uma pessoa em HKEY_USERS: conta local ou do domínio, ou da nuvem. Fora ficam
// as do sistema e as cópias _Classes.
func userSID(name string) bool {
	return (strings.HasPrefix(name, "S-1-5-21-") || strings.HasPrefix(name, "S-1-12-1-")) && !strings.HasSuffix(name, "_Classes")
}

// presenting julga o estado que o Windows dá aos avisos: 2 (tela cheia ou o modo de apresentação do
// Windows Mobility), 3 (tela cheia exclusiva) e 4 (modo de apresentação).
func presenting(state uint32) bool { return state >= 2 && state <= 4 }
