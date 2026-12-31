package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpinstall"
	"github.com/tasantiago/patchd/internal/tpupload"
)

// Aprovação dos instaladores de terceiros no painel (Aula 14.5): na página do programa,
// o cartão "Instaladores guardados" mostra cada versão que o servidor baixou e conferiu,
// com a aprovação. Aprovar é por programa e versão, e só o admin aprova.

type tpInstallInfo struct {
	Winget, Type, Signer, Unsigned, Processes string
	Choco                                     string // o pacote do Chocolatey (o programa incluído de lá)
	TryOpen                                   bool   // tenta instalar com o programa aberto antes de adiar
	PerUser                                   bool   // instala no perfil do usuário, só pela Central
	NoVersion                                 bool   // o programa não informa a versão
	Upload                                    bool   // instalador próprio (tpupload.go)
	Vendor                                    bool   // do site do fabricante (sem winget)
	UninstallFirst                            bool   // a atualização remove antes a versão instalada
	Shortcut                                  string // o atalho da regra, para mostrar
}

type tpPackageRow struct{ Type, Arch, Size, SHA, Fetched, Args, File, Signer string }

// tpUploadView: o cartão de envio do instalador próprio.
type tpUploadView struct {
	Args, Arch string
	Archs      []string
	MaxSize    string
}

type tpVersionRow struct {
	Version                      string
	Packages                     []tpPackageRow
	Approved                     bool
	ApprovedBy, ApprovedAt, Note string
	DeliverSince                 string // desde quando vai sozinha (delivery.go); vazio: só quando alguém pede
	Stopped                      string // e parou, porque muitos não conseguiram
	CanApprove, CanRevoke        bool
	CanDelete                    bool   // Aula 23.3: admin e não aprovada
	CampaignHref                 string // aprovada, admin e chave de jobs: o formulário da campanha já preenchido (Aula 14.8)
}

// installRule: a regra do Windows com install, se houver.
func (a *api) installRule(app string) *thirdparty.App {
	if a.tpManifest == nil {
		return nil
	}
	for _, r := range a.tpManifest.For("windows") {
		if r.ID == app && r.Install != nil {
			return &r
		}
	}
	return nil
}

