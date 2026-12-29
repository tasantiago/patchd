# Provisionamento multiplataforma: o que o documento pede, e onde está

O documento de requisitos (versão 2.0: Windows, Debian, Ubuntu e RHEL) descreve um servidor de provisionamento. O patchd já tem o módulo
[Provisionamento](provisionamento.md): esta página diz, item por item, o que existe, o que falta e **qual é a prova**. Uma caixa só fica marcada com evidência.

Como se lê a coluna **Estado**: `[x]` feito e testado · `[~]` feito em parte · `[ ]` a fazer · `[!]` depende de alguém ou de um laboratório · `[-]` adiado, com o porquê.

## O que muda em relação ao documento

- **O patchd continua sem apagar disco a distância.** Quem apaga é o instalador da distribuição, iniciado por um pen drive que alguém pôs no computador.
- **Execução** é a *ficha*; **modelo** é a *imagem* cadastrada; **adaptador** é o *instalador* dela.
- **Instalação pela rede (PXE)** fica de fora por ora: ver F01.

## A · Controle e simulação

| Item | Estado | Onde está, ou o que falta |
|---|---|---|
| A01 Instalação reproduzível | [x] | `docker-compose.yml`, `deploy/`, migrações embutidas. O `/readyz` responde 503 sem o banco (`TestReadyz`) |
| A02 Identidade e permissões | [~] | Leitura, atendimento e administrador, conferidos na rota (`internal/api/testdata/rotas.txt`). Falta o limite por unidade |
| A03 Cadastro de equipamento | [x] | O parque, com série e UUID; série repetida, ou que não bate com o tombo, vira aviso na autorização. O MAC não autoriza nada |
| A04 Catálogo de conteúdo | [~] | Revisões que nunca são trocadas por cima (`TestPenDriveSaiDaRevisaoAutorizada`; o banco recusa alterar). O patchd guarda o que a mídia é, e não o arquivo dela |
| A05 Inspeção das mídias | [x] | `internal/provision/media.go` lê o que a mídia diz, colado no cadastro; número que não existe, ou outra arquitetura, não se grava (`TestCadastroContraAMidia`). O patchd não abre a ISO: ela não passa por ele |
| A06 Modelo de tarefas | [~] | *Sequências* da ISO: imagem, arquivo, drivers e programas do setor, com os passos em ordem fixa ([provisionamento-iso.md](provisionamento-iso.md)). Sem editor de etapas livres, que abriria a porta para rodar qualquer coisa |
| A07 Execução por alvo | [x] | Uma ficha aberta por computador, com trava no banco; a autorização congela a revisão da imagem (`testarRevisoes`) |
| A08 Console e simulação | [x] | *Simular o pen drive*, na ficha: os passos, os arquivos e se pararia, sem token nem senha de verdade (`TestSimulacaoDoPenDrive`) |
| A09 Auditoria e eventos | [x] | Trilha encadeada por hash, história da ficha, sinal repetido não duplica |
| A10 Contrato dos adaptadores | [x] | `internal/api/provisioninstaller.go`. Os quatro passam pelo mesmo teste, e um quinto, inventado, entra só pela tabela (`TestContratoDosInstaladores`) |
| A11 Seleção explícita | [x] | `internal/provision/catalog.go`: o cadastro recusa a combinação que não funciona, e diz qual seria a certa |
| A12 Conteúdo por execução | [~] | Os campos são restritos e testados. A revisão da imagem fica na ficha, e a simulação mostra o resultado |
| A13 Fontes de pacotes | [x] | O espelho por imagem, com a assinatura ou o certificado sempre conferidos (`internal/linuxmedia/mirror.go`). Falta por unidade |

## B · Identificação e autorização

