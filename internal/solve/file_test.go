package solve

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/lostfile"
)

func TestNaoAchoUmArquivo(t *testing.T) {
	h := func(n int) time.Time { return agora.Add(-time.Duration(n) * time.Hour) }
	lixo := lostfile.File{Kind: lostfile.Trash, Name: "Ata.docx", Folder: "Documentos › 2026", At: h(20)}
	aberto := lostfile.File{Kind: lostfile.Opened, Name: "Relatório.docx", Folder: "Documentos", Path: `C:\Users\ana\Documents\Relatório.docx`, At: h(1)}
	sumiu := lostfile.File{Kind: lostfile.Opened, Name: "Velho.docx", Folder: "Downloads", At: h(24 * 20), Gone: true}
	email := lostfile.File{Kind: lostfile.Opened, Name: "Anexo.docx", Folder: `C:\Users\ana\AppData\Local\Microsoft\Windows\INetCache\Content.Outlook\AB12`, Path: `C:\x\Anexo.docx`, At: h(1), Temp: true}
	sem := lostfile.File{Kind: lostfile.Draft, Name: "Rascunho.asd", Folder: "AppData", Path: `C:\y\Rascunho.asd`, At: h(3)}
	res := func(l ...lostfile.File) *lostfile.Result {
		return &lostfile.Result{Files: l, TrashOK: true, OpenedOK: true}
	}
	pelo := func(l ...lostfile.File) *lostfile.Result {
		r := res(l...)
		r.Searched = true
		return r
	}
	parou := pelo()
	parou.Stopped = true
	parouCom := pelo(aberto)
	parouCom.Stopped = true
	semLixeira := pelo()
	semLixeira.TrashOK = false
	pen := lostfile.File{Kind: lostfile.Opened, Name: "Fotos.zip", Folder: `E:\`, At: h(2), Away: true}
	semLista := func(l ...lostfile.File) *lostfile.Result { return &lostfile.Result{Files: l, TrashOK: true} }
	confere(t, File, []caso{
		{nome: "o que é recente", e: Evidence{Files: res(sem, lixo, aberto, sumiu)}, estado: OK, cabeca: "O que você abriu, apagou ou deixou sem salvar há pouco", tem: []string{"Recuperar Documentos Não Salvos", "pasta da rede", "OneDrive"}},
		{nome: "um só, pelo nome", e: Evidence{Files: pelo(aberto), FileWords: "relat"}, estado: OK, cabeca: "Achei um arquivo"},
		{nome: "vários", e: Evidence{Files: pelo(aberto, lixo), FileWords: "a"}, estado: OK, cabeca: "Achei 2 arquivos"},
		{nome: "de dentro do e-mail", e: Evidence{Files: res(aberto, email)}, estado: Warn, cabeca: "de dentro do e-mail", tem: []string{"copie o arquivo para Documentos"}},
		{nome: "nada com esse nome", e: Evidence{Files: pelo(), FileWords: "x"}, estado: Warn, cabeca: "Nada com esse nome na Lixeira, nas suas pastas nem nos últimos abertos"},
		{nome: "nada, e a Lixeira não abriu", e: Evidence{Files: semLixeira, FileWords: "x"}, estado: Warn, cabeca: "Nada com esse nome nas suas pastas nem nos últimos abertos", tem: []string{"nao-sei: Não deu para olhar a Lixeira"}},
		{nome: "nada recente", e: Evidence{Files: res()}, estado: Unknown, cabeca: "Nada foi aberto nem apagado há pouco"},
		{nome: "nada, e a lista dos abertos está desligada", e: Evidence{Files: semLista()}, estado: Unknown, cabeca: "Nada foi apagado há pouco, e este computador não guarda o que foi aberto", tem: []string{"escreva um pedaço do nome"}},
		{nome: "só a Lixeira, e a lista está desligada", e: Evidence{Files: semLista(lixo)}, estado: OK, cabeca: "há pouco", tem: []string{"nao-sei: Este computador não guarda a lista"}},
		{nome: "pelo nome, a lista desligada não interessa", e: Evidence{Files: semLista(lixo), FileWords: "ata"}, estado: OK, cabeca: "Achei um arquivo", naoTem: []string{"não guarda a lista"}},
		{nome: "o prazo acabou", e: Evidence{Files: parou, FileWords: "x"}, estado: Warn, cabeca: "Não achei no tempo", naoTem: []string{"Nada com esse nome"}},
		{nome: "o prazo acabou, com um achado", e: Evidence{Files: parouCom, FileWords: "x"}, estado: OK, cabeca: "Achei um arquivo", tem: []string{"nao-sei: A busca parou antes do fim"}},
		{nome: "no Mac", e: Evidence{OS: "darwin", Files: &lostfile.Result{}, FileWords: "x"}, estado: Unknown, cabeca: "a Central não olha os seus arquivos", tem: []string{"⌘+Espaço"}, naoTem: []string{"Nada com esse nome", "Lixeira na Área de Trabalho"}},
		{nome: "sem leitura", e: Evidence{OS: "linux"}, estado: Unknown, cabeca: "não olha os seus arquivos", tem: []string{"Documentos recentes"}},
	})
	r := Judge(File, Evidence{Now: agora, Loc: agora.Location(), OS: "windows", FileWords: "relat", Files: pelo(sem, lixo, email, aberto, pen, sumiu)})
	var tela []string
	for _, g := range r.Files {
		tela = append(tela, "# "+g.Title+" ["+g.Act+"]")
		for _, x := range g.Rows {
			tela = append(tela, x.Name+" | "+x.Where+" | "+x.Act)
		}
	}
	quer := `# Guardados pelo programa, sem você salvar []
Rascunho.asd | Guardado hoje às 06:41 | mostrar:C:\y\Rascunho.asd
# Na Lixeira [lixeira]
Ata.docx | Documentos › 2026 · apagado ontem às 13:41 | 
# Abertos há pouco []
Anexo.docx | Numa pasta temporária, que o computador limpa · aberto hoje às 08:41 | mostrar:C:\x\Anexo.docx
Relatório.docx | Documentos · aberto hoje às 08:41 | mostrar:C:\Users\ana\Documents\Relatório.docx
Fotos.zip | E:\ · aberto hoje às 07:41. O disco em que ele estava (pen drive ou pasta da rede) não está ligado agora | 
Velho.docx | Downloads · aberto em 03/12. Não está mais aí: foi movido, mudou de nome ou foi apagado | `
	if g := strings.Join(tela, "\n"); g != quer {
		t.Errorf("tem:\n%s\n\nquero:\n%s", g, quer)
	}
	// O chamado leva quantos são, e não o nome dos arquivos da pessoa.
	s := r.Text(agora.Location())
	if !strings.Contains(s, "Não acho um arquivo: “relat”") || !strings.Contains(s, "- Arquivos achados: 1 rascunho não salvo, 1 na Lixeira, 4 abertos há pouco\n") || strings.Contains(s, "Ata") || strings.Contains(s, "Anexo") || strings.Contains(s, "ana") {
		t.Error(s)
	}
	for act, quer := range map[string]bool{`mostrar:C:\y\Rascunho.asd`: true, "lixeira": true, `mostrar:C:\Windows\System32`: false, "": false, "encerrar:excel.exe": false} {
		if r.Offers(act) != quer {
			t.Errorf("%q", act)
		}
	}
	var nada *Report
	if nada.Offers("lixeira") {
		t.Error("sem resultado")
	}
	if s := Judge(File, Evidence{Now: agora, Files: pelo(), FileWords: "x"}).Text(time.UTC); !strings.Contains(s, "- Arquivos achados: nenhum\n") {
		t.Error(s)
	}
	for texto, id := range map[string]string{"apaguei um documento sem querer": File, "não acho a planilha": File, "a pasta da rede sumiu": Folder, "salvei e não sei onde": File} {
		if l := Find(texto); len(l) == 0 || l[0].ID != id {
			t.Errorf("%q: %+v", texto, l)
		}
	}
}
