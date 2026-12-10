# Relatório da manhã — trabalho autônomo de 10/12/2026

Tudo está no branch **`autonomo-2026-12-10`**. Nada foi para o `main` e nada foi publicado: sem
release, sem deploy, sem mexer em `.env` e sem apagar arquivo. O servidor só recebe estas
mudanças depois que você revisar e mesclar (veja "Como levar para o servidor", no fim).

## Em uma frase

A auditoria ficou à prova de adulteração e passou a avisar por e-mail quando alguém faz algo
sensível. A senha temporária do RustDesk ganhou limite por hora. A frota inteira cabe numa
página de acesso remoto, e o Shield ganhou a opção de mostrar só os 3 primeiros também nos
prédios e andares. A caça a bugs achou e corrigiu uma falha no agente e deu rótulo a 37 ações
que apareciam com a chave crua na trilha.

## O que foi feito (um commit por tarefa)

| # | Commit | O que muda | Onde ver |
|---|---|---|---|
| 1 | `f933090` | **Auditoria encadeada por hash** (migração 0097). Cada evento guarda o hash do anterior (SHA-256), calculado pelo próprio PostgreSQL num gatilho com trava, então nem inserções simultâneas quebram a corrente. Apagar ou alterar um evento no meio é detectado e o número do evento aparece. Os eventos antigos ficam como "legado" (anteriores à corrente). Uma vez por dia o servidor grava no log uma **âncora** (último id e hash), e uma cópia dos logs fora do servidor prova o que existia. | Painel › Configuração › Auditoria › **Conferir a integridade** (admin), ou `patchd-server audit -verify` (sai com erro se a corrente estiver quebrada). Docs: `docs/operacao.md`, seção "Auditoria à prova de adulteração". |
| 2 | `f8fd79c` | **Aviso por e-mail das ações sensíveis**: um tipo novo de aviso, `seguranca`. Cobre a senha temporária do RustDesk, a senha da BIOS revelada ou definida, o terminal do administrador, usuários e tokens criados ou trocados, parâmetros mudados pela tela ou pelo terminal, a conferência que achar a auditoria quebrada, entre outros (a lista é `SecurityActions`, em `internal/alerts/alerts.go`). Olha as últimas 48h e não repete evento já avisado. | Parâmetros › Notificações › Avisos: marque **"ações sensíveis (auditoria)"**. |
| 3 | `15dc4b4` | **Limite de 5 senhas temporárias do RustDesk por admin por hora**. Uma sessão roubada não abre a frota inteira sem aceite na tela. Quem passa do limite vê a mensagem e o servidor registra no log. | `docs/acesso-remoto.md`, seção 6. |
| 4 | `72a8f55` | **Inventário › Acesso remoto**: o RustDesk de todas as máquinas Windows numa página, com as situações senha aberta, pronto, sem RustDesk, com erro, aguardando e agente antigo. Os números do topo servem de filtro e há busca por nome ou ID. | Nova aba "Acesso remoto" no Inventário. `docs/acesso-remoto.md`, seção 8. |
| 5 | `412b857` | **Shield: só os 3 primeiros também em andares e prédios**, além do lugar da pessoa, como você tinha pedido para as salas, sem expor o resto. | Shield › Ranking: caixa **"Nos rankings de prédios e andares da Central, só os 3 primeiros e o lugar da pessoa"**. Vem **desmarcada**: marque para ligar. |
| 6a | `e69d990` | **37 ações da auditoria ganharam rótulo**: a trilha mostrava `maquina.ligar`, `shield.*`, `terceiros.*`, `visionone.*`... em vez de um texto legível. Um teste novo varre o código e falha se alguma ação nova ficar sem rótulo. Também entraram testes das funções do acesso remoto (ID, link `rustdesk://`, senha temporária, "pronto") e da leitura do resultado da conferência. | — |
| 6b | `0fd3634` | **Bug corrigido no agente**: se o RustDesk gravasse a senha temporária mas não confirmasse (travou, estourou o prazo), o job falhava sem registrar a janela e **a senha podia continuar valendo** sem nada que a trocasse. Agora a falha deixa a janela vencida na hora e o agente troca a senha por uma aleatória. Se o RustDesk ainda não responder, o agente tenta de novo a cada minuto. Também: o relé na porta 65535 passa a ser recusado (o hbbr fica na porta seguinte, que não existe). | Exige atualizar o agente para valer. |

Os detalhes de cada tarefa, com as decisões, estão em `PLANO.md`.

## Decisões que tomei sem perguntar (pelo caminho mais seguro)

- **Branch em vez de `main`.** Um `git pull` no servidor não pega nada antes da sua revisão.
- **O que muda o que as pessoas veem entrou desligado.** O aviso `seguranca` fica fora do
  padrão e o top 3 do Shield em andares e prédios vem desmarcado. **Recomendo ligar o aviso
  `seguranca`**: ele é o par natural da auditoria encadeada.
