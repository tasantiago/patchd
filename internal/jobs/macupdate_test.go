package jobs

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestMacUpdateParams(t *testing.T) {
	ini, fim := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC), time.Date(2026, 12, 24, 5, 0, 0, 0, time.UTC)
	bom := MacUpdateParams{Updates: []MacUpdate{{Label: "macOS Tahoe 26.7.5-25G450", Version: "26.7.5"}, {Label: "Command Line Tools for Xcode 26.6-26.6"}},
		Start: &ini, AloneUntil: &fim, Deadline: &fim}
	envelope := base64.StdEncoding.EncodeToString(make([]byte, 80))
	bom.MacAuthority = MacAuthority{Account: "suporte", Password: envelope, BoxKey: "0123456789ab"}
	raw, _ := json.Marshal(bom)
	if p, err := ParseMacUpdateParams(raw); err != nil || p.MacAuthority != bom.MacAuthority || strings.Join(p.Labels(), "|") != "macOS Tahoe 26.7.5-25G450|Command Line Tools for Xcode 26.6-26.6" {
		t.Fatalf("%+v %v", p, err)
	}
	for nome, ruim := range map[string]string{
		"nada":                `{"updates":[]}`,
		"opção":               `{"updates":[{"label":"--all"}]}`,
		"opção curta":         `{"updates":[{"label":"-a"}]}`,
		"vazio":               `{"updates":[{"label":""}]}`,
		"espaço no fim":       `{"updates":[{"label":"macOS 26 "}]}`,
		"quebra de linha":     `{"updates":[{"label":"macOS\n26"}]}`,
		"aspas":               `{"updates":[{"label":"macOS \"26\""}]}`,
		"repetida":            `{"updates":[{"label":"Safari-1"},{"label":"Safari-1"}]}`,
		"versão":              `{"updates":[{"label":"Safari-1","version":"1;2"}]}`,
		"campo novo":          `{"updates":[{"label":"Safari-1"}],"force":true}`,
		"janela ao avesso":    `{"updates":[{"label":"Safari-1"}],"start":"2026-12-24T05:00:00Z","alone_until":"2026-12-24T01:00:00Z"}`,
		"prazo sem hora":      `{"updates":[{"label":"Safari-1"}],"deadline":"0001-01-01T00:00:00Z"}`,
		"onze":                `{"updates":[` + strings.TrimSuffix(strings.Repeat(`{"label":"x"},`, 11), ",") + `]}`,
		"não é uma lista":     `{"updates":"tudo"}`,
		"rótulo longo demais": `{"updates":[{"label":"` + strings.Repeat("a", 201) + `"}]}`,
		"conta sem a senha":   `{"updates":[{"label":"Safari-1"}],"alone_until":"2026-12-24T05:00:00Z","account":"suporte"}`,
		"senha sem a conta":   `{"updates":[{"label":"Safari-1"}],"alone_until":"2026-12-24T05:00:00Z","password":"` + envelope + `","box_key":"0123456789ab"}`,
		"conta sem a hora":    `{"updates":[{"label":"Safari-1"}],"account":"suporte","password":"` + envelope + `","box_key":"0123456789ab"}`,
		"conta do sistema":    `{"updates":[{"label":"Safari-1"}],"alone_until":"2026-12-24T05:00:00Z","account":"root","password":"` + envelope + `","box_key":"0123456789ab"}`,
		"senha aberta":        `{"updates":[{"label":"Safari-1"}],"alone_until":"2026-12-24T05:00:00Z","account":"suporte","password":"abCD-2efg","box_key":"0123456789ab"}`,
		"caixa":               `{"updates":[{"label":"Safari-1"}],"alone_until":"2026-12-24T05:00:00Z","account":"suporte","password":"` + envelope + `","box_key":"x"}`,
	} {
		if _, err := ParseMacUpdateParams([]byte(ruim)); err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
}

