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
| F3 | Senha do administrador local: uma por computador, sorteada, guardada cifrada, revelada com motivo e trocada depois; troca automática desligada por padrão (docs/admin-local.md) | **feito** |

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
| B5 | Cobertura dos pacotes do servidor que sobraram abaixo de 70% (lógica, não sistema) | **feito** (22/12, com o B5bj: nenhum pacote de lógica do servidor abaixo de 70%) |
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
| B5x | A comparação das versões de terceiros (`compareTPVersion`, 12 usos: duplicados, aprovação, instalador mais novo) | **feito**: achado: não era uma ordem. Misturava número e texto (versão legível × ilegível: 1.9 < 1.10 < 1.5-1 < 1.9) e, com número grande demais, caía no texto também. Nos **programas duplicados**, a ordenação que escolhe a instalação que fica podia deixar a antiga e marcar a nova para remoção. Agora é uma ordem total (legível por número, sem limite de tamanho, acima da ilegível; entre ilegíveis, o texto), e nos duplicados nada sai quando há versão que o patchd não sabe comparar (com o motivo). Fuzz de transitividade com o contraexemplo guardado |
| B5y | Os outros comparadores de versão com o mesmo defeito | **feito**: três mais: o do índice do winget (escolhe a versão mais nova, que é o instalador que o servidor baixa; ciclo com número grande demais: 9 < 10 < 500000000000000000000 < 9), o da Central ("há atualização?") e o das versões nas respostas das perguntas (1a < 9 < 10 < 1a). A regra fica num lugar só: `version.CompareDigits` (números com pontos, sem limite) e `thirdparty.CompareVersions` (a ordem total); o `compareTPVersion` passa a usá-la. Fuzz de ordem em cada um, com os contraexemplos como semente |
| B5z | A versão mais nova do Evergreen | **feito**: a busca começava pela primeira linha; se ela tivesse versão ilegível ("Nightly"), nenhuma comparação dava certo e ela ficava como "a mais nova": o download falhava ("precisa começar por um número") em vez de pegar a versão de verdade. Agora pela ordem total (`thirdparty.CompareVersions`). A avaliação de terceiros (desatualizado ou não) já recusava com "versão ilegível" quando não sabia comparar, que é o lado seguro |
| B5aa | As outras buscas de "a mais nova" | **feito**: mais quatro presas no primeiro elemento quando ele é ilegível, ou misturando número e texto: a referência dos instaladores próprios (ficava vazia), a aprovada mais nova do Mac (o que o plano instala), a aprovada mostrada no painel do autoatendimento ("beta") e a aprovada que a campanha de terceiros instala (dependia da ordem das aprovações). Todas pela `thirdparty.CompareVersions`. As que só comparam pares (avaliação, catálogo, plano do Windows) já recusavam ou pulavam a ilegível |
| B5ab | CI vermelha em cba9cdc (só macOS): `TestDescoberta` viu o IP de uma máquina com agente na página | **feito**: teste instável, não bug: a execução é gravada um instante antes de a varredura sair de "em andamento" na memória, e nesse intervalo a página mostra o progresso com o último endereço sondado (era o .50). O teste espera a página sair do modo de varredura; 20 vezes seguidas com -race. A janela no produto é inofensiva (a página se atualiza sozinha em 3 s) |
| B5ac | Paginação e corte de busca no Shield | **feito**: na aba Pessoas, a página sem teto (`pagina=9223372036854775807`) estourava o deslocamento para negativo e o PostgreSQL recusava (erro 500); a busca de Pessoas e de Equipamentos era cortada em 100 bytes e partia um acento ao meio (UTF-8 inválido na página, busca que não acha nada). Página com teto e corte com `texto.Clip`. Teste no PostgreSQL. As outras paginações já limitavam a página (ou o banco aceita o deslocamento zero) |
| B5ad | Guarda: toda rota GET com números extremos na URL, e toda rota POST com os 43 campos numéricos dos formulários no extremo | **feito**: `TestRotasComNumerosExtremos` (PostgreSQL de verdade): os 17 parâmetros numéricos mais usados no maior inteiro, negativo, zero e acima de int64, com as abas, em toda rota GET; nenhum 5xx nem "falha interna". Conferido que pega o bug do Shield (B5ac) sem a correção; o resto do painel passou |
| B5ae | Uma amostra de desempenho ruim (NaN, disco a 150%, hora repetida ou fora de ordem) descartava o lote inteiro do check-in | **feito**: `protocol.CleanPerf` confere cada amostra, tira só as inválidas e as repetidas (fica a primeira), ordena por hora e fica com as 1.440 mais novas; `savePerf` grava o resto e registra quantas saíram. Testes `TestLoteDeDesempenhoComAmostraRuim` (falhava: nada gravado) e `TestCleanPerf*`; docs/monitoramento.md |
| B5af | Uma interface, um disco, um usuário ou um erro com defeito descartava o estado inteiro da máquina (rede, discos e quem está logado sumiam); caso real: agente mais novo com um tipo de sessão que o servidor ainda não conhece | **feito**: a conferência de cada item foi separada (`NetInterface.check`, `Disk.check`, `LoggedUser.check`) e `MachineState.DropBadItems` tira só os ruins, com o primeiro motivo no log; o que é do estado inteiro (collected_at, chaves, limites) continua descartando tudo. Testes `TestEstadoComUmItemRuimFicaComOsOutros` (falhava) e `TestDropBadItemsTiraSoOsRuins`; `TestCheckinGravaEstado` passou a usar um defeito do estado inteiro |
| B5ag | Guarda: NUL (U+0000) nos textos do agente contra o PostgreSQL de verdade (o banco recusa NUL em text e jsonb; o banco em memória aceita) | **feito**: `TestNULNosTextosDoAgente` manda inventário, busca, check-in e sugestão com NUL e exige nenhum 5xx nem "falha interna". Já estava correto (`texto.CleanAll` em `decodeJSON`, Aula 20.3); conferido que o teste falha (inventário e busca com 500) sem a limpeza |
| B5ah | Corte em bytes partindo caractere: o stderr dos comandos do agente (`platform.ExecRunner`, 500 bytes) e o resumo da saída do apt/dnf (`patch.lastLines`, 400 bytes) | **feito**: `texto.Clip` nos dois. Testes `TestExecRunnerStderrLongoSemPartirCaractere` e `TestLastLinesSemPartirCaractere` (falhavam com meio "ç") |
| B5ai | Sugestões de programa com conta local sem domínio (Mac e Linux: `ana`): a "ana" de um Mac via as sugestões (com o texto) da "ana" de outro, dividia o limite de 5 abertas e ouvia "Você já sugeriu" pelo que a outra sugeriu | **feito**: `SuggestionFilter` com os campos combináveis e `MachineID`; `accountScope`: conta com domínio vale em qualquer máquina, sem domínio só na máquina; o teto por máquina passou a consultar só a máquina (lia 2.000 abertas e contava). Testes `TestSugestoesDeContaLocalFicamNaMaquina` (falhava nos três pontos) e o contrato do store (memória e PostgreSQL); docs/operacao.md |
| B5aj | Tab no detalhe da sugestão ou na resposta da TI (texto colado de uma planilha) era recusado com "caractere de controle" | **feito**: `protocol.CleanText` troca o tab por espaço (o nome já tratava, pelo `strings.Fields`). Teste `TestTabColadoNoTexto` (falhava); fuzz `FuzzSugestao` 20 s sem achado |
| B5ak | Regressão do B5ae (minha): lote de desempenho só acima do limite, todas as amostras válidas, saía de `CleanPerf` com descarte e sem motivo, e `savePerf` chamava `why.Error()` em nil: o check-in respondia 500 (pânico recuperado) a cada envio | **feito**: o excesso também dá motivo. Testes `TestCleanPerfExcessoTemMotivo` e `TestLoteDeDesempenhoAcimaDoLimite` (500 sem a correção) |
| B5al | Balão do ícone (Windows) com a resposta da TI à sugestão: o Windows guarda 255 unidades UTF-16 do texto e corta o resto sem aviso (às vezes no meio de um emoji); com o nome (até 100) e a nota (até 400), o fim sumia no meio da palavra | **feito**: `noticeText` corta título (63) e texto (255) com "…" sem partir caractere (`clipBalloon`, por unidade UTF-16); a nota vai numa linha só no balão (inteira na Central). Teste `TestBalaoDaRespostaCabeNoWindows`. A exibição real no Windows não foi executada (ambiente Linux) |
| B5am | Fuzz com invariantes do que mudei hoje no check-in: `FuzzEstadoItemRuim` (depois da limpeza, o estado nunca é recusado inteiro, o item bom fica, a conta fecha) e `FuzzLimpezaDoDesempenho` (o que fica passa no `CheckPerf`, ficou + saiu = recebido, motivo exatamente quando algo sai, limpeza estável) | **feito**: 40 s cada (1,6 milhão e 800 mil execuções), sem achado. O invariante "motivo quando algo sai" pegaria o B5ak |
| B5an | Guarda: toda rota POST do painel com os campos de texto dos formulários longos e acentuados (3.000 "ç", 305 e 101 caracteres), contra o PostgreSQL de verdade | **feito**: `TestRotasComTextosLongos` lê os 269 nomes de campo dos próprios formulários, monta um formulário-base com valores curtos e põe o texto longo em 40 campos por vez (o painel recusa corpo acima de 1 MB); cerca de 2.200 pedidos, nenhum 5xx nem "falha interna". Sem bug achado |
| B5ao | Fuzz do CSV do patrimônio (`patrimonio.Parse`, arquivo que vem de fora) e detector de corrida na suíte inteira | **feito**: `FuzzParse` (sem pânico; tombo único, só dígitos, sem zero à esquerda; campos no limite, UTF-8 válido, sem controle; a conta fecha) 45 s, 1,2 milhão de execuções, sem achado. `go test -race` em ./internal/... e ./cmd/... com PostgreSQL: 99 pacotes, nenhuma corrida |
| B5ap | Fuzz da janela semanal de manutenção (`window.Next`) em fusos com horário de verão (São Paulo histórico, Nova York, Londres, Lord Howe de 30 min, Chatham) e sem (Manaus) | **feito**: `FuzzNext` (janela não vazia, termina depois de agora com o tempo mínimo pela frente, duração certa, começa num dia da janela, no máximo 8 dias à frente) 45 s, 6,5 milhões de execuções, sem achado |
| B5aq | Vision One: o vínculo pelo IP usava endereços que se repetem em computadores diferentes (link-local 169.254.x.x e fe80::, gateways padrão do Docker, libvirt e VirtualBox); um servidor fora do patchd com Docker era ligado ao único computador do patchd com Docker, e as vulnerabilidades do servidor apareciam na página dele | **feito**: `identifyingIP` (sem loopback, não especificado, multicast, link-local e os três gateways; IPv4 mapeado em IPv6 vira IPv4) no índice e na busca. Teste `TestVinculoPeloIPSoComEnderecoQueIdentifica` (falhava em 4 casos); docs/visionone.md |
| B5ar | Autoatendimento no painel: o nome de exibição vinha só pela conta, do parque inteiro; com conta local sem domínio (Mac e Linux), duas pessoas "ana" em computadores diferentes apareciam com o mesmo nome (o de quem fez check-in por último) nos pedidos, recusas e sugestões | **feito**: `UserDisplayNames` dá também a chave `DisplayNameKey(máquina, conta)`; o painel usa o nome da própria máquina para a conta sem domínio. Testes `TestNomeDaContaLocalVemDaMaquina` (falhava: "Ana Lima" na linha da Ana Souza) e o contrato do store (memória e PostgreSQL) |
| B5as | Fuzz longo achou no CSV do patrimônio: o corte do campo em 200 bytes podia cair logo depois de um espaço, e o prédio ou a sala ficava com espaço no fim ("PREDIO TESTE " não bate com "PREDIO TESTE") | **feito**: `clean` tira o espaço depois do corte. O caso achado ficou em testdata/fuzz (regressão); `FuzzParse` falhava nele. Rodada longa: os 37 alvos de fuzz do repositório, 90 s cada; só este falhou, e com a correção passou mais 90 s |
| B5at | Check-in pelo relé gravava como endereço da máquina o do relé no túnel (10.99.0.1, o mesmo para todo notebook fora da rede): entrava no vínculo do Vision One (a VM do relé, com o agente da Trend, ligada ao notebook), no índice da descoberta, e o Resumo dizia "há NAT, proxy ou VPN" | **feito**: com `Relay`, `last_checkin_addr` fica nulo (PostgreSQL e memória); volta no próximo check-in de dentro. Testes `TestCheckinPeloReleNaoGravaOEnderecoDoRele` (falhava) e o contrato `testarCheckinTudo`; docs/rele.md |
| B5au | Vision One: o vínculo pelo nome exigia nome único só no patchd; vários endpoints do Vision One com o mesmo nome (vários "MacBook-Pro" fora do patchd) eram todos ligados ao único Mac do patchd com esse nome, e "localhost" ligava | **feito**: `Matcher.CountNames` com a lista de endpoints, chamada no `Sync` antes do vínculo (vale também para CVEs e risco); o nome só liga se único dos dois lados e não for localhost; senão vale o IP. Teste `TestVinculoPeloNomeSoComNomeUnicoDosDoisLados`; docs/visionone.md |
| B5av | Fuzz da regra dos alertas de desempenho (`perfeval.State.Step`) | **feito**: `FuzzStep` (por medida, abre e fecha alternam começando por abrir; cada mudança vem depois de N amostras seguidas do lado certo do limite, sem buraco maior que 5 min) 2 × 60 s, sem achado. Conferido também: o alerta de um volume que sumiu fica aberto até fechar à mão, como docs/monitoramento.md diz |
| B5aw | Shield: "o SID manda" juntava as contas locais de computadores clonados sem sysprep (mesmo SID em PC-01\aluno e PC-02\aluno), e a linha do jogador trocava de conta a cada Central aberta (o XP de um ia para o outro) | **feito**: `localAccount` (o domínio da conta é o hostname curto ou os 15 primeiros caracteres, o nome NetBIOS) tira o SID antes de `ShieldPlayerFor`; a conta de domínio continua com o SID. Teste `TestShieldContaLocalDeImagemClonada` (PostgreSQL; falhava: pc-01\aluno virava pc-02\aluno); docs/shield.md |
| B5ax | Serial de hardware genérico: variantes do dmidecode em placas sem serial gravado ("To be filled by OEM" sem pontos, "Fill by OEM", "Not Available", "Default", "System Serial", "Chassis Serial") eram aceitas como serial, e duas placas assim viravam "a mesma máquina" no aviso de identidade | **feito**: as variantes entraram em `genericSerials`. Teste `TestSerialGenericoVariantes` (falhava nas 7) |
| B5ay | Patrimônio: o nome automático do Windows (DESKTOP-/LAPTOP- com 7 ou 8 caracteres aleatórios, WIN- com 11) tem dígitos ao acaso; "DESKTOP-4F7G2H1" ligava ao tombo 4 e levava a máquina ao prédio daquele bem (campanhas por prédio, ranking do Shield, lotes de BIOS) | **feito**: `Tombos` não tira tombo desses nomes (vale em todos os que chamam `Match`); os nomes da instituição ligam como antes. Teste `TestNomeAutomaticoDoWindowsNaoLiga` (falhava); docs/operacao.md |
| B5az | Patrimônio no Mac: o "-2", "-3" que o macOS (Bonjour) põe depois do modelo quando o nome se repete na rede ("Anas-MacBook-Pro-2") ligava ao tombo 2 | **feito**: o sufixo curto (1 ou 2 dígitos) depois do modelo sai antes de ler os tombos; "EQ77001-MacBook-Pro-2" e "MACBOOK-PRO-77001" continuam ligando. Teste `TestNomeAutomaticoDoMacNaoLiga` (falhava em 5); docs/operacao.md |
| B5ba | Shield: docs/shield.md diz que presença é sessão ativa de console ou área de trabalho remota, mas o avaliador contava também SSH e terminal; quem entra por SSH para manutenção "usava a máquina no dia", e um alerta dela quebrava a sequência dessa pessoa | **feito**: o avaliador só conta console e RDP. Teste `TestShieldPresencaSoConsoleOuRDP` (PostgreSQL; falhava com o SSH e o terminal presentes) |
| B5bb | Caça a testes instáveis: a suíte inteira com PostgreSQL três vezes seguidas (`-count=3`) | **feito**: 97 pacotes passaram nas três; api e store falharam na primeira rodada porque o contêiner reiniciou e derrubou o PostgreSQL ("connection refused"), e passaram nas três ao repetir com o banco de pé. Nenhum teste instável |
| B5bc | `patchd-server selfservice suggestions` lista as 50 mais novas; com mais abertas, o rodapé dizia "50 sugestão(ões) esperando a resposta", como se fossem todas | **feito**: a consulta pede 51 para saber se há mais; o rodapé diz "mais de 50 … aqui as 50 mais novas" (com `-all`, "(há mais antigas)"). Teste `TestSugestoesPelaLinhaDeComandoAcimaDoLimite` (falhava) |
| B5bd | O mesmo do B5bc em `patchd-server selfservice requests`: com mais de 50 pedidos aguardando, o rodapé dizia "50 pedido(s) aguardando a TI" | **feito**: a mesma regra (pede 51; "mais de 50 … aqui os 50 mais novos"; com `-all`, "(há mais antigos)"). Teste `TestFilaDaTIAcimaDoLimite` (falhava) |
| B5be | Painel › Autoatendimento: o cartão "Sugestões novas" contava só as 100 abertas mostradas (o menu conta até 500), e as mais antigas sumiam da lista sem aviso | **feito**: as abertas são lidas até 500 (o teto do menu) para contar; a lista mostra as 100 mais novas e avisa "e mais N esperando a resposta". Teste `TestSugestoesAcimaDoLimiteDoCartao` (falhava: 100 e sem aviso) |
| B5bf | O mesmo do B5be no cartão "Aguardando a TI": contava só os 100 pedidos mostrados, e os mais antigos (os perto de expirar) sumiam da lista sem aviso | **feito**: lidos até 500 para contar; a lista mostra os 100 mais novos e avisa "e mais N aguardando (os mais antigos, perto de expirar)". Teste `TestPedidosAguardandoAcimaDoLimiteDoCartao` (falhava) |
| B5bg | Alertas de desempenho: a página lia os 500 mais recentes e só depois filtrava pela medida; com "todos" (os fechados de 90 dias) e 500 de CPU mais novos, o filtro "disco" não mostrava os de disco mais antigos. O mesmo na contagem e na escolha do lote (fechar, reconhecer, limpar) | **feito**: `PerfAlertFilter.Metric` filtra no banco, antes do limite (PostgreSQL e memória), usado na lista, na contagem e no lote. Testes `TestAlertasFiltroPelaMedidaAntesDoLimite` (falhava) e o contrato do store |
| B5bh | Relatório do Autoatendimento: lê os 500 pedidos mais recentes do período; com mais (90 dias num parque grande), os cartões contavam só esses e a página parecia o período inteiro | **feito**: lê 501 para saber se passou; se passou, avisa acima dos cartões ("os números contam os 500 pedidos mais recentes do período; há mais") e sugere um período menor. Teste `TestRelatorioDoAutoatendimentoAvisaDoTeto` (falhava com 501; não avisa com 500) |
| B5bi | Página de alertas com "todos" (90 dias): mostra os 500 mais recentes sem dizer que há mais | **feito**: lê 501; passando, avisa "Mostrando os 500 mais recentes; há mais. Filtre por medida". Teste `TestAlertasAvisaQuandoPassaDoTeto` |
| B5bj | Apple Business: criar e editar Blueprint, e associar ou remover computadores, não tinham nenhum teste (são as escritas na Apple); e o Wake on LAN (65%) | **feito**: três achados. Quem fechava a aba com a mudança já entregue à Apple deixava a mudança sem auditoria (o registro usava o pedido cancelado); o mesmo quando a releitura falhava ou a Apple devolvia outra coisa; e o nome ia para a Apple com os espaços das pontas. Corrigidos, com teste. Cobertura: Apple Business 80%, Wake on LAN 93% |


