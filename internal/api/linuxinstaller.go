package api

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"slices"

	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/linuxpkg"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/release"
)

// O instalador do Linux (docs/linux.md): um .deb ou um .rpm com o agente publicado, a CA do servidor e um token de registro, montado na hora.
// Abre com dois cliques, ou vai pela ferramenta que a equipe já usa; tirar o pacote tira o agente.

const (
	linuxInstallerName = "patchd-agente"
	linuxInstallerDir  = "/usr/lib/patchd-instalador"
	installedAgent     = "/usr/local/sbin/patchd-agent" // onde o install do agente se põe
)

// linuxInstallerView é o cartão do Linux, na página do token criado.
type linuxInstallerView struct {
	Token   string
	Kinds   []linuxInstallerKind
	Problem string // por que o servidor não monta o instalador
	Waits   bool   // recusado ou sem rede, o agente fica instalado, à espera
}

type linuxInstallerKind struct{ Arch, Label, Deb, RPM string }

func (a *api) linuxInstaller(token string) linuxInstallerView {
	v := linuxInstallerView{Token: token}
	version, files, problem := a.publishedAgents("linux")
	if v.Problem = problem; problem != "" {
		return v
	}
	for _, x := range []struct{ arch, label string }{{"amd64", "Intel e AMD de 64 bits"}, {"arm64", "ARM de 64 bits"}} {
		if p := (linuxpkg.Package{Name: linuxInstallerName, Version: macPkgVersion(version), Arch: x.arch}); files[x.arch].Name != "" {
			v.Kinds = append(v.Kinds, linuxInstallerKind{x.arch, x.label, p.DebName(), p.RPMName()})
			v.Waits, _ = a.agentWaits(version, files[x.arch]) // sem ler o arquivo, o cartão só não promete
		}
	}
	if len(v.Kinds) == 0 {
		v.Problem = "a versão publicada não tem o agente do Linux"
	}
	return v
}

// linuxInstallScript é o instalar.sh: roda como root, com os arquivos no lugar. O token sai daqui assim que serviu; se a instalação falhar, ele
// fica, e o mesmo script tenta de novo (o dnf não reinstala um arquivo que já consta como instalado). Sem token não há o que fazer: já serviu.
// wait: recusado ou sem rede, o agente fica instalado e se registra depois, e quem instalou lê por quê. As linhas do aviso são curtas porque o
// dnf 5 corta cada uma na largura do terminal.
func linuxInstallScript(server, relay string, ca, wait bool) string {
	args := "-server " + shellQuote(server) + ` -enroll-token-file "$PWD/registro.token"`
	copyCA := ""
	if ca {
		copyCA = "mkdir -p /etc/patchd && cp ca.crt /etc/patchd/ca.crt && chmod 0755 /etc/patchd && chmod 0644 /etc/patchd/ca.crt &&\n    "
		args += " -ca-file /etc/patchd/ca.crt"
	}
	if relay != "" {
		args += " -relay " + shellQuote(relay)
	}
	waiting := ""
	if wait {
		args += " -" + identity.WaitEnrollFlag
		waiting = `
  if grep -q '^registro: aguardando' "$log"; then
    { echo "patchd: o agente está instalado, à espera do registro."
      sed -n 's/^registro: aguardando\. //p' "$log" | fold -s -w 70; } >&2
  fi`
	}
	return `#!/bin/sh
# Instala o agente da TI neste computador e o registra no servidor. Feito pelo patchd.
cd ` + linuxInstallerDir + ` || exit 1
[ -f registro.token ] || exit 0
log=/var/log/patchd-instalacao.log
umask 077
if {
    ` + copyCA + `./patchd-agent install ` + args + `
  } > "$log" 2>&1; then
  rm -f registro.token` + waiting + `
  exit 0
fi
tail -n 5 "$log" >&2
cat >&2 <<FIM
patchd: o computador não foi registrado. O motivo inteiro está em
$log. Resolvido o motivo, rode:
sudo ` + linuxInstallerDir + `/instalar.sh
FIM
exit 1
`
}

// linuxPackageScript: o que o apt, o dnf e o zypper chamam depois de pôr os arquivos.
const linuxPackageScript = "#!/bin/sh\nexec " + linuxInstallerDir + "/instalar.sh\n"

// linuxRemoveScript: na troca de versão do pacote (upgrade no dpkg, 1 no rpm), o agente fica.
const linuxRemoveScript = `#!/bin/sh
# Tira o agente da TI quando o pacote sai do computador.
case "$1" in remove | 0) ;; *) exit 0 ;; esac
for p in ` + installedAgent + ` /usr/local/sbin/patchd-recovery; do
	if [ -x "$p" ]; then "$p" service uninstall; break; fi
done
exit 0
`