- **Limite de 5 por hora** para a senha temporária. É folgado para o uso normal (uma ou duas
  por chamado) e baixo o bastante para conter abuso. Para mudar, é a constante
  `unattendedPerHour` em `internal/api/remoteaccess.go`.
- **Protocolo dos agentes e assinatura dos jobs intactos.** Nenhuma tarefa precisou mexer neles.
  Só a 6b exige agente novo, e um agente antigo continua funcionando como hoje.
- **Nada de serviço externo novo.** A âncora diária vai para o log que já existe, sem Redis, fila
  ou serviço de carimbo de tempo.

## O que foi testado e o que não deu para testar aqui

Testado, em cada commit, antes de commitar:

- `gofmt`; `go vet` para Linux, Windows e macOS; `staticcheck`; `gosec`: nada encontrado.
- A suíte inteira com PostgreSQL de verdade (`go test -p 1 ./...`): passou em todos os commits.
  Isso inclui o teste da corrente com 30 inserções simultâneas, retenção, evento apagado no
  meio, evento alterado com a proteção desligada e inserção sem o gatilho.
- O teste novo dos rótulos foi conferido "ao contrário": tirei um rótulo, ele falhou, e
  voltei o rótulo.
- **CI** (`scripts`): passou em `f933090` e `f8fd79c`. Os disparos de `72a8f55` e `0fd3634`
  ficaram **na fila** (status `queued`) até eu fechar o relatório, então não sei o resultado.
  Confira em Actions antes de mesclar.

**Não** testado de verdade (falta ambiente aqui):

- O RustDesk num Windows real: a senha temporária, o fim da janela e o caminho pelo relé. A
  lógica está coberta por testes com um RustDesk falso, mas vale um teste numa máquina de
  laboratório, de preferência com o agente novo, por causa da 6b.
- O relé (HAProxy) e os contêineres Podman (quadlets): não há Podman neste ambiente.
- A migração 0097 rodou no PostgreSQL de teste, mas não numa cópia do banco de produção. Ela só
  acrescenta colunas, função e gatilho e não reescreve eventos antigos. Mesmo assim, faça o
  backup de sempre antes.

## Referências de mercado (ITOM e gestão de endpoints)

Consultei o que os produtos do mesmo nicho oferecem em segurança e uso: **ManageEngine
Endpoint Central / ITOM**, **NinjaOne**, **Automox** e **Tanium**. As fontes foram a página de
recursos de segurança do ITOM da ManageEngine e as comparações no G2 e no TrustRadius.

O que eles têm e o patchd já tinha: perfis de acesso (admin e leitura), sessão com prazo,
auditoria, CSP estrita e acesso remoto com aceite na tela.

O que eles têm e entrou agora:

- auditoria à prova de adulteração (tarefa 1);
- aviso de ações sensíveis (tarefa 2);
- limite contra abuso no acesso sem aceite (tarefa 3);
- visão da frota por recurso (tarefa 4).

Ficou como sugestão, porque mexe em login ou exige decisão sua:

1. **Aprovação por duas pessoas** para as ações mais perigosas (senha temporária, revelar a senha
   da BIOS, terminal): o pedido fica pendente até outro admin aprovar. É o "four-eyes" do
   Tanium e do NinjaOne.
2. **Segundo fator (TOTP)** no login com usuário local do painel. Quem entra pelo OIDC já tem o
   MFA do provedor.
3. **Gravar a sessão do RustDesk.** O hbbs não grava, só o cliente. Vale avaliar se o "Abrir
   no RustDesk" deve lembrar quem acessa de ligar a gravação.
4. **Exportar a âncora diária** para fora do servidor (e-mail ou syslog remoto). Hoje ela vai
   para o log local, e a prova só é forte se esse log for copiado para outro lugar.

## Como levar para o servidor

1. Revise no GitHub: compare `main...autonomo-2026-12-10` e confira o CI dos dois disparos que
   ficaram na fila.
2. Se estiver tudo bem, mescle o branch no `main` (pelo PR ou `git merge`) e, no servidor, rode
   o `atualizar.sh` de sempre. A migração 0097 roda sozinha.
3. Depois:
   - Parâmetros › Notificações › Avisos: marque **"ações sensíveis (auditoria)"**.
   - Configuração › Auditoria: clique em **Conferir a integridade** uma vez para ver a corrente
     começando.
   - Se quiser, Shield › Ranking: a caixa dos **3 primeiros nos rankings de prédios e andares**.
   - Atualize os agentes Windows para pegar a correção 6b.
4. Não apaguei o branch. Depois de mesclar, ele pode ficar ou sair, como você preferir.
