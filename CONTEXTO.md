# Contexto para retomar o trabalho

Atualizado a cada tarefa. Quem retoma lê, nesta ordem: `CLAUDE.md`, este arquivo, as Fases 26 a 32 do `PLANO.md`, `RELATORIO-MANHA.md` e o `git log`.

## Objetivo

Das Fases 31 e 32 (noite de 30/12/2026): criar e gerenciar campanhas pelo robô do Telegram, e conversar com a pessoa antes do acesso remoto. Da Fase 30: deixar o painel mais rápido e mais fácil de usar, medindo antes e depois. Das fases anteriores: cumprir o documento *Servidor de provisionamento multiplataforma 2.0* dentro do módulo Provisionamento que já existe. Item por item: `docs/provisionamento-requisitos.md`.

## Arquitetura

Go, PostgreSQL, painel em HTML do servidor (sem JavaScript, CSP estrita). O que interessa aqui:

- `internal/provision`: as regras (imagem, ficha, estados, sinais). `internal/store/provision.go`: Postgres e o par em memória, que os testes comparam.
- `internal/winmedia` e `internal/linuxmedia`: os arquivos do pen drive de cada instalador.
- `internal/api/provision*.go`: telas e rotas. `POST /api/v1/provision/stage`: o sinal do pen drive.

## Regras desta fase

- Commit local no `main`, um por tarefa, em Conventional Commits. Desde 29/12 o `main` também vai para o GitHub, autorizado pela pessoa dona do projeto. Sem PR, sem release, sem deploy, sem apagar arquivo, sem mexer em `.env`.
- O que depende de Windows ou de Mac roda no CI: `gh workflow run scripts.yml --ref main`. O que o CI não tem (placa de verdade, antivírus da casa) fica marcado como não rodado.
- O patchd não apaga disco a distância, e nada nos computadores pode parecer vírus (`docs/antivirus.md`).

## Como conferir

`go vet ./...` (também com `GOOS=windows` e `GOOS=darwin` para `./internal/... ./cmd/agent`), `go test ./...` com `PATCHD_TEST_DATABASE_URL` num PostgreSQL de teste, e os
dois testes de navegador (`TestLayoutComNomesLongos`, `TestAcessibilidadeDoPainel`). Rota nova: `go test ./internal/api -run TestMatrizDeRotas -update`.

## Onde estou

Linha de base verde em `c134c623`. Plano escrito. Prontas: MP1 (revisões da imagem), MP2 (apagar uma vez só), MP3 (o disco autorizado), MP4 (catálogo), MP5 (contrato dos instaladores e simulação), MP6 (a instalação que falha avisa), MP7 (ler a mídia), MP8 (o espelho dos pacotes) e MP9 (API de consulta e `/readyz`). Também MP10 (resultados por modelo), MP11 (o pen drive confere os próprios arquivos) e MP12 (guia de recuperação). MP13, MP14, MP16 e MP17 são defeitos achados na caça a bugs; MP15 é o diagnóstico de rede no pen drive. MP99 terminou: a matriz T01 a T14 está em `docs/provisionamento-requisitos.md`, com o que cada teste prova.

Depois veio a ISO1 (instalar pela ISO, Fase 27): `internal/winmedia/iso.go` e `network.go`, `internal/api/provisioniso.go` (o computador) e `provisionisoui.go` (as telas), migração 0170. O teste
`TestISOProgramaDeVerdade` roda o `inicio.ps1` se houver PowerShell (`PATCHD_TEST_PWSH` aponta um); sem ele, é pulado. **A ISO nunca foi montada nem ligada.**

**Falta, e depende de gente:** ensaiar na bancada e atualizar o servidor.

Depois, a Fase 28, da BIOS: `internal/biosauto` (quando o patchd pode mexer sozinho, e quando para), `internal/api/biosrotate.go` (a troca da senha), `biosstdauto.go` (o padrão),
`biosages.go` e `biosrotatepage.go` (as telas), `internal/escrowcopy` (a cópia de emergência) e `cmd/server/bios_rekey.go` (trocar a chave de guarda). Migração 0171. As duas
passadas correm na mesma rotina, uma depois da outra, a cada 10 minutos: a mudança de parâmetro leva a senha de hoje, e não pode cruzar com a troca dela. A primeira senha pode nascer na ficha do
provisionamento (`internal/biospw/easy.go`, `internal/api/provisionbiospw.go`, `internal/store/provisionbios.go`, migração 0172). **Nenhuma BIOS de verdade
foi tocada**: não há HP, Dell nem Lenovo aqui.

Por último, a Fase 29, o agente que volta sozinho (`docs/recuperacao.md`): `internal/recovery` (as regras, sem sistema operacional nenhum), `cmd/agent/recovery*.go` (cada sistema),
`internal/store/recoveries.go`, `internal/api/recovery.go` e `internal/alerts/recovery.go` (o servidor), migração 0173, e a linha da GPO que conserta em `internal/descoberta/instalar.go`. O
`TestRecuperacaoDeVerdade` para e apaga o agente de verdade: só roda com `PATCHD_TEST_CORRECOES=1`, no CI. **O antivírus da casa não foi testado.**

Agora, a Fase 30, desempenho e uso intuitivo. A régua é `cmd/server/panel_scale_test.go`: com `PATCHD_TEST_PAINEL=<esquema>` e o banco de teste, monta 3.500 computadores e mede cada página
(`PATCHD_TEST_PAINEL_SO=/painel/bios` mede só as que contêm o texto, e mostra as consultas). `internal/api/keptread.go` é a cópia que responde na hora enquanto a nova é feita.

