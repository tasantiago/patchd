package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/store"
)

const senhaDaPasta = `s3nh@ "da" pasta %x% $y`

// casaDaISO: um servidor com a imagem da casa, a pasta e a sequência já cadastradas.
func casaDaISO(t *testing.T, agora func() time.Time) (navegador, *store.Memory, *syncBuffer) {
	t.Helper()
	chave, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	h, st, log := ambientePaginas(t, api.WithClock(agora), api.WithPublicURL("https://patchd.exemplo:8443"), api.WithTimezone("America/Porto_Velho"), api.WithTelegram(nil, chave, "", nil),
		api.WithReleases(release.Dir(versaoComMac(t, "v0.90.0", map[string]string{"patchd-agent-windows-amd64.exe": "MZ corpo patchd-registro.json"})), "v0.90.0"), api.WithAgentCA([]byte(caDeTeste)))
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	img := imagemWindows()
	img.Set("conta", "suporte")
	img.Set("midia", "propria")
	img.Set("indice", "2")
	if c, _, b := n.manda(sessaoAdmin, "/painel/imagens", img); c != http.StatusSeeOther {
		t.Fatalf("imagem: %d %s", c, b)
	}
	if l, _ := st.ProvisionImages(context.Background()); len(l) != 1 || !l[0].Answer.Own || l[0].Answer.Index != 2 {
		t.Fatalf("a imagem não ficou como a da casa: %+v", l)
	}
	if c, _, b := n.manda(sessaoAdmin, "/painel/provisionamento/iso/pastas", url.Values{"nome": {"Sede"}, "caminho": {`\\servidor.exemplo.local\imagens`}, "conta": {`EXEMPLO\leitura.imagens`},
		"senha": {senhaDaPasta}, "redes": {"192.0.2.0/24"}, "em-uso": {"sim"}}); c != http.StatusSeeOther {
		t.Fatalf("pasta: %d %s", c, b)
	}
	if c, _, b := n.manda(sessaoAdmin, "/painel/provisionamento/iso/sequencias", url.Values{"nome": {"Windows 11 do atendimento"}, "imagem": {"1"}, "arquivo": {`win11\padrao.wim`}, "drivers": {"sim"}, "em-uso": {"sim"}}); c != http.StatusSeeOther {
		t.Fatalf("sequência: %d %s", c, b)
	}
	return n, st, log
}

func pcDaISO(serie string) map[string]any {
	return map[string]any{"versao": 1, "partida": "11111111-2222-3333-4444-555555555555", "serie": serie, "fabricante": "Fabricante", "modelo": "Modelo 1/B", "memoria": 17179869184, "uefi": true,
		"discos": []map[string]any{{"numero": 0, "id": "SN  0001", "modelo": "SSD  Exemplo", "bytes": 512110190592, "vazio": false}, {"numero": 1, "id": "HD9", "modelo": "HD Grande", "bytes": 2000398934016, "vazio": true}}}
}

type sessaoISO struct{ Codigo, Chave string }

func ligaISO(t *testing.T, h http.Handler, pc map[string]any) (s sessaoISO) {
	t.Helper()
	b, _ := json.Marshal(pc)
	r := envia(h, "POST", "/api/v1/provision/boot/start", "", b)
	if r.Code != http.StatusCreated || json.Unmarshal(r.Body.Bytes(), &s) != nil || s.Codigo == "" || s.Chave == "" {
		t.Fatalf("ligar: %d %s", r.Code, r.Body)
	}
	return s
}

type planoISO struct {
	Quem  string
	Plano *struct {
		Ficha                                int64
		Nome, Sequencia, Serie, Sinal, Token string
		Drivers                              string
		Disco                                struct {
			Numero     int
			ID, Modelo string
			Bytes      uint64
		}
		Imagem struct {
			Pasta, Conta, Senha, Arquivo string
			Indice                       int
		}
		Arquivos []struct {
			Nome    string
			Tamanho int
		}
	}
}

func perguntaISO(t *testing.T, h http.Handler, chave string) (p planoISO) {
	t.Helper()
	r := envia(h, "POST", "/api/v1/provision/boot/next", chave, []byte("{}"))
	if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &p) != nil {
		t.Fatalf("perguntar: %d %s", r.Code, r.Body)
	}
	return p
}

