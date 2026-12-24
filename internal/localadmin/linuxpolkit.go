package localadmin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tasantiago/patchd/internal/tempadmin"
)

// A janela que pede a senha de um administrador (o polkit). O GNOME e o Cinnamon consideram uma conta só: a da própria pessoa, se ela for
// administradora; senão o root, se ele valer; senão a primeira da lista. Num computador que já tem outro administrador, a senha da conta de
// suporte seria recusada sem dizer por quê. Por isso ela vai para o começo da lista, e o que o computador já aceitava continua valendo.

const (
	polkitRules = "/etc/polkit-1/rules.d"
	polkitLists = "/etc/polkit-1/localauthority.conf.d" // o polkit 0.105, do Ubuntu 22.04
	// Depois da regra do administrador por tempo limitado (49-patchd-tempo-), que é da própria pessoa, e antes das da distribuição.
	askedRule = polkitRules + "/49-patchd-z-suporte.rules"
	askedList = "90-patchd-suporte.conf"
	askedHead = "patchd: a janela que pede a senha de um administrador aceita a da conta de suporte da TI (docs/admin-local.md)."
)

// oneAccount: as áreas de trabalho em que a janela não deixa escolher a conta.
var oneAccount = []string{"/usr/bin/gnome-shell", "/usr/bin/cinnamon"}

// askedJS é a regra. As outras são perguntadas pela lista interna do polkit, a mesma desde a primeira versão com regras; sem ela, valem os
// grupos de administradores das distribuições.
func askedJS(account string) string {
	id, _ := json.Marshal("unix-user:" + account)
	return fmt.Sprintf(`// %s
// Para quem já é administrador, nada muda.
polkit.addAdminRule(function support(action, subject) {
    if (subject.isInGroup("sudo") || subject.isInGroup("wheel")) {
        return null;
    }
    var others = null, rules = polkit._adminRuleFuncs || [];
    for (var i = rules.indexOf(support) + 1; i < rules.length && !others; i++) {
        others = rules[i](action, subject);
    }
    return [%s].concat(others || ["unix-group:sudo", "unix-group:wheel"]);
});
`, askedHead, id)
}

// askFirst põe a conta de suporte no começo da lista. A senha já foi trocada: o que der errado aqui é um aviso, e não uma falha.
func (l linuxSupport) askFirst(ctx context.Context, account string) string {
	needed := account == linuxRoot // que não é de grupo nenhum: sem a regra, janela nenhuma o aceita
	for _, p := range oneAccount {
		needed = needed || l.has(p)
	}
	path, text := askedRule, askedJS(account)
	switch {
	case !needed:
		return ""
	case l.has(polkitRules):
	case l.has(polkitLists):
		path = polkitLists + "/" + askedList
		text = "# " + askedHead + "\n[Configuration]\nAdminIdentities=unix-user:" + account + ";" + tempadmin.ListedAdmins(l.root, askedList, tempadmin.TimedList) + "\n"
	default: // sem o polkit, não há janela
		return ""
	}
	if out, err := l.write(ctx, path, "0644", text); err != nil { // o polkit não é o root, e precisa ler
		return " (a janela que pede a senha de administrador pode pedir a de outra conta: a regra do polkit não foi escrita: " + lastLine(out) + ")"
	}
	return ""
}
