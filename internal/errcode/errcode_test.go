package errcode

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/wuerr"
)

func dicionario(t testing.TB) *dictionary {
	t.Helper()
	d, err := parse(table)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDicionarioBemEscrito(t *testing.T) {
	d := dicionario(t)
	total := 0
	for secao, l := range d.byNumber {
		if len(l) == 0 && secao != inBrowser {
			t.Errorf("seção %s vazia", secao)
		}
	}
	for _, s := range All() {
		for _, e := range s.List {
			total++
			for _, x := range []string{e.Means, e.Do, e.You} {
				if x == "" {
					continue
				}
				if fim := x[len(x)-1:]; !strings.Contains(".?!)", fim) || strings.Contains(x, "  ") || strings.HasPrefix(x, " ") {
					t.Errorf("%s %s: %q", s.ID, e.Code, x)
				}
			}
			if len([]rune(e.Means)) > 160 || len([]rune(e.You)) > 200 {
				t.Errorf("%s %s: comprido demais para quem lê com pressa", s.ID, e.Code)
			}
			if e.Fix != "" {
				if _, ok := jobs.QuickFixByID(e.Fix); !ok {
					t.Errorf("%s %s: correção %q", s.ID, e.Code, e.Fix)
				}
			}
			if e.Code == "" || !e.Known || e.Where == "" {
				t.Errorf("%s: %+v", s.ID, e)
			}
		}
	}
	if total < 300 {
		t.Errorf("só %d códigos", total)
	}
	for _, ruim := range []string{"[inventada]\n", "[windows]\n1 | a | b\n", "1 | a | b | c | d\n", "[windows]\nx | a | b. | c. |\n", "[windows]\n1 | a | b. | c. |\n0x1 | a | b. | c. |\n", "[windows]\n1 | a | | c. |\n", "[windows]\n1 | a | b. | c. $nada |\n"} {
		if _, err := parse(ruim); err == nil {
			t.Errorf("aceitou %q", ruim)
		}
	}
	if d, err := parse("[windows]\r\n5 | X | negou. | veja. $dns | tente.\r\n"); err != nil || d.byNumber[inWindows][5].You != "tente." || d.byNumber[inWindows][5].Fix != jobs.QuickFixDNS {
		t.Errorf("com \\r\\n: %v", err)
	}
}

// Os nomes oficiais do Windows, contra a lista que o golang.org/x/sys gera dos cabeçalhos da Microsoft.
func TestNomesOficiais(t *testing.T) {
	cmd := exec.Command("go", "list", "-f", "{{.Dir}}", "golang.org/x/sys/windows")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOFLAGS=-mod=mod")
	dir, err := cmd.Output()
	if err != nil {
		t.Skipf("sem o go list: %v", err)
	}
	f, err := os.Open(filepath.Join(strings.TrimSpace(string(dir)), "zerrors_windows.go"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	valor := map[string]uint64{}
	linha := regexp.MustCompile(`^\s+([A-Z][A-Za-z0-9_]+)\s+\S+\s*=\s*(0x[0-9A-Fa-f]+|\d+)\s*$`)
	for s := bufio.NewScanner(f); s.Scan(); {
		if m := linha.FindStringSubmatch(s.Text()); m != nil {
			valor[m[1]], _ = strconv.ParseUint(m[2], 0, 64)
		}
	}
	if len(valor) < 5000 {
		t.Fatalf("só %d nomes: o arquivo mudou de formato", len(valor))
	}
	conferidos := 0
	for secao, l := range dicionario(t).byNumber {
		if secao == inHTTP || secao == inEvent || secao == inVPN || secao == inStop { // outras listas
			continue
		}
		for v, e := range l {
			certo, ok := valor[e.Name]
			if !ok {
				continue
			}
			conferidos++
			if uint64(v) != certo && (v>>16 != 0x8007 || uint64(v&0xffff) != certo) {
				t.Errorf("%s %s: %s é %d (0x%08X)", secao, e.Code, e.Name, certo, certo)
			}
		}
	}
	if conferidos < 190 {
		t.Errorf("só %d nomes conferidos", conferidos)
	}
}

func TestMesmosNomesDoWindowsUpdate(t *testing.T) {
	for v, e := range dicionario(t).byNumber[inUpdate] {
		if n := wuerr.Name(v); n != "" && n != e.Name {
			t.Errorf("%s: %s aqui, %s no wuerr", e.Code, e.Name, n)
		}
	}
}

func TestProcura(t *testing.T) {
	resumo := func(texto string) string {
		var out []string
		for _, e := range Lookup(texto) {
			s := e.Code + "@" + e.Where
			if !e.Known {
				s += "?"
			}
			out = append(out, s)
		}
		return strings.Join(out, " | ")
	}
	for texto, quer := range map[string]string{
		"0x80070005": "0x80070005@Windows",
		"Falha na instalação: erro 1603 (0x643)": "1603@Ao instalar um programa",
		"Operation failed with error 0x0000011b": "0x0000011B@Ao imprimir ou adicionar impressora",
		"0x0000007e ao imprimir":                 "0x0000007E@Ao imprimir ou adicionar impressora | 0x0000007E@Tela azul",
		"tela azul 0x0000007e":                   "0x0000007E@Tela azul | 0x0000007E@Ao imprimir ou adicionar impressora",
		"80070005":                               "0x80070005@Windows",
		"-2147024891":                            "0x80070005@Windows",
		"2147942405":                             "0x80070005@Windows",
		"net::ERR_CERT_DATE_INVALID":             "ERR_CERT_DATE_INVALID@Navegador",
		"err_name_not_resolved":                  "ERR_NAME_NOT_RESOLVED@Navegador",
		"CRITICAL_PROCESS_DIED":                  "0x000000EF@Tela azul",
		"erro 809 na VPN":                        "809@VPN",
		"evento 41 (Kernel-Power)":               "evento 41@Visualizador de Eventos",
		"a página deu 503":                       "HTTP 503@Resposta de um site",
		"o site deu erro 500":                    "HTTP 500@Resposta de um site",
		"0x80240022":                             "0x80240022@Windows Update",
		"0x80249999":                             "0x80249999@Windows Update?",
		"0x8007FFFE":                             "0x8007FFFE@Windows?",
		"0x12345678":                             "0x12345678@Windows?",
		"0xC004F074":                             "0xC004F074@Ativação do Windows e do Office",
		"0xc000006d":                             "0xC000006D@Ao entrar no computador ou na rede",
		"0x8010006C":                             "0x8010006C@Certificado digital e token",
		"0x80072f8f":                             "0x80072F8F@Windows Update",
		"3010":                                   "3010@Ao instalar um programa",
		"sem código nenhum":                      "",
		"":                                       "",
		"telefone 6533334444":                    "",
		"99999999999999999999":                   "",
		"0x1234567890":                           "",
	} {
		if g := resumo(texto); g != quer && !strings.HasPrefix(g, quer+" | ") || quer == "" && g != "" {
			t.Errorf("%q: %q, quero %q", texto, g, quer)
		}
	}
	if e := Lookup("0x8007FFFE")[0]; !strings.Contains(e.Means, "nº 65534 do Windows") {
		t.Errorf("de que família: %+v", e)
	}
	if e := Lookup("ERR_CERT_DATE_INVALID")[0]; e.Fix != jobs.QuickFixClock || strings.Contains(e.Do, "$") {
		t.Errorf("a correção: %+v", e)
	}
	if n := len(Lookup(strings.Repeat("1603 5 32 53 67 86 112 1326 1909 ", 20))); n != maxFound {
		t.Errorf("sem limite: %d", n)
	}
}

func TestPareceUmCodigo(t *testing.T) {
	for texto, quer := range map[string][2]bool{ // sem dúvida; fala de um
		"0x80070005": {true, true}, "ERR_CONNECTION_RESET": {true, true}, "erro 1603": {false, true}, "1603": {false, true}, "Código: 691": {false, true}, "evento 6008": {false, true},
		"SALA_900001": {false, false}, "SALA-900001": {false, false}, "o wi-fi cai 2 vezes por dia": {false, false}, "a impressora do 3º andar": {false, false}, "12": {false, false}, "": {false, false}} {
		if g := [2]bool{Looks(texto), Mentions(texto)}; g != quer {
			t.Errorf("%q: %v, quero %v", texto, g, quer)
		}
	}
}

func FuzzLookup(f *testing.F) {
	for _, v := range []string{"0x80070005", "erro -2147024891", "ERR_X_Y", "evento 41", "0000011b", "80070005 0x5 1603", "\xff0x5"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v string) {
		l := Lookup(v)
		if len(l) > maxFound {
			t.Fatal("sem limite")
		}
		for _, e := range l {
			if e.Code == "" || e.Means == "" || e.Do == "" || strings.Contains(e.Means, "%!") {
				t.Errorf("%q: %+v", v, e)
			}
		}
		_ = Mentions(v)
	})
}

// O código no resultado de uma tarefa, para a tela oferecer a explicação.
func TestCodigoNoResultado(t *testing.T) {
	for texto, quer := range map[string]string{
		"o instalador terminou com o código 1603":                   "1603",
		"código 3010 (rebootRequired) em 12s; assinatura conferida": "3010",
		"código de saída 1618 em 2s":                                "1618",
		"exit status 1612":                                          "1612",
		"NetUserSetInfo: erro 2245":                                 "2245",
		"busca no WUA: Search: HRESULT 0x80244007":                  "0x80244007",
		"0x8024001E WU_E_SERVICE_STOP":                              "0x8024001E",
		"Tela azul 0x00000133 (driver ou disco travado)":            "0x00000133",
		"0x80240fff e depois 0x80070005":                            "0x80070005", // o primeiro conhecido
		// Sem dúvida nenhuma, ou nada: um link errado confunde mais do que ajuda.
		"código 0 em 3s": "", "exit status 1": "", "exit status 100": "", "código 5": "", "erro ao baixar 1603 arquivos": "", "1603 arquivos em 1618 ms": "", "código 99999": "",
		"0x5": "", "0xDEADBEEF": "", "": "", "código 99999999999999999999": "",
	} {
		if g := In(texto); g != quer {
			t.Errorf("%q: %q, quero %q", texto, g, quer)
		}
	}
}

func TestMensagemDoWindowsArrumada(t *testing.T) {
	for cru, quer := range map[string]string{
		"Acesso negado.\r\n": "Acesso negado.", "{Acesso negado}\r\nO processo pediu\r\nacesso.\r\n": "O processo pediu acesso.", "O arquivo %1 não existe.\r\n": "",
		"A instrução em 0x%p falhou.": "", "100 % ocupado.": "100 % ocupado.", "": "", "{x}": "{x}",
	} {
		if g := tidy(cru); g != quer {
			t.Errorf("%q: %q, quero %q", cru, g, quer)
		}
	}
}

// O texto vem colado de qualquer tela, e o resultado das tarefas, de qualquer programa: nunca quebra, e o código que
// uma página oferece explicar tem explicação.
func FuzzTextoColado(f *testing.F) {
	for _, s := range []string{"", "0x80070005", "erro 1603 ao instalar", "ERR_NAME_NOT_RESOLVED", "código -2147024891 (0x80070005)", "exit status 3221225477", "0X8007 0005 80070005 é ação\x00", "0x1", "evento 7 no disco", "18446744073709551616 0xfffffffff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		l := Lookup(text)
		if len(l) > maxFound {
			t.Fatalf("%d achados", len(l))
		}
		vistos := map[string]bool{}
		for _, e := range l {
			if k := e.Where + "|" + e.Code; e.Code == "" || e.Where == "" || e.Means == "" || e.Do == "" || vistos[k] {
				t.Fatalf("%+v", e)
			} else {
				vistos[k] = true
			}
		}
		if c := In(text); c != "" && !slices.ContainsFunc(Lookup(c), func(e Entry) bool { return e.Known && e.Code == c }) {
			t.Fatalf("o link leva a nada: %q", c)
		}
		if s := tidy(text); s != tidy(s) && !strings.HasPrefix(s, "{") {
			t.Fatalf("arrumar de novo muda: %q", s)
		}
		_ = System(uint32(len(text)))
	})
}
