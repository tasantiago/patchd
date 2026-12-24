package solve

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/netshare"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/smartcard"
	"github.com/tasantiago/patchd/internal/uptime"
)

var agora = time.Date(2026, 12, 23, 9, 41, 0, 0, time.FixedZone("local", -4*3600))

func rede(f func(*protocol.MyNetwork)) *protocol.MyNetwork {
	zero := int64(0)
	n := &protocol.MyNetwork{Network: &protocol.DiagNetwork{Gateway: "192.0.2.1", DNS: []protocol.DiagDNS{{Addr: "192.0.2.10", OK: true}, {Addr: "192.0.2.11", OK: true}}},
		Server: &protocol.DiagServer{OK: true, SkewSeconds: &zero}}
	if f != nil {
		f(n)
	}
	return n
}

func atrasado(s int64) func(*protocol.MyNetwork) {
	return func(n *protocol.MyNetwork) { n.Server.SkewSeconds = &s }
}

// caiu: uma queda de 40 segundos há tantas horas, cada uma.
func caiu(horas ...int) *protocol.DiagDrops {
	d := &protocol.DiagDrops{Count: len(horas)}
	for _, h := range horas {
		d.List = append(d.List, protocol.DiagDrop{At: agora.Add(-time.Duration(h) * time.Hour), Seconds: 40, Name: "Rede"})
	}
	return d
}

func semServidor(n *protocol.MyNetwork) { n.Server = &protocol.DiagServer{Error: "sem resposta"} }

// acha: o que o próprio sistema diz da saída para a internet.
func acha(internet string, outros ...func(*protocol.MyNetwork)) *protocol.MyNetwork {
	return rede(func(n *protocol.MyNetwork) {
		n.Network.Internet = internet
		for _, f := range outros {
			f(n)
		}
	})
}

func semNomes(n *protocol.MyNetwork) { n.Network.DNS[0].OK, n.Network.DNS[1].OK = false, false }

func peloRele(n *protocol.MyNetwork) { n.Server.Relay = true }

type caso struct {
	nome    string
	e       Evidence
	estado  string
	cabeca  string   // um pedaço do que a tela diz no alto
	tem     []string // pedaços que têm de aparecer
	naoTem  []string
	correca string // a correção oferecida
	aba     string
}

func confere(t *testing.T, problema string, casos []caso) {
	t.Helper()
	for _, c := range casos {
		c.e.Now, c.e.Loc = agora, agora.Location()
		if c.e.OS == "" {
			c.e.OS = "windows"
		}
		r := Judge(problema, c.e)
		tudo := r.Head + "\n" + strings.Join(r.Try, "\n")
		fix, aba := "", ""
		for i, x := range r.Checks {
			tudo += "\n" + x.State + ": " + x.Title + " | " + x.Do
			if fix == "" {
				fix = x.Fix
			}
			if aba == "" {
				aba = x.Tab
			}
			if i > 0 && rank(r.Checks[i-1].State) > rank(x.State) {
				t.Errorf("%s: fora de ordem", c.nome)
			}
			if x.Title == "" || strings.Contains(x.Title+x.Do, "%!") || strings.Contains(x.Title+x.Do, "  ") || strings.HasSuffix(x.Do, " ") {
				t.Errorf("%s: texto malformado: %q %q", c.nome, x.Title, x.Do)
			}
		}
		if s := r.Text(agora.Location()); !strings.Contains(s, ":\n- ") {
			t.Errorf("%s: o chamado não diz o que foi conferido:\n%s", c.nome, s)
		}
		if r.Head == "" || r.State != c.estado || !strings.Contains(r.Head, c.cabeca) || fix != c.correca || aba != c.aba {
			t.Errorf("%s: %s %q (correção %q, aba %q)\n%s", c.nome, r.State, r.Head, fix, aba, tudo)
		}
		if r.State == Bad && len(r.Try) != 0 || r.State != Bad && len(r.Try) == 0 && c.nome != "saiu da lista" {
			t.Errorf("%s: %d dicas com %s", c.nome, len(r.Try), r.State)
		}
		for _, s := range c.tem {
			if !strings.Contains(tudo, s) {
				t.Errorf("%s: falta %q em\n%s", c.nome, s, tudo)
			}
		}
		for _, s := range c.naoTem {
			if strings.Contains(tudo, s) {
				t.Errorf("%s: sobra %q em\n%s", c.nome, s, tudo)
			}
		}
	}
}

