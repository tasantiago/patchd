package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/texto"
)

// Ajuda local e orientada a tarefas. Não consulta máquinas, não executa ações e não
// depende de acesso à internet. Os links administrativos seguem o perfil da sessão.
type guideLink struct{ Label, Href string }
type panelGuide struct {
	ID, Title, Summary, Keywords string
	Steps                        []string
	Links                        []guideLink
	Admin                        bool
}

var panelGuides = []panelGuide{
	{ID: "antivirus", Title: "Encontrar computadores sem proteção e exportar a lista", Summary: "A visão Antivírus e risco reúne a Trend e os serviços coletados pelo agente.", Keywords: "antivirus trend visionone risco csv parado desconectado sem protecao",
		Steps: []string{"Abra Proteção › Antivírus e risco e escolha uma das listas, como Sem antivírus identificado ou Instalado e inativo.", "Confira as evidências: conexão off na Trend não significa serviço parado; sem vínculo não confirma ausência do antivírus. Dados antigos ou falhas de sincronização ficam identificados.", "Busque nome, IP, usuário ou local, escolha a origem e a ordem. CSV dos resultados exporta todas as páginas do filtro. Mais afetadas prioriza o risco informado pela Trend; a ordem por pendências considera vulnerabilidades abertas."},
		Links: []guideLink{{"Abrir Antivírus e risco", "/painel/visionone"}}},
	{ID: "computadores", Title: "Encontrar um computador e entender sua situação", Summary: "Veja o que precisa de atenção e consulte os dados do equipamento.", Keywords: "parque frota inventario aposentadas buscar maquina offline check-in",
		Steps: []string{"Use a busca do topo por nome, IP, usuário, série ou patrimônio para abrir o computador.", "Em Situação do parque, filtre os equipamentos com atualizações pendentes ou sem contato. Inventário e programas reúne todos os sistemas. Em Por sistema, escolha Windows, Macs ou Linux para ver só esses equipamentos.", "Sem contato não significa necessariamente desligado. Confira a data da última comunicação e as evidências antes de agir. Aposentadas reúne equipamentos retirados do parque ativo."},
		Links: []guideLink{{"Ver situação do parque", "/painel/parque"}, {"Consultar inventário", "/painel/inventario"}, {"Ver aposentadas", "/painel/aposentadas"}}},
	{ID: "atualizacoes", Title: "Aprovar e instalar atualizações", Summary: "Confira, aprove, e cada computador que precisa recebe.", Keywords: "patch patches kb windows linux terceiros programas aprovar instalar",
		Steps: []string{"Em Atualizações, abra Falhas na busca para ver os computadores afetados. Instaladores mostra os programas com uma versão para baixar ou aprovar, inclusive os que já não aparecem no inventário.", "Nas abas Sistema operacional e Programas de terceiros, um administrador confere e aprova as versões. Aprovar já entrega: cada computador que precisa recebe no próximo contato com o servidor (ou na janela do prédio), e a página da correção mostra quem já instalou. O momento da entrega se escolhe em Configuração › Parâmetros › Atualizações.", "Para ir aos poucos, desmarque Entregar já ao aprovar e distribua por uma campanha, com piloto e horário. Um reinício, quando necessário, é uma ação separada."},
		Links: []guideLink{{"Analisar atualizações", "/painel/patch?aba=geral"}, {"Acompanhar campanhas", "/painel/campanhas"}}},
	{ID: "campanhas", Title: "Distribuir uma atualização com uma campanha", Summary: "Escolha o que fazer, onde executar e em qual horário.", Keywords: "piloto janela horario predio andar implantar distribuir reiniciar repetir recorrente de novo toda semana todo mes",
		Steps: []string{"Escolha o tipo de tarefa e os prédios ou andares que devem receber a atualização. Use um piloto antes de ampliar a distribuição.", "Defina quando executar e revise a conferência. A campanha só é criada depois da confirmação final.", "Se a campanha pausar, leia o motivo. Reenviar tenta novamente o que ainda precisa; Retomar aceita as falhas da etapa e permite seguir. Uma execução concluída ainda precisa da evidência posterior do computador para confirmar conformidade.", "Para não montar a mesma campanha outra vez, abra a que terminou e use Executar de novo. Para ela sair sozinha, ligue a repetição na mesma página, ou em Repetir ao criar: toda semana, todo mês ou depois das atualizações da Microsoft."},
		Links: []guideLink{{"Ver campanhas", "/painel/campanhas"}, {"Conferir prédios e janelas", "/painel/implantacao"}}},
	{ID: "execucoes", Title: "Acompanhar execuções e investigar uma falha", Summary: "Uma execução, também chamada job, é uma tarefa enviada ao agente.", Keywords: "jobs job erro falhou recusado pendente expirado adiado",
		Steps: []string{"Na lista de execuções, confira o computador, o tipo da tarefa, o prazo e o resultado. Abra o computador para ver suas evidências.", "Pendente significa que ainda aguarda entrega ou horário. Adiado pode indicar um programa aberto ou outra instalação em andamento. Expirado significa que o prazo terminou.", "Em caso de falha ou recusa, leia o motivo antes de tentar novamente. Confira a comunicação e a versão do agente; repetir não corrige falta de espaço, assinatura inválida ou bloqueio de política."},
		Links: []guideLink{{"Ver execuções", "/painel/jobs"}}},
	{ID: "pedidos", Title: "Atender pedidos da Central de software", Summary: "Acompanhe o que os usuários solicitaram e as decisões da TI.", Keywords: "autoatendimento loja aplicativos solicitacao aprovacao central",
		Steps: []string{"Abra os pedidos de software e confira aplicativo, computador, usuário e situação.", "Os pedidos que exigem aprovação aguardam a decisão de um administrador. Aprovar refaz a conferência e cria a tarefa; recusar exige um motivo.", "Acompanhe a execução após a aprovação. A oferta de aplicativos da Central é configurada separadamente do histórico de pedidos."},
		Links: []guideLink{{"Ver pedidos de software", "/painel/autoatendimento"}}},
	{ID: "catalogo", Title: "Escolher o que oferecer na Central de software", Summary: "Defina os aplicativos que os usuários podem instalar ou atualizar.", Keywords: "autoatendimento oferta loja aplicativos catalogo grupos aprovacao", Admin: true,
		Steps: []string{"Prepare e aprove a versão do programa antes de oferecê-lo na Central.", "No catálogo da Central, escolha se o usuário pode instalar do zero, atualizar ou pedir aprovação da TI. Confira os grupos de usuários autorizados.", "Salve as alterações e use a prévia da loja para validar a oferta em um computador. Os pedidos enviados pelos usuários são acompanhados em Pedidos de software."},
		Links: []guideLink{{"Configurar catálogo da Central", "/painel/configuracao?aba=autoatendimento"}, {"Ver pedidos de software", "/painel/autoatendimento"}}},
	{ID: "protecao", Title: "Entender os indicadores de proteção", Summary: "O Shield reúne critérios de proteção e a evolução dos locais.", Keywords: "shield selo pontuacao ranking protecao seguranca",
		Steps: []string{"Confira a situação e os critérios que impedem o selo de proteção.", "Use os filtros por prédio e andar para investigar as pendências. Um dado desconhecido não deve ser interpretado como proteção confirmada.", "O percentual de computadores no selo e a posição no ranking são medidas diferentes. A pontuação depende das evidências recebidas, não apenas do sucesso de uma tarefa."},
		Links: []guideLink{{"Ver proteção do ambiente", "/painel/shield"}}},
	{ID: "dispositivos", Title: "Encontrar computadores desprotegidos", Summary: "Disco sem cifra, firewall desligado, antivírus parado, administrador a mais.", Keywords: "seguranca bitlocker firewall antivirus administrador local rdp smb postura",
		Steps: []string{"Abra Proteção › Segurança dos dispositivos. A tabela diz, por conferência, quantos computadores estão expostos; clique no número para ver quais.", "Abra o computador: a aba Segurança mostra o risco e como corrigir cada item. Sem informação não quer dizer em ordem.", "Em Parâmetros, um administrador informa quem pode ser administrador local e quais conferências não valem para a instituição. O quadro das que pioraram mostra o que mudou na semana."},
		Links: []guideLink{{"Ver segurança dos dispositivos", "/painel/seguranca"}}},
	{ID: "linha-do-tempo", Title: "Descobrir o que mudou num computador", Summary: "Programas, tarefas, reinícios, segurança e alertas, por dia; e as anotações da equipe.", Keywords: "historico mudanca linha do tempo anotacao nota passagem n1 n2 quando comecou",
		Steps: []string{"Abra o computador e a aba Linha do tempo. Ela mostra, por dia, o que mudou nos últimos 90 dias; os botões de cima filtram por tipo.", "Compare com o dia em que o problema começou: um programa atualizado, um reinício, um alerta de disco.", "Um administrador anota o que o próximo a atender precisa saber. A anotação fixada aparece no topo de todas as abas."},
		Links: []guideLink{{"Ver os computadores", "/painel/inventario"}}},
	{ID: "atendimento", Title: "Atender um pedido de ajuda", Summary: "Quem usa o computador pede pela Central; o pedido chega com a máquina e o diagnóstico.", Keywords: "chamado ticket suporte n1 n2 atendimento ajuda usuario responder resolver encaminhar",
		Steps: []string{"Abra Pedidos de ajuda. Os que ninguém assumiu vêm primeiro, do mais antigo para o mais novo. Assuma para a equipe saber que é seu.", "O pedido mostra o computador como está agora e o diagnóstico feito na hora. Daí você abre as correções, a segurança e os programas da máquina.", "Responder e Resolver aparecem para a pessoa na Central. Anotar e Encaminhar ao N2 ficam só com a TI: escreva o que já foi feito. Os pedidos pela Central ligam em Configuração › Parâmetros › Atendimento."},
		Links: []guideLink{{"Ver pedidos de ajuda", "/painel/atendimento"}}},
	{ID: "sem-agente", Title: "Descobrir quem está sem o agente", Summary: "Quem não tem o PatchD, quem perdeu contato e como investigar cada caso.", Keywords: "sem agente cobertura faltando instalar gpo parado ad lista itsm patrimonio trend conferir dispensar",
		Steps: []string{"Abra Computadores › Inventário e programas › Sem o agente. A página junta o que a Trend, os vizinhos na rede e a Descoberta já viram; nada é varrido por causa dela.", "Em Agente sem contato, filtre pelo sinal de atividade e confira o serviço, a rede ou o registro antes de reinstalar. Sem o agente mostra quem viu cada computador e as ações disponíveis.", "Para achar também quem ninguém viu, um administrador cola a lista do AD, do ITSM ou do patrimônio. O que não precisa do agente, como um servidor, pode ser dispensado e sai da conta."},
		Links: []guideLink{{"Ver quem está sem o agente", "/painel/inventario/sem-agente"}}},
	{ID: "nao-autorizados", Title: "Achar programas não autorizados", Summary: "Acesso remoto de fora, torrent, ativador: quem tem, e aviso quando aparece.", Keywords: "programa proibido anydesk teamviewer torrent ativador vpn lista bloqueio software",
		Steps: []string{"Abra Computadores › Inventário e programas › Não autorizados. Um administrador monta a lista: por grupo de sugestões ou digitando o programa; a prévia mostra o que cada nome pega.", "Quando um programa da lista aparece num computador, o canal avisa e a aba Software do computador mostra o motivo.", "Na página do programa, o administrador remove, ou autoriza naquele computador. Nada é removido sozinho."},
		Links: []guideLink{{"Ver programas não autorizados", "/painel/inventario/nao-autorizados"}}},
	{ID: "lentidao", Title: "Ver quem demora para ligar e o que fecha sozinho", Summary: "Os computadores mais lentos na partida, o que atrasa, e os programas que caem no parque.", Keywords: "lento demora ligar boot partida travando trava fecha sozinho tela azul programa inicializacao depois atualizacao fez mal piorou",
		Steps: []string{"Abra Computadores › Lentidão e quedas. A primeira lista diz o que mais atrasa as partidas do parque: resolver o primeiro da lista ajuda mais gente.", "Em Programas que fecham sozinhos, veja quantos computadores e quais versões. Tudo numa versão só aponta para a atualização; tudo num computador só aponta para ele.", "Se aparecer o quadro Começou depois de uma atualização, abra a atualização: ela pode ter feito mal, e Parar a entrega segura os que faltam.", "Clique no programa para ver os computadores, e no computador para fazer o diagnóstico."},
		Links: []guideLink{{"Ver lentidão e quedas", "/painel/lentidao"}}},
	{ID: "resumo", Title: "Tirar em planilha os números do resumo do Telegram", Summary: "Cada número do resumo, com a lista de computadores que ele conta, em Excel ou CSV.", Keywords: "relatorio exportar baixar excel xlsx csv planilha resumo telegram numeros sem contato visto na rede tipo",
		Steps: []string{"Em Início › Resumo e planilhas, cada linha é um número do resumo do Telegram, com os tipos de computador embaixo.", "Clique em Excel ou CSV ao lado do número: vêm os computadores que ele conta, com tipo, modelo, prédio, sala, IP, usuário e último contato.", "Para levar tudo de uma vez, use Baixar tudo em Excel: sai uma aba por assunto."},
		Links: []guideLink{{"Abrir o resumo e planilhas", "/painel/resumo"}}},
	{ID: "relatorio-do-mes", Title: "Mostrar à chefia o que a TI fez no mês", Summary: "Uma folha com as atualizações, os problemas resolvidos de longe, a proteção e o que pede decisão.", Keywords: "relatorio mensal mes chefia diretoria gestao numeros prestacao contas imprimir pdf",
		Steps: []string{"Em Início › Relatório do mês, a página abre no último mês que terminou. O seletor traz os anteriores.", "Confira os números: ao lado de cada um vai o do mês anterior.", "Imprima ou salve em PDF com Ctrl+P (⌘P no Mac). Sai numa folha só."},
		Links: []guideLink{{"Ver o relatório do mês", "/painel/mes"}}},
	{ID: "renovacao", Title: "Saber quais computadores trocar primeiro", Summary: "Os que não compensa consertar, os que um SSD ou memória resolve e os que estão parados, com o motivo.", Keywords: "trocar comprar compra novo velho antigo renovacao windows 11 ssd memoria bateria parado orcamento licitacao",
		Steps: []string{"Em Computadores › Renovação, os que mais precisam vêm antes. Os números do alto mudam a lista: trocar, uma peça resolve, parado, manter.", "Escolha o prédio, se quiser, e confira os motivos de cada um. O que está em Parado talvez possa ir para o lugar de um que vai sair.", "Baixe a planilha para o pedido de compra, ou imprima a página (Ctrl+P)."},
		Links: []guideLink{{"Ver a renovação", "/painel/renovacao"}}},
	{ID: "bios-inicializacao", Title: "Iniciar um computador pelo pen drive sem apertar F12", Summary: "Peça daqui, uma vez só. Ou mude a ordem: o disco, o pen drive e a rede.", Keywords: "boot inicializacao partida ordem pendrive usb pxe rede f12 disco primeiro bios uefi formatar", Admin: true,
		Steps: []string{"Ligue o pen drive no computador. Em Computadores › Controle da BIOS, escreva o nome dele.", "No cartão Por onde este computador inicia, em Só na próxima vez, escolha o pen drive e clique em Reiniciar por aqui. Se ele não está na lista, reinicie uma vez com ele ligado.", "Para mudar a ordem de vez, escreva 1 na entrada que vai para o topo. No parque inteiro, Inicialização mostra quem tenta algo antes do disco e corrige em lote."},
		Links: []guideLink{{"Abrir o Controle da BIOS", "/painel/bios"}, {"Ver por onde o parque inicia", "/painel/bios/inicializacao"}}},
	{ID: "bios-parametros", Title: "Mudar uma configuração da BIOS em vários computadores", Summary: "Um parâmetro, um valor, por prédio ou por modelo, com conferência antes.", Keywords: "bios uefi configurar parametro lote varios wake on lan usb camera fast boot alterar massa", Admin: true,
		Steps: []string{"Em Computadores › Controle da BIOS, abra Mudar um parâmetro em vários e escolha a configuração.", "Veja como ela está no parque. Escolha o valor, o modelo ou o prédio, e clique em Conferir.", "Confira a lista, escreva o motivo e aplique. Comece por um computador."},
		Links: []guideLink{{"Escolher o parâmetro", "/painel/bios/parametros"}}},
	{ID: "bios-versoes", Title: "Saber quem está com a BIOS desatualizada", Summary: "Cada computador comparado com os iguais a ele, e a versão mínima que a casa exige.", Keywords: "bios uefi firmware versao desatualizada antiga nova minima modelo atualizar",
		Steps: []string{"Em Computadores › Controle da BIOS, abra Versões da BIOS. Os modelos com mais a resolver vêm antes.", "Abra o modelo para ver as versões que ele tem no parque. O administrador pode escolher a mínima que a casa exige.", "Baixe a planilha de quem está abaixo. A versão nova vem do site do fabricante: o patchd não baixa nem grava firmware."},
		Links: []guideLink{{"Ver as versões da BIOS", "/painel/bios/versoes"}}},
	{ID: "secure-boot-certificados", Title: "Saber quem está com os certificados do Secure Boot vencidos", Summary: "Os de 2011 venceram em 2026. Quem já recebeu os de 2023, quem falta e onde a troca falhou.", Keywords: "secure boot certificado 2011 2023 vencido expirou uefi ca kek db bios evento 1801 1808 uefica2023status",
		Steps: []string{"Em Computadores › Controle da BIOS, abra Certificados do Secure Boot.", "Comece por A troca falhou: quase sempre falta a BIOS mais nova do fabricante.", "Quem tem só os de 2011 continua ligando. Mantenha o Windows atualizado: é ele que faz a troca."},
		Links: []guideLink{{"Ver os certificados", "/painel/bios/certificados"}}},
	{ID: "bios-mudancas", Title: "Saber quem mudou a BIOS de um computador", Summary: "O que mudou, quando, e se foi pelo patchd ou por fora dele.", Keywords: "bios uefi mudou alterou mexeu senha removida secure boot pendrive quem quando",
		Steps: []string{"Em Computadores › Controle da BIOS, abra O que mudou. A lista começa pelo que veio por fora do patchd.", "Em Ficou menos protegido estão a senha tirada, o Secure Boot desligado e o pen drive liberado.", "Abra o computador: a aba BIOS mostra como está hoje e deixa corrigir."},
		Links: []guideLink{{"Ver as mudanças na BIOS", "/painel/bios/mudancas"}}},
	{ID: "bios-iguais", Title: "Deixar os computadores iguais com a mesma BIOS", Summary: "Acerte um na mão e leve o que mudou aos outros do mesmo modelo.", Keywords: "bios uefi copiar configuracao modelo iguais lote clonar", Admin: true,
		Steps: []string{"Acerte a BIOS de um computador e abra a página dele, aba BIOS.", "Clique em Deixar os iguais com a BIOS deste e marque o que levar.", "Confira a lista, escreva o motivo e aplique. Comece por um."},
		Links: []guideLink{{"Escolher o computador", "/painel/inventario"}}},
	{ID: "alertas", Title: "Tratar um alerta de desempenho", Summary: "Investigue CPU, memória e disco antes de encerrar o alerta.", Keywords: "desempenho cpu memoria disco limpar reconhecer fechar",
		Steps: []string{"Abra o alerta e consulte o período, o computador e os gráficos de desempenho.", "Reconhecer registra que a equipe tomou ciência; não resolve nem encerra o problema.", "Um administrador pode fechar manualmente ou solicitar a limpeza dos itens permitidos em um alerta de disco. Confira os itens; um problema persistente pode gerar outro alerta."},
		Links: []guideLink{{"Ver alertas", "/painel/alertas"}}},
	{ID: "sem-antivirus", Title: "Ver os computadores sem antivírus", Summary: "Quem não tem os serviços cadastrados rodando, separado entre parado e não instalado.", Keywords: "antivirus servico parado instalado trend apex desprotegido alerta excel",
		Steps: []string{"Um administrador cadastra os nomes dos serviços em Shield › Política, em Serviços obrigatórios do antivírus.", "Abra Alertas › Antivírus. Não instalado pede instalação; Instalado, mas parado pede conferir o serviço no computador ou na console.", "Baixe em Excel para dividir por prédio, ou reconheça com o número do chamado. O alerta fecha sozinho quando os serviços voltam."},
		Links: []guideLink{{"Ver os alertas", "/painel/alertas/antivirus"}}},
	{ID: "implantacao", Title: "Organizar prédios e horários de implantação", Summary: "Defina onde e quando as campanhas podem executar.", Keywords: "grupos aneis rings predios andares janela implantacao",
		Steps: []string{"Confira quais computadores pertencem a cada prédio e andar antes de criar a campanha.", "Um administrador configura as janelas de manutenção. Use o fuso exibido na tela ao escolher o horário.", "Prédios e janelas organizam a implantação. Os padrões de aplicativos e atalhos são configurados em Padronização."},
		Links: []guideLink{{"Ver prédios e implantação", "/painel/implantacao"}}},
	{ID: "provisionamento", Title: "Formatar, preparar e entregar um computador", Summary: "A ficha diz qual imagem ele leva, com que nome e para qual setor.", Keywords: "formatar imagem iso windows linux instalar computador novo troca tombo patrimonio serie setor entrega provisionar",
		Steps: []string{"Um administrador cadastra as imagens de instalação: o que é, onde está o arquivo e a impressão dele.", "Em Provisionamento, cada computador tem um botão com o próximo passo dele. Para começar um, escreva o tombo, o número de série ou o nome. O que o patchd já sabe vem preenchido; escolha a imagem, o nome na rede e o setor.", "Um administrador autoriza a formatação, por alguns dias, depois de ler os avisos: alguém usando agora, arquivos que só existem nele, tombo e série que não batem.", "Em Preparar vários, cole a planilha e confira a lista. Autorizar vários libera em conjunto as fichas sem avisos.", "Autorizada, a ficha dá os arquivos do pen drive: ele responde ao instalador, confere se é o computador certo antes de tocar no disco e põe o agente. O LEIA-ME de dentro explica. Quem o liga no computador é o técnico; o patchd não apaga disco à distância.", "Quando o computador volta com o agente, a ficha percebe sozinha. Em Conferir e entregar, veja o que falta, registre quem recebeu e imprima a folha.", "O Histórico de formatações mostra também as que ninguém registrou. No Telegram, /fichas mostra os computadores em andamento."},
		Links: []guideLink{{"Ver o provisionamento", "/painel/provisionamento"}}},
	{ID: "agentes", Title: "Adicionar computadores ao servidor", Summary: "Prepare um agente, registre um piloto e confira o primeiro inventário.", Keywords: "agente instalar token registro enrollment checkin rele vencido renovar recusado", Admin: true,
		Steps: []string{"Em Configuração › Agente, crie um token de registro: por quanto tempo ele vale e para quantos computadores. Ele vale dentro da rede e fora dela, pelo relé.", "Na página que abre, baixe o instalador do sistema: é um arquivo só, com o endereço do servidor, a CA e o token dentro. No Windows, dois cliques e Sim; em muitos de uma vez, o mesmo arquivo com msiexec /i … /qn, pela GPO ou pela ferramenta que vocês já usam. Guarde-o como uma senha. Para baixar outra vez, clique no token na lista.", "Depois da instalação, procure o computador no Inventário e aguarde os dados. Se ele não aparecer, veja na mesma página se está entre os que não conseguem se registrar: quando o token venceu, Renovar o token resolve sem trocar o instalador. Nunca compartilhe tokens, credenciais ou chaves em chamados públicos."},
		Links: []guideLink{{"Preparar agentes", "/painel/configuracao?aba=agente"}}},
	{ID: "padronizacao", Title: "Definir aplicativos e atalhos por setor", Summary: "Crie um padrão básico e complemente com o que cada setor precisa.", Keywords: "financeiro rh padrao aplicativos icones atalhos instalar grupos", Admin: true,
		Steps: []string{"Prepare os aplicativos e os scripts necessários, com as regras de detecção de instalação.", "Crie o padrão básico e os padrões dos setores. Confira as associações por computador e por grupo do usuário; vários padrões podem se somar.", "Teste em poucos computadores antes de ativar para todos. O agente aplica o padrão conforme as capacidades de cada sistema."},
		Links: []guideLink{{"Configurar padronização", "/painel/padronizacao"}, {"Preparar programas", "/painel/patch?aba=terceiros"}}},
	{ID: "configuracao", Title: "Configurar o ambiente", Summary: "Escolha a tarefa; os recursos técnicos ficam em Mais configurações.", Keywords: "sistema preferencias parametros acesso usuarios administracao", Admin: true,
		Steps: []string{"Use os cartões da página Geral para localizar a configuração desejada.", "Em Preferências, cada cartão salva apenas suas próprias alterações. As mudanças de acesso, catálogo da Central e instalação em rede ficam nas áreas específicas.", "Consulte Histórico de alterações para conferir quem mudou uma configuração. Dados de diagnóstico do servidor ficam recolhidos na página Geral."},
		Links: []guideLink{{"Abrir configuração", "/painel/configuracao"}}},
	{ID: "localizacoes", Title: "Identificar prédios, andares e salas", Summary: "Relacione as salas aos andares usados nas telas e campanhas.", Keywords: "localizacao localizacoes regex expressao regular faixas sala patrimonio", Admin: true,
		Steps: []string{"Abra o prédio e confira como as salas são identificadas no inventário ou patrimônio.", "Cadastre a faixa do andar com a regra que corresponde às salas. Confira os exemplos e os conflitos antes de salvar.", "Depois de salvar, valide alguns computadores. Essa configuração de localização não instala programas nem executa campanhas."},
		Links: []guideLink{{"Configurar localizações", "/painel/configuracao?aba=localizacoes"}}},
	{ID: "acesso", Title: "Administrar usuários e permissões", Summary: "Diferencie quem consulta de quem pode alterar o ambiente.", Keywords: "login ad oidc rhbk senha usuarios acesso permissao", Admin: true,
		Steps: []string{"Confira o perfil necessário: Leitura consulta; Administrador também aprova e executa as ações permitidas.", "Use Usuários e acesso para configurar os provedores e as contas locais de contingência.", "Teste o acesso antes de remover o método anterior. Consulte o histórico quando houver uma alteração de permissão."},
		Links: []guideLink{{"Ver usuários e acesso", "/painel/configuracao?aba=acesso"}, {"Consultar histórico", "/painel/configuracao?aba=auditoria"}}},
	{ID: "preferencias", Title: "Ajustar preferências sem reiniciar", Summary: "Altere os valores disponíveis na tela e confira o efeito descrito no campo.", Keywords: "parametros ambiente env fuso intervalo checkin notificacoes preferencias", Admin: true,
		Steps: []string{"Encontre o cartão do assunto e leia a ajuda ao lado do campo.", "Clique em Salvar no cartão alterado. Um erro de validação impede a gravação; corrija os campos marcados.", "Origem e restauração mostra o valor de referência e permite restaurá-lo. Portas, certificados e segredos continuam na configuração de implantação do servidor."},
		Links: []guideLink{{"Ajustar preferências", "/painel/configuracao?aba=parametros"}}},
	{ID: "ferramentas", Title: "Usar scripts e consultas técnicas", Summary: "Recursos avançados ficam separados da rotina de atualização.", Keywords: "scripts zip pacote run parametros perguntas consultas automacao", Admin: true,
		Steps: []string{"Perguntas ao parque consulta informações de leitura; ausência de resposta não comprova ausência do item.", "Em Scripts, confira o pacote, o arquivo de entrada e os parâmetros antes de escolher os destinos.", "Uma consulta não instala aplicativos. Um script pode alterar o computador: revise o conteúdo e teste em um piloto antes de ampliar."},
		Links: []guideLink{{"Consultar o parque", "/painel/perguntas"}, {"Gerenciar scripts", "/painel/scripts"}}},
	{ID: "saude", Title: "Investigar lentidão ou falta de espaço no servidor", Summary: "Leia o diagnóstico e as recomendações antes de alterar recursos.", Keywords: "saude cpu memoria disco banco postgres conexoes desempenho", Admin: true,
		Steps: []string{"Comece pelo diagnóstico e pelas recomendações da página Saúde do servidor.", "Compare os gráficos no período do problema. Reiniciar o processo zera as amostras recentes em memória; os agregados já gravados continuam no histórico.", "Use as seções técnicas para investigar consultas, conexões e rotas lentas. Confira se a falta de espaço está no volume do banco ou em outra pasta antes de agir."},
		Links: []guideLink{{"Ver saúde do servidor", "/painel/configuracao?aba=saude"}}},
	{ID: "historico", Title: "Conferir quem alterou o ambiente", Summary: "Consulte o histórico para investigar decisões e mudanças.", Keywords: "auditoria historico alteracoes usuario data motivo csv", Admin: true,
		Steps: []string{"Escolha os filtros do histórico e localize o período da alteração.", "Confira a ação, o usuário, o objeto e o motivo registrados. Uma ação administrativa e o resultado posterior no computador são evidências diferentes.", "Use a exportação CSV quando precisar compartilhar os registros com a equipe. Não inclua credenciais ou chaves em chamados."},
		Links: []guideLink{{"Abrir histórico de alterações", "/painel/configuracao?aba=auditoria"}}},
	{ID: "descoberta", Title: "Descobrir computadores e instalar pela rede", Summary: "Reúna os endereços encontrados e escolha como instalar o agente.", Keywords: "descoberta winrm instalacao rede faixas credencial windows", Admin: true,
		Steps: []string{"Abra Descoberta de rede no menu lateral. Use a visão consolidada para buscar por IP, nome, MAC ou agente que informou, filtrando por origem e rede.", "Em Redes dos agentes, consulte cada rede ou solicite uma varredura local. Em Faixas e varredura, cadastre faixas autorizadas e execute a varredura do servidor. Ausência de resposta pode ser firewall ou falta de rota, não apenas computador desligado.", "Em Instalação e resultados, confira requisitos, credencial e tentativas de instalação. Confirme o primeiro inventário antes de considerar o agente instalado."},
		Links: []guideLink{{"Preparar instalação em rede", "/painel/descoberta?aba=instalacao"}, {"Ver descoberta de rede", "/painel/descoberta"}}},
	{ID: "patrimonio", Title: "Integrar os dados de patrimônio", Summary: "Relacione os equipamentos aos dados de prédio, sala e patrimônio.", Keywords: "patrimonio importar csv integracao tombamento localizacao", Admin: true,
		Steps: []string{"Leia o formato e os campos aceitos na página de integração com patrimônio.", "Confira os identificadores dos equipamentos antes de importar e leia o resultado apresentado.", "Valide alguns computadores no Inventário. A localização importada e as regras de andares são configurações relacionadas, mas diferentes."},
		Links: []guideLink{{"Ver integração com patrimônio", "/painel/configuracao?aba=patrimonio"}}},
	{ID: "excecoes", Title: "Autorizar a TV ou o painel que não tem quem aceite o acesso", Summary: "A Tela remota abre sem perguntar, só naquele computador e só com a conta dele na tela.", Keywords: "excecao tv monitor painel senhas graficos teclado tela remota perguntar autorizar servidor vm bios", Admin: true,
		Steps: []string{"Ligue o computador e espere o login automático entrar: a exceção vale só para a conta que está na tela.", "Na página dele, em Tela remota, abra É uma TV ou um painel. Escreva o motivo, escolha o prazo e confirme que ninguém trabalha ali. Para vários, use Computadores › Exceções.", "As máquinas virtuais ficam fora da BIOS sozinhas. O servidor físico entra em Exceções, com o motivo. Tudo fica no histórico de alterações."},
		Links: []guideLink{{"Ver as exceções", "/painel/excecoes"}, {"Ver servidores e VMs", "/painel/servidores"}}},
	{ID: "bios", Title: "Administrar as senhas da BIOS", Summary: "A senha padrão por fabricante e as operações em uma máquina têm escopos diferentes.", Keywords: "bios senha fabricante firmware guarda chave", Admin: true,
		Steps: []string{"Confira os fabricantes e a disponibilidade da chave de guarda na configuração de senhas da BIOS.", "Cadastrar uma senha padrão no servidor não comprova que ela já foi aplicada a cada computador.", "Para uma operação em uma máquina, abra seu detalhe, confira o suporte e leia a confirmação. Acompanhe o resultado antes de considerar a alteração concluída."},
		Links: []guideLink{{"Ver senhas da BIOS", "/painel/configuracao?aba=bios"}}},
}

