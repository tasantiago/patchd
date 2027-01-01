package api

import (
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/devclass"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O que é cada endereço da rede (docs/vizinhos.md): o palpite de internal/devclass, ou a
// etiqueta que o admin pôs. Impressoras, equipamentos de rede, câmeras, telefones e celulares
// saem da conta "para instalar".

const maxLabelNote = 80

// deviceInfo: o tipo de um endereço, para as telas da Descoberta.
type deviceInfo struct {
	Kind                                    devclass.Kind
	KindLabel, Vendor, Detail, Confidence   string
	Reasons                                 []string
	Installable, Manual                     bool
	LabelKey, LabelNote, LabelBy, LabelKind string // a etiqueta manual; sem ela, LabelKey e LabelKind são a chave e o palpite, para o formulário
}

// labelKey: a chave da etiqueta (o MAC, que segue o equipamento; sem MAC, o IP).
func labelKey(mac, ip string) string {
	if mac != "" {
		return "mac:" + strings.ToLower(mac)
	}
	return "ip:" + ip
}

// validLabelKey confere a chave que volta do formulário.
func validLabelKey(k string) bool {
	switch {
	case strings.HasPrefix(k, "mac:"):
		return devclass.Prefix(k[4:]) != "" && len(k) == 4+17 && k == strings.ToLower(k)
	case strings.HasPrefix(k, "ip:"):
		a, err := netip.ParseAddr(k[3:])
		return err == nil && a.Is4()
	}
	return false
}

// classify: o palpite e, por cima, a etiqueta.
func classify(in devclass.Input, ip string, labels map[string]store.DeviceLabel) deviceInfo {
	r := devclass.Classify(in)
	d := deviceInfo{Kind: r.Kind, KindLabel: r.Label(), Vendor: r.Vendor, Detail: r.Detail, Confidence: r.Confidence, Reasons: r.Reasons,
		Installable: r.Installable(), LabelKey: labelKey(strings.ToLower(in.MAC), ip), LabelKind: string(r.Kind)}
	if l, ok := labels[d.LabelKey]; ok && devclass.Valid(devclass.Kind(l.Kind)) {
		d.Kind, d.Manual = devclass.Kind(l.Kind), true
		d.KindLabel, d.Installable = devclass.Label(d.Kind), devclass.Installable(d.Kind)
		d.LabelNote, d.LabelBy, d.LabelKind = l.Note, l.SetBy, l.Kind
	}
	return d
}

// neighborInput: o vizinho, como o classificador quer.
func neighborInput(n protocol.Neighbor) devclass.Input {
	in := devclass.Input{MAC: n.MAC, Name: n.Name, Ports: n.Ports}
	if n.Ping != nil {
		in.TTL = n.Ping.OnTTL
	}
	if d := n.Detail; d != nil {
		in.Banners, in.Services, in.Model, in.NetBIOS = d.Banners, d.Services, d.Model, d.NetBIOS
	}
	return in
}

// parsePorts: as portas do texto da descoberta do servidor ("445, 3389").
func parsePorts(s string) []int {
	var out []int
	for _, f := range strings.Split(s, ",") {
		if p, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// installOS: o sistema para os comandos de instalação (descoberta.InstallHints).
func installOS(k devclass.Kind, ports []int) string {
	switch k {
	case devclass.Windows:
		return "windows"
	case devclass.Linux, devclass.Mac:
		return "ssh"
	}
	return protocol.GuessOS(ports)
}

// kindChoice: um tipo no formulário da etiqueta e no filtro.
type kindChoice struct{ Value, Label string }

func kindChoices() []kindChoice {
	out := make([]kindChoice, 0, len(devclass.Kinds))
	for _, k := range devclass.Kinds {
		if k != devclass.Unknown {
			out = append(out, kindChoice{string(k), devclass.Label(k)})
		}
	}
	return out
}

// deviceLabelAction: POST /painel/descoberta/etiqueta (chave, tipo, nota; remover=1 apaga). Só
// admin, auditado.
func (a *api) deviceLabelAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	key, kind := r.PostFormValue("chave"), r.PostFormValue("tipo")
	note := strings.Join(strings.Fields(r.PostFormValue("nota")), " ")
	back := r.PostFormValue("volta")
	if !strings.HasPrefix(back, "/painel/descoberta") || strings.ContainsAny(back, "\r\n") {
		back = "/painel/descoberta"
	}
	ret := func(q string) {
		u, _ := url.Parse(back)
		v := u.Query()
		v.Set("etiqueta", q)
		u.RawQuery = v.Encode()
		u.Fragment = "resultados"
		http.Redirect(w, r, u.String(), http.StatusSeeOther)
	}
	if !validLabelKey(key) {
		ret("erro")
		return
	}
	if r.PostFormValue("remover") == "1" {
		found, err := a.store.DeleteDeviceLabel(r.Context(), key)
		if err != nil {
			a.internalError(w, r, "apagar a etiqueta", err)
			return
		}
		if found {
			a.audit(r, s, "descoberta.etiqueta_remover", key, "")
		}
		ret("removida")
		return
	}
	if !devclass.Valid(devclass.Kind(kind)) || kind == "" || utf8.RuneCountInString(note) > maxLabelNote {
		ret("erro")
		return
	}
	if err := a.store.SetDeviceLabel(r.Context(), store.DeviceLabel{Key: key, Kind: kind, Note: note, SetBy: s.Username, SetAt: a.now()}); err != nil {
		a.internalError(w, r, "gravar a etiqueta", err)
		return
	}
	a.audit(r, s, "descoberta.etiqueta", key, devclass.Label(devclass.Kind(kind))+noteSuffix(note))
	ret("gravada")
}

func noteSuffix(n string) string {
	if n == "" {
		return ""
	}
	return " · " + n
}
