package api

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"

	"github.com/tasantiago/patchd/internal/descoberta"
	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/release"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// O instalador do Windows (docs/instalar-no-windows.md): um .msi só, montado na hora: o agente publicado, com o endereço do servidor, a CA dele e um
// token de registro ao lado.

// winInstallerView é o cartão do Windows, na página do token criado.
type winInstallerView struct {
	Token   string
	Kinds   []winInstallerKind
	Problem string // por que o servidor não monta o instalador
}

type winInstallerKind struct{ Arch, Label, File string }

// winArchs: os processadores, na ordem da tela.
var winArchs = []struct{ arch, label, suffix string }{{"amd64", "Baixar o instalador (.msi)", ""}, {"arm64", "Para computadores com processador ARM", "-arm64"}}

func winInstallerName(version, arch string) string {
	for _, x := range winArchs {
		if x.arch == arch {
			return "patchd-agente-" + macPkgVersion(version) + x.suffix + ".msi"
		}
	}
	return ""
}

func (a *api) winInstaller(token string) winInstallerView {
	v := winInstallerView{Token: token}
	version, files, problem := a.publishedAgents("windows")
	if v.Problem = problem; problem != "" {
		return v
	}
	v.Problem = "a versão publicada não tem o agente do Windows"
	for _, x := range winArchs {
		if files[x.arch].Name == "" {
			continue
		}
		if _, err := a.windowsAgent(version, files[x.arch]); err != nil {
			v.Problem = err.Error()
			continue
		}
		v.Kinds = append(v.Kinds, winInstallerKind{x.arch, x.label, winInstallerName(version, x.arch)})
	}
	if len(v.Kinds) > 0 {
		v.Problem = ""
	}
	return v
}

// maxWindowsAgent: acima disso, não é o agente.
const maxWindowsAgent = 100 << 20

// windowsAgent lê o agente publicado e o confere com o manifesto. O anterior ao .msi não saberia o que fazer com os dados do registro: o serviço
// ficaria parado.
func (a *api) windowsAgent(version string, f release.File) ([]byte, error) {
	file, err := a.releases.Open(version, f.Name)
	if err != nil {
		return nil, errors.New("o agente publicado não pôde ser lido")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxWindowsAgent+1))
	if err != nil {
		return nil, errors.New("o agente publicado não pôde ser lido")
	}
	if int64(len(data)) != f.Size || release.HashBytes(data) != f.SHA256 {
		return nil, errors.New("o agente publicado não confere com o manifesto. Publique a versão de novo")
	}
	if !winpkg.Supported(data) {
		return nil, fmt.Errorf("o agente publicado (%s) é anterior a este instalador. Publique a versão nova do agente", version)
	}
	return data, nil
}

// winInstallerAction: POST /painel/configuracao/agente/windows. O token vem da página que o criou, ou é um segredo novo do mesmo token
// (installerToken), e segue dentro do arquivo.
func (a *api) winInstallerAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	token, arch := r.PostFormValue("token"), r.PostFormValue("processador")
	version, files, problem := a.publishedAgents("windows")
	switch {
	case problem != "":
	case files[arch].Name == "":
		problem = "não há instalador para esse processador"
	}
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
	setup := winpkg.Setup{Server: a.publicURL, Token: token, CA: string(a.agentCA), Relay: a.relayAddr()}
	agent, err := a.windowsAgent(version, files[arch])
	if err != nil {
		a.internalError(w, r, "ler o agente do Windows", err)
		return
	}
	var b bytes.Buffer // o tamanho vai na frente, e um erro no meio não vira um arquivo pela metade
	if err := winpkg.Write(&b, winpkg.Agent{Version: version, Arch: arch, Data: agent}, setup, a.now()); err != nil {
		a.internalError(w, r, "montar o instalador do Windows", err)
		return
	}
	name := winInstallerName(version, arch)
	a.logger.Info("instalador do Windows baixado pelo painel", "file", name, "version", version, "pelo_rele", setup.Relay != "", "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "agente.instalador_windows", name, "com "+from+" dentro")
	w.Header().Set("Content-Type", "application/x-msi")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(b.Len()))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = b.WriteTo(httpx.ExtendWrites(w, downloadIdle))
}

// First é o instalador que a página usa de exemplo.
func (v winInstallerView) First() string {
	if len(v.Kinds) == 0 {
		return ""
	}
	return cmp.Or(v.Kinds[0].File, "patchd-agente.msi")
}

// Startup é o instalar.cmd da GPO.
func (v winInstallerView) Startup() string {
	return descoberta.StartupScript(`\\servidor\pasta\` + v.First())
}

func init() {
	template.Must(pages.New("instalador-windows").Parse(`{{define "instalador-windows"}}{{if .Problem}}<p class="muted">Sem instalador num arquivo só: {{.Problem}}.</p>
{{else}}<p><b>Num arquivo só</b></p>
<form class="acao" method="post" action="/painel/configuracao/agente/windows"><input type="hidden" name="token" value="{{.Token}}">{{range $i, $k := .Kinds}}<button type="submit" name="processador" value="{{$k.Arch}}"{{if $i}} class="sec"{{end}}>{{$k.Label}}</button> {{end}}</form>
<p>No computador: dois cliques no arquivo e <b>Sim</b> na pergunta do Windows. Em menos de um minuto, uma janela diz se deu certo. Sem rede na hora, o agente fica instalado e se registra quando alcançar o servidor.</p>
<p>Em muitos de uma vez, sem janela. Pela GPO, num <code>.cmd</code> no script de inicialização do computador:</p>
<pre class="comando">{{.Startup}}</pre>
<p>Pelo Intune ou por outra ferramenta: <code>msiexec /i {{.First}} /qn</code></p>
<p class="muted">O arquivo leva este token dentro: trate-o como o token. Pode ficar na GPO: o computador em que o agente está inteiro não é tocado, e o que perdeu o programa ou o serviço é consertado na próxima partida. O que o agente fez fica em <code>C:\ProgramData\patchd\logs\agent.log</code>.</p>{{end}}{{end}}`))
}