func TestInternet(t *testing.T) {
	confere(t, Internet, []caso{
		{nome: "tudo certo", e: Evidence{Net: rede(nil)}, estado: OK, cabeca: "está funcionando", tem: []string{"ok: Este computador está na rede", "um site só"}},
		{nome: "sem leitura", e: Evidence{}, estado: Unknown, cabeca: "Não deu para ler a rede"},
		{nome: "cabo solto", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Gateway = ""; semServidor(n) })}, estado: Bad, cabeca: "sem rede", tem: []string{"modo avião"}, naoTem: []string{"está na rede", "VPN"}},
		{nome: "o andar caiu", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { semServidor(n); n.Network.DNS[0].OK, n.Network.DNS[1].OK = false, false })}, estado: Bad, cabeca: "não chega a lugar nenhum", tem: []string{"é o andar"}},
		{nome: "wi-fi fraco", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.WiFi = &protocol.DiagWiFi{Signal: 28} })}, estado: Warn, cabeca: "28%", tem: []string{"use o cabo"}},
		{nome: "um dns mudo", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.DNS[1].OK = false })}, estado: Warn, cabeca: "acham os endereços"},
		{nome: "fora da instituição", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Server.Relay = true })}, estado: OK, cabeca: "está funcionando", tem: []string{"fora da rede da instituição"}},
		{nome: "servidor mudo", e: Evidence{Net: rede(semServidor)}, estado: Warn, cabeca: "servidor da TI não responde", tem: []string{"ligue a VPN"}},
		{nome: "relógio", e: Evidence{Net: rede(atrasado(-400))}, estado: Bad, cabeca: "atrasado 6 minutos", correca: jobs.QuickFixClock},
		{nome: "adiantado um dia", e: Evidence{Net: rede(atrasado(3 * 86400))}, estado: Bad, cabeca: "adiantado 3 dias", correca: jobs.QuickFixClock},
		{nome: "caiu hoje", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Drops = caiu(1, 2, 30, 50, 51) })}, estado: Warn, cabeca: "A rede caiu e voltou 5 vezes em 7 dias, 2 delas hoje", tem: []string{"A última foi hoje às 08:41, e ela voltou em 40 segundos.", "o cabo está bem encaixado", "leva a hora de cada queda"}, naoTem: []string{"Anote a hora"}},
		{nome: "caiu hoje, no Wi-Fi", e: Evidence{Net: rede(func(n *protocol.MyNetwork) {
			n.Network.Drops, n.Network.WiFi = caiu(1, 2, 3), &protocol.DiagWiFi{Signal: 80}
		})}, estado: Warn, cabeca: "A rede caiu e voltou 3 vezes hoje", tem: []string{"ponto de acesso"}, naoTem: []string{"cabo está bem encaixado"}},
		{nome: "caiu uma vez, ontem", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Drops = caiu(24) })}, estado: Warn, cabeca: "A rede caiu e voltou uma vez em 7 dias", tem: []string{"A última foi ontem às 09:41"}},
		{nome: "caiu, e uma foi hoje", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Drops = caiu(1, 48) })}, estado: Warn, cabeca: "2 vezes em 7 dias, uma delas hoje"},
		{nome: "não caiu", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Drops = caiu() })}, estado: OK, cabeca: "está funcionando", tem: []string{"ok: A rede não caiu neste computador em 7 dias", "Anote a hora"}},
		{nome: "o cabo ruim", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.LinkMbps = 10 })}, estado: Warn, cabeca: "O cabo de rede está muito lento (10 Mbps)"},
		{nome: "o cabo a 100", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.LinkMbps = 100 })}, estado: OK, cabeca: "está funcionando", naoTem: []string{"Mbps"}},
		{nome: "ipv6 só", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Gateway = "" })}, estado: OK, cabeca: "está funcionando"},
		{nome: "no hotel", e: Evidence{Net: acha(protocol.DiagInternetPortal, semServidor)}, estado: Bad, cabeca: "Esta rede pede uma confirmação", tem: []string{"Abra o navegador", "aparece a página da rede"}, naoTem: []string{"VPN", "roteador"}},
		{nome: "dentro, com o firewall à espera", e: Evidence{Net: acha(protocol.DiagInternetPortal)}, estado: Bad, cabeca: "Esta rede pede uma confirmação"},
		{nome: "a operadora caiu", e: Evidence{Net: acha(protocol.DiagInternetNone, semServidor)}, estado: Bad, cabeca: "ligado à rede, mas ela está sem internet", tem: []string{"tire o roteador da tomada", "é o andar"}, naoTem: []string{"VPN"}},
		{nome: "a operadora caiu, e os nomes também", e: Evidence{Net: acha(protocol.DiagInternetNone, semServidor, semNomes)}, estado: Bad, cabeca: "ligado à rede, mas ela está sem internet", naoTem: []string{"não chega a lugar nenhum", "está na rede"}},
		{nome: "dentro, só a internet parou", e: Evidence{Net: acha(protocol.DiagInternetNone)}, estado: OK, cabeca: "está funcionando", tem: []string{"nao-sei: O próprio sistema não acha a saída", "ela parou para todo mundo"}},
		{nome: "o sistema se engana: o relé fica na internet", e: Evidence{Net: acha(protocol.DiagInternetPortal, peloRele)}, estado: OK, cabeca: "está funcionando", naoTem: []string{"confirmação"}},
		{nome: "idem, sem internet", e: Evidence{Net: acha(protocol.DiagInternetNone, peloRele)}, estado: OK, cabeca: "está funcionando", naoTem: []string{"não acha a saída"}},
		{nome: "o sistema acha a internet, e a TI não responde", e: Evidence{Net: acha(protocol.DiagInternetOK, semServidor)}, estado: Warn, cabeca: "servidor da TI não responde", tem: []string{"ligue a VPN"}},
	})
}