## Fase 8: dashboards ao vivo (pedido de 12/12/2026, à tarde)

Prazo: o fim de semana todo, até segunda-feira 14/12, quando os créditos renovam.

Pedido: *"criar uma página de dashboards com coisas em realtime com gráficos e painel tipo Gauge"*.
O painel não roda JavaScript (CSP `default-src 'none'`, sem `script-src`) e não usa CDN: o "ao
vivo" é a página que se recarrega sozinha (`<meta http-equiv="refresh">`, que a CSP não
bloqueia), com intervalo escolhido na URL e o botão de pausar; os gauges e os gráficos são SVG
montados no servidor (como os de desempenho), com `aria-label` e o número em texto ao lado.

| Nº | Tarefa | Situação |
|---|---|---|
| D1 | Gauge em SVG (`internal/ui/gauge` ou no `api`): arco de meia-volta, valor de 0 a 100 com faixas (verde, atenção, crítico) e sentido (maior é melhor ou pior), sem estilo inline; testes de geometria, limites (NaN, negativo, acima de 100) e acessibilidade | **feito**: `internal/api/gauge.go` (`newGauge`, template "gauge", `gaugeCSS`); sem dado, o mostrador fica vazio com "—" e o leitor de tela ouve "sem dado" (não "0"); testes `TestGaugeGeometria`, `TestGaugeFaixasELimites`, `TestGaugeTemplate` (sem `style=`) |
| D2 | Consultas agregadas do parque (PostgreSQL e memória): máquinas que falaram nos últimos 5 min e na última hora, CPU e memória médias do parque nos últimos minutos, amostras por minuto na última hora (série), jobs concluídos e com falha por hora nas últimas 24 h (série) | **feito**: `internal/store/live.go` (`LiveFleet`, `LivePerfSeries`, `LivePerfLatest`, `LiveJobsPerHour`, `LiveAvg`), sem migração: as amostras pelo índice de `at`, os jobs pelo de `created_at` (janela de 7 dias antes, mais que a vida de um job). Contrato `testarAoVivo` (memória e PostgreSQL) |
| D3 | Página Monitoramento › Ao vivo (`/painel/ao-vivo`): gauges (conformidade, online agora, CPU e memória médias, disco crítico), números (jobs em execução, alertas abertos, sessões da Tela remota, pedidos aguardando), gráficos de linha e barras; recarga a cada 15/30/60 s ou pausada; os dois perfis veem | **feito**: `internal/api/live.go` e `livechart.go`; item "Ao vivo" no menu (ícone novo `ui.IcAoVivo`); a recarga usa o `Refresh` do topo (meta refresh); intervalo fora da lista volta a 30 s; uma consulta que falha deixa o mostrador vazio com "—" e a página diz o que faltou; os gráficos têm `aria-label` e a tabela dos números. Testes `TestPaginaAoVivo` (sem `style=`), `TestGraficosAoVivo`; docs/rotas.md regenerada |
| D4 | Modo TV (`?tv=1`): sem menu, gauges maiores, para uma tela da equipe; menu, docs (interface-painel, operacao) e testes de layout e acessibilidade no navegador (desktop e celular) | **feito**: template "ao-vivo-tv" (sem o menu, mesmo conteúdo, links mantêm o modo); fotos no Chromium (desktop e celular, sem rolagem lateral nem erro no console) acharam e corrigiram o eixo das contagens (topo par: o meio 1,5 aparecia como "2") e o gráfico de barras esticado (teto de altura); as duas páginas entraram nos testes de layout e acessibilidade no navegador (34 páginas, temas claro e escuro: passam); docs/interface-painel.md e docs/monitoramento.md. Testes `TestPaginaAoVivoModoTV`, `TestEixoDasContagens` |
| D5 | Custo: a página com 2.000 máquinas no PostgreSQL de teste, medida; consultas com índice; teto de quem recarrega (sem martelar o banco a cada 15 s por aba aberta: cópia em memória de alguns segundos) | **feito**: `WithLiveCache` (10 s, ligada no servidor com PostgreSQL; o mutex preso na leitura faz dez telas juntas lerem uma vez; `TestAoVivoCopiaCompartilhada` com `-race`); medida: 2.000 máquinas, 120 mil amostras e 50 mil jobs em 0,15 s (`TestAoVivoComDoisMilEquipamentos`, `PATCHD_AOVIVO_PERF=1`); docs/monitoramento.md |
| D6 | Ao vivo: "onde agir agora": as 10 máquinas com mais CPU e as 10 com menos disco livre (da amostra mais recente), com link para a máquina; nome do equipamento, não o ID | **feito**: `liveTops` (as piores primeiro, empate pelo nome, cor pela faixa, link para a aba Desempenho); o teste de layout no navegador pegou o nome de 255 caracteres estourando a lista (quebra corrigida); no celular, os rótulos dos gráficos ficaram maiores e o "100%" do eixo, que saía cortado, aparece inteiro. Testes `TestListasOndeAgir`, `TestPaginaAoVivo` |
| D7 | Ao vivo: a saúde do servidor (o que já é medido em `srvhealth`: conexões do banco em uso, fila dos agentes, check-ins por minuto) em mostradores, só para o admin | **feito**: seção "O servidor" com CPU e memória do processo, conexões do banco (pico do minuto) e disco ocupado, do último minuto medido (até 3 min; monitor parado não mostra retrato velho), link para Configuração › Saúde; o perfil de leitura não vê. Teste `TestPaginaAoVivoSaudeDoServidor` |
| D8 | Ao vivo por prédio: um mostrador "online agora" e "em dia" por prédio (os prédios do patrimônio), em grade, com link para o prédio | **feito**: grade "Por prédio" em Ao vivo, com os mostradores "online agora" (5 min) e "em dia" de cada prédio do patrimônio com máquinas, os de pior situação primeiro (ordem total: online, em dia, nome, ID), até 24 (o resto: "ver todos na Implantação"), link para o inventário do prédio, a conta das máquinas sem prédio; o leitor de tela ouve o nome do prédio em cada mostrador; sem patrimônio, nenhuma leitura a mais. Medida com 40 prédios e 2.000 máquinas: 0,17 s. Testes `TestPaginaAoVivoPorPredio`, `TestGradeDosPredios`, `TestOrdemDosPredios`; o e2e de layout ganhou um prédio de nome longo e a Implantação |
| D9 | Ao vivo: escolher o que mostrar (como o "Personalizar" da página inicial: preferência por usuário, sem JavaScript) | **feito**: Ao vivo › Personalizar, com os sete blocos (mostradores, números, gráficos, prédios, servidor só para o admin, listas, jobs); formulário GET que grava o cookie da conta e volta (303) para o endereço limpo com o intervalo, a pausa e o modo TV, para a recarga automática não regravar; o perfil de leitura grava sem apagar a escolha do servidor que não vê; tudo oculto: aviso e nenhuma leitura. O cookie de preferências saiu para `preferences.go`, usado também pela página inicial. Teste `TestAoVivoPersonalizar` |

## Fase 9: caça a bugs e testes que faltam (12/12 até segunda 14/12/2026)

Pedido de 12/12: cada entrega terminada vai para o `main` por uma PR mesclada (a PR fecha ao mesclar), e o `RELATORIO-FINAL.md` lista todas as alterações desde o início do modo autônomo (gerado do histórico e refeito a cada entrega).

| ID | Tarefa | Estado |
|---|---|---|
| M1 | Levar ao `main` tudo o que já estava pronto (fases 1 a 8): PR #29, depois de o CI dela passar | **feito**: o primeiro CI falhou no govulncheck (B9b, corrigido); PR #29 mesclada em `dce698a` e fechada; o branch de trabalho avançou junto (sem force push) |
| B9a | Testes da conferência do servidor no "ok" do agente (judge) para update (apt e dnf), reinício, troca de endereço e desinstalação: estavam sem nenhum teste no pacote | **feito**: `jobs_judge_internal_test.go`, 6 testes (com a desinstalação), nenhum defeito achado |
| B9b | O CI da PR #29 falhou no govulncheck: seis falhas novas da biblioteca padrão (GO-2026-7037 a 7052), publicadas em 12/12 | **feito**: Go 1.27.5 no go.mod e nos dois Dockerfiles, `golang.org/x/net` v0.64.0; `docs/seguranca.md` com a quarta ocorrência. O govulncheck não roda nesta sessão (vuln.go.dev bloqueado na rede); quem confirma é o CI. A imagem `golang:1.27.5-trixie` não pôde ser conferida daqui (o Docker Hub limitou as consultas) |
| B9c | Revisão do pedido de ligar pela rede, das campanhas Apple e dos contadores do Ao vivo | **anotado, sem mudança**: o pedido marcado fica "em andamento" 90 min além do prazo dos jobs (a correção precisa de coluna nova); um piloto Apple que nunca atualiza segura a campanha (é a trava de segurança); o "Aguardando a TI" do Ao vivo para em 500, como o menu. Os três estão nas decisões do `RELATORIO-MANHA.md` |
| B9d | Desempenho: um volume com "% livre" acima de 100 (um sistema de arquivos que informa mais livre que o total; os volumes de rede o agente já não lê) fazia o servidor jogar fora a amostra inteira, com a CPU e a memória; numa máquina assim, nenhum gráfico | **feito**: o agente limita a 0–100; o servidor tira só o volume ruim (e os além do limite, ficando os primeiros pelo nome), sem mexer no mapa de quem chamou; `CleanPerf` conta os volumes que saíram; fuzz e testes ajustados |
| B9e | Paginação sem teto: a lista de versões do Fedora (Bodhi) seguia as páginas que o servidor dissesse | **feito**: `MaxReleasePages` = 20, com erro acima disso; teste com servidor de páginas sem fim. Os outros laços de página (Vision One, Apple, atualizações do Fedora) já tinham teto |
| B9f | Agente: com o contador de CPU voltando (iowait do Linux que diminui, contador reiniciado), a amostra saía com 0% de CPU falso | **feito**: mede de novo numa janela de 1 s, como a primeira medida; teste `TestSampleContadorQueVolta` |

## Fase 10: mais do Ao vivo (12/12/2026, depois da fase 9)

