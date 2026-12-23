package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/choco"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
	"github.com/tasantiago/patchd/internal/tpfetch"
	"github.com/tasantiago/patchd/internal/winget"
)

// Programas incluídos pelo painel (Patch › Programas de terceiros › Incluir programa, migração
// 0074): um programa do Windows publicado no winget-pkgs vira uma regra do manifesto sem
// editar arquivo no servidor. O formulário se preenche pelo próprio winget (o nome, o
// fabricante, os tipos de instalador e como o programa aparece em Programas e Recursos), e a
// regra passa pela mesma conferência das do manifesto. Salvar troca o manifesto vivo
// (thirdparty.Live): o programa vale na hora para o painel, o autoatendimento, a padronização,
// as campanhas e a avaliação do parque. Depois é o caminho de sempre: baixar o instalador,
// aprovar a versão e oferecer no autoatendimento.

// WingetDescriber lê um pacote do winget-pkgs (winget.Client.Describe).
type WingetDescriber func(ctx context.Context, id string) (winget.Description, error)

// WithCustomApps liga a inclusão pelo painel. base é o manifesto sem os programas do banco
// (o embutido mais o local); describe preenche o formulário (nil: sem a busca); sync busca a
// versão de referência do programa salvo, em segundo plano (nil: espera a sincronização do
// catálogo).
func WithCustomApps(base thirdparty.Manifest, describe WingetDescriber, sync func(context.Context, thirdparty.App)) Option {
	return func(a *api) {
		a.custom = &customApps{base: base, describe: describe, sync: sync}
	}
}

// ChocoDescription: o pacote do Chocolatey lido para o formulário, com quem assina o
// instalador do link (lido pelo servidor, como na busca do winget).
type ChocoDescription struct {
	choco.Description
	SignerOrg, SignerSubject, SignerNote string
}

// ChocoDescriber lê um pacote do Chocolatey (cmd/server, chocoDescriber).
type ChocoDescriber func(ctx context.Context, id string) (ChocoDescription, error)

// WithChocoSearch liga a aba "Do Chocolatey" do Incluir programa (com WithCustomApps).
func WithChocoSearch(fn ChocoDescriber) Option {
	return func(a *api) { a.chocoSearch = fn }
}

// EvergreenDescription: o aplicativo do Evergreen lido para o formulário: as linhas (as que
// passam no filtro), a que o patchd baixaria (a MSI primeiro, senão a exe) e quem assina o
// instalador dela.
type EvergreenDescription struct {
	App, Application, Link               string
	Rows                                 []thirdparty.EvergreenRow
	Total                                int // as linhas da resposta, antes do filtro
	Picked                               *thirdparty.EvergreenInstaller
	PickNote                             string // por que nenhuma linha serve
	SignerOrg, SignerSubject, SignerNote string
}

// EvergreenFinder lê a lista de aplicativos do Evergreen; EvergreenDescriber, um aplicativo
// (cmd/server).
type (
	EvergreenFinder    func(ctx context.Context) ([]thirdparty.EvergreenApp, error)
	EvergreenDescriber func(ctx context.Context, app string, filter map[string]string) (EvergreenDescription, error)
)

// WithEvergreenSearch liga a aba "Do Evergreen" do Incluir programa (com WithCustomApps).
func WithEvergreenSearch(find EvergreenFinder, describe EvergreenDescriber) Option {
	return func(a *api) { a.egFind, a.egDescribe = find, describe }
}

type customApps struct {
	base     thirdparty.Manifest
	describe WingetDescriber
	sync     func(context.Context, thirdparty.App)
}

// customTimeout: a busca no winget (três arquivos pequenos e a lista de versões).
const customTimeout = 30 * time.Second

// customView é a página.
type customView struct {
	pageBase
	Rows   []customRow
	Form   customForm
	Upload bool // o formulário do instalador próprio (?proprio=1)
	Choco  bool // o formulário do Chocolatey (?chocolatey=1, ou a busca ?pacote=)
	Vendor bool // o formulário do site do fabricante (?fabricante=1, e a aba do Evergreen)
	// EgTab: a aba "Do Evergreen" (?evergreen=1, a busca ?egbusca= e o aplicativo ?egapp=): o
	// formulário do site do fabricante, preenchido pelo Evergreen.
	EgTab            bool
	CanFindEvergreen bool
	EgQuery          string
	EgMatches        []thirdparty.EvergreenApp
	FoundEvergreen   *EvergreenDescription
	Editing          string // o id do programa em edição ("" = novo)
	Found            *winget.Description
	Help             []winget.Help // os parâmetros do instalador no winget (na busca e em Editar com ?ajuda=1)
	Tips             map[string][]string
	Types            []string
	CanUse           bool // o painel pode incluir (o servidor tem o manifesto vivo)
	CanFind          bool // a busca no winget está ligada
	// FoundChoco: o pacote do Chocolatey achado na busca; CanFindChoco: a busca está ligada.
	FoundChoco   *ChocoDescription
	CanFindChoco bool
	// O programa que acabou de ser salvo: o botão para a página dele (baixar ou enviar o
	// instalador, aprovar).
	SavedHref, SavedName string
}

