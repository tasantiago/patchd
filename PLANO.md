# Plano de trabalho autônomo (10 e 11/12/2026)

Criado sem o dono por perto (ele está viajando). Regras: uma tarefa por vez, testar e commitar;
nada de perguntas (na dúvida, o caminho mais seguro, anotado aqui); três tentativas e, se não
der, desfazer e pular; não apagar arquivo, não mexer em `.env`, não publicar nada.

**Onde fica:** branch `autonomo-2026-12-10` (não o `main`), para nada chegar ao servidor por um
`git pull` antes da revisão. O resumo da manhã fica em `RELATORIO-MANHA.md`.

**Referências de mercado consultadas** (ITOM e gestão de endpoints: ManageEngine Endpoint
Central e ITOM, NinjaOne, Automox, Tanium): perfis de acesso, segundo fator, aprovação por
duas pessoas em ações privilegiadas, auditoria de tudo e à prova de adulteração, avisos de
ações sensíveis, visão da frota por recurso. O patchd já tem perfis (admin e leitura),
sessão com prazo de inatividade, auditoria e CSP estrita; as tarefas abaixo fecham o que falta
sem mudar o protocolo dos agentes nem a assinatura dos jobs.

## Tarefas

| # | Tarefa | Tipo | Situação |
|---|---|---|---|
| 1 | Auditoria à prova de adulteração: cada evento leva o hash do anterior; conferência no painel e na linha de comando | segurança | **feito** |
| 2 | Aviso por e-mail das ações sensíveis (senha temporária do RustDesk, senha da BIOS revelada, terminal, usuários, tokens, parâmetros...): tipo novo `seguranca` | segurança | **feito** (fora do padrão: marcar em Parâmetros) |
| 3 | Limite de senhas temporárias do RustDesk por admin (por hora), contra abuso de uma sessão roubada | segurança | **feito** (5 por hora) |
| 4 | Acesso remoto na frota: uma página com o RustDesk de todas as máquinas (pronto, não instalado, com erro, senha temporária aberta) | uso | **feito** (Inventário › Acesso remoto) |
| 5 | Shield: opção de mostrar só as 3 primeiras e o lugar da pessoa também nos rankings de andares e prédios (padrão: como hoje) | uso/privacidade | **feito** (desmarcada por padrão) |
| 6 | Caça a bugs e testes que faltam | qualidade | **feito** (37 rótulos da auditoria com teste; bug da senha sem confirmação no agente; testes do acesso remoto) |
| 7 | `RELATORIO-MANHA.md` | — | **feito** |

## Decisões anotadas

- Branch separado em vez do `main` (acima).
- Nada que mude o comportamento atual sem opção: o que muda o que as pessoas veem entra
  desligado por padrão (tarefa 5).

# Fase 2 (10/12/2026, à tarde em diante): Tela remota própria

Pedido: "analise o projeto do RustDesk, e tente gerar um clone integrado ao patchd". Mesmas
regras da fase 1, mesmo branch. O desenho e a análise estão em `docs/tela-remota.md`.

| # | Tarefa | Situação |
|---|---|---|
| R1 | Análise do RustDesk e desenho (`docs/tela-remota.md`); prova no Chromium do visualizador sem JavaScript | **feito** |
| R2 | Sessões no servidor (`internal/tela`): quadro, fila de entradas, prazos, limites; job `tela` | **feito** |
| R3 | Rotas: a do agente (quadro e entradas) e as do painel (abrir, página, vídeo MJPEG, clique, tecla, texto, rolar, encerrar); parâmetro, auditoria, aviso | **feito** |
| R4 | Agente: o laço da sessão (JPEG, só o que muda), o auxiliar por stdin/stdout, testes com tela falsa | **feito** |
| R5 | Agente Windows: captura GDI, `SendInput`, aceite (`WTSSendMessage`), auxiliar na sessão do usuário, aviso fixo com Encerrar | **feito** (compilado e analisado; os testes do Windows passaram no CI; não rodou numa tela de verdade) |
| R6 | Teste ponta a ponta (servidor + agente falso + Chromium) e relatório | **feito** |

## Decisões anotadas (fase 2)

- **Nada do código do RustDesk** (AGPL-3.0; o patchd é fechado): só ideias de arquitetura,
  escritas do zero em Go.
- **Sem JavaScript no painel**: o vídeo é MJPEG, o clique é um `<input type="image">` e o
  servidor responde 204. Conferido no Chromium com a CSP do painel antes de escrever o código.
- **Desligada por padrão**, aceite na tela sempre, só admin, motivo obrigatório, texto digitado
  fora da auditoria.
- O protocolo do agente ganha um job (`tela`) e uma rota: necessidade técnica do recurso, sem
  mexer na assinatura dos jobs; agente antigo não anuncia a capacidade e não recebe o job.

# Fase 3 (depois da Tela remota): caça a bugs, testes e supervisão

| # | Tarefa | Situação |
|---|---|---|
| F1 | Testes que faltam na Tela remota: os erros do pedido (limite por admin, máquina ocupada, sem chave de jobs, máquina aposentada), as mensagens do cartão, os rótulos do fim | **feito** |
| F2 | Supervisão: as sessões da Tela remota abertas agora na página Inventário › Acesso remoto, e qualquer admin pode encerrar uma (auditado) | **feito** |
| F3 | Revisão de segurança do código novo; anotar o que fica para depois | **feito** (limite de 10 pedidos por hora; notas em docs/tela-remota.md) |