// O chamado leva a hora de cada queda: é com ela que a TI procura no switch e no ponto de acesso.
func TestQuedasNoChamado(t *testing.T) {
	r := Judge(Internet, Evidence{Now: agora, Loc: agora.Location(), Net: rede(func(n *protocol.MyNetwork) { n.Network.Drops = caiu(1, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40) })})
	s := r.Text(agora.Location())
	if !strings.Contains(s, "- [atenção] A rede caiu e voltou 12 vezes em 7 dias, uma delas hoje (08:41 (40 segundos); 22/12 03:41 (40 segundos); ") || strings.Count(s, "40 segundos") != maxDropTimes {
		t.Error(s)
	}
}

func TestSite(t *testing.T) {
	desde := agora.Add(-29 * time.Minute)
	ontem := agora.Add(-20 * time.Hour)
	volta := agora.Add(6 * time.Hour)
	digitado := func(r uptime.Result) *SiteProbe {
		return &SiteProbe{Address: "https://intranet.exemplo.local/pagina/", Result: r}
	}
	daLista := func(state string, r uptime.Result) *SiteProbe {
		return &SiteProbe{Name: "Processo", Address: "https://processo.exemplo.local/", State: state, Result: r}
	}
	parou := func(step string, code int) uptime.Result { return uptime.Result{Step: step, Code: code} }
	abriu := uptime.Result{Up: true, Code: 200, Took: 300 * time.Millisecond}
	confere(t, Site, []caso{
		{nome: "abre", e: Evidence{Net: rede(nil), Site: digitado(abriu)}, estado: OK, cabeca: "deve estar no navegador", tem: []string{"Ctrl+F5", "janela anônima", "ok: intranet.exemplo.local abre"}},
		{nome: "abre no mac", e: Evidence{OS: "darwin", Net: rede(nil), Site: digitado(abriu)}, estado: OK, cabeca: "navegador", tem: []string{"⌘+Shift+R"}, naoTem: []string{"Ctrl"}},
		{nome: "fora do ar para todos", e: Evidence{Net: rede(nil), Site: &SiteProbe{Name: "Processo", Address: "https://processo.exemplo.local/", State: protocol.SystemDown, Since: &desde, Hint: "Prazos: use o formulário.", Result: parou(uptime.StepConnect, 0)}},
			estado: Bad, cabeca: "Processo está fora do ar desde 09:12, para todo mundo", tem: []string{"não precisa ligar", "Prazos: use o formulário."}},
		{nome: "fora desde ontem", e: Evidence{Net: rede(nil), Site: &SiteProbe{Name: "Processo", State: protocol.SystemDown, Since: &ontem}}, estado: Bad, cabeca: "desde 22/12 13:41"},
		{nome: "fora, mas abriu", e: Evidence{Net: rede(nil), Site: &SiteProbe{Name: "Processo", State: protocol.SystemDown, Since: &desde, Result: abriu}}, estado: Warn, cabeca: "está instável"},
		{nome: "em manutenção", e: Evidence{Net: rede(nil), Site: &SiteProbe{Name: "Processo", State: protocol.SystemDown, Since: &desde, Until: &volta, Hint: "Prazos suspensos."}}, estado: Bad, cabeca: "Processo está em manutenção programada até 15:41",
			tem: []string{"Foi a equipe de TI que marcou: não é este computador, e não precisa ligar. Prazos suspensos."}, naoTem: []string{"fora do ar"}},
		{nome: "começou agora: a TI ainda o vê no ar", e: Evidence{Net: rede(nil), Site: &SiteProbe{Name: "Processo", State: protocol.SystemUp, Until: &volta, Result: parou(uptime.StepConnect, 0)}}, estado: Bad, cabeca: "em manutenção programada até 15:41", naoTem: []string{"este computador:"}},
		{nome: "em manutenção, e abre", e: Evidence{Net: rede(nil), Site: &SiteProbe{Name: "Processo", State: protocol.SystemUp, Until: &volta, Result: abriu}}, estado: Warn, cabeca: "Processo abre, mas está em manutenção programada até 15:41", tem: []string{"pode parar no meio"}},
		{nome: "só daqui", e: Evidence{Net: rede(nil), Site: daLista(protocol.SystemUp, parou(uptime.StepConnect, 0))}, estado: Bad, cabeca: "está no ar para a TI, mas não responde a este computador", correca: jobs.QuickFixDNS, naoTem: []string{"VPN"}},
		{nome: "só daqui, em casa", e: Evidence{Net: rede(semServidor), Site: daLista(protocol.SystemUp, parou(uptime.StepConnect, 0))}, estado: Bad, cabeca: "não responde a este computador", correca: jobs.QuickFixDNS, tem: []string{"ligue a VPN"}},
		{nome: "nome da lista não achado", e: Evidence{Net: rede(nil), Site: daLista(protocol.SystemUp, parou(uptime.StepName, 0))}, estado: Bad, cabeca: "não acha o endereço de Processo", correca: jobs.QuickFixDNS},
		{nome: "digitou errado", e: Evidence{Net: rede(nil), Site: digitado(parou(uptime.StepName, 0))}, estado: Bad, cabeca: "escrito errado", correca: jobs.QuickFixDNS, tem: []string{"letra por letra"}},
		{nome: "o firewall daqui barrou", e: Evidence{Net: rede(nil), Site: daLista(protocol.SystemUp, parou(uptime.StepBlocked, 0))}, estado: Bad, cabeca: "Este computador não deixou a conexão com", tem: []string{"firewall ou o antivírus"}, naoTem: []string{"mais tarde"}},
		{nome: "barrou, mas o navegador vai pelo proxy", e: Evidence{Net: rede(nil), Site: &SiteProbe{Address: "https://www.exemplo.org/", Hidden: true, Result: parou(uptime.StepBlocked, 0)}}, estado: Unknown, cabeca: "Não dá para conferir www.exemplo.org daqui"},
		{nome: "site mudo", e: Evidence{Net: rede(nil), Site: digitado(parou(uptime.StepConnect, 0))}, estado: Bad, cabeca: "intranet.exemplo.local não respondeu"},
		{nome: "sem rede não julga o site", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Gateway = ""; semServidor(n) }), Site: digitado(parou(uptime.StepName, 0))}, estado: Bad, cabeca: "sem rede", naoTem: []string{"intranet"}},
		{nome: "erro do site", e: Evidence{Net: rede(nil), Site: digitado(parou(uptime.StepAnswer, 503))}, estado: Bad, cabeca: "erro (503): o problema é nele", tem: []string{"Só quem cuida do site"}},
		{nome: "erro do sistema", e: Evidence{Net: rede(nil), Site: daLista(protocol.SystemUp, parou(uptime.StepAnswer, 500))}, estado: Bad, cabeca: "Processo respondeu com erro (500)", tem: []string{"Avise a equipe de TI"}},
		{nome: "desligou", e: Evidence{Net: rede(nil), Site: digitado(parou(uptime.StepAnswer, 0))}, estado: Bad, cabeca: "desligou sem responder"},
		{nome: "certificado do site", e: Evidence{Net: rede(nil), Site: digitado(uptime.Result{Step: uptime.StepSecure, CertBad: uptime.CertExpired})}, estado: Bad, cabeca: "certificado de segurança de intranet.exemplo.local venceu"},
		{nome: "certificado e relógio", e: Evidence{Net: rede(atrasado(86400 * 400)), Site: digitado(uptime.Result{Step: uptime.StepSecure, CertBad: uptime.CertExpired})}, estado: Bad, cabeca: "adiantado 400 dias", correca: jobs.QuickFixClock, naoTem: []string{"venceu"}},
		{nome: "outro nome", e: Evidence{Net: rede(nil), Site: digitado(uptime.Result{Step: uptime.StepSecure, CertBad: uptime.CertName})}, estado: Bad, cabeca: "é de outro endereço", tem: []string{"não prossiga"}},
		{nome: "tls", e: Evidence{Net: rede(nil), Site: digitado(parou(uptime.StepSecure, 0))}, estado: Bad, cabeca: "conexão segura"},
		{nome: "proxy caiu", e: Evidence{Net: rede(nil), Site: digitado(parou(uptime.StepProxy, 0))}, estado: Bad, cabeca: "saída para a internet não respondeu"},
		{nome: "proxy pede a conta", e: Evidence{Net: rede(nil), Site: digitado(parou(uptime.StepProxy, 407))}, estado: Unknown, cabeca: "Não dá para conferir intranet.exemplo.local daqui", tem: []string{"Ctrl+F5", "ok: Este computador está na rede"}},
		{nome: "proxy por script", e: Evidence{Net: rede(nil), Site: &SiteProbe{Address: "https://www.exemplo.org/", Hidden: true, Result: parou(uptime.StepConnect, 0)}}, estado: Unknown, cabeca: "Não dá para conferir www.exemplo.org daqui", tem: []string{"só o navegador"}},
		{nome: "nome que só o proxy acha", e: Evidence{Net: rede(nil), Site: &SiteProbe{Address: "https://www.exemplo.org/", Hidden: true, Result: parou(uptime.StepName, 0)}}, estado: Unknown, cabeca: "Não dá para conferir", naoTem: []string{"não existe"}},
		{nome: "saiu da lista", e: Evidence{Net: rede(nil), Site: &SiteProbe{Name: "Processo"}}, estado: Unknown, cabeca: "Não dá para conferir Processo daqui", naoTem: []string{"abre deste"}},
		{nome: "404", e: Evidence{Net: rede(nil), Site: digitado(uptime.Result{Up: true, Code: 404})}, estado: Warn, cabeca: "página não existe mais"},
		{nome: "autoridade desconhecida", e: Evidence{Net: rede(nil), Site: digitado(uptime.Result{Up: true, Code: 200, UnknownCA: true})}, estado: Warn, cabeca: "não é seguro"},
		{nome: "lento", e: Evidence{Net: rede(nil), Site: digitado(uptime.Result{Up: true, Code: 200, Took: 6200 * time.Millisecond})}, estado: Warn, cabeca: "demorou 6 segundos"},
		{nome: "pede certificado", e: Evidence{Net: rede(nil), Site: digitado(uptime.Result{Up: true, AsksCert: true})}, estado: OK, cabeca: "abre deste computador", tem: []string{"Ligue o token antes"}},
		{nome: "no hotel: o certificado é o da rede, e não o do site", e: Evidence{Net: acha(protocol.DiagInternetPortal, semServidor), Site: digitado(uptime.Result{Step: uptime.StepSecure, CertBad: uptime.CertName})}, estado: Bad, cabeca: "Esta rede pede uma confirmação", naoTem: []string{"certificado", "VPN"}},
		{nome: "sem internet: o endereço não está errado", e: Evidence{Net: acha(protocol.DiagInternetNone, semServidor), Site: digitado(parou(uptime.StepName, 0))}, estado: Bad, cabeca: "ela está sem internet", naoTem: []string{"escrito errado"}},
		{nome: "o site abre: o sistema se enganou", e: Evidence{Net: acha(protocol.DiagInternetPortal), Site: digitado(abriu)}, estado: OK, cabeca: "deve estar no navegador", naoTem: []string{"confirmação"}},
		{nome: "o sistema da casa não depende da internet", e: Evidence{Net: acha(protocol.DiagInternetPortal), Site: daLista(protocol.SystemUp, parou(uptime.StepConnect, 0))}, estado: Bad, cabeca: "está no ar para a TI", correca: jobs.QuickFixDNS, naoTem: []string{"confirmação"}},
	})
	r := Judge(Site, Evidence{Now: agora, Loc: agora.Location(), Net: rede(nil), Site: digitado(abriu)})
	if s := r.Text(agora.Location()); s != "Um site ou sistema não abre: intranet.exemplo.local/pagina\nConferido no computador em 23/12/2026 09:41:\n- [ok] Este computador está na rede\n- [ok] intranet.exemplo.local abre deste computador\n" {
		t.Errorf("texto do chamado:\n%s", s)
	}
}