type customRow struct {
	ID, Name, Winget, Match, Updated, Href string
	Choco                                  string // o pacote do Chocolatey
	Upload                                 bool
	Vendor                                 bool // do site do fabricante
}

// customForm: os campos, como digitados.
type customForm struct {
	Name, Winget, Inventory, Mode, Publisher, Type, Signer, Unsigned, Processes string
	Chocolatey                                                                  string // o pacote do Chocolatey
	NoSignature                                                                 bool
	UninstallFirst                                                              bool   // remover a versão instalada antes de atualizar
	PerUser                                                                     bool   // instala no perfil do usuário, só pela Central
	NoVersion                                                                   bool   // o programa não informa a versão (se atualiza sozinho)
	Arguments                                                                   string // os argumentos no lugar dos do winget
	// O atalho na área de trabalho de todos os usuários.
	ShortName, ShortTarget, ShortIcon string
	// O site do fabricante: o link com {versao}, o arquivo de SHA-256 (opcional), o aplicativo
	// e o filtro no Evergreen (vazio: a versão manual) e o "baixar sozinho".
	Link, Checksum, Evergreen, Filter string
	Auto                              bool
}

// unquote desfaz o regexp.QuoteMeta (o painel monta a expressão; editar mostra o texto).
var quoted = regexp.MustCompile(`\\(.)`)

func unquote(s string) string { return quoted.ReplaceAllString(s, "$1") }

// formOf: o formulário de uma regra incluída.
func formOf(r thirdparty.App) customForm {
	f := customForm{Name: r.Name, Mode: thirdparty.NameEquals}
	m := strings.TrimPrefix(r.Match, "^")
	switch {
	case strings.HasSuffix(m, "( |$)"):
		f.Inventory, f.Mode = unquote(strings.TrimSuffix(m, "( |$)")), thirdparty.NamePrefix
	default:
		f.Inventory = unquote(strings.TrimSuffix(m, "$"))
	}
	if r.Publisher != "" {
		f.Publisher = unquote(strings.TrimSuffix(strings.TrimPrefix(r.Publisher, "^"), "$"))
	}
	if r.Install != nil {
		f.Winget, f.Type, f.Signer, f.Unsigned = r.Install.Winget, r.Install.Type, r.Install.Signer, r.Install.UnsignedReason
		f.Chocolatey = r.Install.Chocolatey
		f.Processes = strings.Join(r.Install.Processes, ", ")
		f.NoSignature = r.Install.Signer == ""
		f.UninstallFirst = r.Install.UninstallFirst
		f.PerUser = r.Install.PerUser
		f.NoVersion = r.Install.NoVersion
		f.Arguments = r.Install.Arguments
	}
	if r.Shortcut != nil {
		f.ShortName, f.ShortTarget, f.ShortIcon = r.Shortcut.Name, r.Shortcut.Target, r.Shortcut.Icon
	}
	return f
}

