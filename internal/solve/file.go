package solve

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/lostfile"
)

// FileGroup é uma lista de arquivos do resultado. Fica na tela: o chamado leva só quantos são.
type FileGroup struct {
	Title, Hint, Act string // Act: o botão da lista inteira
	Rows             []FileRow
}

// FileRow é um arquivo.
type FileRow struct{ Name, Where, Act string }

var fileGroups = []struct {
	kind        lostfile.Kind
	title, hint string
	verb        string // "aberto", para a hora
	one, many   string // no chamado
}{
	{lostfile.Draft, "Guardados pelo programa, sem você salvar", "", "guardado", "rascunho não salvo", "rascunhos não salvos"},
	{lostfile.Trash, "Na Lixeira", "Clique no arquivo com o botão direito e escolha Restaurar: ele volta para a pasta de onde saiu.", "apagado", "na Lixeira", "na Lixeira"},
	{lostfile.Opened, "Abertos há pouco", "", "aberto", "aberto há pouco", "abertos há pouco"},
	{lostfile.Found, "Nas suas pastas", "", "gravado", "nas pastas da pessoa", "nas pastas da pessoa"},
}

// file: o arquivo que a pessoa não acha. O resultado são as listas; aqui se diz o que elas querem dizer.
func (j *judge) file(r *Report) (fine string, try []string) {
	f, asked := j.Files, j.FileWords != ""
	if asked {
		r.About = "“" + j.FileWords + "”"
	}
	if f == nil || !f.TrashOK && !f.OpenedOK && !f.Searched && len(f.Files) == 0 {
		j.add(Unknown, "Neste computador, a Central não olha os seus arquivos", "O próprio sistema acha: veja como abaixo.")
		return "", j.fileTips()
	}
	temp := false
	for _, g := range fileGroups {
		out := FileGroup{Title: g.title, Hint: g.hint}
		if g.kind == lostfile.Draft {
			if out.Hint = "Abra pelo próprio programa: no Word ou no Excel, Arquivo › Informações › Gerenciar Documento."; j.OS != "windows" {
				out.Hint = "São as cópias de segurança do LibreOffice: abra com ele."
			}
		}
		for _, x := range f.Files {
			if x.Kind != g.kind {
				continue
			}
			row := FileRow{Name: x.Name, Where: x.Folder + " · " + g.verb + " " + dayOf(x.At, j.Now, j.Loc)}
			switch {
			case x.Kind == lostfile.Draft: // a pasta é do programa, e não diz nada a ela
				row.Where = "Guardado " + dayOf(x.At, j.Now, j.Loc)
			case x.Away:
				row.Where += ". O disco em que ele estava (pen drive ou pasta da rede) não está ligado agora"
			case x.Gone:
				row.Where += ". Não está mais aí: foi movido, mudou de nome ou foi apagado"
			case x.Temp:
				temp = true
				row.Where = "Numa pasta temporária, que o computador limpa · aberto " + dayOf(x.At, j.Now, j.Loc)
			}
			if x.Path != "" {
				row.Act = ActShow + ":" + x.Path
			}
			out.Rows = append(out.Rows, row)
		}
		if n := len(out.Rows); n > 0 {
			if g.kind == lostfile.Trash {
				out.Act = ActTrash
			}
			r.Files = append(r.Files, out)
			label := g.many
			if n == 1 {
				label = g.one
			}
			r.found = append(r.found, fmt.Sprintf("%d %s", n, label))
		}
	}
	if temp {
		j.add(Warn, "Um arquivo foi aberto de dentro do e-mail ou do navegador", "O que você mudou nele ficou numa pasta temporária, e some. Abra a pasta e copie o arquivo para Documentos antes de qualquer outra coisa.")
	}
	switch n := len(f.Files); {
	case n == 0 && f.Stopped:
		j.add(Warn, "Não achei no tempo que a busca teve: são muitos arquivos", "Escreva mais um pedaço do nome, e procure de novo.")
	case n == 0 && asked:
		var looked []string
		for where, ok := range map[string]bool{"nas suas pastas": f.Searched, "nos últimos abertos": f.OpenedOK, "na Lixeira": f.TrashOK} {
			if ok {
				looked = append(looked, where)
			}
		}
		slices.Sort(looked)
		where := looked[len(looked)-1]
		if n := len(looked) - 1; n > 0 {
			where = strings.Join(looked[:n], ", ") + " nem " + where
		}
		j.add(Warn, "Nada com esse nome "+where, "Tente só um pedaço do nome, sem o final (.docx, .pdf).")
	case n == 0 && f.OpenedOK:
		j.add(Unknown, "Nada foi aberto nem apagado há pouco neste computador", "Volte e escreva um pedaço do nome, para procurar nas suas pastas.")
	case n == 0:
		j.add(Unknown, "Nada foi apagado há pouco, e este computador não guarda o que foi aberto", "Volte e escreva um pedaço do nome, para procurar nas suas pastas.")
	case !asked:
		fine = "O que você abriu, apagou ou deixou sem salvar há pouco"
	case n == 1:
		fine = "Achei um arquivo"
	default:
		fine = fmt.Sprintf("Achei %d arquivos", n)
	}
	if f.Stopped && len(f.Files) > 0 {
		j.add(Unknown, "A busca parou antes do fim: são muitos arquivos", "Se não é nenhum destes, escreva mais um pedaço do nome.")
	}
	if !f.TrashOK {
		j.add(Unknown, "Não deu para olhar a Lixeira", "Abra a Lixeira na Área de Trabalho e procure por lá.")
	}
	if !f.OpenedOK && !asked && len(f.Files) > 0 {
		j.add(Unknown, "Este computador não guarda a lista dos últimos arquivos abertos", "Volte e escreva um pedaço do nome, para procurar nas suas pastas.")
	}
	return fine, j.fileTips()
}

