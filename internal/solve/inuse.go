package solve

import (
	"strings"

	"github.com/tasantiago/patchd/internal/inuse"
)

// maxBusy: de quantos arquivos se conta o que foi achado. Os mais novos vêm antes.
const maxBusy = 5

// baseName: o nome do arquivo, venha o caminho de que sistema vier.
func baseName(path string) string { return path[strings.LastIndexAny(path, `\/`)+1:] }

// busy: o arquivo que só abre para leitura. Ou alguém está com ele, ou a conta só pode ler, ou ele está marcado.
func (j *judge) busy() (fine string, try []string) {
	try = []string{
		"É outro arquivo? Abra-o uma vez, mesmo que só para leitura, e confira de novo aqui.",
		"Só precisa consultar? Escolha Somente leitura. Precisa mudar já? Use Arquivo › Salvar como, com outro nome, e junte depois.",
		"Duas pessoas mexem nele sempre? Pergunte à TI se dá para guardá-lo num lugar em que as duas editam juntas.",
	}
	if !j.InUseOK {
		j.add(Unknown, "Neste computador, a Central não vê os arquivos que você abriu", "Quando o programa diz “bloqueado para edição por”, é o nome de quem está com o arquivo.")
		return "", try
	}
	var web, silent []string
	n, seen := 0, 0
	for _, f := range j.InUse {
		name := baseName(f.Path)
		switch {
		case f.Silent:
			silent = append(silent, name)
			continue
		case f.Gone:
			continue
		}
		seen++
		if n < maxBusy && j.holds(f, name) {
			n++
			continue
		}
		if f.Web {
			web = append(web, name)
		}
	}
	if len(web) > 0 {
		j.add(OK, "Veio da internet ou do e-mail: "+list(web[:min(len(web), 3)]), "O Office abre protegido, com uma faixa amarela no alto. Confia em quem mandou? Clique em Habilitar Edição.")
	}
	if len(silent) > 0 {
		j.add(Unknown, "Não deu para conferir "+list(silent[:min(len(silent), 3)]), "Fica numa pasta da rede? Confira também "+other(Folder)+".")
	}
	switch {
	case len(j.InUse) == 0:
		return "Você não abriu nenhum arquivo há pouco", try
	case seen == 0 && len(silent) > 0:
		return "", try
	case seen == 0:
		return "Os últimos arquivos que você abriu não estão mais onde estavam", append([]string{"Não sabe para onde ele foi? Confira " + other(File) + "."}, try...)
	case len(silent) > 0:
		return "Os outros que você abriu há pouco estão livres para mudar", try
	}
	return "Os últimos arquivos que você abriu estão livres para mudar", try
}

// holds diz o que impede de mudar um arquivo; falso: nada.
func (j *judge) holds(f inuse.File, name string) bool {
	m := f.Mark
	since := ""
	if m != nil && !m.At.IsZero() {
		since = " desde " + clockOf(m.At, j.Now, j.Loc)
	}
	var c *Check
	switch {
	case m != nil && m.Mine && len(f.Programs) == 0 && !f.Locked:
		c = j.add(Warn, name+" ficou marcado como aberto por você"+since, "O programa deve ter fechado sozinho. Abra o arquivo mesmo assim; se ele disser que está em uso por você, reinicie o computador e tente de novo.")
	case m != nil && m.Mine:
		c = j.add(Warn, name+" já está aberto por você"+since, "Procure a janela dele, neste computador ou em outro em que você entrou. Não achou? Reinicie: o programa pode ter ficado aberto sem janela.")
	case m != nil:
		c = j.add(Bad, name+" está com "+m.Who()+since, "Peça a essa pessoa que o feche. Enquanto isso, dá para ler, ou salvar uma cópia com outro nome.")
		if m.Host != "" {
			c.Note = "no computador " + m.Host
		}
	case f.Locked && len(f.Programs) > 0:
		c = j.add(Bad, name+" está aberto neste computador, em "+list(f.Programs), "Feche-o nesse programa. Não acha a janela? Reinicie o computador.")
	case f.Locked:
		c = j.add(Bad, name+" está em uso, e o arquivo não diz por quem", "Se fica numa pasta da rede, abra o chamado: a TI vê quem está com ele.")
	case f.Temp:
		c = j.add(Warn, name+" é o anexo aberto de dentro do e-mail", "Ele abre só para leitura, e o que você mudar se perde. Use Arquivo › Salvar como, numa pasta sua, e trabalhe nessa cópia.")
	case f.Denied:
		c = j.add(Warn, "A sua conta só pode ler "+name, "A pasta não deixa você gravar. Precisa mudar o arquivo? Peça o acesso a quem cuida dela.")
	case f.ReadOnly:
		c = j.add(Warn, name+" está marcado como somente leitura", "Abra a pasta, clique nele com o botão direito, em Propriedades, e desmarque Somente leitura.")
		c.Act = ActShow + ":" + f.Path
	default:
		return false
	}
	if c.Note != "" { // para quem atende: onde está, e no computador de quem
		c.Note += ", "
	}
	c.Note += f.Path
	return true
}