// input: o formulário enviado.
func customInput(r *http.Request) (customForm, thirdparty.CustomInput) {
	f := customForm{Name: strings.TrimSpace(r.PostFormValue("nome")), Winget: strings.TrimSpace(r.PostFormValue("winget")),
		Inventory: strings.TrimSpace(r.PostFormValue("inventario")), Mode: r.PostFormValue("modo"),
		Publisher: strings.TrimSpace(r.PostFormValue("fabricante")), Type: r.PostFormValue("tipo"),
		Signer: strings.TrimSpace(r.PostFormValue("assinante")), Unsigned: strings.TrimSpace(r.PostFormValue("sem_assinatura")),
		Processes: strings.TrimSpace(r.PostFormValue("processos")), NoSignature: r.PostFormValue("assinatura") == "nao",
		UninstallFirst: r.PostFormValue("remover_antes") == "1", PerUser: r.PostFormValue("por_usuario") == "1", NoVersion: r.PostFormValue("sem_versao") == "1", Arguments: strings.TrimSpace(r.PostFormValue("argumentos")),
		ShortName: strings.TrimSpace(r.PostFormValue("atalho_nome")), ShortTarget: strings.TrimSpace(r.PostFormValue("atalho_executavel")),
		ShortIcon: strings.TrimSpace(r.PostFormValue("atalho_icone")), Chocolatey: strings.TrimSpace(r.PostFormValue("chocolatey")),
		Link: strings.TrimSpace(r.PostFormValue("link")), Checksum: strings.TrimSpace(r.PostFormValue("somas")),
		Evergreen: strings.TrimSpace(r.PostFormValue("evergreen")), Filter: strings.TrimSpace(r.PostFormValue("evergreen_filtro")),
		Auto: r.PostFormValue("auto") == "1"}
	in := thirdparty.CustomInput{Name: f.Name, WingetID: f.Winget, InventoryName: f.Inventory, NameMode: f.Mode, Publisher: f.Publisher,
		InstallType: f.Type, Upload: r.PostFormValue("origem") == "proprio", UninstallFirst: f.UninstallFirst, PerUser: f.PerUser, NoVersion: f.NoVersion, Arguments: f.Arguments,
		ShortcutName: f.ShortName, ShortcutTarget: f.ShortTarget, ShortcutIcon: f.ShortIcon}
	switch r.PostFormValue("origem") {
	case "proprio":
		in.WingetID, f.Winget, f.Chocolatey = "", "", ""
	case "chocolatey":
		in.Chocolatey, in.WingetID, f.Winget = f.Chocolatey, "", ""
	case "fabricante":
		in.Vendor, in.Evergreen, in.WingetID, f.Winget, f.Chocolatey = true, f.Evergreen, "", "", ""
	default:
		f.Chocolatey = ""
	}
	if !in.Vendor {
		f.Link, f.Checksum, f.Evergreen, f.Filter, f.Auto = "", "", "", "", false
	}
	if f.NoSignature {
		in.UnsignedReason = f.Unsigned
	} else {
		in.Signer = thirdparty.SignerOrganization(f.Signer)
		f.Signer = in.Signer
	}
	for _, p := range strings.FieldsFunc(f.Processes, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' }) {
		if !slices.Contains(in.Processes, p) {
			in.Processes = append(in.Processes, p)
		}
	}
	return f, in
}

// customList: os programas incluídos, com a regra já conferida.
func (a *api) customList(ctx context.Context) ([]store.CustomApp, map[string]thirdparty.App, error) {
	list, err := a.store.CustomApps(ctx)
	if err != nil {
		return nil, nil, err
	}
	rules := map[string]thirdparty.App{}
	for _, c := range list {
		var app thirdparty.App
		if json.Unmarshal(c.Rule, &app) == nil {
			rules[c.ID] = app
		}
	}
	return list, rules, nil
}

// reloadRules troca o manifesto vivo: a base mais os programas do banco.
func (a *api) reloadRules(ctx context.Context) error {
	list, err := a.store.CustomApps(ctx)
	if err != nil {
		return err
	}
	raw := make([]json.RawMessage, 0, len(list))
	for _, c := range list {
		raw = append(raw, c.Rule)
	}
	all, errs := thirdparty.WithCustom(a.custom.base, raw)
	for _, e := range errs {
		a.logger.Warn("programa de terceiros incluído pelo painel fora do manifesto", "error", e)
	}
	tryOpen, err := a.store.TryOpenSettings(ctx)
	if err != nil {
		return err
	}
	a.tpManifest.Set(thirdparty.WithTryOpen(all, tryOpen))
	return nil
}