func (j *judge) fileTips() []string {
	tips := []string{
		"Era numa pasta da rede? O que se apaga lá não passa pela Lixeira. Abra um chamado ainda hoje, com o nome do arquivo, a pasta e quando o viu pela última vez: a TI recupera da cópia de segurança enquanto ela existe.",
		"Estava no OneDrive ou no SharePoint? A Lixeira deles fica na página, e não neste computador.",
	}
	switch j.OS {
	case "darwin":
		return append([]string{"Aperte ⌘+Espaço e digite um pedaço do nome: o Mac procura em tudo.", "No menu da maçã, veja Itens Recentes. No Word e no Excel, Arquivo › Abrir Recente."}, tips...)
	case "windows":
		return append([]string{
			"Fechou sem salvar? No Word ou no Excel: Arquivo › Informações › Gerenciar Documento › Recuperar Documentos Não Salvos.",
			"Salvou por cima do que não devia? Clique na pasta com o botão direito e veja se há Restaurar versões anteriores.",
		}, tips...)
	}
	return append([]string{"No programa em que o fez, veja Arquivo › Documentos recentes."}, tips...)
}

// dayOf: "hoje às 09:12", "ontem às 17:40", "em 03/12".
func dayOf(at, now time.Time, loc *time.Location) string {
	at, now = at.In(loc), now.In(loc)
	const day = "02/01/2006"
	switch at.Format(day) {
	case now.Format(day):
		return "hoje às " + at.Format("15:04")
	case now.AddDate(0, 0, -1).Format(day):
		return "ontem às " + at.Format("15:04")
	}
	if at.Year() == now.Year() {
		return "em " + at.Format("02/01")
	}
	return "em " + at.Format(day)
}

// filesText: o que o chamado leva da busca. O nome dos arquivos achados é da pessoa, e não vai.
func (r Report) filesText() string {
	if r.Symptom != File {
		return ""
	}
	if len(r.found) == 0 {
		return "- Arquivos achados: nenhum\n"
	}
	return "- Arquivos achados: " + strings.Join(r.found, ", ") + "\n"
}
