# 🌅 Relatório de Desenvolvimento Noturno

Documento de requisitos: *Servidor de provisionamento multiplataforma 2.0*. Atualizado a cada tarefa. O relatório anterior passou a se chamar `RELATORIO-2026-12-29-bios.md`.

## 1. Resumo executivo

| | |
|---|---|
| Início da execução | 29/12/2026, 12:06 UTC (08:06 no horário do servidor) |
| Última atualização | 29/12/2026, 13:46 UTC |
| Tempo de execução observado | 1 h 40 min |
| Tarefas concluídas | 17 (MP1 a MP17), mais a matriz de testes |
| Bugs corrigidos | 8 (os dois da entrega estão num commit só) |
| Funcionalidades implementadas | 12 |
| Testes adicionados | 31 funções de teste, além de casos novos nas que existiam |
| Commits realizados | 20, locais, no `main` |
| Tarefas bloqueadas | 1: os ensaios em máquina virtual e em equipamento |
| Estado geral | Conferência inteira sem falha. Nada foi enviado ao GitHub nem instalado em servidor |

## 2. Funcionalidades implementadas

### A ficha usa a imagem que foi autorizada

- **Descrição e objetivo:** Mudar a imagem depois da autorização mudava o que o pen drive fazia.
- **O que foi implementado:** Cada mudança no que se instala cria uma revisão, que o banco não deixa alterar. A ficha autorizada fica com a dela, e dá para voltar a uma anterior.
- **Arquivos:** `internal/provision`, `internal/store/provision.go`, migração 0163
- **Como utilizar:** *Provisionamento › Imagens*, abra uma: as revisões ficam no fim da página.
- **Como validar:** `TestPenDriveSaiDaRevisaoAutorizada`
- **Commit:** `3c58e6cf`

### Apagar sem perguntar vale uma vez, e para um disco

- **Descrição e objetivo:** Um pen drive esquecido no computador apagava tudo de novo na partida seguinte.
- **O que foi implementado:** A permissão é gasta antes de o disco ser tocado. Outra partida, outro disco ou servidor sem resposta: para e pergunta de novo sozinho. *Liberar*, na ficha, dá mais uma vez.
- **Arquivos:** `internal/provision`, `internal/linuxmedia/kit.go`, `internal/winmedia`, migrações 0164 e 0165
- **Como utilizar:** Nada a fazer. Se parar, a ficha mostra o botão *Liberar*.
- **Como validar:** `TestPenDriveApagaUmaVez`, `TestPenDriveComOutroDisco`
- **Commit:** `0a1ae740`, `b658bb13`

### Catálogo de sistemas

- **Descrição e objetivo:** Impedir o cadastro que só falharia na bancada.
- **O que foi implementado:** O sistema, a versão e o instalador precisam combinar. A imagem que nunca foi entregue aparece como experimental.
- **Arquivos:** `internal/provision/catalog.go`, migração 0166
- **Como utilizar:** Em *Imagens*, escolha o sistema na lista.
- **Como validar:** `TestCatalogoRecusaOQueNaoCombina`
- **Commit:** `f17e3695`

### Simular o pen drive

- **Descrição e objetivo:** Ver o que ele faria antes de gravar.
- **O que foi implementado:** Os passos, os arquivos e se pararia, sem gerar token nem senha.
- **Arquivos:** `internal/api/provisionpreview.go`, `internal/api/provisioninstaller.go`
- **Como utilizar:** Na ficha, *Simular o pen drive*.
- **Como validar:** `TestSimulacaoDoPenDrive`
- **Commit:** `aea7562c`

### A instalação do Linux que falha avisa

- **Descrição e objetivo:** Ela parava calada.
- **O que foi implementado:** O pen drive manda as linhas de erro do instalador, sem senha nem token. A ficha, a bancada e o canal mostram.
- **Arquivos:** `internal/linuxmedia/kit.go` e telas, migração 0167
- **Como utilizar:** Aparece na ficha.
- **Como validar:** `TestInstaladorQueFalhaAvisa`
- **Commit:** `8bf82ffb`

### Conferir a imagem contra a mídia