Os dashboards ao vivo foram o pedido de 12/12; com a fase 9 sem achados novos nas classes conhecidas, mais três blocos de tempo real, cada um numa PR própria.

| ID | Tarefa | Estado |
|---|---|---|
| D10 | Ao vivo: os alertas de desempenho abertos agora (os 10 mais novos: máquina, medida, valor, há quanto tempo, reconhecido ou não), com link para a máquina | **feito**: lista "Alertas abertos agora" (tabela, com "e mais N" e o link para Alertas), bloco no Personalizar. O teste pegou um defeito do D9: o cookie guardava os blocos mostrados, e todo bloco novo nascia escondido para quem já tinha personalizado; agora guarda os ocultos (cookie com nome novo; o D9 ainda não foi para release). Testes `TestPaginaAoVivoAlertasAbertos` e `TestAoVivoPersonalizar` |
| D11 | Ao vivo: os últimos jobs terminados (os 10 mais recentes nos últimos 30 min: máquina, tipo, estado, quando), para acompanhar uma campanha rodando | **feito**: `LiveJobsFinished` no banco (com o mesmo corte por `created_at` do índice) e na memória, no contrato do Ao vivo; lista "Acabaram de terminar" com o estado na cor, link para as tarefas da máquina e bloco no Personalizar. A medida de 2.000 máquinas e 50 mil jobs continua em 0,16 s. Testes `TestPaginaAoVivoJobsTerminados` e `testarAoVivo` |
| D12 | Página da máquina, aba Desempenho: mostradores do agora (CPU, memória e o volume mais cheio, da amostra mais recente) e a recarga sozinha opcional, sem JavaScript | **feito**: `perfNowGauges` (faixas: atenção 15 pontos antes do limite do alerta, crítico no limite; disco: o volume com menos livre, empate pelo nome); amostra com mais de 10 min: aviso, sem mostrador; `?ao-vivo=1` liga o meta refresh de 60 s, com "parar" no período de agora. Testes `TestAbaDesempenhoAgora` e `TestMostradoresDoAgoraDaMaquina` |
| B9g | **Defeito meu nos dashboards (fases 8 e 10):** o Ao vivo supunha medidas de minutos ("online" = falou em 5 min; médias, disco, listas e prédios com as amostras de 10 min; gráficos da última hora; mostradores da máquina com a amostra de 10 min), mas o agente só manda as medidas no check-in, de hora em hora por padrão (M1 do monitoramento). Com o padrão, o "online agora" mostraria ~8% das máquinas ligadas e as médias, ~1/6 do parque | **feito**: o "agora" é o intervalo de check-in (o parâmetro, ou 1 h) +10% +5 min (`liveWindow`): online, medidas mais recentes, prédios e os mostradores da máquina; os gráficos por minuto cobrem o dobro em horas inteiras (3 h no padrão), com o aviso de que os minutos recentes vão sendo preenchidos; textos e docs dizem o intervalo. `LiveFleet` recebe a janela (`SeenNow`). Teste `TestJanelaDoAgora` e os da página atualizados |
| B9h | Custo do Ao vivo depois do B9g: a medida mais recente de cada máquina ordenava 71 min de amostras (0,42 s com 2.000 máquinas) | **feito**: uma busca por máquina pela chave `(machine_id, at)` (LATERAL ... LIMIT 1): 0,13 s, menos que antes do B9g. Contrato do Ao vivo no PostgreSQL passa |
| B9i | Ao vivo: nas tabelas dos alertas e dos jobs terminados (D10, D11), um nome de máquina longo sem espaço empurrava as outras colunas para fora da caixa (a página não rolava de lado, mas só a coluna Máquina aparecia); visto no retrato do navegador | **feito**: o nome quebra na célula (`overflow-wrap:anywhere`), as outras colunas não quebram |
| B9j | Ao vivo (D2, D11): a série de jobs por hora e a lista dos terminados só olhavam os jobs criados nos 7 dias antes da janela ("nenhum job vive mais que isso"), mas um job pode começar até 7 dias depois de criado e ter mais 7 de prazo (e 2 h para o resultado): o de janela marcada para a semana seguinte sumia da contagem quando terminava | **feito**: `liveJobWindow` = 2 × MaxTTL + 1 dia; teste no PostgreSQL com um job criado há 10 dias (falha com a janela antiga) |

## Fase 11: desempenho e leveza (pedido de 12/12/2026, à noite)

Pedido: *"sempre busque a melhor otimização... deixando tudo fluido e leve, buscando sempre funcionar com alto desempenho usando pouco recurso da máquina e do servidor"*. Regra: medir antes, otimizar o que pesa, medir depois; cada otimização numa PR com o número.

Linha de base (12/12, PostgreSQL de teste, `TestTempoDasPaginas` com `PATCHD_TEST_PAGINAS_N=2000`): todas as páginas do painel em até 30 ms com 2.000 máquinas (a mais lenta: Patch › Geral, 30 ms frio). O painel não é o gargalo; o custo contínuo está no que os agentes fazem o tempo todo.

| ID | Tarefa | Estado |
|---|---|---|
| P1 | Log de acesso: cada pedido do canal em tempo real (a cada 45 s por agente) virava uma linha INFO: com 2.000 máquinas, ~44 linhas/s, perto de 4 milhões por dia | **feito**: o pedido do canal que deu certo vai no nível debug (os erros continuam no info; as métricas contam todos); o log só monta a linha se o nível estiver ligado. Teste `TestLogDeAcessoDoCanalSoNoDebug` |
| P2 | Cache da credencial do canal: com 1 min de TTL e o pedido a cada 45 s, metade dos pedidos ia ao banco (~22 consultas/s com 2.000 máquinas) | **feito**: TTL de 5 min, ~1 em 7 (~6/s); o painel continua limpando na hora ao aposentar, mesclar ou registrar. Teste `TestCacheDaCredencialPoupaOBanco` |
| P3 | Agente: a sentinela fazia a cada minuto a coleta completa do estado, com a lista de serviços (um processo systemctl no Linux, launchctl no macOS, a varredura do gerenciador de serviços no Windows), e só usa usuários, rede e discos | **feito**: `hoststate.CollectWatch` (sem os serviços) na sentinela; o check-in continua com a coleta completa. Em toda máquina, 1.440 processos a menos por dia (Linux e macOS). Teste `TestColetaDaSentinelaSemServicos` |
| P4 | Agente no Linux: a cada 15 min a sentinela rodava o dpkg-query ou o rpm -qa para ver se o software mudou (96 vezes por dia, quase sempre a mesma lista) | **feito**: `inventory.PackageDBStamp` (data e tamanho do /var/lib/dpkg/status ou do rpmdb, um stat) e `Watch.SoftwareStamp`: carimbo igual, não lista; lista que falhou não guarda o carimbo. Medido aqui: dpkg-query com 837 pacotes, 13 ms de CPU (~1,3 s por dia, ganho pequeno no Debian e no Ubuntu); o rpm -qa do Fedora e do RHEL, mais caro, não pôde ser medido nesta sessão. Windows fica como estava (o Registro é lido dentro do processo, e a data da chave pai não muda na atualização no lugar). Testes `TestSentinelaListaSoftwareSoQuandoOBancoMuda` e `TestCarimboDoBancoDePacotes` |
| P5 | Linha de base do agente e do que já estava otimizado (14/12) | **medido, sem mudança**: agente (binário de 12 MB, sem símbolos) com pico de 16 a 18 MB de memória e 20 a 60 ms de CPU por coleta (estado, inventário, busca) no Linux deste contêiner; envios com gzip; inventário reenviado só quando o hash muda; amostras gravadas em lote (`pgx.Batch`); CSS com cache imutável; páginas com gzip |
| P6 | Agente no Windows: a cada minuto, para cada disco, a sentinela abria o volume e fazia duas perguntas ao dispositivo (local? barramento? modelo?), respostas que não mudam | **feito**: cache por letra validado pelo número de série do volume (o GetVolumeInformation já o devolve junto com o sistema de arquivos), por até 6 h; outro disco na letra, pergunta de novo. Em cada disco, de 1.440 aberturas por dia para 4. Não medido em Windows nesta sessão (vet e build do Windows passam; o cache é testado no Linux: `TestCacheDasSondasDosVolumes`) |
| P7 | Tamanho das páginas do painel com 2.000 máquinas (a medida passou a mostrar o tamanho) | **medido, sem mudança**: de 10 a 51 KB antes do gzip (a maior, Parque, 51 KB; as listas são paginadas); a mais lenta, Patch › Geral, 36 a 42 ms |
| P8 | Detector de corrida depois dos caches novos (credencial do canal, sondas dos volumes, carimbo do software) | **feito, sem achado**: `go test -race` na suíte inteira com o PostgreSQL, 100 pacotes, nenhuma corrida |

## Fase 12: suporte N1 e N2, segurança dos dispositivos e Telegram (22 a 24/12/2026)

Pedido: *"Evolua o sistema, trazendo ideias novas que facilitam a vida do suporte n1 e n2. E segurança dos dispositivos de usuários. Evolua o telegram privado e canal de alertas"*. O dono está viajando: uma tarefa por vez, testada e mesclada no `main` por PR com o CI verde; nada de pergunta (na dúvida, o caminho mais seguro, anotado); três tentativas e pula; nada de deploy nem de `.env`.

A linha que liga as ideias: quem atende precisa, nesta ordem, **saber o que está errado** (E1), **resolver sem abrir um terminal** (E2), **ver o que mudou** (E8) e **passar o caso adiante sem perder nada** (E6, E7). E a TI precisa saber **quais computadores estão desprotegidos antes do incidente** (E3 a E5).

| ID | Tarefa | Estado |
|---|---|---|
| E1 | Diagnóstico da máquina: um botão (painel e robô), o agente só lê, o servidor diz o que está errado e o que fazer (docs/diagnostico.md) | **feito** |
| E2 | Correções rápidas: catálogo fechado (DNS, impressão, relógio, política de grupo, Windows Update), sem código livre, no painel e no robô (docs/correcoes-rapidas.md) | **feito** |
| E3 | Segurança do dispositivo: a postura de cada máquina (cifra do disco, firewall, antivírus, administradores locais, RDP, SMBv1, logon automático...), nos três sistemas; página do parque, aba da máquina e CSV (docs/seguranca-dispositivos.md) | **feito** |
| E4 | Avisos quando a segurança de uma máquina piora (canal e e-mail) e critério do Shield (desligado por padrão) | **feito** |
| E4b | Corrigir por botão o que a aba Segurança aponta (firewall, logon automático, convidado, NLA, SMBv1, WDigest, UAC) e `/seguranca` no robô | **feito** |
| E5 | Programas não autorizados: a lista é do admin (com sugestões e prévia); quem tem, aviso quando aparece, exceção por computador, remoção (docs/programas-nao-autorizados.md) | **feito** |
| E6 | Pedir ajuda pela Central: o atendimento chega com a máquina e o diagnóstico; fila no painel (N1 e N2), aviso no canal com Assumir, robô (docs/pedir-ajuda.md) | **feito** |
| E7 | Anotações da máquina (a passagem do N1 para o N2), no painel e no robô (docs/linha-do-tempo.md) | **feito** |
| E8 | Linha do tempo da máquina: o que mudou (programas, tarefas, reinícios, segurança, alertas, ajuda) | **feito** |
| E9 | Robô: `/resumo`, "avise quando ligar", recado na tela do usuário (também no painel, docs/mensagem.md), menu de comandos | **feito** |
| E10 | Canal: queda em massa por local, o que voltou ao normal, horário de silêncio, relatório da semana (docs/telegram.md) | **feito** |
| E11 | Perfil de atendimento (N1) no painel, entre a leitura e o admin (docs/perfis.md) | **feito** |
| E13 | Conversa no pedido de ajuda: a pessoa responde e diz que não resolveu; aviso no privado de quem atende, N2 e pedido esquecido (docs/pedir-ajuda.md) | **feito** |
| E14 | Avisos da TI na Central ("a internet do prédio X caiu, volta às 14h") e o canal dizendo quando vários pedidos parecem um problema só (docs/avisos.md) | **feito** |
| E15 | Atalhos no pedido de ajuda: as correções do assunto ao lado, respostas prontas e o "algo suspeito" na frente de todos (docs/pedir-ajuda.md) | **feito** |
| E16 | Bloquear a tela de um computador, pelo painel e pelo robô (docs/correcoes-rapidas.md) | **feito** |
| E17 | Investigar um computador: o que inicia sozinho (registro, tarefas, cron, systemd, launchd), extensões e pastas, numa máquina ou no parque (docs/investigar.md) | **feito** |
| E18 | Prova com servidor e agente reais (PostgreSQL, Linux) e o percurso automático dos links e botões por perfil; pedir ajuda e ver avisos pelo terminal | **feito** |
| E19 | Robô mais direto: código errado não perde a ação, menos um toque para responder, /cancelar que diz o que cancelou, lista de máquinas com a pessoa | **feito** |
| E20 | A queda em massa no painel, para quem atende sem Telegram; muitas quedas numa mensagem só, com o botão de avisar quem usa (docs/quedas.md) | **feito** |
| E21 | "Já resolvido assim": como pedidos parecidos foram resolvidos, no painel e no robô; e os computadores que mais pedem ajuda (docs/pedir-ajuda.md) | **feito** |
| E22 | Início suspeito: o agente vigia o que volta sozinho depois do reinício, e o canal avisa quando aparece um item novo com cara de golpe (docs/seguranca-dispositivos.md) | **feito** |
| E23 | O atendimento (N1) no robô do Telegram, com os limites do painel; desligado de fábrica (docs/telegram.md, docs/perfis.md) | **feito** |
| E24 | O computador que acabou de ligar atende o suporte em segundos: o canal abre na partida e entrega o que já esperava (antes, até 5 minutos) | **feito** |
| E25 | Robô: ligar um computador pela rede, com o aviso de quando ele responder; e "ligado agora" só para quem responde agora | **feito** |
| E26 | Caça a bugs com falha provocada: cada consulta ao banco falha, uma por vez, em cada página e rota do agente; uma falha do servidor não encerra mais o job como falha da máquina | **feito** |
| E27 | Números do atendimento: quanto chega, de quê, de onde, quando, e em quanto tempo a TI responde; com CSV (docs/pedir-ajuda.md) | **feito** |
| E28 | Robô: aviso da TI para um prédio só (`/avisos anexo`), e o botão de avisar no alerta "Parece um problema só" (docs/avisos.md) | **feito** |
| E29 | Evolução da segurança dos dispositivos: 30 dias por dia e por conferência, refeita do histórico; e a comparação no relatório da semana (docs/seguranca-dispositivos.md) | **feito** |
| E30 | Diagnóstico: a situação da conta de quem está conectado (bloqueada, desativada, senha vencida ou vencendo), lida pela própria máquina no domínio (docs/diagnostico.md) | **feito** |
| E31 | Clique duplo: o mesmo formulário duas vezes vale uma (painel e Pedir ajuda); testes das missões coletivas do Shield | **feito** |
| E33 | A recusa diz o motivo (Apple Business), e a falha do banco nunca aparece crua na tela nem vira culpa de quem usa; teste que envia os formulários do painel com cada consulta falhando | **feito** |
| E34 | Robô e avisos com o banco falhando: nada se repete com o banco só de leitura (disco cheio), o robô só promete avisar o que ficou guardado, e a falha não perde a ação em andamento (docs/telegram.md) | **feito** |
| E35 | Situação da conta: quem tem política de senha própria no AD (PSO) não aparece mais com a senha vencida; a orientação de trocar a senha serve ao sistema da máquina (docs/diagnostico.md) | **feito** |
| E36 | Computador perdido ou roubado: marcar (N1, painel e robô), o que fazer agora, o que estava protegido, os dados para o boletim, e o aviso com o endereço e quem usa se ele der sinal (docs/desaparecidos.md) | **feito** |
| E37 | Tente resolver agora: na Central, antes de abrir o pedido, a pessoa pede uma correção rápida que o admin liberou; quem atende vê o que ela tentou, e os números dizem quantas não viraram pedido (docs/pedir-ajuda.md) | **feito** |
| E38 | Diagnóstico: o certificado digital vencido ou vencendo, o da pessoa (sem o CPF) e o do computador (docs/diagnostico.md) | **feito** |
| E39 | Pergunta ao parque: os certificados digitais vencidos ou vencendo em 60 dias, para renovar antes do chamado (docs/investigar.md) | **feito** |
| E40 | Tentativas de senha: 20 senhas erradas ou mais do mesmo lugar em 24 h viram conferência de segurança e aviso, com a origem (ataque, ou a senha velha que trava a conta) (docs/seguranca-dispositivos.md) | **feito** |
| E41 | Meu computador: na Central, a pessoa vê antes o que vai atrapalhar o trabalho (senha, certificado digital, disco, relógio, bateria), sem termos técnicos; avisos no ícone, opcionais (docs/meu-computador.md) | **feito** |
| E42 | Não atrapalhar: a instalação e o reinício de uma campanha esperam a reunião (microfone ou câmera em uso) ou a apresentação acabar, com limite de 4 horas; desligado por padrão (docs/nao-atrapalhar.md) | **feito** |
| E43 | Foto da tela no pedido de ajuda: a pessoa fotografa (ou escolhe uma imagem), confere e manda; só quem atende abre, com registro, e a foto some 30 dias depois (docs/pedir-ajuda.md) | **feito** |
| E44 | Como fazer: guias curtos da TI na Central, com busca; o pedido mostra o guia que combina, para a pessoa e para quem atende, e a solução de um pedido vira guia (docs/como-fazer.md) | **feito** |
| E45 | Computador novo: a loja mostra os programas que a pessoa tinha no computador anterior e faltam neste; quem atende vê qual era (docs/computador-novo.md) | **feito** |
| E46 | Modo escuro no painel e na Central, para quem usa o sistema assim: gerado do próprio CSS, com o contraste conferido por teste; desligado por padrão (docs/interface-painel.md) | **feito** |
| E47 | Impressoras: a pessoa vê as do andar e do prédio dela na Central e adiciona com um clique; se o Windows recusar, o pedido de ajuda já vai escrito (docs/impressoras.md) | **feito** |
| E48 | Liberar espaço: na Central, o que ocupa o disco na conta da pessoa, com esvaziar a Lixeira e limpar os temporários antigos; nenhum documento se apaga por ali, e nada sai do computador (docs/liberar-espaco.md) | **feito** |
| E12 | Caça a bugs, testes que faltam e o relatório (RELATORIO-MANHA.md) | **feito** |