# Fase 4: mais caça a bugs e pequenos ganhos

| # | Tarefa | Situação |
|---|---|---|
| G1 | A suíte inteira com o detector de corrida (`-race`) e o PostgreSQL | **feito** (sem achados) |
| G2 | Tela remota: Ctrl+Shift+Esc (Gerenciador de Tarefas) entre as teclas | **feito** |
| G3 | Conferir o CI das execuções que ficaram na fila e corrigir o que falhar | **feito**: a falha do CI no Windows era um teste antigo instável (TestJanelaDoPredioNoDetalhe, relógio de parede do Windows); corrigido |
| G4 | Todos os alvos de fuzz do projeto (21), 10 s cada | **feito** (sem achados) |
| G5 | O clique da Tela remota não zera a cópia da lista do Inventário (que serve a todos os admins) | **feito** |
| G6 | Testes do que não tinha: `config.Secret` (variável ou arquivo, nunca os dois, arquivo vazio é erro, o erro não mostra o segredo), `String`, `Duration` e `httpx.ExtendReads` (o envio lento passa do ReadTimeout; conferido que falha sem ele) | **feito** |
| G7 | O logger do agente e do servidor (nível, formato, opções inválidas recusadas) com teste próprio; o autoatendimento conferido: 81,8% coberto pelos testes do painel | **feito** |
| G8 | Testes das proteções da limpeza de temporários (a credencial e o estado nunca saem; "pacotes" que é link não é seguida; raiz link, fifo e arquivo em uso pulados) e da credencial (o servidor atual ou anterior; o segredo regravado sem sobras e com permissão só do dono). O `wol` sem teste é só a leitura das interfaces da máquina | **feito** (sem achados) |
| G9 | Canal local do app do usuário (Linux e macOS): o Listen (pasta que outros escrevem, caminho ocupado, socket velho, segundo agente, fim pelo contexto), o cliente que confere que o par é root, o root e a conta sem perfil que não viram usuário da sessão. Os de root rodam aqui (container root) e são pulados no CI | **feito** (sem achados) |

# Fase 5 (11/12/2026, madrugada): vizinhos na rede

Pedido: "incluir no desenvolvimento a identificação dos vizinhos, listar os computadores que
existe em volta na mesma faixa de ip que não estão listadas ainda no patchd, para que eu possa
fazer a instalação de alguma maneira". O patchd já tem a descoberta feita **pelo servidor**
(Administração › Descoberta, Aula 23.7), que só alcança as redes que a VM do servidor enxerga.
A peça nova são os **agentes** contando quem está em volta deles: cada um conhece a própria
rede, inclusive VLANs e prédios que o servidor não alcança.

| # | Tarefa | Situação |
|---|---|---|
| V0 | Correção achada no caminho: o servidor guardava só 16 capacidades por agente e o do Windows perdia o "desligar" (027fe04) | **feito** |
| V1 | Protocolo e desenho (`docs/vizinhos.md`): o vizinho (IP, MAC, nome, portas, fonte), o liga/desliga no check-in, o job `vizinhos` (varrer a rede da máquina) | **feito** |
| V2 | Agente: a tabela ARP (Linux, Windows, macOS), a sondagem curta das portas e o nome; a varredura da própria rede (até /24 em volta), em segundo plano, sem atrasar o check-in | **feito** |
| V3 | Servidor e painel: os vizinhos sem agente em Administração › Descoberta, por rede, com quem viu, o palpite de SO e os comandos de instalação; "varrer a rede desta máquina" e "incluir a faixa na descoberta"; parâmetro (desligado), auditoria | **feito** |
| V4 | Testes de ponta a ponta, docs e relatório | **feito** |

Decisões (fase 5):
- **Desligado por padrão** (`PATCHD_VIZINHOS`). Ligado, cada agente manda os vizinhos que já
  estão na tabela ARP dele (passivo: nenhum pacote a mais na rede), sondando só esses, em poucas
  portas.
- **A varredura ativa só por pedido**, de uma máquina por vez, limitada à rede dela (no máximo
  1.024 endereços), e fica na auditoria: avise a equipe de rede, como na descoberta do servidor.
- **A instalação reaproveita o que existe**: os comandos manuais (PowerShell, PsExec, GPO, SSH)
  e a instalação automática pelo servidor, ao incluir a faixa na descoberta. O agente não
  instala em outra máquina: isso exigiria a senha de administrador em cada estação.
- O agente não importa o pacote `descoberta` do servidor (traria a biblioteca de WinRM): a
  sondagem do agente é um pacote próprio, pequeno.

# Depois da fase 5: caça a bugs