**Estado da Fase 30 (30/12):** todas as tarefas concluídas. A busca do topo está em `internal/api/quicksearch.go` e a lista das telas em `internal/api/screens.go` (tela nova entra nela: o `TestTodaTelaEstaNaBusca`
cobra); a página de erro em `errorpage.go`; `foldText` (em `panel_guidance.go`) é a comparação sem acento de todas as buscas. Pushes direto no `main`, em grupos, por pedido de quem mantém o projeto; nada de release nem de implantação.

Fase 31, campanhas pelo robô (`docs/telegram.md`): `internal/api/telegram_campaigns.go` (ver e comandar), `telegram_campaign_new.go` (o rascunho e a criação, na memória, 30 minutos) e
`telegram_campaign_news.go` (o aviso a quem criou). A conferência e a criação são as do painel, em `campaigns.go`: regra nova de campanha entra lá, e vale nos dois.

Fase 32, a conversa (`docs/conversa.md`): `internal/api/talk.go` (o agente), `talkpanel.go` (o painel), `internal/store/talks.go`, `internal/agent/talk.go`, `internal/localapi/talk.go` e `internal/userapp/talk.go`
(a Central), migração 0174, capacidade `conversa-v1`. Não é job. `a.stopping()` solta as esperas longas quando o servidor vai encerrar.

**Estado das Fases 31 e 32 (30/12):** tudo pronto e testado aqui e no CI. **Falta, e depende de gente:** publicar a versão, atualizar os agentes e ver a conversa num computador da casa, com o antivírus dela.

Fase 33, a janela da conversa no Windows (`docs/conversa.md`): `internal/chatwin` (a janela, os cartões, a borda e a regra de quando chamar: `attention.go` não depende do Windows) e `internal/userapp/talkwindow.go` (o que ela mostra e faz).
Migração 0175. `protocol.TalkView.Nudges` é o "Chamar a atenção" do painel, e `TalkAsk` a pergunta do Windows que está na tela. No Mac e no Linux, e se a janela não abrir, continua a página no navegador.
O `scripts.yml` abre a janela num Windows de verdade e guarda as fotos (`janela-da-conversa`): **mudou o desenho, olhe as fotos**.

Fase 34, a senha do administrador na Tela remota (`docs/tela-remota.md`, seção 9): `internal/api/screenadmin.go` (o quadro, uma página dentro da página, para o vídeo não parar) sobre `localadmin.go`: `keptLocalAdmin` (qual senha vale),
`revealLocalAdmin` (auditoria, marca da troca, e só então a senha) e `localAdminRevealedPass` (troca as reveladas). Migração 0176 (`rotate_at`).
A conta de fábrica desligada: exibir ou digitar manda o job `admin-local-ligar` (capacidade `admin-local-ligar-v1`, migração 0177, `on_job_id`), e `internal/localadmin/switch.go` a liga e desliga. Só desliga a que ele ligou, e o prazo não depende do servidor.
O andamento é um quadro dentro do quadro (`tela-senha-conta`), para a senha à mostra não se cobrir a cada conferida.

`TestRoboDizOQueNaoLeu` cobra que o robô diga o que não conseguiu ler: leitura nova no `/maquina` ou no `/resumo` passa pelo `read`.

## Decisões

| Decisão | Porquê |
|---|---|
| Evoluir o módulo que existe, sem criar outro serviço | O documento manda validar o reuso do patchd; quase metade já estava pronta |
| A imagem que muda atualiza a hora das fichas ainda não autorizadas | É o que faz a autorização de quem leu a versão antiga ser recusada, sem mudar a assinatura das funções |
| A permissão de apagar sem perguntar é gasta por partida do computador (`boot_id`) | O pedido repetido por falta de resposta não pode travar a instalação, e o reinício não pode apagar de novo |
| Pen drive antigo continua como era | Ele só entende *nao*; uma resposta nova seria lida como *pode* |
| *Experimental* avisa, e não impede | Mudar até o caminho do arquivo cria revisão: barrar o lote por isso só ensinaria a ignorar o aviso |
| A mídia não passa pelo patchd: a pessoa cola o que ela diz | Enviar 7 GB pelo navegador para ler uma lista não se justifica, e um programa que abrisse o `.wim` no computador seria mais um arquivo para o antivírus |
| Espelho do Fedora e do RHEL só por `https` | O pykickstart não aceita a chave no `repo`, e o Anaconda não confere os pacotes: por `http`, não haveria confiança nenhuma |
| A API só consulta | Autorizar a formatação por programa pularia as conferências que a pessoa lê na tela |
| O contêiner continua no `/healthz` | Reiniciar o patchd não conserta o banco; o `/readyz` é para balanceador e monitor |
| O pen drive do Windows confere o tamanho, e não o conteúdo | O instalador dele não traz com que calcular um resumo; o `certutil` é justamente o que os antivírus vigiam |
| Autorizar de novo uma ficha vencida derruba o pen drive anterior | Ele tem a imagem e o disco da outra autorização. O computador que já estivesse sendo instalado com ele aparece em *Registros recusados* |
| O automático da BIOS nasce desligado, e a parada não passa sozinha | Senha errada repetida trava a placa até reiniciar; o que falhou precisa de uma pessoa |
| O que uma pessoa pediu pelo painel, ao contrário do padrão, vale 7 dias | O boot por USB ligado para um atendimento não pode ser desligado dez minutos depois |
| O automático não faz mudança de risco alto (Secure Boot, Wi-Fi, portas) | Podem pedir a chave do BitLocker ou deixar o computador sem rede |
| `bios rekey` só com o servidor parado, tudo ou nada, e ensaio primeiro | Metade com cada chave seria pior que a chave velha |
| Tirar a senha da BIOS pelo painel continua de fora | Decisão anterior (D5): abriria a porta que o resto fecha |
| Sem PXE | Muda o DHCP da casa e a série não prova quem é o computador (`docs/fog.md`) |
