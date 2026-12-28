package api_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// doCanal: o que foi ao canal nestas chamadas: as mensagens novas e as mudadas.
func doCanal(cs []tgChamada, canal string) (novas, mudadas []tgChamada) {
	for _, c := range cs {
		switch chat, _ := c.P["chat_id"].(string); {
		case c.Metodo == "sendMessage" && chat == canal:
			novas = append(novas, c)
		case c.Metodo == "editMessageText" && c.P["chat_id"] != float64(81):
			mudadas = append(mudadas, c)
		}
	}
	return novas, mudadas
}

// O caminho inteiro pelo Telegram: a ficha chega ao canal, é autorizada, desfeita, o computador volta e a entrega é registrada. A mensagem do canal é uma só até
// a volta, que manda outra.
func TestTelegramProvisionamento(t *testing.T) {
	ctx := context.Background()
	defer api.SetTelegramResultsEvery(0)()
	const canal = "@alertas_exemplo"
	r := novoRoboNoCanal(t, canal)
	n := navegador{t, r.h}
	diz := func(texto string) []tgChamada { t.Helper(); return r.diz(t, texto) }

	if s := tgTexto(diz("/fichas")); !strings.Contains(s, "Nenhum computador em provisionamento") {
		t.Errorf("sem fichas: %s", s)
	}
	velha := n.registraComo(r.st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventarioCom(velha, "Windows 10 Pro", "PC-041200", "ABC1200", "Leitor de PDF")
	p := n.fichaPronta(url.Values{"maquina": {velha.id}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}, "setor": {"PROTOCOLO"}, "pessoa": {"Rui <Lima>"}, "motivo": {"disco trocado"}})
	antes := len(r.todas())
	diz("/ajuda")
	novas, _ := doCanal(r.todas()[antes:], canal)
	if len(novas) != 1 {
		t.Fatalf("ao canal: %d mensagens", len(novas))
	}
	s, _ := novas[0].P["text"].(string)
	n.tem("no canal", s, "PC-041200", "Falta autorizar", "tombo 41200 · série ABC1200", "PROTOCOLO", "Rui <Lima>", "disco trocado", "Abrir no painel")
	if tgBotao(novas, "Ver a ficha") != "p:1" {
		t.Errorf("botão do canal: %q", tgBotao(novas, "Ver a ficha"))
	}
	// Sem nada de novo, nada vai ao canal.
	antes = len(r.todas())
	diz("/ajuda")
	if a, b := doCanal(r.todas()[antes:], canal); len(a)+len(b) != 0 {
		t.Errorf("repetiu: %v %v", a, b)
	}

	// O botão do canal abre a ficha na conversa privada, com os avisos e o botão de autorizar.
	cs := r.toca(t, "p:1")
	n.tem("a ficha no robô", tgTexto(cs), "Antes de autorizar", "Ninguém leu o que só existe neste computador")
	antes = len(r.todas())
	s = tgTexto(r.confirma(t, tgBotao(cs, "Autorizar a formatação")))
	n.tem("autorizar", s, "Formatação autorizada por thyago até")
	diz("/ajuda")
	if a, b := doCanal(r.todas()[antes:], canal); len(a) != 0 || !strings.Contains(tgTexto(b), "Pode formatar") {
		t.Errorf("a mensagem do canal não mudou no lugar: novas %d, mudadas %s", len(a), tgTexto(b))
	}
	if l, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.autorizar"}); len(l) != 1 || !strings.Contains(l[0].Detail, "Telegram") {
		t.Errorf("auditoria: %+v", l)
	}
	n.tem("/maquina", tgTexto(diz("/maquina PC-041200")), "Ficha nº 1", "Pode formatar")

	// Desfazer pede o porquê e o código.
	cs = diz("/fichas 041200")
	r.toca(t, tgBotao(cs, "Desfazer a autorização"))
	diz("a pessoa ainda precisa dele")
	d := r.delta
	r.delta++
	n.tem("desfazer", tgTexto(diz(codigoAgora(r.segredo, d))), "Autorização desfeita por thyago")
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"1"}, "ciente": {"sim"}})

	// A volta manda outra mensagem, e a antiga aponta para ela.
	diz("/ajuda")
	antes = len(r.todas())
	nova := n.registraComo(r.st, "a1b2c3d4-0000-4000-8000-000000000003", uuidA, "ABC1200", "WIN-7H2K9QX1P3L")
	n.inventarioCom(nova, "Windows 11 Pro", "WIN-7H2K9QX1P3L", "ABC1200")
	diz("/ajuda")
	novas, mudadas := doCanal(r.todas()[antes:], canal)
	if len(novas) != 1 || !strings.Contains(tgTexto(novas), "falta conferir e entregar") || tgBotao(novas, "Conferir e entregar") != "p:1" || !strings.Contains(tgTexto(mudadas), "Continua numa mensagem mais nova") {
		t.Fatalf("a volta no canal: novas %s | mudadas %s", tgTexto(novas), tgTexto(mudadas))
	}

	// A entrega pelo robô: a conferência, quem recebeu e o código.
	antigo := protocol.Diagnosis{CollectedAt: time.Now().UTC(), Shares: []protocol.DiagShare{{Drive: "M:", Path: `\\arquivos.exemplo.local\protocolo`}}, Printing: &protocol.DiagPrinting{}}
	for i := range 9 {
		antigo.Printing.Printers = append(antigo.Printing.Printers, protocol.DiagPrinter{Name: fmt.Sprintf("Sala <%d>", i)})
	}
	if err := r.st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: 1, MachineID: velha.id, ReceivedAt: time.Now(), Data: antigo}); err != nil {
		t.Fatal(err)
	}
	cs = diz("/fichas PC-041200")
	n.tem("conferência", tgTexto(cs), "Conferência", "está como WIN-7H2K9QX1P3L", "Para refazer com a pessoa", "Impressora Sala <0>", "… e mais 2, no painel")
	b := tgBotao(cs, "Registrar a entrega")
	r.toca(t, b)
	diz("Rui Lima")
	d = r.delta
	r.delta++
	n.tem("entrega", tgTexto(diz(codigoAgora(r.segredo, d))), "Entrega registrada por thyago")
	if l, _ := r.st.ProvisionOrders(ctx, store.ProvisionFilter{ID: 1}); l[0].State != provision.Delivered || l[0].Delivery.To != "Rui Lima" || l[0].Delivery.PendingItems() == 0 || l[0].Unit != "PROTOCOLO" {
		t.Errorf("entregue: %+v", l[0])
	}
	antes = len(r.todas())
	diz("/ajuda")
	todas := r.todas()
	if _, b := doCanal(todas[max(0, antes-6):], canal); !strings.Contains(tgTexto(b), "Entregue") {
		t.Errorf("a entrega não foi ao canal: %s", tgTexto(b))
	}
	n.tem("já entregue", tgTexto(diz("/fichas 41200")), "Entregue")
	n.tem("nenhuma", tgTexto(diz("/fichas 99999")), "Nenhuma ficha com")
	if s := tgTexto(r.toca(t, "p:999")); !strings.Contains(s, "não existe mais") {
		t.Errorf("ficha que não existe: %s", s)
	}
	r.toca(t, "p:x")
}