| # | Tarefa | Situação |
|---|---|---|
| H1 | Download dos instaladores de terceiros: o arquivo que não bate com o SHA-256 do manifesto não é guardado (nem o registro, nem o arquivo), e a mensagem separa a build nova do fabricante do caso suspeito; o que não vem do winget é recusado antes de baixar | **feito** (sem achados) |
| H2 | Revisão do código dos vizinhos: religar o parâmetro atualiza na hora (esperava até 6 h); a varredura não sonda de novo quem acabou de sondar (até meio minuto a mais); "já com agente" conta cada IP uma vez | **feito** (3 achados, corrigidos com teste) |
| H3 | Um vizinho fora do formato derrubava o estado inteiro da máquina no check-in (rede, discos, usuários, acesso remoto): agora sai só ele, com registro no log | **feito** |
| H4 | Fuzz da leitura da tabela ARP (Windows, macOS, Linux): nada derruba a leitura, e toda entrada lida passa na conferência do servidor. 30 s, 1,4 milhão de execuções, sem achados | **feito** |
| H5 | Bug: o agente cortava o erro do RustDesk em 200 letras, e o servidor aceita 256 bytes; com acentos, o erro passava, e o servidor descartava o estado inteiro da máquina a cada check-in. Corrigido dos dois lados: o agente corta em bytes, e o RustDesk e os serviços inválidos saem sozinhos, sem levar o resto | **feito** |
| H6 | O commit do H5 subiu com um teste falhando (erro de encadeamento meu). Corrigido: a parte opcional com defeito fica com a última versão boa guardada (o RustDesk não perde o ID), e o resto do estado é gravado. A verificação agora exige "EXIT 0" antes do commit | **feito** |
| H7 | Do mesmo tipo do H5: a coleta do agente mandava os textos do estado sem cortar (a mensagem de erro com a saída de um comando, em várias linhas; um nome longo com acentos), e o servidor descartava o estado inteiro. Agora a normalização (uma linha, até 256 bytes) vale no agente e também no servidor, para os agentes anteriores da frota | **feito** |
| H8 | Do mesmo tipo do H5/H7, no inventário: um programa com nome enorme, de várias linhas ou com caracteres de controle derruba o relatório inteiro? Não: o servidor confere só o esquema, o hash e o sistema; não há limite de tamanho por texto nas tabelas; as partes opcionais (firmware, ligar pela rede) já saem sozinhas. Teste novo (`TestInventarioComTextosEstranhos`) e FuzzSaveInventory 90 s com PG | **feito** (sem achados) |
| H9 | Do mesmo tipo, no relato de atalhos (padronização): o detalhe do erro tirava só as quebras de linha; uma tabulação, um byte inválido ou um caractere invisível no texto do erro fazia o relato falhar na conferência, e o agente não mandava relato nenhum (o servidor ficava sem saber de todos os atalhos). Agora o detalhe vira uma linha limpa de até 200 caracteres. O scan de atualizações e o inventário não conferem texto (sem o problema) | **feito** |
| H10 | Do mesmo tipo, na identidade do usuário (app do usuário e Shield): um grupo do Windows com nome de mais de 256 bytes (nome longo com acentos) fazia o servidor recusar a identidade inteira, e o app e o Shield paravam para a pessoa. Agora o agente deixa só esse grupo de fora (os grupos só liberam ofertas: tirar um é o lado seguro). Resultados de job, perguntas e quantidade de grupos já eram cortados (sem achados) | **feito** |
| H11 | CI do macOS: `TestDiscoveryAutomaticInstall` falhou uma vez ("auditoria: 0"). O teste lia a auditoria logo que o estado da instalação mudava, mas o servidor grava a auditoria um instante depois. O teste agora espera as duas (o código não muda) | **feito** |
| H12 | Mensagens que apontam um parâmetro ("Configuração › Parâmetros › Grupo › Campo") conferidas contra os grupos e rótulos reais: a de vizinhos desligados apontava um grupo "Descoberta" que não existe (o parâmetro está em Agentes › Vizinhos na rede); um comentário apontava "Autoatendimento" (é Agentes). Corrigidas, com teste da mensagem | **feito** |
| H13 | Cache do Windows Update: o servidor aceita até 64 arquivos por pedido, e o agente desistia do job inteiro quando as atualizações juntas passavam disso (uma máquina atrasada, com várias atualizações e seus arquivos). Agora o agente pede em partes de até 64, todas em cada rodada (o servidor começa a baixar tudo logo), com o mesmo prazo; o teto do job fica em 1.024 arquivos. Protocolo e servidor sem mudança. Conferidos também o pedido do app do usuário e o Shield (mesma conferência da identidade, já tratada no H10) | **feito** |
| H14 | Estado da máquina no Linux: os túneis (sit0, gre0, ip6tnl0) têm um "MAC" de 4 ou 16 bytes, que a conferência do servidor (net.ParseMAC) recusa. O sit0 parado entrava na lista, e o servidor descartava o estado inteiro em todo check-in. Agora o agente só manda MAC de placa (o túnel parado sai da lista; o com endereço fica, sem MAC), e o servidor limpa o MAC fora do formato dos agentes anteriores. No mesmo passo: espaço livre maior que o total (FUSE com conta errada) fica igual ao total, em vez de derrubar o estado. Perguntas e terminal: os limites já batiam (sem achados) | **feito** |
| H15 | O caminho inverso (servidor → Central): a "Minha Proteção" do Shield é conferida no agente, e ele recusa a resposta inteira fora dos limites. Quantidades conferidas (até 3 rankings de até 31 linhas, 50 missões, 100 conquistas, 20 avisos): batem. O slogan não batia: o painel aceita 120 caracteres, a Central 400 bytes (120 emojis passam disso). Agora a gravação recusa o slogan acima de 400 bytes (a mesma constante nas duas pontas), e a política gravada antes volta ao slogan padrão na leitura, em vez de deixar de valer. O catálogo da Central não é conferido no agente (sem descarte) | **feito** |
| H16 | Ainda no caminho servidor → agente: o plano de padronização (o agente recusa o plano inteiro com nome repetido ou mais de 24 atalhos; o servidor já tira os repetidos, bloqueia os conflitos com aviso e corta em 24 atalhos, 64 aplicativos e 100 grupos), a resposta do check-in (política de monitoramento inválida é ignorada; o RustDesk é conferido sozinho) e os jobs (cada um com o seu resultado; um job ruim não leva os outros) | **feito** (sem achados) |
| H17 | Dados do painel que chegam ao agente: o nome da Central (`PATCHD_APP_NAME`) também é o nome do atalho dela na área de trabalho do Windows. O painel aceitava `:`, `/`, `?` e ponto no fim, e o agente, sem poder criar o arquivo, deixava o atalho com o nome padrão em silêncio. Agora o painel recusa esses nomes, com mensagem, ajuda e docs (operacao.md) atualizadas. O logotipo usa a mesma conferência dos dois lados (sem achado) | **feito** |
| H18 | Ainda dados do painel → agente: os atalhos na área de trabalho pública (o servidor tira os nomes repetidos, corta no máximo e valida cada um com a mesma regra do agente, então um atalho ruim não chega a derrubar a lista) e os parâmetros do RustDesk (servidor, relé e chave conferidos no painel com as mesmas funções do protocolo que o agente usa) | **feito** (sem achados) |
| H19 | Vizinhos fora da rede: um notebook em casa (pelo relé) mandava a tabela ARP da casa, e o painel listaria a TV, os celulares e o roteador de alguém como "computadores sem agente" (dado pessoal, fora da instituição). Agora o agente não coleta, não varre e esquece o que leu enquanto fala pelo relé, e o servidor descarta os vizinhos de um check-in pelo relé (também dos agentes anteriores). Decisão D7 no docs/vizinhos.md. Conferido também: a emissão de job valida os parâmetros com as mesmas funções que o agente usa, para todos os tipos (sem achado) | **feito** |
| H20 | Ainda os vizinhos fora da rede: o pedido de varredura para uma máquina cujo último check-in veio pelo relé saía, e o agente anterior (sem a recusa do H19) varreria a rede da casa de alguém. Agora o servidor recusa com mensagem, e o cartão da máquina troca o botão pelo motivo. Revisados também: o estado da própria máquina (rede e usuários) e a Tela remota e o RustDesk pelo relé, que são da própria máquina e pedem aceite de quem está nela (sem achado) | **feito** |
| H21 | Dados sensíveis em log e no painel: nenhum log com campo de senha, token, chave ou segredo; o log de requisições grava só o caminho (sem a query); as rotas com identificador de sessão exigem admin; o texto digitado na Tela remota não vai para log nem auditoria (só a contagem de caracteres), nem no servidor nem no agente, e as mensagens de erro não o repetem; nenhum campo de senha do painel volta preenchido | **feito** (sem achados) |
| H22 | CSV exportado e mensagens de erro: todas as exportações (parque, pendências, perguntas, Apple Business) passam pelo pacote export, que neutraliza fórmulas (= + - @ no começo do campo, injeção de CSV); o erro interno mostra ao cliente só uma mensagem genérica com o ID da requisição (sem achado). Testes que faltavam nos vizinhos: as funções que leem o sistema (redes, tabela ARP do Linux, sondagem de porta, nome reverso), cobertura do pacote de 82% para 94,7% | **feito** (sem achados) |
| H23 | Cobertura medida em todos os pacotes. A lógica com menos cobertura era a decisão da TI nos pedidos do autoatendimento (Recusar 54%, Aprovar 64%, contando os testes da API). Casos novos: recusar de novo o que já foi recusado (o primeiro motivo fica), pedido que não existe (404), motivo longo cortado em 200 caracteres sem partir um caractere, e aprovar o que foi recusado. Sem achados; o banco não limita o motivo (sem conflito com o corte) | **feito** (sem achados) |
| H24 | Configurações da BIOS no inventário (o mesmo tipo do H5/H7): uma configuração fora do formato faria o servidor descartar o firmware inteiro (modo, Secure Boot, TPM, senhas). Fuzz novo nos dois caminhos do agente que montam a lista (biosvendor.Finish, para Dell e Lenovo, e hpBIOSSettings, para a HP; 60 s cada, cerca de 950 mil execuções), conferindo que a saída passa sempre na conferência do protocolo; e teste de tabela para cada recusa de checkBIOSSettings (cobertura de 24% para 100%). Sem achados | **feito** (sem achados) |
| H25 | Cobertura do cmd/server e do cmd/agent (a lógica, não as chamadas ao sistema). Achado: a URL do banco no log "servidor iniciado" mascarava a senha do usuário e o ?password=, mas não o ?sslpassword= (a senha da chave do certificado do cliente, que o libpq e o pgx aceitam) nem o parâmetro com outra caixa (?Password=). Agora todo parâmetro com "password" no nome sai mascarado. Testes novos: a URL no log, a conferência da URL (o erro não repete a senha), as chaves de jobs do build (vazia, inválida, válida, a seguinte), o uso errado do repo-cache (sem tocar no /etc) e a gravação atômica de arquivo de root | **feito** |
| H26 | Segredos em outras configurações: as senhas e chaves (SMTP, OIDC, integrações, BIOS, descoberta, jobs, métricas) vêm em variáveis próprias (ou _FILE), fora de URL, e os erros de leitura citam só o nome da variável; a leitura das chaves (jobs, atualização, Apple Business) devolve erro genérico, sem o valor. Todos os 24 alvos de fuzz (os novos do H24 incluídos), 10 s cada, com PostgreSQL: nada encontrado | **feito** (sem achados) |
| H27 | Observação, sem mudança (caminho mais seguro: anotar). Em nove ações do painel (servidor do agente, busca agora, vizinhos, reinício, acesso remoto, terceiros, atualização, Windows Update) a conferência de job em aberto e a emissão não são atômicas: dois cliques simultâneos podem emitir dois jobs iguais. Anterior a esta sessão; efeito pequeno (um job repetido). Corrigir pediria uma trava por máquina e tipo em todas, mudança ampla: fica para decisão. Conferidos também o relé (só host e porta, sem credencial) e o teste de login do AD (a senha não vai para log, auditoria nem página) | **anotado** |
| H28 | Painel com dados vazios ou extremos. (1) Teste novo que abre toda página GET do painel como admin, com cada tipo de máquina no {id} (com inventário e sem estado, avaliada sem registro, sem nome, recém-registrada com nome longo, ID inexistente): nenhuma responde 500 (o 503 "shield_off" das exportações do Shield, sem o banco dele, é de propósito). Sem achados. (2) Conferência de layout no Chromium (scripts/e2e/layout-navegador.js, ligada por PATCHD_LAYOUT_NAVEGADOR) com um nome de 255 caracteres sem espaço: a página da máquina rolava de lado inteira, no celular e no monitor (o resumo do cabeçalho, os discos e os motivos). Corrigido no CSS: itens de flex podem encolher e quebrar, e o conteúdo quebra palavra longa (sem mudar a rolagem das tabelas). Painel, inventário, descoberta e jobs já estavam certos | **feito** |
| H29 | Conferência de layout ampliada para 32 páginas (todas as abas da máquina; parque, frota, inventário e suas abas, busca, patch, campanhas, autoatendimento, Shield, alertas, perguntas, terminal, aposentadas, descoberta, jobs e as abas da configuração, com auditoria e token de registro de nome longo), em 390 e 1280 px: nenhuma rola de lado nem tem erro no console, depois da correção do H28. Foto da auditoria no celular conferida (a tabela rola dentro da caixa dela, como deve) | **feito** (sem achados) |
| H30 | Acessibilidade do painel sem JS. (1) Conferência nova no Chromium (scripts/e2e/acessibilidade-navegador.js, ligada por PATCHD_ACESSIBILIDADE_NAVEGADOR), só com checagens próprias, sem biblioteca de fora: lang, campos com nome acessível, botões e links com texto, imagens com alt, contraste (4,5:1; 3:1 no texto grande) nos temas claro e escuro, foco visível pelo Tab, nas 32 páginas do H29. (2) Checagem sem navegador, que roda sempre: toda página GET do painel tem todo campo com rótulo (pega também os formulários dentro de <details> fechados). Achado e corrigido: o campo "motivo" de Aposentar, na página da máquina, não tinha nome para o leitor de tela. Contraste e foco: sem achados (o painel não tem tema escuro próprio; o separador da trilha já era aria-hidden). O golang.org/x/net, que já estava no módulo, passou de indireto a direto no go.mod (mesma versão, go.sum igual) | **feito** |
| H31 | Destino dos formulários: (1) teste estático que lê os modelos do painel e confere que cada um dos 149 <form method="post"> aponta para uma rota POST que existe (vale também para os que só aparecem com dados); (2) a mesma conferência nas páginas abertas pelo teste do H28 (11 destinos com os dados de teste), com prova negativa do casamento. Sem achados | **feito** (sem achados) |
| H32 | Rótulos lidos dos modelos (sem depender dos dados): 421 campos conferidos; dois sem nome para o leitor de tela, ambos a "Observação" da aprovação de correções (do sistema e de terceiros), que só aparece com pendência. Corrigidos (aria-label), com o teste estático que falha sem a correção. CI do go.mod com o golang.org/x/net direto: verde | **feito** |
| H33 | Links internos dos modelos: os 234 href="/painel/..." apontam para rotas GET que existem (teste estático, com prova negativa; os caminhos montados com {{if}} ficam de fora, e o único deles tem os dois ramos válidos). Sem achados | **feito** (sem achados) |