- **Descrição e objetivo:** Edição, número ou arquitetura errados só apareciam na instalação.
- **O que foi implementado:** Cole o que o `dism` ou o arquivo da ISO diz: o patchd lê e recusa o que não está lá.
- **Arquivos:** `internal/provision/media.go`, migração 0168
- **Como utilizar:** Em *Imagens*, campo *O que a mídia diz*.
- **Como validar:** `TestImagemConfereAMidia`
- **Commit:** `6c3faedc`

### Espelho dos pacotes por imagem

- **Descrição e objetivo:** Instalar Linux sem depender da internet.
- **O que foi implementado:** Endereço do espelho por imagem, testado antes do disco. A assinatura dos pacotes, ou o certificado, continua sendo conferida.
- **Arquivos:** `internal/linuxmedia/mirror.go`
- **Como utilizar:** Em *Imagens*, *De onde vêm os pacotes*.
- **Como validar:** `TestEspelhoQueNaoResponde`
- **Commit:** `cd8ecdd3`

### API de consulta e /readyz

- **Descrição e objetivo:** Outro programa poder ler as fichas, e o monitor saber se o banco responde.
- **O que foi implementado:** Quatro consultas em JSON, descritas em OpenAPI. Nada se autoriza por elas.
- **Arquivos:** `internal/api/provisionapi.go`, `cmd/server/ready.go`, `docs/openapi-provisionamento.json`
- **Como utilizar:** `GET /api/v1/provision/orders` com a sessão do painel; `GET /readyz`.
- **Como validar:** `TestAPIDoProvisionamento`, `TestReadyz`
- **Commit:** `938594ae`

### Resultados por modelo

- **Descrição e objetivo:** Saber que imagem já deu certo em que computador.
- **O que foi implementado:** Tela e planilha com a taxa de sucesso, por período e prédio. A autorização avisa se a imagem já falhou naquele modelo.
- **Arquivos:** `internal/api/provisionresults.go`, `internal/provision/outcome.go`
- **Como utilizar:** *Provisionamento › Histórico › Que imagem deu certo em que modelo*.
- **Como validar:** `TestResultadosPorModelo`
- **Commit:** `3bfb3c74`

### O pen drive confere os próprios arquivos

- **Descrição e objetivo:** Uma cópia pela metade só aparecia com o disco já apagado.
- **O que foi implementado:** No Linux, pelo conteúdo; no Windows, pelo tamanho.
- **Arquivos:** `internal/linuxmedia/whole.go`, `internal/winmedia/kit.go`
- **Como utilizar:** Nada a fazer. Mudança à mão no pen drive passa a ser recusada: mude a imagem no painel.
- **Como validar:** `TestPenDriveInteiro`, `TestPenDriveInteiroNoWindows`
- **Commit:** `8d6f5be9`

### Guia de recuperação

- **Descrição e objetivo:** Quem está na bancada saber o que fazer em cada parada.
- **O que foi implementado:** Uma tabela: o que se vê, como está o disco, o que fazer.
- **Arquivos:** `docs/provisionamento-recuperacao.md`
- **Como utilizar:** Leia, e deixe impresso na bancada.
- **Como validar:** Leitura; seguir uma vez num computador interrompido
- **Commit:** `83f578eb`

### O pen drive do Linux diz por que o servidor não responde

- **Descrição e objetivo:** *Não responde* não ajudava quem está na bancada.
- **O que foi implementado:** A tela separa três casos: não recebeu endereço de rede; o relógio está errado (e o certificado é recusado); tem rede, e não alcança o servidor.
- **Arquivos:** `internal/linuxmedia/kit.go`
- **Como utilizar:** Aparece sozinho, no *apagar sem perguntar*.
- **Como validar:** `TestDizPorQueOServidorNaoResponde`
- **Commit:** `925e6298`

## 3. Bugs corrigidos

### O pen drive de uma autorização vencida voltava a valer

- **Problema:** Ao autorizar de novo uma ficha vencida, o pen drive de antes podia apagar o computador com a imagem de antes.
- **Causa:** O token dele vale três dias além do prazo, e autorizar de novo não o derrubava.
- **Solução:** Autorizar de novo derruba o anterior.
- **Testes:** `TestProvisionamentoPostgres` falhou antes e passou depois
- **Commit:** `069151e3`