## Fase 13: segurança, suporte e inovação (22 a 24/12/2026)

Pedido: *"Você trabalha esse 2 dias sozinhos [...] Segue a ideia que eu pedir. Se não existir, cria um com as próximas tarefas. Uma tarefa por vez: termina, testa e faz commit no main. [...] Não apaga arquivo, não mexe no .env, não publica nada [...] Foque em segurança e inovação"*. As mesmas regras da Fase 12: por PR com o CI verde, nada de pergunta (na dúvida, o caminho mais seguro, anotado), três tentativas e pula, nada de deploy.

A linha que liga as ideias: a Fase 12 deixou o patchd **ver** o que está desprotegido. Esta faz o patchd **agir no incidente** (F1, F2), **tirar do atacante o que ele usa para se espalhar** (F3, F5) e **proteger a chave de tudo, que é o próprio painel** (F4). O que pode surpreender alguém nasce desligado.

| ID | Tarefa | Estado |
|---|---|---|
| F1 | Isolar da rede: o computador suspeito só fala com o servidor do patchd, com prazo e volta sozinho; painel, robô e canal (docs/isolar.md) | **feito** |
| F2 | Isca contra sequestro de arquivos: arquivos que ninguém deveria tocar; se mudarem, aviso urgente e, opcional, isolamento em segundos; desligada por padrão (docs/isca.md) | **feito** |
| F3 | Senha do administrador local: uma por computador, sorteada, guardada cifrada, revelada com motivo e trocada depois; troca automática desligada por padrão (docs/admin-local.md) | **feito** |
| F4 | Segundo fator no login do painel (aplicativo autenticador), com códigos de reserva; opcional, ou exigido do admin ou de todos; aviso quando a senha está certa e o código, não (docs/segundo-fator.md) | **feito** |
| F7 | Pedido por telefone: quem atende abre o pedido por quem ligou, com o computador da pessoa já achado e o diagnóstico na hora (docs/pedir-ajuda.md) | **feito** |
| F8 | "Demora para ligar": o tempo de partida e o que atrasa, no diagnóstico e no parque (docs/lentidao.md) | **feito** |
| F9 | Uma resposta para vários pedidos: a pane que gerou vinte se responde e se resolve de uma vez (docs/pedir-ajuda.md) | **feito** |
| F10 | Programas que fecham sozinhos: quais, em quantos computadores e em qual versão; e os computadores que caem (docs/lentidao.md) | **feito**, junto com a F8 |
| F11 | "No do colega funciona": comparar dois computadores, só com as diferenças (docs/comparar.md) | **feito** |
| F12 | Retorno combinado: o pedido vai para o fim da fila e volta na hora marcada, com lembrete no robô (docs/pedir-ajuda.md) | **feito** |
| F13 | Pastas de rede da pessoa no diagnóstico: qual não abre e por quê, aberta com a conta dela (docs/diagnostico.md) | **feito** |
| F5 | Administrador por tempo limitado: do pedido de ajuda, um clique; o direito sai sozinho na hora marcada (docs/admin-temporario.md) | **feito** |
| F14 | O CI testava uma lista de pacotes escrita à mão: cerca de 80 nunca rodavam no Windows nem no macOS. Agora rodam todos | **feito** |
| F15 | "Ontem funcionava": o pedido mostra o que mudou no computador nos três dias antes, com o que a pessoa citou na frente (docs/pedir-ajuda.md) | **feito** |
| F16 | "Como foi o atendimento?": um toque na Central depois de resolvido; o 👎 chega a quem atendeu, e os números dizem quantos gostaram (docs/pedir-ajuda.md) | **feito** |
| F17 | Quem abre o link de um aviso, ou volta com a sessão vencida, cai na página certa depois de entrar; e a resposta que não foi enviada não se perde (docs/interface-painel.md) | **feito** |
| F18 | Etiqueta com QR: a pessoa lê o nome ao telefone; na mesa, a câmera do celular abre a página do computador (docs/etiquetas.md) | **feito** |
| F19 | As perguntas certas: ao escolher o assunto, a Central pergunta o que a TI perguntaria na primeira resposta; por telefone, quem atende vê as mesmas (docs/pedir-ajuda.md) | **feito** |
| F20 | Passar pedidos para um colega: um, ou todos os seus ao sair do turno ou de férias; o robô avisa quem recebeu (docs/pedir-ajuda.md) | **feito** |
| F21 | `/pedido` no robô: quem é parado no corredor abre o pedido ali mesmo, por quem pediu (docs/pedir-ajuda.md) | **feito** |
| F22 | "Meu dia" no privado: de manhã, cada pessoa que atende recebe os próprios pedidos; `/meus` a qualquer hora (docs/telegram.md) | **feito** |
| F6 | Pen drives: o que foi ligado e em quais computadores, só o modelo e o número de série; desligado de fábrica (docs/pen-drives.md) | **feito** |
| F23 | Conviver com o ITSM da instituição: com os pedidos do patchd desligados (o padrão), eles somem também para a TI; a Central só leva ao ITSM; o resumo do computador sai pronto para colar no chamado (docs/itsm.md) | **feito** |
| F99 | Caça a bugs, testes que faltam e o relatório (RELATORIO-MANHA.md) | **feito** |

**Correção de rumo (22/12):** *"Aí está focando muito em segurança e menos em suporte"*. As tarefas de suporte (F7 a F13) passam na frente; F5 e F6 ficam para o fim.

**Segunda correção de rumo (22/12):** *"O pedido de ajuda vai acabar atrapalhando o usuário que já está acostumado a usar o ITSM nosso já consolidado"*. A fila de pedidos do patchd (F1, F7, F9, F12, F16, F19 a F22) fica como está, desligada de fábrica, e **não ganha mais recursos**. Dali em diante, o patchd ajuda quem atende pelo ITSM.

## Fase 14: testes de segurança pela OWASP (noite de 22 para 23/12/2026)

Pedido: *"Faça testes de segurança e corrija falhas encontradas baseada na owasp top 10 e demais frameworks existentes"*. As mesmas regras da Fase 13, e o relatório em `RELATORIO-2026-12-23.md`.

O modelo de ameaças (docs/seguranca.md) é de antes do terminal, da Tela remota, do robô, do relé e do segundo fator. A noite ataca primeiro essas partes. Cada falha ganha um teste que falha no código anterior; a matriz e os achados ficam em docs/seguranca-owasp.md.

| ID | Tarefa | Estado |
|---|---|---|
| O1 | Autenticação e sessão (A07): rajada contra o limite de tentativas, IPv6, sessões depois de trocar o segundo fator, conta local recriada com o mesmo nome | **feito** (4 falhas corrigidas) |
| O2 | Controle de acesso (A01 e API Top 10): uma máquina contra outra, o que cada perfil enxerga, pedidos que o servidor faz para fora | **feito** (2 falhas corrigidas; as rotas do agente seguraram) |
| O3 | Injeção (A05): SQL, comando, LDAP, cabeçalho de e-mail, planilha, Telegram, log | **feito** (1 falha corrigida, no desinstalador do Windows; o resto segurou, com teste-guarda do SQL) |
| O4 | Configuração e cadeia de suprimentos (A02, A03): CI, imagens, contêiner, TLS | **feito** (3 corrigidas; TLS e portas seguraram no servidor de pé) |
| O5 | Criptografia e integridade (A04, A08): chaves, comparações, arquivos compactados, atualização | **feito** (1 corrigida; assinaturas, chaves e pacotes seguraram) |
| O6 | Registro e exceções (A09, A10, A06): auditoria, falha aberta, consumo de recurso | **feito** (4 corrigidas) |
| O7 | Varredura dinâmica com servidor e agente de verdade; modelo de ameaças atualizado | **feito** (2 corrigidas: senha fácil da conta local e erro 500 com número grande; ZAP e varredura própria sem outro achado) |
| O8 | Caça a bugs e testes que faltam, conferindo com o ASVS 5.0, o CIS e o MITRE ATT&CK | **feito** (5 corrigidas: Central no Linux, comandos de instalação, CA do agente, comando que prendia o agente, prazo gravado antes do disco) |
| O9 | `RELATORIO-2026-12-23.md` | **feito** |

## Fase 15: evoluir o suporte a quem usa o computador (noite de 23/12/2026)

Pedido: *"busque evoluir no que e implementar o que você achar de útil para suporte a usuário"*. As mesmas regras das fases 13 e 14: uma tarefa por vez, testada, no `main` por PR com o CI verde; nada de pergunta (na dúvida, o caminho mais seguro, anotado); três tentativas e pula; nada de deploy, de `.env` nem de arquivo apagado. O relatório fica em `RELATORIO-2026-12-23-suporte.md` (o de mesmo dia sem o sufixo é o da segurança).

**O que orienta a escolha.** A instituição atende pelo ITSM, e a fila de pedidos do patchd fica desligada. O levantamento mostrou que, com ela, somem também coisas que não têm nada a ver com fila: "Tente resolver agora", por exemplo, só aparece com os pedidos ligados. Então: (1) a pessoa resolve sozinha o que é comum, **sem fila nenhuma**; (2) o que não se resolve chega ao ITSM já explicado; (3) quem atende acha em segundos quem ligou e o que está errado. Nada aqui cria uma segunda fila.

| ID | Tarefa | Estado |
|---|---|---|
| U1 | Os sistemas estão no ar? A TI cadastra os sistemas da casa; o servidor confere a cada minuto, e a Central diz "o sistema X está fora do ar desde 10h12, a TI já sabe" antes de o telefone tocar; painel, canal, robô, histórico e certificado que vai vencer (docs/sistemas.md) | **feito** |
| U2 | Resolver um problema: na Central, a pessoa escolhe o que está acontecendo, o computador confere ali mesmo e diz o que fazer; as correções liberadas deixam de depender da fila (docs/resolver.md) | **feito** |
| U3 | Chamado já escrito: o que foi conferido e tentado vai no endereço do ITSM (`{resumo}`) e no texto para colar | **feito** |
| U4 | Quem está ligando? A página da pessoa: onde ela está agora, os computadores dela, a conta, o que mudou; no painel, na busca do topo e no robô (docs/quem-ligou.md) | **feito** |
| U5 | O que quer dizer este erro? O código que aparece na tela, em português, com o que fazer; no painel, no robô e na Central (docs/codigos.md) | **feito** |
| U6 | Está lento, ou travou: na Central, o que pesa agora, o programa que não responde e como fechar (docs/resolver.md) | **feito** |
| U7 | Ninguém me ouve: som, microfone e câmera conferidos antes da reunião, com o botão de ligar (docs/resolver.md) | **feito** |
| U8 | O que mudou no meu computador: a pessoa vê o que entrou, saiu e foi corrigido, e se foi a TI (docs/meu-computador.md) | **feito** |
| U9 | Visita ao prédio: o que precisa de mão naquele lugar, numa lista só, e o que levar; no painel, no papel e no robô (docs/visita.md) | **feito** |
| U10 | Caça a bugs e testes que faltam: agente e Central de Windows executados no Wine contra um servidor de verdade; "em dia" com a busca falhando, programa da conta com a sessão fechada, erro de rede no Windows em português | **feito** |
| U11 | A VPN não conecta: a Central acha as VPNs do computador, testa o servidor, vê se o programa parou e traduz o erro da última tentativa (docs/resolver.md) | **feito** |
| U12 | Não acho um arquivo: os últimos abertos, a Lixeira, o que ficou sem salvar e a busca pelo nome; o anexo editado de dentro do e-mail ganha aviso; tudo no próprio computador (docs/resolver.md) | **feito** |
| U13 | A rede cai toda hora: quantas vezes, a hora de cada queda e a velocidade do cabo; na Central, no diagnóstico, no chamado e na visita ao prédio (docs/diagnostico.md) | **feito** |
| U14 | O projetor ou o segundo monitor não aparece: o que o computador vê e como usa, e os botões Repetir e Estender (docs/resolver.md) | **feito** |
| U15 | Manutenção programada dos sistemas: quem usa sabe na véspera, lê até quando vai durante, e o canal só avisa se ela passar da hora (docs/sistemas.md) | **feito** |
| U16 | Apertei algo sem querer: o teclado em inglês, as teclas de filtragem, a tela virada, em preto e branco ou enorme; o que está ligado, por quê, e o botão (ou o atalho) que desliga; Caps Lock e teclado também na senha que não entra (docs/resolver.md) | **feito** |
| U17 | Um arquivo só abre para leitura, ou está em uso: quem está com ele e desde quando, ou o que impede de gravar, dos últimos que a pessoa abriu (docs/resolver.md) | **feito** |
| U18 | O pen drive não aparece: se a TI o bloqueia, se o computador o vê, onde está e se dá para ler (docs/resolver.md) | **feito** |
| U19 | Segunda caça a bugs, com o servidor, os agentes e as Centrais vivos: todos os sistemas respondendo com erro não viravam queda; a página Sistemas esperava a conferência de quem não responde; um erro no cadastro escondia a manutenção marcada; as dicas levam ao outro problema num clique; varredura do painel (3.494 pedidos) e da Central (926) sem erro 500; agente e Central da versão anterior com o servidor novo | **feito** |
| U20 | Terceira caça a bugs: a Central só diz que um arquivo está livre, ou que sumiu, se conferiu; a rede de hotel que pede uma confirmação e a que está sem internet são ditas pelo que são, em vez de "ligue a VPN" (docs/resolver.md) | **feito** |
| U21 | A Central sem o servidor: Resolver um problema funciona sem internet, no hotel e com a VPN fora, em vez de mostrar só um erro; lembra o essencial na pasta da pessoa e não espera por quem não responde; o diagnóstico ganhou prazo próprio para o servidor (docs/resolver.md) | **feito** |
| U22 | Os guias Como fazer também sem o servidor: "como ligar a VPN de casa" é o que falta a quem está sem rede (docs/resolver.md) | **feito** |
| U99 | `RELATORIO-2026-12-23-suporte.md` | **feito** |

