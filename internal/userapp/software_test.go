package userapp

import (
	"html"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestLojaMantemBuscaAoConfirmar(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.Items = []protocol.SelfServiceItem{{
		App: "editor", Name: "Editor C++ & PDF", Category: "escritorio", Action: protocol.SelfServiceInstall,
	}}
	a := appDeTeste(&canal{loja: loja})
	q := url.Values{"aba": {"loja"}, "categoria": {"escritorio"}, "busca": {"C++ & PDF"}}
	lista := a.base() + "?" + q.Encode()
	// O mesmo filtro deve valer para o cartão, para a nova consulta e para Cancelar.
	link := func(pg, destino string) bool {
		return strings.Contains(html.UnescapeString(pg), `href="`+destino+`"`)
	}
	b := get(a, lista).Body.String()
	confirmar := lista + "&confirmar=editor"
	if !link(b, confirmar) || !link(b, lista) || !strings.Contains(b, `class="figura-programa escritorio"`) {
		t.Fatal("o cartão e a consulta devem preservar a categoria e o texto, incluindo + e &")
	}
	b = get(a, confirmar).Body.String()
	if !strings.Contains(b, "Instalar Editor C&#43;&#43; &amp; PDF?") || !strings.Contains(html.UnescapeString(b), `href="`+lista+`">Cancelar</a>`) {
		t.Fatal("a confirmação perdeu o programa ou a volta à busca")
	}
}

func TestLojaPedidoJaAguardando(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.Items[2].Pending = 41
	loja.Catalog.Items[2].Approval = true
	loja.Catalog.Items[2].Category = `"><script>exemplo</script>`
	a := appDeTeste(&canal{loja: loja})
	b := get(a, a.base()+"?aba=loja&confirmar=vscode").Body.String()
	if !strings.Contains(b, "Com a TI (pedido nº 41)") || strings.Contains(b, `value="instalar"`) || strings.Contains(b, "confirmar=vscode") {
		t.Fatal("uma confirmação antiga não pode oferecer de novo o pedido que já está com a TI")
	}
	if strings.Contains(b, "<script") || !strings.Contains(b, `class="figura-programa outros"`) {
		t.Fatal("categoria desconhecida precisa do ícone genérico")
	}
}

func TestAtalhosDasAtualizacoes(t *testing.T) {
	loja := lojaDeTeste(0)
	a := appDeTeste(&canal{loja: loja})
	b := get(a, a.base()).Body.String()
	if !strings.Contains(b, `href="#em-dia"`) || strings.Contains(b, `href="#sistema"`) || strings.Contains(b, "Agendar reinício") {
		t.Fatal("atalhos devem acompanhar as opções disponíveis")
	}
	loja.Catalog.Reboot = &protocol.SelfServiceRebootState{Allowed: true, Pending: new(true)}
	loja.Catalog.Windows = &protocol.SelfServiceWindowsState{Problem: "sem varredura"}
	b = get(a, a.base()).Body.String()
	if !strings.Contains(b, `href="#sistema"`) || !strings.Contains(b, `id="sistema"`) || !strings.Contains(b, "Agendar reinício") || strings.Contains(b, "O Windows está em dia") {
		t.Fatal("o atalho deve levar ao resultado da consulta mesmo quando a busca falha")
	}
}