// fillInstallers monta o cartão de instaladores da página do programa.
func (a *api) fillInstallers(r *http.Request, v *tpProgramView) error {
	rule := a.installRule(v.P.AppID)
	if rule == nil {
		return nil
	}
	v.Install = &tpInstallInfo{Winget: rule.Install.Winget, Type: rule.Install.Type, Signer: rule.Install.Signer, Unsigned: rule.Install.UnsignedReason,
		Processes: strings.Join(rule.Install.Processes, ", "), Upload: rule.Uploaded(), UninstallFirst: rule.Install.UninstallFirst,
		Choco: rule.Install.Chocolatey, TryOpen: rule.Install.TryOpen, PerUser: rule.Install.PerUser, NoVersion: rule.Install.NoVersion,
		Vendor: rule.FromVendor()}
	if sc := rule.Shortcut; sc != nil {
		v.Install.Shortcut = fmt.Sprintf("%s → %s", sc.Name, sc.Target)
		if sc.Icon != "" {
			v.Install.Shortcut += " (ícone " + sc.Icon + ")"
		}
	}
	v.MaxNote = maxNoteLen
	if v.Deliver = a.deliverChoice(); v.Deliver != nil {
		v.DeliverText = v.Deliver.Text
	}
	if all, err := a.tpInstallers(r.Context()); err == nil {
		in := tpInstallerOf(all, v.P.AppID)
		if len(v.P.Installs) == 0 {
			v.P.Reference, v.P.Origin = in.Reference, in.Origin
		}
		if in.Download {
			v.NewVersion = &in
		}
	} else {
		return err
	}
	v.CanFetch = v.Admin && a.tpFetch != nil && !rule.Uploaded()
	v.Kinds, v.RuleType = fetchKinds(*rule), rule.Install.Type
	v.Fetch, v.OtherBusy = a.fetches.view(v.P.AppID)
	if !rule.Uploaded() {
		if err := a.fillSource(r, v, *rule); err != nil {
			return err
		}
	}
	if v.Fetch != nil && v.Fetch.Running {
		v.Refresh = 5
	}
	pkgs, err := a.store.ThirdPartyPackages(r.Context())
	if err != nil {
		return err
	}
	if rule.Uploaded() && v.Admin && a.contentDir != "" {
		args, arch := uploadDefaults(rule.Install.Type, pkgs, v.P.AppID)
		v.Upload = &tpUploadView{Args: args, Arch: arch, Archs: tpupload.Archs, MaxSize: pkgcache.Bytes(tpupload.MaxSize)}
	}
	approvals, err := a.store.ThirdPartyApprovals(r.Context())
	if err != nil {
		return err
	}
	approved := map[string]store.ThirdPartyApproval{}
	for _, ap := range approvals {
		approved[store.TPApprovalKey(ap.AppID, ap.Version)] = ap
	}
	byVersion := map[string]*tpVersionRow{}
	for _, p := range pkgs {
		if p.AppID != v.P.AppID {
			continue
		}
		row := byVersion[p.Version]
		if row == nil {
			row = &tpVersionRow{Version: p.Version}
			if ap, ok := approved[store.TPApprovalKey(p.AppID, p.Version)]; ok {
				row.Approved, row.ApprovedBy, row.ApprovedAt, row.Note = true, ap.ApprovedBy, a.stamp(ap.ApprovedAt), ap.Note
				if ap.DeliverSince != nil {
					row.DeliverSince = a.stamp(*ap.DeliverSince)
					if ap.Stop != nil {
						row.Stopped = clipList(delivery.StopText(*ap.Stop), 300)
					}
				}
			}
			row.CanApprove, row.CanRevoke = v.Admin && !row.Approved, v.Admin && row.Approved
			row.CanDelete = v.Admin && !row.Approved && a.contentDir != ""
			if row.Approved && v.Admin && a.jobKey != nil {
				row.CampaignHref = "/painel/campanhas?" + url.Values{"tipo": {"thirdparty"}, "programa": {p.AppID + " " + p.Version}}.Encode() + "#nova"
			}
			byVersion[p.Version] = row
		}
		pr := tpPackageRow{Type: p.Type, Arch: p.Architecture, Size: pkgcache.Bytes(p.Size), SHA: p.SHA256[:12], Fetched: a.stamp(p.FetchedAt)}
		if p.Uploaded() {
			pr.File, pr.Args = strings.TrimPrefix(p.URL, store.UploadPrefix), p.Arguments
		}
		if sig, ok := a.packageSigner(p); ok {
			pr.Signer = sig.Note
			if sig.Note == "" {
				pr.Signer = "assinado por " + sig.Signer.Organization
			}
		}
		row.Packages = append(row.Packages, pr)
	}
	for _, row := range byVersion {
		v.Versions = append(v.Versions, *row)
	}
	// A versão mais nova primeiro.
	slices.SortFunc(v.Versions, func(x, y tpVersionRow) int { return compareTPVersion(y.Version, x.Version) })
	v.NoRuleType = noRuleTypeNote(rule.Install.Type, v.P.AppID, v.Versions, pkgs)
	if v.Signer = signerNote(*rule, pkgs, a.packageSigner); v.Signer != nil {
		v.Signer.CanAdopt = v.Admin && v.Custom && v.Signer.AdoptSHA != ""
	}
	return nil
}

// noRuleTypeNote: a instalação nova (a Central, nas máquinas sem o programa) usa o tipo da
// regra; com versão aprovada mas sem o instalador desse tipo guardado, a Central mostra o
// programa como indisponível. "" quando há (ou a regra não tem tipo, ou nada aprovado).
func noRuleTypeNote(ruleType, app string, versions []tpVersionRow, pkgs []store.ThirdPartyPackage) string {
	if ruleType == "" {
		return ""
	}
	var newest string
	for _, row := range versions { // a mais nova primeiro
		if !row.Approved {
			continue
		}
		if slices.ContainsFunc(pkgs, func(p store.ThirdPartyPackage) bool {
			return p.AppID == app && p.Version == row.Version && slices.Contains(tpinstall.FamilyOf(ruleType), p.Type)
		}) {
			return ""
		}
		if newest == "" {
			newest = row.Version
		}
	}
	return newest
}

