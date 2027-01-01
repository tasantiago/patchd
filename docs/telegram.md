# Telegram: avisos no canal e robô de aprovação

Duas coisas, independentes, com o mesmo robô:

1. **Avisos no canal da equipe**: avisos de pedidos, sugestões, campanhas, fontes e
   segurança, além das **aprovações de segurança novas**
   (correção explorada, crítica ou alta sem aprovação; versão de terceiros guardada esperando
   aprovação), com o botão **Aprovar**, e **quem aprovou o quê**.
2. **Robô de aprovação**: na conversa privada, um admin vinculado lista o que espera aprovação
   (`/pendencias`) e aprova correções do sistema, atualizações de terceiros e pedidos do
   autoatendimento, com confirmação e o código do **autenticador** (Google Authenticator,
   Microsoft Authenticator, FreeOTP: TOTP de 6 dígitos que muda a cada 30 segundos).

As mensagens usam a formatação do Telegram (HTML): títulos em negrito, nomes de máquina em
negrito, versões e IDs em `código`, a saída do terminal em bloco monoespaçado, o detalhe do job
em citação e o link do painel no texto. Tudo que vem de fora (nome de máquina, de programa, de
usuário, motivo, saída de comando) é escapado: um nome com `<a href=...>` aparece como texto, não
vira link. Se o Telegram recusar a marcação de uma mensagem, ela sai de novo sem formatação.

Nos avisos operacionais, o título identifica o problema e as linhas seguintes mostram o
impacto e a orientação para a equipe. Por exemplo, em **Falha na busca de atualizações**,
cada ocorrência identifica o computador, a fonte, a última resposta bem-sucedida e o erro.
Uma máquina pode ter falhas em mais de uma fonte. Em **Entrega automática pausada**, confira
a atualização, quantos computadores falharam, o motivo mais comum e quem aprovou a entrega.

Os horários desses avisos seguem o fuso do painel (`PATCHD_TIMEZONE`) ou, na falta dele, o
fuso local do servidor. Com `PATCHD_PUBLIC_URL` configurada, **Ver no painel** leva direto à
página do aviso. Se a lista for longa, o canal indica quantas ocorrências ficaram de fora
e preserva a orientação e o link. O e-mail mantém o texto completo e os horários em UTC.

Só saída: o servidor pergunta ao Telegram (`getUpdates`, long polling) e manda as mensagens.
Nada de fora chega ao servidor (sem webhook, sem porta aberta). O único endereço novo na
saída é `api.telegram.org:443`.

## Configuração

1. No Telegram, crie o robô com o **@BotFather** (`/newbot`) e guarde o token.
2. No servidor, o token **só** no arquivo `deploy/secrets/telegram_token`, como a senha do
   SMTP (o compose e o Podman o montam em `/run/secrets/telegram_token`). O `gerar-segredos.sh`
   e os scripts do `deploy/` criam o arquivo vazio: **vazio, o Telegram fica desligado**. Para
   ligar, cole o token (uma linha só), dê a leitura ao usuário do servidor e reinicie:
   ```bash
   sudo setfacl -m u:65532:r deploy/secrets/telegram_token   # compose; no Podman, o usuário do serviço já lê
   ```
   - O token não aparece no painel, no log nem nas mensagens de erro (é trocado por `<token>`).
   - A saída para `api.telegram.org:443` precisa estar liberada (direto ou pelo `HTTPS_PROXY`).
3. Canal dos avisos (opcional): crie o canal (ou grupo) da equipe, ponha o robô como
   **administrador** e informe em Configuração › Parâmetros › Telegram › **Canal dos avisos**
   (ou `PATCHD_TELEGRAM_CHAT`): o ID numérico (ex.: `-1001234567890`). Deixe o canal **privado**: o que tem `@nome` é
   público, e qualquer pessoa do Telegram lê os nomes dos computadores e o que falta corrigir neles. O painel avisa.
   Vazio: sem avisos, só o robô de aprovação.
