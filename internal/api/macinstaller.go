package api

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/macpkg"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/release"
)

// O instalador do Mac (docs/macos.md): um .pkg com o agente publicado, a CA do servidor e um token de registro, montado na hora. É
// por ele que um Mac entra no patchd sem o Apple Business.

const macInstallerID = "com.patchd.agente.instalador"

// enrollmentToken: o formato do identity.NewSecret.
var enrollmentToken = regexp.MustCompile(`^` + identity.EnrollmentPrefix + `[A-Za-z0-9_-]{43}$`)

// macInstallerView é o cartão do Mac, na página do token criado.
type macInstallerView struct {
	Token   string
	File    string
	Problem string // por que o servidor não monta o instalador
	Waits   bool   // recusado ou sem rede, o agente fica instalado, à espera
}

// publishedAgents: os agentes de um sistema na versão publicada, por processador. problem: por que não há instalador.
func (a *api) publishedAgents(goos string) (version string, files map[string]release.File, problem string) {
	if a.publicURL == "" {
		return "", nil, "o servidor está sem o endereço público (PATCHD_PUBLIC_URL), e o instalador precisa dizer onde o computador se registra"
	}
	version, err := a.publishedVersion()
	if err != nil || version == "" {
		return "", nil, "nenhuma versão do agente está publicada"
	}
	m, err := a.releases.Manifest(version)
	if err != nil {
		return "", nil, "a versão publicada do agente não pôde ser lida"
	}
	files = map[string]release.File{}
	for _, f := range m.Files {
		if f.OS == goos && (f.Arch == "arm64" || f.Arch == "amd64") {
			files[f.Arch] = f
		}
	}
	return version, files, ""
}

func (a *api) macAgents() (version string, files []release.File, problem string) {
	version, by, problem := a.publishedAgents("darwin")
	switch {
	case problem != "":
		return "", nil, problem
	case len(by) != 2:
		return "", nil, "a versão publicada não tem o agente do Mac para os dois processadores"
	}
	return version, []release.File{by["arm64"], by["amd64"]}, ""
}

// macPkgVersion: "0.90.0" de "v0.90.0" e de "v0.90.0-rc1".
func macPkgVersion(v string) string {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
	return v
}

func macInstallerName(version string) string { return "patchd-" + macPkgVersion(version) + ".pkg" }

func (a *api) macInstaller(token string) macInstallerView {
	v := macInstallerView{Token: token}
	version, files, problem := a.macAgents()
	if v.Problem = problem; problem == "" {
		v.File = macInstallerName(version)
		v.Waits, _ = a.agentWaits(version, files[0]) // sem ler o arquivo, o cartão só não promete
	}
	return v
}

// agentWaits diz se o agente publicado sabe ficar instalado à espera do registro (install -wait-enroll).
func (a *api) agentWaits(version string, f release.File) (bool, error) {
	file, err := a.releases.Open(version, f.Name)
	if err != nil {
		return false, err
	}
	defer file.Close()
	return containsText(file, identity.WaitEnrollFlag)
}

