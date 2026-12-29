# Contexto para retomar o trabalho

Atualizado a cada tarefa. Quem retoma lê, nesta ordem: `CLAUDE.md`, este arquivo, as Fases 26 e 27 do `PLANO.md`, `RELATORIO-MANHA.md` e o `git log`.

## Objetivo

Cumprir o documento *Servidor de provisionamento multiplataforma 2.0* dentro do módulo Provisionamento que já existe. Item por item: `docs/provisionamento-requisitos.md`.

## Arquitetura

Go, PostgreSQL, painel em HTML do servidor (sem JavaScript, CSP estrita). O que interessa aqui:

- `internal/provision`: as regras (imagem, ficha, estados, sinais). `internal/store/provision.go`: Postgres e o par em memória, que os testes comparam.
- `internal/winmedia` e `internal/linuxmedia`: os arquivos do pen drive de cada instalador.
- `internal/api/provision*.go`: telas e rotas. `POST /api/v1/provision/stage`: o sinal do pen drive.

## Regras desta fase

- Commit local no `main`, um por tarefa, em Conventional Commits. **Sem push**, sem PR, sem deploy, sem apagar arquivo, sem mexer em `.env`.
- Sem push não há CI: o que depende de máquina virtual, Windows ou antivírus fica marcado como não rodado.
- O patchd não apaga disco a distância, e nada nos computadores pode parecer vírus (`docs/antivirus.md`).

## Como conferir

`go vet ./...` (também com `GOOS=windows` e `GOOS=darwin` para `./internal/... ./cmd/agent`), `go test ./...` com `PATCHD_TEST_DATABASE_URL` num PostgreSQL de teste, e os
dois testes de navegador (`TestLayoutComNomesLongos`, `TestAcessibilidadeDoPainel`). Rota nova: `go test ./internal/api -run TestMatrizDeRotas -update`.

## Onde estou

Linha de base verde em `c134c623`. Plano escrito. Prontas: MP1 (revisões da imagem), MP2 (apagar uma vez só), MP3 (o disco autorizado), MP4 (catálogo), MP5 (contrato dos instaladores e simulação), MP6 (a instalação que falha avisa), MP7 (ler a mídia), MP8 (o espelho dos pacotes) e MP9 (API de consulta e `/readyz`). Também MP10 (resultados por modelo), MP11 (o pen drive confere os próprios arquivos) e MP12 (guia de recuperação). MP13, MP14, MP16 e MP17 são defeitos achados na caça a bugs; MP15 é o diagnóstico de rede no pen drive. MP99 terminou: a matriz T01 a T14 está em `docs/provisionamento-requisitos.md`, com o que cada teste prova.

Depois veio a ISO1 (instalar pela ISO, Fase 27): `internal/winmedia/iso.go` e `network.go`, `internal/api/provisioniso.go` (o computador) e `provisionisoui.go` (as telas), migração 0170. O teste
`TestISOProgramaDeVerdade` roda o `inicio.ps1` se houver PowerShell (`PATCHD_TEST_PWSH` aponta um); sem ele, é pulado. **A ISO nunca foi montada nem ligada.**

**Falta, e depende de gente:** enviar o `main` numa branch para o CI rodar (inclusive os testes que só existem no Windows), ensaiar na bancada e atualizar o servidor.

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
| Sem PXE | Muda o DHCP da casa e a série não prova quem é o computador (`docs/fog.md`) |