4. **Avisos no canal** (`PATCHD_TELEGRAM_EVENTS`): os mesmos nomes do `PATCHD_NOTIFY_EVENTS`
   (`pedidos,aprovacoes,sugestoes,campanhas,fontes,registros,seguranca,desempenho,dispositivos,programas,ajuda,sistemas`). Vazio, no Telegram: todos
   menos as sugestões (o canal é da equipe que atende); no e-mail, o padrão são só pedidos, campanhas e fontes.
   - **Quem aprovou o quê** (`aprovacoes`): quem aprovou, revogou ou recusou uma atualização, um programa ou um pedido da Central, e quem
     ligou, parou ou retomou uma entrega. Diz a pessoa, por onde (painel, robô ou linha de comando), a hora, a nota, em quantos computadores
     falta e se vai sozinha. Junta o que a pessoa fez de uma vez: sai um ou dois minutos depois que ela para, e uma atualização de 60 CVEs é
     uma linha. Quem escolheu os avisos pela tela já o recebe ligado; quem tem a lista no `.env` precisa acrescentar `aprovacoes`.
   - **Quem não consegue se registrar** (`registros`): os computadores que tentam entrar com um token que venceu, acabou ou foi revogado, e o token de
     um instalador em uso que está para vencer, com o botão **Renovar o token**: o instalador que está na rede volta a servir sem ninguém trocá-lo
     ([registros-recusados.md](registros-recusados.md)). Quem escolheu os avisos pela tela já o recebe ligado; quem tem a lista no `.env` precisa
     acrescentar `registros`.
   - **Aprovações novas, com o botão Aprovar**, a cada 5 minutos, uma vez cada: as correções
     graves (exploradas, críticas ou altas), as versões de terceiros guardadas esperando
     aprovação e, com `pedidos` ligado, os pedidos do autoatendimento esperando a TI (o botão
     abre, na conversa privada, Confirmar e Recusar). Vão sempre que o canal estiver ligado.
     Em até um minuto, **a própria mensagem passa a dizer quem decidiu** cada linha, e quando, sem o
     botão dela; o que nenhum computador espera mais também perde o botão. O resumo do dia se refaz
     depois de cada decisão.
   - **Alertas de desempenho** (`desempenho`): os alertas de CPU, memória e disco que abriram
     (docs/monitoramento.md), com a máquina, a medida e o pico; um aviso por alerta. O
     reconhecido no painel não avisa.
   - **Computadores sem antivírus** (`dispositivos`): os serviços cadastrados em Shield › Política não estão rodando; um aviso só, com os novos
     ([antivirus-servicos.md](antivirus-servicos.md#o-alerta-computadores-sem-antivírus)).
   - **Computadores menos protegidos** (`dispositivos`): a proteção de um computador caiu
     (firewall desligado, antivírus parado, logon automático...) ou apareceu um **administrador
     novo**; no Linux, também quando mexem na [conta de suporte](admin-local.md#se-alguém-mexer-na-conta). Um aviso por passada, junto por conferência; a primeira coleta de uma máquina não
     avisa. Quem já gravou a lista de avisos em Parâmetros precisa marcar este item. Veja
     [seguranca-dispositivos.md](seguranca-dispositivos.md).
   - **Programas não autorizados** (`programas`): um programa da lista de Inventário › Não
     autorizados apareceu num computador. Veja
     [programas-nao-autorizados.md](programas-nao-autorizados.md).
   - **Sistemas da instituição** (`sistemas`): o que caiu, o que voltou e o certificado que vai vencer, em até um
     minuto. Quem já gravou a lista precisa marcar este item. Veja [sistemas.md](sistemas.md).
   - **Pedidos de ajuda** (`ajuda`): em até um minuto, com o assunto, a pessoa, o computador, o
     começo do texto e o botão **Abrir e assumir**, que mostra o pedido na conversa privada. Veja
     [pedir-ajuda.md](pedir-ajuda.md).
5. **Resumo das pendências** (`PATCHD_TELEGRAM_RESUMO`, Configuração › Parâmetros › Telegram):
   os horários (`HH:MM`, no fuso do painel, separados por vírgula; padrão `08:00`) em que o
   canal recebe a lista de **tudo** que espera aprovação (correções de qualquer gravidade,
   terceiros e pedidos), com os botões valendo 24 horas. Sem nada esperando, não sai. O servidor
   fora do ar no horário manda o resumo até 2 horas depois; mais tarde, pula aquele horário.
   `desligado`: sem resumo.
6. **Conferir o canal** (Configuração › Telegram › **Canal dos avisos**): o destino, o que vai
   para ele, o horário do resumo e o resultado da última entrega (desde que o servidor subiu).
   Na falha, o quadro diz o que fazer: canal não encontrado (ID ou `@nome` errado, robô fora do
   canal), robô sem permissão de publicar (ponha-o como administrador), token recusado.
   **Mandar mensagem de teste** publica uma mensagem agora (só admin; fica na auditoria como
   `telegram.canal_teste`).
6. **O que voltou ao normal**: o canal avisa também, num aviso só, o alerta de desempenho que
   fechou e a proteção que voltou, do que ele mesmo tinha avisado. O que ninguém tinha avisado não
   se comenta.
7. **Queda em massa** (`PATCHD_TELEGRAM_QUEDA`, padrão `07:00-17:30`, em dias úteis; `sempre`;
   `desligado`): quando pelo menos 5 computadores, e a maior parte (60%) dos que estavam conectados
   num prédio, perdem o canal em tempo real com até 2 minutos de diferença, o canal diz o lugar,
   quantos e quais. Parece rede ou energia, e não gente desligando, que é um de cada vez. Quando a
   maior parte volta, diz quanto tempo ficou fora. O aviso sai uns 4 minutos depois da queda; se o
   Telegram não responder (a rede que caiu pode ser a do servidor), tenta de novo por 2 horas.
   - O lugar é o prédio do patrimônio; sem ele, a rede (`/24`) do computador.
   - O reinício e o desligamento pedidos pela TI não contam.
   - Da queda fora do horário não se avisa nem a volta. O painel mostra sempre ([quedas.md](quedas.md)).
   - Três lugares ou mais ao mesmo tempo saem numa mensagem só. O botão **Avisar quem usa os
     computadores** abre o aviso da TI na conversa privada.
   - Precisa do canal em tempo real ligado (Configuração › Parâmetros › Agentes). O detector fica
     na memória do servidor: se ele reiniciar no meio de uma queda, o aviso da
     volta não sai. Com mais de um servidor atrás de um balanceador, use `desligado`: cada um só vê
     os agentes conectados nele.
8. **Relatório da semana** (`PATCHD_TELEGRAM_SEMANA`, padrão `seg 08:00`; `desligado`): o que
   aconteceu em 7 dias (pedidos de ajuda e o tempo até alguém assumir, computadores que ficaram
   menos protegidos, programas não autorizados, tarefas, alertas e quem mais alertou) e como o
   parque está agora. A seção sem nada não aparece.
9. **Horário de silêncio** (`PATCHD_TELEGRAM_SILENCIO`, padrão `desligado`; ex.: `22:00-07:00` ou
   `22:00-07:00, fim de semana`): as mensagens chegam ao canal **sem som**. Nada se perde nem
   atrasa. A queda em massa, o computador desaparecido, o isolado da rede e a isca mexida tocam sempre.
10. **Computador perdido ou roubado que deu sinal** ([desaparecidos.md](desaparecidos.md)): o endereço, dentro
   ou fora da rede, e quem está usando. Sai mesmo com os outros tipos desligados: só avisa do que alguém marcou.
11. **Computador isolado da rede, e a volta** ([isolar.md](isolar.md)): quem pediu, o motivo, até quando e como
   terminou. Também sai sempre.
12. **Possível sequestro de arquivos** ([isca.md](isca.md)), com as iscas ligadas: o que mudou, quem mais gravava e se o
   computador já foi isolado. Sai na hora, sem esperar a passada de 5 minutos.

7. **Chave mestra das integrações** (`PATCHD_INTEGRATIONS_KEY_FILE`, a mesma do Vision One e do
   Apple Business; veja `apple-business.md`): sela o segredo do autenticador de cada admin. Sem
   ela, ninguém cadastra o autenticador e o robô não aprova (os avisos no canal funcionam).
   Trocar a chave invalida os autenticadores cadastrados: cada admin cadastra de novo.

Avisos e robô exigem o PostgreSQL (as chaves dos avisos mandados, os vínculos e as travas
ficam nele). Com vários servidores no mesmo banco, um só lê o Telegram (trava consultiva
`LockTelegramBot`; dois `getUpdates` ao mesmo tempo levam `409` do Telegram) e um só faz a
passada dos avisos (`LockTelegram`). O e-mail e o Telegram têm chaves próprias: o canal fora do
ar não marca o aviso como mandado no e-mail, nem o contrário.

## O atendimento (N1) no robô

Desligado de fábrica. Com **Robô para o atendimento (N1)** (`PATCHD_TELEGRAM_N1=1`, em Configuração ›
Parâmetros › Telegram), quem tem o [perfil atendimento](perfis.md) cadastra o autenticador e vincula a
própria conta no menu da conta › **Meu Telegram**, e na conversa privada:

- atende os pedidos de ajuda (`/atendimentos`), recebe ali a resposta de quem pediu e o lembrete do
  retorno combinado;
- faz o diagnóstico, as correções rápidas, a busca de atualizações, o recado na tela e a anotação, liga
  o computador pela rede e o marca como perdido ou roubado;
- consulta `/maquina`, `/pessoa`, `/resumo`, `/sistemas`, `/erro`, `/fichas`, `/visita`, `/seguranca` e
  `/campanhas` (só ver).

Aprovar, criar ou comandar campanha, instalar, rodar script, reiniciar, abrir terminal, publicar aviso e as correções de segurança
continuam só do administrador: o botão não aparece, e o toque num que ficou no canal é recusado. O código
do autenticador, a trava dos cinco erros e os 90 dias valem igual.

O perfil é o do último login no painel (na conta local, o do cadastro): quem sai do grupo no AD perde o
robô no próximo login, ou antes, se um administrador desvincular.

## Vincular um admin

Em Configuração › **Telegram** (o atendimento: menu da conta › **Meu Telegram**):

1. **Cadastrar o autenticador** (**Mostrar o QR**): o servidor sorteia o segredo (160 bits) e
   mostra o QR, desenhado no próprio servidor (sem serviço de fora, sem JavaScript), e a chave
   para digitar se o celular não ler o QR. No Google Authenticator: **+** › **Ler código QR**.
   O cadastro só vale depois de digitar um código certo do aplicativo; até lá, nada fica no
   banco (o segredo vai e volta no formulário, selado, por no máximo 10 minutos). Gravado, o
   segredo fica selado com a chave mestra e preso à conta (não abre em outra linha) e não
   aparece de novo. Celular novo ou perdido: **Cadastrar de novo** (o anterior deixa de valer
   e a trava, se houver, sai).
2. **Gerar código de vínculo**: um código de 10 caracteres, de uso único, válido por
   **10 minutos**, mostrado só na resposta (nunca na URL; o banco guarda o hash). Um código
   novo anula o anterior.
3. Na **conversa privada** com o robô: `/vincular CÓDIGO`. O robô apaga a mensagem com o
   código e responde com a conta vinculada e o prazo.

- Um Telegram, uma conta; uma conta, um Telegram.
- O vínculo vale **90 dias**; depois, o robô pede um código novo. O autenticador continua.
- Cinco códigos errados seguidos do mesmo Telegram: 15 minutos de espera.
- A tabela **Contas vinculadas** mostra quem está vinculado, até quando, se o autenticador
  está cadastrado e se está travado. Qualquer admin desfaz qualquer vínculo (**Desvincular**):
  o robô deixa de atender na hora. No robô, `/desvincular` desfaz o próprio.
- Nunca mande o código de vínculo nem o do autenticador num grupo: o robô só atende a
  conversa privada e ignora grupos e canais.

## Meu dia

Nos dias úteis, às 8h, cada pessoa que atende recebe no privado os pedidos que estão com ela, na ordem em que
pedem alguma coisa: a hora do retorno que passou, quem respondeu e espera, os retornos de hoje e o resto. No fim,
quantos estão na fila sem ninguém. Cada pedido tem o botão que o abre.

- Quem não tem pedido não recebe nada. Feriado conta como dia útil.
- `/meus` mostra o mesmo a qualquer hora.
- Os horários ficam em **Configuração › Parâmetros › Telegram** (`PATCHD_TELEGRAM_MEUDIA`, padrão `08:00`;
  `08:00,14:00` manda duas vezes; `desligado`).

## Aprovar pelo robô

```
/pendencias   correções do sistema (exploradas primeiro, depois as mais graves e as de mais
              máquinas), atualizações de terceiros e pedidos do autoatendimento, com os botões
/registros      quem não consegue se registrar, com o botão que renova o token (registros-recusados.md)
/sistemas       os sistemas da instituição estão no ar? (sistemas.md)
/erro CÓDIGO    o que quer dizer um código de erro, o que fazer e o que dizer à pessoa (codigos.md)
/fichas [TOMBO]  os computadores para formatar e entregar: autorizar, desfazer, registrar a entrega (provisionamento.md)
/visita PRÉDIO  o que precisa de mão num prédio, e o que levar; sem o nome, todos os prédios (visita.md)
/resumo         o parque numa mensagem: ligados, em dia, segurança, alertas, ajuda e aprovações
/ligados        os computadores sem o agente que estão ligados agora (vizinhos.md)
/campanhas [X]  as campanhas em andamento; X é o número ou um pedaço do nome; "nova" cria uma
/avisos         os avisos da TI na Central: publicar para todos ou para um prédio, encerrar (avisos.md)
/atendimentos   os pedidos de ajuda abertos, com os botões para assumir, responder e resolver
/meus           os pedidos que estão com você: retornos, quem respondeu e o resto
/pedido X       alguém pediu ajuda a você no corredor: X é um pedaço do nome; abre o pedido por ela
/seguranca      os computadores expostos do parque; com X, o que corrigir na máquina X
/diagnostico X  o que está errado na máquina X e o que fazer (só leitura, sem código)
/ps X         no terminal aberto (com a permissão de quem está na máquina): roda X no PowerShell
/cmd X        o mesmo, no cmd
/sh X         o mesmo, no bash (Linux e macOS)
/fim          encerra o terminal
/cancelar     desiste da aprovação (ou da recusa) em andamento
/desvincular  desfaz o vínculo deste Telegram
/ajuda        os comandos
```

1. **Aprovar: …** (na lista ou no aviso do canal) → o robô mostra o que será aprovado e em
   nome de qual conta, com **Confirmar** e **Cancelar** (o botão do canal abre a confirmação
   na conversa privada). Aprovar já manda instalar: a mensagem diz quando vai às estações e aos
   servidores ([entrega-automatica.md](entrega-automatica.md)). Para só aprovar, use o painel.
2. **Confirmar** → o robô pede o código de 6 dígitos do autenticador (3 minutos).
   As ações com texto (responder, anotar, recado, aviso) pulam o Confirmar: o robô pede o texto e
   depois o código. O código errado não perde o texto: é só mandar o certo.
3. A mensagem com o código é **apagada** antes de qualquer conferência. Código certo: a
   aprovação é feita e a confirmação vira o resultado ("Aprovado por …", "job N criado", "já
   estava aprovado", "não está mais pendente").

### Aprovar em lote

Com duas ou mais correções esperando, o `/pendencias` traz, acima dos botões de cada item:

- **Aprovar todas as correções (N)**: todas as correções do sistema sem aprovação (até 200,
  como o lote do painel), não só as 8 da mensagem;
- **Aprovar só as graves (N)**: as exploradas, críticas e altas, quando são só uma parte;
- **Aprovar todas de terceiros (N)**: as versões guardadas esperando aprovação.

O botão guarda a **lista daquele momento** (uma lista fechada, como a conferência do painel): a
confirmação mostra o lote (até 40 linhas; o resto em número) e **um código** do autenticador
aprova o lote inteiro. Na hora de aprovar, cada item é conferido de novo: o que não está mais
pendente fica de fora, e o que outra pessoa aprovou antes fica com a aprovação dela. O que
chegou depois do `/pendencias` não entra: peça a lista de novo. Na trilha, o lote de correções
é `patch.aprovar_lote` (com o resumo) e cada versão de terceiros, `terceiros.aprovar`, todos
com "via Telegram".

Regras:

- A aprovação é a mesma do painel, com as mesmas conferências: a correção tem de estar
  pendente em alguma máquina; a versão de terceiros tem de ter instalador guardado e o
  programa, regra de instalação; o pedido tem de estar aguardando (o autoatendimento refaz a
  loja com a conta e os grupos do pedido e cria o job assinado).
- **Recusar pedido do autoatendimento**: na confirmação do pedido, o botão **Recusar** pede o
  motivo (até 200 caracteres, texto livre; o usuário vê em Meus pedidos da Central de
  software) e, depois, o código do autenticador. A recusa é a mesma do painel
  (`autoatendimento.reprovar` na trilha, com "via Telegram"). Se o motivo parecer o código
  (só dígitos), o robô apaga a mensagem e pede o motivo em palavras. /cancelar desiste.
- A aprovação fica em nome da conta vinculada. Na correção e na versão de terceiros, a nota é
  "via Telegram"; na trilha (Histórico de alterações), a ação é a de sempre
  (`patch.aprovar`, `terceiros.aprovar`, `autoatendimento.aprovar`), com "via Telegram" no
  detalhe e `telegram` no lugar do IP.
- O código vale no passo de 30 s atual, no anterior e no seguinte (o relógio do celular um
  pouco fora). **O mesmo código não vale duas vezes**: o banco guarda o último passo aceito,
  e um código do mesmo passo (ou de um anterior) é recusado, mesmo com dois servidores.
  Uma aprovação logo depois da outra espera o código seguinte. O relógio do celular tem de
  estar na hora automática.
- Código errado: nada é aprovado (`telegram.codigo_errado` na trilha), e o robô espera o código
  certo por mais 3 minutos, sem perder o texto já escrito. **Cinco erros** travam
  o vínculo por **15 minutos** (`telegram.bloqueado`, que entra no aviso de `seguranca`);
  cadastrar o autenticador de novo no painel destrava.
- Os botões valem 30 minutos (da lista), 24 horas (do resumo do dia) ou 7 dias (das aprovações
  novas, no canal). Quando o servidor reinicia, os dois primeiros somem: `/pendencias` de novo.
- Conta **local** que foi removida ou deixou de ser admin perde o robô na hora, e o vínculo é apagado com ela. Conta do AD
  ou do RHBK: o perfil é o do último login no painel; quem sair do grupo e não entrar mais no
  painel continua vinculado até o prazo (90 dias) ou até alguém desfazer o vínculo. Ao tirar
  alguém do grupo de admins, desfaça também o vínculo em Configuração › Telegram.
- Recusar, revogar e aprovar em lote continuam só no painel.

## Suporte pelo robô (plantão)

Para o plantonista do atendimento resolver pelo celular o que antes pedia o painel aberto:

```
/maquina X   a máquina pelo nome, IP, usuário ou começo do ID
/pessoa X    quem está ligando: onde está agora, a conta e os computadores dela
```

- **/resumo** organiza o parque por assunto, com um indicador por linha. O contato nas últimas 2 h vem do agente. A seção de atualizações
  inclui computadores sem dados recentes ou sem avaliação. Um computador pode aparecer também nos alertas.
- **Agente sem contato** reúne computadores sem resposta há pelo menos 24 h e com atividade posterior detectada por outra fonte.
  Com a URL pública configurada, toque no total ou em **Registro recusado**, **Visto na rede** ou **Só na Trend** para abrir a lista filtrada
  e baixar o CSV. Cada computador aparece em um único grupo. Veja [como recuperar a comunicação](cobertura.md).
- O relatório semanal usa o mesmo formato na seção **Agora**. Os atalhos para `/registros` e `/pendencias` aparecem apenas na conversa privada do administrador.
- O menu do aplicativo (ao digitar `/`) mostra os comandos: o robô o grava ao conectar.
- Vários resultados: a lista (até 8), um botão por máquina.
- O detalhe: sistema, contato (online agora ou há quanto tempo), IP, quem está logado, o local
  do patrimônio, a situação das atualizações (pendências e exploradas) e o link do painel.
- **🩺 Diagnóstico** (ou `/diagnostico X`): o agente lê, sem mudar nada, o que costuma explicar
  um chamado (rede, DNS, relógio, domínio, serviços, impressão, quedas, disco) e o robô manda, em
  cerca de um minuto, só o que está errado, com o que fazer. Sem código do autenticador: é
  leitura. Veja [diagnostico.md](diagnostico.md).
- **🔧 Correções rápidas**: destravar a impressão, limpar o DNS, acertar o relógio e as outras do
  catálogo fechado, com confirmação e código. O resultado do diagnóstico já traz os botões das
  que resolvem o que ele achou. Veja [correcoes-rapidas.md](correcoes-rapidas.md).
- **💬 Recado na tela**: um texto para quem está no computador agora, com confirmação e código.
  Só com a máquina ligada. Veja [mensagem.md](mensagem.md).
- **⚡ Ligar pela rede**: aparece na máquina que não responde. Com o código, um computador ligado na
  mesma rede manda o sinal ([wake-on-lan.md](wake-on-lan.md)), e o robô avisa quando ela responder.
- **🔔 Avise quando ligar**: aparece na máquina que não responde. O robô avisa, uma vez, quando ela
  voltar; vale 7 dias e se desfaz no mesmo botão. Sem código: só quem pediu recebe, e nada muda
  na máquina.
- **📝 Anotar**: o que o próximo a atender precisa saber. Veja [linha-do-tempo.md](linha-do-tempo.md).
- **Buscar atualizações agora**: o mesmo job do painel (`rescan`, prazo de 3 h), com
  confirmação e o código do autenticador; se já houver uma busca em aberto, nada novo.
- **Instalar ou atualizar programa**: a lista do que a TI já liberou para aquela máquina, um
  botão por programa (até 10):
  - a **atualização** de um programa instalado, com a versão aprovada e o instalador guardado
    (a mesma do botão Atualizar da aba Pendências do painel; no Mac, pelo Installomator);
  - a **instalação nova** (Windows) de um programa que o **autoatendimento oferece instalar**
    (Atendimento › Pedidos de software), com a versão aprovada e o instalador guardado. O grupo da
    oferta não conta aqui: quem pede é a TI. Programas por usuário ficam fora (só a Central de
    software instala no perfil de quem pede);
  - num **Linux**, os programas que o autoatendimento oferece instalar e o computador não tem. Vêm dos
    repositórios dele: não há versão a aprovar nem instalador a guardar ([linux.md](linux.md)).

  O pedido passa pela confirmação e pelo código, e cria o job `thirdparty` de sempre: o servidor
  refaz o plano e confere de novo a aprovação e o SHA-256 do arquivo. Uma instalação por vez por
  máquina; com o programa aberto, a instalação espera ele fechar. Para liberar um programa novo
  ao plantão, ofereça-o no autoatendimento (pode ser só para um grupo que não existe, se não
  quiser mostrá-lo aos usuários) e aprove a versão.
- **Executar correção (script)**: os pacotes de scripts **liberados para o plantão** em
  Ferramentas avançadas › Pacotes de scripts que servem ao sistema da máquina (até 10), sempre com o Run e os
  parâmetros salvos no painel. Roda como SYSTEM/root no próximo contato; um script por vez
  por máquina; o resultado fica em Gerenciar › Execuções. Veja
  [pacotes-de-scripts.md](pacotes-de-scripts.md#plantão-robô-do-telegram).
- **Reiniciar com aviso**: só com reinício pendente na última busca (a mesma regra do painel;
  o agente confere de novo na hora). O robô mostra quantas sessões estavam ativas na última
  coleta e oferece aviso de 5 ou 15 min na tela do usuário; o reinício sai no fim do aviso.
  Um reinício em aberto por máquina.

- **Terminal (pede permissão ao usuário)**: comandos PowerShell e cmd pelo robô, com a saída
  aqui, **só depois de quem está na máquina clicar em Sim** na pergunta que aparece na tela.
  Motivo e código do autenticador para pedir; 15 minutos de sessão; `/ps COMANDO` e
  `/cmd COMANDO` no Windows, `/sh COMANDO` (bash) no Linux e no macOS; `/fim`. No Linux, a
  máquina precisa do zenity. Detalhes e travas em
  [terminal.md](terminal.md#6-pelo-telegram-com-a-permissão-do-usuário).

**O resultado no privado**: cada job pedido pelo robô (busca, instalação, correção, reinício e
o pedido do autoatendimento aprovado) fica guardado; quando termina (concluído, falhou,
recusado, adiado, expirado ou cancelado), o robô manda na conversa privada de quem pediu o
estado, o detalhe do agente (até 600 caracteres) e o link da aba Tarefas da máquina. O robô
confere a cada minuto. Vínculo vencido ou desfeito: nada vai. Pedido feito pelo painel não
avisa no Telegram.

Toda ação pelo robô entra na trilha como da conta vinculada, com "via Telegram" no detalhe e
`telegram` no lugar do IP.

## Campanhas pelo robô

`/campanhas` mostra as que pedem alguém (as pausadas) e depois as que estão andando, com quantos computadores já receberam. Com o número
ou um pedaço do nome (`/campanhas 42`, `/campanhas dezembro`), abre uma delas. Só o administrador cria e comanda; o atendimento vê.

**Numa campanha**: o que leva, onde, quando, e a conta de cada etapa (prontos, falharam, esperando). **Atualizar** refaz os números na
mesma mensagem, **Por prédio** detalha, e a lista do que falhou traz o motivo de cada computador.

| Botão | O que faz |
|---|---|
| **Pausar**, **Retomar** | como no painel. Retomar aceita as falhas até ali e segue |
| **Reenviar** | para quem falhou; quem recusou fica num botão à parte, porque a tendência é recusar de novo |
| **Cancelar** | encerra: o que ninguém pegou ainda é cancelado, e o que já foi entregue segue. Não tem volta |
| **Arquivar** | tira da lista a que terminou |
| **Executar de novo** | abre a conferência com os mesmos dados e os equipamentos de hoje |
| **Parar de repetir** | nenhuma outra é criada sozinha; a que está andando segue ([campanhas-que-repetem.md](campanhas-que-repetem.md)) |

Tudo o que muda alguma coisa pede confirmação e o código do autenticador. Se a campanha mudou depois que a mensagem chegou, o robô não
faz nada: mostra como ela está agora.

### Criar

**➕ Nova campanha**, em `/campanhas`, ou `/campanhas nova`. São quatro perguntas, quase tudo com toques, numa mensagem só:

1. **O que leva**: todas as atualizações do sistema, todos os programas aprovados, um programa, KBs do Windows, pacotes do Linux,
   instalar um programa no Linux, reiniciar quem precisa ou buscar atualizações.
2. **Onde**: todos, prédios ou andares. Com muitos prédios, dá para buscar pelo nome.
3. **Piloto**: um prédio ou um andar antes dos outros, e por quanto tempo observar.
4. **Quando**: assim que o computador falar com o servidor, na janela de cada prédio, ou em horário fixo.

Depois vem a **conferência**, com o nome já sugerido, os equipamentos contados na hora e os avisos do painel (o que está sem aprovação, o
que já iria sozinho, a falta de piloto). Dela dá para mudar qualquer resposta, o nome, as **Opções** (reenviar sozinho, fechar o programa
aberto, ligar pela rede, buscar na Microsoft) e **Repetir**. **Criar a campanha** pede o código. Antes dele, nada sai.

- É a mesma conferência do painel, com os mesmos limites: o robô não tem um caminho mais curto.
- Se algum equipamento entrou ou saiu do escopo entre a conferência e o código, nada é criado: a conferência volta com a conta nova.
- O rascunho vale 30 minutos sem uso, um por pessoa, e some se o servidor reiniciar. `/cancelar` ou **Descartar** desiste.
- Continuam só no painel: remover programa em massa, excluir campanha, ligar a repetição numa campanha que já existe e as campanhas do
  Apple Business.

### Os avisos

O aviso de campanha pausada no canal tem o botão **Ver a campanha**, que a abre na conversa privada de quem tocar. E quem criou a
campanha, ou ligou a repetição, recebe no privado quando ela para, termina ou é cancelada por outra pessoa, uma vez por mudança. O que a
própria pessoa fez não volta para ela. O `/resumo` conta as campanhas pausadas.

## Trilha e avisos de segurança

| Ação | Quando |
|---|---|
| `telegram.autenticador` | autenticador cadastrado (ou de novo) no painel; **aviso de segurança** |
| `telegram.codigo` | código de vínculo gerado no painel (o código não vai para a trilha) |
| `telegram.vincular` | `/vincular` aceito (com o nome do Telegram); **aviso de segurança** |
| `telegram.desvincular` | vínculo desfeito, no painel ou pelo `/desvincular` |
| `telegram.codigo_errado` | código do autenticador errado numa aprovação |
| `telegram.bloqueado` | quinto código errado: vínculo travado por 15 minutos; **aviso de segurança** |

O segredo e os códigos do autenticador, o código de vínculo e o token não vão para o log, a
trilha, o banco em claro nem o painel (o segredo só aparece no QR do cadastro).

## Quem tenta atacar o robô

Qualquer pessoa do Telegram acha um robô e escreve para ele. O que ela consegue, e o que foi testado
(`internal/api/telegram_ataque_test.go`, contra um Telegram de mentira):

| Quem | O que consegue |
|---|---|
| **Um estranho** | Nada: todos os comandos, os botões de verdade copiados do canal e da conversa de um administrador, e dados inventados são recusados, sem ler nem mudar nada. O `/ajuda` dele não diz o que o robô faz |
| **Um estranho que insiste** | 10 respostas a cada 15 minutos; todos os estranhos juntos, 60 por minuto. Depois, silêncio, e uma linha no log. A equipe continua atendida, e o `/vincular` não entra na conta de todos juntos |
| **Quem está num grupo ou no canal** | Nada: o robô só lê a conversa privada. O botão do canal confere a conta de quem toca e continua no privado |
| **Quem pega o celular desbloqueado** | Lê o que a pessoa leria e usa um terminal que já esteja aberto. Para aprovar, executar ou abrir terminal, precisa do código; cinco erros travam por 15 minutos, e sai aviso. Ponha senha no Telegram (Configurações › Privacidade › Senha do app) e no autenticador |
| **Quem tem o código do autenticador de outra pessoa** | Nada, fora do Telegram dela: o código só vale na conta e na conversa de quem confirmou, uma vez |
| **Quem saiu da equipe** | Conta local: perde na hora. Conta **desativada** no AD: perde em até 5 minutos e, reativada, volta sozinha, com a [conta de leitura](contas-desativadas.md) ligada. Só tirada do grupo, ou sem a conta de leitura: vale o perfil do último login, por até 90 dias: **desvincule** em Configuração › Telegram |
| **Quem descobre o token do robô** | Lê o que for mandado ao robô e escreve em nome dele; não dá ordens ao servidor. Troque o token no @BotFather |

Duas proteções do terminal (`/ps`, `/cmd` e `/sh`): a mesma mensagem roda **uma vez só**, mesmo que o Telegram a entregue de
novo depois de uma queda da rede; e a que ficou mais de 5 minutos na fila **não roda**: o robô pede para mandar de novo.

## Operação

- Log da partida: "Telegram desligado (sem PATCHD_TELEGRAM_TOKEN)", "Telegram ligado, sem
  canal de avisos (só o robô de aprovação)" ou "Telegram ligado: avisos no canal …".
- **Testar de dentro do contêiner** (a rede, o token e o canal que o servidor usa):
  `podman exec patchd-server /patchd-server telegram status` mostra o robô (o token vale) e o
  canal, sem mandar nada; `... telegram test` publica uma mensagem de teste no canal (na
  auditoria, `cli.telegram.test`). Os erros comuns vêm com o que fazer: token que não vale,
  canal inexistente ou sem o robô, robô sem permissão de publicar, rede bloqueada.
- "robô do Telegram atendendo": este servidor ficou com o robô. "robô do Telegram conectado: o
  Telegram respondeu": o robô está de pé (aparece a cada começo, inclusive depois de uma falha). "robô do Telegram parou;
  tento de novo em instantes": o Telegram respondeu com erro ou não respondeu (token revogado
  dá `401`); o servidor tenta de novo em 30 s, ou no prazo que o Telegram pedir (`429`).
- "robô do Telegram sem a chave mestra das integrações": configure
  `PATCHD_INTEGRATIONS_KEY_FILE` (o mesmo arquivo do Vision One e do Apple Business).
- "o segredo do autenticador não abre (chave mestra trocada?)": a chave mudou depois do
  cadastro; o admin cadastra o autenticador de novo.
- Os avisos que falharam saem na passada seguinte (5 minutos), como no e-mail.
- Para desligar tudo: tire o token e reinicie. Para só parar os avisos: apague o canal em
  Configuração › Parâmetros › Telegram.

### Quando o banco falha

- **Só leitura (o disco do PostgreSQL cheio):** o robô lembra na memória o que mandou e não conseguiu gravar, e não repete. Vale para o canal, a conversa privada e os e-mails. Ao reiniciar o servidor com o banco ainda assim, cada aviso pode sair mais uma vez.
- **Resultado de um job:** se o pedido de aviso não ficou guardado, a resposta diz "Não deu para guardar o aviso: acompanhe na página da máquina". O job existe do mesmo jeito.
- **Na hora do código:** a ação e o texto já escrito continuam esperando; é só mandar o código de novo.