// O computador com caso de roubo aberto não ganha o botão; e o atendimento, sem o parâmetro, não autoriza.
func TestTelegramProvisionamentoLimites(t *testing.T) {
	r := novoRobo(t, api.WithSettings(parametrosFixos{api.TelegramSupportKey: "1"}))
	n := navegador{t, r.h}
	parqueDeProvisionamento(t, r.st)
	n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	n.fichaPronta(url.Values{"maquina": {"PC-041201"}, "tombo": {"41201"}, "serie": {"ABC1201"}, "nome": {"PC-041201"}})
	if s := tgTexto(r.diz(t, "/fichas")); !strings.Contains(s, "2 fichas") {
		t.Errorf("lista: %s", s)
	}
	if _, ok, err := r.st.OpenMissingCase(context.Background(), store.MissingCase{MachineID: "PC-041200", Kind: store.MissingStolen, OpenedBy: "ana"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	cs := r.diz(t, "/fichas 41200")
	if tgBotao(cs, "Autorizar") != "" || !strings.Contains(tgTexto(cs), "encerre o caso antes") {
		t.Errorf("roubado: %s", tgTexto(cs))
	}
	cs = r.diz(t, "/fichas 41201")
	b := tgBotao(cs, "Autorizar")
	if b == "" {
		t.Fatal("sem o botão")
	}
	// A conta vira atendimento: vê a ficha sem o botão, e o botão que ficou na conversa recusa na hora de fazer.
	if err := r.st.SetTelegramRole(context.Background(), panel.SourceAD, "thyago", panel.RoleSupport); err != nil {
		t.Fatal(err)
	}
	cs = r.diz(t, "/fichas 41201")
	if tgBotao(cs, "Autorizar") != "" || !strings.Contains(tgTexto(cs), "Quem autoriza é o administrador") {
		t.Errorf("atendimento: %s", tgTexto(cs))
	}
	if s := tgTexto(r.confirma(t, b)); !strings.Contains(s, "quem autoriza a formatação é o administrador") {
		t.Errorf("atendimento autorizou: %s", s)
	}
	if l, _ := r.st.ProvisionOrders(context.Background(), store.ProvisionFilter{Tombo: "41201"}); l[0].State != provision.Prepared {
		t.Errorf("mudou: %+v", l[0])
	}
}

// O /maquina do computador antigo diz que ele vai ser trocado, e depois por qual foi.
func TestTelegramDizATroca(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	r := novoRoboNoCanal(t, "@alertas_exemplo")
	n := navegador{t, r.h}
	velho := n.registraComo(r.st, "a1b2c3d4-0000-4000-8000-000000000001", uuidA, "ABC1200", "PC-041200")
	n.inventarioCom(velho, "Windows 10 Pro", "PC-041200", "ABC1200")
	p := n.fichaPronta(url.Values{"tombo": {"50300"}, "serie": {"SN50300"}, "nome": {"PC-050300"}, "substitui": {"PC-041200"}, "pessoa": {"Rui Lima"}})
	n.tem("antes", tgTexto(r.diz(t, "/maquina PC-041200")), "Vai ser trocado pelo PC-050300 (ficha nº 1)")
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"50300"}, "prazo": {"3"}, "ciente": {"sim"}})
	novo := n.registraComo(r.st, "a1b2c3d4-0000-4000-8000-000000000002", uuidB, "SN50300", "PC-050300")
	n.inventarioCom(novo, "Windows 11 Pro", "PC-050300", "SN50300")
	if _, loc, _ := n.manda(sessaoAdmin, p+"/entregar", url.Values{"recebeu": {"Rui Lima"}, "ciente": {"sim"}, "antigo": {"depois"}}); !strings.HasSuffix(loc, "feito=entregue") {
		t.Fatal(loc)
	}
	n.tem("depois", tgTexto(r.diz(t, "/maquina PC-041200")), "Trocado pelo PC-050300 em ")
}
