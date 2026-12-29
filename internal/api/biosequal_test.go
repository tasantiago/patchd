package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
)

// TestBIOSDosIguais (docs/bios-config.md, seção 12): leva a BIOS de um computador aos do mesmo modelo, só no que foi marcado, sem o que tem risco alto, sem outro modelo, sem
// quem tem senha fora da guarda, e com conferência, motivo e trilha.
func TestBIOSDosIguais(t *testing.T) {
	ctx := context.Background()
	guardaPriv, _ := machinebox.Generate()
	_, jobPriv, _ := jobs.GenerateKey()
	caixaPriv, _ := machinebox.Generate()
	caixaPub, _ := machinebox.Public(caixaPriv)
	h, st, _ := ambientePaginas(t, api.WithBIOSEscrow(guardaPriv), api.WithJobKey(jobPriv))
	enum := func(name, value string, possible ...string) protocol.BIOSSetting {
		return protocol.BIOSSetting{Name: name, Value: value, Kind: protocol.BIOSKindEnum, Possible: possible}
	}
	lig := []string{"Disable", "Enable"}
	maquina := func(id, nome, modelo string, senha bool, settings ...protocol.BIOSSetting) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "iguais" + id, OS: protocol.OSInfo{Family: "windows", Hostname: nome},
			Hardware: &protocol.Hardware{Sources: []string{}, Manufacturer: "HP", Model: modelo, Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &senha, Settings: settings}}}); err != nil {
			t.Fatal(err)
		}
		e := estadoTeste()
		e.BoxKey = machinebox.EncodePublic(caixaPub)
		if err := st.SaveHostState(ctx, id, e, "192.0.2.1"); err != nil {
			t.Fatal(err)
		}
	}
	const a, b, c, d, f, g = "60ef97e4-0001", "bbbbbbbb-000b", "cccccccc-000c", "dddddddd-000d", "eeeeeeee-000e", "ffffffff-000f"
	const mod = "HP ProDesk 400 G5"
	maquina(a, "pc-modelo", mod, false, enum("Fast Boot", "Disable", lig...), enum("USB Storage Boot", "Disable", lig...), enum("NumLock on at boot", "Enable", lig...), enum("Secure Boot", "Enable", lig...))
	maquina(b, "pc-b", mod, false, enum("Fast Boot", "Enable", lig...), enum("USB Storage Boot", "Enable", lig...), enum("NumLock on at boot", "Enable", lig...), enum("Secure Boot", "Disable", lig...))
	maquina(c, "pc-c", mod, true, enum("Fast Boot", "Enable", lig...), enum("USB Storage Boot", "Disable", lig...))
	maquina(d, "pc-outro", "HP EliteDesk 800 G9", false, enum("Fast Boot", "Enable", lig...))
	maquina(f, "pc-f", mod, false, enum("Fast Boot", "Disable", lig...), enum("USB Storage Boot", "Disable", lig...))
	maquina(g, "pc-sem", mod, false, enum("Fast Boot", "Enable", "Enable")) // não aceita o valor
	base := "/painel/maquinas/" + a + "/bios/iguais"

	if r := pagina(h, "GET", base, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("leitura vê a página: %d", r.Code)
	}
	if r := pagina(h, "GET", "/painel/maquinas/99999999-0009/bios/iguais", sessaoAdmin, nil); r.Code != http.StatusNotFound {
		t.Errorf("máquina que não existe: %d", r.Code)
	}
	if pg := pagina(h, "GET", "/painel/maquinas/"+a+"?aba=bios", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, base) {
		t.Error("a aba BIOS não leva à página")
	}
	boot, usb := biosconfig.Norm("Fast Boot"), biosconfig.Norm("USB Storage Boot")
	pg := pagina(h, "GET", base, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"4 computadores iguais", `value="` + boot + `"`, `value="` + usb + `"`, "Ligado, em 3", "Ligado, em 1"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("tela: faltou %q", quer)
		}
	}
	for _, nao := range []string{biosconfig.Norm("Secure Boot"), "pc-outro", `id="conferencia"`} {
		if strings.Contains(pg, nao) {
			t.Errorf("tela: não devia ter %q", nao)
		}
	}
	confere := func(q url.Values) (string, string) {
		t.Helper()
		pg := pagina(h, "GET", base+"?"+q.Encode(), sessaoAdmin, nil).Body.String()
		if m := listaDoLote.FindStringSubmatch(pg); m != nil {
			return pg, m[1]
		}
		return pg, ""
	}
	tudo := url.Values{"cfg": {boot, usb, biosconfig.Norm("Secure Boot"), "inventada"}, "limite": {"50"}}
	pg, lista := confere(tudo)
	if !strings.Contains(pg, "Aplicar em 1<") || !strings.Contains(pg, "1 fica de fora agora") || !strings.Contains(pg, "pc-c: ") || strings.Contains(pg, "pc-sem") {
		t.Errorf("conferência: só o pc-b recebe, e o pc-c fica de fora com o motivo")
	}
	envia := func(q url.Values, lista, motivo string) string {
		t.Helper()
		g := url.Values{"lista": {lista}, "motivo": {motivo}, "cfg": q["cfg"], "limite": q["limite"]}
		return local(pagina(h, "POST", base, sessaoAdmin, g))
	}
	for why, l := range map[string]string{"motivo": envia(tudo, lista, ""), "mudou": envia(tudo, strings.Repeat("0", 32), "chamado 4900"), "vazio": envia(url.Values{}, lista, "chamado 4900")} {
		if !strings.Contains(l, "erro="+why) {
			t.Errorf("recusa %s: %s", why, l)
		}
	}
	if jl, _ := st.Jobs(ctx, b, 1); len(jl) != 0 {
		t.Fatal("uma recusa criou job")
	}
	if l := local(pagina(h, "POST", base, sessaoTeste, url.Values{"cfg": {boot}, "lista": {lista}, "motivo": {"chamado 4900"}})); l != "" {
		t.Errorf("leitura envia: %s", l)
	}
	if l := envia(tudo, lista, "chamado 4900"); l != base+"?feitas=1&puladas=0" {
		t.Fatalf("envio: %s", l)
	}
	jl, _ := st.Jobs(ctx, b, 1)
	if len(jl) != 1 || jl[0].Type != jobs.TypeBIOSSettings {
		t.Fatalf("job do pc-b: %+v", jl)
	}
	full, _, _ := st.JobForMachine(ctx, b, jl[0].ID)
	var payload jobs.Job
	_ = json.Unmarshal([]byte(full.Payload), &payload)
	p, err := jobs.ParseBIOSSettingsParams(payload.Params)
	if err != nil || len(p.Changes) != 2 || p.Changes[0].Value != "Disable" || p.Changes[1].Value != "Disable" {
		t.Errorf("o que foi no job: %v %+v", err, p.Changes)
	}
	for _, id := range []string{a, c, d, f, g} {
		if jl, _ := st.Jobs(ctx, id, 1); len(jl) != 0 {
			t.Errorf("%s recebeu job", id)
		}
	}
	// Com o job a caminho, não entra de novo.
	if pg, lista := confere(tudo); lista != "" || !strings.Contains(pg, "pc-b: ") {
		t.Error("o pc-b entrou de novo com o job aberto")
	}
	if pg := pagina(h, "GET", "/painel/maquinas/"+d+"/bios/iguais", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "Nenhum outro deste modelo") {
		t.Error("um computador sem iguais")
	}
	if pg := pagina(h, "GET", "/painel/configuracao?aba=auditoria", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "BIOS dos iguais ajustada à de um computador") {
		t.Error("a trilha não mostra o lote")
	}
}