func (b pageBase) PageGuide() *panelGuide {
	id := map[string]string{"inicio": "computadores", "resumo": "resumo", "frota": "computadores", "inventario": "computadores", "servidores": "computadores", "excecoes": "excecoes", "aposentadas": "computadores", "patch": "atualizacoes", "campanhas": "campanhas", "jobs": "execucoes", "autoatendimento": "pedidos", "shield": "protecao", "visionone": "antivirus", "seguranca": "dispositivos", "desaparecidos": "dispositivos", "pen-drives": "dispositivos", "alertas": "alertas", "atendimento": "atendimento", "aneis": "implantacao", "padronizacao": "padronizacao", "provisionamento": "provisionamento", "scripts": "ferramentas", "descoberta": "descoberta", "configuracao": "configuracao"}[b.Nav]
	if b.Nav == "campanhas" && b.Sub == "perguntas" {
		id = "ferramentas"
	}
	if b.Nav == "inventario" && b.Sub == "sem-agente" {
		id = "sem-agente"
	}
	if b.Nav == "configuracao" {
		if selected := map[string]string{"agente": "agentes", "parametros": "preferencias", "localizacoes": "localizacoes", "acesso": "acesso", "autoatendimento": "catalogo", "saude": "saude", "auditoria": "historico", "descoberta": "descoberta", "patrimonio": "patrimonio", "bios": "bios"}[b.Sub]; selected != "" {
			id = selected
		}
	}
	for i := range panelGuides {
		if g := &panelGuides[i]; g.ID == id && (!g.Admin || b.Admin) {
			return g
		}
	}
	return nil
}