func buscaDoMac(itens ...protocol.MissingUpdate) protocol.PatchScanReport {
	return protocol.PatchScanReport{Scans: []protocol.ScanResult{{Source: "softwareupdate", Missing: append([]protocol.MissingUpdate{}, itens...)}}}
}

// O que a aprovação deixa ir: a versão que a Apple oferece leva as correções das anteriores, mas não passa
// na frente de uma correção dela mesma que ninguém aprovou.
func TestMacUpdatesPelaAprovacao(t *testing.T) {
	sistema := protocol.MissingUpdate{ID: "macOS Tahoe 26.7.5-25G450", Title: "macOS Tahoe 26.7.5", Package: "macOS", FixedVersion: "26.7.5", Classification: "update", RestartRequired: true}
	golden := protocol.MissingUpdate{ID: "macOS 27.3.1-26C91", Title: "macOS 27.3.1", Package: "macOS", FixedVersion: "27.3.1", Classification: "upgrade", RestartRequired: true}
	safari := protocol.MissingUpdate{ID: "Safari27.3.1TahoeAuto-27.3.1", Title: "Safari", Package: "Safari", FixedVersion: "27.3.1", Classification: "update"}
	cve := func(v ...string) (out []protocol.PendingItem) {
		for _, x := range v {
			out = append(out, protocol.PendingItem{ID: "CVE-" + x, FixedIn: x})
		}
		return out
	}
	for _, c := range []struct {
		nome               string
		aprovadas, esperam []protocol.PendingItem
		vai                bool
	}{
		{"aprovada nela mesma", cve("26.7.5"), nil, true},
		{"aprovada numa anterior", cve("26.7.4"), nil, true},
		{"aprovada nela, com outra esperando", cve("26.7.5"), cve("26.7.5"), true},
		{"aprovada numa anterior, e ela corrige o que ninguém aprovou", cve("26.7.4"), cve("26.7.5"), false},
		{"nada aprovado", nil, cve("26.7.4", "26.7.5"), false},
		{"sem CVE nenhuma no catálogo", nil, nil, false},
		{"só uma versão mais nova aprovada", cve("26.7.6"), nil, false},
	} {
		lista, skip := MacUpdatesAll(buscaDoMac(safari, sistema, golden), c.aprovadas, c.esperam)
		if c.vai && (len(lista) != 1 || lista[0] != (MacUpdate{Label: sistema.ID, Version: "26.7.5"}) || skip != "") {
			t.Errorf("%s: %+v %q", c.nome, lista, skip)
		}
		if !c.vai && (len(lista) != 0 || skip != MacSkipApproval) {
			t.Errorf("%s: %+v %q", c.nome, lista, skip)
		}
	}
	// O que não é o sistema só vai com o clique de alguém; a troca de versão principal, nunca.
	if MacUpdateFor(safari, nil, nil, true) != "" || MacUpdateFor(safari, nil, nil, false) == "" {
		t.Error("Safari")
	}
	if MacUpdateFor(golden, cve("27.3.1"), nil, true) != MacSkipUpgrade {
		t.Error("a troca de versão principal passou")
	}
	estranho := sistema
	estranho.ID = "--install-rosetta"
	if MacUpdateFor(estranho, cve("26.7.5"), nil, true) != MacSkipLabel {
		t.Error("rótulo que vira opção")
	}
	for quer, rep := range map[string]protocol.PatchScanReport{
		"sem busca do macOS":                {Scans: []protocol.ScanResult{{Source: "apt"}}},
		"busca do macOS falhando":           {Scans: []protocol.ScanResult{{Source: "softwareupdate", Error: "x"}}},
		"sem atualização da Apple na busca": buscaDoMac(),
	} {
		if lista, skip := MacUpdatesAll(rep, cve("26.7.5"), nil); lista != nil || skip != quer {
			t.Errorf("%s: %+v %q", quer, lista, skip)
		}
	}
}