## Fase 16: macOS sem depender do Apple Business (23/12/2026)

Pedido: *"Foque na independência do Mac OS sem depender do Apple Business"*. As mesmas regras das fases 13 a 15: uma tarefa por vez, testada, no `main` por PR com o CI verde; nada de pergunta (na dúvida, o caminho mais seguro, anotado); três tentativas e pula; nada de deploy, de `.env` nem de arquivo apagado; nenhum Mac travado. O relatório fica em `RELATORIO-2026-12-23-macos.md` (já há dois do mesmo dia: o da segurança e o do suporte).

**De onde se parte.** O levantamento no código, em 23/12: sem o Apple Business, o patchd sabe tudo do Mac e quase não age nele. Lê versão, CVEs, programas, FileVault e firewall; instala programas pelo Installomator; e para aí. A atualização do macOS só anda por campanha do Apple Business. Ficam sem equivalente: reiniciar, bloquear a tela, remover programa, administrador por um tempo, isolar da rede. A tela de Macs só existe dentro do módulo da Apple.

**O limite que é da Apple, e não nosso.** No Apple Silicon, só um *dono do volume* (uma conta com o token seguro; não precisa ser administradora) autoriza a atualização do sistema. O root sozinho não basta; a única exceção é o token que o macOS entrega a um MDM. Então o caminho sem MDM é: tudo o que dá para fazer sozinho, o agente faz; o que precisa da pessoa, a Central pede do jeito mais fácil e na hora certa, com a senha digitada **só na janela do próprio macOS**, nunca numa tela do patchd. No meio do caminho apareceu uma terceira saída (MAC13): a conta de suporte de que o patchd cuida também é uma dona do volume, quando abre o disco, e autoriza pela TI.

**O que orienta a escolha.** (1) Nada exige conta na Apple, perfil nem MDM; o módulo do Apple Business continua, opcional e intocado. (2) Mac em uso não reinicia, não perde janela aberta e não baixa 4 GB na bateria ou no celular da pessoa. (3) O que o macOS reserva ao MDM é dito com todas as letras, em vez de falhar calado. (4) Cada fato do macOS é conferido num Mac de verdade (o do CI, descartável), não em fórum.

| ID | Tarefa | Estado |
|---|---|---|
| MAC0 | Sonda: os fatos do macOS 26, no Intel e no Apple Silicon, com o serviço rodando como o agente roda (docs/macos.md). O macOS 15 ficou de fora: a fila do CI não o entregou | **feito** |
| MAC1 | Atualizar o macOS pelo agente: o que não reinicia entra sozinho; a versão nova é baixada antes; no Intel, instala na janela sem ninguém usando; no Apple Silicon, fica pronta e pede a autorização da pessoa. No painel e na campanha de todas as atualizações (docs/macos.md) | **feito** |
| MAC2 | Atualizar o meu Mac, na Central: o que falta, o que impede (espaço, tomada, rede), o botão que abre a tela certa do macOS e o lembrete com prazo. Funciona sem o servidor e sem o autoatendimento (docs/macos.md) | **feito** |
| MAC3 | Macs, no painel, sem o módulo da Apple: cada Mac, a versão que o modelo aceita, o que falta e por que não atualiza; o pedido em lote e o CSV (docs/macos.md) | **feito** |
| MAC4 | Reiniciar o Mac pelo patchd (painel e robô), com aviso: os programas fecham com educação, algo por salvar cancela o reinício, e o FileVault que deixaria o Mac fora da rede vira recusa explicada (docs/macos.md) | **feito** |
| MAC5 | Correções rápidas no Mac: bloquear a tela, destravar som, Bluetooth e Finder, reparar a Atualização de Software, ligar as proteções automáticas da Apple. Todas testadas de verdade nos Macs do CI (docs/correcoes-rapidas.md) | **feito** |
| MAC6 | Remover programa do Mac, pela mesma tela dos outros (botão, campanha, duplicados, não autorizados): fecha com aviso, desiste se houver algo por salvar, leva os serviços que eram só dele e recusa o que é da Apple ou traz extensão de sistema (docs/macos.md) | **feito** |
| MAC7 | Administrador por tempo limitado e senha do administrador local, no Mac: a pessoa entra no grupo e sai na hora marcada; a conta de suporte que a TI escolher nasce em cada Mac com senha própria, guardada e trocada (docs/admin-temporario.md, docs/admin-local.md) | **feito** |
| MAC8 | FileVault sem MDM: ligar a distância com a conta de suporte, ou pela pessoa na próxima entrada; a chave de recuperação chega fechada à guarda, sai com motivo, é trocada depois de vista e conferida todo mês; quem está sem cifra, na página Macs (docs/filevault.md) | **feito** |
| MAC9 | Isolar o Mac da rede com o `pf` do próprio sistema: só o patchd e o DNS passam, com prazo, prova do bloqueio e desfazer sozinho (docs/isolar.md) | **feito** |
| MAC10 | As permissões que o macOS só dá com a mão (acesso total ao disco): o que funciona sem elas, quem está sem e o passo a passo para conceder na entrega do Mac. Virou um quadro com tudo o que falta em cada Mac para cuidar dele de longe (docs/macos.md) | **feito**, menos a prova num Mac com a proteção de integridade ligada: a do CI vem desligada |
| MAC11 | Preparar um Mac novo sem o Apple Business: o roteiro inteiro (docs/macos.md) | **feito**, junto da MAC14 |
| MAC12 | Assumir a distância a conta de suporte que já existe em todos os Macs, com a senha de hoje, guardada cifrada uma vez: cada um fica com a sua e continua abrindo o disco (docs/admin-local.md) | **feito** |
| MAC13 | Atualizar um Mac com Apple Silicon sem ninguém na frente, com a conta de suporte que abre o disco dele (docs/macos.md) | **feito**, menos a prova num Mac físico: a máquina virtual do CI não chega ao fim da instalação |
| MAC14 | Pôr um Mac no patchd sem o Apple Business: o painel monta um `.pkg` com o agente dos dois processadores, a CA e o token; o roteiro de um Mac novo, do zero (docs/macos.md) | **feito** |
| MAC15 | O agente do Mac com a mesma identidade em toda versão: o Acesso Total ao Disco, dado à mão, continua valendo depois de o agente se atualizar, sem conta de desenvolvedor na Apple (docs/macos.md) | **feito** |
| MAC16 | Bloqueio de Ativação: o agente diz se o Mac está preso à Conta Apple de alguém, e o quadro *Cuidar de longe* mostra quais, antes de a pessoa sair; passar o Mac para outra pessoa (docs/macos.md) | **feito** |
| MAC17 | Os programas dos Macs pelo painel: aprovar e atualizar sem o instalador do Windows, com 50 programas prontos, cada um instalado e reconhecido num Mac. A atualização não espera mais para sempre por um processo que só segura a tela acesa, e o Mac avisa quando a pessoa fecha o programa (docs/macos.md) | **feito** |
| MAC18 | Incluir pelo painel um programa de Mac que não vem pronto: o que os Macs têm e o Installomator sabe instalar, com o rótulo, a versão do Homebrew e a parte dela que o Mac mostra já achados (docs/macos.md) | **feito** |
| MAC19 | O Firefox e o Thunderbird atualizados no idioma que já está no Mac: os rótulos de antes traziam o inglês. O LibreOffice sai da lista pronta, porque o português dele se perde na troca (docs/macos.md) | **feito** |
| MAC20 | O programa aberto não é trocado por baixo de quem o usa, mesmo quando o processo dele não tem o nome que o Installomator procura (o GIMP roda como `gimp`): o agente confere pelo executável (docs/macos.md) | **feito** |
| MAC21 | A campanha com *fechar com aviso* vale também para os Macs: a pessoa vê a hora e tem o prazo para salvar, o programa fecha como o *Encerrar* do menu, e abre de novo depois. Com algo por salvar, nada é forçado, e o pedido é adiado (docs/macos.md) | **feito** |
| MAC98 | Caça a bugs e testes que faltam no macOS, com o agente inteiro num Mac de verdade: o instalador do painel falhava com CA própria, o removedor protegia o serviço errado do agente, o recibo de um instalador contava como programa (docs/macos.md) | **feito** |
| MAC99 | `RELATORIO-2026-12-23-macos.md` | **feito** |

## Fase 17: suporte aos computadores com Linux (noite de 24/12/2026)

Pedido: *"busque evoluir e implementar o que você achar de útil para suporte focado no Linux"*. As mesmas regras das fases 13 a 16: uma tarefa por vez, testada, no `main` por PR com o CI verde; nada de pergunta (na dúvida, o caminho mais seguro, anotado); três tentativas e pula; nada de deploy, de `.env` nem de arquivo apagado. O relatório fica em `RELATORIO-2026-12-24-linux.md`.

**De onde se parte.** O levantamento de 24/12, com o agente rodando em 13 distribuições: no Ubuntu, no Debian e no Mint, o inventário e a busca de atualizações funcionam. No RHEL, no Rocky e no Alma (9 e 10), a busca falha sempre, porque usa um comando que só o `dnf` 5 tem; no Fedora 43 também falha, porque o `dnf` 5 mudou a resposta. O openSUSE não tem inventário nem busca. Em todos, o que vem do Snap e do Flatpak (o Firefox do Ubuntu, por exemplo) não aparece. E faltam no Linux o que o Windows e o Mac já têm: instalar programa pelo painel e pela Central, administrador por um tempo, conta de suporte, tela remota e as correções rápidas próprias do sistema.

**O que orienta a escolha.** (1) Primeiro o que está quebrado, depois o que falta. (2) O que o atendimento repete: pacote quebrado, `/boot` cheio, som, rede, login do domínio, programa que a pessoa não consegue instalar. (3) Nada vem de fora: só os repositórios que a máquina já tem, com a assinatura da distribuição. (4) Cada fato é conferido num Linux de verdade (contêineres das distribuições e o Ubuntu do CI, com o `systemd`).