// customPage: GET /painel/patch/terceiros/incluir. A lista dos incluídos e o formulário;
// ?editar=ID abre um para editar; ?winget=ID busca o pacote e preenche.
func (a *api) customPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v := customView{pageBase: a.baseFor(r.Context(), s, "Incluir programa", "patch"), Types: append([]string{""}, wingetTypes...), Tips: winget.TypeTips}
	v.CanUse = a.custom != nil && a.tpManifest != nil
	v.Form.Mode = thirdparty.NameEquals
	if !v.CanUse {
		a.render(w, r, http.StatusOK, "terceiros-incluir", v)
		return
	}
	v.CanFind = a.custom.describe != nil
	v.CanFindChoco = a.chocoSearch != nil
	list, rules, err := a.customList(r.Context())
	if err != nil {
		a.internalError(w, r, "listar os programas incluídos", err)
		return
	}
	for _, c := range list {
		if rule := rules[c.ID]; !rule.ForMac() { // os dos Macs têm a página deles (macinclude.go)
			v.Rows = append(v.Rows, a.customRowOf(c, rule))
		}
	}
	q := r.URL.Query()
	v.Upload = q.Get("proprio") == "1"
	v.EgTab = !v.Upload && (q.Get("evergreen") == "1" || q.Has("egbusca") || q.Has("egapp"))
	v.CanFindEvergreen = a.egFind != nil && a.egDescribe != nil
	v.Vendor = !v.Upload && (q.Get("fabricante") == "1" || v.EgTab)
	v.Choco = !v.Upload && !v.Vendor && (q.Get("chocolatey") == "1" || q.Has("pacote"))
	switch {
	case v.Upload:
		v.Types = thirdparty.UploadTypes
		v.Form.Type = thirdparty.UploadTypes[0]
	case v.Choco, v.Vendor:
		v.Types = vendorTypes
		v.Form.Type = vendorTypes[0]
	}
	switch {
	case q.Get("editar") != "":
		if rule, ok := rules[q.Get("editar")]; ok {
			v.Editing, v.Form, v.Upload, v.Choco, v.Vendor = q.Get("editar"), formOf(rule), rule.Uploaded(), rule.FromChocolatey(), rule.FromVendor()
			switch {
			case v.Upload:
				v.Types = thirdparty.UploadTypes
			case v.Choco, v.Vendor:
				v.Types = vendorTypes
			}
			if v.Vendor {
				if err := a.vendorFormOf(r, rule, &v.Form); err != nil {
					a.internalError(w, r, "ler a fonte do instalador", err)
					return
				}
			}
			// ?ajuda=1: os parâmetros do instalador no winget, para escolher os argumentos.
			if q.Get("ajuda") == "1" && !v.Upload && v.CanFind && rule.Install != nil && rule.Install.Winget != "" {
				ctx, cancel := context.WithTimeout(r.Context(), customTimeout)
				defer cancel()
				d, err := a.custom.describe(ctx, rule.Install.Winget)
				if err != nil {
					v.Error = "Não deu para ler o pacote no winget-pkgs: " + err.Error()
				} else {
					v.Help = d.Help
				}
			}
		}
	case q.Get("egapp") != "" && v.CanFindEvergreen:
		a.evergreenFill(r.Context(), &v, strings.TrimSpace(q.Get("egapp")), q.Get("egfiltro"))
	case q.Get("egbusca") != "" && v.CanFindEvergreen:
		a.evergreenSearch(r.Context(), &v, strings.TrimSpace(q.Get("egbusca")))
	case q.Get("pacote") != "" && v.CanFindChoco:
		a.chocoFill(r.Context(), &v, strings.TrimSpace(q.Get("pacote")))
	case q.Get("winget") != "" && v.CanFind:
		id := strings.TrimSpace(q.Get("winget"))
		v.Form.Winget = id
		if !winget.ValidID(id) {
			v.Error = "O pacote do winget tem a forma Fabricante.Programa (ex.: VideoLAN.VLC). Procure em winget.run ou com \"winget search\"."
			break
		}
		ctx, cancel := context.WithTimeout(r.Context(), customTimeout)
		defer cancel()
		d, err := a.custom.describe(ctx, id)
		if err != nil {
			v.Error = "Não achei o pacote no winget-pkgs: " + err.Error()
			break
		}
		v.Found = &d
		v.Help = d.Help
		v.Form.Name = d.Name
		v.Form.Inventory, v.Form.Publisher = d.DisplayName, d.DisplayPublisher
		if v.Form.Inventory == "" {
			v.Form.Inventory = d.Name
			v.Form.Mode = thirdparty.NamePrefix // sem o nome declarado: o começo do nome do pacote
		}
		if v.Form.Publisher == "" {
			v.Form.Publisher = d.Publisher
		}
		if len(d.Types) > 0 {
			v.Form.Type = d.Types[0]
		}
		v.Form.UninstallFirst = d.UninstallPrevious
		switch {
		case d.UserScope && v.Form.Type == "nullsoft":
			// O instalador NSIS do Electron (Canva, BirdID...) instala para todos com /allusers.
			v.Form.Arguments = "/S /allusers"
		case d.UserScope:
			// Sem argumento conhecido que instale para todos: no perfil de quem pede, pela Central.
			v.Form.PerUser, v.Form.UninstallFirst = true, false
		}
		// Quem assina, lido do próprio instalador: o O= que o agente vai exigir.
		switch {
		case d.SignerOrg != "":
			v.Form.Signer, v.Form.NoSignature = d.SignerOrg, false
		case d.SignerNote == unsignedNote:
			v.Form.NoSignature, v.Form.Unsigned = true, "o fabricante publica o instalador sem assinatura (conferido pelo patchd no instalador do winget)"
		}
	}
	if id := q.Get("salvo"); id != "" {
		if rule := a.installRule(id); rule != nil {
			v.SavedHref, v.SavedName = tpProgramPath(id), rule.Name
		}
	}
	switch {
	case q.Has("salvo") && q.Get("chocolatey") == "1":
		v.Flash = "Programa salvo. Ele já vale no painel: abra-o (botão abaixo), baixe o instalador pelo Chocolatey em Instaladores guardados (ou ligue \"baixar sozinho\" na Fonte do instalador), aprove a versão e ofereça no autoatendimento (Configuração › Autoatendimento)."
	case q.Has("salvo") && q.Get("fabricante") == "1":
		v.Flash = "Programa salvo. Abra-o (botão abaixo) e baixe o instalador em Instaladores guardados: " +
			"com o Evergreen, a versão de referência chega sozinha (e, com \"baixar sozinho\", o instalador também); sem ele, digite a versão no Baixar. Depois aprove e ofereça no autoatendimento."
	case q.Has("salvo") && q.Get("proprio") == "1":
		v.Flash = "Programa salvo. Abra-o (botão abaixo) e envie o instalador (.msi ou .exe) com a versão; depois ofereça no autoatendimento (Configuração › Autoatendimento)."
	case q.Has("salvo"):
		v.Flash = "Programa salvo. Ele já vale no painel: abra-o (botão abaixo), baixe o instalador em Instaladores guardados, aprove a versão e ofereça no autoatendimento (Configuração › Autoatendimento)."
	case q.Has("excluido"):
		v.Flash = "Programa excluído. Os instaladores guardados continuam em disco até você apagá-los na página do programa (antes de excluir) ou com o package."
	}
	if e := q.Get("erro"); e != "" {
		v.Error = customErrors[e]
	}
	a.render(w, r, http.StatusOK, "terceiros-incluir", v)
}