## Fase 6: o RustDesk sai do patchd (pedido de 11/12/2026)

Pedido: "Remover totalmente o rustdesk já que está sendo implementado o acesso remoto". As duas
perguntas que fiz (o que fazer nas máquinas; se o deploy sai também) ficaram sem resposta (a
sessão reiniciou); segui o caminho mais seguro, anotado abaixo.

| # | Tarefa | Situação |
|---|---|---|
| X1 | Agente: sai a configuração do RustDesk, o ID no estado, a capacidade e o job `acesso_remoto` (senha temporária). **Fica um passo só**, por segurança: ao subir, o agente do Windows fecha a janela da senha temporária que um agente anterior tenha deixado aberta (troca a senha por uma aleatória, volta ao aceite na tela, apaga o registro), com nova tentativa a cada 5 min. Sem esse passo, uma janela aberta na hora da atualização ficaria aberta para sempre (quem a fechava era o agente anterior). O RustDesk instalado nas máquinas fica como está; desinstalar é como qualquer programa | **feito** |
| X2 | Servidor e painel: saem o protocolo do RustDesk, os três parâmetros (servidor, relé, chave), o cartão e as três rotas da página da máquina, a parte do RustDesk em Inventário › Acesso remoto (a página fica só com a supervisão da Tela remota), a leitura do estado no banco e o alerta. Ficam os rótulos da auditoria e do job antigo, para o histórico. O check-in do agente anterior, que ainda manda o `remote_access`, é aceito e o campo, ignorado (teste). Sem tabela nem coluna no banco para apagar (o RustDesk ia dentro do estado da máquina) | **feito** |
| X3 | Deploy e docs: saem `deploy/rustdesk.sh`, `deploy/podman/rustdesk/` e `docs/acesso-remoto.md`; `docs/rele.md` seção 7 vira o passo de desfazer no relé; README, requisitos (RF-45), operação e Tela remota atualizados. O `deploy/.env.exemplo` não foi mexido (regra): ficam três linhas comentadas do RustDesk, sem efeito | **feito** |