// approveThirdPartyAction aprova uma versão guardada de um programa com install.
func (a *api) approveThirdPartyAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	app, ver := strings.TrimSpace(r.PostFormValue("app")), strings.TrimSpace(r.PostFormValue("version"))
	back := tpProgramPath(app)
	if a.installRule(app) == nil || ver == "" || len(ver) > 64 {
		http.Redirect(w, r, "/painel/patch?aba=terceiros", http.StatusSeeOther)
		return
	}
	note := strings.TrimSpace(r.PostFormValue("nota"))
	if utf8.RuneCountInString(note) > maxNoteLen {
		http.Redirect(w, r, back+"&erro=nota", http.StatusSeeOther)
		return
	}
	deliver := a.deliverNow(r)
	problem, err := a.approveTPVersion(r.Context(), app, ver, s.Username, note, deliver)
	if err != nil {
		a.internalError(w, r, "aprovar o instalador", err)
		return
	}
	if problem != "" {
		http.Redirect(w, r, back+"&erro="+problem, http.StatusSeeOther)
		return
	}
	a.logger.Info("instalador de terceiros aprovado", "app", app, "version", ver, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "terceiros.aprovar", app, ver+deliverMark(deliver))
	http.Redirect(w, r, delivering(back, deliver)+"&aprovado=1", http.StatusSeeOther)
}

// canApproveTP: o programa tem regra de instalação, no Windows ou, com "/macos", nos Macs.
func (a *api) canApproveTP(app string) bool {
	if base, mac := tpinstall.MacOnly(app); mac {
		return a.macRules()[base].ID != ""
	}
	return a.installRule(app) != nil
}

// approveTPVersion: a aprovação do painel e do robô do Telegram (o programa já tem regra de
// instalação). problem: "nao-guardado" (a versão não tem instalador guardado) ou "ja-aprovado";
// nos Macs ("/macos"), "mudou" no lugar do primeiro.
func (a *api) approveTPVersion(ctx context.Context, app, ver, by, note string, deliver *time.Time) (problem string, err error) {
	if base, mac := tpinstall.MacOnly(app); mac {
		return a.approveMacProgram(ctx, base, ver, by, note, deliver)
	}
	pkgs, err := a.store.ThirdPartyPackages(ctx)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(pkgs, func(p store.ThirdPartyPackage) bool { return p.AppID == app && p.Version == ver }) {
		return "nao-guardado", nil
	}
	created, err := a.store.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: app, Version: ver, ApprovedBy: by, Note: note, DeliverSince: deliver})
	if err != nil || created {
		a.delivery.Reset()
		return "", err
	}
	return "ja-aprovado", nil
}

// revokeThirdPartyAction revoga a aprovação; jobs já criados seguem o prazo deles.
func (a *api) revokeThirdPartyAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	app, ver := strings.TrimSpace(r.PostFormValue("app")), strings.TrimSpace(r.PostFormValue("version"))
	if app == "" || ver == "" || len(app) > 64 || len(ver) > 64 {
		http.Redirect(w, r, "/painel/patch?aba=terceiros", http.StatusSeeOther)
		return
	}
	removed, err := a.store.RevokeThirdParty(r.Context(), app, ver)
	if err != nil {
		a.internalError(w, r, "revogar a aprovação", err)
		return
	}
	if removed {
		a.logger.Info("aprovação de instalador de terceiros revogada", "app", app, "version", ver, "username", s.Username,
			"request_id", RequestID(r.Context()))
		a.audit(r, s, "terceiros.revogar", app, ver)
		a.dropDeliveries(r.Context(), delivery.AppTypes, app)
	}
	http.Redirect(w, r, tpProgramPath(app)+"&revogado=1", http.StatusSeeOther)
}