### Sem autorização, a ficha dizia que a instalação começou

- **Problema:** O pen drive ligado depois do prazo parava certo, mas a história registrava *A instalação começou*.
- **Causa:** O sinal era guardado sem olhar a resposta dada.
- **Solução:** Passa a dizer *ligado sem autorização valendo, e parou*. Migração 0169.
- **Testes:** `TestSinalSemAutorizacaoNaoEComeco` falhou antes e passou depois
- **Commit:** `11f05ff9`

### Mudar a imagem mudava o pen drive de fichas autorizadas

- **Problema:** Quem autorizou leu uma coisa, e o pen drive fazia outra.
- **Causa:** A ficha apontava para a imagem de agora.
- **Solução:** Revisões, e a ficha presa à que foi autorizada.
- **Testes:** `TestPenDriveSaiDaRevisaoAutorizada`
- **Commit:** `3c58e6cf`

### O pen drive esquecido apagava outra vez

- **Problema:** No Linux, com *apagar sem perguntar*, cada partida pelo pen drive apagava de novo.
- **Causa:** A permissão não tinha limite de uso.
- **Solução:** Vale uma vez.
- **Testes:** `TestPenDriveApagaUmaVez`
- **Commit:** `0a1ae740`

### O agente que não chegava ao sistema novo ficava calado

- **Problema:** A instalação terminava sem o agente, e a ficha esperava para sempre.
- **Causa:** O erro só ia para a tela do instalador.
- **Solução:** Ele avisa o patchd.
- **Testes:** `TestInstaladorQueFalhaAvisa`
- **Commit:** `8bf82ffb`

### Erro do SIEM em inglês

- **Problema:** Quando o coletor derrubava a conexão no meio do envio, o painel mostrava o erro cru do sistema.
- **Causa:** Faltavam esses casos na tradução.
- **Solução:** Diz que o SIEM fechou a conexão.
- **Testes:** `TestExplicaAConexaoQueCaiu` falhou antes e passou depois
- **Commit:** `41e39464`

### A entrega dizia "conforme" sem ter conferido

- **Problema:** O computador que não informava nenhuma defesa saía como *0 conferências em ordem*. E, no Linux, qualquer distribuição passava como o sistema certo.
- **Causa:** Só se contavam as defesas fora do lugar, e o sistema era comparado só por família.
- **Solução:** O que o agente não soube dizer aparece como *não conferido*. A distribuição e a versão principal são comparadas com as da imagem.
- **Testes:** `TestProvisionamentoEntregaLinux` (falhou antes, no caso das defesas, e passou depois), `TestSistemaQueVoltou`
- **Commit:** `49ae33c2`

## 4. Melhorias realizadas

- **Performance:** a página de resultados foi medida com 5.000 fichas: 39 ms.
- **Segurança:** permissão de apagar de uso único e presa a um disco; pen drive antigo derrubado; o que o instalador escreve passa por dois filtros de senha e token.
- **Interface:** a ficha diz por que parou e o que fazer; as telas novas foram vistas em 1280 e 390 px.
- **Arquitetura:** os quatro instaladores seguem um contrato só; um quinto entra por uma linha na tabela.
- **Estabilidade:** `/readyz` separado do `/healthz`.
- **Documentação:** guia de recuperação, OpenAPI, e a matriz T01 a T14 com o que cada teste prova.

## 5. Resultados dos testes

Contagem da última conferência, no código do último commit de correção. O Go não separa os testes por categoria; a divisão é por pacote.

| Categoria | Total | Sucesso | Falha | Não executados |
|---|---|---|---|---|
| Unitários e de scripts (todos os pacotes, menos os dois abaixo), e do painel (`internal/api`) | 2.858 | 2.841 | 0 | 17 |
| Integração (`internal/store`, com PostgreSQL 16) | 290 | 290 | 0 | 0 |
| Regressão | é a soma das duas linhas acima | | 0 | |
| Interface (layout com nomes longos e acessibilidade, no Chromium) | 2 | 2 | 0 | 0 |