func TestImpressora(t *testing.T) {
	sim, nao := true, false
	p := func(x protocol.DiagPrinting) *protocol.DiagPrinting { return &x }
	uma := func(problema string) []protocol.DiagPrinter {
		return []protocol.DiagPrinter{{Name: `\\imp01\corredor`, Default: true, Problem: problema}, {Name: `\\imp01\sala2`}}
	}
	const padrao = `\\imp01\corredor`
	confere(t, Printer, []caso{
		{nome: "em ordem", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma("")}), Default: padrao, Offered: true}, estado: OK, cabeca: "está em ordem", tem: []string{"aba Impressoras", "não avisa de nenhum problema"}},
		{nome: "sem leitura", e: Evidence{}, estado: Unknown, cabeca: "Não deu para ler as impressoras", tem: []string{"luz vermelha"}},
		{nome: "parada", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &nao})}, estado: Bad, cabeca: "está parada", correca: jobs.QuickFixPrint},
		{nome: "nenhuma, com a aba", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim}), Offered: true}, estado: Bad, cabeca: "Nenhuma impressora", aba: TabPrinters},
		{nome: "nenhuma, sem a aba", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim})}, estado: Bad, cabeca: "Nenhuma impressora", tem: []string{"onde você trabalha"}},
		{nome: "sem papel", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma("sem papel")}), Default: padrao}, estado: Bad, cabeca: "avisa: sem papel", tem: []string{"Ponha papel"}},
		{nome: "pouco toner", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma("pouco toner")}), Default: padrao}, estado: Warn, cabeca: "pouco toner"},
		{nome: "offline", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma("fora do ar (offline)")}), Default: padrao}, estado: Bad, cabeca: "fora do ar", tem: []string{"espere 10 segundos"}},
		{nome: "servidor de impressão", e: Evidence{Net: rede(nil), Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma("fora do ar (offline)")}), Default: padrao, Server: "imp01"}, estado: Bad, cabeca: "servidor das impressoras (imp01) não respondeu"},
		{nome: "fila presa", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma(""), Jobs: 3, OldestMinutes: 45}), Default: padrao}, estado: Bad, cabeca: "3 documentos na fila, e o mais antigo espera há 45 minutos", correca: jobs.QuickFixPrint},
		{nome: "fila andando", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma(""), Jobs: 1, OldestMinutes: 1}), Default: padrao}, estado: Warn, cabeca: "1 documento na fila"},
		{nome: "padrão em pdf", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: []protocol.DiagPrinter{{Name: "HP"}}}), Default: "Microsoft Print to PDF", Offered: true}, estado: Warn, cabeca: "não usa papel", aba: TabPrinters},
		{nome: "sem nome da padrão", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: uma("papel atolado")})}, estado: Bad, cabeca: "papel atolado", tem: []string{"puxe o papel devagar"}},
		{nome: "nenhuma é a padrão, com a aba", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: []protocol.DiagPrinter{{Name: "HP"}}}), Offered: true}, estado: Warn, cabeca: "Nenhuma das suas impressoras é a padrão", aba: TabPrinters, tem: []string{"escolha uma na lista"}},
		{nome: "nenhuma é a padrão, sem a aba", e: Evidence{Printing: p(protocol.DiagPrinting{Running: &sim, Printers: []protocol.DiagPrinter{{Name: "HP"}}})}, estado: Warn, cabeca: "Nenhuma das suas impressoras é a padrão", tem: []string{"escolha uma na lista"}},
	})
}