// tpApprovalFlash: as mensagens da página do programa depois de aprovar ou revogar.
func tpApprovalFlash(q url.Values) (flash, errMsg string) {
	switch {
	case q.Has("aprovado"):
		return "Versão aprovada: o patchd pode instalá-la nas máquinas onde o plano diz atualizar.", ""
	case q.Has("revogado"):
		return "Aprovação revogada. Jobs já criados seguem o prazo deles (cancele os pendentes em Jobs).", ""
	case q.Get("erro") == "ja-aprovado":
		return "", "Esta versão já estava aprovada; a aprovação original foi mantida."
	case q.Has("tentar-aberto"):
		if q.Get("tentar-aberto") == "1" {
			return "Ligado: com o programa aberto, o agente tenta instalar e só adia se não der certo. Vale nos próximos jobs (agentes atualizados).", ""
		}
		return "Desligado: com o programa aberto, o agente adia sem tentar (e instala quando ele fechar).", ""
	case q.Get("erro") == "tentar-aberto":
		return "", "O programa precisa da lista de processos (Processos do programa) para tentar com ele aberto; nada mudou."
	case q.Has("fonte"):
		return "Fonte do instalador guardada. O próximo Baixar (e o download automático, se ligado) usa ela.", ""
	case q.Get("erro") == "fonte":
		return "", "A fonte do instalador não foi guardada: " + q.Get("motivo") + "."
	case q.Has("assinante"):
		return "Assinatura atualizada: o programa passa a exigir a organização que assina o instalador guardado. Os próximos jobs já levam a regra nova.", ""
	case q.Get("erro") == "assinante-arquivo":
		return "", "O instalador escolhido não está no servidor ou não tem assinatura com O=; nada mudou."
	case q.Get("erro") == "assinante-regra":
		return "", "Só os programas incluídos pelo painel mudam a assinatura por aqui (os do manifesto, no arquivo do manifesto); nada mudou."
	case q.Get("erro") == "nao-guardado":
		return "", "Esta versão não tem instalador guardado no servidor; nada foi aprovado."
	case q.Get("erro") == "nota":
		return "", fmt.Sprintf("A observação tem no máximo %d caracteres.", maxNoteLen)
	case q.Has("baixando"):
		return "Download iniciado. A página se atualiza sozinha até ele terminar; pode sair dela, o servidor continua.", ""
	case q.Has("excluido"):
		return "Versão excluída: os registros saíram, e os arquivos que nenhuma outra versão usa também.", ""
	case q.Get("erro") == "baixando":
		return "", "Já há um download em andamento (um por vez). Espere ele terminar."
	case q.Get("erro") == "tipo":
		return "", "Tipo de instalador inválido para este programa."
	case q.Get("erro") == "versao":
		return "", "Versão inválida: use a versão como aparece no winget (ex.: 26.04), ou deixe vazio para a mais nova."
	case q.Get("erro") == "nada":
		return "", "Esta versão não tinha instalador guardado; nada foi excluído."
	case q.Get("erro") == "aprovada":
		return "", "Uma versão aprovada não é excluída: revogue a aprovação antes."
	case q.Has("enviado"):
		msg := "Instalador da versão " + q.Get("enviado") + " guardado."
		if q.Has("aprovada") {
			msg += " A versão está aprovada: a Central de software, a padronização e as campanhas já a usam."
		} else {
			msg += " Aprove a versão para o patchd instalá-la."
		}
		if v := q.Get("substituidas"); v != "" {
			msg += " Substituídas (aprovação revogada e instalador apagado): " + v + "."
		}
		if v := q.Get("ficaram"); v != "" {
			msg += " Ficaram, sem aprovação, até os jobs e campanhas acabarem: " + v + "; exclua-as depois."
		}
		return msg, ""
	case q.Get("erro") == "envio":
		return "", "O instalador não foi guardado: " + q.Get("motivo")
	case q.Get("erro") == "em-uso":
		return "", "Há jobs em aberto ou campanha não encerrada com esta versão: cancele (Jobs, Campanhas) ou espere terminar antes de excluir."
	}
	return "", ""
}