- **Build:** passa. **Lint e tipagem:** `gofmt` e `go vet` sem aviso, para Linux, Windows e macOS.
- **Medida à parte:** as páginas do provisionamento com 5.000 fichas (`TestProvisionamentoComOParqueInteiro`), que se liga à parte. Passou, e está na conta acima.
- **Não executados (17):** pedem algo que este ambiente não tem ou que só se liga à mão: som, placa e teclado de verdade, `rpm`, antivírus, instalador numa máquina. Fora da conta, os testes que só existem no Windows e no macOS foram compilados, e não rodados.
- **Falhas:** nenhuma no fim. Uma preexistente apareceu e foi corrigida (a mensagem do SIEM). As que surgiram no meio do trabalho foram resolvidas antes do commit.

## 6. Histórico de commits

| Hash | Tipo | Descrição | Validação |
|---|---|---|---|
| `beace03e` | docs | Plano, contexto e matriz de requisitos | sem código |
| `3c58e6cf` | feat | A ficha autorizada guarda a revisão da imagem | conferência inteira |
| `0a1ae740` | feat | Apagar sem perguntar vale uma vez, e espera o servidor | conferência inteira |
| `b658bb13` | feat | O pen drive confere o disco, e para se for outro | conferência inteira |
| `f17e3695` | feat | O cadastro recusa o instalador que não serve | conferência inteira |
| `aea7562c` | feat | Simular o pen drive; um contrato só para os instaladores | conferência inteira |
| `41e39464` | fix | O SIEM que derruba a conexão aparece explicado | o teste falhou antes e passou depois |
| `8bf82ffb` | feat | O instalador do Linux que falha avisa | conferência inteira |
| `6c3faedc` | feat | O cadastro da imagem é conferido contra a mídia | conferência inteira |
| `cd8ecdd3` | feat | O espelho dos pacotes por imagem | conferência inteira e esquemas oficiais |
| `938594ae` | feat | API de consulta com OpenAPI, e /readyz | conferência inteira |
| `3bfb3c74` | feat | Que imagem deu certo em que modelo, com a taxa | conferida junto com as duas seguintes |
| `8d6f5be9` | feat | O pen drive confere os próprios arquivos | idem, e esquemas oficiais |
| `83f578eb` | docs | O que fazer em cada ponto em que a instalação pode parar | idem |
| `11f05ff9` | fix | O pen drive ligado sem autorização não aparece como instalação começada | conferência inteira |
| `069151e3` | fix | Autorizar de novo derruba o pen drive da autorização vencida | conferência inteira |
| `aa83c2be` | docs | Relatório, contexto e matriz de testes | sem código |
| `925e6298` | feat | O pen drive do Linux diz por que o servidor não responde | conferência inteira |
| `49ae33c2` | fix | A entrega não diz conforme do que não conferiu, nem aceita outra distribuição | conferência inteira |
| (este) | docs | Relatório final e passo a passo | sem código |

## 7. Decisões técnicas

As que valem para quem continuar estão no `CONTEXTO.md`. As três que mais mudam o uso:

- **Sem PXE.** Exigiria mexer no DHCP da casa, e a série do computador não prova quem ele é. O pen drive continua.
- **A API só consulta.** Autorizar por programa pularia os avisos que a pessoa lê antes de apagar um computador.
- **No Windows, o pen drive confere só o tamanho dos arquivos.** O instalador não traz como calcular um resumo sem usar o que os antivírus vigiam.

## 8. Problemas não resolvidos