func TestPastaDeRede(t *testing.T) {
	s := func(letra, caminho, problema string) netshare.Own {
		return netshare.Own{DiagShare: protocol.DiagShare{Drive: letra, Path: caminho, Problem: problema}}
	}
	desligada := s("M:", `\\arq01\dados`, "")
	desligada.Off = true
	confere(t, Folder, []caso{
		{nome: "abrem", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, "")}}, estado: OK, cabeca: "abrem", tem: []string{`ok: M: (\\arq01\dados) abre`}},
		{nome: "nenhuma", e: Evidence{Net: rede(nil)}, estado: Warn, cabeca: "Nenhuma pasta"},
		{nome: "sem leitura", e: Evidence{Net: rede(nil), SharesErr: errors.New("x")}, estado: Unknown, cabeca: "Não deu para ler as pastas", naoTem: []string{"abrem"}},
		{nome: "no linux", e: Evidence{OS: "linux", Net: rede(nil)}, estado: Warn, cabeca: "Nenhuma pasta", tem: []string{"gerenciador de arquivos"}, naoTem: []string{"M:", "Este Computador"}},
		{nome: "servidor caído", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareNoServer), s("P:", `\\arq01\publico`, protocol.ShareNoServer), s("S:", `\\arq02\setor`, "")}},
			estado: Bad, cabeca: `O servidor arq01 não respondeu: M: (\\arq01\dados) e P: (\\arq01\publico) não abrem`, naoTem: []string{"VPN"}},
		{nome: "em casa", e: Evidence{Net: rede(semServidor), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareNoName)}}, estado: Bad, cabeca: "não abre", tem: []string{"ligue a VPN"}},
		{nome: "senha trocada", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.SharePassword)}}, estado: Bad, cabeca: "recusou a sua senha", tem: []string{"saia da sessão"}},
		{nome: "senha vencida", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareExpired)}}, estado: Bad, cabeca: "senha venceu"},
		{nome: "bloqueada", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareLocked)}}, estado: Bad, cabeca: "bloqueada"},
		{nome: "sem permissão", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareDenied)}}, estado: Bad, cabeca: "não aceita a sua conta", tem: []string{"responsável pela pasta"}},
		{nome: "sumiu", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareGone)}}, estado: Bad, cabeca: "não existe mais"},
		{nome: "outra conta", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareConflict)}}, estado: Bad, cabeca: "outra conta"},
		{nome: "domínio", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareNoDomain)}}, estado: Bad, cabeca: "confirmou a sua conta"},
		{nome: "lenta", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("", `\\arq01\dados`, protocol.ShareSlow)}}, estado: Bad, cabeca: `\\arq01\dados demorou demais`},
		{nome: "outro erro", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareOther)}}, estado: Bad, cabeca: "não abre"},
		{nome: "relógio", e: Evidence{Net: rede(nil), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareClock)}}, estado: Bad, cabeca: "relógio", correca: jobs.QuickFixClock},
		{nome: "desligada", e: Evidence{Net: rede(nil), Shares: []netshare.Own{desligada}}, estado: Warn, cabeca: "está desligada, mas a pasta responde"},
		{nome: "sem rede", e: Evidence{Net: rede(func(n *protocol.MyNetwork) { n.Network.Gateway = ""; semServidor(n) }), Shares: []netshare.Own{s("M:", `\\arq01\dados`, protocol.ShareNoServer)}}, estado: Bad, cabeca: "sem rede", naoTem: []string{"arq01"}},
	})
	r := Judge(Folder, Evidence{Now: agora, Net: rede(nil), Shares: []netshare.Own{desligada}})
	if r.Checks[0].Drive != "M:" {
		t.Errorf("religar: %+v", r.Checks[0])
	}
	if g := shareServer("arq01.exemplo.local:/dados"); g != "arq01.exemplo.local" {
		t.Errorf("servidor do NFS: %q", g)
	}
}