func (n navegador) codigo(sessao, codigo string) string {
	n.t.Helper()
	c, loc, b := n.manda(sessao, "/painel/provisionamento/iso", url.Values{"codigo": {codigo}})
	if c != http.StatusSeeOther {
		n.t.Fatalf("código: %d %s", c, b)
	}
	return loc
}

// Na hora, como no Ivanti: o computador que ninguém preparou, do código até os arquivos, por quem pode autorizar.
func TestISONaHora(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC()
	n, st, log := casaDaISO(t, func() time.Time { return agora })
	pc := ligaISO(t, n.h, pcDaISO("XYZ900"))
	if !regexp.MustCompile(`^[BCDFGHJKMPQRTVWXY2346789]{4}-[BCDFGHJKMPQRTVWXY2346789]{4}$`).MatchString(pc.Codigo) {
		t.Errorf("código: %q", pc.Codigo)
	}
	if p := perguntaISO(t, n.h, pc.Chave); p.Plano != nil || p.Quem != "" {
		t.Errorf("antes de alguém escolher: %+v", p)
	}
	n.tem("a espera", n.ver(sessaoAdmin, "/painel/provisionamento/iso"), "Um computador está esperando", `name="codigo"`)
	if b := n.ver(sessaoAdmin, "/painel/provisionamento/iso"); strings.Contains(b, pc.Codigo) {
		t.Error("o painel conta o código: ele só prova algo se vier da tela do computador")
	}
	if b := n.ver(sessaoTeste, "/painel/provisionamento/iso"); strings.Contains(b, `name="codigo"`) {
		t.Error("a leitura pode escrever o código")
	}
	if c, _, b := n.manda(sessaoAdmin, "/painel/provisionamento/iso", url.Values{"codigo": {"BBBB-BBBB"}}); c != http.StatusUnprocessableEntity || !strings.Contains(b, "Nenhum computador está com esse código") {
		t.Errorf("código errado: %d", c)
	}
	p := n.codigo(sessaoAdmin, strings.ToLower(strings.ReplaceAll(pc.Codigo, "-", " ")))
	n.tem("o computador", n.ver(sessaoAdmin, p), "Modelo 1/B", "série XYZ900", "16 GB", "Windows 11 do atendimento", `action="`+p+`/ficha"`)
	if q := perguntaISO(t, n.h, pc.Chave); q.Quem != "thyago" || q.Plano != nil {
		t.Errorf("depois do código: %+v", q)
	}
	// Outra pessoa não entra na escolha de quem escreveu o código.
	if r := pagina(n.h, "GET", p, sessaoN1, nil); r.Code != http.StatusNotFound {
		t.Errorf("a página de outra pessoa: %d", r.Code)
	}
	// O formulário não diz a imagem nem a série: elas são da sequência e do computador.
	c, loc, b := n.manda(sessaoAdmin, p+"/ficha", url.Values{"sequencia": {"1"}, "imagem": {"99"}, "serie": {"OUTRA1"}, "nome": {"pc-novo"}, "setor": {"Protocolo"}})
	if c != http.StatusSeeOther {
		t.Fatalf("ficha: %d %s", c, b)
	}
	l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{Open: true})
	if len(l) != 1 || l[0].Serial != "XYZ900" || l[0].ImageID != 1 || l[0].State != provision.Prepared {
		t.Fatalf("ficha: %+v", l)
	}
	corpo := n.ver(sessaoAdmin, loc)
	n.tem("a escolha", corpo, "APAGADO INTEIRO", "SSD Exemplo, 512 GB", "HD Grande, 2000 GB", "tem dados", "número de série", `\\servidor.exemplo.local\imagens`)
	if strings.Contains(corpo, "leitura.imagens") || strings.Contains(corpo, "s3nh@") {
		t.Error("a página conta a conta da pasta")
	}
	f := func(muda ...string) url.Values {
		v := url.Values{"sequencia": {"1"}, "pasta": {"1"}, "disco": {"0"}, "confirma": {"xyz900"}, "ciente": {"sim"}, "versao": {versaoDaFicha.FindStringSubmatch(corpo)[1]}}
		for i := 0; i+1 < len(muda); i += 2 {
			v.Set(muda[i], muda[i+1])
		}
		return v
	}
	for nome, x := range map[string]struct{ campo, valor, diz string }{
		"sem confirmar": {"confirma", "", "número de série"}, "outra série": {"confirma", "ABC1200", "número de série"}, "disco que não existe": {"disco", "7", "escolha o disco"}, "sem disco": {"disco", "", "escolha o disco"},
		"sequência que não existe": {"sequencia", "9", "escolha a sequência"}, "pasta que não existe": {"pasta", "9", "de onde vem a imagem"}, "página antiga": {"versao", "1", "mudou enquanto"},
	} {
		if c, _, b := n.manda(sessaoAdmin, p+"/instalar", f(x.campo, x.valor)); c != http.StatusUnprocessableEntity || !strings.Contains(b, x.diz) {
			t.Errorf("%s: %d, sem %q", nome, c, x.diz)
		}
	}
	if q := perguntaISO(t, n.h, pc.Chave); q.Plano != nil {
		t.Fatal("uma recusa mandou instalar")
	}
	if l, _ := st.EnrollmentTokens(ctx); len(l) != 0 {
		t.Errorf("uma recusa criou token: %+v", l)
	}
	if c, _, b := n.manda(sessaoAdmin, p+"/instalar", f()); c != http.StatusSeeOther {
		t.Fatalf("instalar: %d %s", c, b)
	}
	q := perguntaISO(t, n.h, pc.Chave)
	if q.Plano == nil {
		t.Fatal("o plano não saiu")
	}
	pl := q.Plano
	if pl.Nome != "PC-NOVO" && pl.Nome != "pc-novo" || pl.Serie != "XYZ900" || pl.Sinal != "https://patchd.exemplo:8443/api/v1/provision/stage" || pl.Drivers != `drivers\Fabricante\Modelo 1B` ||
		pl.Disco.ID != "SN  0001" || pl.Disco.Modelo != "SSD  Exemplo" || pl.Disco.Bytes != 512110190592 || pl.Imagem.Senha != senhaDaPasta || pl.Imagem.Conta != `EXEMPLO\leitura.imagens` ||
		pl.Imagem.Pasta != `\\servidor.exemplo.local\imagens` || pl.Imagem.Arquivo != `win11\padrao.wim` || pl.Imagem.Indice != 2 {
		t.Errorf("o plano: %+v", pl)
	}
	veio := map[string]string{}
	for _, a := range pl.Arquivos {
		r := envia(n.h, "GET", "/api/v1/provision/boot/file/"+a.Nome, pc.Chave, nil)
		if r.Code != http.StatusOK || a.Tamanho > 0 && r.Body.Len() != a.Tamanho || r.Body.Len() == 0 {
			t.Errorf("%s: %d, %d bytes de %d", a.Nome, r.Code, r.Body.Len(), a.Tamanho)
		}
		veio[a.Nome] = r.Body.String()
	}
	s, _ := dentroDoMsi(t, []byte(veio["patchd-agente.msi"]))
	if s.Token != pl.Token || !strings.HasPrefix(s.Token, identity.EnrollmentPrefix) || s.Server != "https://patchd.exemplo:8443" {
		t.Errorf("o agente: %+v", s)
	}
	n.tem("a resposta", veio["resposta.xml"], "<ComputerName>"+pl.Nome+"</ComputerName>", "<Name>suporte</Name>", `C:\patchd\agente.cmd`)
	if strings.Contains(veio["resposta.xml"], "WillWipeDisk") || strings.Contains(veio["resposta.xml"], "confere.cmd") {
		t.Error("a resposta que vai no disco tem a fase do instalador")
	}
	n.tem("o passo do agente", veio["agente.cmd"], `rd /s /q %1\patchd`)
	for nome, r := range map[string]*httptest.ResponseRecorder{"sem chave": envia(n.h, "GET", "/api/v1/provision/boot/file/resposta.xml", "", nil), "outra chave": envia(n.h, "GET", "/api/v1/provision/boot/file/resposta.xml", "patchd_iso_x", nil),
		"com o código": envia(n.h, "POST", "/api/v1/provision/boot/next", pc.Codigo, []byte("{}"))} {
		if r.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", nome, r.Code)
		}
	}
	if r := envia(n.h, "GET", "/api/v1/provision/boot/file/outro.txt", pc.Chave, nil); r.Code != http.StatusNotFound {
		t.Errorf("arquivo desconhecido: %d", r.Code)
	}
	// A senha da conta local aparece para quem mandou instalar, e a da pasta, para ninguém.
	corpo = n.ver(sessaoAdmin, p)
	_, senha, _ := strings.Cut(corpo, "<dt>Senha</dt><dd><code>")
	senha, _, _ = strings.Cut(senha, "</code>")
	if len(senha) < 12 || strings.Contains(corpo, "s3nh@") {
		t.Errorf("a conta local: %q", senha)
	}
	trilha, _ := st.AuditEvents(ctx, store.AuditFilter{Limit: 100})
	tudo, _ := json.Marshal(trilha)
	for _, segredo := range []string{senha, pl.Token, pc.Chave, "s3nh@"} {
		if strings.Contains(log.String(), segredo) || bytes.Contains(tudo, []byte(segredo)) {
			t.Error("um segredo foi para o log ou para a auditoria")
		}
	}
	for _, acao := range []string{"provisionamento.preparar", "provisionamento.autorizar", "provisionamento.iso", "provisionamento.iso-pasta", "provisionamento.iso-sequencia"} {
		if e, _ := st.AuditEvents(ctx, store.AuditFilter{Action: acao}); len(e) != 1 || acao == "provisionamento.iso" && !strings.Contains(e[0].Detail, "APAGA o disco SSD Exemplo") {
			t.Errorf("auditoria de %s: %+v", acao, e)
		}
	}
	// A permissão de apagar é para o disco escolhido, uma vez.
	sinal := func(disco, partida string) string {
		r := pagina(n.h, "POST", "/api/v1/provision/stage", "", url.Values{"etapa": {"comecou"}, "serie": {"XYZ900"}, "apaga": {"sim"}, "partida": {partida}, "disco": {disco}, "modelo": {"x"}, "tamanho": {"1"}}, "Authorization", "Bearer "+pl.Token)
		return strings.TrimSpace(r.Body.String())
	}
	if r := sinal("HD9", "11111111-2222-3333-4444-555555555555"); r != "disco" {
		t.Errorf("o outro disco: %q", r)
	}
	if r := sinal("SN  0001", "11111111-2222-3333-4444-555555555555"); r != "pode" {
		t.Errorf("o disco escolhido: %q", r)
	}
	if r := sinal("SN  0001", "99999999-2222-3333-4444-555555555555"); r != "repetida" {
		t.Errorf("apagar outra vez: %q", r)
	}
	// Caiu a luz no meio: o computador religa com outro código, e a pessoa manda de novo, na mesma ficha.
	outra := pcDaISO("XYZ900")
	outra["partida"] = "77777777-2222-3333-4444-555555555555"
	pc2 := ligaISO(t, n.h, outra)
	p = n.codigo(sessaoAdmin, pc2.Codigo)
	corpo = n.ver(sessaoAdmin, p)
	n.tem("de novo", corpo, `id="instalar"`)
	if c, _, b := n.manda(sessaoAdmin, p+"/instalar", url.Values{"sequencia": {"1"}, "pasta": {"1"}, "disco": {"0"}, "confirma": {"XYZ900"}, "ciente": {"sim"}}); c != http.StatusSeeOther {
		t.Fatalf("instalar de novo: %d %s", c, b)
	}
	pl = perguntaISO(t, n.h, pc2.Chave).Plano
	if r := sinal("SN  0001", "77777777-2222-3333-4444-555555555555"); r != "pode" {
		t.Errorf("apagar na segunda vez, mandada de novo: %q", r)
	}
	// Vencido o tempo, a chave não vale mais nada.
	agora = agora.Add(4 * time.Hour)
	if r := envia(n.h, "POST", "/api/v1/provision/boot/next", pc.Chave, []byte("{}")); r.Code != http.StatusUnauthorized {
		t.Errorf("chave vencida: %d", r.Code)
	}
}

