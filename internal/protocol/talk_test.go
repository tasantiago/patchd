package protocol

import (
	"strings"
	"testing"
)

func TestPedidoDaConversa(t *testing.T) {
	bom := TalkRequest{ID: 1, Account: `EXEMPLO\ana.souza`, Action: TalkSay, Text: "Pode sim.\nObrigada!"}
	if err := bom.Check(); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{TalkRead, TalkBusy, TalkEnd, TalkPeek} {
		if err := (TalkRequest{ID: 1, Account: "ana", Action: a, DisplayName: "Ana Souza"}).Check(); err != nil {
			t.Error(a, err)
		}
	}
	for nome, r := range map[string]TalkRequest{
		"sem conversa":       {Account: "ana", Action: TalkRead},
		"sem conta":          {ID: 1, Action: TalkRead},
		"ação de fora":       {ID: 1, Account: "ana", Action: "apagar"},
		"sem ação":           {ID: 1, Account: "ana"},
		"mensagem vazia":     {ID: 1, Account: "ana", Action: TalkSay},
		"mensagem longa":     {ID: 1, Account: "ana", Action: TalkSay, Text: strings.Repeat("á", MaxTalkText+1)},
		"caractere de fora":  {ID: 1, Account: "ana", Action: TalkSay, Text: "a\x07b"},
		"texto ao ler":       {ID: 1, Account: "ana", Action: TalkRead, Text: "oi"},
		"nome com controle":  {ID: 1, Account: "ana", Action: TalkRead, DisplayName: "Ana\nSouza"},
		"conta com controle": {ID: 1, Account: "a\x01na", Action: TalkRead},
	} {
		if r.Check() == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
}