func TestSenha(t *testing.T) {
	ok := []protocol.MyItem{{ID: "senha", Level: protocol.MyFine, Title: "Sua senha vale até 31/01/2027"}, {ID: "disco", Level: protocol.MyAct, Title: "disco"}}
	confere(t, Password, []caso{
		{nome: "valendo", e: Evidence{Net: rede(nil), Mine: ok}, estado: OK, cabeca: "não está bloqueada", tem: []string{"Caps Lock", "no celular"}, naoTem: []string{"disco"}},
		{nome: "bloqueada", e: Evidence{Net: rede(nil), Mine: []protocol.MyItem{{ID: "conta", Level: protocol.MyAct, Title: "Sua conta está bloqueada", Do: "Peça o desbloqueio."}}}, estado: Bad, cabeca: "bloqueada"},
		{nome: "sem o domínio", e: Evidence{Net: rede(semServidor)}, estado: Unknown, cabeca: "Não deu para conferir a sua conta", tem: []string{"VPN"}, naoTem: []string{"não está bloqueada"}},
		{nome: "em casa", e: Evidence{Net: rede(semServidor), Mine: ok}, estado: Warn, cabeca: "fora da rede", tem: []string{"pede a antiga"}},
		{nome: "relógio", e: Evidence{Net: rede(atrasado(700)), Mine: ok}, estado: Bad, cabeca: "relógio", correca: jobs.QuickFixClock},
	})
}