// Quem não pode autorizar precisa da ficha autorizada; com ela, instala.
func TestISOSemPoderAutorizar(t *testing.T) {
	agora := time.Now().UTC()
	n, st, _ := casaDaISO(t, func() time.Time { return agora })
	ficha := n.fichaPronta(url.Values{"maquina": {"PC-041200"}, "tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	pc := ligaISO(t, n.h, pcDaISO("abc1200"))
	p := n.codigo(sessaoN1, pc.Codigo)
	b := n.ver(sessaoN1, p)
	n.tem("sem autorização", b, `id="sem-autorizacao"`, "PC-041200")
	if strings.Contains(b, `id="instalar"`) {
		t.Error("oferece instalar sem autorização")
	}
	v := url.Values{"sequencia": {"1"}, "pasta": {"1"}, "disco": {"1"}, "confirma": {"41200"}, "ciente": {"sim"}, "versao": {"1"}}
	if c, _, b := n.manda(sessaoN1, p+"/instalar", v); c != http.StatusUnprocessableEntity || !strings.Contains(b, "a sua conta não autoriza") {
		t.Errorf("forçando: %d", c)
	}
	if c, loc := n.autoriza(sessaoAdmin, ficha, url.Values{"confirma": {"41200"}, "prazo": {"1"}, "ciente": {"sim"}}); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
		t.Fatalf("autorizar: %d %s", c, loc)
	}
	n.tem("autorizada", n.ver(sessaoN1, p), "já está autorizada", `id="instalar"`)
	if c, _, b := n.manda(sessaoN1, p+"/instalar", v); c != http.StatusSeeOther {
		t.Fatalf("instalar: %d %s", c, b)
	}
	if q := perguntaISO(t, n.h, pc.Chave); q.Plano == nil || q.Plano.Disco.Numero != 1 {
		t.Errorf("o plano: %+v", q)
	}
	// A autorização desfeita antes de o disco ser tocado: o computador ouve que não.
	q := perguntaISO(t, n.h, pc.Chave)
	if c, _, _ := n.manda(sessaoAdmin, ficha+"/desautorizar", url.Values{"nota": {"era outro computador"}}); c != http.StatusSeeOther {
		t.Fatalf("desautorizar: %d", c)
	}
	r := pagina(n.h, "POST", "/api/v1/provision/stage", "", url.Values{"etapa": {"comecou"}, "apaga": {"sim"}, "partida": {"11111111-2222-3333-4444-555555555555"}, "disco": {"HD9"}}, "Authorization", "Bearer "+q.Plano.Token)
	if strings.TrimSpace(r.Body.String()) == "pode" {
		t.Error("apagaria com a autorização desfeita")
	}
	_ = st
}

// O computador em modo antigo, o desligado e o que não faz sentido.
func TestISOQueNaoDa(t *testing.T) {
	agora := time.Now().UTC()
	n, _, _ := casaDaISO(t, func() time.Time { return agora })
	antigo := pcDaISO("XYZ901")
	antigo["uefi"] = false
	pc := ligaISO(t, n.h, antigo)
	p := n.codigo(sessaoAdmin, pc.Codigo)
	n.tem("modo antigo", n.ver(sessaoAdmin, p), "só entra em UEFI")
	c, loc, _ := n.manda(sessaoAdmin, p+"/ficha", url.Values{"sequencia": {"1"}, "nome": {"PC-ANTIGO"}})
	if c != http.StatusSeeOther {
		t.Fatalf("ficha: %d", c)
	}
	if b := n.ver(sessaoAdmin, loc); strings.Contains(b, `id="instalar"`) {
		t.Error("oferece instalar em modo antigo")
	}
	agora = agora.Add(3 * time.Minute) // sem perguntar mais nada: foi desligado
	if r := pagina(n.h, "GET", p, sessaoAdmin, nil); r.Code != http.StatusNotFound {
		t.Errorf("o desligado: %d", r.Code)
	}
	for nome, corpo := range map[string]string{"vazio": `{}`, "não é JSON": `x`, "sem partida": `{"serie":"A"}`} {
		if r := envia(n.h, "POST", "/api/v1/provision/boot/start", "", []byte(corpo)); r.Code < 400 || r.Code >= 500 {
			t.Errorf("%s: %d", nome, r.Code)
		}
	}
	barrado := false
	for range 130 {
		b, _ := json.Marshal(pcDaISO("XYZ902"))
		barrado = barrado || envia(n.h, "POST", "/api/v1/provision/boot/start", "", b).Code == http.StatusTooManyRequests
	}
	if !barrado {
		t.Error("um endereço pede códigos sem fim")
	}
}

// Os ajustes: a senha guardada não vai para outra pasta, e nada estranho entra num caminho.
func TestISOAjustes(t *testing.T) {
	n, st, _ := casaDaISO(t, time.Now)
	const pastas, seqs = "/painel/provisionamento/iso/pastas", "/painel/provisionamento/iso/sequencias"
	b := n.ver(sessaoAdmin, "/painel/provisionamento/iso/ajustes?pasta=1")
	n.tem("ajustes", b, `\\servidor.exemplo.local\imagens`, "192.0.2.0/24", "Baixar os arquivos da ISO")
	if strings.Contains(b, "s3nh@") {
		t.Error("a página devolve a senha")
	}
	base := url.Values{"id": {"1"}, "nome": {"Sede"}, "caminho": {`\\servidor.exemplo.local\imagens`}, "conta": {`EXEMPLO\leitura.imagens`}, "em-uso": {"sim"}}
	if c, _, _ := n.manda(sessaoAdmin, pastas, base); c != http.StatusSeeOther {
		t.Errorf("sem trocar a senha: %d", c)
	}
	for nome, x := range map[string][2]string{"outro servidor": {"caminho", `\\outro.exemplo.local\imagens`}, "outra conta": {"conta", `EXEMPLO\outra`}, "comando": {"caminho", `\\s\i & calc`}, "sobe": {"caminho", `\\s\i\..\c`}, "rede": {"redes", "aqui"}} {
		v := url.Values{}
		for k := range base {
			v.Set(k, base.Get(k))
		}
		v.Set(x[0], x[1])
		if c, _, b := n.manda(sessaoAdmin, pastas, v); c != http.StatusUnprocessableEntity || !strings.Contains(b, "Nada foi gravado") {
			t.Errorf("%s: %d", nome, c)
		}
	}
	for _, arq := range []string{"", `..\x.wim`, `a\..\..\x.wim`, `C:\x.wim`, `x.iso`, `a"b.wim`, `x.wim & y.wim`} {
		if c, _, _ := n.manda(sessaoAdmin, seqs, url.Values{"nome": {"Outra"}, "imagem": {"1"}, "arquivo": {arq}}); c != http.StatusUnprocessableEntity {
			t.Errorf("arquivo %q: %d", arq, c)
		}
	}
	if l, _ := st.ProvisionShares(context.Background()); len(l) != 1 || bytes.Contains(l[0].Sealed, []byte("s3nh@")) {
		t.Errorf("a pasta: %+v", l)
	}
	r := pagina(n.h, "GET", "/painel/provisionamento/iso/arquivos.zip", sessaoAdmin, nil)
	f := dentroDoZip(t, r.Body.Bytes())
	n.tem("servidor.json", f["patchd/servidor.json"], "https://patchd.exemplo:8443")
	if f["patchd/ca-1.crt"] == "" || f["monta-iso.cmd"] == "" || f["patchd/startnet.cmd"] == "" {
		t.Errorf("faltam arquivos: %d", len(f))
	}
	for nome, corpo := range f {
		if strings.Contains(corpo, "patchd_enr_") || strings.Contains(corpo, "s3nh@") {
			t.Errorf("%s tem um segredo", nome)
		}
	}
}

// O programa da ISO, de verdade, no PowerShell, contra o servidor de verdade. O disco, o DISM e o resto das ferramentas do Windows são de mentira: o que se
// prova é a conversa, a ordem dos passos e o que ele faz quando algo falha. A instalação em si só um computador prova.
func TestISOProgramaDeVerdade(t *testing.T) {
	ps := os.Getenv("PATCHD_TEST_PWSH")
	for _, p := range []string{"powershell", "pwsh"} {
		if ps == "" {
			ps, _ = exec.LookPath(p)
		}
	}
	if ps == "" {
		t.Skip("sem PowerShell aqui")
	}
	for nome, x := range map[string]struct {
		stub, quer string
		diz        []string
		naoDiz     string
	}{
		"dá certo":         {"", "copiado", []string{"TIRE O PEN DRIVE", "diskpart.exe", "/Apply-Image", "/Add-Driver", "bcdboot.exe", "wpeutil.exe reboot"}, "A INSTALACAO PAROU"},
		"sem a imagem":     {"$SemImagem = $true", "parou", []string{"NADA FOI APAGADO", "falta o arquivo"}, "diskpart.exe"},
		"outro disco":      {"$OutroDisco = $true", "parou", []string{"NADA FOI APAGADO"}, "diskpart.exe"},
		"a imagem falha":   {"$DismFalha = $true", "falhou", []string{"O DISCO JA FOI APAGADO", "erro 5 ao copiar a imagem"}, "TIRE O PEN DRIVE"},
		"a pasta não abre": {"$SemPasta = $true", "parou", []string{"NADA FOI APAGADO", "nao abriu"}, "diskpart.exe"},
	} {
		t.Run(nome, func(t *testing.T) {
			n, st, _ := casaDaISO(t, time.Now)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n.h.ServeHTTP(w, r) }))
			defer srv.Close()
			dir := t.TempDir()
			f := dentroDoZip(t, pagina(n.h, "GET", "/painel/provisionamento/iso/arquivos.zip", sessaoAdmin, nil).Body.Bytes())
			// O certificado fica de fora: no teste a conversa é por http, e a lista de certificados do computador não é nossa. O endereço do sinal vem no plano.
			script := strings.ReplaceAll(f["patchd/inicio.ps1"], "$plano.sinal", "$plano.sinal.Replace('https://patchd.exemplo:8443', $Servidor)")
			conf, _ := json.Marshal(map[string]string{"servidor": srv.URL})
			// A mentira tem a pasta do teste, com acento, e o PowerShell 5.1 só lê UTF-8 com a marca do começo. O inicio.ps1 é todo ASCII.
			for _, a := range [][2]string{{"inicio.ps1", script}, {"servidor.json", string(conf)}, {"mentira.ps1", "\ufeff$W = '" + filepath.Join(dir, "w") + "'; $Z = '" + filepath.Join(dir, "z") + "'\n" + x.stub + "\n" + mentiraDoWindows}} {
				if err := os.WriteFile(filepath.Join(dir, a[0]), []byte(a[1]), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, d := range []string{"w/Windows/System32", "z/win11", "z/drivers/Fabricante/Modelo 1", "tmp"} {
				if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if !strings.Contains(x.stub, "SemImagem") {
				_ = os.WriteFile(filepath.Join(dir, "z/win11/padrao.wim"), []byte("wim"), 0o600)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-ExecutionPolicy", "RemoteSigned", "-File", filepath.Join(dir, "mentira.ps1"))
			tmp := filepath.Join(dir, "tmp")
			cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "TEMP="+tmp, "TMP="+tmp, "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1", "TERM=dumb", "NO_PROXY=127.0.0.1", "POWERSHELL_TELEMETRY_OPTOUT=1")
			var tela syncBuffer
			cmd.Stdout, cmd.Stderr = &tela, &tela
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			codigo := regexp.MustCompile(`CODIGO:\s+(\S{4}-\S{4})`)
			for codigo.FindStringSubmatch(tela.String()) == nil {
				if ctx.Err() != nil {
					t.Fatalf("o código não apareceu:\n%s", tela.String())
				}
				time.Sleep(100 * time.Millisecond)
			}
			p := n.codigo(sessaoAdmin, codigo.FindStringSubmatch(tela.String())[1])
			c, loc, b := n.manda(sessaoAdmin, p+"/ficha", url.Values{"sequencia": {"1"}, "nome": {"PC-NOVO"}})
			if c != http.StatusSeeOther {
				t.Fatalf("ficha: %d %s", c, b)
			}
			m := versaoDaFicha.FindStringSubmatch(n.ver(sessaoAdmin, loc))
			if c, _, b := n.manda(sessaoAdmin, p+"/instalar", url.Values{"sequencia": {"1"}, "pasta": {"1"}, "disco": {"0"}, "confirma": {"XYZ900"}, "ciente": {"sim"}, "versao": {m[1]}}); c != http.StatusSeeOther {
				t.Fatalf("instalar: %d %s", c, b)
			}
			_ = cmd.Wait() // a mentira encerra o programa quando ele reinicia ou espera um Enter
			saida := tela.String()
			for _, q := range x.diz {
				if !strings.Contains(saida, q) {
					t.Errorf("a tela não diz %q", q)
				}
			}
			if strings.Contains(saida, x.naoDiz) {
				t.Errorf("a tela diz %q", x.naoDiz)
			}
			if strings.Contains(saida, "s3nh@") {
				t.Error("a senha da pasta apareceu na tela")
			}
			l, _ := st.ProvisionOrders(context.Background(), store.ProvisionFilter{Open: true})
			if len(l) != 1 || l[0].Stage != x.quer {
				t.Errorf("a ficha ficou em %q", l[0].Stage)
			}
			if x.quer == "copiado" {
				for _, a := range []string{"w/Windows/Panther/unattend.xml", "w/patchd/patchd-agente.msi", "w/patchd/agente.cmd", "w/patchd/no-fim.cmd"} {
					if i, err := os.Stat(filepath.Join(dir, a)); err != nil || i.Size() == 0 {
						t.Errorf("%s não chegou ao disco: %v", a, err)
					}
				}
				if a := strings.Index(saida, "/Get-ImageInfo"); a < 0 || a > strings.Index(saida, "diskpart.exe") {
					t.Error("a imagem não foi conferida antes de o disco ser apagado")
				}
			}
			if t.Failed() {
				t.Logf("a tela:\n%s", saida)
			}
		})
	}
}

// mentiraDoWindows: o que o inicio.ps1 usa do Windows. As funções passam na frente dos programas de mesmo nome.
const mentiraDoWindows = `
function Clear-Host { }
function Start-Sleep { [Threading.Thread]::Sleep(200) }
function Read-Host { exit 0 }
function Get-ItemProperty { [pscustomobject]@{ PEFirmwareType = 2 } }
$global:Vezes = 0
function Get-CimInstance($classe) {
  switch ($classe) {
    'Win32_ComputerSystemProduct' { [pscustomobject]@{ IdentifyingNumber = 'XYZ900' } }
    'Win32_BIOS' { [pscustomobject]@{ SerialNumber = 'XYZ900' } }
    'Win32_SystemEnclosure' { [pscustomobject]@{ SMBIOSAssetTag = '' } }
    'Win32_ComputerSystem' { [pscustomobject]@{ Manufacturer = 'Fabricante'; Model = 'Modelo 1'; TotalPhysicalMemory = 17179869184 } }
    'Win32_DiskDrive' {
      $global:Vezes++
      $serie = ' SN  0001 '
      if ($OutroDisco -and $global:Vezes -gt 1) { $serie = 'TROCADO' }
      [pscustomobject]@{ Index = 0; SerialNumber = $serie; Model = 'SSD  Exemplo'; Size = 512110190592; Partitions = 3; InterfaceType = 'SCSI'; MediaType = 'Fixed hard disk media' }
      [pscustomobject]@{ Index = 1; SerialNumber = 'PEN'; Model = 'Pen drive'; Size = 32000000000; Partitions = 1; InterfaceType = 'USB'; MediaType = 'Removable Media' }
    }
  }
}
function New-PSDrive($Name, $PSProvider, $Root, $Credential, [switch]$Persist, $Scope) {
  if ($SemPasta) { throw 'acesso negado' }
  if ($Root -ne '\\servidor.exemplo.local\imagens' -or $Credential.UserName -ne 'EXEMPLO\leitura.imagens' -or $Credential.GetNetworkCredential().Password -ne $SenhaCerta) { throw 'conta errada' }
  Microsoft.PowerShell.Management\New-PSDrive -Name Z -PSProvider FileSystem -Root $Z -Scope Global
}
function Roda-Mentira($nome, $lista) { Write-Host ('RODA ' + $nome + ' ' + ($lista -join ' ')); $global:LASTEXITCODE = 0 }
function diskpart.exe { Roda-Mentira 'diskpart.exe' $args; Microsoft.PowerShell.Management\New-PSDrive -Name W -PSProvider FileSystem -Root $W -Scope Global | Out-Null }
function dism.exe { Roda-Mentira 'dism.exe' $args; if ($DismFalha -and $args -contains '/Apply-Image') { $global:LASTEXITCODE = 5 } }
function icacls.exe { Roda-Mentira 'icacls.exe' $args }
function wpeutil.exe { Roda-Mentira 'wpeutil.exe' $args; exit 0 }
${function:W:\Windows\System32\bcdboot.exe} = { Roda-Mentira 'bcdboot.exe' $args }
$SenhaCerta = 's3nh@ "da" pasta %x% $y'
. (Join-Path $PSScriptRoot 'inicio.ps1')
`