| ID | Tarefa | Estado |
|---|---|---|
| LIN0 | Sonda: o agente de hoje em 13 distribuições, e como serviço num Ubuntu de verdade | **feito** |
| LIN1 | Atualizações no RHEL, Rocky, Alma e Oracle (`dnf` 4) e no Fedora de hoje (`dnf` 5.2): a busca e a instalação falhavam. Conferido em seis delas, buscando, instalando e buscando de novo (docs/linux.md) | **feito** |
| LIN2 | O que o serviço do agente não alcançava no Linux por causa das próprias proteções: o terminal e os scripts não mexiam na pasta das pessoas, a limpeza olhava um `/tmp` vazio, as iscas e a Central no menu nunca eram postas. Tudo isso roda agora fora delas (docs/linux.md) | **feito** |
| LIN3 | Reparar o gerenciador de pacotes: instalação pela metade, dependência quebrada, lista de pacotes estragada, `/boot` cheio de kernel velho; e o diagnóstico que aponta para ela. Um repositório de fora quebrado não segura mais as atualizações do sistema (docs/linux.md) | **feito** |
| LIN4 | Correções rápidas do Linux: som, Bluetooth, barra e área de trabalho travadas, login do domínio, conta travada por senha errada. A da rede ficou de fora: sem rede, o pedido nem chega ao computador (docs/correcoes-rapidas.md) | **feito** |
| LIN5 | Programas do Snap e do Flatpak: no inventário, na remoção, na atualização e na limpeza de disco. A lista do Linux abre com os programas do menu, pelo nome que a pessoa vê, e não com dois mil pacotes (docs/linux.md) | **feito** |
| LIN6 | Instalar programa no Linux pelo painel, pela campanha, pela Central e pelo robô, dos repositórios que a máquina já tem: 48 programas prontos, os que a TI inclui, e nada sai para o programa entrar (docs/linux.md) | **feito** |
| LIN7 | Linux, no painel: todos num lugar só, com a versão, o fim do suporte da distribuição, o reinício que falta e o que impede de cuidar de longe. O Linux sem suporte deixa de aparecer em dia (docs/linux.md) | **feito** |
| LIN8 | Administrador por um tempo no Linux (`sudo`), com o prazo escrito no próprio `sudoers` | **feito** |
| LIN9 | Conta de suporte no Linux, com senha única por computador, guardada e trocada | **feito** |
| LIN10 | Tela remota no Linux (X11), com a pergunta a quem está na máquina. No caminho, a sessão deixou de travar no limite geral de pedidos do computador, também no Windows | **feito** |
| LIN15 | Tela remota no Wayland do GNOME, a sessão padrão do Ubuntu, do Debian e do Fedora, com o que o próprio GNOME oferece | **feito** |
| LIN16 | No GNOME e no Cinnamon, a janela que pede a senha de administrador aceita a da conta de suporte, mesmo com outro administrador no computador | **feito** |
| LIN17 | A Central no Linux: som, teclado e "um programa fecha sozinho" respondem o que o computador tem; o teclado troca de arranjo e as configurações abrem num clique. As quedas passam a ser vistas no Ubuntu, no Fedora e no RHEL, também no painel | **feito** |
| LIN18 | Na Central do Linux, a pessoa instala o que a TI já aprovou e escolhe a hora de reiniciar. O reinício pedido pela TI passa a avisar na área de trabalho: antes, só nos terminais | **feito** |
| LIN11 | Instalador do agente em `.deb` e `.rpm`, montado pelo próprio servidor na página do token: `apt install` ou `dnf install`, e o computador está no painel. Tirar o pacote tira o agente | **feito** |
| LIN19 | Tela remota no GNOME: o arranjo do teclado vem do próprio Wayland. No Fedora, sem o servidor X no ar, o texto parava no meio, no primeiro sinal que pede AltGr e Shift | **feito** |
| LIN20 | Impressoras no Linux: a do andar, com um clique na Central. O cadastro aceita o endereço (`ipp://`), e quem põe a fila no computador é o agente | **feito** |
| LIN21 | SELinux: no RHEL, no Rocky, no Alma e no Fedora, falhava tudo o que o agente roda fora das proteções do serviço (instalar, atualizar, terminal, scripts, conta de suporte). Só apareceu em máquinas virtuais, com ele ligado. A entrada e a saída do comando vão direto do agente ao programa, sem passar pelo barramento do sistema: o do RHEL 8 não aceita nenhum outro jeito | **feito** |
| LIN22 | No RHEL, no Rocky, no Alma e no Fedora, a biblioteca trocada (`glibc`, `systemd`, `openssl`) também pede reinício, pelo que o próprio `dnf` diz. Antes, só o núcleo | **feito** |
| LIN23 | Com o SELinux ligado, o agente não trocava a própria versão: baixava a nova e ficava na velha, sem avisar ninguém. O atual se troca, e a página Linux diz quais dos anteriores estão presos e o comando que os solta (docs/linux.md) | **feito** |
| LIN24 | Os derivados do Debian e do Ubuntu (pedido de 24/12), reconhecidos um a um: Mint 27, LMDE, Zorin, Pop!_OS, elementary, KDE neon, TUXEDO OS, Parrot, Raspberry Pi OS, Kali, Deepin e Devuan. O agente diz de que Ubuntu ou Debian cada um é feito, e o prazo é o de quem publica as correções. O Deepin não tinha inventário; o Kali e ele, sem repositório de segurança, pareciam em dia (docs/linux.md) | **feito** |
| LIN25 | As correções do Debian e dos derivados com o número do aviso e as CVEs: o painel passa a dizer quais são exploradas. O `apt` só dizia que eram de segurança. Os avisos do Debian vêm do mesmo lugar dos do Ubuntu (docs/linux.md, docs/fontes-de-verdade.md) | **feito** |
| LIN26 | O que depende de um programa do computador (o `zenity`, o `nftables`, o `sudo`) o agente do Linux só conferia na partida: instalado pelo painel, a Tela remota do Fedora e do RHEL 10 continuava dizendo que faltava. Agora ele confere a cada contato, que vem logo depois da instalação, e o cartão traz o botão que instala o que falta | **feito** |
| LIN27 | No Fedora, o reinício por causa da biblioteca trocada (LIN22) só aparecia se alguém já tivesse usado o `dnf needs-restarting` como administrador: ele abre todos os repositórios, com listas que o computador não tem guardadas. O agente pergunta sem eles; o que está instalado basta | **feito** |
| LIN28 | Linux Mint 27 e Zorin 18 do ISO deles, em máquina virtual, com a área de trabalho de verdade (Cinnamon e GNOME no X11). Achado: na Tela remota, o texto saía errado depois que alguém trocava o arranjo do teclado no meio da sessão, porque o servidor X refaz o mapa inteiro; as teclas emprestadas agora são conferidas antes de cada texto | **feito** |
| LIN29 | Defeito achado no Zorin 18: "Destravar a barra e a área de trabalho" levava à tela "Algo deu errado" do GNOME, que só deixa sair da conta, e o painel dizia que tinha dado certo. Com as extensões dele, a barra aborta ao fechar, e o systemd de hoje conta isso como falha. Agora ela é encerrada de um jeito que não conta como falha, precisa ficar de pé para valer, e a tela de erro, se vier, aparece no resultado | **feito** |
| LIN30 | Pedido de 24/12: a atualização aprovada vai sozinha ao agente, na próxima comunicação dele com o servidor. Vale para o Windows, o Linux, o macOS e os programas; os servidores esperam a janela do prédio, e nada reinicia por causa disso. A entrega para sozinha quando a mesma correção falha em muitos computadores, e o painel diz por que cada um ainda não recebeu (docs/entrega-automatica.md) | **feito** |
| LIN31 | O Fedora ou o Ubuntu que saiu de suporte some do catálogo, e num servidor novo o painel não dizia o que faltava nele nem deixava aprovar. Achado ao provar a entrega automática no Fedora 43, sem suporte desde 2 de dezembro. Agora vale a busca do próprio computador, com o aviso (docs/linux.md) | **feito** |
| LIN32 | Uma campanha com piloto não segurava o que já vai sozinho, e nada dizia isso: quem aprovava com *Entregar já*, como vem marcado, e criava a campanha achava que estava indo aos poucos. A conferência agora diz quais atualizações estão assim, e um botão para a entrega delas e deixa só a campanha levar (docs/entrega-automatica.md) | **feito** |
| LIN33 | O freio da entrega automática, achado numa última caça: a parada se desfazia quando os resultados de outras correções enchiam a lista, ou quando se aprovava outra; uma correção parada segurava as outras do mesmo computador; e, no Windows, *Parar a entrega* na página de uma CVE não parava o KB. A parada passa a ficar gravada na aprovação (migração 0140) até alguém retomar, e vale para a correção inteira; as que pararam juntas viram um aviso só, com um botão para retomar todas (docs/entrega-automatica.md) | **feito** |
| CAN1 | Pedido de 24/12: o canal e o e-mail dizem quem aprovou o quê, por pessoa, com a nota, por onde e em quantos computadores; e quem revogou, recusou, parou ou retomou. A mensagem que pedia a aprovação passa a dizer quem decidiu cada linha, e os botões dela não somem mais quando o servidor reinicia. A entrega e a campanha que pararam dizem quem aprovou e quem criou. No caminho: o canal só com avisos do robô recebia também os três do e-mail (docs/telegram.md) | **feito** |
| LIN34 | Pedidos seguidos no mesmo computador ficavam presos em *entregue*, em qualquer sistema: do 4º em diante, o resultado esperava um relatório que o servidor só aceitava de 3 em 3 minutos. Achado na prova do openSUSE. Agora cada pedido da TI dá ao computador a licença para os relatórios que ele provoca (docs/seguranca.md) | **feito** |
| INST1 | Pedido de 24/12: instalar o agente no Windows com um arquivo só, em vez de executável, CA, token e comando. O painel monta um `.msi` na página do token: dois cliques e *Sim*, ou `msiexec /i … /qn` pela GPO ou pela ferramenta da casa. Quem instala é o próprio Windows, sem nenhum programa nosso no meio, como os antivírus esperam (AV1). A Descoberta usa o mesmo arquivo, sem PsExec e sem base64. No caminho: o `install -offline` da imagem padrão, de outubro, nunca chegou a instalar o serviço, em sistema nenhum; o CI agora prova o caminho inteiro nos três. E a instalação automática da Descoberta nunca tinha terminado num Windows de verdade: a biblioteca do WinRM usa uma conexão só, e o arquivo ficava parado atrás da espera pelo resultado. Agora leva uns três segundos (docs/instalar-no-windows.md) | **feito** |
| AV1 | Pedido de 25/12: não gerar falso positivo de antivírus. Medido com motores de verdade: o ClamAV tomava o agente do Linux pelo Ekoms, e uma regra pública do EternalRomance casava com o do Windows, as duas por coincidência de texto. O PowerShell passou a ser chamado às claras, a lista de palavras do vigia do que inicia sozinho saiu do executável, e o CI passa os executáveis por três motores. [docs/antivirus.md](docs/antivirus.md) | **feito** |
| LIN12 | Pedido de 24/12: o openSUSE, que tinha ficado de fora. No Leap 15.6 e 16.0 e no Tumbleweed, pelo `zypper`, tudo o que se faz num Ubuntu ou num Fedora: inventário, o que falta com as CVEs, a correção aprovada, os programas do painel e da Central, a remoção, o reparo e o reinício. Conferido em máquinas virtuais, com os pedidos saindo do painel (docs/linux.md) | **feito** |
| LIN13 | Debian, Mint, RHEL, Rocky, Alma e Oracle deixam de aparecer como *desconhecido*: a avaliação sai da busca da própria máquina, e dá para aprovar, atualizar e fazer campanha como no Ubuntu. O agente renova as listas do `apt` antes de buscar (docs/linux.md) | **feito** |
| LIN14 | `docs/linux.md`: tudo o que vale para o Linux, num lugar só | **feito** |
| LIN98 | Caça a bugs no Linux, com o agente posto pelo pacote em máquinas virtuais de nove versões e os pedidos feitos pelo painel: o SELinux que barrava tudo (LIN21), o teclado da Tela remota no Fedora (LIN19), a janela de avisos que o agente não percebia (LIN26), o SSSD sem domínio contado como defeito, o arquivo do `systemd-logind` que prendia o agente | **feito** |
| LIN99 | `RELATORIO-2026-12-24-linux.md` | **feito** |

## Fase 18: quem ficou sem o agente, e por quê (noite de 25/12/2026)

Pedido: *"Segue a ideia que eu pedir. Se não existir, cria um com as próximas tarefas"*. A ideia que estava em andamento era instalar o agente sem trabalho e sem assustar o antivírus (INST1 e AV1, na fase 17). Esta fase continua dali: instalar em muitos computadores só termina quando se sabe quem ficou de fora. As mesmas regras das fases 13 a 17: uma tarefa por vez, testada, no `main` por PR com o CI verde; nada de pergunta (na dúvida, o caminho mais seguro, anotado); três tentativas e pula; nada de deploy, de `.env` nem de arquivo apagado. O relatório fica em `RELATORIO-MANHA.md`.

**De onde se parte.** O instalador que ficou na GPO falha em silêncio quando o token vence: só o log do servidor sabia. Ninguém confere o parque contra o que existe de verdade (o AD, o ITSM, o patrimônio, a Trend). O computador ligado com o agente parado aparece igual ao que foi desligado. E, se o antivírus tira a Central ou o agente de um computador, o painel não diz.

**O que orienta a escolha.** (1) Dizer quem, por quê e o que fazer, onde quem atende já olha: o painel, o canal, o robô. (2) Resolver com um botão, sem ir ao computador e sem trocar arquivo na rede. (3) Nada de ler o AD pelos agentes, nem de varrer mais do que hoje: o antivírus estranha, e com razão.