type helpView struct {
	pageBase
	Query string
	Tasks []panelGuide
}

// guideShown: o assunto serve para esta pessoa, neste servidor.
func (a *api) guideShown(b pageBase, g panelGuide) bool {
	return !(g.Admin && !b.Admin || g.ID == "preferencias" && !b.ParamsOn || g.ID == "saude" && a.health == nil || g.ID == "antivirus" && !b.VisionOneOn || g.ID == "atendimento" && !b.Tickets)
}

func guideMatches(text string, words []string) bool {
	text = foldText(text)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

func (a *api) helpPage(w http.ResponseWriter, r *http.Request) {
	v := helpView{pageBase: a.base(r, "Ajuda e primeiros passos", "ajuda"), Query: texto.Clip(strings.TrimSpace(r.URL.Query().Get("q")), 100)}
	words := strings.Fields(foldText(v.Query))
	for _, task := range panelGuides {
		if a.guideShown(v.pageBase, task) && guideMatches(task.Title+" "+task.Summary+" "+task.Keywords+" "+strings.Join(task.Steps, " "), words) {
			v.Tasks = append(v.Tasks, task)
		}
	}
	a.render(w, r, http.StatusOK, "ajuda", v)
}

// plainAccents: para as buscas que não olham o acento. Montado uma vez: a dos alertas o usa em cada linha.
var plainAccents = strings.NewReplacer("á", "a", "à", "a", "ã", "a", "â", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c")

// foldText: minúsculas e sem acento, dos dois lados da comparação: "joao" acha João, e "predio" acha Prédio.
func foldText(s string) string { return plainAccents.Replace(strings.ToLower(s)) }

type settingsNavItem struct {
	Label, Href string
	Active      bool
}

func (v settingsView) SettingsPrimary() []settingsNavItem {
	return v.settingsItems([][2]string{{"sistema", "Geral"}, {"agente", "Agentes"}, {"parametros", "Preferências"}, {"localizacoes", "Prédios e salas"}, {"acesso", "Usuários e acesso"}})
}

func (v settingsView) SettingsMore() []settingsNavItem {
	return v.settingsItems([][2]string{{"integracoes", "Integrações"}, {"telegram", "Telegram"}, {"autoatendimento", "Catálogo da Central"}, {"saude", "Saúde do servidor"}, {"auditoria", "Histórico de alterações"}, {"patrimonio", "Integração com patrimônio"}, {"descoberta", "Instalação em rede"}, {"bios", "Senhas da BIOS"}})
}

func (v settingsView) settingsItems(items [][2]string) []settingsNavItem {
	var out []settingsNavItem
	for _, item := range items {
		if item[0] == "parametros" && !v.ParamsOn || item[0] == "saude" && !v.HealthOn {
			continue
		}
		href := "/painel/configuracao"
		if item[0] != "sistema" {
			href += "?aba=" + item[0]
		}
		out = append(out, settingsNavItem{Label: item[1], Href: href, Active: v.Tab == item[0]})
	}
	return out
}

func (v settingsView) SettingsMoreOpen() bool {
	for _, item := range v.SettingsMore() {
		if item.Active {
			return true
		}
	}
	return false
}

func (v settingsView) DiagnosticsAttention() bool {
	for _, row := range v.System {
		if row.Level == "erro" {
			return true
		}
	}
	return false
}