| Item | Estado | Onde está, ou o que falta |
|---|---|---|
| B01 Mídias de inicialização | [~] | A mídia é a oficial, assinada; o patchd não troca kernel nem initrd. A ISO do Windows é montada por vocês com o ADK, e **nunca foi montada nem ligada aqui** |
| B02 Diagnóstico local | [x] | O pen drive diz por que parou. No Linux, quando o servidor não responde, diz se falta endereço de rede, se o relógio está errado, ou por onde ele sai e que servidor procura (`TestDizPorQueOServidorNaoResponde`). No Windows não há rede nessa hora; ele diz o que o relógio marca |
| B03 Vínculo da sessão | [x] | Token da ficha, por pen drive; o novo derruba o anterior. Na ISO, o código na tela e a chave que só o computador tem (`TestISONaHora`) |
| B04 Inspeção do destino | [x] | Bloqueia mais de um disco, removível, nenhum disco e disco que não é o conhecido com algo dentro; diz modelo, tamanho e identificador. *Disco não vazio* não bloqueia sozinho: formatar computador em uso é o caso comum, e quem autoriza é a pessoa |
| B05 Verificação dos arquivos | [~] | O pen drive confere os arquivos do pacote antes do disco: pelo conteúdo no Linux (`TestPenDriveInteiro`), pelo tamanho no Windows (`TestPenDriveInteiroNoWindows`). O espelho também. A ISO é a pessoa que confere, pelo SHA-256 |
| B06 Autorização de escrita | [x] | Vale uma vez, para um disco, gasta antes de ele ser tocado; sem resposta do servidor não apaga sozinho. No Windows, sem rede nessa hora, valem o prazo e o registro no pen drive |
| B07 Integração com instaladores | [~] | A conferência roda antes do particionamento nos três; a prova em máquina virtual depende do CI |
| B08 Entrega protegida | [x] | A resposta vai no pen drive, sem segredo na linha de partida nem em endereço |

## C · Instalação

| Item | Estado | Onde está, ou o que falta |
|---|---|---|
| C01 Operações destrutivas | [x] | Apagar sem perguntar vale uma vez (`Order.Take`); a repetição pede uma pessoa. No Windows, sem rede, quem guarda é o pen drive |
| C02 a C06 Windows | [x] | Provado em máquina virtual em 29/12/2026 (`docs/provisionamento.md`, "A nossa") |
| DEB01 a DEB03 | [~] | `internal/linuxmedia`. O vigia do registro conta a falha. Falta a máquina virtual, que depende do CI |
| UBU01 a UBU03 | [~] | Idem, com `error-commands`; a resposta passa no esquema oficial |
| RHL01 a RHL04 | [~] | Idem, com `%onerror`; passa no pykickstart do RHEL 8 ao 10. O espelho é conferido antes do disco (`TestEspelhoQueNaoResponde`). O SELinux desligado aparece na entrega (`TestProvisionamentoEntregaLinux`); o registro na Red Hat fica de fora, por levar um segredo |

## D · Primeiro boot

| Item | Estado | Onde está, ou o que falta |
|---|---|---|
| D01 Retomada autenticada | [x] | O agente se registra com o token da ficha e troca por uma credencial própria |
| D02 Aplicativos | [x] | Grupos da [Padronização](padronizacao.md) |
| D03 Falhas e repetição | [x] | O pedido repetido na mesma partida vale; outra partida não apaga (C01) |
| D04 Progresso e cancelamento | [x] | Aviso depois de 3 horas sem sinal. A ficha cancelada diz se a instalação tinha começado (`TestInstaladorParouComErro`) |
| D05 Verificação final | [x] | O relatório de entrega; o que não se sabe aparece como *não conferido* |
| D06 Eventos equivalentes | [~] | Os três do Linux contam a falha, com o que escreveram (`TestInstaladorQueFalhaAvisa`). O instalador do Windows ainda não |

## E · Piloto, F · Rede, G · Expansão

| Item | Estado | Onde está, ou o que falta |
|---|---|---|
| E01 Matriz de compatibilidade | [~] | *Resultados por modelo*, e o aviso na autorização (`TestResultadosPorModelo`). Falta a homologação em computadores de verdade |
| E02 Drivers por hardware | [~] | No pen drive, `$WinPEDriver$`, à mão. Na ISO, a pasta `drivers\Fabricante\Modelo` da rede, sozinho; o DISM dela não foi provado num computador |
| E03, E04 | [x] | Sem perguntas; domínio pelo `djoin`, sem senha |
| E05 Perfil institucional | [x] | Padronização, Vision One |
| E06 Reinstalação com dados | [x] | Folha *Antes de formatar*, cobrada na autorização |
| E07 Segurança depois | [x] | Relatório de entrega e [segurança dos dispositivos](seguranca-dispositivos.md) |
| E08 Conteúdo confiável | [~] | Agente assinado e com hash. A revisão aprovada da imagem fica na ficha |
| E09, E10 Firmware e perfis Linux | [!] | Precisa de computador de verdade |
| F01 PXE | [!] | Muda o DHCP da casa, e a série não prova quem é o computador ([fog.md](fog.md)) |
| F02 Distribuição de conteúdo | [~] | O patchd não guarda ISO nem `.wim`: diz de que pasta de rede cada computador busca |
| F03, F04 Campanhas e aprovação | [~] | Autorizar vários; falta separar quem pede de quem autoriza |
| F05 Backup | [x] | `docs/operacao.md` |
| F06 Indicadores | [x] | Histórico, CSV, tempo por etapa e a taxa de sucesso, por período e prédio (`TestResultadoDaFicha`) |
| F07 Recuperação local | [~] | [O guia por ponto de falha](provisionamento-recuperacao.md). Falta segui-lo uma vez num computador interrompido |
| G01 Captura | [x] | `docs/provisionamento-passo-a-passo.md` |
| G02 Cache nas unidades | [~] | Uma pasta de imagens por prédio, escolhida pela rede do computador (`TestPastaPelaRede`). Quem copia de um prédio para outro são vocês |
| G03 Reinstalação remota | [~] | *Só na próxima vez* pelo pen drive; sem ele, não |
| G04 Integração com o patchd | [x] | É o próprio patchd |
| G05 Versões dos modelos | [x] | Revisões, com o que mudou em cada uma e a volta a uma anterior. As autorizadas não mudam |
| G06 Novas distribuições | [x] | Uma linha no catálogo, com o instalador e a versão mínima. O derivado sem perfil só entra como *Outra ferramenta*. *Experimental* até a primeira entrega |
| G07 Imagem Linux pronta | [-] | Sem pedido; a instalação automática já serve |