// containsText procura text no que r devolve, sem guardar tudo.
func containsText(r io.Reader, text string) (bool, error) {
	buf := make([]byte, 0, 1<<20)
	for {
		n, err := io.ReadFull(r, buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if bytes.Contains(buf, []byte(text)) {
			return true, nil
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		keep := copy(buf, buf[len(buf)-len(text)+1:]) // o texto pode estar cortado entre duas leituras
		buf = buf[:keep]
	}
}

// macInstallScript roda como root, na pasta dos arquivos. O que dá errado fica num arquivo, porque o Instalador só diz que falhou. wait: recusado
// ou sem rede, o agente fica instalado, à espera.
func macInstallScript(server, relay string, ca, wait bool) string {
	args := "-server " + shellQuote(server) + ` -enroll-token-file "$PWD/registro.token"`
	if ca {
		args += ` -ca-file "$PWD/ca.crt"` // o agente só aceita o caminho completo
	}
	if relay != "" {
		args += " -relay " + shellQuote(relay)
	}
	if wait {
		args += " -" + identity.WaitEnrollFlag
	}
	return `#!/bin/sh
# Instala o agente da TI neste Mac e o registra no servidor. Feito pelo patchd.
cd "$(dirname "$0")" || exit 1
log=/Library/Logs/patchd-instalacao.log
cpu=amd64
[ "$(/usr/sbin/sysctl -n hw.optional.arm64 2>/dev/null)" = 1 ] && cpu=arm64
umask 077
"./patchd-agent-darwin-$cpu" install ` + args + ` > "$log" 2>&1
r=$?
tail -5 "$log" >&2
exit $r
`
}

// shellQuote: um argumento só, para o sh.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// macInstallerAction: POST /painel/configuracao/agente/mac. O token vem da página que o criou, ou é um segredo novo do mesmo token
// (installerToken), e segue dentro do arquivo.
func (a *api) macInstallerAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	token := r.PostFormValue("token")
	version, files, problem := a.macAgents()
	var from string
	if problem == "" {
		var err error
		if token, from, problem, err = a.installerToken(r, s, token); err != nil {
			a.internalError(w, r, "abrir o token", err)
			return
		}
	}
	if problem != "" {
		http.Redirect(w, r, "/painel/configuracao?"+url.Values{"aba": {"agente"}, "instalador-erro": {problem}}.Encode(), http.StatusSeeOther)
		return
	}
	wait, err := a.agentWaits(version, files[0])
	if err != nil {
		a.internalError(w, r, "ler o agente do Mac", err)
		return
	}
	relay := a.relayAddr()
	host := a.publicURL
	if u, err := url.Parse(a.publicURL); err == nil {
		host = u.Host
	}
	end := "O agente está instalado, e este Mac está registrado em " + host + ".\n"
	if wait {
		end = "O agente está instalado.\n\nVeja no painel se este Mac apareceu no Inventário. Se não apareceu, ele não alcançou " + host + " agora, ou o token deste instalador venceu: nos dois casos, ele se registra sozinho depois. " +
			"Em Configuração › Agente, o painel diz quem o servidor recusou, e renova o token.\n"
	}
	p := macpkg.Package{ID: macInstallerID, Version: macPkgVersion(version), Title: "Agente do patchd", At: a.now(), Script: macInstallScript(a.publicURL, relay, len(a.agentCA) > 0, wait), Done: end,
		Welcome: "Este pacote instala o agente da equipe de TI neste Mac e o registra em " + host + ".\n\nO agente mantém o Mac atualizado e conta à TI a situação dele. Não é preciso conta na Apple, e nada é reiniciado.\n",
		Files:   []macpkg.File{{Name: "registro.token", Size: int64(len(token)), Data: strings.NewReader(token)}}}
	if len(a.agentCA) > 0 {
		p.Files = append(p.Files, macpkg.File{Name: "ca.crt", Size: int64(len(a.agentCA)), Data: bytes.NewReader(a.agentCA)})
	}
	for _, f := range files {
		file, err := a.releases.Open(version, f.Name)
		if err != nil {
			a.internalError(w, r, "ler o agente do Mac", err)
			return
		}
		defer file.Close()
		p.Files = append(p.Files, macpkg.File{Name: "patchd-agent-darwin-" + f.Arch, Exec: true, Size: f.Size, Data: file})
	}
	var b bytes.Buffer // o índice do pacote vem antes dos arquivos, com a conferência deles
	if err := p.Write(&b); err != nil {
		a.internalError(w, r, "montar o instalador do Mac", err)
		return
	}
	name := macInstallerName(version)
	a.logger.Info("instalador do Mac baixado pelo painel", "file", name, "version", version, "pelo_rele", relay != "", "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "agente.instalador_mac", name, "com "+from+" dentro")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(b.Len()))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = b.WriteTo(httpx.ExtendWrites(w, downloadIdle))
}

func init() {
	template.Must(pages.New("instalador-mac").Parse(`{{define "instalador-mac"}}<div class="card" id="mac"><div class="card-cab"><h2>Mac</h2><span class="muted">sem Apple Business nem MDM</span></div>
{{if .Problem}}<p class="muted">Sem instalador para o Mac: {{.Problem}}.</p>
{{else}}<form class="acao" method="post" action="/painel/configuracao/agente/mac"><input type="hidden" name="token" value="{{.Token}}"><button type="submit">Baixar o instalador para Mac (.pkg)</button> <span class="muted">Serve para Intel e Apple Silicon. Leva este token dentro: trate o arquivo como o token.</span></form>
<p>Leve o arquivo ao Mac por pen drive ou pasta da rede, abra com dois cliques e digite a senha de um administrador dele. Se ele veio pelo navegador ou pelo AirDrop, o macOS não o abre assim, porque o pacote não é assinado na Apple: rode no Terminal, na pasta do arquivo:</p>
<pre class="comando">sudo installer -pkg {{.File}} -target /</pre>
<p class="muted">{{if .Waits}}Sem rede na hora, ou com o token vencido, o agente fica instalado e se registra sozinho depois: confira no Inventário se o Mac apareceu. {{end}}O que houve na instalação está em /Library/Logs/patchd-instalacao.log. O passo a passo de um Mac novo, com a conta de suporte e o FileVault, está em docs/macos.md.</p>{{end}}</div>{{end}}`))
}