// unsignedNote: o que a busca diz do instalador sem assinatura (cmd/server, wingetDescriber).
const unsignedNote = "o instalador não é assinado"

// wingetTypes: os tipos de instalador que o patchd instala, na ordem do formulário.
var wingetTypes = []string{"msi", "wix", "nullsoft", "inno", "burn", "exe"}

var customErrors = map[string]string{
	"em-uso": "O programa está em uso: tem versão aprovada, oferta no autoatendimento ou está num grupo da Padronização. " +
		"Revogue as aprovações, tire a oferta e tire dos grupos antes de excluir.",
	"nao-encontrado": "Esse programa não foi incluído pelo painel (os do manifesto não se excluem por aqui).",
}

// customSaveAction: POST /painel/patch/terceiros/incluir. Inclui ou, com "editar", troca.
func (a *api) customSaveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if a.custom == nil || a.tpManifest == nil {
		http.Redirect(w, r, "/painel/patch/terceiros/incluir", http.StatusSeeOther)
		return
	}
	f, in := customInput(r)
	editing := strings.TrimSpace(r.PostFormValue("editar"))
	if (in.Upload || in.Vendor) && editing != "" {
		in.ID = editing // o id do instalador próprio e do fabricante vem do nome de quando foi incluído
	}
	fail := func(msg string) {
		v := customView{pageBase: a.baseFor(r.Context(), s, "Incluir programa", "patch"), Form: f, Editing: editing, Upload: in.Upload,
			Choco: in.Chocolatey != "" || r.PostFormValue("origem") == "chocolatey", Vendor: in.Vendor, Types: append([]string{""}, wingetTypes...), CanUse: true,
			CanFind: a.custom.describe != nil, CanFindChoco: a.chocoSearch != nil}
		switch {
		case in.Upload:
			v.Types = thirdparty.UploadTypes
		case v.Choco, v.Vendor:
			v.Types = vendorTypes
		}
		v.Error = msg
		if list, rules, err := a.customList(r.Context()); err == nil {
			for _, c := range list {
				v.Rows = append(v.Rows, a.customRowOf(c, rules[c.ID]))
			}
		}
		a.render(w, r, http.StatusUnprocessableEntity, "terceiros-incluir", v)
	}
	if in.Signer == "" && in.UnsignedReason == "" {
		fail("Diga a organização que assina o instalador (O= do certificado, ex.: VideoLAN) ou, sem assinatura, por quê.")
		return
	}
	if in.Vendor {
		filter, err := thirdparty.ParseEvergreenFilter(f.Filter)
		if err != nil {
			fail(err.Error())
			return
		}
		if in.Evergreen == "" && len(filter) > 0 {
			fail("O filtro do Evergreen precisa do nome do aplicativo no Evergreen.")
			return
		}
		in.EvergreenFilter = filter
	}
	rule, err := thirdparty.BuildCustom(in)
	if err != nil {
		fail("A regra não passou na conferência: " + err.Error())
		return
	}
	// O site do fabricante: o link vai para a fonte do instalador do programa, conferido antes
	// de gravar qualquer coisa. Sem fonte automática da versão, não há o que baixar sozinho.
	// Sem o link e com o Evergreen, o link de cada versão é o que o Evergreen informa.
	var vendorSrc store.InstallerSource
	if rule.FromVendor() {
		vendorSrc = store.InstallerSource{AppID: rule.ID, Kind: store.SourceURL, URLTemplate: f.Link, Type: rule.Install.Type,
			Arguments: rule.Install.Arguments, ChecksumURL: f.Checksum, AutoFetch: f.Auto && !rule.ManualVersion(), UpdatedBy: s.Username}
		check := tpfetch.CheckVendor
		switch {
		case f.Link == "" && rule.ManualVersion():
			fail("Informe o link do instalador (com {versao}) ou o aplicativo do Evergreen, que dá a versão e o link.")
			return
		case f.Link == "":
			vendorSrc.Kind, vendorSrc.PackageID, vendorSrc.ChecksumURL = store.SourceEvergreen, in.Evergreen, ""
			vendorSrc.Filter = thirdparty.FormatEvergreenFilter(in.EvergreenFilter)
			check = tpfetch.CheckEvergreen
		}
		if err := check(vendorSrc, rule); err != nil {
			fail("O link do fabricante não passou na conferência: " + err.Error())
			return
		}
	}
	switch {
	case editing != "" && editing != rule.ID:
		fail("Para trocar o pacote (do winget ou do Chocolatey), exclua este programa e inclua o novo: o pacote define o programa.")
		return
	case editing != "" && a.customOrigin(r.Context(), editing) != customOriginOf(rule):
		fail("Um programa não muda de origem (winget, Chocolatey, site do fabricante, instalador próprio): exclua e inclua de novo.")
		return
	case editing == "" && a.custom.base.Has(rule.Key()) && rule.FromChocolatey():
		fail(fmt.Sprintf("O programa %s já está no manifesto do patchd: para baixar o instalador pelo Chocolatey, abra a página dele e escolha o pacote em Fonte do instalador.", rule.ID))
		return
	case editing == "" && a.custom.base.Has(rule.Key()):
		fail(fmt.Sprintf("O programa %s já está no manifesto do patchd: não precisa incluir.", rule.ID))
		return
	}
	list, _, err := a.customList(r.Context())
	if err != nil {
		a.internalError(w, r, "listar os programas incluídos", err)
		return
	}
	if editing == "" && slices.ContainsFunc(list, func(c store.CustomApp) bool { return c.ID == rule.ID }) {
		fail(fmt.Sprintf("O programa %s já foi incluído: edite-o na lista.", rule.ID))
		return
	}
	data, err := json.Marshal(rule)
	if err != nil {
		a.internalError(w, r, "guardar o programa", err)
		return
	}
	if err := a.store.SaveCustomApp(r.Context(), store.CustomApp{ID: rule.ID, Rule: data, UpdatedBy: s.Username}); err != nil {
		a.internalError(w, r, "guardar o programa", err)
		return
	}
	if rule.FromVendor() {
		if err := a.store.SaveInstallerSource(r.Context(), vendorSrc); err != nil {
			a.internalError(w, r, "guardar o link do fabricante", err)
			return
		}
	}
	if err := a.reloadRules(r.Context()); err != nil {
		a.internalError(w, r, "recarregar as regras", err)
		return
	}
	action := "terceiros.incluir"
	if editing != "" {
		action = "terceiros.editar"
	}
	sig := "assinatura " + rule.Install.Signer
	if rule.Install.Signer == "" {
		sig = "sem assinatura: " + rule.Install.UnsignedReason
	}
	origin := "winget " + rule.Install.Winget
	switch {
	case rule.Uploaded():
		origin = "instalador próprio " + rule.Install.Type
	case rule.FromChocolatey():
		origin = "Chocolatey " + rule.Install.Chocolatey + " " + rule.Install.Type
	case rule.FromVendor() && vendorSrc.Kind == store.SourceEvergreen:
		origin = fmt.Sprintf("site do fabricante pelo link do Evergreen %s (%s)", rule.Source, rule.Install.Type)
	case rule.FromVendor():
		origin = fmt.Sprintf("site do fabricante %s (%s), versão %s", vendorSrc.URLTemplate, rule.Install.Type, rule.Source)
	}
	detail := fmt.Sprintf("%s · %s · nome %q (%s) · %s", rule.Name, origin, f.Inventory, f.Mode, sig)
	if sc := rule.Shortcut; sc != nil {
		detail += fmt.Sprintf(" · atalho %q → %s", sc.Name, sc.Target)
	}
	a.audit(r, s, action, rule.ID, detail)
	a.logger.Info("programa de terceiros incluído pelo painel", "app", rule.ID, "origem", origin, "username", s.Username,
		"request_id", RequestID(r.Context()))
	if a.custom.sync != nil && !rule.Uploaded() {
		base := context.WithoutCancel(r.Context())
		safego.Go(a.logger, "versão de referência", func() { a.custom.sync(base, rule) }) // já
	}
	q := url.Values{"salvo": {rule.ID}}
	switch {
	case rule.Uploaded():
		q.Set("proprio", "1")
	case rule.FromChocolatey():
		q.Set("chocolatey", "1")
	case rule.FromVendor():
		q.Set("fabricante", "1")
	}
	http.Redirect(w, r, "/painel/patch/terceiros/incluir?"+q.Encode(), http.StatusSeeOther)
}