## A matriz de testes (T01 a T14)

O documento pede cada caso numa máquina virtual, com registro da execução. **O que está aqui é o teste automático**: as regras do servidor rodam de verdade, e os scripts do Linux rodam no `sh` com discos de
mentira. Nenhum destes casos foi repetido numa instalação de verdade depois das mudanças desta fase: para isso falta o laboratório, e a coluna da direita diz o que olhar nele.

| Caso | Teste automático | O que falta ver no laboratório |
|---|---|---|
| T01 Simulação | [x] `TestSimulacaoDoPenDrive`, `TestSimulacaoDoWindowsEDeOutraFerramenta`: a ficha, os tokens e a história não mudam | Nada: a simulação não sai do servidor |
| T02 Dois discos | [~] Linux: `TestConferencia`. Windows: `TestConferenciaDecideQuemSegue`, que só roda no Windows e **não foi rodado** nesta fase | O arquivo de controle intacto no segundo disco |
| T03 Troca de disco após a aprovação | [x] `TestPermissaoEDeUmDisco`, `TestPenDriveComOutroDisco`. No Windows, sem rede nessa hora, a pessoa confirma o disco na tela | A troca, com o computador na bancada |
| T04 Mídia ou configuração adulterada | [~] `TestPenDriveInteiro` e `TestPenDriveInteiroNoWindows`, nos arquivos do patchd. A ISO é a pessoa que confere | A mensagem na tela de cada instalador |
| T05 Reenvio de eventos | [x] `TestProvisionamentoPostgres`: o sinal repetido entra uma vez na história, e a permissão não é gasta duas | Nada |
| T06 Queda de energia durante a escrita | [x] `TestPenDriveApagaUmaVez`: a partida seguinte não apaga, e pede para liberar | Cortar a energia no meio, em cada sistema |
| T07 Reinício e pacote obrigatório ausente | [~] `TestInstaladorQueFalhaAvisa`, `TestProgramasDoSetorNaEntrega`: a falha chega à mesma ficha, e a entrega diz o que falta. O instalador do Windows não avisa que falhou | O registro de cada instalador numa falha de verdade |
| T08 Instalação completa | [!] A volta e a entrega são testadas com um agente simulado (`TestProvisionamentoCiclo`) | A instalação inteira, nos quatro |
| T09 Instalador incompatível | [x] `TestCatalogoRecusaOQueNaoCombina` | Nada |
| T10 Autorização revogada | [x] `TestEtapasDaInstalacao`, `TestSinalSemAutorizacaoNaoEComeco`. No Windows, sem rede, valem o prazo e o pen drive: revogar não o alcança | A parada na tela |
| T11 Índice WIM inválido | [x] `TestCadastroContraAMidia`, `TestImagemConfereAMidia`, quando a pessoa cola o que a mídia diz | Nada |
| T12 Preseed incompatível com a mídia | [~] `TestCatalogoRecusaOQueNaoCombina` recusa outro sistema e versão antiga. Pergunta inesperada só aparece rodando: a ficha avisa quando o sinal some | A instalação sem ninguém responder nada |
| T13 NoCloud incompleto | [x] `TestPacotesDoLinux`: `user-data` e `meta-data` sempre vão juntos. Se um deles não for copiado, o Ubuntu ignora a resposta e abre o instalador comum, que pergunta tudo e não apaga sozinho | O instalador comum abrindo, sem um dos dois |
| T14 Origem de pacotes negada | [x] `TestEspelhoQueNaoResponde`: para antes do disco e diz por quê | O repositório do RHEL recusado no meio da instalação |