## Fase 7: caça a bugs (11 e 12/12/2026, até 16:00 UTC de 12/12)

| # | Tarefa | Situação |
|---|---|---|
| B1 | Restos do RustDesk depois da remoção (textos do painel, docs, ajuda) | **feito** (sem achados; só a análise histórica em tela-remota.md e os rótulos do histórico, de propósito) |
| B2 | Botões de ação destrutiva com a classe "perigo", por teste estático nos modelos (30 botões) | **feito**: três sem a classe (remover a senha padrão da BIOS, revogar exceção do Shield, remover exceção do Apple Business), corrigidos; o "Desligar" de faixa da descoberta fica comum (liga/desliga reversível) |
| B3 | Toda tabela do painel dentro de `<div class="tabela">` (para rolar no celular), por teste estático (127 tabelas) | **feito**: 16 fora da caixa (15 do Shield, 1 do Vision One), agora dentro; a de Prédios e andares já rolava na caixa própria dela (`location-table`), e o teste a aceita |
| B4 | Tela remota, agora o único acesso remoto: revisão de segurança | **feito** (sem achados): o agente só alimenta sessão da própria máquina, só o admin dono vê o vídeo e manda entrada, uma sessão por máquina, limite por hora, sessão abandonada e parada do servidor encerram, o texto digitado não vai para log nem auditoria — todos já com teste. Teste novo: outro admin também não manda tecla, texto, rolagem nem encerra a sessão de alguém (antes só o clique era testado) |
| B5 | Cobertura dos pacotes do servidor que sobraram abaixo de 70% (lógica, não sistema) | em andamento |
| B5a | Apple Business (26% de cobertura): a conferência da campanha, recusa por recusa | **feito**: achado o mesmo tipo de bug de limites: os nomes (campanha, integração, Blueprint e a descrição) contavam **bytes**, e o formulário conta **caracteres**; um nome com acentos aceito pelo navegador voltava recusado (com mensagem enganosa). Agora contam caracteres |
| B5b | O mesmo tipo (bytes no servidor, caracteres no formulário) no resto do servidor: busca de todo `len(texto) > N` sobre texto digitado no painel | **feito**: mais três (o motivo da mesclagem de máquinas, 10 a 500; o nome da campanha, 100, por onde passa também a campanha do Apple Business; a nota da política do Shield, 200). Agora contam caracteres; os outros `len` são de identificadores ASCII (app, versão, fuso) e ficam |
| B5c | Ainda o mesmo tipo, nos motivos (Tela remota, terminal, BIOS, aposentar já contavam caracteres) | **feito**: o motivo da exceção do Apple Business (até 400) contava bytes no banco; agora caracteres, com teste no PostgreSQL |
| B5d | Fechar o assunto: mais três (o nome do valor de registro nas perguntas, 128, compartilhado com o agente; o usuário da instalação automática, 256; o nome de andar da linha de comando, 300, que o banco já conta em caracteres) e um **teste-guarda** que quebra se um `len()` novo medir em bytes um texto com nome de texto digitado (nome, motivo, nota, descrição, título...), com a lista do que fica de propósito (identificadores ASCII, dados do manifesto). Agente antigo recusa, como hoje, o job de pergunta com nome de valor acentuado de mais de 128 bytes (raro; o novo aceita) | **feito** |
| B5e | Cobertura do export (67,8%): a tabela em fluxo (CSV das perguntas) não tinha teste | **feito**: protege contra fórmulas como as outras; mas o `Row` trocava os campos no slice de quem chama (a `Table` copia). Sem efeito hoje (o único uso passa valores soltos), mas uma armadilha; agora copia. Cobertura 81,4% |
| B5f | Cobertura do pkgcache (69,7%): o download sem SHA-256 conhecido (FetchAny) não tinha teste | **feito**: achado de segurança: quando o site do fabricante redirecionava para http, o download recuava para http também sem SHA-256 para conferir (o recuo foi pensado para quando há o hash do manifesto); quem estivesse no caminho trocaria o arquivo, e só a assinatura no agente segurava. Agora, sem SHA-256, tenta só o https do espelho e, sem ele, recusa com o motivo. docs/operacao.md atualizado |
| B5g | O mesmo assunto nos outros downloads do servidor: todos usam só https ou não seguem redirecionamento, menos a leitura da assinatura que preenche a "organização aceita" no Incluir programa, que aceitava http (link e redirecionamento). Como o que se lê ali vira a regra que o agente confere, passa a ser só https; com http, o campo vem vazio com o motivo. O cache de repositórios usa http por desenho (o apt confere a assinatura GPG) | **feito** |
| B5h | Cobertura do tpfetch (68,5%): a fonte Evergreen (CheckEvergreen e Evergreen) não tinha teste | **feito**: teste da fonte inteira; e o tpfetch passa a conferir o que a consulta devolve (link https sem usuário, SHA-256 de 64 dígitos, em minúsculas) em vez de confiar só no cliente: um SHA curto derrubaria o servidor (corte de texto) e um em maiúsculas ficava gravado assim. Cobertura 77,7% |
| S1 | Sugestões de programas (pedido do dono): protocolo, banco e rota do agente | **feito**: `POST /api/v1/agent/selfservice/suggest`, tabela `selfservice_suggestions` (migração 0098), repetida e mais de 5 sem resposta não gravam, a loja traz as sugestões da conta, auditoria `autoatendimento.sugestao` |
| S2 | Sugestões: canal local, agente e Central de software (formulário na Loja, "Minhas sugestões") | **feito**: operação `suggest` do canal (limite de 5 em 10 min por conta), formulário "Não achou o programa?" no fim da Loja (a busca sem resultado já preenche o nome; o texto volta se não for aceito), "Minhas sugestões" em Meus pedidos com a resposta da TI, aviso no ícone quando a TI responde, `patchd-agent selfservice suggest` |
| S3 | Sugestões: painel (Automação › Autoatendimento), resposta da TI, docs | **feito**: cartão "Sugestões de programa" (os dois perfis veem; o admin responde: vamos avaliar, incluído, recusado com motivo), cartão "Sugestões novas" e o número do menu, auditoria `autoatendimento.sugestao_resposta`, docs (operacao, requisitos RF-35, interface, README); layout e acessibilidade no navegador com textos no limite |
| B5i | CI vermelha em 0b3550c: `TestRenovacao` (Windows, -race) viu a Central "sumida" em vez de "trocada" | **feito**: o teste gravava a cópia nova depois de tirar a antiga, e o agente faz igual (`writeUserApp`): se a gravação falha (disco cheio, antivírus), o caminho fica vazio e a Central aberta fecha sem ninguém para reabrir. Agora a nova é gravada inteira ao lado antes da troca (dois renames seguidos; se o segundo falha, a antiga volta), com teste da gravação que falha. A 16f5798 só teve o job do macOS cancelado pelo runner |
| S4 | Sugestões: aviso por e-mail das novas | **feito**: tipo `sugestoes` em `PATCHD_NOTIFY_EVENTS`, **fora do padrão** (como o de segurança: não muda a caixa de entrada de ninguém sem pedir); só o nome e a conta, sem o texto do usuário; uma vez cada |
| S5 | Sugestões pelo terminal do servidor | **feito**: `patchd-server selfservice suggestions [-all]` e `answer -id N -state ... [-note]`; a resposta passou para o serviço (`selfservice.Answer`), o mesmo do painel |
| B5j | Cobertura do config (63,5%) e do cleanup (65,8%) | **feito**: a ajuda em português das opções (`SetUsage`, dos dois binários) e os itens do Linux da limpeza (systemd-tmpfiles, apt/dnf, journalctl, sem ferramenta, ferramenta que falha), com a procura da ferramenta trocável no teste. config 100%, cleanup 83,8%. Sem bug achado. Observação: no Linux, o item "limpeza de componentes (DISM)" roda o journalctl; o rótulo é o do Windows (fica, o protocolo não muda) |
| B5k | Cobertura do protocol (68,8%): as conferências do que vem de fora | **feito**: testes do endereço do relé, do intervalo do check-in, do corte da resposta das perguntas, dos limites de desempenho, dos serviços em execução, do nome da Central e da próxima hora do reinício. Achado: o endereço do relé aceitava quebra de linha e tab no host (o agente recebia um endereço que nunca conecta); agora recusa caractere de controle. Conferido também o Shield na Central: avisos cortados em 20 e o ranking cabe nos limites que a Central aceita. Cobertura 84,5% |
| S6 | Revisão de segurança das sugestões | **feito**: a conta é a que o agente declara; com a credencial de uma máquina roubada, contas inventadas teriam cada uma 5 vagas (e o limite geral do agente deixa 720 chamadas por hora). Teto de 20 sugestões sem resposta por máquina. O resto já estava coberto: texto conferido (caracteres, sem controle nem invisível), escapado no painel e na Central, só o admin responde, mesma origem nos formulários, e-mail só com nome e conta |
| B5l | Apple Business: o serviço de sincronização (0% de teste próprio) | **feito**: achado: a credencial guardada que não abre (chave mestra trocada) fazia o `Sync` falhar antes de registrar a execução: o "Sincronizar agora" ficava na fila para sempre, o laço tentava a cada minuto (com um aviso no log a cada minuto) e o painel não mostrava erro nenhum. Agora a execução é registrada antes de abrir a credencial: falha com o motivo, próxima tentativa em 15 min, pedido fora da fila. Teste no PostgreSQL. O cliente HTTP (paginação, origem dos links, Retry-After, erros sem eco do servidor) foi revisto e está certo; o Vision One já gravava a falha |
| B5m | Apple Business: o laço das campanhas | **feito**: achado da classe "um item ruim derruba o lote": a campanha ilegível (ou que a Apple recusa) devolvia erro e nenhuma outra campanha andava, a cada minuto, para sempre. Agora cada campanha por si, os erros juntos no fim. Teste no PostgreSQL com a ilegível lida primeiro |
| B5n | Análise de ponteiro nulo (nilaway, só no ambiente, fora do repositório) | **feito**: 99 avisos; conferidos à mão os dos pontos sensíveis (agente, Tela remota, sessão, TLS, Central, OIDC): todos falsos (guardas que a ferramenta não enxerga). Ganho: o caminho nulo do resto do RustDesk (fora do Windows, `New` devolve nil e o agente chama `Pending`/`Close` nele ao subir) não tinha teste; agora tem, no pacote e no agente |
| B5o | Fuzzing das regras de texto das sugestões | **feito**: achado: o CR solto (texto colado de outro sistema, ou "\r\r\n") sobrava no detalhe e a conferência recusava a sugestão por "caractere de controle"; a limpeza também não era estável. Agora todo CR vira quebra de linha (`protocol.CleanText`, também na resposta da TI). Fuzz `FuzzSugestao` com a entrada achada guardada; 2,3 milhões de entradas sem falha |
| B5p | Caixas de texto (textarea) com limite: o navegador conta a quebra como 1 no maxlength e manda CRLF (2) | **feito**: achado no Apple Business: o motivo da exceção (400) e as descrições do Blueprint (4000) chegavam com CRLF; o texto que cabia no formulário, com várias linhas, passava do limite no servidor e era recusado. Agora a leitura do formulário converte para LF. As outras caixas do painel não têm limite contado no servidor (Shield divide por linha e apara) e a da Central já limpa antes de contar |
| B5q | Fuzzing da transitividade das versões (dpkg, rpm, semver, pontos) | **feito**: o fuzz existente só via antissimetria; o novo confere a ≤ b ≤ c ⇒ a ≤ c (12 milhões de trios sem falha). Único contraexemplo é de propósito: no rpm, a versão sem release casa com qualquer release ("corrigido na 3.5.8" vale para toda release), o que não é transitivo misturando as duas formas; as listas ordenadas (kernels) sempre têm release. Anotado no teste; a semântica fica |
| B5r | Fuzzing do corte das respostas das perguntas ao parque | **feito**: achado da classe "um item ruim derruba o lote": o item sem chave ganhava a chave do nome já cortado em 150, e o banco exige a chave de 1 a 100; como os itens de uma máquina vão numa gravação só, a resposta inteira dela se perdia. Agora a chave tirada do nome é cortada em 100. `FuzzCorteDaResposta` com a entrada achada guardada; teste do meu B5k corrigido (ele exigia o comportamento errado) |
| B5s | Fuzzing dos parâmetros dos jobs assinados (15 tipos) | **feito**: o que um leitor aceita, gravado de novo e relido, tem de sair igual (o servidor assina o JSON que monta e o agente lê). ~950 mil entradas, nenhum caso. Também conferidos os valores externos contra os CHECK de tamanho do banco (ciclos do endoflife.date, nome do reverse-DNS, CSV de patrimônio): todos cortam antes, em bytes ou caracteres, do lado seguro |
| B5t | Mais analisadores, só no ambiente (recompilados com a biblioteca nova, que entende o Go 1.27): bodyclose (resposta HTTP não fechada), sqlclosecheck (linhas do banco não fechadas; conferido que acusa um vazamento plantado), nilness e seis passes fora do vet padrão | **feito**: o código de produção está limpo em todos. Um aviso num teste mostrou um teste fraco: o do intervalo de check-in dizia provar que o valor guardado vale na partida, mas não conferia o agente; a partida virou `restoreState()` (mesmo comportamento) e o teste confere o intervalo do agente reiniciado |
| B5u | Os analisadores também para Windows e macOS (o código do agente que só compila lá: Tela remota, canal local, ícone da bandeja) e fuzzing do nome de lugar (`texto.PlaceName`, 45 usos) | **feito**: tudo limpo; os avisos do nilaway no Windows (teclas da Tela remota, janela do ícone) conferidos à mão e falsos. `FuzzPlaceName`: o nome é estável e não depende das maiúsculas da entrada; tempo linear até 100 mil palavras (as pausas do fuzzer são do ambiente) |
| B5v | A classe "http sem conferência" no agente | **feito**: achado de segurança: o cliente do agente seguia redirecionamento sem conferir, e o Go repassa o Authorization ao mesmo host trocando https por http (testado no Go 1.27). Um proxy reverso que redirecionasse para http faria a credencial de cada máquina (e o token de registro) passar em texto claro. Agora o agente recusa https → http (check-in, downloads, modo offline e registro); http → https segue. Teste prova o vazamento sem a conferência. docs/operacao.md |
| B5w | O mesmo nas chamadas autenticadas do servidor | **feito**: Apple Business e Vision One já não seguiam redirecionamento; o OIDC seguia, e o segredo do cliente vai em Basic Auth no endpoint de token (um 307 para http no mesmo host o levaria em texto claro). Agora recusa https → http (o cliente de quem chama, com conferência própria, fica). Teste |