// customDeleteAction: POST /painel/patch/terceiros/incluidos/excluir. Recusa o programa em uso
// (versão aprovada, oferta no autoatendimento, grupo da Padronização): cada um é uma decisão
// registrada, desfeita primeiro.
func (a *api) customDeleteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	back := "/painel/patch/terceiros/incluir"
	id := strings.TrimSpace(r.PostFormValue("id"))
	if a.custom == nil || a.tpManifest == nil {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if strings.Contains(id, "/") { // "figma/macos": os dos Macs saem pela página deles, que confere se estão em uso lá
		http.Redirect(w, r, back+"?erro=nao-encontrado", http.StatusSeeOther)
		return
	}
	inUse, err := a.customInUse(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "conferir o uso do programa", err)
		return
	}
	if inUse {
		http.Redirect(w, r, back+"?erro=em-uso", http.StatusSeeOther)
		return
	}
	ok, err := a.store.DeleteCustomApp(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "excluir o programa", err)
		return
	}
	if !ok {
		http.Redirect(w, r, back+"?erro=nao-encontrado", http.StatusSeeOther)
		return
	}
	if err := a.reloadRules(r.Context()); err != nil {
		a.internalError(w, r, "recarregar as regras", err)
		return
	}
	a.audit(r, s, "terceiros.excluir_programa", id, "programa incluído pelo painel")
	http.Redirect(w, r, back+"?excluido="+url.QueryEscape(id), http.StatusSeeOther)
}

