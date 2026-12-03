package api_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Programas duplicados: a lista, a página do programa (o que fica, o que sai e por que não) e a
// remoção pelas marcadas ou por todas, conferindo a contagem; o pedido em aberto não se repete.
func TestProgramasDuplicadosPeloPainel(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv))
	ctx := context.Background()
	const chave = `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\`
	java := func(update, code string) protocol.Software {
		return protocol.Software{Name: "Java 8 Update " + update + " (64-bit)", Version: "8.0." + update + "0.1", Publisher: "Oracle Corporation",
			Scope: "machine", Arch: "x64", Uninstall: "msi", ProductCode: code, Source: chave + code}
	}
	const velho, novo = "{26A24AE4-039D-4CA4-87B4-2F64180351F0}", "{26A24AE4-039D-4CA4-87B4-2F64180361F0}"
	for _, m := range []struct{ id, host string }{{"aaaaaaaa-0001", "pc-novo"}, {"bbbbbbbb-0002", "pc-antigo"}} {
		_, _ = st.SaveInventory(ctx, m.id, protocol.InventoryReport{SchemaVersion: 1, Hash: m.id,
			OS:       protocol.OSInfo{Family: "windows", ID: "windows", Name: "Windows 11", Hostname: m.host},
			Software: []protocol.Software{java("351", velho), java("361", novo)}})
	}
	// Só o agente da primeira remove programas.
	if err := st.SetMachineCapabilities(ctx, "aaaaaaaa-0001", []string{protocol.CapabilityJobs, protocol.CapabilityUninstall}); err != nil {
		t.Fatal(err)
	}
	b := pagina(h, "GET", "/painel/inventario/duplicados", sessaoTeste, nil).Body.String()
	for _, quer := range []string{"› Programas duplicados", ">Java 8</a>", "<td>Oracle Corporation</td>", "<td>64 bits</td>",
		"8.0.3610.1 &#43; 8.0.3510.1 (2)", `class="ativa" aria-current="page">Programas duplicados</a>`} {
		if !strings.Contains(b, quer) {
			t.Errorf("lista: faltou %q", quer)
		}
	}
	prog := "/painel/inventario/duplicado?" + url.Values{"so": {"windows"}, "nome": {"java 8"}, "fab": {"Oracle Corporation"}, "arq": {"64 bits"}}.Encode()
	b = pagina(h, "GET", prog, sessaoAdmin, nil).Body.String()
	for _, quer := range []string{"Java 8 <span class=\"muted\">› duplicado</span>", "1 removível(is) pelo patchd agora", ">pc-novo</a>", ">pc-antigo</a>",
		`value="aaaaaaaa-0001|` + chave + velho + `" form="dup-marcadas" checked`, "fica: o agente desta máquina ainda não remove programas",
		"Remover as 1 instalação(ões) antiga(s) em todas as máquinas"} {
		if !strings.Contains(b, quer) {
			t.Errorf("página: faltou %q", quer)
		}
	}
	if strings.Contains(pagina(h, "GET", prog, sessaoTeste, nil).Body.String(), "dup-marcadas") {
		t.Error("leitura vê o formulário de remoção")
	}
	remove := func(f url.Values) string {
		t.Helper()
		f.Set("so", "windows")
		f.Set("nome", "java 8")
		f.Set("fab", "Oracle Corporation")
		f.Set("arq", "64 bits")
		return local(pagina(h, "POST", "/painel/inventario/duplicado/remover", sessaoAdmin, f))
	}
	if l := remove(url.Values{"modo": {"todas"}, "n": {"7"}}); !strings.Contains(l, "erro=") || !strings.Contains(l, "mudou") {
		t.Errorf("contagem diferente: %s", l)
	}
	if l := remove(url.Values{"modo": {"marcadas"}, "e": {"bbbbbbbb-0002|" + chave + velho}}); !strings.Contains(l, "erro=") {
		t.Errorf("marcada que não pode sair: %s", l)
	}
	if l := remove(url.Values{"modo": {"marcadas"}, "e": {"aaaaaaaa-0001|" + chave + novo}}); !strings.Contains(l, "erro=") {
		t.Errorf("a que fica não sai: %s", l)
	}
	if l := remove(url.Values{"modo": {"todas"}, "n": {"1"}}); !strings.Contains(l, "criados=1&puladas=0") {
		t.Fatalf("todas: %s", l)
	}
	js, _ := st.Jobs(ctx, "aaaaaaaa-0001", 5)
	if len(js) != 1 || js[0].Type != jobs.TypeUninstall {
		t.Fatalf("jobs: %+v", js)
	}
	open, _ := st.OpenJobPayloads(ctx, jobs.TypeUninstall)
	var j jobs.Job
	_ = json.Unmarshal([]byte(open["aaaaaaaa-0001"][0]), &j)
	if p, err := jobs.ParseUninstallParams(j.Params); err != nil || p.Key != chave+velho || p.ProductCode != velho {
		t.Errorf("o job remove a versão antiga: %+v %v", p, err)
	}
	// Pedida, ela não sai de novo.
	b = pagina(h, "GET", prog, sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "remoção já pedida, aguardando a máquina") || strings.Contains(b, "dup-marcadas") {
		t.Error("o pedido em aberto")
	}
	if l := remove(url.Values{"modo": {"marcadas"}, "e": {"aaaaaaaa-0001|" + chave + velho}}); !strings.Contains(l, "erro=") {
		t.Errorf("pedido repetido: %s", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "programa.remover_duplicados"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "1 remoção(ões) pedida(s)") {
		t.Errorf("auditoria: %+v", ev)
	}
}