| Descrição | Impacto | Tentativas | Motivo do bloqueio | Possível solução | Ação humana |
|---|---|---|---|---|---|
| Instalação de verdade, nos quatro sistemas, depois destas mudanças | O caminho está testado por partes, e não de ponta a ponta | Scripts do Linux rodados no `sh`; respostas validadas nos esquemas oficiais do Ubuntu e do Fedora/RHEL | Este ambiente não tem virtualização, e sem envio ao GitHub o CI não roda | Enviar o `main` numa branch e deixar o CI rodar; depois, um computador de bancada por sistema | Sim |
| Teste do pen drive do Windows (`TestConferenciaDecideQuemSegue`) | Três casos novos, de arquivo cortado, nunca rodaram | `go vet` para Windows | Só roda no Windows | O CI | Sim |
| Falha do instalador do Windows não avisa | Ela só aparece como *sem sinal* | Nenhuma | Sem rede nessa hora | Nenhuma simples | Não |
| Permissão por unidade (comarca, setor) | Quem autoriza, autoriza em todas | Nenhuma | Falta dizer quem manda em quê | Definir a regra primeiro | Sim |

## 9. Como testar as novidades

1. **Num servidor de teste**, atualize e confira se as migrações 0163 a 0170 passaram. `GET /readyz` deve dizer 200.
2. *Imagens*: abra uma, cole a saída do `dism` e grave. Troque a edição por uma que não existe: precisa recusar.
3. Crie uma ficha e use *Simular o pen drive*.
4. Autorize, gere o pen drive e **instale num computador que possa ser apagado**. Depois ligue pelo pen drive de novo: precisa parar e pedir para liberar.
5. Abra uma resposta no pen drive, mude uma letra e ligue: precisa parar dizendo o arquivo (no Windows, mude o tamanho).

## 10. Próximos passos

1. Enviar o `main` para uma branch, com PR, e ver o CI.
2. Uma instalação por sistema na bancada, preenchendo a matriz de `docs/provisionamento-requisitos.md`.
3. Atualizar o servidor.
4. Decidir se a autorização terá limite por unidade.

## 11. Estado final do projeto

| | |
|---|---|
| Branch | `main`, 20 commits à frente do GitHub |
| Último commit | o deste relatório |
| Estado do Git | limpo |
| Build e testes | passam |
| Serviços locais | nenhum do patchd; o PostgreSQL de teste é desligado ao terminar |
| Alterações pendentes | nenhuma |
| Riscos conhecidos | Instalação não provada em equipamento; pen drives antigos continuam sem as proteções novas |
| Intervenção humana | enviar ao GitHub, ensaiar na bancada, atualizar o servidor |

## 12. O que eu preciso saber ao acordar

- **Refaça os pen drives já gravados.** Os antigos continuam funcionando, e continuam sem a proteção de apagar uma vez só.
- **Não instale isto no servidor de produção antes de um teste na bancada.** Nenhuma instalação de verdade foi feita com estas mudanças.
- **Os commits só existem aqui e no arquivo entregue na conversa.** Este ambiente é temporário: guarde o arquivo.
- As fichas autorizadas antes da atualização continuam valendo, com a imagem de agora.

## 13. Depois da entrega: instalar pela ISO, como no Ivanti

Pedido do mesmo dia: uma ISO que liga, conecta no servidor e segue a sequência escolhida. **Versão mínima pronta no código, e nunca ligada num computador.**

- **O que foi implementado:** *Provisionamento › ISO*. O computador mostra um código; o técnico o escreve no painel, escolhe a sequência, a pasta de imagens e o disco. A instalação segue sozinha: imagem `.wim` pela rede,
  drivers do modelo, nome, conta, domínio e agente. Quem pode autorizar faz na hora; quem não pode precisa da ficha autorizada.
- **Arquivos:** `internal/winmedia/iso.go` e `network.go`, `internal/api/provisioniso.go` e `provisionisoui.go`, `internal/provision/sequence.go`, `internal/store/provisioniso.go`, migração 0170
- **Como validar:** `TestISONaHora`, `TestISOSemPoderAutorizar`, `TestISOAjustes`, `TestISOQueNaoDa` e `TestISOProgramaDeVerdade` (este roda o script da ISO no PowerShell, com `PATCHD_TEST_PWSH`; as ferramentas de disco são de mentira)
- **O que depende de vocês:** montar a ISO com o ADK, ensaiar numa máquina virtual e num computador de cada modelo, criar a conta que só lê a pasta de imagens, e passar o pacote no antivírus. O passo a passo:
  [docs/provisionamento-iso.md](docs/provisionamento-iso.md).