// linuxPackage monta o pacote do agente publicado, com o servidor, a CA e o token dentro.
func (a *api) linuxPackage(version string, f release.File, token string) (p linuxpkg.Package, err error) {
	file, err := a.releases.Open(version, f.Name)
	if err != nil {
		return p, err
	}
	defer file.Close()
	agent, err := io.ReadAll(file)
	if err != nil {
		return p, err
	}
	host := a.publicURL
	if u, err := url.Parse(a.publicURL); err == nil {
		host = cmp.Or(u.Host, host)
	}
	at := a.now().UTC()
	p = linuxpkg.Package{Name: linuxInstallerName, Version: macPkgVersion(version), Build: at.Format("20060102150405"), Arch: f.Arch, At: at, Dir: linuxInstallerDir,
		Title: "Agente da equipe de TI (patchd)", About: "Instala o agente da equipe de TI e registra este computador em " + host + ".\n\nO agente mantém o sistema atualizado e conta à TI a situação dele. Ele se atualiza sozinho; tirar este pacote tira o agente.",
		Install: linuxPackageScript, Remove: linuxRemoveScript,
		Files: []linuxpkg.File{{Name: "instalar.sh", Mode: 0o755, Data: []byte(linuxInstallScript(a.publicURL, a.relayAddr(), len(a.agentCA) > 0, bytes.Contains(agent, []byte(identity.WaitEnrollFlag))))},
			{Name: "patchd-agent", Mode: 0o755, Data: agent}, {Name: "registro.token", Mode: 0o600, Data: []byte(token), Goes: true}}}
	if len(a.agentCA) > 0 {
		p.Files = append(p.Files, linuxpkg.File{Name: "ca.crt", Mode: 0o644, Data: a.agentCA})
	}
	return p, nil
}

// linuxInstallerAction: POST /painel/configuracao/agente/linux. O token vem da página que o criou, e segue dentro do arquivo.
func (a *api) linuxInstallerAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	token, arch, format := r.PostFormValue("token"), r.PostFormValue("processador"), r.PostFormValue("formato")
	version, files, problem := a.publishedAgents("linux")
	switch {
	case problem != "":
	case files[arch].Name == "" || !slices.Contains([]string{"deb", "rpm"}, format):
		problem = "não há instalador para esse processador ou formato"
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
	relay := a.relayAddr()
	p, err := a.linuxPackage(version, files[arch], token)
	if err != nil {
		a.internalError(w, r, "ler o agente do Linux", err)
		return
	}
	name, write := p.DebName(), p.WriteDeb
	if format == "rpm" {
		name, write = p.RPMName(), p.WriteRPM
	}
	var b bytes.Buffer // o tamanho vai na frente, e um erro no meio não vira um arquivo pela metade
	if err := write(&b); err != nil {
		a.internalError(w, r, "montar o instalador do Linux", err)
		return
	}
	a.logger.Info("instalador do Linux baixado pelo painel", "file", name, "version", version, "pelo_rele", relay != "", "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "agente.instalador_linux", name, "com "+from+" dentro")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(b.Len()))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = b.WriteTo(httpx.ExtendWrites(w, downloadIdle))
}

func init() {
	template.Must(pages.New("instalador-linux").Parse(`{{define "instalador-linux"}}{{if .Problem}}<p class="muted">Sem instalador num arquivo só: {{.Problem}}.</p>
{{else}}{{range .Kinds}}<div class="instalador"><p><b>Num arquivo só</b> <span class="muted">· {{.Label}}</span></p>
<form class="acao" method="post" action="/painel/configuracao/agente/linux"><input type="hidden" name="token" value="{{$.Token}}"><input type="hidden" name="processador" value="{{.Arch}}"><button type="submit" name="formato" value="deb">Ubuntu, Debian e Mint (.deb)</button> <button type="submit" name="formato" value="rpm" class="sec">Fedora, RHEL, Rocky, Alma e openSUSE (.rpm)</button></form>
<p>Na pasta do arquivo, o comando do seu sistema:</p>
<pre class="comando">sudo apt install ./{{.Deb}}
sudo dnf install ./{{.RPM}}
sudo zypper install --allow-unsigned-rpm ./{{.RPM}}</pre></div>{{end}}
<p class="muted">Vai também pela ferramenta que a equipe já usa (Ansible, pasta da rede). O arquivo leva este token dentro: trate-o como o token. {{if .Waits}}Sem rede na hora, ou com o token vencido, o agente fica instalado e se registra sozinho depois. {{end}}O que houve na instalação está em <code>/var/log/patchd-instalacao.log</code>. Remover o pacote tira o agente.</p>{{end}}{{end}}`))
}
