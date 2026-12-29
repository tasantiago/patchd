# Relatório final — todas as alterações do modo autônomo

Desde o início das interações autônomas (10/12/2026, 20:36 UTC) até o último commit do branch `autonomo-2026-12-10`. A base é o `main` de 10/12 (`0eedf59`). Este arquivo é gerado do histórico do git e refeito a cada entrega; o detalhe de cada mudança (o porquê, as decisões e o que foi testado) está no `RELATORIO-MANHA.md` e no `PLANO.md`.

## Como as entregas vão para o main

Pedido de 12/12: *"sempre que finalizar alguma coisa adicionar ao main e excluir a PR"*. A partir de então, cada entrega terminada (testada, com o CI verde) vai para o `main` por uma PR do branch `autonomo-2026-12-10`, mesclada logo em seguida; a PR mesclada fica fechada. Sem force push. O branch de trabalho não é apagado (ele continua recebendo as próximas entregas e, depois de cada mesclagem, não tem nada fora do `main`). Nada foi publicado: sem release e sem deploy.

## Mesclagens no main

| Mesclagem | Quando (UTC) | PR |
|---|---|---|
| `dce698a` | 12/12 16:29 | Mescla o modo autônomo de 10 a 12/12 (#29) |
| `63c5d63` | 12/12 16:48 | Desempenho: um volume ruim não descarta mais a amostra inteira (#30) |
| `00cb7fb` | 12/12 16:59 | Catálogo do Fedora: teto de páginas na lista de versões (#31) |
| `c3e1cab` | 12/12 17:08 | Agente: CPU com o contador que volta não vira 0% falso (#32) |
| `9ed7ad8` | 12/12 17:26 | Ao vivo: alertas abertos agora (e o Personalizar guardando os ocultos) (#33) |
| `eeec1a3` | 12/12 17:39 | Ao vivo: os jobs que acabaram de terminar (#34) |
| `98af4be` | 12/12 17:52 | Máquina: mostradores do agora e recarga na aba Desempenho (#35) |
| `f387592` | 12/12 18:04 | Ao vivo: o agora segue o intervalo de check-in (#36) |
| `90b0428` | 12/12 18:16 | Ao vivo: medida mais recente de cada máquina pelo índice (#37) |
| `105ead1` | 12/12 18:25 | Ao vivo: nome longo não esconde as colunas das tabelas (#38) |
| `a732fb3` | 12/12 18:39 | Ao vivo: jobs de janela da semana seguinte não somem da contagem (#39) |
| `f2e94da` | 12/12 19:10 | Servidor mais leve: canal em tempo real sem log de rotina e com menos consultas (#40) |
| `e74091b` | 14/12 12:32 | Agente mais leve: a vigia de cada minuto não lista os serviços (#41) |
| `9774b8f` | 14/12 12:48 | Agente no Linux: lista de software só quando o banco de pacotes muda (#42) |
| `8eb2291` | 14/12 12:54 | Relatórios: resumo da fase 11 (desempenho) (#43) |
| `74e5ee0` | 14/12 13:01 | Agente no Windows: a sonda de cada volume fica guardada (#44) |
| `b5bc7e8` | 14/12 13:14 | Medida das páginas com o tamanho; detector de corrida sem achados (#45) |

## Em números

- **223** commits de trabalho (mais 118 commits automáticos que só anotam o hash no relatório).
- Por tipo: fix 75, docs 67, test 40, feat 33, perf 8.

## Por fase

### 1. Primeira rodada (10/12, noite): auditoria, avisos e Shield

Trilha de auditoria à prova de adulteração (hash encadeado), aviso por e-mail das ações sensíveis, limite de senhas temporárias por admin, Inventário › Acesso remoto e a opção do Shield de mostrar só os 3 primeiros nos rankings de prédios e andares. (O que era do RustDesk saiu depois, na fase 5.)

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `64dc5a9` | 10/12 20:36 | docs: PLANO.md do trabalho autônomo (10 e 11/12) |
| `f933090` | 10/12 20:47 | feat: trilha de auditoria à prova de adulteração (hash encadeado) |
| `f8fd79c` | 10/12 20:53 | feat: aviso por e-mail das ações sensíveis da auditoria |
| `15dc4b4` | 10/12 20:55 | feat: limite de senhas temporárias do RustDesk por admin |
| `72a8f55` | 10/12 21:00 | feat: Inventário › Acesso remoto, o RustDesk da frota numa página |
| `412b857` | 10/12 21:04 | feat: Shield, opção de só os 3 primeiros nos rankings de prédios e andares |
| `e69d990` | 10/12 21:09 | test: toda ação da auditoria com rótulo (e os 37 que faltavam) |
| `0fd3634` | 10/12 21:12 | fix(agente): senha temporária sem confirmação do RustDesk é trocada na hora |
| `787d7c0` | 10/12 21:13 | docs: RELATORIO-MANHA.md e o PLANO.md fechado |

### 2. Segunda rodada (10/12, noite): a Tela remota própria

Acesso remoto do patchd sem código do RustDesk: sessões no servidor, visualizador sem JavaScript, agente do Windows (captura, teclado e mouse, consentimento), supervisão das sessões, limite por hora, teste de ponta a ponta no Chromium e fuzz.

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `3b826b1` | 10/12 21:25 | docs: análise do RustDesk e desenho da Tela remota própria |
| `289a4bd` | 10/12 21:32 | feat(tela): sessões da Tela remota no servidor e o job tela |
| `199e242` | 10/12 21:47 | feat(tela): rotas e página da Tela remota, sem JavaScript |
| `ee89738` | 10/12 21:54 | feat(tela): o lado do agente da Tela remota |
| `9392f13` | 10/12 22:01 | feat(tela): a Tela remota no agente do Windows |
| `6d4ad57` | 10/12 22:17 | test(tela): de ponta a ponta, também no Chromium; o quadro aparece na hora |
| `c4f0e48` | 10/12 22:18 | docs: relatório da segunda rodada (a Tela remota) e o plano fechado |
| `ba3dc9f` | 10/12 22:23 | feat(tela): supervisão das sessões abertas; testes dos erros do pedido |
| `fc6f7eb` | 10/12 22:25 | fix(tela): no máximo dez pedidos da Tela remota por admin por hora |
| `a96eb02` | 10/12 22:28 | feat(tela): no fim da sessão, o último quadro escurecido |
| `830a0aa` | 10/12 22:31 | test(tela): fuzz do auxiliar, das entradas e dos parâmetros do job |
| `73d330e` | 10/12 22:31 | docs: relatório com a supervisão, o limite por hora, o fim visível e o fuzz |
| `a80e17f` | 10/12 22:37 | feat(tela): botão do Gerenciador de Tarefas (Ctrl+Shift+Esc) |
| `902bad0` | 10/12 22:38 | docs: o README aponta os dois caminhos de acesso remoto |
| `121db44` | 10/12 22:39 | feat(tela): o quadro grande sai com menos qualidade (e nunca passa do limite) |
| `8d02c93` | 10/12 22:40 | docs: relatório com os últimos commits da Tela remota |
| `76f28dd` | 10/12 23:11 | test: a janela do prédio no detalhe não falha mais por acaso no Windows |
| `ecdbb8c` | 10/12 23:19 | perf(tela): o clique da Tela remota não zera a lista do Inventário |

### 3. Testes que faltavam e a terceira rodada (11/12, madrugada): os vizinhos na rede

Testes de configuração, logger, limpeza e canal local; o agente conta os vizinhos da rede (tabela ARP) e o painel mostra os sem agente em Administração › Descoberta.

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `bcae75b` | 11/12 01:39 | test: config.Secret, String, Duration e httpx.ExtendReads |
| `9be5050` | 11/12 01:43 | test: o logger (nível, formato, opções inválidas) |
| `0e345f4` | 11/12 02:31 | test: as proteções da limpeza de temporários e da credencial |
| `cffcec9` | 11/12 03:20 | test: o canal local do app do usuário no Linux e no macOS |
| `027fe04` | 11/12 03:40 | fix: o servidor guardava só 16 capacidades e perdia o desligar do Windows |
| `edcef97` | 11/12 03:41 | docs: PLANO.md, fase 5 (os vizinhos na rede) |
| `fcafd5d` | 11/12 03:47 | feat(vizinhos): protocolo e desenho |
| `f866507` | 11/12 03:52 | feat(vizinhos): o agente conta quem está em volta |
| `e2885b0` | 11/12 04:00 | feat(vizinhos): os vizinhos sem agente em Administração › Descoberta |
| `1eef132` | 11/12 04:01 | test(vizinhos): de ponta a ponta, e no Chromium |
| `00e0e34` | 11/12 04:02 | docs: relatório da terceira rodada (os vizinhos na rede) |
| `0f8b00e` | 11/12 04:08 | test: o instalador trocado não é guardado |
| `072658d` | 11/12 04:11 | fix(vizinhos): três defeitos achados na revisão |
| `f80079d` | 11/12 04:46 | fix(vizinhos): um vizinho inválido não derruba mais o estado inteiro |
| `f817076` | 11/12 04:48 | test(vizinhos): fuzz da leitura da tabela ARP |

### 4. Caça a bugs (11/12, manhã e tarde)

Estado da máquina que caía inteiro por um item ruim, textos normalizados, cache do Windows em partes, relé, segredos mascarados no log, layout e acessibilidade em todas as páginas, formulários e links conferidos contra as rotas.

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `3f6275d` | 11/12 05:38 | fix: o erro longo do RustDesk derrubava o estado inteiro da máquina |
| `2268fa3` | 11/12 05:41 | fix: a parte inválida do estado fica com a última versão boa |
| `6ce18df` | 11/12 06:34 | fix: os textos do estado normalizados, no agente e no servidor |
| `367abf7` | 11/12 07:26 | test: inventário com textos estranhos não cai inteiro |
| `175d60c` | 11/12 07:27 | fix: detalhe do erro de atalho limpo antes do relato |
| `da58496` | 11/12 07:33 | fix: grupo com nome longo demais não derruba a identidade |
| `73ae54b` | 11/12 07:35 | test: instalação automática espera também a auditoria |
| `b8f3864` | 11/12 07:39 | fix: mensagem dos vizinhos desligados aponta o parâmetro certo |
| `25a4e97` | 11/12 08:18 | fix: cache do Windows pedido em partes de até 64 arquivos |
| `c06e76a` | 11/12 08:27 | fix: túnel do Linux não derruba mais o estado da máquina |
| `54a2427` | 11/12 09:11 | fix: slogan do Shield dentro do limite da Central |
| `026279b` | 11/12 09:13 | docs: plano com as conferências do caminho servidor → agente (H16) |
| `43d082b` | 11/12 10:00 | fix: nome da Central que não vale como nome de arquivo é recusado |
| `cacb212` | 11/12 10:01 | docs: plano com a conferência dos atalhos públicos e do RustDesk (H18) |
| `d5c72c2` | 11/12 10:51 | fix: vizinhos não são coletados fora da rede (pelo relé) |
| `1f30f58` | 11/12 11:41 | fix: varredura recusada para máquina fora da rede (pelo relé) |
| `86964a0` | 11/12 11:42 | docs: plano com a conferência de dados sensíveis em log e no painel (H21) |
| `dfce1c1` | 11/12 12:29 | test: funções de sistema dos vizinhos; conferência dos CSV exportados (H22) |
| `233e8f5` | 11/12 13:20 | test: decisões da TI nos pedidos do autoatendimento (H23) |
| `45fc469` | 11/12 13:25 | test: configurações da BIOS sempre dentro da conferência (H24) |
| `5514a33` | 11/12 14:16 | fix: senha do certificado do banco mascarada no log |
| `28c05fd` | 11/12 14:17 | docs: plano com os segredos das outras configurações e a rodada de fuzz (H26) |
| `992abb1` | 11/12 15:05 | docs: resumo da caça a bugs no topo do relatório; observação dos jobs em dobro (H27) |
| `a981f9c` | 11/12 15:57 | fix: página da máquina não rola de lado com nome longo |
| `f40ae78` | 11/12 16:46 | test: conferência de layout em 32 páginas do painel (H29) |
| `58a2559` | 11/12 17:37 | fix: campo de Aposentar com nome para o leitor de tela |
| `d2a1abd` | 11/12 17:41 | test: todo formulário POST do painel aponta para uma rota POST (H31) |
| `8472c79` | 11/12 18:28 | fix: observação da aprovação com nome para o leitor de tela |
| `92aefde` | 11/12 18:31 | test: links internos do painel apontam para rotas GET (H33) |

### 5. O RustDesk sai do patchd (11/12, seu pedido)

O acesso remoto passa a ser só a Tela remota; o agente fecha uma senha temporária aberta ao atualizar.

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `fddd0d0` | 11/12 19:29 | feat: o RustDesk sai do patchd; o acesso remoto é a Tela remota |

### 6. Sugestões de programa e a caça a bugs da noite de 11/12 ao dia 12/12

Sugestão de programa no autoatendimento (servidor, Central de software, painel, aviso por e-mail, terminal, teto por máquina) e a caça a bugs: textos medidos em bytes, downloads sem SHA-256 por http, redirecionamento https→http recusado, comparações de versão que não eram ordem, amostras e estado que caíam inteiros, Vision One ligando a máquina errada, Shield, patrimônio e números que contavam só parte.

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `36b94ec` | 11/12 21:36 | fix: botões de remover e revogar com a cor de perigo |
| `70911c2` | 11/12 21:40 | fix: tabelas do Shield e do Vision One dentro da caixa que rola |
| `d32b028` | 11/12 21:41 | test: outro admin não mexe na sessão da Tela remota de alguém |
| `7e5cc73` | 11/12 21:48 | fix: nomes do Apple Business contados em caracteres, como o formulário |
| `37df1ca` | 11/12 21:53 | fix: motivo da mesclagem, nome da campanha e nota do Shield em caracteres |
| `3ad9214` | 11/12 21:58 | fix: motivo da exceção do Apple Business em caracteres |
| `b5a10f2` | 11/12 22:03 | fix: últimos textos digitados medidos em bytes; teste-guarda |
| `6fc7b19` | 11/12 22:06 | fix: a tabela em fluxo do CSV não mexe na linha de quem chama |
| `91e840e` | 11/12 22:10 | fix: instalador sem SHA-256 conhecido não é baixado por http |
| `ccf802d` | 11/12 22:12 | fix: a assinatura que preenche a organização aceita só por https |
| `24d5b2d` | 11/12 22:17 | test: a fonte Evergreen com teste, e o download confere o link e o SHA-256 |
| `a22970c` | 11/12 22:26 | feat: sugestão de programa no autoatendimento (servidor) |
| `7d35a3b` | 11/12 22:33 | feat: sugestão de programa na Central de software |
| `35340bc` | 11/12 22:42 | feat: as sugestões de programa no painel, com a resposta da TI |
| `2fabf86` | 11/12 22:45 | fix: a Central em uso só sai do caminho depois que a nova está gravada |
| `facc9bd` | 11/12 22:47 | feat: aviso por e-mail das sugestões de programa novas (opcional) |
| `04347d0` | 11/12 22:51 | feat: as sugestões de programa pelo terminal do servidor |
| `95d8a40` | 11/12 22:54 | test: a ajuda em português das opções e os itens de limpeza do Linux |
| `30de172` | 11/12 23:02 | test: as conferências do protocolo, e o endereço do relé sem caractere de controle |
| `510b6f5` | 11/12 23:07 | fix: teto de sugestões sem resposta por máquina |
| `4591e74` | 11/12 23:13 | fix: Apple Business registra a sincronização antes de abrir a credencial |
| `a2fbf97` | 11/12 23:19 | fix: uma campanha Apple com problema não para as outras |
| `c72413d` | 11/12 23:23 | test: o resto do RustDesk nulo (agente fora do Windows) não quebra |
| `54271e3` | 11/12 23:23 | docs: relatório com as decisões que ficaram para o dono |
| `c5647fa` | 11/12 23:46 | fix: o CR solto vira quebra de linha no texto da sugestão e na resposta |
| `5904d4c` | 11/12 23:52 | fix: as quebras do textarea do Apple Business chegam como LF |
| `11461cd` | 11/12 23:57 | test: fuzzing da transitividade da comparação de versões |
| `0441949` | 12/12 00:03 | fix: a chave tirada do nome cabe no limite da chave nas respostas |
| `a3e11a2` | 12/12 00:08 | test: fuzzing da ida e volta dos parâmetros dos jobs |
| `aba27b1` | 12/12 03:21 | test: o intervalo guardado vale na partida do agente, conferido de fato |
| `cdb3fd8` | 12/12 03:27 | test: fuzzing do nome de lugar (estável e sem depender das maiúsculas) |
| `a0e81a6` | 12/12 03:30 | fix: o agente recusa redirecionamento de https para http |
| `9f6aadd` | 12/12 03:33 | fix: o cliente OIDC recusa redirecionamento de https para http |
| `88b1284` | 12/12 04:08 | fix: a comparação de versões de terceiros é uma ordem, e duplicado ilegível não sai |
| `17d5c7b` | 12/12 04:53 | fix: as comparações de versão do winget, da Central e das respostas são ordens |
| `a009234` | 12/12 04:56 | fix: a versão mais nova do Evergreen não fica presa a uma linha ilegível |
| `7278c9e` | 12/12 05:02 | fix: as buscas de "a mais nova" não ficam presas numa versão ilegível |
| `c3eeb34` | 12/12 05:02 | docs: resumo da noite no topo da seção da caça a bugs |
| `e8c3723` | 12/12 05:34 | test: a descoberta espera a página sair do modo de varredura |
| `2b66390` | 12/12 05:40 | fix: a aba Pessoas do Shield com página no teto e a busca cortada em caracteres |
| `8d078a2` | 12/12 05:42 | test: toda rota GET com números extremos na URL, contra o PostgreSQL |
| `349b47a` | 12/12 05:44 | test: toda rota POST do painel com os campos numéricos no extremo |
| `0af46e3` | 12/12 06:19 | test: os formulários do painel com datas extremas |
| `5fe0e04` | 12/12 06:28 | fix(desempenho): uma amostra ruim não descarta mais o lote inteiro |
| `96798be` | 12/12 06:28 | docs: relatório anota a formatação pendente do descoberta.go |
| `19060aa` | 12/12 06:42 | fix(estado): um item com defeito não descarta mais o estado inteiro |
| `9e475e3` | 12/12 06:44 | test(api): guarda do NUL nos textos do agente com o PostgreSQL |
| `0441f8f` | 12/12 06:47 | fix(agente): corte do stderr e da saída do apt sem partir caractere |
| `71aa509` | 12/12 06:54 | fix(sugestões): conta local sem domínio fica restrita à máquina |
| `a0f72d2` | 12/12 06:55 | docs: relatório anota a decisão das contas locais no Shield |
| `070043d` | 12/12 07:01 | fix(sugestões): tab do texto colado vira espaço |
| `7d9033c` | 12/12 07:05 | fix(desempenho): lote só acima do limite não derruba mais o check-in |
| `ca74469` | 12/12 07:10 | fix(central): balão do ícone cortado com reticências, sem partir caractere |
| `dd00e9f` | 12/12 07:13 | test(protocol): fuzz das limpezas do estado e do desempenho |
| `d035634` | 12/12 07:16 | test(api): guarda dos textos longos em todas as rotas POST do painel |
| `21fc462` | 12/12 10:29 | test(patrimonio): fuzz do CSV do patrimônio |
| `d1d625d` | 12/12 10:31 | test(window): fuzz da janela semanal com horário de verão |
| `320c9e3` | 12/12 10:32 | docs: resumo do relatório com os achados da manhã |
| `59940fe` | 12/12 10:39 | fix(visionone): vínculo pelo IP só com endereço que identifica |
| `3eb956b` | 12/12 10:55 | fix(autoatendimento): nome da conta local vem da própria máquina |
| `bdaffa3` | 12/12 10:55 | fix(patrimonio): campo cortado sem espaço no fim |
| `ea674d4` | 12/12 11:21 | fix(relé): check-in pelo relé não grava o endereço do relé |
| `2959c7b` | 12/12 11:37 | docs: plano com o resultado do fuzz longo |
| `a4b1398` | 12/12 12:04 | fix(visionone): vínculo pelo nome só com nome único dos dois lados |
| `34e963c` | 12/12 12:07 | test(perfeval): fuzz da regra dos alertas de desempenho |
| `d041f9c` | 12/12 12:08 | docs: resumo do relatório até o B5av |
| `a56dfcb` | 12/12 12:12 | fix(shield): SID de conta local não identifica a pessoa |
| `030b993` | 12/12 12:50 | fix(identity): mais variantes de serial genérico |
| `a9800bc` | 12/12 12:53 | fix(patrimonio): nome automático do Windows não liga a um tombo |
| `a1f15df` | 12/12 12:57 | fix(patrimonio): o sufixo do Bonjour no nome do Mac não é tombo |
| `86b5f29` | 12/12 13:00 | fix(shield): presença só com sessão de console ou área de trabalho remota |
| `27ec377` | 12/12 13:32 | docs: resumo do relatório até o B5ba |
| `6bc25ac` | 12/12 13:48 | docs: plano com a rodada de testes instáveis |
| `f19f333` | 12/12 14:19 | fix(cli): rodapé das sugestões não conta as listadas como se fossem todas |
| `3d6efbf` | 12/12 14:21 | fix(cli): rodapé da fila de pedidos não conta os listados como se fossem todos |
| `a4ca747` | 12/12 14:26 | fix(painel): sugestões novas contadas além das 100 mostradas |
| `d8a6b5c` | 12/12 14:30 | fix(painel): pedidos aguardando contados além dos 100 mostrados |
| `4e5c44b` | 12/12 14:36 | fix(alertas): filtro pela medida no banco, antes do limite |
| `4acb557` | 12/12 14:40 | fix(painel): relatório do autoatendimento avisa quando passa do teto |
| `1c0cd51` | 12/12 14:44 | fix(alertas): a lista avisa quando há mais que os 500 mostrados |
| `d259ff7` | 12/12 14:44 | docs: resumo do relatório até o B5bi |
| `7029b5e` | 12/12 15:03 | docs: decisões pendentes da manhã no relatório |

### 7. Dashboards ao vivo (12/12, seu pedido)

Monitoramento › Ao vivo: mostradores tipo gauge, números, gráficos em SVG desenhados no servidor, sem JavaScript, recarga automática, modo TV, onde agir agora, saúde do servidor, por prédio e Personalizar.

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `0b17d77` | 12/12 15:04 | docs: plano da fase 8, dashboards ao vivo |
| `3b2ec86` | 12/12 15:09 | feat(painel): mostrador tipo gauge em SVG (dashboards ao vivo, D1) |
| `aa05bcd` | 12/12 15:15 | feat(store): agregados do parque para os dashboards ao vivo (D2) |
| `05fa36b` | 12/12 15:23 | feat(painel): página Ao vivo com mostradores e gráficos (D3) |
| `a9fd939` | 12/12 15:30 | feat(painel): modo TV da página Ao vivo, docs e testes no navegador (D4) |
| `a3e94cb` | 12/12 15:34 | perf(painel): cópia de 10 s da página Ao vivo e medida com 2.000 máquinas (D5) |
| `ea98a94` | 12/12 15:35 | docs: plano com as tarefas D6 a D9 da página Ao vivo |
| `77b825f` | 12/12 15:41 | feat(painel): Ao vivo mostra onde agir agora (D6) |
| `65951cf` | 12/12 15:45 | feat(painel): saúde do servidor na página Ao vivo, para o admin (D7) |
| `20742a2` | 12/12 15:55 | feat(painel): Ao vivo por prédio, com os mostradores de cada prédio (D8) |
| `cf444ea` | 12/12 16:01 | feat(painel): Ao vivo › Personalizar, os blocos que cada conta vê (D9) |
| `f215dc0` | 12/12 16:01 | docs: relatório com o resumo dos dashboards ao vivo (D1 a D9) |

### 8. Depois dos dashboards (12/12 em diante)

Caça a bugs e testes que faltavam, até segunda 14/12.

| Commit | Quando (UTC) | O que mudou |
|---|---|---|
| `c76ece6` | 12/12 16:06 | docs: RELATORIO-FINAL.md com todas as alterações do modo autônomo |
| `e9af15c` | 12/12 16:09 | test(api): conferência do servidor no ok dos jobs de update, reinício e troca de endereço |
| `41fa9dc` | 12/12 16:21 | fix(seguranca): Go 1.27.5 e golang.org/x/net v0.64.0 (GO-2026-7037 a 7052) |
| `a0a55fa` | 12/12 16:21 | docs: relatório final com os commits de B9a e B9b |
| `e2bc1d2` | 12/12 16:29 | docs: PR #29 mesclada no main; o relatório final lista as mesclagens |
| `fc63f2f` | 12/12 16:31 | docs: decisões anotadas (ligar marcado, piloto Apple, teto de 500) |
| `98278cd` | 12/12 16:40 | fix(desempenho): um volume ruim sai sozinho, sem levar a amostra (B9d) |
| `111ab82` | 12/12 16:40 | docs: relatório final atualizado para a entrega |
| `727d592` | 12/12 16:48 | docs: relatório final com a mesclagem da PR #30 |
| `afaca5d` | 12/12 16:52 | fix(catalogo): teto de páginas na lista de versões do Fedora (B9e) |
| `4e51ee5` | 12/12 16:53 | docs: relatório final atualizado para a entrega |
| `0801f6a` | 12/12 16:59 | docs: relatório final com a mesclagem da PR #31 |
| `b0aaadf` | 12/12 17:01 | fix(agente): CPU com o contador que volta não vira 0% falso (B9f) |
| `f13241f` | 12/12 17:01 | docs: relatório final atualizado para a entrega |
| `f945d66` | 12/12 17:08 | docs: relatório final com a mesclagem da PR #32 |
| `222fa7d` | 12/12 17:09 | docs: o caso do B9d é um sistema de arquivos com conta estranha, não disco de rede |
| `6344f6f` | 12/12 17:15 | feat(painel): Ao vivo mostra os alertas abertos agora (D10) |
| `e175c1b` | 12/12 17:15 | docs: relatório final atualizado para a entrega |
| `4f73d83` | 12/12 17:26 | docs: relatório final com a mesclagem da PR #33 |
| `97d6c3e` | 12/12 17:33 | feat(painel): Ao vivo mostra os jobs que acabaram de terminar (D11) |
| `34fdfc7` | 12/12 17:33 | docs: relatório final atualizado para a entrega |
| `21f48cf` | 12/12 17:39 | docs: relatório final com a mesclagem da PR #34 |
| `b232a23` | 12/12 17:45 | feat(painel): mostradores do agora na aba Desempenho da máquina (D12) |
| `8c9d464` | 12/12 17:45 | docs: relatório final atualizado para a entrega |
| `d14ad77` | 12/12 17:52 | docs: relatório final com a mesclagem da PR #35 |
| `eaebd25` | 12/12 17:54 | fix(painel): o "agora" do Ao vivo segue o intervalo de check-in (B9g) |
| `a477569` | 12/12 17:55 | docs: relatório final atualizado para a entrega |
| `09a5cca` | 12/12 18:04 | docs: relatório final com a mesclagem da PR #36 |
| `5aa46c0` | 12/12 18:09 | perf(store): medida mais recente de cada máquina pela chave, sem ordenar a janela (B9h) |
| `8536f9f` | 12/12 18:09 | docs: relatório final atualizado para a entrega |
| `6fa755c` | 12/12 18:16 | docs: relatório final com a mesclagem da PR #37 |
| `b6d50a2` | 12/12 18:19 | fix(painel): nome longo não esconde as colunas das tabelas do Ao vivo (B9i) |
| `13505aa` | 12/12 18:19 | docs: relatório final atualizado para a entrega |
| `25ff6e2` | 12/12 18:25 | docs: relatório final com a mesclagem da PR #38 |
| `78a388f` | 12/12 18:31 | fix(store): jobs de janela da semana seguinte não somem do Ao vivo (B9j) |
| `a821d08` | 12/12 18:31 | docs: relatório final atualizado para a entrega |
| `25834cf` | 12/12 18:39 | docs: relatório final com a mesclagem da PR #39 |
| `0a68cea` | 12/12 19:00 | perf(servidor): pedido do canal que deu certo fora do log info (P1) |
| `a5de276` | 12/12 19:00 | perf(servidor): credencial do canal em memória por 5 minutos (P2) |
| `53e7036` | 12/12 19:00 | docs: relatório final atualizado para a entrega |
| `1322887` | 12/12 19:10 | docs: relatório final com a mesclagem da PR #40 |
| `06ccd77` | 14/12 12:25 | perf(agente): a sentinela de cada minuto não lista os serviços (P3) |
| `415d37d` | 14/12 12:25 | docs: relatório final atualizado para a entrega |
| `603e783` | 14/12 12:32 | docs: relatório final com a mesclagem da PR #41 |
| `32f6b35` | 14/12 12:34 | perf(agente): no Linux, lista de software só quando o banco de pacotes muda (P4) |
| `9ab99ae` | 14/12 12:34 | docs: relatório final atualizado para a entrega |
| `715b298` | 14/12 12:48 | docs: relatório final com a mesclagem da PR #42 |
| `5aae70e` | 14/12 12:49 | docs: resumo da fase 11 (desempenho) e a linha de base do agente |
| `d6f6f00` | 14/12 12:49 | docs: relatório final atualizado para a entrega |
| `24108df` | 14/12 12:54 | docs: relatório final com a mesclagem da PR #43 |
| `20ea130` | 14/12 12:56 | perf(agente): no Windows, a sonda de cada volume fica guardada (P6) |
| `1f92b86` | 14/12 12:56 | docs: relatório final atualizado para a entrega |
| `4a13218` | 14/12 13:01 | docs: relatório final com a mesclagem da PR #44 |
| `a162a77` | 14/12 13:04 | test(servidor): a medida das páginas mostra o tamanho de cada uma (P7) |
| `0df595f` | 14/12 13:08 | docs: P7 e P8 (tamanho das páginas e detector de corrida, sem achados) |
| `6d1bfdd` | 14/12 13:08 | docs: relatório final atualizado para a entrega |
| `5e76cf3` | 14/12 13:14 | docs: relatório final com a mesclagem da PR #45 |
