package solve

import "github.com/tasantiago/patchd/internal/pendrive"

// stick: o pen drive que não aparece. Ou a TI não o permite, ou o computador não o vê, ou vê e não consegue abrir.
func (j *judge) stick() (fine string, try []string) {
	try = []string{
		"Ponha em outra entrada, direto no computador, sem hub nem extensão.",
		"É um HD externo? Use o cabo dele, e as duas pontas USB se ele tiver duas: falta de força é comum.",
		"Teste em outro computador: se lá também não aparece, foi ele que estragou.",
		"Reinicie com ele fora, e só depois ligue.",
	}
	s := j.Sticks
	if s == nil || !s.Read {
		j.add(Unknown, "Não deu para ver o que está ligado nas entradas USB", "")
		return "", try
	}
	if s.Remote {
		j.add(Unknown, "Você está usando este computador de longe", "O pen drive está ligado no computador que está na sua frente, e não neste.")
		return "", []string{"No computador da sua frente, copie o arquivo para uma pasta da rede, e abra de lá por aqui."}
	}
	if s.Blocked {
		j.add(Bad, "A TI não permite pen drive neste computador", "Não é defeito. Para passar um arquivo, use uma pasta da rede ou o e-mail. Precisa mesmo dele? Peça a liberação no chamado, dizendo para quê.")
		return "", nil
	}
	if s.NoWrite {
		j.add(Warn, "Neste computador, o pen drive só pode ser lido", "É uma regra da TI: dá para abrir e copiar dele, e não para gravar nele.")
	}
	where := "Abra Este Computador e procure por ele."
	switch j.OS {
	case "darwin":
		where = "Procure por ele na barra lateral do Finder."
	case "linux":
		where = "Procure por ele na lateral do gerenciador de arquivos."
	}
	for _, d := range s.Drives {
		switch d.Trouble {
		case pendrive.Unread:
			j.add(Bad, "O computador vê "+d.Name+", mas não consegue ler o que está nele", "Não clique em Formatar: apaga tudo. Teste em outro computador; se lá também não abre, leve à TI antes de mexer.")
		case pendrive.Sealed:
			j.add(Warn, d.Name+" está protegido por senha", "Abra Este Computador, clique nele e escreva a senha do BitLocker.")
		case pendrive.Closed:
			do := "Tire, espere dez segundos e ponha de novo. Continua? Falta dar uma letra a ele, e quem dá é a TI: abra o chamado."
			if j.OS != "windows" {
				do = "Clique nele na lateral do gerenciador de arquivos: ele abre."
			}
			j.add(Warn, "O computador vê "+d.Name+", mas ele não está aberto", do)
		default:
			title := "O computador vê " + d.Name
			if d.At != "" {
				title = d.Name + " está em " + d.At
			}
			c := j.add(OK, title, where)
			if d.At != "" {
				if c.Act = ActShow + ":" + d.At; j.OS != "windows" {
					c.Act += "/." // abre a pasta dele, e não a de cima
				}
			}
		}
	}
	if len(s.Drives) == 0 {
		j.add(Warn, "O computador não vê nenhum pen drive", "")
	}
	return "O computador vê o pen drive", try
}