func TestCertificadoDigital(t *testing.T) {
	valendo := []protocol.MyItem{{ID: "certificado", Level: protocol.MyFine, Title: "Certificado digital de ANA DE SOUZA válido até 10/07/2027"}}
	confere(t, Certificate, []caso{
		{nome: "valendo", e: Evidence{Mine: valendo, ReadersOK: true, Readers: []smartcard.Reader{{Name: "Token 5110", Card: true}}}, estado: OK, cabeca: "está valendo", tem: []string{"vê o token: Token 5110", "PIN"}},
		{nome: "vencido", e: Evidence{Mine: []protocol.MyItem{{ID: "certificado", Level: protocol.MyAct, Title: "O certificado digital de ANA venceu em 21/12/2026"}}}, estado: Bad, cabeca: "venceu"},
		{nome: "nenhum", e: Evidence{ReadersOK: true}, estado: Warn, cabeca: "Nenhum certificado digital", tem: []string{"não vê nenhum token", "sem extensão"}},
		{nome: "leitora vazia", e: Evidence{Mine: valendo, ReadersOK: true, Readers: []smartcard.Reader{{Name: "Leitora"}}}, estado: Warn, cabeca: "sem cartão: Leitora"},
		{nome: "não se sabe", e: Evidence{Mine: valendo}, estado: OK, cabeca: "está valendo", naoTem: []string{"não vê nenhum"}},
		{nome: "fora do windows", e: Evidence{OS: "linux"}, estado: Unknown, cabeca: "não vê os certificados", naoTem: []string{"Nenhum certificado", "está valendo"}},
	})
}

