package api

import (
	"cmp"
	"context"
	"html/template"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/panel"
)

// As telas do painel, para a busca do topo: quem digita "duplicados", "senha da bios" ou "por onde inicia" chega à tela, sem saber em que menu ela está. O nome é o
// que o menu ou a página mostram; as palavras são o que mais se diz para procurá-la, sem acento. TestTodaTelaEstaNaBusca cobra a tela nova.
type screen struct {
	Path, Name, Where string
	Words             string
	Role              string // "": todos; panel.RoleSupport: quem atende; panel.RoleAdmin: só o administrador
	Need              string // o que precisa estar ligado para a tela servir (screenShown)
}

var screens = []screen{
	{Path: "/painel/", Name: "Início", Words: "visao geral ambiente resumo"},
	{Path: "/painel/parque", Name: "Situação do parque", Where: "Computadores", Words: "frota maquinas atualizados atrasados reinicio pendente"},
	{Path: "/painel/inventario", Name: "Equipamentos", Where: "Inventário", Words: "computadores maquinas ip serie tombo patrimonio modelo online offline"},
	{Path: "/painel/inventario/programas", Name: "Programas instalados", Where: "Inventário", Words: "software aplicativos versoes quem tem"},
	{Path: "/painel/inventario/duplicados", Name: "Programas duplicados", Where: "Inventário", Words: "software versoes antigas repetidos remover"},
	{Path: "/painel/inventario/nao-autorizados", Name: "Programas não autorizados", Where: "Inventário", Words: "software proibidos bloqueados lista negra"},
	{Path: "/painel/inventario/sem-agente", Name: "Sem o agente", Where: "Inventário", Words: "cobertura faltam instalar parados fora do parque ad itsm"},
	{Path: "/painel/inventario/acesso-remoto", Name: "Acesso remoto", Where: "Inventário", Words: "tela remota sessoes controle"},
	{Path: "/painel/etiquetas", Name: "Etiquetas", Where: "Inventário", Words: "qr imprimir colar gabinete adesivo"},
	{Path: "/painel/servidores", Name: "Servidores e VMs", Where: "Computadores", Words: "maquinas virtuais vmware hyper-v servidor fisico hospedeiro"},
	{Path: "/painel/excecoes", Name: "Exceções", Where: "Computadores", Words: "tv painel senhas sem perguntar tela remota autorizacao bios vm servidor", Role: panel.RoleAdmin},
	{Path: "/painel/comparar", Name: "Comparar computadores", Where: "Computadores", Words: "diferenca colega funciona dois"},
	{Path: "/painel/aposentadas", Name: "Máquinas aposentadas", Where: "Computadores", Words: "baixa descarte antigas computadores"},
	{Path: "/painel/lentidao", Name: "Lentidão e quedas", Where: "Computadores", Words: "lento demora ligar fecha sozinho trava programas boot"},
	{Path: "/painel/visita", Name: "Visita ao prédio", Where: "Computadores", Words: "ida presencial andar disco bateria", Role: panel.RoleSupport},
	{Path: "/painel/renovacao", Name: "Renovação", Where: "Computadores", Words: "trocar primeiro compra velhos garantia windows 11 substituir"},
	{Path: "/painel/inventario?so=windows", Name: "Computadores Windows", Where: "Computadores", Words: "inventario equipamentos microsoft"},
	{Path: "/painel/macs", Name: "Macs", Where: "Computadores", Words: "apple macos imac macbook", Need: "macs"},
	{Path: "/painel/macs/programas", Name: "Programas dos Macs", Where: "Macs", Words: "apple macos software aprovar", Need: "macs"},
	{Path: "/painel/macs/programas/incluir", Name: "Incluir programa de Mac", Where: "Macs", Words: "apple macos installomator", Role: panel.RoleAdmin, Need: "macs"},
	{Path: "/painel/linux", Name: "Linux", Where: "Computadores", Words: "ubuntu debian fedora rhel mint distribuicao", Need: "linux"},
	{Path: "/painel/linux/programas", Name: "Programas do Linux", Where: "Linux", Words: "software pacotes instalar", Role: panel.RoleSupport, Need: "linux"},

	{Path: "/painel/bios", Name: "Controle da BIOS", Where: "Computadores", Words: "firmware uefi setup"},
	{Path: "/painel/bios/versoes", Name: "Versões da BIOS", Where: "Controle da BIOS", Words: "firmware desatualizada atualizar minima"},
	{Path: "/painel/bios/mudancas", Name: "Mudanças na BIOS", Where: "Controle da BIOS", Words: "firmware quem mudou alterou desfazer"},
	{Path: "/painel/bios/certificados", Name: "Certificados do Secure Boot", Where: "Controle da BIOS", Words: "firmware 2011 2023 vencidos inicializacao segura"},
	{Path: "/painel/bios/inicializacao", Name: "Inicialização", Where: "Controle da BIOS", Words: "boot ordem pen drive usb rede pxe por onde iniciam firmware"},
	{Path: "/painel/bios/parametros", Name: "Um parâmetro em vários computadores", Where: "Controle da BIOS", Words: "firmware configuracao mudar lote", Role: panel.RoleAdmin},
	{Path: "/painel/bios/padrao", Name: "Padrão da BIOS", Where: "Controle da BIOS", Words: "firmware igual modelo tpm wake virtualizacao", Role: panel.RoleAdmin},
	{Path: "/painel/bios/rotacao", Name: "Rotação das senhas da BIOS", Where: "Controle da BIOS", Words: "firmware trocar automatica idade emergencia", Role: panel.RoleAdmin},
	{Path: "/painel/bios/lote", Name: "Senha da BIOS em lote", Where: "Controle da BIOS", Words: "firmware gravar trocar varios", Role: panel.RoleAdmin},

	{Path: "/painel/ao-vivo", Name: "Ao vivo", Words: "agora graficos mostradores tv monitor tempo real"},
	{Path: "/painel/alertas", Name: "Alertas", Words: "desempenho cpu memoria disco cheio espaco reconhecer"},
	{Path: "/painel/alertas/antivirus", Name: "Computadores sem antivírus", Where: "Alertas", Words: "servicos parado nao instalado trend apex defender desprotegido"},
	{Path: "/painel/sistemas", Name: "Sistemas da instituição", Words: "no ar fora caiu manutencao programada monitor servicos site"},
	{Path: "/painel/resumo", Name: "Resumo e planilhas", Words: "relatorio exportar baixar excel xlsx csv planilha numeros sem contato"},
	{Path: "/painel/mes", Name: "Relatório do mês", Words: "chefia mensal numeros imprimir"},

	{Path: "/painel/pessoas", Name: "Quem está ligando?", Where: "Atendimento", Words: "pessoas usuarios telefone ligacao atender", Role: panel.RoleSupport},
	{Path: "/painel/atendimento", Name: "Pedidos de ajuda", Where: "Atendimento", Words: "fila chamados tickets suporte", Need: "pedidos"},
	{Path: "/painel/atendimento/novo", Name: "Pedido por telefone", Where: "Pedidos de ajuda", Words: "abrir chamado ligou", Role: panel.RoleSupport, Need: "pedidos"},
	{Path: "/painel/atendimento/numeros", Name: "Números do atendimento", Where: "Pedidos de ajuda", Words: "estatistica tempo resposta indicadores", Need: "pedidos"},
	{Path: "/painel/atendimento/respostas", Name: "Respostas prontas", Where: "Pedidos de ajuda", Words: "modelos textos", Need: "pedidos"},
	{Path: "/painel/avisos", Name: "Avisos para quem usa os computadores", Where: "Atendimento", Words: "comunicado mensagem recado publicar central"},
	{Path: "/painel/atendimento/guias", Name: "Como fazer", Where: "Avisos e guias", Words: "guias tutoriais passo a passo instrucoes central"},
	{Path: "/painel/atendimento/impressoras", Name: "Impressoras", Where: "Avisos e guias", Words: "impressao andar cadastrar"},
	{Path: "/painel/autoatendimento", Name: "Pedidos de software", Where: "Atendimento", Words: "autoatendimento sugestoes central aprovar programas instalar"},
	{Path: "/painel/erros", Name: "Códigos de erro", Where: "Atendimento", Words: "o que quer dizer mensagem falha 0x"},
	{Path: "/painel/ajuda", Name: "Ajuda e primeiros passos", Where: "Atendimento", Words: "manual como usar duvida tutorial"},

	{Path: "/painel/shield", Name: "Indicadores e Shield", Where: "Proteção", Words: "missoes pontos xp jogo"},
	{Path: "/painel/shield?aba=equipamentos", Name: "Shield: equipamentos", Where: "Proteção", Words: "missoes protegidos"},
	{Path: "/painel/shield?aba=ranking", Name: "Shield: ranking", Where: "Proteção", Words: "missoes predios andares competicao colocacao"},
	{Path: "/painel/shield?aba=excecoes", Name: "Shield: exceções", Where: "Proteção", Words: "dispensar liberar"},
	{Path: "/painel/seguranca", Name: "Segurança dos dispositivos", Where: "Proteção", Words: "firewall bitlocker criptografia filevault antivirus defender desprotegidos"},
	{Path: "/painel/seguranca/pen-drives", Name: "Pen drives", Where: "Proteção", Words: "usb discos externos ligados", Role: panel.RoleSupport},
	{Path: "/painel/desaparecidos", Name: "Computadores desaparecidos", Where: "Proteção", Words: "roubado perdido furtado sumiu localizar notebook"},
	{Path: "/painel/visionone", Name: "Antivírus e risco", Where: "Proteção", Words: "trend micro vision one apex vulnerabilidades cve", Need: "visionone"},
	{Path: "/painel/descoberta", Name: "Descoberta de rede", Where: "Parque", Words: "varredura vizinhos enderecos ip scan", Role: panel.RoleAdmin},
	{Path: "/painel/descoberta?aba=servidor", Name: "Faixas e varredura", Where: "Descoberta de rede", Words: "cidr ip scan procurar", Role: panel.RoleAdmin},
	{Path: "/painel/descoberta?aba=instalacao", Name: "Instalação do agente pela rede", Where: "Descoberta de rede", Words: "winrm credencial automatica", Role: panel.RoleAdmin},

	{Path: "/painel/patch?aba=geral", Name: "Atualizações", Where: "Gerenciar", Words: "patch visao geral pendentes"},
	{Path: "/painel/patch", Name: "Atualizações do sistema", Where: "Atualizações", Words: "patch windows update kb wsus pacotes aprovar cve"},
	{Path: patchSourcesHref, Name: "Falhas na busca", Where: "Atualizações", Words: "patch fonte erro busca wua"},
	{Path: pendingInstallersHref(), Name: "Instaladores pendentes", Where: "Atualizações", Words: "patch terceiros programas baixar download aprovacao"},
	{Path: "/painel/patch?aba=terceiros", Name: "Programas de terceiros", Where: "Atualizações", Words: "patch chrome firefox adobe java aprovar versao nova"},
	{Path: "/painel/patch/terceiros/incluir", Name: "Incluir programa", Where: "Atualizações", Words: "patch terceiros winget catalogo novo", Role: panel.RoleAdmin, Need: "terceiros"},
	{Path: "/painel/campanhas", Name: "Campanhas", Where: "Gerenciar", Words: "distribuir lote piloto repetir agendar reiniciar instalar em varios"},
	{Path: "/painel/jobs", Name: "Execuções", Where: "Gerenciar", Words: "jobs tarefas fila historico resultado falhou"},
	{Path: "/painel/implantacao", Name: "Prédios e horários", Where: "Gerenciar", Words: "implantacao andares madrugada"},
	{Path: "/painel/implantacao/janelas", Name: "Janelas em lote", Where: "Prédios e horários", Words: "implantacao horario manutencao"},
	{Path: "/painel/padronizacao", Name: "Padronização", Where: "Gerenciar", Words: "grupos setor aplicativos atalhos area de trabalho padrao basico", Role: panel.RoleAdmin},
	{Path: "/painel/scripts", Name: "Pacotes de scripts", Where: "Ferramentas avançadas", Words: "powershell bash bat instalador zip", Role: panel.RoleAdmin},
	{Path: "/painel/perguntas", Name: "Perguntas ao parque", Where: "Ferramentas avançadas", Words: "consultar registro arquivo servico conta sensor", Role: panel.RoleAdmin},
	{Path: "/painel/terminal", Name: "Histórico do terminal", Where: "Ferramentas avançadas", Words: "comandos powershell shell administrador", Role: panel.RoleAdmin},
	{Path: "/painel/apple", Name: "Apple Business", Where: "Gerenciar", Words: "mdm blueprint abm macs", Need: "apple"},

	{Path: "/painel/provisionamento", Name: "Provisionamento", Where: "Gerenciar", Words: "formatar formatacao preparar imagem windows instalar fichas"},
	{Path: "/painel/provisionamento/nova", Name: "Preparar um computador", Where: "Provisionamento", Words: "formatar ficha nova", Role: panel.RoleSupport},
	{Path: "/painel/provisionamento/lote", Name: "Preparar vários", Where: "Provisionamento", Words: "formatar planilha fichas lote", Role: panel.RoleSupport},
	{Path: "/painel/provisionamento/autorizar", Name: "Autorizar vários", Where: "Provisionamento", Words: "formatar liberar fichas", Role: panel.RoleAdmin},
	{Path: "/painel/provisionamento/pendrive", Name: "Um pen drive para vários", Where: "Provisionamento", Words: "formatar usb boot instalacao", Role: panel.RoleSupport},
	{Path: "/painel/provisionamento/bancada", Name: "Bancada", Where: "Provisionamento", Words: "formatar tv acompanhar instalacao ao vivo"},
	{Path: "/painel/provisionamento/etiquetas", Name: "Etiquetas da bancada", Where: "Provisionamento", Words: "qr formatar"},
	{Path: "/painel/provisionamento/historico", Name: "Histórico de formatações", Where: "Provisionamento", Words: "formatado quando"},
	{Path: "/painel/provisionamento/resultados", Name: "Resultados por modelo", Where: "Provisionamento", Words: "sucesso falha imagem compatibilidade"},
	{Path: "/painel/provisionamento/roteiro", Name: "Roteiro da casa", Where: "Provisionamento", Words: "conferir checklist entrega termo responsabilidade"},
	{Path: "/painel/provisionamento/iso", Name: "Instalar pela ISO", Where: "Provisionamento", Words: "boot codigo rede formatar"},
	{Path: "/painel/provisionamento/iso/ajustes", Name: "Ajustes da ISO", Where: "Provisionamento", Words: "sequencia boot baixar", Role: panel.RoleAdmin},
	{Path: "/painel/imagens", Name: "Imagens de instalação", Where: "Provisionamento", Words: "wim iso windows linux midia"},

	{Path: "/painel/configuracao", Name: "Configuração", Words: "geral ajustes sistema", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=agente", Name: "Agentes e instaladores", Where: "Configuração", Words: "msi pkg deb rpm token registro publicar versao instalar agente", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=parametros", Name: "Preferências", Where: "Configuração", Words: "parametros cor titulo ligar desligar opcoes", Role: panel.RoleAdmin, Need: "parametros"},
	{Path: "/painel/configuracao?aba=localizacoes", Name: "Prédios e salas", Where: "Configuração", Words: "localizacoes andares nomes endereco", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=acesso", Name: "Usuários e acesso", Where: "Configuração", Words: "contas perfis administrador senha ad ldap login permissao", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=integracoes", Name: "Integrações", Where: "Configuração", Words: "vision one apple trend conectar", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=telegram", Name: "Telegram", Where: "Configuração", Words: "robo canal bot avisos", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=autoatendimento", Name: "Catálogo da Central", Where: "Configuração", Words: "autoatendimento oferecer programas software", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=saude", Name: "Saúde do servidor", Where: "Configuração", Words: "lento banco disco memoria", Role: panel.RoleAdmin, Need: "saude"},
	{Path: "/painel/configuracao?aba=auditoria", Name: "Histórico de alterações", Where: "Configuração", Words: "auditoria quem fez log registro", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=patrimonio", Name: "Integração com patrimônio", Where: "Configuração", Words: "importar csv tombo", Role: panel.RoleAdmin},
	{Path: "/painel/configuracao?aba=bios", Name: "Senhas padrão da BIOS", Where: "Configuração", Words: "fabricante chave guarda cofre", Role: panel.RoleAdmin},
	{Path: "/painel/telegram", Name: "Meu Telegram", Words: "robo celular vincular conta", Need: "telegram"},
	{Path: "/painel/autenticador", Name: "Meu segundo fator", Words: "autenticador celular codigo qr totp conta"},
}

// screenWords: as palavras de uma busca ou de uma tela, sem acento e sem as que não dizem nada.
func screenWords(s string) []string {
	return slices.DeleteFunc(strings.FieldsFunc(foldText(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }), func(w string) bool {
		switch w {
		case "a", "o", "e", "as", "os", "de", "da", "do", "das", "dos", "em", "na", "no", "para", "por", "com", "um", "uma", "ver", "como", "onde", "tela", "pagina", "painel":
			return true
		}
		return false
	})
}

// sameWord: a palavra digitada é a da tela, um começo dela, ou o plural dela.
func sameWord(typed, word string) bool {
	return typed == word || len(typed) >= 3 && strings.HasPrefix(word, typed) || len(word) >= 4 && strings.TrimSuffix(typed, "s") == word
}

// screenHits são as telas que respondem a todas as palavras de q, a mais certeira primeiro. exact: a primeira tem exatamente esse nome.
func screenHits(q string, on func(screen) bool) (hits []screen, exact bool) {
	words := screenWords(q)
	if len(words) == 0 || len(words) > 8 {
		return nil, false
	}
	type hit struct {
		screen
		score int
	}
	var found []hit
	for _, s := range screens {
		if !on(s) {
			continue
		}
		name, rest := screenWords(s.Name), screenWords(s.Where+" "+s.Words)
		score, all := 0, true
		for _, w := range words {
			switch match := func(x string) bool { return sameWord(w, x) }; {
			case slices.ContainsFunc(name, match):
				score += 3
			case slices.ContainsFunc(rest, match):
				score++
			default:
				all = false
			}
		}
		if !all {
			continue
		}
		// O nome inteiro, na ordem, ganha de qualquer outro; entre os parecidos, o de nome mais curto.
		if len(name) == len(words) && slices.EqualFunc(words, name, func(a, b string) bool { return strings.TrimSuffix(a, "s") == strings.TrimSuffix(b, "s") }) {
			score += 100
		}
		found = append(found, hit{s, score*10 - len(name)})
	}
	slices.SortStableFunc(found, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	for _, f := range found {
		hits = append(hits, f.screen)
	}
	return hits, len(found) > 0 && found[0].score > 900 && (len(found) == 1 || found[1].score <= 900)
}

// screenShown: a pessoa pode abrir a tela, e o que ela mostra está ligado neste servidor.
func (a *api) screenShown(ctx context.Context, b pageBase) func(screen) bool {
	return func(s screen) bool {
		if s.Role == panel.RoleAdmin && !b.Admin || s.Role == panel.RoleSupport && !b.Support {
			return false
		}
		switch s.Need {
		case "macs":
			return b.Badges.Macs > 0
		case "linux":
			return b.Badges.Linux > 0
		case "pedidos":
			return b.Tickets
		case "visionone":
			return b.VisionOneOn
		case "apple":
			return b.AppleOn
		case "telegram":
			return b.TelegramMine
		case "terceiros":
			return a.custom != nil && a.tpManifest != nil
		case "saude":
			return a.health != nil
		case "parametros":
			return a.params != nil
		}
		return true
	}
}

// maxLinksShown: quantos atalhos o quadro mostra, com pelo menos um lugar para a ajuda: no celular, eles vêm antes da lista.
const maxLinksShown = 6

// screenLinks: o quadro "Telas" acima dos computadores achados.
type screenLinks struct {
	Q       string
	Screens []screen
	Guides  []panelGuide
}

func (a *api) screenLinksFor(ctx context.Context, b pageBase, q string) *screenLinks {
	hits, _ := screenHits(q, a.screenShown(ctx, b))
	l := &screenLinks{Q: q, Screens: hits[:min(len(hits), maxLinksShown-1)]}
	if len(screenWords(q)) > 0 {
		for _, g := range panelGuides {
			if a.guideShown(b, g) && guideMatches(g.Title+" "+g.Keywords, screenWords(q)) && len(l.Screens)+len(l.Guides) < maxLinksShown {
				l.Guides = append(l.Guides, g)
			}
		}
	}
	if len(l.Screens) == 0 && len(l.Guides) == 0 {
		return nil
	}
	return l
}

var _ = template.Must(pages.New("telas-achadas").Parse(`{{with .Links}}<nav class="card telas-achadas" aria-label="telas do painel com este nome"><h2>Telas do painel com “{{.Q}}”</h2>
<ul>{{range .Screens}}<li><a href="{{.Path}}"><b>{{.Name}}</b>{{with .Where}}<small>{{.}}</small>{{end}}</a></li>{{end}}{{range .Guides}}<li><a href="/painel/ajuda#{{.ID}}"><b>{{.Title}}</b><small>Ajuda</small></a></li>{{end}}</ul></nav>{{end}}`))