// customInUse: o programa tem versão aprovada, oferta no autoatendimento ou está num grupo da
// Padronização.
func (a *api) customInUse(ctx context.Context, id string) (bool, error) {
	approvals, err := a.store.ThirdPartyApprovals(ctx)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(approvals, func(x store.ThirdPartyApproval) bool { return x.AppID == id }) {
		return true, nil
	}
	offers, err := a.store.SelfServiceOffers(ctx)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(offers, func(o store.SelfServiceOffer) bool { return o.AppID == id }) {
		return true, nil
	}
	policies, err := a.store.StandardizationPolicies(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(policies, func(p store.StandardizationPolicy) bool { return slices.Contains(p.Apps, id) }), nil
}

// customRowOf: a linha da lista dos incluídos.
func (a *api) customRowOf(c store.CustomApp, rule thirdparty.App) customRow {
	row := customRow{ID: c.ID, Name: rule.Name, Match: formOf(rule).Inventory, Href: tpProgramPath(c.ID),
		Updated: a.stamp(c.UpdatedAt) + " · " + c.UpdatedBy, Upload: rule.Uploaded(), Vendor: rule.FromVendor()}
	if rule.Install != nil {
		row.Winget, row.Choco = rule.Install.Winget, rule.Install.Chocolatey
	}
	return row
}

// customOrigin: de onde vem o instalador do programa incluído (id): winget, chocolatey ou
// proprio ("" se não achar).
func (a *api) customOrigin(ctx context.Context, id string) string {
	_, rules, err := a.customList(ctx)
	if err != nil {
		return ""
	}
	return customOriginOf(rules[id])
}

func customOriginOf(r thirdparty.App) string {
	switch {
	case r.Uploaded():
		return "proprio"
	case r.FromChocolatey():
		return "chocolatey"
	case r.FromVendor():
		return "fabricante"
	}
	return "winget"
}

// vendorFormOf: na edição do programa do fabricante, o link e o resto da fonte do instalador
// e o Evergreen da regra.
func (a *api) vendorFormOf(r *http.Request, rule thirdparty.App, f *customForm) error {
	src, _, err := a.installerSource(r, rule.ID)
	if err != nil {
		return err
	}
	if src.Kind == store.SourceURL {
		f.Link, f.Checksum, f.Auto = src.URLTemplate, src.ChecksumURL, src.AutoFetch
	}
	if rule.Source != nil && rule.Source.Type == thirdparty.SourceEvergreen {
		f.Evergreen, f.Filter = rule.Source.ID, thirdparty.FormatEvergreenFilter(rule.Source.Filter)
	}
	if src.Kind == store.SourceEvergreen {
		f.Auto = src.AutoFetch
	}
	return nil
}

// egMaxMatches: quantos aplicativos a busca do Evergreen mostra.
const egMaxMatches = 30

// evergreenSearch: a busca "Do Evergreen" pelo nome: a lista de aplicativos que casam; o de
// nome igual (ou o único) já preenche o formulário. Sem a lista (a API fora), tenta o nome
// digitado como o do aplicativo.
func (a *api) evergreenSearch(ctx context.Context, v *customView, q string) {
	v.EgQuery = q
	ctx, cancel := context.WithTimeout(ctx, customTimeout)
	defer cancel()
	apps, err := a.egFind(ctx)
	if err != nil {
		if thirdparty.ValidEvergreenApp(q) {
			a.evergreenFill(ctx, v, q, "")
			return
		}
		v.Error = "Não deu para ler a lista de aplicativos do Evergreen: " + err.Error()
		return
	}
	v.EgMatches = thirdparty.FindEvergreenApps(apps, q, egMaxMatches)
	switch {
	case len(v.EgMatches) == 0:
		v.Error = "Nenhum aplicativo do Evergreen com " + q + " no nome. No PowerShell: Find-EvergreenApp -Name \"" + q + "\"."
	case len(v.EgMatches) == 1 || strings.EqualFold(v.EgMatches[0].Name, q):
		a.evergreenFill(ctx, v, v.EgMatches[0].Name, "")
	}
}

// evergreenFill: o aplicativo do Evergreen preenche o formulário do site do fabricante: o
// nome, o aplicativo e o filtro, o tipo (pela linha escolhida), o "baixar sozinho" e quem
// assina. O link fica vazio: o de cada versão é o que o Evergreen informa.
func (a *api) evergreenFill(ctx context.Context, v *customView, app, rawFilter string) {
	v.Form.Evergreen, v.Form.Filter = app, strings.TrimSpace(rawFilter)
	filter, err := thirdparty.ParseEvergreenFilter(rawFilter)
	if err != nil {
		v.Error = err.Error()
		return
	}
	v.Form.Filter = thirdparty.FormatEvergreenFilter(filter)
	ctx, cancel := context.WithTimeout(ctx, customTimeout)
	defer cancel()
	d, err := a.egDescribe(ctx, app, filter)
	if err != nil {
		v.Error = "Não deu para ler o aplicativo no Evergreen: " + err.Error()
		return
	}
	v.FoundEvergreen = &d
	v.Form.Name = cmp.Or(d.Application, d.App)
	v.Form.Inventory, v.Form.Mode = v.Form.Name, thirdparty.NamePrefix
	v.Form.Auto = true
	if p := d.Picked; p != nil {
		v.Form.Type = "exe"
		if p.Type == "msi" {
			v.Form.Type = "msi"
		}
	}
	switch {
	case d.SignerOrg != "":
		v.Form.Signer, v.Form.NoSignature = d.SignerOrg, false
	case d.SignerNote == unsignedNote && d.Picked != nil && d.Picked.SHA256 != "":
		v.Form.NoSignature, v.Form.Unsigned = true, "o fabricante publica o instalador sem assinatura; o Evergreen informa o SHA-256 de cada versão"
	}
}

// chocoFill: a busca "Do Chocolatey" preenche o formulário com o pacote.
func (a *api) chocoFill(ctx context.Context, v *customView, id string) {
	v.Form.Chocolatey = id
	if !choco.ValidID(id) {
		v.Error = "O pacote do Chocolatey é o id do endereço community.chocolatey.org/packages/id (ex.: firefox, adobereader, notepadplusplus)."
		return
	}
	ctx, cancel := context.WithTimeout(ctx, customTimeout)
	defer cancel()
	d, err := a.chocoSearch(ctx, id)
	if err != nil {
		v.Error = "Não deu para usar o pacote do Chocolatey: " + err.Error()
		return
	}
	v.FoundChoco = &d
	v.Form.Name = cmp.Or(d.Title, id)
	v.Form.Inventory, v.Form.Mode = d.DisplayName, thirdparty.NameEquals
	switch {
	case d.DisplayName == "":
		v.Form.Inventory, v.Form.Mode = v.Form.Name, thirdparty.NamePrefix // sem o softwareName: o começo do nome
	case d.Prefix:
		v.Form.Mode = thirdparty.NamePrefix
	}
	if slices.Contains(vendorTypes, d.Type) {
		v.Form.Type = d.Type
	}
	v.Form.Arguments = d.Arguments
	switch {
	case d.SignerOrg != "":
		v.Form.Signer, v.Form.NoSignature = d.SignerOrg, false
	case d.SignerNote == unsignedNote:
		v.Form.NoSignature, v.Form.Unsigned = true, "o fabricante publica o instalador sem assinatura (conferido pelo patchd no link do pacote do Chocolatey)"
	}
}

// isCustom: o programa foi incluído pelo painel (a página do programa mostra editar e excluir).
func (a *api) isCustom(id string) bool {
	return a.custom != nil && a.tpManifest != nil && !a.custom.base.Has(id+"/windows") && a.tpManifest.Get().Has(id+"/windows")
}
