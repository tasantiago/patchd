package api

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"net/http"
	"net/url"

	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// O instalador do Windows (docs/instalar-no-windows.md): um .exe só, montado na hora: o agente publicado, com o endereço do servidor, a CA dele e um
// token de registro no fim.

// winInstallerView é o cartão do Windows, na página do token criado.
type winInstallerView struct {
	Token   string
	Relay   bool
	Kinds   []winInstallerKind
	Problem string // por que o servidor não monta o instalador
}

type winInstallerKind struct{ Arch, Label, File string }

// winArchs: os processadores, na ordem da tela.
var winArchs = []struct{ arch, label, suffix string }{{"amd64", "Baixar o instalador (.exe)", ""}, {"arm64", "Para computadores com processador ARM", "-arm64"}}

func winInstallerName(version, arch string) string {
	for _, x := range winArchs {
		if x.arch == arch {
			return "patchd-agente-" + macPkgVersion(version) + x.suffix + ".exe"
		}
	}
	return ""
}

func (a *api) winInstaller(token string, relay bool) winInstallerView {
	v := winInstallerView{Token: token, Relay: relay}
	version, files, problem := a.publishedAgents("windows")
	if v.Problem = problem; problem != "" {
		return v
	}
	for _, x := range winArchs {
		if files[x.arch].Name != "" {
			v.Kinds = append(v.Kinds, winInstallerKind{x.arch, x.label, winInstallerName(version, x.arch)})
		}
	}
	if len(v.Kinds) == 0 {
		v.Problem = "a versão publicada não tem o agente do Windows"
	}
	return v
}

// winInstallerAction: POST /painel/configuracao/agente/windows. O token vem da página que o criou, e segue dentro do arquivo.
func (a *api) winInstallerAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	token, arch := r.PostFormValue("token"), r.PostFormValue("processador")
	version, files, problem := a.publishedAgents("windows")
	switch {
	case problem != "":
	case !enrollmentToken.MatchString(token):
		problem = "o token não veio da página que o criou"
	case files[arch].Name == "":
		problem = "não há instalador para esse processador"
	}
	if problem != "" {
		http.Redirect(w, r, "/painel/configuracao?"+url.Values{"aba": {"agente"}, "instalador-erro": {problem}}.Encode(), http.StatusSeeOther)
		return
	}
	setup := winpkg.Setup{Server: a.publicURL, Token: token, CA: string(a.agentCA)}
	if ri := a.relayInfo(); ri != nil && r.PostFormValue("rele") == "1" {
		setup.Relay = ri.Addr
	}
	file, err := a.releases.Open(version, files[arch].Name)
	if err != nil {
		a.internalError(w, r, "ler o agente do Windows", err)
		return
	}
	defer file.Close()
	var b bytes.Buffer // o tamanho vai na frente, e um erro no meio não vira um arquivo pela metade
	if err := winpkg.Write(&b, file, setup); err != nil {
		a.internalError(w, r, "montar o instalador do Windows", err)
		return
	}
	name := winInstallerName(version, arch)
	a.logger.Info("instalador do Windows baixado pelo painel", "file", name, "version", version, "pelo_rele", setup.Relay != "", "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "agente.instalador_windows", name, "com um token de registro dentro")
	w.Header().Set("Content-Type", "application/octet-stream")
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
	return cmp.Or(v.Kinds[0].File, "patchd-agente.exe")
}

func init() {
	template.Must(pages.New("instalador-windows").Parse(`{{define "instalador-windows"}}{{if .Problem}}<p class="muted">Sem instalador num arquivo só: {{.Problem}}.</p>
{{else}}<p><b>Num arquivo só</b></p>
<form class="acao" method="post" action="/painel/configuracao/agente/windows"><input type="hidden" name="token" value="{{.Token}}">{{if .Relay}}<input type="hidden" name="rele" value="1">{{end}}{{range $i, $k := .Kinds}}<button type="submit" name="processador" value="{{$k.Arch}}"{{if $i}} class="sec"{{end}}>{{$k.Label}}</button> {{end}}</form>
<p>No computador: dois cliques no arquivo e <b>Sim</b> na pergunta do Windows. Em menos de um minuto, uma janela diz se deu certo. Sem rede na hora, o agente fica instalado e se registra quando alcançar o servidor.</p>
<p>Em muitos de uma vez, sem janela, pela GPO (script de inicialização do computador), pelo Intune ou pelo PsExec:</p>
<pre class="comando">\\servidor\pasta\{{.First}} /quiet</pre>
<p class="muted">O arquivo leva este token dentro: trate-o como o token. Pode ficar na GPO: onde o agente já está, ele não muda nada. Se falhar, o motivo está em <code>C:\ProgramData\patchd\logs\instalacao.log</code>.</p>{{end}}{{end}}`))
}