func TestProgramaQueFecha(t *testing.T) {
	q := func(kind, nome string, n int) protocol.DiagCrash {
		return protocol.DiagCrash{Kind: kind, Name: nome, Count: n, Last: agora.Add(-time.Hour)}
	}
	confere(t, Program, []caso{
		{nome: "nada", e: Evidence{CrashesOK: true}, estado: OK, cabeca: "Nenhum programa fechou sozinho", tem: []string{"fotografe a tela"}},
		{nome: "sem leitura, com o disco lido", e: Evidence{Mine: []protocol.MyItem{{ID: "disco", Level: protocol.MyFine, Title: "Disco com espaço"}}}, estado: Unknown, cabeca: "Não deu para ver o que fechou", tem: []string{"ok: Disco com espaço"}, naoTem: []string{"Nenhum programa"}},
		{nome: "fechou, com versão nova", e: Evidence{CrashesOK: true, Crashes: []protocol.DiagCrash{q(protocol.DiagCrashApp, "soffice.bin", 4)}, Updates: []string{"LibreOffice"}}, estado: Bad, cabeca: "LibreOffice fechou sozinho 4 vezes nesta semana, a última hoje às 08:41", aba: TabUpdates},
		{nome: "travou", e: Evidence{CrashesOK: true, Crashes: []protocol.DiagCrash{q(protocol.DiagCrashHang, "EXCEL.EXE", 1)}, Updates: []string{"Excelente"}}, estado: Bad, cabeca: "Excel parou de responder hoje às 08:41"},
		{nome: "memória", e: Evidence{CrashesOK: true, Crashes: []protocol.DiagCrash{q(protocol.DiagCrashOOM, "firefox", 2)}}, estado: Bad, cabeca: "por falta de memória 2 vezes"},
		{nome: "só três", e: Evidence{CrashesOK: true, Crashes: []protocol.DiagCrash{q(protocol.DiagCrashApp, "a.exe", 1), q(protocol.DiagCrashApp, "b.exe", 1), q(protocol.DiagCrashApp, "c.exe", 1), q(protocol.DiagCrashApp, "dd.exe", 1)}}, estado: Bad, cabeca: "a fechou", naoTem: []string{"dd fechou"}},
		{nome: "o computador", e: Evidence{CrashesOK: true, Crashes: []protocol.DiagCrash{q(protocol.DiagCrashSystem, "", 2), q(protocol.DiagCrashDisk, "", 9)}}, estado: Warn, cabeca: "travou ou desligou 2 vezes"},
		{nome: "reinício", e: Evidence{CrashesOK: true, Reboot: true}, estado: Warn, cabeca: "espera um reinício", aba: TabReboot},
		{nome: "disco cheio", e: Evidence{CrashesOK: true, Mine: []protocol.MyItem{{ID: "disco", Level: protocol.MyAct, Title: "O disco está quase cheio"}}}, estado: Bad, cabeca: "quase cheio", aba: "espaco"},
	})
	for exe, quer := range map[string]string{"WINWORD.EXE": "Word", "assinador.exe": "assinador", "gnome-shell": "Ambiente gráfico (GNOME)", "Isolated Web Co": "Firefox", "gimp-2.10": "gimp-2.10", ".exe": ".exe", "": ""} {
		if g := AppName(exe); g != quer {
			t.Errorf("%q: %q", exe, g)
		}
	}
	for nome, tem := range map[string]bool{"Java": false, "Google Chrome": true, "7": false, "Edge": true} {
		if g := hasUpdate(nome, []string{"JavaScript Runtime", "Google Chrome", "Microsoft Edge", "7-Zip"}); g != tem {
			t.Errorf("atualização de %q: %v", nome, g)
		}
	}
}

func TestAchaOProblemaPelasPalavras(t *testing.T) {
	for texto, quer := range map[string]string{"a impressora do corredor não imprime": Printer, "Não consigo ENTRAR, esqueci a senha": Password, "o site do processo não abre": Site,
		"o wi-fi cai toda hora": Internet, "sumiu a pasta do setor": Folder, "token não assina": Certificate, "o Excel fecha sozinho": Program} {
		if l := Find(texto); len(l) == 0 || l[0].ID != quer {
			t.Errorf("%q: %+v", texto, l)
		}
	}
	for _, texto := range []string{"", "xyz", "de a o", "bom dia"} {
		if l := Find(texto); len(l) != 0 {
			t.Errorf("%q: %+v", texto, l)
		}
	}
	for _, s := range Symptoms {
		if g, ok := ByID(s.ID); !ok || g.Label != s.Label || s.Hint == "" || plain(s.words) != s.words || !slices.ContainsFunc(protocol.HelpCategories, func(c struct{ ID, Label string }) bool { return c.ID == s.Category }) {
			t.Errorf("%s: %+v", s.ID, g)
		}
		if r := Judge(s.ID, Evidence{Now: agora}); r.Head == "" && s.ID != Site {
			t.Errorf("%s sem leitura nenhuma: %+v", s.ID, r)
		}
	}
	if _, ok := ByID("inventado"); ok {
		t.Error("problema inventado")
	}
	if r := Judge("inventado", Evidence{}); len(r.Checks) != 0 || r.Head != "" {
		t.Errorf("%+v", r)
	}
}