| ID | Tarefa | Estado |
|---|---|---|
| INST2 | Os computadores que tentam se registrar com um token vencido, esgotado, revogado ou desconhecido aparecem em Configuração › Agente, na página inicial, no canal e no robô (`/registros`), com o motivo. **Renovar o token** dá prazo e quantidade novos ao mesmo token: o instalador que está na rede volta a servir, e o Windows que esperava entra sozinho em até 5 minutos ([docs/registros-recusados.md](docs/registros-recusados.md)) | **feito** |
| INST3 | O token de um instalador em uso avisa antes de vencer, no painel e no canal, com o botão que o renova | **feito** |
| INST4 | Quem está sem o agente: **Inventário › Sem o agente** confere o parque contra o que a Trend, os vizinhos, a Descoberta e os registros recusados já viram, e contra uma lista do AD, do ITSM ou do patrimônio, colada ou enviada. Quem não precisa dele, como um servidor, é dispensado e sai da conta ([docs/cobertura.md](docs/cobertura.md)) | **feito** |
| INST5 | O computador está ligado, mas o agente não fala: a mesma página separa o agente parado do computador desligado, diz quem o viu ligado e o que fazer; o aviso vai também na página inicial, na do computador, no `/maquina`, no `/resumo` e no relatório da semana | **feito** |
| INST6 | No Linux e no Mac, o computador sem rede ou com o token recusado também fica com o agente e entra sozinho, como no Windows (`install -wait-enroll`). Quem instala lê por que o computador ainda não apareceu. O `.deb` do painel passa a ser instalado de verdade no CI, pelo apt | **feito** |
| INST7 | Pedido de 25/12/2026, *"Não diferenciar token do relé e token interno... o token vale para qualquer um"*: um token só, que vale dentro da rede e pelo relé, com a validade e a quantidade que se quiser. Sai a escolha *Onde vale*, e todo instalador leva o endereço do relé, quando ele existe. Os tokens que já existem passam a valer dos dois lados ([docs/rele.md](docs/rele.md#51-instalar-fora-da-rede-um-token-só)) | **feito** |
| AV2 | O painel e o canal dizem quando o antivírus tirou a Central de um computador: quais, desde quando, com qual versão e o que fazer. O agente a põe de volta no máximo uma vez por dia, para não provocar uma detecção a cada partida ([docs/antivirus.md](docs/antivirus.md#o-patchd-avisa)) | **feito** |
| INST99 | Caça a bugs, testes que faltam e `RELATORIO-MANHA.md`. O relatório de 22/12 passou a se chamar `RELATORIO-2026-12-22.md` | **feito** |

## Fase 19: pentest pela OWASP e SIEM (dia 25/12/2026)

Pedido: *"Faça pentest em busca de falhas baseado no owasp e siem... quando encontrar corrija para que não ocorra mais"*. As mesmas regras das fases anteriores, e o relatório em `RELATORIO-2026-12-25.md`.

A última revisão (Fase 14) é de 23/12. Desde então entraram o agente no Mac e no Linux, os instaladores, o token que vale pela internet, a renovação, a entrega automática e a página *Sem o agente*. O ataque é só ao servidor de teste. Cada falha corrigida ganha um teste que falha no código anterior.

| ID | Tarefa | Estado |
|---|---|---|
| PT1 | O registro de computadores, agora aberto à internet pelo relé: tomar o lugar de um computador que já existe, encher o banco, disputar o token (A01, A07, API2) | feito: W24, W25 |
| PT2 | Acesso às rotas novas, por perfil e por máquina; o que cada perfil enxerga (A01, API1, API3, API5) | feito: W26 |
| PT3 | Injeção nos caminhos novos: instaladores, coletas e comandos do Linux e do Mac (A05) | feito: segurou |
| PT4 | No computador: o que um usuário comum alcança do agente no Linux e no Mac (A01, A08) | feito: W27 |
| PT5 | Varredura do servidor de pé, com o parque inventado (A02, A05, A10) | feito: W29, W30, W31 |
| SI1 | O que um SIEM precisaria ver e o patchd não registra (A09, ASVS V16) | feito |
| SI2 | Mandar os eventos de segurança a um SIEM, sem depender de programa a mais | feito: docs/siem.md |
| SI3 | Regras de detecção: o que correlacionar, com o MITRE ATT&CK | feito: 33 regras Sigma |
| PT99 | Caça a bugs, testes que faltam e o relatório | feito: `RELATORIO-2026-12-25.md` |

## Fase 20: o que a TI descobre tarde demais (dia 25/12/2026, à tarde)

Pedido: *"Você trabalhar o dia todo sozinho. Segue a ideia que eu pedir. Se não existir, cria um com as próximas tarefas."* Não veio tema: escolhi o suporte, e o que nenhuma tela responde hoje. As mesmas regras das fases anteriores, e o relatório em `RELATORIO-2026-12-25-suporte.md`.

Desde 24/12, aprovar uma atualização já instala no parque. A entrega para quando a instalação **falha**; ninguém percebe quando ela **dá certo e faz mal**.

| ID | Tarefa | Estado |
|---|---|---|
| EF0 | O CI ficou vermelho às 15:26 sem antivírus nenhum ter acusado nada: o serviço do Defender estava parado na máquina do GitHub, e o script morria em vez de dizer que ele não olhou | feito |
| EF1 | **A atualização fez mal?** O programa que começou a fechar, ou a tela azul que começou a aparecer, nos dias depois de uma atualização, em vários computadores | feito: docs/lentidao.md |
| EF2 | **Antes de formatar:** o que só existe neste computador e se perderia (arquivos fora do servidor, correio local, certificado com a chave, impressoras, pastas de rede) | feito: docs/antes-de-formatar.md |
| EF3 | **Qual trocar primeiro:** os computadores em ordem de necessidade, com o motivo, para o pedido de compra | feito: docs/renovacao.md |
| EF4 | **O mês em uma página,** para levar à chefia: o que foi atualizado, protegido e atendido | feito: docs/relatorio-do-mes.md |
| EF99 | Caça a bugs (o alarme falso de queda em massa, as contas cortadas nos 1.000 mais novos, a impressão cortada, a senha da BIOS com a página fechada no meio), testes que faltam e o relatório | feito: RELATORIO-2026-12-25-suporte.md |

## Fase 21: pedidos de 26/12/2026

| ID | Tarefa | Estado |
|---|---|---|
| CR1 | *"possibilidade de criar campanhas recorrentes, que eu possa marcar para reexecutar, sem precisar criar uma nova"*: executar de novo pela conferência já preenchida; repetir toda semana, todo mês ou dias depois da segunda terça-feira; cada execução com os equipamentos do dia e o próprio resultado; e o aviso no canal quando uma não sai (docs/campanhas-que-repetem.md) | **feito** |

## Fase 22: provisionamento de computadores (de 26 a 28/12/2026)

Pedido: *"Vejo uma oportunidade de criar um módulo chamado Provisionamento de computadores"*, com o cadastro de imagens Windows e Linux, a imagem escolhida pelo patrimônio ou pela série, o setor definido antes, a autorização do técnico para formatar, o histórico, o acompanhamento pelo Telegram e o relatório de entrega. As mesmas regras das fases anteriores: uma tarefa por vez, testada, no `main` por PR com o CI verde; na dúvida, o caminho mais seguro, anotado; três tentativas e pula. O relatório fica em `RELATORIO-MANHA.md`.

**O que orienta o desenho.** (1) O patchd não apaga disco, nem à distância nem sozinho: um erro aqui não tem volta. Quem formata é o técnico, com o instalador oficial. (2) Serve para o jeito de formatar que já existe: o computador é reconhecido quando volta com o agente, com qualquer ferramenta. (3) O que o patchd gera para o instalador é o arquivo de resposta que a Microsoft e as distribuições documentam: nada que o antivírus estranhe. (4) Nenhuma senha do domínio passa por aqui.

| ID | Tarefa | Estado |
|---|---|---|
| PROV1 | As imagens de instalação, a ficha de cada computador (pelo tombo, pela série ou pelo nome, com o setor, a sala e quem vai usar) e a história dela ([docs/provisionamento.md](docs/provisionamento.md)) | **feito** |
| PROV2 | A autorização para formatar, com prazo e com as conferências antes: caso de roubo aberto, alguém usando agora, servidor, tombo e série que não batem, o que só existe nele | **feito** |
| PROV3 | O computador que volta é reconhecido sozinho, pela série ou pelo nome, com qualquer ferramenta; o histórico de formatações, também das que ninguém registrou, com planilha | **feito** |
| PROV4 | O relatório de entrega e conformidade: o que foi pedido contra o que o computador é, o que ele tinha antes e não tem agora, guardado como estava na hora, numa folha para assinar | **feito** |
| PROV5 | O acompanhamento pelo Telegram: uma mensagem por computador no canal, que se atualiza; `/fichas` no robô, para autorizar, desfazer e registrar a entrega; o aviso por e-mail | **feito** |
| PROV6 | O pen drive do Windows: o arquivo de resposta e o agente, com um token só da ficha e a conferência da série antes de tocar no disco | **feito** |
| PROV7 | O pen drive do Linux: autoinstall (Ubuntu), kickstart (Fedora, RHEL e parentes) e preseed (Debian) | **feito** |
| PROV8 | As etapas da instalação ao vivo, e o pen drive que pergunta se a autorização ainda vale. A resposta pela rede ficou de fora: a série não é segredo, e quem a soubesse receberia o token e a senha da ficha | **feito** |
| PROV9 | Várias fichas por planilha, autorizar vários, etiqueta de bancada e os programas do setor | **feito** |
| PROV99 | Caça a bugs, testes que faltam e o relatório (`RELATORIO-MANHA.md`). O de 25/12 passou a se chamar `RELATORIO-2026-12-25-instalacao.md` | **feito** |

## Fase 23: o provisionamento, o melhor possível (noite de 27/12/2026)

Pedido: *"Agora temos uma ideia básica do módulo de provisionamento, agora evolua para deixar o melhor possível"*. As mesmas regras: uma tarefa por vez, testada, no `main` por PR com o CI verde; na dúvida, o caminho mais seguro, anotado; três tentativas e pula. O relatório fica em `RELATORIO-MANHA.md`.

**O que orienta.** O que mais toma tempo na bancada: fazer um pen drive por computador, pôr no domínio à mão, descobrir o que a pessoa tinha no computador antigo, e lembrar dos passos da casa. O patchd continua sem apagar disco e sem guardar senha do domínio.

| ID | Tarefa | Estado |
|---|---|---|
| EV1 | Um pen drive para a bancada inteira: cada computador acha a sua ficha pela série | **feito** |
| EV2 | A troca: o computador novo vai para o lugar do antigo, com o destino, a pessoa e os programas dele; a entrega compara os dois, e o antigo que continua em uso aparece | **feito** |
| EV3 | Entrar no domínio pelo pen drive, com o arquivo do `djoin`, sem senha de pessoa | **feito** |
| EV4 | O roteiro da casa: os passos que só a equipe conhece, marcados na ficha com quem fez, cobrados na autorização e na entrega; e o termo de responsabilidade, com os campos preenchidos | **feito** |
| EV5 | A bancada: todos os computadores em andamento numa tela que se atualiza, com o que pede atenção primeiro, o modo TV e o tempo que cada parte leva | **feito** |
| EV6 | O driver do disco que falta no instalador, e a pergunta antes de refazer a instalação | **feito** |
| EV99 | Caça a bugs, testes que faltam e o relatório (`RELATORIO-MANHA.md`). O de 27/12 passou a se chamar `RELATORIO-2026-12-27-provisionamento.md` | **feito** |

## Fase 24: o provisionamento, bonito e intuitivo (28/12/2026)

Pedido: *"Agora temos o módulo de provisionamento, agora evolua para deixar mais bonito e intuitivo possível"*. As mesmas regras de sempre: uma tarefa por vez, testada, no `main` por PR com o CI verde; na dúvida, o caminho mais seguro, anotado; três tentativas e pula. O relatório fica em `RELATORIO-MANHA.md`.

**O que orienta.** Fotografei as 14 telas com dados de mentira. O que atrapalhava: oito botões iguais no alto da página, sem dizer por onde começar; tabelas que não cabem no celular; e a ficha, que mostra tudo ao mesmo tempo e não diz qual é a vez de quem. Cada tela passa a responder **onde está** e **o que fazer agora**, com um botão principal só; o resto fica recolhido. Sem JavaScript, sem fonte nem ícone de fora, no claro e no escuro.

| ID | Tarefa | Estado |
|---|---|---|
| VIS1 | A moldura: as mesmas abas em todo o módulo, e a página inicial com as etapas, o caminho e o próximo passo de cada computador | **feito** |
| VIS2 | A ficha: o caminho no alto, um cartão só com o que fazer agora, o resumo ao lado | **feito** |
| VIS3 | Preparar um computador: o formulário em duas colunas, a imagem em cartões, o opcional recolhido | **feito** |
| VIS4 | O pen drive passo a passo na tela, de um e de vários | **feito** |
| VIS5 | A entrega: o que falta primeiro, com o atalho para resolver, e a folha impressa | **feito** |
| VIS6 | A bancada e o modo TV, legíveis de longe | **feito** |
| VIS7 | Imagens, histórico, planilha e roteiro no mesmo desenho, sem tabela cortada no celular | **feito** |
| VIS8 | A imagem da casa: o `.wim` já personalizado no lugar do da Microsoft, no pen drive da ficha (pedido de 28/12) | **feito** |
| VIS99 | Caça a bugs, testes que faltam e o relatório | **feito** |

## Fase 25: a BIOS e o provisionamento, com as ideias do FOG (noite de 28/12/2026)

Pedido: *"Foque no provisionamento e controle de bios. Achei esse projeto open source, com uma ideia interessante, https://fogproject.org/, analise a documentação para obter insights de ideias para implementar"*. As mesmas regras de sempre.

**O que orienta.** O FOG Project grava e aplica imagens de disco pela rede. Li a documentação dele e separei o que serve aqui: a versão mínima do firmware por modelo, a leitura da BIOS, a imagem capturada aplicada pelo DISM, e a partida que não depende de achar a tecla. O patchd continua sem apagar disco a distância, e só muda na BIOS o que está na lista fechada.

| ID | Tarefa | Estado |
|---|---|---|
| BIO1 | Reiniciar e parar na tela da BIOS, sem procurar a tecla. A primeira versão não funcionava no Windows; a prova em máquina virtual mostrou por quê | **feito** |
| BIO2 | A versão da BIOS por modelo: quem está atrasado, e a mínima que a casa exige | **feito** |
| BIO3 | A BIOS na ficha: libera o pen drive antes, traz a senha da placa e aplica o padrão na entrega | **feito** |
| BIO4 | Deixar os computadores do mesmo modelo com a BIOS de um deles | **feito** |
| BIO5 | O que mudou na BIOS e quem mudou, o aviso quando uma proteção é tirada por fora, e religar depois de faltar luz | **feito** |
| BIO6 | Os certificados do Secure Boot: quem ainda só tem os de 2011, que venceram em 2026 | **feito** |
| REDE | Instalar sem pen drive: o estudo (`docs/fog.md`). Nenhum dos três caminhos entrou: um pede mudança na rede da casa e não prova quem é o computador, outro formata de longe, o terceiro alarma o antivírus | **feito** (estudo) |
| BIO99 | A análise do FOG em `docs`, caça a bugs, testes que faltam e o relatório | **feito** |

**O que faltava** (29/12, madrugada). Pedido: *"Controle de bios que eu falei era configuração, alteração de parâmetros, senha, controle de boot"* e *"Complementar o que falta e melhorar o que já tem"*.

| ID | Tarefa | Estado |
|---|---|---|
| CB1 | O boot de um computador: ver a ordem, mudá-la, e iniciar uma vez pelo pen drive ou pela rede, sem F12, em qualquer marca | **feito** |
| CB2 | O boot do parque: quem tenta algo antes do disco, e a correção em lote | **feito** |
| CB3 | Um parâmetro em vários computadores, por prédio ou por modelo | **feito** |
| CB4 | A página única *Controle da BIOS*, e a aba BIOS com senha, inicialização e parâmetros juntos | **feito** |
| CB5 | A senha que alguém revelou: o aviso no cartão e a troca em lote | **feito** |

## Fase 26: os requisitos do provisionamento multiplataforma (29/12/2026)

Pedido: o documento *Servidor de provisionamento multiplataforma, versão 2.0*, em modo autônomo. Mudaram as regras desta fase: **commits locais no `main`, sem push**. A comparação item por item está em [docs/provisionamento-requisitos.md](docs/provisionamento-requisitos.md).

`[ ]` pendente · `[~]` em andamento · `[x]` feita e validada · `[!]` bloqueada · `[-]` adiada

**P0, perda de dados**

- [x] MP1 O plano congelado: a imagem ganha versões, e a ficha autorizada usa a que foi autorizada (A04, A07, A12, G05)
- [x] MP2 Apagar uma vez só: o segundo *começou* do mesmo pen drive para e pede decisão; sem resposta do servidor, espera (B06, C01, T06, T10)
- [x] MP3 O disco autorizado: qual é, e parar quando for outro (B04, B06, T03)

**P1, o que o documento pede e não existe**

- [x] MP4 O catálogo: produto, versão e instalador combinando; o que não foi provado aparece como experimental (A11, G06, T09)
- [x] MP5 O contrato dos instaladores e a simulação: ver tudo o que vai no pen drive, sem gerar token nem senha (A08, A10, T01)
- [x] MP6 A instalação que falha avisa, com o que o instalador escreveu (D04, D06, UBU03, RHL04)
- [x] MP7 Ler a mídia em vez de perguntar: `.wim` e ISO (A05, T11)
- [x] MP8 De onde vêm os pacotes: o espelho da casa, sem desligar a assinatura (A13, RHL03, T14)
- [x] MP9 A API de consulta, com OpenAPI (plataformas, prévia e fichas), e o `/readyz`

**P2 e P3**

- [x] MP10 Que imagem deu certo em que modelo, e a taxa de sucesso (E01, F06)
- [x] MP11 Conferir o que foi copiado para o pen drive (B05, T04)
- [x] MP12 O guia de recuperação por ponto de falha (F07)

**P4**

- [x] MP13 O pen drive ligado depois de a autorização vencer aparecia como instalação começada (defeito)
- [x] MP14 Autorizar de novo uma ficha vencida fazia o pen drive antigo voltar a valer (defeito; T03, T10)
- [x] MP15 O pen drive do Linux diz por que o servidor não responde: rede, relógio ou servidor (B02)
- [x] MP16 Na entrega, o computador que não informa nenhuma defesa aparecia como conforme (defeito; RHL04)
- [x] MP17 Na entrega, outra distribuição do Linux passava como o sistema certo (defeito)
- [x] MP99 Matriz T01 a T14 em teste, caça a bugs, relatório

## Fase 27: instalar pela ISO, como no Ivanti (pedido de 29/12/2026)

Uma ISO que liga, conecta no servidor e segue a sequência escolhida no painel ([docs/provisionamento-iso.md](docs/provisionamento-iso.md)). Decidido no pedido: quem já pode autorizar escolhe e formata na hora; as imagens já estão numa pasta de rede em cada prédio.

- [x] ISO1 Versão mínima: código na tela, sequência e disco no painel, imagem da casa pela rede, drivers do modelo, agente
- [ ] ISO2 Ensaio, que depende de vocês: montar no ADK, instalar numa máquina virtual e num computador de cada modelo
- [ ] ISO3 Depois do ensaio: Linux pela ISO, e vários computadores de uma vez

## Fase 28: rotação das senhas e controle da BIOS (29/12/2026)

Pedido: *"Melhore o controle da Bios, rotacionamento de senha e o que achar de necessário nessa ideia"*. Valem as regras da Fase 26: commits locais no `main`, sem push; na dúvida, o caminho mais seguro, anotado; três tentativas e pula.

**O que orienta.** (1) A senha do administrador local já troca sozinha por prazo e depois de vista; a da BIOS, não. (2) Uma senha errada na BIOS trava a placa: nada automático tenta duas vezes, e a troca automática para sozinha quando começa a dar errado. (3) Quanto mais a senha gira, mais a cópia de emergência envelhece: as duas andam juntas. (4) Tudo o que muda a BIOS sem uma pessoa pedir vem **desligado**.

- [x] ROT1 A senha que sumiu da BIOS aparecia como em dia (defeito); e trocar em lote a da guarda pela idade
- [x] ROT2 A troca automática: por prazo e depois de vista, com limite por dia, um computador de cada marca antes dos outros, e o freio
- [x] ROT3 A página *Rotação das senhas*: idade, próximas, paradas e por quê, da BIOS e do administrador local, com planilha
- [x] ROT4 A cópia de emergência: baixar pelo painel, saber quando ficou velha, e provar que a chave do cofre abre
- [x] ROT5 Trocar a própria chave de guarda, sem perder nenhuma senha
- [x] ROT6 O padrão da casa mantido sozinho: quem saiu dele volta, com o mesmo freio
- [x] ROT7 Desfazer uma mudança da BIOS
- [x] ROT8 A cópia de emergência leva também as chaves do FileVault dos Macs
- [x] ROT99 Caça a bugs, testes que faltam, documentos e relatório
- [x] ROT10 A primeira senha, digitada na bancada: a ficha gera uma fácil, o técnico a põe na BIOS sem senha, e a troca parte dela (pedido de 29/12)

## Fase 29: o agente que volta sozinho (pedido de 29/12/2026)

Pedido: *"técnicas de recuperação de falhas, o agente parou, ou foi excluído sem querer ou pelo antivírus, alguém finalizou o serviço e não foi o servidor tentando atualizar, algum usuário administrador excluiu o programa principal... Preciso de uma solução automática para esse problema"*.

**O que orienta.** (1) O que o sistema já sabe fazer vem primeiro: o gerenciador de serviços, o systemd, o launchd. (2) Nada que se pareça com vírus: nenhuma cópia escondida, nenhuma permissão tirada do administrador, nome e descrição que dizem o que é, e a desinstalação tira tudo de uma vez. (3) Contra o antivírus não se insiste: uma tentativa por dia, e o servidor avisa. (4) Quem para de propósito tem como dizer isso. (5) O servidor sabe o que houve em cada computador, e quem volta sempre a parar.

- [x] REC1 As regras: o que está errado, quando agir, quando esperar, quando desistir
- [x] REC2 Windows: o serviço *patchd recovery*, no mesmo executável, pelo instalador e nos computadores que já têm o agente
- [x] REC3 Linux e Mac: o temporizador do sistema, e o processo encerrado por fora
- [x] REC4 O agente que roda e não anda (travado)
- [x] REC5 A atualização interrompida no meio, e a versão nova que não fica de pé volta para a anterior
- [x] REC6 No servidor: o que houve, onde, quem precisa de uma pessoa; parâmetro para desligar; aviso
- [x] REC7 O que nada no computador resolve (o antivírus tirou o arquivo): a GPO que conserta, e o que fazer
- [x] REC99 Caça a bugs, testes que faltam, documentos e relatório

## Fase 30: desempenho e uso intuitivo (noite de 30/12/2026)

Pedido: *"Evoluir o sistema e melhorar as funcionalidades e buscar o maximo de desempenho e intuitivamente"*.

**O que orienta.** (1) Medir antes de mexer, com um parque do tamanho do de verdade: 3.500 computadores e meses de histórico, montados pelo `TestPainelComOParqueInteiro`. (2) Só vale a mudança que a segunda medida confirma. (3) Ninguém espera por uma conta que o servidor pode fazer atrás. (4) Nada de função nova só para ter função nova.

Estados: `[ ]` pendente, `[~]` em andamento, `[x]` concluída e validada, `[!]` bloqueada, `[-]` adiada.

**P0 e P1 (defeitos)**

- [x] DES9 A trava das campanhas e a do catálogo tinham o mesmo número: a sincronização parava as campanhas
- [x] DES10 `-catalog-interval` e outras três opções da linha de comando eram ignoradas
- [x] DES8 Caça a bugs nas telas principais, com o parque inteiro
- [x] DES11 Pesquisar um prédio no formulário da campanha apagava o que já estava preenchido
- [x] DES12 Padronização: a entrega procurava o computador só entre os 500 conferidos por último, e a página tinha 36 mil pixels
- [x] DES15 A campanha pausada, que espera uma decisão, sumia atrás das que se repetem todo dia

**P2 (melhorias)**

- [x] DES1 A medida: todas as páginas do painel, com o parque inteiro, tempo e consultas de cada uma
- [x] DES2 Programas do parque e duplicados: a página não espera mais pela conta
- [x] DES3 As páginas da BIOS, o relatório do mês e as outras que leem o parque: a lista guardada por 15 s vale para toda página aberta (mês de 396 para 218 ms, um computador de 39 para 10)
- [x] DES4 As páginas pesadas para o navegador: Alertas (páginas, busca, reconhecer num clique), Padronização (computadores colados), Sem o agente (páginas). As etiquetas ficam como estão: a página é para imprimir
- [x] DES5 O que roda o tempo todo, medido: 1.200 a 2.300 check-ins por segundo, e 5 ms de banco em 2 minutos com o servidor parado. Nada a mudar

**P3 (interface)**

- [x] DES6 As telas principais abertas no computador e no celular com o parque inteiro: o que confunde, o que corta

- [x] DES13 Histórico do equipamento, Apple Business e auditoria do Shield sem código interno nem data em UTC
- [x] DES14 Endereço errado e formulário recusado abrem uma página que explica, em vez de uma linha em inglês
- [x] DES16 A busca do topo também acha telas, e nenhuma busca do painel olha o acento
- [x] DES18 A Central conferida no navegador: tudo certo, menos o pedido adiado que terminava com "()"
- [x] DES17 Pacotes de scripts em português (Bundles, Run e Timeout), e zero sem cor de alerta no Ao vivo

**P4 e P5 (testes e documentos)**

- [x] DES99 Testes que faltam, `docs/saude-servidor.md` (quinta rodada) e relatório

## Fase 31: campanhas pelo robô do Telegram (noite de 30/12/2026)

Pedido: *"Possibilidade de criar e gerenciar campanhas pelo bot do telegram"*.

**O que orienta.** (1) Uma regra só: o robô monta os mesmos campos do formulário e passa pela mesma conferência do painel; nada é recalculado à parte. (2) Uma campanha mexe em muitos computadores: nada muda sem a conferência na tela e o código do autenticador, e só o administrador cria e comanda. (3) No celular se toca, não se digita: botões para tudo, texto só para o nome, os KBs e a pesquisa. (4) O que não tem volta (excluir) e o que precisa de tela grande (remover programa) continuam só no painel.

- [x] TGC1 A conferência e a criação saem da página do painel e servem aos dois, sem mudar o painel
- [x] TGC2 `/campanhas`: a lista (as pausadas primeiro) e o andamento de cada uma
- [x] TGC3 Comandar: pausar, retomar, reenviar o que falhou, cancelar, arquivar
- [x] TGC4 Criar pelo robô: o que levar, onde, piloto, quando, nome e a conferência
- [x] TGC5 As opções (reenvio, fechar programa, ligar pela rede, segurar a entrega automática) e a repetição
- [x] TGC6 Executar de novo, e as campanhas que repetem: ver e parar
- [x] TGC7 Os avisos: o botão no aviso do canal, e no privado de quem criou quando ela pausa ou termina
- [x] TGC99 Caça a bugs, testes que faltam, documentos e relatório

## Fase 32: conversar com a pessoa antes do acesso remoto (pedido de 30/12/2026, depois da Fase 31)

Pedido: *"criar um chat onde o técnico antes de acessar remotamente o equipamento ele possa conversar com o usuário logado para tentar resolver sem necessidade de acessar remotamente ou explicar por que vai acessar"*.

**O que orienta.** (1) Quem começa é sempre o técnico, a partir do computador: não nasce fila nem canal novo de abrir chamado, e o ITSM continua como está. (2) A conversa e o acesso são coisas separadas: conversar não dá acesso, e o consentimento da Tela remota continua o mesmo. (3) Aproveitar o que há (Central, recado na tela, Tela remota), sem comando novo no computador e sem mudar a assinatura dos jobs. (4) A pessoa vê sempre quem fala com ela, e pode encerrar.

- [x] CHAT0 Estudo: o que a Central, o recado na tela e a Tela remota já oferecem em cada sistema, e o desenho (docs/conversa.md)
- [x] CHAT1 Servidor e banco: a conversa por computador e por quem está logado, com prazo de guarda e registro na auditoria
- [x] CHAT2 Painel: "Conversar com a pessoa" na página do computador e ao lado da Tela remota; quem está logado, se há alguém, e se a mensagem chegou
- [x] CHAT3 No computador: a janela da conversa, com o nome de quem fala; responder e encerrar
- [x] CHAT4 Da conversa para o acesso: "Resolvido sem acessar", ou pedir o acesso com o motivo escrito, que a pessoa lê ao autorizar
- [x] CHAT99 Caça a bugs, testes que faltam, documentos e relatório

## Fase 33: a janela da conversa, para quem trabalha com três monitores (30/12/2026)

Pedido: *"é possível o chat ser igual o do teamviewer como se fosse um pop up próximo ao relógio"*, *"o mais completo possível, prezando pela beleza e algum jeito de chamar a atenção do usuário, pois como eles trabalham com 3 monitores, pode ser que não veja o chat"*.

**O que orienta.** (1) A janela é da própria Central, sem programa novo, sem biblioteca de fora e só com o que o Windows oferece a qualquer programa: nada que lembre malware. (2) Ela não rouba o teclado de quem está digitando. (3) Chamar a atenção em **todos** os monitores, e parar assim que a pessoa perceber. (4) Conversar continua não dando acesso. (5) Se a janela não abrir, fica a página de hoje; Mac e Linux seguem com ela.

- [x] JAN1 As peças que não dependem do Windows: desenho, lugar em cada monitor e a regra de quando chamar a atenção, com testes
- [x] JAN2 A janela perto do relógio: mensagens, resposta, respostas prontas, minimizar, encerrar, claro e escuro, tela com zoom
- [x] JAN3 Chamar a atenção nos três monitores: cartão em cada um, moldura, som e lembrete
- [x] JAN4 Do lado do técnico: saber se a pessoa percebeu, e o botão "Chamar a atenção"
- [x] JAN5 O pedido para ver a tela também chama a atenção, com conversa ou sem ela
- [x] JAN99 Windows de verdade (com fotos da janela), caça a bugs, documentos e relatório

## Fase 34: a senha do administrador dentro da Tela remota (pedido de 30/12/2026)

Pedido: *"quando a pessoa fizer o acesso remoto, aparecer um campo borrado com uma senha de administrador, quando o técnico clicar pra exibir, registra nos logs quem pediu, e a senha rotacional após 5 minutos automaticamente"*.

**O que orienta.** (1) A senha é a que o patchd já guarda por computador. (2) Coberta, ela não vai para o navegador; sem o registro na auditoria, não aparece. (3) A hora da troca fica no banco e vale mesmo com o servidor reiniciado ou a sessão encerrada.

- [x] SEN1 A hora da troca no banco, e a passada que troca as reveladas (de 15 em 15 segundos)
- [x] SEN2 O quadro na página da sessão: borrada, exibir, digitar na máquina, trocar já
- [x] SEN3 Testes (auditoria que não grava, outra pessoa, só ver, LAPS, conta desligada, navegador) e documentos
- [x] SEN4 A conta de fábrica desligada é ligada durante o atendimento e desligada na troca da senha (escolha do mesmo dia). Aqui o agente mudou: job `admin-local-ligar`, com o prazo gravado no computador
- [x] SEN5 No Linux e no Mac, só a troca da senha, sem desligar a conta (escolha do mesmo dia): no Linux, a mesma Tela remota; no Mac, que não a tem, a troca em 5 minutos na página do computador
- [x] SEN6 No Linux, o agente percebe quando mexem na conta de suporte (senha, bloqueio, conta apagada, `sudo`), e o servidor conserta sozinho e avisa; para na quarta vez em 7 dias (pedido do mesmo dia)

## Fase 35: exceções, servidores e menus (pedido de 31/12/2026)

Pedido: *"verifique se é possível fazer mais alguma melhoria"* nos menus; *"as VMs entrariam em exceção ou um menu paralelo"*, por causa do erro na senha da BIOS; e, nos micros das TVs, *"uma exceção nessas máquinas para não pedir autorização [...] somente o admin pode conceder [...] tudo com logs para investigação, e com motivação, com verificação para que a pessoa não coloque só um ponto pra justificar"*. Depois: o alerta de administradores sem nome.

**O que orienta.** (1) A exceção é de um computador e de uma conta, nunca da frota: com outra pessoa na tela, a pergunta volta. (2) Quem decide se pergunta é o agente, na hora. (3) O que não se aplica a uma VM não vira erro nem conta contra ninguém.

- [x] EXC1 O alerta "novo administrador: DOMÍNIO\", quando o computador não falou com o domínio
- [x] EXC2 Tela remota sem perguntar nas TVs e nos painéis: por computador, só para a conta na tela, com prazo, motivo conferido e trilha (docs/excecoes.md)
- [x] EXC3 As VMs fora do controle da BIOS sozinhas, o servidor físico por decisão de um administrador, e a lista Servidores e VMs
- [x] EXC4 Os menus: grupos que dizem o que têm dentro, a trilha do topo com os mesmos nomes, um número só em Atualizações, e nenhum texto mandando para "Automação", que não existe mais
- [x] EXC5 Resumo e planilhas: os números do `/resumo` do Telegram no painel, cada um com a lista de computadores em Excel ou CSV, com o tipo de cada um (docs/resumo.md)
- [x] EXC6 Alertas › Antivírus: os computadores em que os serviços cadastrados não estão rodando, separados entre parado e não instalado, com aviso no canal e planilha (docs/antivirus-servicos.md)
- [x] EXC7 Ataque ao robô do Telegram: estranho, botão copiado, celular do admin, outra conta, repetição, enxurrada e quem saiu da equipe; quatro correções (docs/telegram.md, "Quem tenta atacar o robô")
- [x] EXC8 Conta desativada no AD fica sem o robô e sem a sessão do painel; reativada, volta sozinha, com o mesmo vínculo (docs/contas-desativadas.md)
- [x] EXC9 Está ligado? O TTL do ping separa o computador ligado (Windows, Linux ou Mac) do desligado em que só a placa responde; o ligado sem o agente avisa no canal na hora (docs/vizinhos.md, "Está ligado?")
- [x] EXC10 As redes sem vigia no painel, com o motivo e o que fazer, e quem vigia cada uma das outras (docs/vizinhos.md, "Está ligado?")
