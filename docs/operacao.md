# Operação do patchd em produção

Guia de operação do compose de produção (`deploy/compose.yaml`). Nada aqui tem nome de
host, IP ou segredo do ambiente real: esses valores ficam em `deploy/.env` e
`deploy/secrets`, fora do git.

No RHEL, com Podman sem root e Quadlet (Aula 23.1): `docs/podman.md`. Lá, o agente também
sai do próprio servidor, sem o ambiente de desenvolvimento: `./deploy/agente.sh` (Aula 23.2). O `atualizar.sh`, o
`backup.sh`, o `restaurar.sh` e o `gerar-segredos.sh` são os mesmos (o `PATCHD_MOTOR=podman`
do `.env` decide); no lugar do `compose.sh`, os comandos da tabela de lá.

## Comandos do compose e atualização (Aula 10.4)

Variáveis `PATCHD_*` exportadas no shell valem mais que o `deploy/.env` na interpolação do
compose: um `docker compose up` digitado num terminal com o `.env` do desenvolvimento
carregado sobe a produção com a configuração errada. Por isso, em produção:

- `./deploy/compose.sh ARGS` no lugar de `docker compose -f deploy/compose.yaml ARGS`
  (`ps`, `logs --tail 50 server`, `restart server`…): o mesmo comando, sem nenhuma
  `PATCHD_*` do shell. Os outros scripts do `deploy/` fazem o mesmo.
- `./deploy/atualizar.sh vX.Y.Z` para trocar de versão (e na primeira subida):
  1. confere a árvore limpa e constrói `patchd-server:vX.Y.Z` com o commit atual, com o
     servidor antigo ainda no ar;
  2. faz uma cópia do banco (cifrada, se houver `backup_recipients`);
  3. anota versão e commit em `deploy/.env` e troca o servidor, esperando o healthcheck;
  4. diz se o banco mudou (migration antes e depois).

  A descrição da troca fica em `deploy/.atualizacao` (fora do git). Se o servidor novo não
  ficar saudável, o script para, mostra o fim do log e não desfaz nada sozinho.

  A cópia de um banco grande leva minutos: no terminal, o script escreve "ainda copiando...
  Ns" a cada 30 s, o que também mantém viva a sessão SSH. A cópia sai comprimida com zstd
  (bem mais rápida que a compressão padrão; se o `pg_dump` não aceitar, o script repete com a
  padrão), e a restauração lê as duas. Nada nessa etapa espera tecla.
  (Antes, no Podman, o `podman exec -i` ligado ao teclado só voltava depois de um Enter, e a
  sessão ociosa caía no meio da atualização.) Em conexões instáveis, rode dentro do `tmux` ou
  do `screen`: a queda da sessão interrompe o script.
- `./deploy/atualizar.sh --voltar`: se o banco não mudou, só troca a imagem de volta. Se
  mudou (migration nova), o servidor antigo não sobe nele (ele recusa um banco com
  migration que não conhece), e a volta exige restaurar a cópia de antes:
  `--voltar --confirmo`, com `PATCHD_BACKUP_IDENTITY_FILE` se a cópia for cifrada. O que
  aconteceu depois da cópia se perde; os agentes reenviam inventário e busca nos
  próximos ciclos.

A imagem leva a versão e o commit nos rótulos (`org.opencontainers.image.version` e
`.revision`). Imagens antigas ficam no host até alguém apagar: sem a imagem anterior, não
há volta rápida (`docker image ls patchd-server`, ou `podman image ls patchd-server`;
apague só as que não serão mais voltadas). Na primeira subida, com o banco vazio, não há
cópia antes da troca, nem volta (Aula 23.1).

## Cópia do banco (Aula 10.1)

Tudo o que o patchd sabe sobre o parque está no PostgreSQL: máquinas, inventários, buscas,
jobs, campanhas, prédios e janelas, tokens de registro, usuários locais e sessões. O
catálogo (MSRC, USN, Fedora, Apple, KEV) também está, mas se refaz sozinho na próxima
sincronização.

- **Cópia:** `./deploy/backup.sh [PASTA]` (sem PASTA: `PATCHD_BACKUP_DIR`, do ambiente ou do
  `deploy/.env`; sem ela, `deploy/backups`, fora do git). Cada cópia tem o tamanho do banco
  comprimido, e ficam as de 14 dias: com o repositório num `/home` pequeno, aponte
  `PATCHD_BACKUP_DIR` para um disco maior (`PATCHD_BACKUP_DIR=/srv/patchd/backups` no `.env`). O
  `pg_dump` roda dentro do container do Postgres, com o servidor no ar, e grava no formato
  custom. A cópia é conferida (`pg_restore --list`) antes de ganhar o nome final e recebe um
  `.sha256` e as contagens do momento ao lado. Cópias com mais de
  `PATCHD_BACKUP_KEEP_DAYS` dias (padrão 14) são apagadas; com `PATCHD_BACKUP_KEEP_COUNT=N`
  (no ambiente ou no `deploy/.env`), ficam só as N mais recentes, mais a de antes da última
  atualização enquanto ela não for desfeita (a do `atualizar.sh --voltar --confirmo`).
  `./deploy/backup.sh --limpar` aplica o limite na hora, sem fazer cópia. Cada cópia é registrada no banco
  (tabela `backup_runs`) e aparece nas métricas (`patchd_backup_last_*`).
- **Agenda:** `deploy/systemd/patchd-backup.{service,timer}` (todo dia às 02:30, com até
  15 minutos de sorteio; ajuste `WorkingDirectory`).
- **Fora do host:** uma cópia que só existe no mesmo disco do banco não protege contra a
  perda do host. Leve as cópias para outro lugar. A cópia tem hashes de senhas e de
  credenciais: pasta 700, arquivos 600, e cifrada (próxima seção) antes de sair do host.

## Cópias cifradas (Aula 10.3)

Com `deploy/secrets/backup_recipients`, o `backup.sh` cifra a cópia com o
[age](https://age-encryption.org) para as chaves **públicas** listadas ali e grava
`patchd-AAAAMMDDTHHMMSSZ.dump.age`. O servidor só cifra; decifrar exige a chave
**privada**, que nunca fica no servidor. Quem rouba o disco, a pasta de cópias ou o
destino fora do host leva arquivos que não abre.

1. Numa máquina de administração, fora do servidor, gere dois pares (dois, porque perder
   a única chave privada torna todas as cópias inúteis):
   ```bash
   age-keygen -o patchd-copias-A.txt      # imprime "Public key: age1…"
   age-keygen -o patchd-copias-B.txt
   ```
   Guarde as privadas em lugares diferentes: por exemplo, uma no cofre de senhas da equipe
   e outra em mídia offline. Para guardar a privada com senha (age 1.1 ou mais novo):
   `age -p -o patchd-copias-A.age patchd-copias-A.txt` e apague o `.txt`; o
   `age -d -i patchd-copias-A.age` pede a senha.
2. No servidor, só as públicas, uma por linha (`#` comenta):
   ```bash
   sudo apt install age
   printf '# operador\nage1…\n# cofre\nage1…\n' > deploy/secrets/backup_recipients
   ./deploy/gerar-segredos.sh            # "cópias: cifradas com age para 2 destinatário(s)."
   ```
   O `backup.sh` e o `gerar-segredos.sh` recusam o arquivo se ele tiver uma chave privada
   (`AGE-SECRET-KEY-…`).
3. Ensaio e restauração de uma cópia cifrada: a chave privada entra só durante o ensaio.
   ```bash
   PATCHD_BACKUP_IDENTITY_FILE=/media/chave/patchd-copias-A.txt \
     ./deploy/restaurar.sh --testar deploy/backups/patchd-AAAAMMDDTHHMMSSZ.dump.age
   ```
   O texto claro vai do `age` direto para dentro do container do Postgres, sem passar
   pelo disco do host. Chave de outro par ou arquivo adulterado: o `age` para com erro e
   nada é restaurado. Com `--confirmo`, a cópia é decifrada e lida (`pg_restore --list`)
   antes de o banco em uso ser apagado.

Trocar as chaves: gere o par novo, ponha a pública em `backup_recipients` (pode ficar ao
lado da antiga por um tempo) e guarde a privada antiga enquanto houver cópias feitas
com ela.

Depois de uma restauração, a tabela `backup_runs` volta ao estado da cópia: a métrica
mostra a cópia anterior até a próxima execução do `backup.sh`.

## Ensaio de restauração (todo mês)

```bash
./deploy/restaurar.sh --testar deploy/backups/patchd-AAAAMMDDTHHMMSSZ.dump
```

Restaura num banco temporário, compara as contagens com as do momento da cópia e apaga o
banco temporário. O banco em uso não muda. Uma cópia que nunca foi restaurada não é uma
cópia.

As contagens (`deploy/contagens.sql`) contam só as tabelas que existem no banco, e o ensaio
compara só os itens que a cópia e a restauração têm em comum: as tabelas mudam com as versões,
e a cópia de uma versão antiga continua conferível. As cópias feitas entre a migration 0094 (que
apagou `maintenance_windows`) e a correção das contagens saíram com o arquivo de contagens
vazio — o `psql: ERROR: relation "maintenance_windows" does not exist` na saída do
`backup.sh`. O dump delas está bom (o `backup.sh` o confere antes); o ensaio delas avisa e
confere só a restauração. Se as contagens falharem de novo, o `backup.sh` avisa e não grava o
arquivo vazio.

## Restauração de verdade

```bash
./deploy/restaurar.sh --confirmo deploy/backups/patchd-AAAAMMDDTHHMMSSZ.dump
```

Confere o SHA-256, para o servidor, apaga e recria o banco `patchd`, restaura em uma
transação só e sobe o servidor, que aplica as migrations mais novas que a cópia. O que
aconteceu depois da cópia se perde: os agentes reenviam o inventário e a busca nos
próximos ciclos; jobs e campanhas criados depois da cópia precisam ser pedidos de novo.

## O que não está no banco

Guarde à parte, com o mesmo cuidado:

| Item | Onde | Se perder |
|---|---|---|
| Senha e URL do banco | `deploy/secrets/db_password`, `database_url` | gerar outra e trocar com `ALTER ROLE` |
| Chave de jobs | `deploy/secrets/job_signing_key` | os agentes recusam todo job até serem recompilados com a chave nova |
| Segredo do cliente do RHBK | `deploy/secrets/oidc_client_secret` | gerar outro no RHBK (aba Credentials) |
| Chaves privadas das cópias (age) | fora do servidor (cofre e mídia offline) | sem nenhuma das duas, as cópias cifradas não abrem: gere um par novo e faça uma cópia já |
| Token das métricas | `deploy/secrets/metrics_token` | gerar outro (apague o arquivo e rode `gerar-segredos.sh`) e trocar no Prometheus |
| Certificado TLS | `deploy/tls` | pedir outro à CA interna |
| Configuração | `deploy/.env` | refazer a partir de `deploy/.env.exemplo` |
| Chave privada de release | offline, fora do servidor | reinstalar o parque com agentes que confiem numa chave nova |
| Versões publicadas do agente | `releases/` | assinar e publicar de novo a partir do build |

## Proxy na frente do servidor: sem redirecionar para http

- O agente recusa redirecionamento de `https` para `http` (no check-in, nos downloads e no
  registro): o Go repassaria a credencial da máquina (`Authorization`) ao mesmo host, agora em
  texto claro. Com um proxy reverso na frente do servidor, não configure redirecionamento para
  `http`; o agente responde com o erro "o servidor redirecionou de https para http" e não manda
  nada. De `http` para `https`, segue normalmente.

## Retenção do banco (Aula 10.5)

O banco guarda um inventário novo a cada mudança de software e uma busca por dia de cada
máquina; sem limpeza, essas duas tabelas crescem para sempre. O servidor apaga, de hora em
hora:

| O quê | Depois de | Fica sempre |
|---|---|---|
| inventários e buscas | `PATCHD_RETENTION_HISTORY_DAYS` (padrão 90; 30 a 3650) | o atual de cada máquina, por mais velho que seja |
| fotos da tela dos pedidos de ajuda | 30 dias depois de o pedido encerrar (fixo) | as dos pedidos abertos |
| jobs encerrados | `PATCHD_RETENTION_JOBS_DAYS` (padrão 400; 0 = sempre) | pendentes, entregues e os de campanha que ainda não acabou |
| campanhas encerradas | o mesmo prazo dos jobs, e só quando não sobrou job delas | em andamento e pausadas |
| quem usou cada computador (dias por conta) | 180 dias sem uso (fixo) | os usados depois disso |
| pedidos de ajuda encerrados, com o histórico deles, e as anotações apagadas da tela | o mesmo prazo dos jobs, contado do encerramento | os pedidos abertos e as anotações que ainda aparecem |

Ficam de fora: máquinas (inclusive aposentadas), tokens de registro, usuários e o
catálogo (este se refaz sozinho). As sessões do painel e as execuções do catálogo já têm a
limpeza delas.

Antes de mudar os prazos, veja o efeito (nada é apagado sem `-apply`):

```bash
./deploy/compose.sh exec server /patchd-server retention
```

Apagar não encolhe os arquivos do PostgreSQL: o espaço das linhas apagadas é reaproveitado
pelas linhas novas (autovacuum), e o banco **para de crescer**. Para devolver o espaço ao
disco é preciso `VACUUM FULL`, que trava a tabela enquanto roda: só numa janela, e só se
o disco precisar. Acompanhe por `patchd_db_bytes` e `patchd_db_table_bytes{tabela}`; uma
tabela que cresce sem parar depois da retenção é uma tabela sem retenção.

## Saúde do servidor

**Páginas do parque.** Parque, Visão geral, Patch e Terceiros mostram a compliance de todas as
máquinas. A avaliação de cada uma (o inventário inteiro contra o catálogo) fica guardada na
memória do servidor e só é refeita quando chega inventário ou busca nova, quando o catálogo
sincroniza, ou depois de 15 minutos; um laço a cada 5 minutos refaz o que mudou, para a página
não pagar. Reiniciar o servidor esvazia o cache: a primeira passada, 30 segundos depois da
partida, avalia o parque todo (com 300 máquinas, menos de meio segundo; avaliação de uma
máquina acima de 1 s vai para o log como lenta). O último contato e o reinício pendente valem
na hora, sem esperar o cache.

A página refaz na hora no máximo 50 avaliações (inventários novos, uma busca que chegou). Quando
são muitas de uma vez (o catálogo sincronizou, o prazo venceu para o parque inteiro, o servidor
acabou de subir), ela **não espera**: mostra a avaliação anterior, com o aviso "O catálogo
mudou: N máquina(s) aparecem com a avaliação anterior…", e acorda o laço, que refaz em segundo
plano. A máquina que ainda não tem avaliação nenhuma conta como desconhecido, com o motivo "em
avaliação"; o aviso no topo diz quantas são e a página se recarrega a cada 15 segundos até
terminar. Antes disso, uma Visão geral aberta nessa hora esperava o parque inteiro e, passados
45 segundos, dava erro interno. Uma falha interna numa tela do painel mostra a página "Algo deu
errado" com o **código do pedido**: é o `request_id` da linha `falha interna` no log, que diz
o que falhou (`op`) e por quê (`error`).

**Configuração › Saúde** (só admin) mostra se o servidor precisa de mais CPU, memória, conexões
do banco ou disco, com o porquê e o que fazer (desenho e regras em `docs/saude-servidor.md`).
Não depende do Prometheus. No compose, os limites que a tela cita ficam no serviço `server`
(`cpus:` e `mem_limit:`) e o tamanho do pool na `PATCHD_DATABASE_URL`
(`...?pool_max_conns=16`); as horas ficam 90 dias em `server_health_hourly`.

## Métricas e alertas (Aula 10.2)

O servidor publica `GET /metrics` (formato de texto do Prometheus) numa porta só dele:
`PATCHD_METRICS_LISTEN_ADDR` (padrão do compose `:9090`; vazio desliga). Com TLS no
servidor, a porta é HTTPS com o mesmo certificado. Sem o token (`Authorization: Bearer`,
o conteúdo de `deploy/secrets/metrics_token`), a resposta é 401. O compose publica a porta
só em 127.0.0.1; para um Prometheus em outra máquina, `PATCHD_METRICS_BIND` com o IP do
host e o firewall liberando só o IP do Prometheus.

Conferir no próprio host:

```bash
# O cabeçalho vem de um arquivo (printf é do shell): o token não aparece no ps.
curl -s --cacert CA.crt -H @<(printf 'Authorization: Bearer %s\n' "$(cat deploy/secrets/metrics_token)") \
  https://127.0.0.1:9090/metrics | grep -E '^patchd_(machines|coleta_banco_ok|tls_cert)'
```

| Métrica | Tipo | O que diz |
|---|---|---|
| `patchd_http_requests_total{rota,codigo}` | contador | requisições por rota (o padrão, nunca o caminho com IDs) e código |
| `patchd_http_request_seconds_total{rota}` | contador | tempo gasto por rota (dividido pelas requisições: a média) |
| `patchd_checkins_total{canal}` | contador | check-ins por canal (https, http) |
| `patchd_jobs_encerrados_total{tipo,estado}` | contador | resultados de jobs vindos dos agentes |
| `patchd_logins_total{metodo,resultado}` | contador | logins no painel (senha ou rhbk; ok, recusado, bloqueado, sem_grupo) |
| `patchd_agente_limitado_total{classe}` | contador | requisições de máquinas recusadas pelo limite por máquina (Aula 20.5; relatorio ou geral). Subindo: uma máquina fora do normal (o log diz qual, uma vez a cada 10 min) |
| `patchd_machines{canal}` | medidor | máquinas ativas pelo canal do último check-in (https, http, nenhum) |
| `patchd_compliance_machines{estado}` | medidor | máquinas por estado de compliance (RF-23) |
| `patchd_jobs{estado}` | medidor | jobs por estado |
| `patchd_catalog_last_success_timestamp_seconds{fonte}` | medidor | última sincronização boa de cada fonte |
| `patchd_catalog_last_run_ok{fonte}` | medidor | a execução mais recente deu certo (1) ou falhou (0) |
| `patchd_tls_cert_not_after_timestamp_seconds` | medidor | fim da validade do certificado em uso |
| `patchd_db_bytes`, `patchd_db_table_bytes{tabela}` | medidor | tamanho do banco e de cada tabela, com índices (Aula 10.5) |
| `patchd_retencao_apagados_total{tabela}` | contador | linhas apagadas pela retenção (Aula 10.5) |
| `patchd_coleta_banco_ok`, `patchd_coleta_banco_segundos` | medidor | a leitura do banco para as métricas deu certo, e quanto levou |
| `patchd_build_info{version,commit}`, `patchd_start_time_seconds`, `go_goroutines` | medidor | versão, início do processo, goroutines |

Os medidores do banco são lidos no máximo uma vez por minuto (coletas mais frequentes
recebem os mesmos números). Banco fora: `patchd_coleta_banco_ok 0` e os medidores do banco
somem, em vez de mostrar números velhos. Os contadores recomeçam do zero quando o servidor
reinicia; `rate()` e `increase()` do Prometheus tratam isso.

Nenhuma métrica tem nome de máquina, ID, usuário ou IP como rótulo: o número de séries
fica fixo, e a saída pode ir para um chamado sem limpeza.

Cópias do banco (Aula 10.3): `patchd_backup_last_success_timestamp_seconds`,
`patchd_backup_last_size_bytes` e `patchd_backup_last_encrypted`, da última linha de
`backup_runs`. Sem nenhuma cópia registrada, as três não existem (alerta
`PatchdNenhumaCopia`).

Prometheus: `deploy/prometheus/prometheus.exemplo.yml` (coleta com o token por arquivo) e
`deploy/prometheus/alertas.yml` (regras). Confira com
`promtool check config` e `promtool check rules` antes de recarregar.

## Fonte de busca falhando (Aula 16.2)

O painel avisa, na máquina e na Visão geral, quando a busca atual falhou numa fonte, com a
última busca em que ela respondeu. A fonte da política (`wua-default`: WSUS ou Microsoft) é
erro: sem ela, a máquina não recebe nada pelo Windows Update, e o job `windows_update` nem é
criado (`job create` explica). O catálogo offline é atenção.

Primeiro passo, na máquina (PowerShell como administrador): a mesma busca, fora do patchd.

```powershell
$q = (New-Object -ComObject Microsoft.Update.Session).CreateUpdateSearcher()
$q.Search("IsInstalled=0 and IsHidden=0").Updates.Count
```

Se falhar, o motivo está no WindowsUpdate.log (`Get-WindowsUpdateLog`); procure `SOAP` e
`ErrorCode`. Caso do lab (outubro de 2026): `0x80244007` com
`InvalidParameters: parameters.OtherCachedUpdateIDs` era o WSUS recusando a sincronização
(o catálogo dele passou do limite que ele aceita do cliente); a correção foi no WSUS, não
na máquina. Limpar a `SoftwareDistribution` da máquina não resolve esse caso: na primeira
sincronização vem o `0x80244010` (idas e voltas demais) e, com o cache cheio de novo, o
mesmo `0x80244007`.

### Fonte reserva: direto da Microsoft

Quando a fonte da política (WSUS) falha, ou não oferece um KB aprovado, a máquina pode
instalar direto do Microsoft Update. Vem **desligada**; liga em Configuração › Parâmetros ›
Agentes › **Fonte reserva do Windows**. As aprovações continuam no patchd: só sai o que foi
aprovado em Patch; o que muda é de onde o arquivo vem (e o tráfego vai para a internet, não
para o WSUS).

- **Na busca**: com a reserva ligada (o servidor avisa no check-in), quando a busca na fonte
  da política falha, o agente busca também direto na Microsoft e manda o resultado como mais
  uma fonte (`wua-microsoft`). Falhando, ela é atenção no painel, como o catálogo offline: não
  conta como "busca falhando" nem gera e-mail.
- **Na instalação**: o job `windows_update` diz a fonte. Sem o campo, é a da política (o job
  de sempre); com `"source": "microsoft"`, o agente procura direto no Microsoft Update (pelo
  UpdateID, ou só pelo KB quando nenhuma busca da máquina trouxe o UpdateID). O resultado do
  job começa com "fonte Microsoft Update".
- **Na campanha** (Instalar atualizações do Windows, ou Todas as atualizações do sistema): a
  opção "Se a fonte da política falhar ou não oferecer o KB, instalar direto da Microsoft". Com
  ela, "fonte da política falhando", "KB fora da busca" e "só no catálogo offline" viram jobs
  com a fonte Microsoft, em vez de ficar de fora. A conferência explica; com a reserva
  desligada em Parâmetros, a opção fica sem efeito e a nota do grupo diz "(reserva da
  Microsoft desligada em Parâmetros)".
- **No mesmo job** (desde a v0.18.33): quando a política **oferece** o KB na busca, o job vai
  por ela, como sempre, mas com a reserva marcada (`"fallback": true`) se a campanha tem a
  opção, a reserva está ligada, a máquina permite e o agente anuncia que sabe
  (`microsoft_update.in_job` na busca). Na hora, se a política não entregar (a busca falha, o
  KB sumiu do WSUS, o download falha), o agente refaz o mesmo pedido direto na Microsoft, sem
  esperar outra busca nem outra campanha. O resultado diz "a fonte da política não entregou
  (motivo); fonte Microsoft Update: ...". "Agora não" (outra instalação em andamento) volta
  como adiado, sem ir à Microsoft; a falha da instalação em si (o instalador do KB falhou)
  também não muda de fonte. Agente anterior: o job vai sem a marca, como antes.
- **Agentes antigos**: a fonte nova só vai para quem a anuncia na busca. Os antigos continuam
  como hoje; na campanha aparecem como "agente sem a fonte Microsoft (atualize o agente)".
- **GPO**: com `DoNotConnectToWindowsUpdateInternetLocations` ou `DisableWindowsUpdateAccess`
  em `HKLM\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate`, a máquina não fala com a
  Microsoft: o agente não busca lá, recusa o job dessa fonte, e a campanha a deixa de fora com
  "Microsoft bloqueada: GPO ...".

## Formulário da campanha (Aula 16.6)

O formulário de Gerenciar › Campanhas fica em coluna: o tipo em cartões com uma linha de
explicação, e só os campos do tipo escolhido à vista (Programa no de terceiros; Fontes ou KBs
no atualizar pacotes e no Windows; Aviso no reiniciar). Os prédios do escopo começam recolhidos,
com os andares dentro de cada um. Tudo por CSS (`:has()`), sem JavaScript, dentro da CSP do
painel; num navegador sem `:has()`, todos os campos aparecem, como antes. O servidor ignora
os campos que não valem para o tipo, então nada muda na conferência. `?tipo=reboot` abre
com o reinício escolhido.

### Campanhas de "tudo"

- **Todas as atualizações do sistema** (`sistema_todas`): cada máquina da etapa
  recebe, no próximo check-in (ou na janela), tudo o que está pendente nela **e aprovado em
  Patch**. Linux: um job de atualizar pacotes com os pacotes (até 100, as exploradas primeiro);
  Windows: um job de atualizações do Windows com os KBs que a fonte da política mostra (até 20;
  nunca reinicia); macOS: uma encomenda, que o Mac leva em segundo plano. Com janela ou horário
  fixo, o Mac com Intel, e o com Apple Silicon em que a conta de suporte autoriza, instala e
  reinicia sozinho, só sem ninguém com a sessão aberta; nos outros casos, a pessoa autoriza na
  hora que escolher ([macos.md](macos.md)). O job conclui
  quando o Mac aceita a encomenda, e não quando ele atualiza: quem ainda falta aparece na
  situação do parque. Para liberar tudo de uma vez, aprove em lote em Patch antes, sem **Entregar já**: com
  ele, os computadores recebem sozinhos ([entrega-automatica.md](entrega-automatica.md)), sem passar pelas etapas;
  a conferência da campanha avisa quando é o caso, e traz o botão que para a entrega.
- **Todos os programas de terceiros aprovados** (`terceiros_todos`, com as regras de
  terceiros): cada programa vai para a versão aprovada mais nova, **só onde já está
  instalado** em versão antiga; um job por programa. Programa aprovado sem instalador pronto
  fica fora, nas notas da campanha ("vscode 1.141.0 não pronto"). Um adiado tenta de novo só
  aquele programa.
- As duas seguem o escopo por prédio e andar, com piloto opcional, observação, prazo ou janela
  de cada prédio, como as outras. Linha de comando: `campaign create -type sistema_todas
  -all-buildings` ou `-type terceiros_todos -buildings ID,ID` (veja
  [implantacao-por-predio.md](implantacao-por-predio.md)).

### Reinício (e qualquer campanha) de madrugada

- **Na máquina** (aba Pendências, com reinício pendente): além de "agora" e "na próxima janela
  do grupo", **em horário marcado**: o dia e a hora (sugestão: a próxima 02:00, no fuso do
  painel, `PATCHD_TIMEZONE`) e por quanto tempo o pedido vale (1 a 6 h). O servidor guarda o
  job e só o entrega no primeiro check-in a partir do horário; se a máquina ficar desligada o
  intervalo todo, o job vence sem reiniciar. Até 14 dias à frente. Não pede a confirmação de
  sessões ativas: o horário é o combinado.
- **Ligar pela rede 10 min antes** (opcional, na mesma tela): agenda o pacote mágico pelos
  repetidores da sub-rede, como o botão "Ligar pela rede", só que para 10 minutos antes do
  horário. Os repetidores precisam estar ligados nessa hora. Sem repetidor, sem MAC ou sem
  rede conhecida, o reinício é agendado do mesmo jeito e a tela diz por que o ligar não foi.
- **Na campanha** (qualquer tipo), em "Quando": **em horário fixo, todo dia às HH:MM por N h**.
  Vale para todos os prédios, sem mexer na janela de cada um (que continua
  valendo para os outros jobs "na janela"). Cada etapa, quando é liberada, recebe os jobs com
  início no próximo horário; o job vence no fim dele. `campaign show` mostra o horário.

### O download do instalador caiu

O agente baixa o instalador do servidor com retomada: a conexão que cai no meio continua do
ponto onde parou. Desde 14/11/2026 (agente novo), a que cai **antes do primeiro byte** (um
firewall ou proxy que derruba a conexão, o servidor reiniciando numa atualização, um 5xx)
também é repetida, até 5 tentativas com espera crescente, diferente de máquina para máquina.
Antes, a primeira queda virava "o instalador não chegou a rodar" e contava como falha.

Se depois das tentativas a rede ainda não deixa, o job volta **adiado** ("tentar depois (download
do instalador: ...)"), não falho: a campanha tenta de novo de hora em hora (até 24) e não
pausa por um problema que não é da máquina. O que não é da rede continua falha ou recusa: o
servidor não tem o arquivo, o tamanho ou o SHA-256 não confere. O mesmo vale para os pacotes
do cache do Windows Update.

Para saber onde a conexão caiu, procure o `request_id` da mensagem no log do servidor. Se
ele não aparece, o pedido não chegou ao patchd: caiu no caminho (firewall, NAT, proxy, o
encaminhamento de porta do container). Se aparece, a linha diz o que o servidor respondeu.

### Programa aberto na instalação de terceiros

Com o programa aberto em qualquer sessão (o `soffice.exe` do Iniciador rápido do LibreOffice,
o Firefox numa sessão desconectada), o agente não instala: o job volta **adiado**, e nada foi
baixado nem executado. Duas ajudas:

- **Tentar assim que fechar** (automático, agentes novos): o agente vigia, a cada minuto, o
  programa que adiou o job. Quando nenhum executável dele está rodando, faz um check-in
  antecipado (motivo `programa-fechado`) com o job em `unblocked`; o servidor marca o job, e a
  campanha pede de novo no passo seguinte, sem esperar a hora. Dois minutos depois, outro
  check-in busca o job novo. Na campanha em horário fixo ou na janela, o job novo espera o
  horário, como os outros. A vigia dura 24 h e não sobrevive ao reinício do serviço (aí vale a
  nova tentativa de hora em hora, até 24). Agentes antigos: de hora em hora, como antes.
- **Fechar o programa com aviso** (opção da campanha de terceiros, desligada por padrão): em
  "Programa aberto na hora", **fechar com aviso de 5, 15, 30 ou 60 min**. Só com horário
  (**em horário fixo**, de madrugada, ou **na janela** do grupo): com prazo, o programa seria
  fechado em pleno expediente, e o painel recusa. No horário da campanha, com o programa aberto:
  1. o agente baixa e confere o instalador primeiro (nada fecha à toa);
  2. em cada sessão **ativa** com o programa, o usuário vê o aviso ("o programa será fechado às
     HH:MM para instalar a atualização de segurança; salve seu trabalho"), e o agente espera o
     prazo; se a pessoa fechar antes, segue;
  3. pede para o programa fechar, de dentro da sessão, como o X da janela (um `taskkill` sem
     `/F`, com o token do próprio usuário);
  4. se em 2 minutos ele não fechou (uma pergunta "salvar?" sem resposta), fecha à força: **o
     que não foi salvo se perde** (Firefox e LibreOffice recuperam as abas e documentos na
     próxima abertura, mas não garanta isso a ninguém);
  5. instala. O resultado do job diz o que aconteceu ("aviso de 15 min em 1 sessão(ões);
     fechado à força...").

  Num **Mac**, os passos são os mesmos até o pedido de fechar, que é o *Encerrar* do menu, e **nada
  fecha à força**: com algo por salvar, o macOS pergunta à pessoa, o programa continua aberto e o job
  é adiado. Quando ele fecha, abre de novo depois da atualização, na mesma sessão: o OneDrive fechado
  de madrugada não fica parado.

  Em **sessão desconectada** ninguém vê o aviso: o agente pede e força sem esperar. Se nem à
  força fechar, o job volta adiado. Só vai para agentes que anunciam a capacidade
  `fechar-programa-v1` no check-in (o servidor guarda as capacidades da máquina); para os
  outros, e para programas cuja regra não lista os executáveis, o job segue como hoje (adia).
- **Fechar o programa e instalar, pela Central** (o usuário decide): o pedido da Central que
  ficou **adiado** porque o programa estava aberto ganha, em **Meus pedidos**, o botão
  **Fechar o programa e instalar agora** (o texto pede para salvar antes). O clique pede de
  novo, com o fechar: o servidor confere que o programa continua na loja com a mesma ação
  (atualizar ou instalar), sem aprovação da TI, sem outra instalação em andamento, que a regra
  lista os processos e que o agente anuncia `fechar-pelo-usuario-v1`. O agente baixa e confere
  o instalador, **pede para o programa fechar na sessão de quem pediu** (como o X da janela),
  espera até 15 s e **força** se ele não fechou; sem aviso, porque quem pediu já confirmou. Se o
  programa estiver aberto também na **sessão de outra pessoa** (máquina com mais de um
  usuário), nada é fechado e o job volta adiado. O resultado diz "fechado a pedido de …, pela
  Central: fechado normalmente / à força". O que não estava salvo no programa se perde. Com a
  regularização (a instalação antiga sai antes), o botão não aparece.
- **Tentar com o programa aberto antes de adiar** (opção de cada programa, desligada por
  padrão): na página do programa, cartão Instaladores guardados, marque **Tentar instalar com
  o programa aberto antes de adiar** e Guardar (só admin; vale para os programas com a lista de
  processos). Para os que se atualizam abertos: o Chrome, o Firefox, o Edge, o Teams, os
  instaladores que trocam os arquivos e pedem para reabrir. Com o programa aberto, o agente
  baixa, confere e **roda o instalador** mesmo assim:
  - deu certo: o job conclui com "instalado com o programa aberto (1 chrome.exe na sessão 1):
    a versão nova vale quando ele for reaberto"; o inventário seguinte mostra a versão nova
    (alguns só trocam a versão ao reabrir: o job pode ficar "sem efeito no inventário" até lá);
  - não deu (o código de "arquivo em uso", ou qualquer falha): o job volta **adiado** por
    programa aberto ("tentou com o programa aberto … e não deu"), não falhado, e entra no
    **tentar assim que fechar**;
  - com **fechar com aviso** na campanha, a tentativa vem antes: se não der, o programa fecha
    com aviso e o instalador roda de novo.

  A opção só aparece nos programas **com a lista de processos**. Sem ela (o Chrome do
  manifesto, ou um programa incluído sem "Processos do programa"), o agente não confere se o
  programa está aberto: instala sempre, mesmo aberto, e nunca adia por isso; a página do
  programa diz isso no lugar da opção (nos incluídos pelo painel, preencha os processos em
  Editar para o agente esperar fechar e a opção aparecer).

  Não tenta na **regularização** (remover a instalação antiga com o programa aberto é pior que
  esperar). Instalador que falha no meio com o programa aberto pode deixar a instalação pela
  metade: ligue só para os programas que você conferiu numa máquina. Vai só para agentes que
  anunciam `tentar-aberto-v1`; os antigos adiam, como antes. A escolha fica no banco (migração
  0081), vale na hora para os próximos jobs (campanha, painel, autoatendimento, Padronização) e
  vai para a auditoria (`terceiros.tentar_aberto`). No manifesto, o campo é
  `install.try_open` (exige `processes`).

### Acompanhar uma campanha grande

A página da campanha mostra os jobs de uma etapa por vez (o atual, ou o
escolhido em "ver jobs"): os estados viram contadores clicáveis (pendente, concluído, falhou,
adiado...), a busca acha a máquina pelo nome ou pelo começo do ID, e nas campanhas de
terceiros dá para filtrar por programa. Cem jobs por página, com anterior/próxima. A máquina
que fica fora por inteiro (sem inventário do Windows, arquitetura desconhecida) aparece uma
vez nas notas, não uma vez por programa.

**CSV do resultado.** "Baixar CSV" no quadro da campanha traz todas as etapas,
uma linha por job: campanha, etapa, prédio, andar, job, máquina (ID e nome), programa, estado, detalhe (com a
explicação dos códigos de erro do Windows Update), início da janela e quando encerrou (UTC). A
tabela de cada grupo tem o seu "Baixar CSV", com o mesmo filtro da tela (estado, programa,
máquina): por exemplo, só os que falharam no grupo 1. Mesmo formato das outras exportações
(";" e BOM, abre direto no Excel); cada download fica na auditoria (`exportar.csv`).

O detalhe da campanha pausada começa pelo resumo por motivo ("247 job(s) sem sucesso (231
expirado, 14 rejeitado, 2 falhou)") e o que fazer; a lista dos jobs fica no fim, atrás do
"leia mais" (no painel) e fora do e-mail de campanha pausada.

### Arquivar e excluir campanhas

As campanhas não somem sozinhas. A **encerrada** (concluída ou cancelada) pode ser
**arquivada**: sai da lista, sem perder nada, e fica em **Arquivadas** (link no alto da
lista), de onde volta (**Desarquivar**) ou é **excluída**. O botão **Arquivar as encerradas
(N)** tira da lista todas as concluídas e canceladas de uma vez. A em andamento ou pausada não
se arquiva: primeiro cancele.

**Excluir** vale só para a arquivada e pede confirmação: a campanha some de vez; os jobs dela
continuam em Gerenciar › Execuções, sem a ligação com ela. Tudo vai para a auditoria
(`campanha.arquivar`, `campanha.arquivar-encerradas`, `campanha.desarquivar`,
`campanha.excluir`).

### Reenviar o que não deu certo

Duas formas, que se somam:

- **Executar de novo e repetir**: na página da campanha, sem criar outra. Ver
  [campanhas-que-repetem.md](campanhas-que-repetem.md).
- **Reenvios automáticos** (formulário da campanha, ou `campaign create -resend N`): de 0 a 5
  vezes por máquina, o motor manda de novo o job que **expirou** (máquina desligada ou fora da
  rede no prazo: vai de novo na hora, com o mesmo prazo, janela ou horário da campanha) ou que
  **falhou** (depois de 1 hora). Só esgotados os reenvios a falha conta e pausa a campanha. O
  **recusado** não volta sozinho: o agente recusa por assinatura, sistema ou versão, e tende a
  recusar de novo. Padrão 0: a primeira falha pausa, como antes.
- **Botão "Reenviar"** (página da campanha, só admin, na pausada ou em andamento): o cartão
  "Reenviar o que não deu certo" conta os jobs sem sucesso da etapa atual por
  motivo (expirados, que falharam, recusados, adiados até o limite de tentativas), todos
  marcados; desmarque o que não quer. No minuto seguinte o servidor refaz o plano de cada
  máquina e manda o job de novo; a que já não precisa (em dia, sem o programa, sem reinício
  pendente) sai como "dispensado". A campanha volta a andar **sem aceitar as falhas**: o que
  falhar de novo pausa de novo (diferente de "Retomar", que aceita as falhas e segue para o
  próximo grupo). O pedido fica na auditoria (`campanha.reenviar`) e nas notas da campanha.

O adiado até o limite (24 tentativas) ganha uma tentativa a mais por pedido.

## Autoatendimento: o canal local no Windows (Aula 17.3)

O agente do Windows atende o app do usuário por um named pipe, `\\.\pipe\patchd-autoatendimento`,
e fala com o servidor com a credencial da máquina. Quem pede não é algo que o app informa:
o agente lê a conta e os grupos do token do Windows de quem abriu o pipe.

- Quem pode abrir: usuários com sessão interativa (console ou área de trabalho remota). O
  pipe recusa conexões de outra máquina (`PIPE_REJECT_REMOTE_CLIENTS` e um ACE negando
  LOGON DE REDE). Um processo de serviço, ou uma tarefa agendada sem sessão, é recusado
  mesmo como administrador. O usuário pode abrir o canal, mas não pode criar uma instância
  dele: sem `FILE_CREATE_PIPE_INSTANCE`, ninguém se passa pelo agente.
- Se outro processo já tiver um pipe com esse nome quando o agente sobe, o agente não
  atende. O log mostra `autoatendimento: canal local fechado` com o motivo.
- O app só lê o token com nível de identificação: o agente sabe quem é o usuário, mas não
  age como ele. O app confere se o dono do pipe é o SYSTEM ou o grupo Administradores antes
  de mandar o pedido.
- Grupos que contam: os ligados no token, inclusive os aninhados, que o controlador de
  domínio resolveu no logon. Ficam de fora os "só para negar" (o Administradores de quem
  está com o UAC). Quem entrou num grupo novo precisa sair e entrar de novo na sessão. O
  nome do grupo é resolvido pelo controlador, ou pelo cache do Windows; sem resposta, o
  grupo fica de fora da loja daquela vez.
- Limites, por usuário: 5 pedidos (atualizar, instalar) e 60 consultas (loja) a cada 10
  minutos. A máquina inteira atende 4 pedidos ao mesmo tempo; além disso, a resposta é
  "ocupado".
- Pedido aceito (job criado): o agente faz o check-in na hora, sem esperar a próxima hora,
  com no mínimo 30 s entre um check-in e outro. O job chega e a instalação começa.

Na máquina, na sessão do usuário (sem elevar): `patchd-agent selfservice whoami`,
`selfservice catalog` e `selfservice request -app ID -action atualizar|instalar`. No log do
agente (`C:\ProgramData\patchd\logs\agent.log`), procure por `autoatendimento`.

## Central de software, o app do usuário (Aula 17.4)

No Windows, o serviço do agente põe a Central de software para abrir no logon de todos os
usuários: a chave `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, valor
`patchd-central-de-software`, aponta para `C:\Program Files\patchd\patchd-app.exe app`. O
`patchd-app.exe` é um executável próprio (`cmd/app`), compilado como programa gráfico (o logon
não abre janela de console). O agente do Windows o traz embutido, comprimido e com o SHA-256
do build, e o grava sem mudar um byte; com o app aberto nas sessões, o `patchd-agent.exe`
continua livre para a atualização automática. Cópia em uso é renomeada (`.old-...`) e sai
quando ninguém mais a usa.

**Antivírus.** Até a versão de 16/11/2026, o serviço montava o `patchd-app.exe` a partir do
próprio executável (trocando o subsistema no cabeçalho e a descrição no recurso de versão).
Um antivírus por aprendizado de máquina (o Trend Micro Apex One, com a detecção
`Troj.Win32.TRX.XXPE50FFF111`) tomou isso por um "dropper" instalando persistência e pôs a
cópia em quarentena. Agora o arquivo sai pronto do build, igual em todas as máquinas da mesma
versão. Para a equipe de segurança:

- o SHA-256 do `patchd-app.exe` de cada versão sai no fim do `deploy/agente.sh` (e em
  `dist/SHA256SUMS`); o do `patchd-agent.exe` está no manifesto assinado
  (`releases/VERSÃO/manifest.json`);
- o agente confere o SHA-256 da Central embutida antes de gravar;
- a exceção mais estável é pela pasta `C:\Program Files\patchd\` (só administradores e o
  SYSTEM escrevem nela): o hash muda a cada versão;
- com o arquivo restaurado da quarentena (ou depois da exceção), o serviço do agente põe a
  Central e a chave Run de volta na próxima partida.

O que fazer quando um antivírus acusa, e o que o projeto faz para não ser confundido com um vírus: [antivirus.md](antivirus.md).

- **Atalho na área de trabalho.** O serviço põe em `C:\Users\Public\Desktop` (a área de
  trabalho de todos os usuários) o atalho da Central, com o ícone dela e o nome da
  Central no painel (Configuração › Parâmetros › Aparência › Nome da Central de software; um
  nome que não vale como nome de arquivo fica "Central de software"). O atalho abre o
  `patchd-app.exe` sem argumentos, e a Central mostra a página no navegador; com a Central já
  aberta na sessão (a do logon), a execução do atalho avisa a aberta, que mostra a página, e
  sai. O nome trocado no painel troca o atalho (o antigo sai) na próxima consulta da Central. O
  atalho da Central é qualquer `.lnk` da pasta que aponta para o `patchd-app.exe`; ele sai com
  `-user-app=false` e com `patchd-agent service uninstall`, e fica na reinstalação da
  atualização automática (no lugar em que o usuário o pôs). Um atalho da regra de um programa
  com o mesmo nome da Central é ignorado, com aviso no log.
- **O ícone.** A Central tem ícone próprio (a grade de aplicativos com o "+", em
  `cmd/app/icone/`): no Explorer, no atalho e perto do relógio. O `scripts/build.sh` o grava no
  `patchd-app.exe`, com o recurso de versão; `PATCHD_APP_ICON` troca por outro `.ico` (o da
  organização), de preferência com os tamanhos 16, 24, 32, 48 e 256. Os atalhos criados com o
  escudo do Windows (a versão anterior) são refeitos com o ícone novo. Um `patchd-app.exe`
  compilado sem o `build.sh` mostra o escudo perto do relógio.
- O app mostra o ícone perto do relógio. Clique abre a página no navegador padrão; o menu
  (botão direito) tem "Fechar este ícone". Quando aparece atualização nova para o usuário,
  vem um aviso do Windows (até 2 min depois do logon e a cada 4 h).
- A página é servida só em `127.0.0.1`, numa porta do sistema, sob um caminho com um segredo
  novo a cada sessão. Sem o segredo, nada responde; o Host e a origem dos formulários são
  conferidos. A página não tem JavaScript; durante uma instalação, ela se atualiza sozinha.
- Desligar (servidores, máquinas sem usuário): o serviço com `-user-app=false` (ou
  `PATCHD_USER_APP=0`). No próximo início, o serviço tira a chave e a cópia.
- `patchd-agent app -no-tray` serve a página sem ícone e sem avisos e mostra o endereço no
  terminal (para testes).
- **Linux e macOS** (desde 16/12/2026): a Central abre no início da sessão (`patchd-agent app`)
  e abre a página no navegador do usuário (`xdg-open`; `open` no Mac). No Linux, o serviço põe
  a Central no **menu de aplicativos**, com o nome do painel e o ícone do escudo
  (`/usr/share/applications/patchd-central.desktop`): o item abre a página, ou pede à Central
  já aberta que abra (um socket na pasta privada da sessão). Sem lugar para o ícone,
  os avisos (atualização nova, pedido concluído, a "Minha Proteção") vão para as notificações
  do sistema (`notify-send` no Linux; a Central de Notificações no Mac).
- **Ícone na bandeja do Linux:** o escudo aparece na área de notificação (StatusNotifierItem,
  pelo D-Bus da sessão: KDE, XFCE, Cinnamon, MATE e o Ubuntu; no GNOME puro, só com a extensão
  AppIndicator). Clique abre a página; o menu tem "Abrir" e "Fechar este ícone"; passando o
  mouse, o estado da "Minha Proteção"; os avisos saem pelo servidor de notificações, e o clique
  no aviso abre a aba dele. Sem área de notificação, a Central segue sem ícone, como acima.
- **Ícone na barra de menus do Mac:** o escudo do sistema (`checkmark.shield`, que segue o modo
  claro e o escuro) na barra de menus, com o menu "Abrir" e "Fechar este ícone" e, passando o
  mouse, o estado da "Minha Proteção". Sem cgo: um auxiliar em JavaScript for Automation
  (`osascript -l JavaScript`) que a Central abre e fecha. Os avisos vão para a Central de
  Notificações. "Fechar este ícone" vale até o próximo logon (o launchd só reabre a Central que
  caiu). Se o ícone não aparece em 15 s, a Central segue sem ele.

### Organizações aceitas nos instaladores (Aula 20.5b)

Com `-allowed-signers`, o agente do Windows só executa instalador de terceiros (job do
painel, campanha ou pedido da Central) com assinatura Authenticode válida de uma das
organizações da lista. É a defesa contra quem tem a chave de jobs (o servidor comprometido,
ou a chave roubada): o job pode dizer o que quiser, a lista é da máquina.

- Na instalação (ou numa reinstalação, que mantém a credencial), pela flag, que vai para a
  linha de comando do serviço:
  ```
  patchd-agent.exe install -allowed-signers "Google LLC;Mozilla Corporation;Microsoft Corporation;NOTEPAD++;The Document Foundation"
  ```
  A variável `PATCHD_ALLOWED_SIGNERS` vale para quem roda o agente à mão; o serviço guarda
  só a flag.
- O nome é o O= do certificado, exatamente como o `signer` do manifesto (Patch › Terceiros ›
  programa, "assinatura exigida: …").
- Programa sem assinatura (o 7-Zip) deixa de ser instalado pelo patchd nas máquinas com a
  lista: o job volta "rejeitado", com o motivo.
- O resumo da máquina no painel mostra a lista ("Instaladores aceitos"); sem ela, o aviso
  "qualquer assinatura". Agentes anteriores à v0.17.8 não informam (a linha não aparece).

### Pasta de dados do agente (Aula 20.6)

- O install e a partida do serviço conferem a pasta de dados: ela não pode ser link nem
  junção (o install recusa: confira quem a criou, apague e rode de novo); o dono passa a ser
  Administradores (root no Linux e no macOS), e tudo dentro volta a herdar só dela. O que foi
  corrigido sai no log do agente: "pasta de dados corrigida na partida", com o detalhe.
- Um "dono trocado" numa máquina recém-instalada por um administrador é normal (o Windows
  põe a conta dele como dona). Numa máquina em que ninguém mexeu, ou um "link ou junção
  apagado", investigue: alguém preparou a pasta antes do patchd.
- O TEMP dos instaladores é `pasta de dados\tmp\job-N`; as pastas com mais de 7 dias saem
  no job seguinte.

### Loja no Mac, pelo Installomator (16/12/2026)

No Mac, a loja da Central sai das **mesmas ofertas** do autoatendimento (Configuração ›
Autoatendimento): a oferta é por programa, e o manifesto tem uma regra por sistema. A coluna
Programa mostra onde cada um aparece (Windows, Mac, ou Windows e Mac). Entram os programas com
a etiqueta do Installomator na regra do macOS:

- **Atualizar**: instalado em /Applications, abaixo da versão aprovada mais nova do programa
  (a mesma do botão Atualizar da aba Pendências do painel);
- **Instalar**: não instalado, com a oferta de instalar e uma versão aprovada;
- em dia, instalado (a oferta só instala), ou bloqueado com o motivo (sem versão aprovada,
  duas cópias, versão ilegível).

O pedido cria o job do botão do painel: o Installomator com o script conferido no servidor,
o usuário como autor (`autoatendimento: conta`), um por vez por máquina, com a aprovação da
TI quando a oferta pede. A loja fica **vazia** enquanto o Installomator não está pronto: o
agente do Mac anterior a ele, ou o script fora do cache (os mesmos avisos da aba Pendências).
O "Fechar o programa e instalar" não vale no Mac (o próprio Installomator trata o programa
aberto). Os programas por usuário e as atualizações do sistema ficam fora, como antes.

### Loja e Meus pedidos (Aula 17.5)

- **Loja**: o que a oferta deixa o usuário instalar do zero, com uma confirmação antes do
  pedido; o que já está instalado; e o que está oferecido, mas indisponível agora (o motivo é
  o mesmo da prévia em Configuração › Autoatendimento).
- **Meus pedidos**: os 10 pedidos mais recentes do usuário naquela máquina (o servidor filtra
  pelo autor `autoatendimento: DOMINIO\usuario`), com a situação do job. Outro usuário da
  mesma máquina não vê os pedidos de quem não é ele. "Adiado" é o programa aberto na hora da
  instalação: o pedido não volta sozinho para a fila; o usuário fecha o programa e pede de
  novo.
- Depois de um pedido aceito, o app confere a cada 30 s até o job terminar e avisa no ícone
  ("pronto", "adiado" ou "não deu certo").
- Agentes até a v0.17.1 não repassam os pedidos ao app (o campo é novo no protocolo).

### Reinício na hora do usuário (Aula 17.6)

- A aba **Reinício** aparece com o reinício pendente lido na hora pelo agente (a loja do
  servidor traz o da última busca, que pode ter um dia). O usuário escolhe: agora (2 min de
  aviso), daqui a 1, 2 ou 4 horas, ou 12:00 e 18:00 de hoje, até 12 h à frente.
- O pedido vira um job `reboot` com a hora (`at`), autor `autoatendimento: DOMINIO\usuario`,
  na auditoria como os outros pedidos. O agente agenda o `shutdown /r` para aquela hora; o
  Windows mostra o aviso. Sem reinício pendente na hora em que o job chega, ele volta
  dispensado, como na 16.5.
- Dois reinícios na mesma máquina (o do usuário e o de uma campanha, por exemplo): vale o
  mais cedo. O agente cancela o mais tarde, se for o caso, e o job dele volta dispensado
  ("já havia um reinício agendado para antes"), sem pausar a etapa da campanha.
- Em servidor (Windows Server), o app mostra que o reinício é com a TI, e o servidor recusa
  o pedido.
- **No Linux** com área de trabalho, a aba é a mesma, e o aviso na tela é do próprio agente
  ([linux.md](linux.md#atualizar-e-reiniciar-com-a-pessoa)). Num servidor Linux ela não aparece.
- O ícone lembra do reinício pendente sem hora escolhida a cada 4 h; o clique abre a aba.
- **Reiniciou pelo menu do sistema, e a pendência não sumiu?** O painel e a *Minha Proteção* mostram o que a última
  busca disse. O agente percebe o reinício no primeiro check-in depois de ligar e faz a busca de novo; a pontuação
  sai em até 5 minutos depois dela. Os agentes de antes de 26/12/2026 só contam na busca do dia seguinte: para não esperar,
  **Buscar atualizações agora**, na página da máquina.
- **Continua depois da busca nova?** Então falta mesmo. A aba **Reinício** diz por quê. Dois motivos comuns no Windows:
  *Desligar* e ligar não conta (a inicialização rápida guarda o sistema como estava; só *Reiniciar* conclui a
  atualização), e algumas atualizações pedem mais de um reinício.
- O pedido com hora exige o agente v0.17.3: os anteriores recusam o campo `at`.
- **Por que e o quê.** A aba mostra também:
  - **por que reiniciar**: os sinais do Windows em palavras simples (o Windows Update instalou
    atualizações; componentes do Windows esperam o reinício; um programa deixou arquivos para
    trocar na próxima inicialização), lidos na hora pelo agente;
  - **o que foi atualizado desde o último início**: o histórico do Windows Update da última
    busca (as instalações que deram certo) e os programas que o patchd instalou (nome e
    versão), o mais novo primeiro, até 20. Se a máquina reiniciou depois da busca, o que foi
    instalado antes sai da lista;
  - **quem marcou o reinício**: "você", "outro usuário deste computador", "a campanha de
    atualizações da equipe de TI" ou "a equipe de TI" (o nome de quem é da TI não aparece).

  Exige o servidor e o agente desta versão; os anteriores mostram a aba como antes.

### O autoatendimento no painel (Aula 17.7)

Atendimento › Pedidos de software mostra, para os dois perfis, o que os usuários pediram nos
últimos 7, 30 ou 90 dias: os pedidos que viraram job (autor `autoatendimento: ...`), com o
programa e a versão dos parâmetros assinados, e como terminaram (em andamento, concluídos,
adiados, não deram certo), os programas mais pedidos e as recusas recentes (da auditoria).
Os indicadores filtram a tabela. Muitos "adiados" de um programa pedem uma campanha fora do
expediente; "não deram certo" repetidos num programa pedem olhar o instalador aprovado.

A mesma oferta serve ao Windows, ao Mac e ao Linux. A coluna do programa diz em quais deles a loja o mostra. No Linux ele vem dos
repositórios do computador, sem versão a aprovar, e a oferta que só atualiza não aparece ([linux.md](linux.md), "Instalar um programa").

## Auditoria: retenção e linha de comando (Aula 18.1)

- **Retenção da trilha**: `PATCHD_RETENTION_AUDIT_DAYS` (padrão 1825 dias, 5 anos; `0` guarda
  sempre; de 365 a 3650). A limpeza é a mesma de hora em hora da Aula 10.5, e
  `patchd-server retention` mostra antes quantos eventos sairiam. Quando apaga, a própria
  limpeza entra na trilha (`auditoria.retencao`, usuário `patchd-server`, origem `sistema`),
  na mesma transação: não existe trilha apagada sem o registro de que foi apagada. O prazo é
  decisão da instituição: confira com a norma interna de guarda de registros antes de mudar.
- **Linha de comando**: os subcomandos que mudam alguma coisa (job create/cancel/keygen,
  campaign create/pause/resume/cancel, building window, machine retire/restore, token
  create/revoke, user create/password/delete, package fetch/install/approve/revoke, release
  publish/withdraw, retention -apply, repo-cache prune) viram `cli.COMANDO.SUBCOMANDO`, com
  origem "linha de comando", as opções (valores de opções com senha, token ou chave no nome
  saem como `***`) e o resultado. Consultas e erros de uso não entram.
- **Quem rodou**: `PATCHD_OPERATOR`, se definido (no container todos são o mesmo usuário do
  sistema; ponha no `.env` o nome que você usa no painel); senão, o usuário do sistema.
- Painel: Configuração › Histórico de alterações, grupos "Linha de comando" e "Retenção da auditoria";
  terminal: `patchd-server audit -action cli.`.

## Auditoria à prova de adulteração (migração 0097)

Cada evento da trilha leva o hash do anterior (`prev_hash`) e o próprio (`hash`, SHA-256 dos
campos, cada um com o tamanho na frente). Quem calcula é o próprio PostgreSQL, num gatilho, em
toda gravação: as do painel, a mesclagem de máquinas e a limpeza da retenção. O gatilho trava
e só então tira o id, então a ordem dos ids é a ordem da corrente, mesmo com gravações ao
mesmo tempo.

- **Conferir:** Configuração › Histórico de alterações › **Conferir a integridade** (admin; a conferência
  também entra na trilha, `auditoria.conferir`), ou `patchd-server audit -verify` (sai com 0
  se íntegra, 1 se quebrada).
- **O que aparece:** um evento do meio apagado ("o hash do anterior não bate"), um evento
  alterado ("o conteúdo não bate com o hash"; o UPDATE já é recusado por gatilho, então isso
  exige desligar a proteção como dono da tabela) e um evento gravado com o gatilho desligado
  ("evento sem hash depois do encadeamento").
- **O que não aparece sozinho:** apagar os eventos **mais novos** não quebra a corrente. Para
  isso, a **âncora**: uma vez por dia (e um minuto depois de subir), o servidor escreve no log
  `auditoria: âncora` com o último id e o último hash. O log fica fora do banco (journald, ou o
  coletor de logs): se a conferência mostrar um último id menor que o de uma âncora, eventos
  foram apagados do fim.
- **Retenção:** apagar os mais antigos (a limpeza do prazo) não quebra nada: a corrente começa
  no primeiro que restou. Os eventos de antes da migração 0097 ficam como "anteriores ao
  encadeamento", sem hash.
- **Limite honesto:** quem tem o dono do banco pode refazer a corrente inteira depois de mexer.
  A proteção é contra apagar e alterar sem deixar rastro com acesso parcial, e a âncora no log
  é a testemunha de fora. Guarde o log do servidor com a mesma política da trilha.
- **Trilha quebrada:** guarde a tela da conferência e o log do servidor (as âncoras), compare
  com a cópia do banco mais recente (`./deploy/restaurar.sh --testar` numa cópia anterior e
  `audit -verify` nela) para achar quando aconteceu, e trate como incidente de segurança.

## Arremates da Aula 18.2

- **Usuários conectados no macOS**: o agente lê o `who` (o leitor oficial do utmpx do
  macOS), marca como ativo no console só o dono do `/dev/console` (com a troca rápida de
  usuários, os outros aparecem desconectados; na tela de login, que é do root, todos os
  consoles contam como ativos) e pega o nome completo pelo `id -F`. Exige o agente v0.17.4
  no Mac. Para conferir: `sudo patchd-agent -state` mostra a lista em `users`.
- **Firefox ESR**: o instalador tem de ser assinado pela Mozilla Corporation, como o do
  Firefox (medido no lab da 18.2 com `Get-AuthenticodeSignature`). Um instalador com outro
  assinante é recusado pelo agente.
- **`PATCHD_PANEL_TITLE`**: um par de aspas em volta do valor sai (o Compose passa o valor do
  `.env` como está escrito, aspas incluídas); de 1 a 40 letras (não bytes: acentos contam
  como uma). Fora disso, o log avisa e o painel fica com "patchd".

## Autoatendimento com aprovação da TI (Aula 18.3)

- Em Configuração › Autoatendimento, a caixa **Aprovação da TI** faz cada pedido daquele
  programa esperar alguém aprovar. O pedido guarda a conta e os grupos do token no momento
  em que foi feito, o programa, a ação e a versão que a loja oferecia.
- A fila fica em Atendimento › Pedidos de software, "Aguardando a TI" (os dois perfis veem; só o
  admin decide). **Aprovar** refaz a loja com a conta e os grupos guardados: se o programa
  saiu da loja desse usuário, ou mudou na máquina (já instalado, já em dia), a aprovação não
  passa e o pedido continua na fila para ser recusado com o motivo. Passando, o job sai como
  se o usuário tivesse pedido agora, com ele como autor (o usuário acompanha em Meus
  pedidos), e a decisão vai para a auditoria (`autoatendimento.aprovar`). **Recusar** leva
  um motivo opcional (até 200 letras), que o usuário vê em Meus pedidos
  (`autoatendimento.reprovar`).
- Sem decisão em 7 dias, o pedido expira. Um segundo pedido do mesmo programa, com o
  primeiro esperando, não cria outro.
- O job aprovado chega à máquina no próximo check-in (até 1 hora); o app da 18.4 antecipa.
- Na auditoria, o pedido guardado é `autoatendimento.solicitacao`.

### A aprovação da TI no app (Aula 18.4)

- Na Central de software, o programa com aprovação mostra "com aprovação da TI" e o botão
  **Pedir à TI**; com um pedido esperando, o selo "Com a TI (pedido nº N)" no lugar do botão.
  Em Meus pedidos, o pedido à TI aparece como "Com a TI", "Recusado pela TI" (com o motivo)
  ou "Expirou sem resposta da TI"; aprovado, ele vira o job e segue como os outros.
- Com pedido esperando, o app confere a cada 5 minutos e avisa no ícone quando a TI decide
  ("Resposta da TI").
- Quando a loja mostra um job do usuário ainda não entregue (a TI acabou de aprovar), o
  agente faz o check-in na hora: a instalação começa minutos depois da aprovação, sem
  esperar a próxima hora. Exige o agente v0.17.5.

## Sugestões de programa no autoatendimento

- Na Central de software, no fim da Loja, **Não achou o programa de que precisa?**: o usuário
  escreve o nome do programa (2 a 100 letras) e, se quiser, para que precisa (até 500). Se a
  busca da Loja não achou nada, o nome já vem preenchido. A sugestão **não instala nada**: só
  avisa a TI. Pelo terminal da máquina: `patchd-agent selfservice suggest -name NOME [-detail TEXTO]`.
- Quem sugere vem do token do Windows de quem abriu a Central, como no pedido. A sugestão é
  da conta: o usuário vê as dele de qualquer computador, em Meus pedidos › **Minhas sugestões**,
  com a situação (enviada, em avaliação, aceita, recusada) e a resposta da TI. A conta sem
  domínio (Mac e Linux: `ana`) vale só naquele computador: a `ana` de outro Mac é outra pessoa,
  não vê as sugestões desta nem divide o limite com ela.
- Limites: a mesma sugestão (o mesmo nome) de quem ainda espera resposta não grava de novo;
  cada conta tem no máximo 5 sugestões sem resposta final, e cada máquina 20 (de todas as
  contas: a conta é a que o agente declara, e o teto segura uma credencial de máquina roubada
  inventando contas); o canal local do agente aceita até 5 envios em 10 minutos por conta (o
  mesmo limite dos pedidos).
- A TI vê em Atendimento › Pedidos de software, cartão **Sugestões de programa** (os dois perfis
  veem; só o admin responde). O cartão "Sugestões novas" conta as que ninguém respondeu, e
  elas entram no número do menu "Pedidos de software". Respostas: **Vamos avaliar** (a
  sugestão continua aberta), **Incluído** ou **Recusado** (finais; a recusa exige o motivo).
  A nota (até 400 letras) é o que o usuário lê. A resposta final não muda depois.
- Quando a TI responde, o ícone da Central avisa ("Resposta da TI") na próxima conferência
  (com sugestão aberta, a cada 5 minutos).
- Aviso por e-mail das sugestões novas: o tipo `sugestoes`, fora do padrão (marque em
  Configuração › Parâmetros › Notificações › Avisos).
- Pelo terminal do servidor: `patchd-server selfservice suggestions [-all]` lista (com o
  "para que precisa" das abertas) e `patchd-server selfservice answer -id N -state
  avaliando|adicionado|recusado [-note "..."]` responde, com as mesmas regras do painel
  (a resposta entra na trilha com a origem "linha de comando").
- Incluir de fato o programa na loja continua sendo o caminho de sempre (Terceiros: incluir,
  baixar e aprovar o instalador; Configuração › Autoatendimento: a oferta). Responder
  "Incluído" é só o aviso ao usuário.
- Auditoria: `autoatendimento.sugestao` (o envio, com o usuário como autor) e
  `autoatendimento.sugestao_resposta` (a resposta, com quem respondeu). Banco: tabela
  `selfservice_suggestions` (migração 0098); se o registro da máquina for apagado, a
  sugestão continua, sem a máquina.
- Exige o servidor e o agente desta versão. Com o servidor anterior, a Central mostra "o
  servidor ainda não recebe sugestões de programa"; com o agente anterior, o formulário
  não aparece (a Central vem com o agente).

## Notificações por e-mail (Aula 18.5)

- Configuração no `.env` (os valores do ambiente real ficam só lá):
  `PATCHD_SMTP_ADDR` (host:porta; vazio desliga), `PATCHD_SMTP_FROM`, `PATCHD_NOTIFY_TO`
  (vírgula entre os endereços), `PATCHD_SMTP_TLS` (`starttls`, o padrão; `tls` para a porta
  465; `none` só para um relay interno que não oferece TLS), `PATCHD_SMTP_USER` e a senha por
  `PATCHD_SMTP_PASSWORD_FILE` (no compose, `deploy/secrets/smtp_password`), e
  `PATCHD_SMTP_CA_FILE` quando o SMTP usa a CA interna.
- Com `starttls`, o servidor que não oferece STARTTLS é recusado: a mensagem não sai em
  texto claro por engano. Usuário e senha com `none` é erro de configuração.
- Configuração errada (endereço sem porta, destinatário inválido, usuário sem senha, CA
  ilegível) não deixa o servidor subir; o log da partida resume a configuração, sem a senha.
- Teste: Configuração › Sistema › **Mandar e-mail de teste** (só admin; um a cada 30 s;
  entra na auditoria como `notificacao.teste`, com o resultado) ou, no terminal,
  `patchd-server notify status` e `patchd-server notify test` (`cli.notify.test`).
- "Aceita pelo SMTP" quer dizer que o servidor de e-mail recebeu; se não chegar à caixa, o
  problema está depois dele (filtro, regra de encaminhamento, lista).
- As mensagens levam `Auto-Submitted: auto-generated`: respostas automáticas (férias) não
  voltam para o remetente.

### Avisos automáticos (Aula 18.6)

Com as notificações ligadas e o PostgreSQL, o servidor confere a cada 5 minutos e manda:

| Aviso (`PATCHD_NOTIFY_EVENTS`) | Quando | Um e-mail por |
|---|---|---|
| `pedidos` | pedido do autoatendimento novo esperando a TI | passada (lista os novos e o total da fila) |
| `aprovacoes` (fora do padrão no e-mail; ligado no Telegram) | alguém aprovou, revogou ou recusou uma atualização, um programa ou um pedido da Central, ou ligou, parou ou retomou uma entrega automática, nas últimas 24 h | passada (por pessoa: por onde, a hora, a nota e o que foi decidido) |
| `sugestoes` (fora do padrão: marque em Configuração › Parâmetros › Notificações › Avisos, ou ponha no `PATCHD_NOTIFY_EVENTS`) | sugestão de programa nova na Central de software (ninguém da TI respondeu) | passada (lista as novas com o nome do programa e a conta; o texto do usuário fica no painel) |
| `campanhas` | o servidor pausou a campanha (job sem sucesso, sem janela, instalador fora) nos últimos 7 dias, com quem a criou; a pausa feita pelo admin não avisa. Também a campanha que repete e não executou na data, com o motivo ([campanhas-que-repetem.md](campanhas-que-repetem.md)). Também a entrega automática que parou sozinha, com quem aprovou ([entrega-automatica.md](entrega-automatica.md)) | campanha pausada, execução que não saiu ou entrega parada |
| `fontes` | a máquina passou a falhar na busca da fonte principal (`wua-default`, apt, dnf, softwareupdate); o catálogo offline não avisa | passada (lista as novas) |
| `registros` (fora do padrão no e-mail; ligado no Telegram) | computadores tentam se registrar com um token que venceu, acabou, foi revogado ou não é deste servidor; o token de um instalador em uso está para vencer ([registros-recusados.md](registros-recusados.md)); ou a Central sumiu de três ou mais computadores, em geral pelo antivírus ([antivirus.md](antivirus.md#o-patchd-avisa)); ou o agente parou e não consegue voltar, para a toda hora, sumiu de vários computadores ou não ficou de pé na versão nova ([recuperacao.md](recuperacao.md#onde-ver)) | token, no máximo um por dia, com quem apareceu desde o último; e a Central e a recuperação, também uma vez por dia |
| `provisionamento` (fora do padrão no e-mail; ligado no Telegram) | um computador espera autorização para formatar, voltou formatado ou foi entregue ([provisionamento.md](provisionamento.md)). No canal, é uma mensagem por computador, que se atualiza | passada (lista os novos) |
| `sistemas` (fora do padrão no e-mail; ligado no Telegram) | um sistema da página Sistemas saiu do ar, voltou, ou tem o certificado HTTPS perto de vencer (30, 7 e 1 dia); com todos fora ao mesmo tempo, o servidor desconfia da própria rede e não avisa ninguém ([sistemas.md](sistemas.md)) | passada |
| `seguranca` (fora do padrão: marque em Configuração › Parâmetros › Notificações › Avisos, ou ponha no `PATCHD_NOTIFY_EVENTS`) | ação sensível na auditoria, nas últimas 48 h: muitas senhas erradas no painel vindas do mesmo endereço, Tela remota pedida, senha da BIOS revelada ou padrão definida, terminal aberto, usuário local criado, removido ou com senha trocada, token de registro criado, parâmetro alterado ou restaurado, credencial da descoberta guardada, token do Vision One apagado, Telegram vinculado a uma conta, autenticador do Telegram cadastrado ou Telegram travado por código errado, chaves geradas e versão do agente publicada pelo terminal, e a conferência da trilha que achou **quebra** | passada (lista as novas, com quem, de onde, o alvo e o detalhe) |

- Cada aviso tem uma chave guardada em `notifications_sent` (90 dias). A mesma situação não
  avisa de novo: a fonte que continua falhando fica quieta; se voltar a responder e falhar
  outra vez, é aviso novo. A campanha retomada e pausada de novo também.
- SMTP fora do ar: nada é marcado, o log avisa uma vez ("a passada falhou") e os avisos saem
  na primeira passada depois que o SMTP voltar.
- Dois servidores no mesmo banco: a trava consultiva deixa um só fazer a passada.
- `patchd-server notify pending` mostra os e-mails que a próxima passada mandaria, sem mandar
  nem marcar. Para parar um tipo: tire-o de `PATCHD_NOTIFY_EVENTS` e suba o servidor de novo.
- Os mesmos avisos podem ir também para um canal do Telegram, com o robô de aprovação na
  conversa privada: veja [telegram.md](telegram.md).

## A fila da TI pelo terminal (Aula 18.7)

O mesmo que Atendimento › Pedidos de software faz, sem o painel (no compose:
`./deploy/compose.sh exec server /patchd-server selfservice ...`):

```
patchd-server selfservice requests            # os que aguardam a TI
patchd-server selfservice requests -all       # também os decididos (os 50 mais novos)
patchd-server selfservice approve -id 12
patchd-server selfservice refuse -id 13 -note "fora do escopo do setor"
```

- A aprovação refaz a loja com a conta e os grupos guardados, como no painel; não passando,
  o motivo sai no terminal e o pedido continua na fila.
- A decisão entra na trilha com a mesma ação do painel (`autoatendimento.aprovar` ou
  `.reprovar`), a origem "linha de comando" e quem rodou (`PATCHD_OPERATOR` ou o usuário do
  sistema). O e-mail da 18.6 lembra o comando.
- O `selfservice catalog` mostra o pedido que espera como "pedido à TI nº N" (antes saía
  "job 0").

## Ofertas em lote e a Central renovada (Aula 18.8)

- Configuração › Autoatendimento é um formulário só: mude as caixas e os grupos de quantas
  linhas quiser e clique em **Salvar alterações**. Só as linhas que mudaram são gravadas e
  vão para a auditoria (`autoatendimento.oferta` ou `.remover`, com "em lote"), mais um
  resumo `autoatendimento.oferta_lote`.
- **Em lote**: marque os programas na primeira coluna (ou escolha "todos os programas") e
  escolha o que aplicar: atualizar, instalar, aprovação da TI e grupos, cada um com "manter".
  O lote vale por cima do que está na tela.
- Tudo ou nada: um grupo inválido em qualquer linha e nada é gravado; a página volta com o
  que foi digitado e a linha marcada.
- A Central de software confere a cada minuto se a cópia `patchd-app.exe` foi trocada por
  uma atualização do agente e, se foi, reabre sozinha com a nova (o ícone some e volta; a
  página aberta no navegador para de responder: abra de novo pelo ícone). Se a cópia sumir
  (agente removido, `-user-app=false`), a Central fecha. Vale a partir da release do agente
  com a Aula 18.8; a Central aberta antes dela ainda precisa de um último logon.

### Categorias e busca na loja

Na aba **Loja** da Central, o usuário vê **Todos** e cada categoria que tem programa para ele
(Navegadores, Escritório e PDF, Comunicação, Imagem, áudio e vídeo, Desenvolvimento,
Utilitários, Sistemas da instituição, Outros), com a contagem, e a busca pelo nome (sem
diferença de maiúsculas nem de acentos). Tudo sem JavaScript: cada categoria é um link, a busca
é um formulário.

- **A categoria de cada programa** está na coluna **Categoria na loja** de Configuração ›
  Autoatendimento. "Automática" é a padrão do programa: a do catálogo do patchd (o Chrome em
  Navegadores, o LibreOffice em Escritório, o 7-Zip em Utilitários...) e, para os incluídos pelo
  painel, a que o nome sugere (zoom → Comunicação, vlc → Imagem, áudio e vídeo, irpf → Sistemas
  da instituição); sem pista, Outros. Escolha outra na linha, ou para vários de uma vez no **Em
  lote** ("automática" volta à padrão). A auditoria leva a categoria escolhida.
- A categoria só organiza a loja: não muda quem vê o programa (os grupos) nem a versão.
- Precisa do servidor e do agente desta versão. Com o servidor anterior, a Central mostra a
  lista sem as categorias (com a busca); com o agente anterior, a lista de sempre.

## Layout do tribunal e logotipo (Aula 19.1)

- O painel segue o padrão das aplicações do tribunal: barra lateral azul-marinho com o
  logotipo e os grupos NAVEGAÇÃO, ATENDIMENTO e GERENCIAR; Configuração fica no rodapé, só para
  admin. A barra superior traz o botão de recolher, a trilha (grupo › página), a busca rápida, a
  Ajuda da tela e o menu da conta (nome, perfil e origem; sem foto), com as versões do servidor e
  do agente publicado e o Sair. O que tem em cada grupo: [interface-painel.md](interface-painel.md).
- Contadores no menu: pedidos do autoatendimento esperando a TI (Pedidos de software), campanhas
  pausadas (Campanhas) e máquinas com a fonte de busca falhando, sem o catálogo offline
  (Atualizações). A conta é refeita a cada 20 s, e na hora depois de decidir um pedido ou
  mexer numa campanha.
- Sem JavaScript: o recolher é um checkbox. Na tela larga, recolhe para só os ícones; em tela
  estreita (até 960 px), a barra vira gaveta, que fecha tocando fora. O estado não é guardado
  entre páginas.
- Logotipo: Configuração › Sistema › Aparência. PNG ou JPEG, até 256 KB e 1024×1024 pixels,
  conferido pelo conteúdo (assinatura e decodificação completa), nunca pelo nome; fica no
  banco (`panel_assets`, migração 37) e vale para todos os servidores no mesmo banco (os
  outros veem a troca em até 1 minuto). Aparece no menu e na tela de login, servido em
  `/painel/logo` com `nosniff`, CSP `sandbox` e cache pela versão do arquivo. Trocar e remover
  vão para a auditoria (`aparencia.logo`, `aparencia.logo_remover`). Sem logotipo, o ícone
  padrão. O patchd não traz o logotipo de nenhuma instituição: quem instala envia o seu.

### Busca rápida, trilha e uso pelo teclado

- **Busca rápida**: a caixa da barra superior existe em todas as telas (na tela estreita ela
  fica dentro da gaveta do menu). Aceita o nome da máquina, o IP, o usuário conectado, o
  número de série, o tombo ou o começo do ID. Um resultado só abre a máquina direto; vários
  ou nenhum caem em Inventário já com o filtro, para refinar. O nome inteiro vence o pedaço:
  buscar o nome exato de uma máquina abre essa máquina mesmo havendo outras que o contêm. O
  atalho é a tecla de acesso `K` (Alt+K no Chrome e no Edge, Alt+Shift+K no Firefox). A busca
  é `GET /painel/buscar`, só leitura, com sessão.
- **Parque**: a lista ganhou um filtro próprio (nome, começo do ID ou sistema), que soma com
  o estado escolhido nos indicadores; o CSV sai com o mesmo filtro.
- **Trilha**: a barra superior mostra o grupo do menu e a página. Nas telas de dentro (uma
  máquina, uma campanha, uma conferência) aparece o link de volta para a lista de origem.
- **Horários**: todas as telas mostram a hora no fuso do painel (`PATCHD_TIMEZONE`, em
  Configuração › Parâmetros). Sem fuso configurado, a hora sai em UTC e a tela diz "UTC". A
  auditoria, os e-mails e o detalhe gravado nos jobs continuam em UTC: são registros.
- **Tabelas**: o título de uma coluna de números fica à direita, em cima dos números (era à
  esquerda, longe do valor); os títulos de mais de uma linha se alinham pela base; o nome da
  máquina e o sistema não quebram de linha; numa linha com botão, o texto das outras colunas
  fica na altura do botão.
- **Indicadores**: um número zero sai em cinza. A cor (vermelho, laranja, verde) aparece só
  onde há o que ver.
- **Teclado e leitor de tela**: o primeiro Tab de cada página oferece "Pular para o
  conteúdo"; todo link e botão mostra o contorno do foco.
- **Celular**: os indicadores ficam em duas colunas, os dados da máquina em uma, e nenhuma
  tela rola para o lado (as tabelas largas rolam dentro do próprio cartão).

### A Central de software no mesmo layout (Aula 19.1b)

- A Central abre em **Minha Proteção** quando o Shield está habilitado. Use os atalhos para
  conferir a pontuação, as conquistas e o ranking. O primeiro ranking já vem aberto.
  Sem o Shield, a Central normalmente abre em **Atualizações**.
- Em **Software**, use **Atualizações** para conferir os programas e o sistema separadamente.
  Entre na **Loja** para buscar pelo nome, escolher uma categoria ou sugerir um programa.
  O cartão leva à confirmação da instalação ou do pedido à TI. **Cancelar** volta à mesma
  busca. Acompanhe a instalação e as respostas sobre sugestões em **Meus pedidos**.
- Em **Computador**, consulte a saúde da máquina, libere espaço, configure impressoras
  ou escolha a hora do reinício. Em **Suporte**, procure um problema por assunto ou
  mensagem de erro, consulte os guias, peça ajuda e confira a disponibilidade dos sistemas.
  As opções variam conforme o sistema operacional e os serviços habilitados pela TI.
- O botão de menu recolhe a lateral no computador e abre o menu em janelas estreitas.
  A conta e a versão do agente ficam no rodapé da lateral. **Consultar de novo** atualiza
  a página e mantém os filtros da Loja. Quando habilitado no servidor, o tema escuro
  acompanha a preferência do sistema.
- A interface faz parte da distribuição do agente. Para disponibilizar as mudanças,
  publique uma versão do agente com a Central atualizada e confira primeiro em um grupo piloto.
- O logotipo é o mesmo do painel: a loja (`/api/v1/agent/selfservice/catalog`) leva o nome
  do painel e o SHA-256 do logotipo; o agente baixa o arquivo por
  `/api/v1/agent/selfservice/logo` (credencial da máquina) só quando o SHA-256 muda, confere
  o SHA-256 e a imagem e entrega à Central pelo canal local (operação `logo`). Falhou, fica
  o anterior (ou o ícone padrão) e o mesmo arquivo só é tentado de novo depois de 10 minutos.
- Exige a release do agente com a 19.1b; com servidor até a 19.1, a Central fica com o
  ícone padrão.
- **Atualizar tudo** (com 2 ou mais atualizações para pedir): as que passam pela TI viram
  pedidos à TI na hora; as outras entram numa fila da própria Central, que pede uma de cada
  vez (o servidor só aceita uma instalação por máquina) e mostra "Instalando" e "Na fila".
  Cada pedido é do usuário, pelo canal local, com a loja refeita pelo servidor. "Cancelar o
  restante" tira da fila o que ainda não foi pedido. A fila vive enquanto a Central estiver
  aberta; fechar a Central ou sair da sessão para a fila (o que já foi pedido continua).

## Parâmetros pela tela (Aula 19.2)

- Configuração › Parâmetros (só admin) muda, sem reiniciar o servidor: nome do painel e fuso
  horário (na hora), os três prazos da retenção (na próxima passada, em até 1 hora: quem
  encurtou por engano tem tempo de voltar atrás), o intervalo da sincronização do catálogo
  (recalculado na hora; "desligada" para o agendamento sem parar o servidor) e a URL do cache
  de repositórios (no próximo check-in; travada sem `PATCHD_REPO_CACHE_DIR`).
- A tela vence: o valor gravado (tabela `settings`, migração 38) vale no lugar do .env. O
  .env é o valor inicial e o que volta no **restaurar o padrão**. Cada valor é conferido com
  a mesma regra da partida; um cartão grava tudo ou nada.
- Auditoria: `parametro.alterar` (antes → depois) e `parametro.restaurar`; com as notificações
  ligadas, um e-mail "Parâmetros alterados" para a lista.
- Vários servidores no mesmo banco: cada um relê a tabela a cada 30 segundos. Uma linha
  inválida (mexida à mão, de outra versão) é ignorada com aviso no log, e o .env vale.
- Terminal: `patchd-server settings list` (o que vale, de onde vem e o do .env) e
  `patchd-server settings reset PARAMETRO|-all` (a saída de emergência, na auditoria como
  `cli.settings.reset`). `patchd-server retention` usa os prazos da tela.
- Ficam sempre no ambiente: banco, portas, TLS, chaves e segredos, pastas, a URL pública e os
  endereços do AD e do RHBK. Grupos de acesso: Aula 19.4.

### Canal em tempo real e perguntas ao parque

**Canal em tempo real.** Cada agente novo mantém uma espera aberta com o servidor
(`POST /api/v1/agent/canal`), de dentro para fora, **na mesma porta do check-in**: nenhuma porta
nova, nenhuma conexão de entrada nas estações, passa pelos mesmos proxies e firewalls. O servidor
segura a espera até 45 s; quando surge um job para a máquina, responde "venha" e o agente faz o
check-in na hora. Sem novidade, a espera volta e o agente abre outra.

- **O aviso vem do banco:** um gatilho na tabela de jobs (migração 0062) dá `NOTIFY patchd_canal`
  em todo job criado, venha de onde vier (painel, campanha, autoatendimento, linha de comando). Cada
  servidor escuta (`LISTEN`) e acorda os agentes conectados a ele. A cada 30 s, o servidor procura
  também os jobs agendados (janela, horário fixo) cujo início acabou de chegar.
- **Ligado por padrão:** Configuração › Parâmetros › Agentes › **Canal em tempo real**. Desligado,
  os agentes param de esperar no check-in seguinte e tudo volta a sair só pelo check-in.
- **Ao ligar o computador**, o agente abre a espera já na partida (ele guarda, do último check-in, que o
  servidor tem o canal). Se havia um job esperando, ou alguém pediu no robô para ser avisado quando ela
  ligasse, o servidor chama na hora; sem nada esperando, o primeiro check-in continua sorteado em até 5
  minutos, para mil máquinas ligando juntas não virarem uma rajada. Num agente **recém-instalado**, ele sai
  em até 30 segundos: quem instala vê o computador no painel, com o inventário, em um ou dois minutos.
- **Na máquina**, o Resumo mostra "Tempo real: conectado" ou "não conectado agora".
- **Limites:** a espera tem a classe própria no limite de requisições por máquina (20 de uma
  vez, depois 1 a cada 10 s). 2.000 esperas abertas não ocupam conexão do PostgreSQL. Se a escuta
  do banco cair, o servidor tenta de novo (5 s até 2 min) e os agentes seguem pelo check-in.
- **Agentes antigos:** não abrem a espera; continuam pelo check-in, como antes.
- **Notebooks fora da rede:** pelo relé na nuvem e a porta só de agentes
  (`PATCHD_AGENT_LISTEN_ADDR`), em [rele.md](rele.md). O Resumo da máquina mostra se o último
  check-in veio de dentro da rede ou pelo relé.

**Perguntas ao parque** (Ferramentas avançadas › Perguntas ao parque, só admin). Uma pergunta de um catálogo
fechado, **só de leitura**, a todas as máquinas, às de um prédio ou a uma só (aba Segurança da
máquina › Investigar):

| Pergunta | Sobre o quê | Resposta |
|---|---|---|
| Arquivo | `C:\...`, `/...`, `%ProgramFiles%\...`, `%SystemRoot%\...` | a versão (Windows) ou "existe", com tamanho, data e SHA-256 (até 100 MB); "não existe" |
| Processo | `firefox.exe` (Linux: `sshd`; Mac: `firefox`, o nome exato do comando no `ps`, sem o caminho; um programa que se apresenta com outro nome aparece com ele) | "rodando" (quantos; no Windows, em que sessões) ou "não está rodando" |
| Serviço | `Spooler` (Linux: a unidade do systemd; Mac: o rótulo do launchd, como `com.openssh.sshd`) | rodando, parado..., com o tipo de início (no Mac, habilitado ou desativado; o desativado não carrega e sai como "não carregado", inclusive o de um programa já desinstalado depois de desativado); "não existe" |
| Registro (Windows) | `HKLM\...` e o nome do valor | o valor; "chave não existe", "valor não existe" |
| Programa | um pedaço do nome | as versões instaladas, ou "não instalado" |
| **Pastas compartilhadas** (Windows, Linux, Mac) | vazio (todas), ou um pedaço do nome ou do caminho | a lista: compartilhamento, caminho, visível ou oculto ($), permissões; sem as administrativas |
| **O que inicia sozinho** (Windows, Linux, Mac) | vazio (tudo), ou um pedaço do nome ou do caminho | a lista: o item, onde está, o que roda e o que chama a atenção ([investigar.md](investigar.md)) |
| **Extensões dos navegadores** (cada usuário) | vazio (todas), ou um pedaço do nome ou o ID | a lista: extensão, ID, versão, usuário, navegador, perfil e observações |
| **Arquivo na pasta do usuário** (cada usuário) | `~/Downloads/x.exe`, `%USERPROFILE%\...`, `%APPDATA%\...`, `%LOCALAPPDATA%\...` | a lista: em quais usuários existe, com versão, tamanho, data e SHA-256 |

- Cada máquina recebe um job `pergunta` assinado, que vale 1 h. As conectadas ao canal respondem
  em segundos; as outras, no próximo check-in. A página agrupa as respostas ("2.1.3: 412
  máquinas", "não existe: 1.500"), se atualiza sozinha enquanto chegam respostas, e baixa o CSV.
- **Segurança:** nada é executado além da leitura; o argumento é conferido no servidor e no
  agente. Sem caminho de rede (UNC), curingas, `..`, nem `HKLM\SAM` e `HKLM\SECURITY`. O valor de
  registro cujo nome parece de senha (`password`, `senha`, `secret`, `token`...) volta como
  "existe (conteúdo oculto)". Só o perfil admin pergunta e vê as respostas; cada pergunta vai para
  a auditoria (`pergunta.criar`).
- Agente antigo responde "agente sem as perguntas (atualize o agente)".

**Pastas compartilhadas** (desde 02/12/2026, agente do Windows com a capacidade
`perguntas-compartilhamentos-v1`; os outros ficam de fora da pergunta e aparecem na contagem
"de fora"). O agente lê os compartilhamentos que alguém criou, em
`HKLM\SYSTEM\CurrentControlSet\Services\LanmanServer\Shares`, e as permissões de cada um
(`Shares\Security`). Não abre os compartilhamentos nem sai da máquina.

- **Fora da lista:** os administrativos que o Windows cria sozinho (`C$`, `D$`, `ADMIN$`,
  `IPC$`), o `print$` e as impressoras compartilhadas (contadas no detalhe da máquina).
  Compartilhamentos ocultos criados por alguém (`Projetos$`) entram, marcados "oculto ($)".
- **Resposta da máquina:** "nenhuma pasta compartilhada", "com pastas compartilhadas" ou **"com
  pasta aberta a todos com alteração"**: alguma pasta deixa Todos, Usuários autenticados,
  Usuários, Usuários do domínio, Convidados, Anônimo ou Rede alterar (ou ter controle total).
  Com o serviço Servidor (`LanmanServer`) parado, o detalhe avisa que nada fica acessível pela
  rede.
- **Permissões:** em palavras ("Todos: alteração; Administradores: total"). As contas
  conhecidas aparecem pelo nome; as outras do domínio, pelo SID (traduzir consultaria o
  controlador, e o agente não sai da máquina). Sem permissão gravada, vale a padrão do Windows
  (normalmente Todos: leitura). Procure por `aberto a todos` na tela da pergunta para listar só
  esses. São as permissões do **compartilhamento**: as da pasta (NTFS) também valem e não entram
  aqui.

**No Linux e no Mac** (desde 16/12/2026, o agente novo dos dois anuncia a mesma capacidade):

- **Linux, Samba:** o `/etc/samba/smb.conf` (com os `include =` de caminho absoluto). Aberto a
  todos: `guest ok = yes` ou `public = yes` (com alteração se `read only = no` ou
  `writable = yes`); oculto: nome com `$` ou `browseable = no`; `available = no` fica fora; as
  impressoras (`printable`, `[printers]`, `[print$]`) ficam fora e contadas; `[homes]` é a pasta
  pessoal de cada usuário; `valid users` aparece no acesso e, com convidado, o compartilhamento
  não conta como aberto a todos (o Samba confere a lista também para o convidado). `read only`
  e `writable` são a mesma opção: vale a do compartilhamento, com qualquer nome, antes da do
  `[global]`. As **usershares** (o "Compartilhar" do gerenciador de arquivos, em
  `/var/lib/samba/usershares`) entram quando `usershare max shares` passa de 0, com o convidado
  só com `usershare allow guests = yes`. Se o `smbd` não está rodando, o detalhe avisa.
- **Linux, NFS:** o `/etc/exports` e o `/etc/exports.d/*.exports`. Aberto a todos: o cliente `*`,
  `0.0.0.0/0` ou `::/0`, ou só `(opções)`, ou a pasta sem cliente; `rw` é alteração; `-opções`
  vale para os clientes seguintes que não têm as suas. Com o `nfsd` parado
  (`/proc/fs/nfsd/threads`), o detalhe avisa.
- **Mac:** o `sharing -l` (Ajustes › Compartilhamento de Arquivos), SMB e AFP ligados; com o
  acesso de convidado, aberto a todos (a escrita depende das permissões da pasta, salvo
  `read only` desligado). Com o Compartilhamento de Arquivos desligado nos Ajustes, o detalhe
  avisa que está configurado mas parado; sem nenhuma pasta, "nenhuma pasta compartilhada".

O nome da linha na resposta diz o protocolo (`SMB visível`, `SMB oculto`, `NFS`, `AFP`). O
compartilhamento SMB do Linux e do Mac é agrupado com o do Windows pelo nome (o mesmo
"Publico" no parque misto conta uma vez). Só a
configuração é lida: as permissões do sistema de arquivos também valem e não entram aqui.

**Perguntas sobre cada usuário da máquina** (desde 15/11/2026, agente com a capacidade
`perguntas-usuario-v1`). O agente roda como SYSTEM (ou root) e lê a pasta de **todos** os
perfis da máquina, com sessão aberta ou não: no Windows, os perfis da `ProfileList` do registro
(contas locais, do domínio e do Entra ID; o nome mostrado é o da pasta, sem consultar o
domínio); no Linux, as pastas de `/home`, as contas de pessoa do `/etc/passwd` e o `root`; no
macOS, as de `/Users`.

- **Extensões dos navegadores.** Chrome, Edge, Brave, Vivaldi, Chromium, Opera e Opera GX (todos
  os perfis de cada um: `Default`, `Profile 1`...) e Firefox (inclusive snap e flatpak no
  Linux). De cada extensão: o nome (traduzido pelo `_locales` quando o manifesto usa
  `__MSG_...__`), o ID, a versão, o usuário, o navegador, o perfil e as observações:
  - **sem compactação (modo de desenvolvedor)**: carregada de uma pasta qualquer, sem passar
    pela loja; aparece com a pasta. É a forma mais comum de extensão maliciosa "instalada à
    mão";
  - **fora da loja**: instalada por arquivo `.crx`; **instalada por outro programa** ou **por
    política**;
  - **sem assinatura da Mozilla** (Firefox); **desativada**;
  - **acesso a todos os sites**: o manifesto pede `<all_urls>` (ou equivalente): lê e altera
    toda página aberta, inclusive as de login.
  As partes do próprio navegador (componentes do Chrome, extensões embutidas do Firefox) e os
  temas ficam de fora.
- **A tela.** A pergunta junta o parque por extensão (pelo ID): em quantas máquinas e usuários,
  as versões e os navegadores. O filtro procura no nome, no ID, no usuário, no navegador e na
  observação (`desenvolvedor`, `fora da loja`, `todos os sites`); "em menos máquinas primeiro"
  traz para cima o que só uma ou duas pessoas têm. O nome abre a lista de quem tem (máquina,
  usuário, navegador, perfil, versão) e os links para conferir a extensão nas lojas. O CSV traz
  uma linha por extensão de cada usuário (e uma linha para a máquina sem nenhuma).
- **Para a equipe de segurança** (ex.: "quem tem uma extensão proibida ou com falha grave?"):
  pergunte **Extensões dos navegadores** com o ID da extensão (o ID é o mesmo em todas as
  máquinas; o nome pode mudar com o idioma) ou deixe vazio e filtre na tela. Para uma lista de
  IDs, pergunte sem filtro e procure cada ID na tela, ou no CSV.
- **Limites e cuidados.** Até 2.000 itens por máquina e 500 perfis de usuário; 90 segundos por
  pergunta. Nada do que está na pasta do usuário é seguido: link simbólico, junção, atalho para
  a rede e arquivo só na nuvem (OneDrive "sob demanda") não são abertos; o item aparece como
  "link ou arquivo só na nuvem (não seguido)". Perfil em pasta de rede (perfil móvel sem cópia
  local) não é lido. O agente não sai da máquina, não abre os bancos dos navegadores (senhas,
  histórico, cookies) e lê só `manifest.json`, `messages.json`, `Preferences`, `Secure
  Preferences` e `extensions.json`.
- **Agente antigo.** A pergunta só vai às máquinas cujo agente anuncia a capacidade; as outras
  ficam "de fora", e a página da pergunta diz quantas. Atualize o agente e pergunte de novo.
- **Privacidade.** A resposta mostra o que cada pessoa instalou no perfil dela. Pergunte com um
  motivo (pedido da segurança, auditoria) e trate o CSV como dado pessoal. A pergunta
  (`pergunta.criar`) e cada exportação (`exportar.csv`) ficam na trilha de auditoria. Os itens
  são apagados pela retenção dos jobs, junto com as respostas.

### Intervalo de check-in pela tela

- Configuração › Parâmetros › **Agentes › Intervalo de check-in** (`PATCHD_CHECKIN_MINUTES`):
  "o de cada agente" (o padrão: vale o `-checkin-interval` de cada máquina, 1 hora se não foi
  dado) ou 5, 10, 15 e 30 minutos, 1, 2 ou 4 horas para o parque todo.
- O servidor manda o valor em cada check-in; o agente adota para a próxima espera (a espera em
  curso termina no intervalo antigo) e o guarda no `state.json`, para valer já depois de
  reiniciar. Voltar para "o de cada agente" devolve cada máquina ao dela no check-in seguinte.
  O sorteio de ±10% continua, para o parque não chegar todo no mesmo segundo.
- Agente anterior a esta versão ignora o campo e continua no próprio intervalo.
- A busca de atualizações continua diária; o check-in antecipado por mudança (usuário, IP,
  programa, desempenho) também. O que encurta é a espera por um job (ligar pela rede,
  reiniciar, atualizar). Mais curto é mais carga: confira Configuração › Saúde depois de mudar.

### Notificações pela tela (Aula 19.3)

- O cartão Notificações muda servidor SMTP (vazio desliga), segurança (STARTTLS, TLS direto
  ou sem TLS), usuário, remetente, destinatários e os avisos (caixas: pedidos, campanhas,
  fontes). Ficam no ambiente: a senha (`PATCHD_SMTP_PASSWORD_FILE`, o segredo `smtp_password`)
  e a CA (`PATCHD_SMTP_CA_FILE`).
- O conjunto é conferido antes de gravar, como na partida: com usuário, o arquivo da senha
  tem de ter a senha; sem TLS, nada de usuário; ao menos um destinatário. Mudança só em
  outro cartão não confere o SMTP.
- Vale na hora: o servidor remonta o envio quando a configuração muda (também a senha
  trocada no arquivo), sem reiniciar. O laço dos avisos roda sempre e pula a passada enquanto
  estiverem desligadas. "Mandar e-mail de teste" também fica no cartão (usa o que está
  gravado). `patchd-server notify status|test|pending` usam o mesmo que o servidor.

### Grupos de acesso pela tela (Aula 19.4)

- Cartão Acesso: grupos admin do AD além do garantido, grupos de atendimento (N1) e de leitura
  do AD, e o mesmo com os papéis do RHBK ([perfis.md](perfis.md): o que cada perfil faz) (sAMAccountName ou o valor do claim,
  separados por vírgula). Travados com o AD ou o RHBK desligados.
- O garantido fica no .env e é sempre admin: `PATCHD_LDAP_ADMIN_GROUP` e
  `PATCHD_OIDC_ADMIN_ROLE`. A tela não tira; assim sempre existe um caminho de admin (e a
  conta local de contingência, para o AD fora do ar).
- Conferências: um grupo não pode estar em duas listas; o AD não pode ficar sem grupo
  nenhum; no máximo 20 por lista. Um grupo da tela que o AD não acha fica de fora (o login
  segue, com aviso no teste de Acesso); o do .env que não existe torna o AD indisponível,
  como antes.
- Vale no próximo login. Tirar um grupo (ou papel), inclusive pelo "restaurar o padrão",
  encerra as sessões abertas por aquela origem, menos a de quem mudou: quem saiu da lista
  não fica com o perfil até a sessão vencer. Na auditoria: `parametro.sessoes`.
- O teste do AD (Configuração › Acesso) mostra por qual grupo o usuário entrou e os grupos
  da tela que o AD não achou; `patchd-server ad check` mostra só as quantidades.

## Troca das chaves de jobs e de release (Aula 20.7)

O agente aceita duas chaves de cada tipo: a atual e a **seguinte**, as duas embutidas no build
(`PATCHD_JOB_PUBKEY` e `PATCHD_JOB_PUBKEY_NEXT`; `PATCHD_UPDATE_PUBKEY` e
`PATCHD_UPDATE_PUBKEY_NEXT`). A troca vira três passos, sem máquina parada e sem reinstalar:
embutir a seguinte, esperar o parque, passar a assinar com ela. O agente informa no estado as
impressões das chaves que aceita, e Configuração › Sistema › **Chaves no parque** conta quantas
máquinas (com estado nos últimos 30 dias) aceitam cada uma; agentes anteriores à 20.7 aparecem
à parte.

Regras do `scripts/build.sh`: as quatro chaves têm de ser diferentes entre si; as seguintes
são opcionais. O `patchd-release sign` recusa assinar executáveis que não tragam a chave de
quem assina (como atual ou como seguinte): o parque instalaria a versão, mas recusaria a
próxima, e a troca pararia no meio. O `keygen`, o `pubkey` e o `sign` mostram a impressão da
chave.

**Chave seguinte de release, sempre pronta (F5).** Gere já a próxima, guarde a privada só
offline (dois pendrives cifrados, em lugares diferentes) e embuta a pública como
`PATCHD_UPDATE_PUBKEY_NEXT`. Se a atual se perder ou vazar, a próxima versão sai assinada pela
seguinte, que o parque já aceita.

Roteiro da chave de **release**:

1. `patchd-release keygen -key <pendrive>/release-N.key` gera a seguinte; a pública vai para
   `PATCHD_UPDATE_PUBKEY_NEXT` (junto das outras, fora do repositório).
2. Build e publicação de uma versão **assinada pela atual**, com a seguinte embutida.
3. Esperar "release <seguinte>: N de N" em Chaves no parque.
4. A seguinte vira a atual: `PATCHD_UPDATE_PUBKEY` = a dela; `PATCHD_UPDATE_PUBKEY_NEXT` = uma
   nova (passo 1 de novo). Build e publicação **assinada pela nova atual**.
5. A chave antiga sai do uso: os agentes que atualizaram no passo 4 já não a aceitam. Destrua
   as cópias só depois de "release <antiga>" sumir de Chaves no parque.

**Nos Macs**, a chave de release também dá ao agente a identidade que o macOS guarda junto das permissões
([docs/macos.md](macos.md#acesso-total-ao-disco)). No passo 4, a identidade muda: o Acesso Total ao Disco tem de ser dado de novo em
cada Mac. O quadro *Cuidar de longe* mostra em quais falta.

Roteiro da chave de **jobs**:

1. `patchd-server job keygen -out <arquivo>` gera a seguinte (o arquivo fica offline até o
   passo 3); a pública vai para `PATCHD_JOB_PUBKEY_NEXT`.
2. Build e publicação de uma versão com a seguinte embutida. Esperar "jobs <seguinte>: N" igual
   ao total em Chaves no parque.
3. Trocar o conteúdo do segredo `job_signing_key` (o arquivo de `PATCHD_JOB_SIGNING_KEY_FILE`)
   pela seguinte e reiniciar o servidor. A linha passa a mostrar a nova como "a do servidor";
   em atenção (amarelo), alguma máquina ainda não a aceita, e os jobs para ela seriam
   recusados ("assinatura inválida"). Os jobs já criados com a antiga continuam valendo.
4. Próximo build: `PATCHD_JOB_PUBKEY` = a nova, `PATCHD_JOB_PUBKEY_NEXT` vazia (ou já a
   próxima). Depois que o parque atualizar, os jobs antigos que restarem na fila vencem sozinhos.

Ainda não giram por este roteiro: a credencial de cada máquina (aposentar e registrar de novo
continua sendo o caminho) e a aprovação de instaladores por uma segunda chave (seção 5 de
`docs/seguranca.md`).

## Cópias do banco no painel (Aula 20.8)

Configuração › Sistema › **Cópias do banco** mostra a última cópia registrada pelo
`backup.sh` (há quanto tempo, cifrada ou não) e o último ensaio do `restaurar.sh --testar`
(conferiu ou não). O ensaio agora grava o resultado na tabela `restore_tests` do banco em uso
(migration 0040); os dados do banco em uso continuam intocados. Vermelho: nenhuma cópia, ou o
último ensaio não conferiu. Amarelo: cópia com mais de 36 h (o timer parou?), sem cifra, sem
ensaio, ou ensaio com mais de 35 dias. Cópia fora do host o servidor não enxerga: roteiro de F4
em `docs/seguranca.md` (seção 5f).

## Pacote para revisão externa (Aula 20.8)

```bash
./scripts/build.sh v0.17.11            # o build da versão, com a árvore limpa
./scripts/revisao.sh v0.17.11          # revisao/patchd-revisao-v0.17.11.tar.gz (+ .sha256)
```

O pacote tem o código do commit, o SBOM de cada executável (CycloneDX 1.5), os resultados do
`seguranca.sh`, do `go test` e do `fuzz.sh`, o `docs/seguranca.md` e o `docs/rotas.md`, e um
LEIAME para quem revisa. Pule etapas com `PULAR="seguranca testes fuzz"`; `FUZZTIME` muda o
tempo por alvo (padrão 30s); `ZAP=zap/relatorios/AAAAMMDD-HHMM-modo` inclui um relatório do
ZAP (encerre antes a sessão da varredura: `patchd-server session end`).

A lista de termos que nunca podem sair fica fora do repositório, em
`~/.config/patchd/proibidos.txt` (ou `PATCHD_PROIBIDOS`), permissão 600:

```text
# um termo por linha; maiúsculas e minúsculas tanto faz
<domínio interno>
<prefixo dos IPs internos, com o ponto final>
<nome de host do servidor>
env:PATCHD_PUBLIC_URL       # o valor desta variável no .env ou no deploy/.env
```

Além da lista, o script procura o conteúdo de cada arquivo de `deploy/secrets/`, o cookie da
varredura do ZAP e chaves privadas (do patchd, do age e PEM). Um achado mostra o arquivo e a
linha da lista (nunca o valor) e o `.tar.gz` não é gerado. O histórico do git é só contado.

## Nome da Central de software (Aulas 20.9 e 20.10)

Os avisos da Central (o balão perto do relógio) mostram no título o nome do programa que o
Windows tira da "Descrição do arquivo" do executável. Sem ela, aparecia o nome do arquivo
(`patchd-app.exe`). Agora:

- **O nome é um parâmetro do painel**: Configuração › Parâmetros › Aparência › **Nome da
  Central de software** (`PATCHD_APP_NAME`, padrão "Central de software", de 1 a 40
  caracteres). Vale no título dos avisos, no ícone perto do relógio (dica e menu), no topo da
  página da Central e no atalho dela na área de trabalho. Por causa do atalho, o painel recusa
  o que não vale num nome de arquivo do Windows (`< > : " / \ | ? *` e ponto no fim); antes,
  um nome assim deixava o atalho com o nome padrão, sem aviso.
- **Como chega às máquinas**: a página da Central mostra o nome que vem na loja, na hora. O
  título dos avisos e a dica do ícone vêm da descrição do `patchd-app.exe`, gravada **no
  build**: o `deploy/agente.sh` lê o nome do servidor no ar (`patchd-server settings get
  PATCHD_APP_NAME`) e o põe no recurso de versão. Mudou o nome no painel? Ele chega ao título
  dos avisos com a próxima versão do agente. (Até 16/11/2026 o agente regravava a descrição na
  máquina; isso acabou, porque mexer no executável na máquina é o que antivírus por
  aprendizado de máquina tomam por malware.)
- **No build**: o `scripts/build.sh` grava os recursos de versão: o `patchd-agent.exe` com a
  descrição "Agente patchd" e o `patchd-app.exe` com o nome da Central (`PATCHD_APP_NAME`;
  sem ele, "Central de software"). `PATCHD_APP_COMPANY` (opcional) vai em Propriedades ›
  Detalhes › Empresa dos dois. Agente do Windows compilado sem o `build.sh` não traz a
  Central: o serviço registra o erro no log e segue sem ela.

## Firmware no inventário (Aula 21.1)

O agente informa o estado do firmware no inventário, **só leitura**, e a aba Hardware da
máquina mostra o cartão **Firmware**:

| Linha | De onde vem (Windows) | Linux |
|---|---|---|
| Modo (UEFI ou BIOS legado) | `GetFirmwareType` | `/sys/firmware/efi` |
| Secure Boot | `HKLM\SYSTEM\CurrentControlSet\Control\SecureBoot\State` | variável EFI `SecureBoot` |
| TPM (2.0, 1.2, nenhum) | WMI `root\cimv2\Security\MicrosoftTpm`, `Win32_Tpm` | `/sys/class/tpm/tpm0` |
| Senha de administrador e de ligar (definida ou não) | WMI do fabricante: HP `HP_BIOSPassword`, Dell `PasswordObject`, Lenovo `Lenovo_BiosPasswordSettings` | — |

- Das senhas, só se estão definidas: nada da senha passa pelo agente.
- Modelo sem a interface do fabricante (antigo, ou sem o WMI da BIOS): "sem informação", sem
  erro no inventário. No macOS, o firmware não é coletado.
- Destaques: senha de administrador não definida em vermelho; BIOS legado, Secure Boot
  desligado, TPM 1.2 ou nenhum em amarelo.
- O servidor confere os valores (conjunto fechado); um firmware fora dele é descartado, o resto
  do inventário entra, e o motivo fica nos erros do relatório.

### Firmware no parque (Aula 21.2)

Inventário › Equipamentos ganhou uma segunda linha de cartões, contando o parque inteiro:

| Cartão | Conta as máquinas com |
|---|---|
| BIOS sem senha | senha de administrador da BIOS **não definida** (vermelho) |
| Secure Boot desligado | Secure Boot desligado, inclusive as em BIOS legado |
| TPM ausente ou 1.2 | sem TPM ou com TPM 1.2 (o Windows 11 pede o 2.0) |
| Senha sem informação | a senha não foi informada: agente anterior à 21.1, modelo sem a interface do fabricante, Linux e macOS |

Clicar num cartão filtra a lista (`?firmware=sem-senha`, `secure-boot-desligado`, `tpm` ou
`sem-info`), junto com a busca e o status; clicar de novo tira o filtro. A coluna **Senha da
BIOS** mostra definida, não definida (em vermelho) ou —, e ordena. O CSV leva o mesmo filtro e
as colunas `firmware_modo`, `secure_boot`, `tpm`, `senha_admin_bios` (sim, nao ou vazio) e
`senha_bios_fonte`.

O firmware fica em colunas do inventário (migration 0041), como o fabricante e o modelo desde a
0025: a lista não relê o relatório inteiro de cada máquina. A migration preenche as colunas do
inventário atual de cada máquina.

## Instalação offline e imagem padrão com Sysprep

**Um notebook preparado sem rede** não pede nada de especial: o [instalador de um arquivo só](instalar-no-windows.md)
deixa o agente instalado, e o registro acontece quando o servidor responder. O que segue é para a imagem padrão e
para quem instala por comandos.

O agente aceita `install -offline`: instala o executável e o serviço sem acessar o servidor.
O serviço registra a estação em segundo plano quando conseguir comunicar por HTTPS, com
novas tentativas de 2 segundos até 5 minutos entre tentativas. Falta de rede, CA ou token
inválido não impede a conclusão da instalação. Os logs mostram o estado de espera.

Nos agentes de antes de 24/12/2026, esse comando termina com *registre a máquina antes de instalar o
serviço* e não deixa serviço nenhum: prepare a imagem de novo, com o instalador da versão nova.

Para uma imagem padrão, **use também `-image`**. Essa opção impede o registro da referência
mesmo que ela tenha rede, inclusive após reiniciar durante a preparação da imagem.
O registro só é liberado por `activate`, depois da implantação/Sysprep.

1. Em Configuração › Agente, crie um token com **Máquinas = 0** (usos ilimitados) e
   **Validade = Sem vencimento** e, na página dele, baixe o instalador do Windows: o endereço
   do servidor, a CA e o token já vão dentro.
   O token continua revogável no painel/CLI. Revogá-lo impede novos registros feitos
   com aquela ISO, mas não interrompe agentes já registrados.

2. Na referência Windows, no Prompt de Comando como administrador:

   ```bat
   msiexec /i patchd-agente-0.90.0.msi /qn IMAGEM=1
   ```

   O token e a CA vão para a pasta protegida do agente, e o instalador deixa de ser necessário:
   apague-o da referência. Uma referência que já contenha credencial ou chave privada do agente é
   recusada, e o motivo fica em `C:\ProgramData\patchd\logs\agent.log`: não capture uma estação
   anteriormente registrada.

3. Integre ao `C:\Windows\Setup\Scripts\SetupComplete.cmd` existente, sem sobrescrever
   as outras ações da instituição:

   ```bat
   "%ProgramFiles%\patchd\patchd-agent.exe" activate
   ```

   Esse comando deve executar **nas estações implantadas, depois do Sysprep**, com privilégios
   administrativos/SYSTEM. Não o execute na referência antes de capturar a imagem.
   Se o processo de implantação da instituição não executar SetupComplete (conforme edição,
   licenciamento e automação do Windows), use a etapa equivalente pós-implantação.
   Para pasta de dados personalizada, informe o mesmo `-data-dir` no activate.

4. Execute o Sysprep e capture a imagem pelo processo habitual da instituição. Após a implantação,
   cada estação registra uma identidade própria e só então gera sua chave privada.
   A URL e o token da imagem não se tornam uma identidade compartilhada.

O token de bootstrap fica em `offline-enrollment.json`, protegido por ACL SYSTEM/Administradores
no Windows. Ele é removido da estação depois do registro bem-sucedido; a CA permanece para
a comunicação normal. A cópia distribuída na imagem continua reutilizável. Para instalações
offline individuais, omita `-image`: o serviço tenta registrar imediatamente em segundo plano,
sem precisar de activate.

### Onde o agente guarda a CA do servidor

O `-ca-file` do `install` pode apontar para qualquer lugar: a pasta do instalador, um compartilhamento, os
temporários. O install copia o certificado para a pasta protegida do agente (`ca-servidor.crt`), e o original
pode sumir. A CA que vem no [instalador de um arquivo só](instalar-no-windows.md) vai para o mesmo lugar. Para trocar
a CA, rode de novo o `install` com o arquivo novo, ou, no Windows, o instalador
[baixado depois da troca](instalar-no-windows.md#trocou-a-ca-do-servidor).

O caminho só fica como foi informado quando já é definitivo: a própria pasta de dados, `Arquivos de Programas`
no Windows; `/etc`, `/usr`, `/opt`, `/Library` e `/var/lib` nos outros. Aí, trocar a CA é trocar o arquivo e
reiniciar o serviço.

### Instalar agora e registrar quando der

`install -wait-enroll` tenta registrar na hora, como o `install` comum. Se o servidor recusar o token ou não responder, instala o serviço assim mesmo, e
ele se registra depois: de 5 em 5 minutos, tenta de novo com o mesmo token, que alguém pode [renovar no painel](registros-recusados.md). Sai com 0 nos
dois casos, e a linha que começa com `registro: aguardando` diz por que ficou para depois. A CA errada continua sendo uma falha: esperar não resolve.
Os instaladores do painel já a usam.

### Offline, registrando pelo servidor ou pelo relé

Para o notebook preparado sem rede que, ao ligar, pode estar dentro ou fora da rede: junte o
`-relay` ao `install -offline` (sem `-image`). O serviço tenta registrar em segundo plano; a
cada tentativa, fala com o servidor direto (3 s) e, sem resposta, disca o relé. O TLS confere
o nome do servidor com a CA (`-ca-file`), pelos dois caminhos. Depois do registro, o relé fica
no estado do agente e os check-ins seguem a regra de sempre (direto dentro da rede, relé fora).

```powershell
.\patchd-agent-windows-amd64.exe install -offline `
  -server https://NOME_DO_SERVIDOR:8443 `
  -enroll-token-file C:\Preparacao\patchd-token.txt `
  -ca-file C:\Preparacao\ca.crt `
  -relay IP_DO_RELE:8443
```

O instalador baixado da página do token já leva tudo isso dentro: basta abri-lo.

O token é o mesmo para dentro e para fora da rede ([rele.md](rele.md)): registra pelos dois caminhos, até a validade e a
quantidade dele. Para um lote preparado que será entregue nesta semana, 7 dias bastam; com `Máquinas = 0` (ou `-uses 0`), não há
limite de computadores.

O notebook que só conectar depois do vencimento do token fica esperando (o log diz
"aguardando registro"): gere outro token e rode de novo o mesmo `install -offline` com o
arquivo do token novo; a instalação individual que ainda não registrou troca o token (e o
relé). A imagem (`-image`) não troca: prepare outra.

## Mesclar registros duplicados de um equipamento

Quando uma reinstalação gera outra identidade para o mesmo equipamento, um administrador
pode abrir **o registro que deve continuar ativo** e clicar em **Mesclar registro duplicado**.
Escolha o registro anterior, revise nome, serial, versão do agente e último contato,
informe o motivo e confirme que representam o mesmo equipamento físico. Nome e IP iguais,
sozinhos, não comprovam essa identidade. Prefira o registro usado pela instalação atual.

A mesclagem mantém a credencial, as chaves, o inventário atual e a configuração do registro
escolhido. O duplicado sai do parque ativo e sua credencial é revogada. Seus relatórios, jobs,
solicitações e evidências permanecem nos IDs originais. Não há cópia de credenciais para
o agente novo nem alteração de envelopes assinados. Jobs pendentes na origem são cancelados,
e solicitações ainda aguardando aprovação expiram com o motivo registrado. Um job já entregue
precisa concluir ou expirar pelo fluxo normal antes da mesclagem, para não perder resultados.

O botão **Histórico e registros incorporados** reúne as identidades preservadas. Selecione
uma identidade para consultar inventários e buscas retidos (com paginação e acesso ao JSON
original) e seus últimos 100 jobs. A auditoria registra origem, destino, administrador,
motivo e data na mesma transação da mesclagem. Se a auditoria falhar, a mesclagem não é aplicada.
Registros incorporados não podem ser restaurados isoladamente, o que recriaria a duplicidade.
Se houver outra reinstalação, mesclar o registro ativo em um novo mantém todo o grupo anterior.

**Senhas de BIOS não são apagadas nem recifradas.** Elas são vinculadas criptograficamente
ao ID original: apenas trocar esse ID impediria a abertura do envelope. O histórico lista
as senhas de todas as identidades, e a revelação continua exigindo a chave de guarda original,
motivo, permissão de administrador e auditoria. Uma senha marcada como ativa em um registro
antigo é a última evidência daquela identidade, não uma confirmação de que ainda seja a senha
atual do equipamento. Confira antes de alterar a BIOS.

A mesclagem não executa nada na estação e não substitui o backup da chave de guarda. A retenção
normal de inventários, buscas e jobs continua valendo; as senhas de BIOS permanecem fora
dessa retenção.

## Limpar o parque: aposentar em lote e excluir de vez

Máquinas que pararam de falar com o servidor (a VM apagada, o registro que sobrou de uma
reinstalação, o agente que se registrou e nunca mandou o inventário) saem em dois passos:

1. **Aposentar em lote**, em **Inventário › Equipamentos**: filtre a lista (o cartão **Sem
   inventário** mostra as que registraram e nunca mandaram dados; servem também Offline, uma
   faixa de IP, um prédio, uma busca) e use **Aposentar as N encontradas que estão offline**, com
   o motivo. Vale para todas as do filtro, não só as da página; as que estão online ficam. A
   aposentada sai do parque, das campanhas e das contagens, e a credencial dela deixa de valer
   na hora. Dá para **restaurar** em **Aposentadas**. Na auditoria: `maquina.aposentar` de cada
   uma e `maquina.aposentar_lote` com o filtro.
2. **Excluir de vez**, em **Aposentadas**: marque as máquinas, confirme e **Excluir de vez as
   marcadas**. Saem o registro, os inventários, as buscas, os jobs, o desempenho e os pedidos de
   ligar. **Não há volta**, e ficam (com o aviso de quantas):
   - as que têm **senha da BIOS guardada**: o registro guarda a cópia, e a placa pode estar no
     parque com outro registro (depois de uma reinstalação);
   - as de uma **mescla** (o registro incorporado guarda a história do que foi juntado);
   - as com **sessões do Terminal** (são a auditoria dos comandos dados nela).

   A auditoria do painel fica (`maquina.excluir`). Se o agente de uma máquina excluída voltar,
   o servidor recusa a credencial e ele precisa ser registrado de novo.

Aposentar já tira a máquina de todas as telas: excluir é só para não guardar o que não serve
mais.

## Guarda da senha da BIOS (Aula 21.4)

O substituto do `.bat` de senha da BIOS começa pela guarda: o servidor sorteia a senha de
cada máquina e guarda só o envelope cifrado. A gravação na BIOS é a Aula 21.5; o desenho e as
decisões estão em `docs/bios-senha.md`.

**Ligar (uma vez).** No host, com o repositório:

```bash
./deploy/gerar-segredos.sh                                   # cria deploy/secrets/bios_escrow_key vazio
go run ./cmd/server bios keygen -out deploy/secrets/bios_escrow_key
sudo setfacl -m u:65532:r deploy/secrets/bios_escrow_key     # o servidor (UID 65532) lê
```

O `keygen` imprime a impressão da chave (12 hexadecimais). No `deploy/.env`,
`PATCHD_BIOS_ESCROW_KEY_FILE=/run/secrets/bios_escrow_key`, e suba de novo. O log da partida
diz "guarda da senha da BIOS ligada" com a mesma impressão, e Configuração › Sistema mostra
"Guarda da senha da BIOS: ligada". `patchd-server bios key` mostra a impressão da chave
configurada.

**Cópias da chave.** Sem a chave privada, nenhuma senha guardada pode ser revelada, e a saída
passa a ser a assistência do fabricante. Guarde duas cópias fora do servidor (como a chave de
release, Aula 20.7), **longe da cópia do banco**: o banco tem os envelopes; banco e chave juntos
abrem todas as senhas. Para provar que a chave guardada serve, `patchd-server bios check`; para trocá-la,
`patchd-server bios rekey` ([bios-senha.md](bios-senha.md), seções 9 e 14).

**Usar.** Na máquina, aba BIOS, cartão "Senha":

| Ação | Quem | O que acontece |
|---|---|---|
| Preparar senha nova | admin | sorteia 12 caracteres (minúsculas e números, sem ambíguos) e guarda o envelope, como `pendente`. Nada muda na máquina |
| Revelar | admin, com motivo (10 a 200 caracteres) | a auditoria (`bios.senha.revelar`, com o motivo) é gravada antes; a senha aparece numa página fora do cache, em grupos de 4 (digite sem os espaços); a lista de notificações recebe um e-mail, sem a senha |

O perfil leitura vê o cartão (estados, quem sorteou, quantas revelações), sem os botões. As
senhas guardadas não entram na retenção: valem enquanto a placa existir, inclusive em máquina
aposentada.

### Cache do Windows Update no servidor (substituto do WSUS)

O servidor baixa da Microsoft os pacotes das atualizações do Windows aprovadas e os entrega às
máquinas pela rede interna. Ligar em **Configuração › Parâmetros › Agentes › Cache do Windows
Update no servidor** (desligado ou todas as máquinas; o antigo "só o grupo piloto" vale como desligado); acompanhar em **Configuração › Sistema**. O
passo a passo para desligar o WSUS depois do piloto está em `docs/cache-windows.md`.

### Gravar a senha na BIOS (Aula 21.5)

Só HP, por enquanto, com o agente v0.18.4 ou mais novo (Windows). Antes da primeira gravação
numa máquina, confira no inventário (`patchd-agent -inventory`, `hardware.firmware`) que
`interface` é `hp` e `sure_admin` é `False`.

1. Na aba BIOS da máquina, **Preparar senha nova** (se ainda não houver uma pendente).
2. **Gravar na BIOS**. Na primeira troca (a BIOS tem a senha padrão do parque e a guarda não), o
   formulário pede a senha atual: digite a padrão do parque. Ela vai cifrada para a máquina e não fica
   guardada.
   Nas HP em que o `.bat` sorteou uma senha por máquina e a deixou no Registro, o campo fica
   opcional: em branco, o agente lê a senha na própria máquina, troca e apaga a antiga do
   Registro (`docs/bios-senha.md`, seção 11). Tire o `.bat` da distribuição nessas máquinas.
3. A máquina grava no próximo check-in (até 1 h; `Restart-Service patchd-agent` antecipa).
   O cartão mostra a resposta: **ativa**, **falhou** (com o código da HP), **incerta**, ou de
   volta a pendente com o motivo da recusa.
4. Confira na frente da máquina: entre na BIOS com a senha revelada (motivo: "conferência da
   gravação").

**Código 6** (acesso negado): a senha atual não confere. Não repita o pedido às cegas: a BIOS
da HP pode travar novas tentativas até reiniciar. Confirme a senha padrão do parque antes.

**Padrão da BIOS.** Senha, Wake on LAN ligado, boot por USB desligado e religar depois de faltar luz para o parque inteiro,
de qualquer marca: **Computadores › Controle da BIOS › Padrão da casa** mostra a conformidade de cada
objetivo e aplica o que falta em lote (`docs/bios-config.md`, seção 9). As máquinas com senha
fora da guarda passam antes pela senha em lote.

**Em lote.** Para várias máquinas de uma vez (as sem senha, as com a senha do `.bat` no
Registro e as com uma senha padrão): **Computadores › Controle da BIOS › Senha**. Marque as
situações, escolha o grupo e o tamanho, confira a lista e informe o motivo. Comece com 1
máquina e confira na frente dela. Quem tem mais de uma senha padrão no mesmo fabricante digita
uma por lote; a máquina que falhar sai dos lotes seguintes até alguém pedir (regras em
`docs/bios-senha.md`, seção 12).

**Incerta**: nada mais é gravado nessa máquina até alguém resolver. Revele a nova e a anterior,
teste qual a BIOS aceita e clique em **A nova vale** ou **A anterior vale**.

## Inventário avulso do parque (Aula 22.1)

Para o parque que ainda não fala com o servidor (sem o agente instalado, ou sem rota até ele),
o mesmo executável coleta o inventário só para leitura: `patchd-agent.exe -inventory` não
instala nada e não fala com ninguém. O roteiro da aula (`lab-coleta-parque.ps1`, fora do
repositório) roda isso pelo PsExec em uma lista de máquinas e grava um `.json` por máquina.

O resumo, sem banco nem servidor:

```bash
patchd-server inventory summary -dir PASTA            # só as contagens
patchd-server inventory summary -dir PASTA -maquinas  # e os nomes em cada contagem (fica com você)
```

Ele lê os três formatos que o Windows grava (UTF-16 do PowerShell 5, UTF-8 com e sem BOM) e
conta: interface da BIOS, senha de administrador, HP Sure Admin, Secure Boot, TPM e ligar
pela rede (pronta, bloqueada, sem informação, com os motivos). As regras são as mesmas do
painel (Aulas 21.2 e 22.1).

## Ligar pela rede: prontidão (Aula 22.1)

Na aba Hardware, o cartão **Ligar pela rede (Wake on LAN)** mostra a situação (pronta,
bloqueada ou sem informação), o que impede, os avisos, as configurações da BIOS que pesaram
(com o nome e o valor como o fabricante escreve) e as placas de rede físicas (cabo, Magic
Packet, permissão para ligar o computador). O mapa do módulo está em `docs/wake-on-lan.md`.

## Instaladores de terceiros pelo painel (Aula 23.3)

Em **Patch › Programas de terceiros › (programa)**, o cartão "Instaladores guardados" deixa o
admin fazer pela tela o que antes era só `patchd-server package fetch`:

- **Baixar**: a versão mais nova do winget-pkgs, ou a que for digitada (como o winget a
  escreve, ex.: `26.04`). É o mesmo caminho da linha de comando: o manifesto do winget-pkgs, o
  instalador do tipo da regra (x64), o SHA-256 conferido e o registro. **Tipo** (Aula 23.5):
  uma instalação MSI só é atualizada por um MSI (msi ou wix), e uma exe por um exe; quando a
  regra fixa um tipo (o 7-Zip, exe) e alguma máquina tem o outro, a "Atualização pelo patchd"
  da máquina diz "sem pacote … com o tipo MSI": escolha MSI no Baixar. A aprovação é da versão
  e vale para os instaladores dos dois tipos. O download roda no
  servidor, em segundo plano, **um por vez**; a página mostra o andamento e se atualiza
  sozinha até terminar (pode sair dela). Reiniciar o servidor interrompe o download; o que
  já foi registrado fica. O servidor precisa de saída para o GitHub e para o site do
  fabricante (no Podman, o `HTTPS_PROXY` do `deploy/.env`, docs/podman.md).
  **Espelho em http**: alguns fabricantes (o VLC, pelo `get.videolan.org`) mandam para o
  espelho mais perto, e alguns espelhos são http. O download tenta o mesmo arquivo por https
  no espelho; sem resposta em 30 s, baixa por http. Nos dois casos o arquivo só fica se o
  SHA-256 for o do manifesto do winget (e o agente confere de novo, com a assinatura, antes
  de executar). O andamento mostra as duas linhas ("mandou para http", "baixando por http").
  **Sem o SHA-256 do fabricante** (o Chrome, pelo Evergreen), o download **não** recua para
  http: só o https do espelho serve, e, sem ele, o download é recusado com o motivo (um
  arquivo por http, sem hash para conferir, poderia ser trocado no caminho).
- **A Central não oferece a instalação nova**: nas máquinas **sem** o programa, a Central
  instala o tipo da regra. Se a versão aprovada só tem o instalador de outro tipo guardado (o
  VLC aprovado com o MSI, e a regra é nullsoft), a loja mostra o programa em "Indisponíveis
  agora", com "a versão aprovada (…) ainda não tem o instalador para esta máquina no
  servidor", e a página do programa avisa. Baixe a mesma versão com "o da regra": a
  aprovação já vale para ele.
- **Excluir esta versão**: apaga os registros dos instaladores da versão e os arquivos da
  pasta `pacotes/` que nenhuma outra versão usa. Recusa a versão **aprovada** (revogue antes:
  a aprovação é uma decisão registrada), a que tem **job em aberto** com um dos instaladores
  (o agente ainda vai baixá-lo; cancele em Jobs ou espere) e a de **campanha não encerrada**.
  Excluir não muda nada nas máquinas; dá para baixar a mesma versão de novo depois.

### Fonte do instalador: o winget, o site do fabricante, o Evergreen ou o Chocolatey

Na página do programa, **Fonte do instalador** diz de onde o servidor baixa (o padrão é o
winget-pkgs, que às vezes leva dias para ter a versão nova):

- **Site do fabricante**: o link oficial, com `{versao}` no lugar da versão. O servidor troca
  pela **versão de referência** que o patchd já acompanha (a de Patch › Programas de
  terceiros) ou pela que você digitar no Baixar. O tipo (msi, nullsoft, inno…) e os argumentos
  são os da fonte. Exemplos, o Firefox em português (a referência vem da própria Mozilla):

  ```text
  link (MSI):   https://ftp.mozilla.org/pub/firefox/releases/{versao}/win64/pt-BR/Firefox%20Setup%20{versao}.msi
  link (exe):   https://ftp.mozilla.org/pub/firefox/releases/{versao}/win64/pt-BR/Firefox%20Setup%20{versao}.exe   (tipo nullsoft)
  SHA-256:      https://ftp.mozilla.org/pub/firefox/releases/{versao}/SHA256SUMS
  ```

  O tipo tem de ser da família das instalações nas máquinas: MSI (msi, wix) só atualiza MSI;
  exe (nullsoft, inno, exe) só atualiza exe. Na instalação nova (a Central), vale a família do
  tipo da regra: a regra nullsoft aceita o exe genérico do site do fabricante. O Firefox
  instalado pelo `.exe` oficial é da família exe: use o link `.exe` (tipo nullsoft); o `.msi`
  só serve às instalações feitas pelo MSI. Com versão aprovada só de outra família, a Central
  diz "ainda não tem, no servidor, o instalador do tipo desta instalação (EXE)". Para o
  ESR, o mesmo com `firefox/releases/{versao}` (a referência do ESR já traz o "esr").
- **Pacote do Chocolatey** (o repositório da comunidade): o id do pacote (o de
  `community.chocolatey.org/packages/<id>`). O servidor baixa o pacote (o mais novo, ou a
  versão digitada no Baixar), lê do `tools/chocolateyInstall.ps1` o link do fabricante e o
  SHA-256 que o script baixaria e baixa o instalador desse link, conferido pelo SHA-256. **O
  script do Chocolatey não é executado**: só as atribuições de texto são lidas. A versão é a do
  pacote (sem a data de correção, ex.: `1.2.3.20251010` → `1.2.3`). Por padrão vale o link de
  64 bits (`url64bit`/`checksum64`, `$url64`/`$checksum64`, depois `url`/`checksum`); para outro,
  informe as variáveis como estão no script (o Adobe Reader MUI: `$MUIurl64` e
  `$MUIchecksum64`, tipo exe, argumentos `/sAll /msi /norestart /quiet ALLUSERS=1
  EULA_ACCEPT=YES DISABLEDESKTOPSHORTCUT=1 DISABLE_ARM_SERVICE_INSTALL=1`; o Chrome:
  `googlechrome`, tipo msi, sem variáveis). Limites: pacote que traz o instalador dentro
  (embutido) não serve; link fixo do fabricante (o do Chrome, `…standaloneenterprise64.msi`)
  muda de conteúdo antes de o pacote ser atualizado, e o download é recusado (SHA-256 diferente)
  até o pacote acompanhar; soma que não é SHA-256 vale como sem soma (exige a assinatura). Os
  pedidos ao Chocolatey são poucos (o Baixar e, no automático, a versão de referência nova).
  **A versão**: quando o pacote escreve a versão de outro jeito que o Windows (o Adobe Reader:
  `2026.3.22110` no pacote, `26.003.22110` em Programas e Recursos), e o número da versão de
  referência está no link (`…/2600322110/…`), vale a de referência: o andamento diz "a de
  referência; o pacote escreve …". Sem como casar, fica a do pacote, com o aviso "confira
  antes de aprovar".
- **Link do Evergreen**: o aplicativo do Evergreen (o nome do `Find-EvergreenApp`, ex.:
  `GoogleChrome`, `Handbrake`) e, opcional, o filtro das linhas do `Get-EvergreenApp`
  (`Channel=Stable`, `InstallerType=Default`; Campo=valor separados por ";"). Cada linha do
  Evergreen traz a versão, o link (URI) e, em muitos programas, o SHA-256. O servidor escolhe a
  linha que passa no filtro, é do tipo do instalador (o msi pede a linha `Type: msi`; nullsoft,
  inno, burn e exe pedem `Type: exe`; sem o campo, a extensão do link), tem link https e a
  versão pedida (vazia no Baixar: a mais nova do filtro; no automático, a de referência), e,
  entre as que sobram, a de `Architecture: x64`. Sobrando duas linhas com links diferentes, o
  download é recusado pedindo um filtro mais fino. Com o SHA-256 da linha, o arquivo tem de
  conferir (o HandBrake publica); sem ele (o Chrome não publica), o programa **tem de exigir a
  assinatura**, conferida aqui e no agente. Limites: o Evergreen só lista as versões atuais (a
  versão antiga digitada no Baixar é recusada, com as que ele tem); e, nos links fixos (o do
  Chrome, sem a versão no endereço), o arquivo é o que o fabricante serve na hora: a versão
  registrada é a que o Evergreen diz, então baixe logo depois da versão nova aparecer (o
  "baixar sozinho" faz isso de hora em hora). Vale para qualquer programa com instalação (do
  winget, do Chocolatey ou do site do fabricante); o tipo e os argumentos dos incluídos do
  Chocolatey e do site do fabricante são os da regra.
- **O tipo confere com o arquivo**: o link `.exe` com o tipo msi (ou `.msi` com exe) é recusado
  antes de baixar; o arquivo baixado que não é do formato do tipo (MSI ou executável) não
  fica. Um Baixar anterior com o tipo errado deixou o arquivo com a extensão errada: o próximo
  Baixar certo o apaga ("removido … o mesmo arquivo com a extensão do outro tipo").
- **Arquivo de SHA-256 do fabricante** (opcional): o arquivo com linhas "SHA-256 nome" (o
  formato do `sha256sum`); o servidor só guarda se o baixado conferir. Sem ele, o servidor
  calcula o SHA-256 do que baixou e o programa **tem de exigir a assinatura**: o servidor confere
  o O= antes de guardar (e apaga o arquivo se for outro), e o agente confere de novo, com o
  Windows. Daí em diante a versão fica presa a esse SHA-256, como as do winget.
- **Baixar sozinho cada versão nova** (vale para todas as fontes): de hora em
  hora, o servidor confere os programas marcados; quando a versão de referência ainda não tem
  instalador guardado, baixa pela fonte. A mesma versão que falhou (o fabricante ainda não
  publicou, o winget ainda não tem) é tentada de novo a cada 6 horas. **A aprovação continua
  sua**: a versão baixada aparece em Instaladores guardados esperando aprovar. Na auditoria:
  `terceiros.baixar` com o usuário `patchd` e o detalhe "automático: …"; no log, "download
  automático de instalador".

Mudar a fonte vai para a auditoria (`terceiros.fonte`). Voltar ao winget, sem o automático,
apaga a configuração do programa.

Na auditoria: `terceiros.baixar` (com a versão pedida) e `terceiros.excluir`. Sem pasta de
conteúdo (`PATCHD_CONTENT_DIR`), o painel continua mostrando o comando da linha de comando.

## Incluir programas pelo painel

Um programa do Windows que está no catálogo do winget e ainda não está na lista do patchd
(Zoom, VLC, GIMP…) entra por **Patch › Programas de terceiros › Incluir programa** (só admin),
sem editar arquivo no servidor:

1. **Buscar no winget**: digite o pacote (`VideoLAN.VLC`; o identificador está em winget.run ou
   no `winget search nome` de um Windows). A busca lê o winget-pkgs e preenche o nome, o nome
   e o fabricante em Programas e Recursos (quando o pacote declara) e o tipo do instalador.
   Confira antes de salvar (hífen e espaço contam: "Assistente-Desktop-BirdID" não é
   "Assistente Desktop BirdID"; o job que não acha o programa aponta o nome parecido): o
   **nome no inventário** tem de ser o que aparece na aba Software
   de uma máquina com o programa ("igual" ou "começa com", para quando o nome traz a versão).
2. **Assinatura**: a organização que assina o instalador (Propriedades › Assinaturas digitais,
   ou `Get-AuthenticodeSignature`), ou, se o fabricante não assina, o motivo. É a mesma regra
   dos programas do manifesto: o agente recusa instalador com outro assinante.
   **Preenchido sozinho**: a busca do winget lê a assinatura do próprio instalador (só os
   pedaços com o cabeçalho e a assinatura, sem baixar o arquivo; servidores que não entregam
   pedaços ficam sem a leitura, e o campo vem vazio; a leitura é só por https, inclusive nos
   redirecionamentos: com http, o campo vem vazio com o motivo, porque o que se lê ali vira a
   regra do agente) e já põe o O= no campo; instalador sem
   assinatura vem marcado como "não assinado". Na página do programa, cada instalador guardado
   mostra quem o assinou, e o painel avisa quando a assinatura exigida não é a do arquivo (o
   agente recusaria). Nos programas incluídos pelo painel, o botão **Exigir a assinatura de …**
   grava o O= do arquivo na regra (também para o instalador próprio, depois de enviado). A
   leitura no servidor não confere nada: quem confere a cadeia é o agente, no Windows; antes
   de exigir, confira com `Get-AuthenticodeSignature` (Status `Valid`). O programa marcado
   "sem assinatura" não ganha sugestão: há instaladores assinados com certificado que o
   Windows não valida (o BirdID, com um Developer ID da Apple: `UnknownError`), e para eles o
   certo é continuar "sem assinatura", com o motivo.
   O valor é o **O=** do certificado, exatamente como está, não o nome do produto: no
   PowerShell, `(Get-AuthenticodeSignature .\instalador.exe).SignerCertificate.Subject` mostra
   `CN=…, O=…`; copie o que vem depois de `O=` (sem as aspas), ou cole o Subject inteiro: o
   painel guarda só o O=. O job recusado também diz
   quem assinou ("assinado por … (O=…)").
   **0x800B010A** ("a cadeia do certificado não chega a uma raiz confiável"): o Windows não
   montou a cadeia do certificado até uma raiz que ele conhece. O agente confere primeiro sem
   sair da máquina e, nesse erro, de novo deixando o Windows baixar o certificado
   intermediário do endereço que o próprio certificado indica. Se ainda falhar, falta a raiz
   da autoridade certificadora no Windows (comum em certificados ICP-Brasil, cuja raiz não
   vem com o Windows): instale a raiz (e a intermediária) em "Autoridades de Certificação
   Raiz Confiáveis" (e "Intermediárias") da máquina, por GPO, ou escolha "o instalador não é
   assinado" com o motivo.
3. **Processos** (opcional): os executáveis do programa; com um deles aberto, o agente adia.
   **Argumentos** (opcional): no lugar dos do winget, para o tipo escolhido; valem no próximo
   Baixar. A busca abre a ajuda **"Parâmetros do instalador, do manifesto do winget"**: de cada
   instalador x64, o tipo, o escopo, o comportamento na atualização, os modos, os
   InstallerSwitches que o fabricante declarou (Silent, Custom, Upgrade, InstallLocation, Log…),
   o que o patchd usa sem argumentos próprios, os códigos de saída e os argumentos conhecidos do
   tipo (MSI, NSIS, Inno, burn). No Editar, o link "Ver os parâmetros do instalador no winget"
   mostra o mesmo. **Instalador só por usuário** (o winget diz `Scope: user`, como o Canva): o agente
   roda como SYSTEM e o instalaria no perfil do SYSTEM, onde ninguém o vê; por isso o patchd
   não baixa esse instalador, a não ser com argumentos que o façam instalar para todos. A
   busca avisa e, nos instaladores NSIS (os de programas Electron), já põe `/S /allusers`:
   confira numa máquina antes de oferecer (o job que não acha o programa diz se ele foi para
   um usuário só). **Remover antes**: o fabricante que declara `UpgradeBehavior:
   uninstallPrevious` (o Flameshot) só é baixado com "Remover a versão instalada antes de
   instalar a nova" marcado; a busca já marca.
4. **Salvar**: o programa vale na hora, sem reiniciar o servidor, no painel, na avaliação do
   parque, nas campanhas, na Padronização e no autoatendimento. O servidor busca a versão de
   referência em seguida (sem esperar a sincronização do catálogo).
5. Depois, o caminho de sempre: na página do programa, **Baixar** o instalador e **Aprovar** a
   versão; em Configuração › Autoatendimento, **oferecer** (atualizar, instalar, grupos).

A página do programa abre mesmo sem nenhuma máquina com ele (é o caso de quem vai oferecê-lo só
para instalar). **Editar** troca o nome, o nome no inventário, o fabricante, o tipo, a
assinatura e os processos; para trocar o pacote do winget, exclua e inclua de novo.
**Excluir** só vale sem versão aprovada, sem oferta no autoatendimento e fora dos grupos da
Padronização (revogue, tire a oferta e tire dos grupos antes); os instaladores guardados ficam
em disco até serem apagados na página do programa. Na auditoria: `terceiros.incluir`,
`terceiros.editar`, `terceiros.excluir_programa`.

As regras ficam no banco (migração 0074) e somam-se ao manifesto embutido e ao local; um id que
o manifesto já tem não é incluído de novo. A linha de comando (`package fetch`, `catalog sync`,
`compliance`, `selfservice`) usa as mesmas regras.

### Incluir do Chocolatey

Um programa que não está no winget (ou que lá demora a ter a versão nova) e tem pacote no
repositório da comunidade do Chocolatey entra pela aba **Do Chocolatey** do Incluir programa:

1. **Buscar no Chocolatey**: digite o pacote, o id do endereço
   `community.chocolatey.org/packages/<id>` (`notepadplusplus.install`, `adobereader`). O
   servidor baixa o pacote mais novo (o `.nupkg`) e lê, **sem executar o script**, o
   `tools/chocolateyInstall.ps1`: o link do instalador (o de 64 bits primeiro) e o SHA-256, o
   `fileType` e o `silentArgs` (daí o tipo: `.msi` é msi; `/VERYSILENT` é inno; `/S` é
   nullsoft; o resto, exe com os argumentos do pacote) e o `softwareName` (o nome em Programas
   e Recursos; com `*` no fim, "começa com"). O nome vem do título do pacote, e a assinatura é
   lida do instalador do link, como na busca do winget. Do `silentArgs`, ficam só os argumentos
   que o job aceita: o log com caminho (`/l*v "$env:TEMP\…"`) e o que tem aspas ficam de fora (a
   busca mostra o `silentArgs` inteiro e o que saiu). Pacote que traz o instalador dentro do
   `.nupkg` não serve: inclua como instalador próprio.
2. **Confira e salve**, como no winget: o nome no inventário, o tipo (obrigatório: o mesmo das
   instalações nas máquinas), os argumentos (o exe genérico exige os do fabricante) e a
   assinatura.
3. **O id** do programa vem do pacote (`notepadplusplus.install` → `notepadplusplus-install`).
   Um programa que o manifesto já tem (`7zip`, `firefox`…) não se inclui de novo: para baixar o
   instalador dele pelo Chocolatey, use a **Fonte do instalador** na página do programa.
4. **A versão de referência** é a do pacote mais novo, sem a data da correção do pacote
   (`8.9.8.20261101` → `8.9.8`); quando a versão do pacote não é a do Windows (o Adobe Reader
   escreve `2026.3.22110`, o Windows `26.003.22110`), o programa aparece sempre desatualizado:
   prefira o winget, o Evergreen ou o manifesto para ele.
5. **Baixar**: na página do programa, o Baixar usa o pacote (a versão digitada é a do pacote;
   vazio, a mais nova), com o tipo e os argumentos da regra. A **Fonte do instalador** mostra o
   Chocolatey (sem a opção do winget, que o programa não tem) e aceita trocar as variáveis do
   link, o tipo, ou o site do fabricante, e ligar **Baixar sozinho cada versão nova**.

A `package fetch` da linha de comando não baixa os programas do Chocolatey (são do painel).
Editar não troca o pacote nem a origem (winget, Chocolatey, site do fabricante, instalador próprio): exclua e
inclua de novo. Na auditoria, `terceiros.incluir` diz "Chocolatey <pacote> <tipo>".

### Incluir do Evergreen

Um programa que está no Evergreen (o `Find-EvergreenApp` do PowerShell) entra pela aba **Do
Evergreen** do Incluir programa:

1. **Buscar no Evergreen**: digite parte do nome (`chrome`, `handbrake`). O servidor lê a lista
   de aplicativos da API do Evergreen e mostra os que casam (pelo nome do aplicativo ou do
   programa); o de nome igual já é escolhido. Sem a lista (a API fora do ar), o texto digitado
   vale como o nome do aplicativo.
2. **O aplicativo escolhido** mostra as linhas do `Get-EvergreenApp` (versão, arquitetura, tipo,
   os outros campos, se traz o SHA-256 e o link) e a que o patchd baixaria (a MSI de 64 bits
   primeiro, senão a exe), com quem assina o instalador dela. **Filtrar as linhas** escolhe o
   canal, o idioma etc. (`Channel=Stable`): no Chrome, sem o filtro, a mais nova é a Beta.
3. **O formulário** vem preenchido como o do site do fabricante, com o link vazio (o de cada
   versão é o que o Evergreen informa), o aplicativo e o filtro, o tipo da linha (msi, ou exe:
   troque para nullsoft ou inno se souber, ou informe os argumentos do fabricante), "baixar
   sozinho" marcado e a assinatura lida do instalador. Confira o nome no inventário e salve.

O programa fica como "site do fabricante" (a página dele mostra a fonte "Link do Evergreen", e
Editar abre a aba do site do fabricante).

### Incluir do site do fabricante

Um programa que não está no winget nem no Chocolatey (ou que lá demora a ter a versão nova), e
que o fabricante publica num link com a versão no endereço, entra pela aba **Do site do
fabricante** do Incluir programa:

1. **O link do instalador** (ou, com o Evergreen, nenhum: veja o passo 2), https, com `{versao}` onde a versão aparece
   (`https://fabricante.exemplo/downloads/{versao}/sistema-{versao}-x64.msi`; espaço vira
   `%20`). Confira abrindo o link de uma versão conhecida no navegador. Opcional: o **arquivo de
   SHA-256 do fabricante** (as linhas "SHA-256 nome", como o `SHA256SUMS`): o servidor só guarda
   o instalador se ele conferir. Sem esse arquivo, a assinatura (O=) é obrigatória: é ela que
   garante o arquivo, conferida no servidor e no agente.
2. **A versão nova** vem de um destes dois jeitos:
   - **Evergreen** (automática): o nome do aplicativo na lista do Evergreen
     (`AdobeAcrobatReaderDC`, `Zoom`), que lê a versão no próprio fabricante, e, quando ele
     devolve várias linhas, o **filtro** (`Architecture=x64; Channel=Stable`). A versão de
     referência chega na sincronização do catálogo (e logo depois de salvar); com **Baixar
     sozinho cada versão nova**, o instalador também. Com o **link vazio**, o link de cada
     versão é o que o Evergreen informa (a fonte "Link do Evergreen", acima): bom para os links
     fixos, sem a versão no endereço (o do Chrome), e para os que o Evergreen dá com o SHA-256.
   - **Manual** (o Evergreen vazio): digite a versão no **Baixar** da página do programa; o
     servidor monta o link com ela, baixa, confere e guarda, e a versão do instalador mais
     novo guardado é a de referência (excluir uma versão refaz a conta). Sem versão digitada e
     sem referência, o Baixar pede a versão. Não há "baixar sozinho" (nada avisa da versão nova).
3. **Confira e salve**, como nas outras abas: o nome no inventário, o tipo (obrigatório: o mesmo
   das instalações nas máquinas; o link `.msi` só com msi, o `.exe` só com exe, nullsoft,
   inno ou burn), os argumentos (o exe genérico exige os do fabricante) e a assinatura. O link
   é conferido antes de gravar qualquer coisa.
4. **O id** vem do nome (como no instalador próprio) e fica o mesmo na edição.

Na página do programa, a **Fonte do instalador** mostra só o site do fabricante (sem winget nem
Chocolatey, que o programa não tem): o link e o arquivo de SHA-256 mudam ali; o tipo e os
argumentos, em Editar. A `package fetch` da linha de comando não baixa esses programas (são do
painel). Editar não troca a origem; na auditoria, `terceiros.incluir` diz "site do fabricante
<link> (<tipo>), versão evergreen:<app> (ou manual:<id>)".

## Programas que não informam a versão (se atualizam sozinhos)

Alguns programas aparecem em Programas e Recursos sem número de versão: o PJeOffice Pro mostra
`DisplayVersion = Auto Updatable`, porque se atualiza sozinho. Sem a opção abaixo, o patchd os
trata como "versão ilegível": a avaliação e a lista de terceiros mostram o problema, a Central
mostra o programa indisponível para quem já o tem, e o pedido de instalação termina "falhou"
mesmo com o programa instalado ("versão que não se compara").

Em **Incluir programa** (ou Editar), marque **O programa não informa a versão (se atualiza
sozinho)**. Daí:

- achado no inventário, o programa conta como **instalado e em dia**, qualquer que seja o texto
  da versão: na avaliação do parque, na lista de terceiros, no plano das campanhas (que o deixam
  de fora) e na Padronização;
- na Central, quem não tem vê **Instalar**; quem tem vê **instalado** (sem "atualizar": ele se
  atualiza sozinho). Ofereça só "instalar" no autoatendimento;
- o pedido de instalação **conclui quando a entrada aparece** no inventário (o resultado diz "o
  programa não informa a versão: instalado conta como em dia"); sem a entrada, falha dizendo
  por quê, como os outros;
- a versão do instalador que você envia (ou baixa) serve só para identificar o arquivo e a
  aprovação: use a do site do fabricante ou a data (`2026.11.24`).

O PJeOffice Pro, por exemplo: instalador próprio, tipo `inno` (o registro mostra "Inno Setup"),
nome no inventário `PJeOffice Pro` (igual), fabricante `Conselho Nacional de Justiça - CNJ`. No
manifesto, o campo é `install.no_version`.

## Programas que só instalam no perfil do usuário (pela Central)

Alguns instaladores só instalam no perfil de quem os roda (o winget diz `Scope: user`; o
Canva, vários programas Electron, ferramentas que vão para `%LOCALAPPDATA%`). O agente roda
como SYSTEM: instalado por ele, o programa iria para o perfil do SYSTEM, onde ninguém o vê.
Duas saídas:

1. **Instalar para todos**, quando o instalador aceita (os NSIS do Electron: `/S /allusers`):
   argumentos no programa, como em "Incluir programas pelo painel" (passo 3). É o melhor: o
   programa fica na máquina, e campanhas, Padronização e o aviso de versão nova valem.
2. **No perfil do usuário, pela Central**: em Incluir programa (ou Editar), marque **Instala
   no perfil do usuário, só pela Central de software**. A busca do winget já marca quando o
   instalador é só por usuário e não é um NSIS (para o NSIS ela põe o `/S /allusers`; se ele
   não instalar para todos, tire os argumentos e marque a opção). Daí:
   - o **Baixar** pega o instalador de escopo usuário do winget (o de máquina não serve);
   - em Configuração › Autoatendimento, **ofereça** (instalar e/ou atualizar, grupos), como os
     outros;
   - na Central, o programa aparece com "só no seu usuário". A loja olha as instalações **do
     perfil de quem está vendo** (pelo SID do usuário): não instalado nele, "Instalar";
     instalado numa versão abaixo da aprovada, "Atualizar"; na aprovada, "Em dia". O Canva de
     outra pessoa da mesma máquina não conta;
   - o pedido vira o job de sempre, com o usuário: o agente acha a **sessão dele** (a ativa
     antes da desconectada), copia o instalador conferido (SHA-256 e assinatura, como sempre)
     para uma pasta dentro da pasta de dados do agente que só SYSTEM, os Administradores e esse
     usuário leem, e o roda **como ele**, com o token da sessão (sem administrador) e o ambiente
     dele. O programa aberto que conta é o da sessão dele;
   - o job conclui quando o inventário mostra o programa **no perfil dele**, na versão do job.

   O usuário tem de estar conectado: sem ele, o job volta adiado ("não está conectado nesta
   máquina; peça de novo pela Central"). Instalador que pede administrador não é por usuário:
   o job falha dizendo isso (desmarque a opção). Não há log do msiexec nem do Inno nesse caso
   (o usuário não escreve na pasta de logs do agente). **Campanhas e a Padronização deixam o
   programa de fora** (o plano mostra "instala no perfil de cada usuário: só pela Central"), e
   o "remover antes" e a regularização não combinam com a opção. Só vai para agentes que
   anunciam `instalar-usuario-v1`; nos outros, a Central mostra o programa indisponível
   ("aguarde a atualização do agente"). Pedido aprovado pela TI (oferta com aprovação) vai sem
   o SID: o agente acha a sessão pela conta. No manifesto, o campo é `install.per_user`.

## Instaladores próprios e atalho na área de trabalho

Um programa que **não está no winget** (o IRPF da Receita, um sistema interno, um cliente que o
fornecedor manda por e-mail) entra com o **instalador próprio**: o arquivo `.msi` ou `.exe` que
você tem. Em **Patch › Programas de terceiros › Incluir programa**, aba **Instalador próprio**:

1. **Nome** (vira o identificador: "IRPF 2026" → `irpf-2026`), **nome no inventário** (como
   aparece em Programas e Recursos; "começa com" quando o nome traz mais coisa), fabricante
   (opcional), **tipo do instalador** (`msi`; `nullsoft` e `inno`, que têm a instalação
   silenciosa padrão; ou `exe`, que pede os argumentos do fabricante), assinatura e processos,
   como num programa do winget.
2. **Atalho na área de trabalho de todos os usuários** (opcional): o caminho do executável
   depois de instalado (`C:\Arquivos de Programas RFB\IRPF2026\irpf.exe`, ou começando por
   `%ProgramFiles%`, `%ProgramFiles(x86)%`, `%ProgramData%`…), o nome do atalho (vazio: o do
   programa) e o ícone (vazio: o do executável; ou um `.ico`, `.exe` ou `.dll` já instalado,
   com `,N` para escolher o ícone de dentro do arquivo). O atalho vale também para os
   programas do winget: é o mesmo campo no formulário deles.
3. **Salvar** e abrir o programa. Em **Enviar instalador**: a **versão** (a mesma que aparece em
   Programas e Recursos depois de instalar: é por ela que o patchd sabe quem está em dia), a
   arquitetura, os argumentos da instalação silenciosa e o arquivo (até 2 GiB). Com **Aprovar**
   marcado, a versão já vale para a Central de software, a Padronização e as campanhas.
4. Em Configuração › Autoatendimento, **oferecer** (instalar, atualizar, grupos).

**Versão nova** (a atualização do IRPF de cada ano, que não está no winget): envie o instalador
novo na página do programa, com a versão nova e **Substituir** marcado. As versões anteriores
perdem a aprovação e o instalador sai do servidor; quem tem a versão antiga instalada passa a
"desatualizado" e é atualizado pela campanha ou pela Central. Uma versão anterior com job em
aberto ou campanha não encerrada fica (já sem aprovação) até eles acabarem; exclua-a depois. A
versão de referência do programa é a do instalador mais novo guardado. Na auditoria:
`terceiros.enviar`, e `terceiros.aprovar`, `terceiros.revogar`, `terceiros.excluir` de cada
versão. Um IRPF de outro ano é outro programa (outro nome no inventário e outra pasta): inclua
"IRPF 2027" quando ele sair.

O mesmo envio pela linha de comando, no servidor, para um arquivo muito grande:

```sh
patchd-server package upload -app irpf-2026 -version 1.1 -file IRPF2026Win64v1.1.exe -args "-q"
patchd-server package approve -app irpf-2026 -version 1.1
```

**Segurança.** O arquivo vai para o mesmo cache dos instaladores do winget, com o SHA-256 no
nome; o job leva o SHA-256 e o tamanho, assinados pela chave de jobs, e o agente confere os dois
e a assinatura (a organização exigida na regra) antes de executar. Os argumentos passam pela
mesma lista dos outros instaladores (sem aspas, caminhos ou propriedades que tragam outro
arquivo). O painel confere o tipo pelo conteúdo (um `.msi` de verdade, um executável do
Windows). Numa máquina com a lista própria de assinantes (`-allowed-signers`), um instalador sem
assinatura daquela lista é recusado, como qualquer outro.

**O atalho.** O servidor manda a lista de atalhos em cada check-in, e o agente do Windows, como
SYSTEM, mantém os arquivos em `C:\Users\Public\Desktop` (a área de trabalho de todos os
usuários): cria o atalho quando o executável existe (logo depois da instalação, pelo patchd ou
não), refaz quando você muda o nome, o caminho ou o ícone, e apaga o que criou quando o
executável some (o programa foi desinstalado) ou a regra deixa de pedir. Um atalho com o mesmo
nome que o próprio instalador criou é trocado pelo da regra; um que alguém alterou depois que o
patchd criou não é apagado. O atalho só aponta para um `.exe` que já está no disco, sem
argumentos, com a pasta de trabalho na pasta dele: nada é baixado nem executado. Agentes
anteriores ignoram a lista. O resultado fica no log do agente ("atalho na área de trabalho
pública").

### Falha do msiexec (1603 e outros)

O 1603 é o "erro fatal" genérico do Windows Installer: o motivo está no log verboso do job
(`C:\ProgramData\patchd\logs\instalar-job-N.log`). O agente lê o fim desse log e põe no
detalhe do job, depois de "no log:", até três linhas: as mensagens de erro do Windows
Installer ("Error 1722.", "Product: … -- Error 1708"), a ação personalizada que falhou
("CustomAction … returned actual error code") e a ação que parou a instalação ("Return value
3"). Causas comuns: uma versão mais nova (ou a mesma, de outro pacote) já instalada, uma
ação personalizada do fabricante que exige parâmetros (o GlobalProtect, por exemplo, pede o
`PORTAL=` em algumas versões), reinício pendente ou outro instalador em andamento. A Central
de software mostra o detalhe inteiro, sem cortar.

**O MSI original não está mais no disco.** Um caso comum de 1603 na atualização: o log mostra
`SOURCEDIR ==> <pasta>`, `Note: 1: 2203 2: <pasta>\programa.msi 3: -2147287038`,
`SECREPAIR: Error determining package source type` e uma ação que devolve "Return value 3".
O Windows Installer quer o MSI de onde a versão de agora foi instalada (uma pasta temporária,
um compartilhamento, uma cópia apagada) para atualizar por cima, e não acha. A saída é
**remover a versão instalada antes de instalar a nova**: no **Editar programa**, marque
"Remover a versão instalada antes de instalar a nova" (a busca do winget já marca quando o
fabricante declara `uninstallPrevious`). A atualização passa a remover em silêncio (como a
regularização: `msiexec /x` com o ProductCode, o `QuietUninstallString` ou o Inno), esperar a
entrada sair e só então instalar; a Central avisa que o programa some por alguns minutos.
Precisa do agente que remove (`regularizar-v1`) e da desinstalação silenciosa registrada; sem
eles, vai por cima, com o motivo na página da máquina. Programas de VPN (o GlobalProtect):
no meio do job a VPN cai; o agente segue sozinho e manda o resultado quando voltar a conexão,
mas faça o piloto numa máquina na rede local.

### Instalador que instala só para o usuário

O agente roda os instaladores como SYSTEM. Instaladores que por padrão instalam **para o
usuário** (os de programas feitos em Electron, como o Assistente Desktop BirdID, e outros
NSIS) instalam então no perfil do SYSTEM: o código de saída é 0, mas o programa não aparece
para ninguém, nem no inventário, e o job falha com "não mostra o programa instalado para a
máquina toda", dizendo o motivo. Nos argumentos da instalação silenciosa, peça a instalação
para todos os usuários: no instalador Electron (electron-builder), `/S /allusers`; nos
outros, o que o fabricante documenta. A instalação que ficou no perfil do SYSTEM
(`C:\Windows\System32\config\systemprofile\AppData\Local\Programs\…`) não atrapalha;
dá para tirar rodando o desinstalador dela como administrador.

## Regularizar instalações de terceiros

Um programa instalado **de outro jeito** que o instalador aprovado não atualiza aparece na
página da máquina e na Central como "nenhuma versão aprovada para esta instalação" (o Chrome
instalado pelo `.exe`, e o aprovado é o MSI corporativo) ou "bundle" (o PowerShell 7 instalado
pelo pacote do winget, e o aprovado é o MSI). Por padrão o patchd não mexe: um instalador de
outro tipo por cima pode deixar duas entradas em Programas e Recursos.

Com o parâmetro **Configuração › Parâmetros › Agentes › Regularizar instalações de terceiros**
ligado, a atualização **troca a instalação** pelo instalador aprovado, para todos os programas
com regra de instalação (desligado, a página da máquina mostra, ao lado do programa que ele
resolveria, o link "trocar pelo instalador aprovado: ligar a regularização", que leva ao
campo):

- **Só para frente.** Regulariza só quando o aprovado é mais novo que o instalado; com o
  instalado igual ou mais novo, fica "em dia" até a próxima versão aprovada. Nunca rebaixa.
- **Por cima**, quando a regra diz que o instalador novo assume a instalação antiga (`"regularize":
  "over"`; hoje, o Chrome: o MSI corporativo absorve o do `.exe`; e o Acrobat de 64 bits: instalado,
  ele aparece sempre como MSI, e o `.exe` da Adobe é o invólucro desse mesmo MSI). O job é uma
  atualização comum: se o instalador novo falha, a instalação antiga continua lá.
- **Remove e instala**, nos outros: o agente baixa e confere o instalador aprovado (SHA-256 e
  assinatura), remove a instalação antiga **em silêncio** — `msiexec /x` com o ProductCode, o
  `QuietUninstallString` que o fabricante registrou, ou o desinstalador do Inno Setup com
  `/VERYSILENT` —, espera a entrada sair de Programas e Recursos (até 15 minutos) e só então
  instala. Se a remoção falha, nada é instalado e o job falha com o motivo (o log da remoção fica
  em `C:\ProgramData\patchd\logs\remover-job-N.log`). A instalação sem desinstalação
  silenciosa registrada fica como está, com o motivo na página da máquina.
- **Agente desta versão em diante.** A remoção é do agente novo (que anuncia `regularizar-v1`);
  com o agente anterior, a máquina mostra "atualize o agente". O inventário do agente novo traz
  como cada entrada se desinstala: espere a próxima coleta depois de atualizar.
- **Onde vale:** a Central de software (o item aparece em "atualizar", com o aviso de que a
  instalação é trocada e o programa some por alguns minutos), as campanhas, o botão da página da
  máquina e a **padronização**, que age sozinha: ligue o parâmetro, faça a campanha do grupo
  piloto, confira e só então deixe a padronização seguir.

O agente confere na hora que a entrada ainda é a mesma (o nome que o servidor viu): se outro
programa ocupou a chave, recusa. A remoção só usa as chaves de máquina do HKLM e o `msiexec` do
sistema; o desinstalador precisa ser um caminho absoluto que existe no disco. Se quem não é
administrador pode trocar esse arquivo (um programa em `C:\Programa`, com as permissões de fábrica
de `C:\`), o job volta **recusado** e diz quem pode: rodá-lo como SYSTEM daria a máquina a essa pessoa. O programa aberto
segue a mesma regra das atualizações (adia, ou fecha com aviso na campanha).

## Programas instalados e a remoção

**Inventário › Programas instalados** junta, por sistema (Windows, Linux, macOS), tudo o que o
inventário das máquinas mostra: o programa (o nome sem versão nem arquitetura), o fabricante, as
versões e quantas máquinas têm cada uma. A busca acha pelo nome ou pelo fabricante; os
componentes do sistema e as atualizações ficam escondidos até clicar em "mostrar" (no Linux, ficam os programas do
menu: [linux.md](linux.md), "Programas"). A lista é refeita a cada 10 minutos. Clicando no programa, a página dele mostra
as versões, as máquinas e, no Windows, como cada instalação sai (MSI, silenciosa do fabricante,
Inno Setup, ou "sem desinstalação silenciosa").

**CSV.** O botão **CSV** da lista baixa todos os programas do sistema da aba, com a mesma busca
e o mesmo "mostrar os do sistema" da tela, sem páginas: um programa por linha, com as
instalações, todas as versões (e quantas de cada), as instalações por usuário, os nomes exatos do
inventário e, no Windows, quantas têm desinstalação silenciosa. Na página do programa, o **CSV**
das máquinas traz uma linha por instalação: a máquina, a versão, o escopo, o usuário (na
instalação por usuário) e, no Windows, como sai, se o patchd remove, o ProductCode e a chave do
registro. Os arquivos saem como os outros do painel (UTF-8 com BOM, separados por `;`, para o
Excel) e cada exportação fica na auditoria (`exportar.csv`).

**Remover de uma máquina.** O administrador (com a chave de jobs no servidor) vê **Remover**
ao lado da instalação, na página do programa e na aba Software da máquina. O job `desinstalar`
roda o desinstalador do próprio programa, sem nada na tela, do mesmo jeito da regularização:
`msiexec /x` com o ProductCode, o `QuietUninstallString` registrado ou o Inno Setup com
`/VERYSILENT`. O agente confere antes que a entrada ainda é a do pedido (o nome) e o job só
conclui quando o inventário seguinte não mostra mais a entrada. O log fica em
`C:\ProgramData\patchd\logs\remover-job-N.log`; o pedido fica na auditoria
(`programa.remover`). Limites:

- no **Windows**, só instalação **para a máquina toda** (HKLM); a instalação por usuário e a
  sem desinstalação silenciosa aparecem sem o botão, com o motivo;
- no **Linux**, só pela **aba Software da máquina** (veja abaixo);
- no **Mac**, o que está na pasta Aplicativos e não é da Apple ([docs/macos.md](macos.md));
- só o **agente desta versão em diante** (anuncia `desinstalar-v1`): com o anterior, a página
  mostra "atualize o agente" (`./deploy/atualizar.sh` e `./deploy/agente.sh`, e espere os
  agentes se atualizarem).

**Remover um pacote no Linux.** Na aba Software de uma máquina Linux, cada pacote do dpkg ou do
rpm tem o **Remover**. O agente remove só aquele pacote, com o cuidado de não levar nada junto:

- no Debian/Ubuntu, confere no `dpkg-query` que o pacote está instalado por inteiro, não é
  *Essential* nem de prioridade *required*/*important*, não está retido (`apt-mark hold`), não
  está em mais de uma arquitetura e que a versão instalada é a do pedido; simula
  `apt-get -s remove` e **recusa se outro pacote sairia junto**; só então roda
  `dpkg --remove` (que também se recusa se algum pacote instalado depender dele, mesmo que algo
  tenha sido instalado depois da simulação; não `purge`: a configuração fica). Com o dpkg
  ocupado por outra instalação, o job falha e é só pedir de novo;
- no Fedora/RHEL, confere com `rpm -q` a versão (e recusa o multilib, como x86_64 e i686 juntos),
  testa `rpm -e --test` (recusa se algum pacote depende dele) e roda `rpm -e`;
- o servidor e o agente recusam os pacotes do próprio sistema: o kernel e os metapacotes dele
  (tudo que começa com `linux-`), systemd, glibc, o gerenciador de pacotes, sudo,
  openssh-server, a rede (NetworkManager, netplan, wpasupplicant), o login e o domínio (PAM,
  sssd, realmd, winbind), a tela de login (gdm, lightdm, sddm), o carregador de boot, o próprio
  patchd e afins.

A remoção roda numa unidade passageira do systemd (`patchd-job-N`), como as atualizações, e o
job só conclui quando o inventário seguinte não mostra mais o pacote. Sem campanha nem
duplicados no Linux, por ora: é uma remoção por vez, de propósito.

**Campanha de remoção** (a estratégia para o parque todo). No fim da página do programa
(Windows ou macOS), o cartão **Campanha de remoção** monta a campanha: as versões a remover (todas
marcadas valem também para as versões que aparecerem depois), os prédios e andares do escopo
(com piloto opcional), os reenvios, a observação e quando (horário fixo de madrugada, a janela
de cada prédio ou já, com prazo). **Conferir** mostra, por etapa, quantas máquinas têm o programa e
quantas o patchd consegue remover; nada é criado antes de **Criar campanha**. Daí em diante é uma
campanha como as outras (Campanhas): o grupo seguinte só recebe quando o atual termina sem falha e
a observação passa; a falha pausa (ou reenvia, se escolheu reenvios). Cada máquina recebe o job
na hora em que o grupo dela é liberado, pelo inventário de então; as que não têm o programa, as
de instalação por usuário, as sem desinstalação silenciosa e as de agente antigo ficam de fora,
com o motivo nas notas do grupo. Sugestão: piloto com a observação de 24 h; conferido, os
outros grupos.

**Programas duplicados.** **Inventário › Programas duplicados** mostra, por sistema, os programas
instalados mais de uma vez na mesma máquina: o mesmo programa (o nome sem a versão, como em
Programas instalados), do mesmo fabricante e da mesma arquitetura. O x64 e o x86 de um programa
não contam (convivem de propósito, como os Visual C++ Redistributable); quando a arquitetura do
nome ("(64-bit)") difere da do registro, a coluna mostra as duas. Componentes do sistema e
atualizações ficam de fora. A lista é do inventário atual de cada máquina, refeita a cada 10
minutos (e logo depois de um pedido de remoção), com a busca pelo nome ou fabricante e as
combinações de versões mais comuns.

Na página do programa duplicado, cada máquina mostra o que **fica** (a instalação para a máquina
toda de versão mais nova; empatando, a de instalação mais recente) e o que **sai**. Uma instalação
a mais fica, com o motivo ao lado, quando:

- é **por usuário** (o patchd só remove a instalação para a máquina toda);
- não tem **desinstalação silenciosa** (MSI, `QuietUninstallString` ou Inno Setup);
- a máquina não tem instalação para a máquina toda para ficar no lugar;
- o agente é **anterior** à remoção (não anuncia `desinstalar-v1`);
- já há uma **remoção pedida** para ela, aguardando a máquina.

O administrador (com a chave de jobs no servidor) tem dois botões, no **Windows** e no **macOS**:

- **Remover as marcadas desta página**: as instalações removíveis vêm marcadas; desmarque o que
  deve ficar;
- **Remover as N instalação(ões) antiga(s) em todas as máquinas**: todas as removíveis, em todas as
  páginas. O servidor refaz a lista na hora e só segue se a contagem for a mesma da página (se o
  parque mudou, pede para conferir de novo).

Cada remoção é um job `desinstalar` por instalação, o mesmo do botão **Remover** (o agente confere
o nome antes e o job só conclui quando o inventário não mostra mais a entrada), até 2000 por
pedido. As máquinas indisponíveis ficam de fora e aparecem na contagem do aviso. O pedido fica na
auditoria (`programa.remover_duplicados`), com quantas remoções foram pedidas. Cuidado com o que
convive em versões diferentes de propósito (runtimes do .NET, do Java, do Python, SDKs): confira
na página antes de remover.

Em Programas instalados e nos duplicados, o "Update N" do nome também sai da chave: "Java 8
Update 351 (64-bit)" e "Java 8 Update 401" são o mesmo programa, "Java 8".

## Programas de terceiros no Mac, pelo Installomator

No macOS, o patchd instala e atualiza programas de terceiros pelo **Installomator**
(<https://github.com/Installomator/Installomator>, licença Apache 2.0), o script que a comunidade
de administradores de Mac mantém: um rótulo por programa (`googlechromepkg`, `firefoxpkg_intl`,
`visualstudiocode`), que baixa a versão mais nova **do próprio fabricante**, confere o **Team ID**
da assinatura da Apple e instala.

- **A regra.** No manifesto, a regra do macOS ganha `"install": {"installomator": "<rótulo>"}`. O
  manifesto embutido já traz os programas da [tabela](macos.md#programas-dos-macs), cada um
  conferido num Mac. Os outros entram pelo painel ([Incluir outro programa](macos.md#incluir-outro-programa))
  ou pelo manifesto local (`PATCHD_THIRDPARTY_MANIFEST`), com o rótulo da lista do Installomator. A
  versão do fabricante vem do Homebrew
  (`"source": {"type": "homebrew", "id": "<cask>"}`). Se o aplicativo mostra só o começo dela (o Word
  diz 16.118, e o Homebrew, 16.118.26121439), acrescente `"parts": 2`: sem isso, o programa mais novo
  contaria como desatualizado para sempre.
- **O script.** O patchd fixa a versão (hoje a **10.10**, de 12/11/2026) e o SHA-256 dela. O
  `catalog sync -source terceiros` baixa o `Installomator.sh` da tag no GitHub e só guarda em
  `PATCHD_CONTENT_DIR/pacotes/<sha256>.sh` se o hash for o fixado; os agentes baixam de lá, com a
  credencial da máquina, e conferem o SHA-256 e o tamanho do job assinado antes de rodar. Para
  trocar de versão sem recompilar: `PATCHD_INSTALLOMATOR_VERSION` e `PATCHD_INSTALLOMATOR_SHA256`
  (as duas), depois de ler o que mudou; um espelho interno do GitHub entra por
  `PATCHD_INSTALLOMATOR_URL`. Sem acesso ao GitHub, copie o arquivo para a pasta de pacotes com o
  nome `<sha256>.sh`: o servidor confere o conteúdo, não o nome.
- **Como o agente roda.** Como root, com o rótulo e sempre as mesmas opções: `NOTIFY=silent` (sem
  aviso na tela), `BLOCKING_PROCESS_ACTION=silent_fail` (com o programa aberto, não fecha nada:
  o job volta **adiado**, e a campanha tenta de novo quando ele fechar, como no Windows),
  `updateTool=` (não usa a ferramenta de atualização do fabricante, que ignora o programa aberto) e
  `REOPEN=no`. Apresentação e chamada com vídeo, quem confere é o agente, pelo `pmset`: também adiado,
  por até 4 horas. A conferência do próprio Installomator (`INTERRUPT_DND`) fica desligada, porque conta
  até um serviço sem janela que segure a tela acesa, e adiaria para sempre. A saída inteira fica em
  `logs/installomator-job-N.log` na pasta de dados do agente. Só vai a Macs cujo agente anuncia
  `installomator-v1`; os anteriores aparecem como "agente do Mac sem o Installomator".
- **A versão.** O Installomator instala sempre a mais nova do fabricante; a versão do job é a
  **aprovada**, e o servidor só dá o job por concluído se o inventário de depois mostrar essa versão
  ou uma mais nova. Aprova-se em Computadores › Macs › **Programas**, sem instalador guardado, só para
  os Macs; a aprovação do Windows vale também para eles, sem passar da versão que o fabricante
  publicou para o Mac. Pela linha de comando:
  `patchd-server package approve -app <id>/macos -version <versão>`.
- **Onde pedir.** Em Macs › Programas, na página da máquina (aba Pendências, cartão "Atualização pelo
  patchd", um botão por programa) e nas campanhas de terceiros: numa campanha, os Macs do grupo
  recebem o job do Installomator e os Windows o instalador guardado. Se o servidor guarda
  instaladores do programa para o Windows, mas não o desta versão, a campanha pausa e pede para
  baixá-lo, em vez de pular os Windows; se não guarda nenhum, ela anda só pelos Macs. Na campanha de
  todos os programas, os Macs não esperam pelo instalador do Windows: vão pela aprovação deles.
- **Códigos do Installomator** no detalhe do job: rótulo desconhecido (1) e App Store (23) =
  recusado; programa aberto (10, 11, 12) e o GitHub sem responder a versão (14: ele limita os pedidos
  por hora de cada rede) = adiado; download do fabricante (2, 77) = falhou sem instalar; Team ID
  diferente (5) = falhou, e vale olhar o log: o arquivo do fabricante não é o esperado.
- **Limites.** O patchd não fecha à força um programa no Mac (veja [Programa
  aberto](#programa-aberto-na-instalação-de-terceiros)) e não atualiza apps da App Store. Conferido num
  Mac do CI com a proteção de integridade (SIP) desligada; comece por um Mac piloto antes de levar ao
  parque.

## Aprovação em lote e filtros em Patch

**Aprovar já manda instalar.** Cada computador que precisa recebe no contato seguinte, ou na janela do prédio; a conferência
pergunta, e desmarcar **Entregar já** só aprova. O que vai, quando e a quem não vai está em
[entrega-automatica.md](entrega-automatica.md).

**Sistema operacional.** A lista tem duas visões: **por item** (cada pacote ou CVE) e **por
correção** (`?ver=correcao`): no Windows, as CVEs de um mesmo KB viram uma linha; no macOS, a
versão do sistema; no Linux, o pacote fonte na versão que corrige. A linha diz quantos itens
a correção resolve, a maior severidade, se alguma é explorada, em quantos sistemas e a
aprovação (aprovada, parcial ou aguardando). Filtros nas duas visões: sistema (Windows,
Linux, macOS), severidade mínima, busca e itens por página (25, 50, 100 ou 200).

Marque as linhas e **Conferir marcadas**, ou **Conferir todas as N aguardando** do filtro. A
conferência mostra o que será aprovado e nada é gravado antes do segundo clique; na visão por
correção, aprovar a correção aprova todas as CVEs aguardando dela. **Todos do filtro não tem
limite** (um parque de 2.000 máquinas com 10.000 pendências aprova tudo num lote): a
conferência mostra o resumo e as primeiras 200 linhas, e leva a impressão digital (SHA-256) da
lista, não a lista. No clique, o servidor refaz o filtro e só aprova se a lista for a mesma;
se mudou (chegou uma avaliação nova, ou alguém aprovou parte), mostra a conferência de novo.
As marcadas à mão vão até 200 por vez (o tamanho da página). O banco grava o lote numa
instrução só. Auditoria: `patch.aprovar_lote`.

**Terceiros.** A lista ganha a coluna **Instalador** (aguardando a versão guardada mais nova,
aprovado, nada guardado, ou "o patchd não instala" para programa sem regra de instalação), o
contador "Instaladores aguardando aprovação", o filtro por essa situação, a busca por nome e
os itens por página. O admin marca os programas (ou leva todos os aguardando do filtro) e,
depois da conferência, aprova **a versão guardada mais nova** de cada um, com uma observação
para todas. O servidor confere de novo no clique: versão já aprovada por outra pessoa,
excluída ou de programa que saiu do parque fica de fora, com a contagem na mensagem. Cada
versão aprovada vai para a auditoria como `terceiros.aprovar`, como a aprovação na página do
programa. Quem tem uma versão mais antiga recebe sozinho; para ir aos poucos, desmarque **Entregar já** e use a
campanha "Todos os programas de terceiros aprovados".

**O aviso de versão nova.** Um programa com instalador guardado ganha o aviso quando há o que
fazer: **para baixar** (a versão de referência, a que o catálogo de terceiros acompanha, é mais
nova que a guardada mais nova) ou **para aprovar** (a guardada mais nova não está aprovada). O
aviso aparece:

- no menu, o número ao lado de **Terceiros** (os programas com uma das duas coisas; refeito a
  cada 20 segundos);
- na lista de terceiros, o indicador **Versões novas para baixar** (ao lado do "aguardando
  aprovação"), o aviso no topo com os dois números e, na coluna Instalador, a marca **baixar
  X** que leva aos instaladores do programa; o filtro "Versão nova para baixar"
  (`?instalador=baixar`);
- na página do programa, "Versão nova para baixar: a de referência é …, e a guardada mais nova
  é …", no cartão Instaladores guardados;
- em **Patch › Visão geral**, em "O que pede atenção".

Programa sem nada guardado (o do manifesto que você não usa) e o instalador próprio (a
referência é o próprio envio) não avisam; versão que não se compara (escrita de outro jeito
que a de referência) também não. Com **Baixar sozinho cada versão nova** na Fonte do
instalador, o "para baixar" some sozinho quando o servidor baixa, e fica o "para aprovar".

### MSI que já estava instalado (o msiexec "não fez nada")

O msiexec sai com 0 sem trocar arquivo nenhum quando **o mesmo MSI (o mesmo ProductCode) já
está instalado** na máquina: o log diz "Product registered: entering maintenance mode" e
"Configuration completed successfully" (em português, "O Windows Installer reconfigurou o
produto"). É o caso do MSI corporativo do Chrome baixado pelo link fixo
(`googlechromestandaloneenterprise64.msi`, também o do pacote do Chocolatey): o Google troca o
arquivo do link, e o que o servidor guardou é o mesmo que a máquina já recebeu antes, enquanto o
próprio Chrome se atualizou sozinho por cima. O resultado do job passa a dizer "o msiexec não
instalou nada: este MSI (o mesmo ProductCode) já estava instalado", e o servidor julga pelo
inventário como sempre. O que fazer: baixar a versão nova (o Baixar de novo, com o link fixo já
trocado pelo Google, ou a fonte do fabricante com a versão no link) e aprovar; o mesmo arquivo de
novo nunca atualiza. O MSI do Chrome também se registra no Windows com uma versão própria, que
pode não ser a do Chrome que está na pasta (o log mostra as duas: a `ProductVersion` e a pasta
em `UNINSTALLCMDLINE`).

### Prazo da instalação e a fila do Windows Installer

- **Prazo:** o agente dá 60 minutos a cada instalador, e 90 aos de 200 MB ou mais (o MSI do
  LibreOffice tem uns 350 MB; a atualização remove a versão antiga e instala a nova, e numa
  máquina com HD e antivírus passa de 30 min). Passado o prazo, o agente encerra o instalador e o
  job falha com "prazo de … esgotado"; o estado da máquina fica por conferir no próximo
  inventário (o serviço do Windows Installer pode ter terminado ou desfeito depois).
- **Log:** a falha por prazo também diz onde está o log do instalador na máquina
  (`C:\ProgramData\patchd\logs\instalar-job-N.log`, do msiexec e do Inno); o fim dele mostra onde
  parou.
- **Limpeza dos logs do agente:** os `instalar-job-N.log` e `remover-job-N.log` ficam 30 dias e no máximo os 50 mais
  novos (a limpeza roda no começo de cada job de instalação); o `agent.log` gira em 10 MB e
  guarda 3 anteriores; o `update.log` (troca de versão) e, no macOS, o `stderr.log` do launchd
  viram `.1` ao passar de 1 MB. As pastas temporárias dos instaladores saem depois de 7 dias.
- **Outra instalação MSI em andamento** (o Windows Installer roda uma por vez: outro job, o
  Windows Update, alguém na máquina): o agente confere antes de baixar e de novo antes de
  executar. Ocupado, o job volta **adiado** na hora ("tente de novo depois"), como com o programa
  aberto, e a campanha tenta de novo mais tarde; antes, ele esperava o prazo inteiro na fila.
- Vale para os agentes desta versão em diante (é o agente quem decide); os mais antigos seguem
  com 30 minutos e sem a conferência até serem atualizados.

### Acrobat Reader e Python 3.14

Os dois programas "feed" do Windows que o patchd só apontava passam a ter regra de instalação:

- **Adobe Acrobat Reader (64-bit)**, pelo `Adobe.Acrobat.Reader.64-bit` do winget (exe,
  silencioso `-sfx_nu /sAll /rs /msi`, assinatura exigida: Adobe Inc.). O 64-bit é o aplicativo
  unificado da Adobe: Reader e Acrobat Pro aparecem com o mesmo nome e o mesmo produto MSI. **Antes
  de aprovar para o parque, confira no prédio piloto com uma máquina que tenha o Pro** (licença e
  versão depois da atualização). Instalado, o Acrobat aparece sempre como MSI (o `.exe` da Adobe
  instala o MSI dele), então ele cai na regularização: a regra pede **por cima** (`"regularize":
  "over"`), sem remover a instalação de agora. Antes, a regularização removia o Acrobat e só então
  instalava; quando o instalador novo falhava (1603), a máquina ficava sem Acrobat.
- **Python 3.14**, pelo `Python.Python.3.14` (burn, para a máquina: `InstallAllUsers=1`,
  assinatura: Python Software Foundation). O Python do Windows é um bundle (WiX Burn): o plano
  atualiza o bundle com o bundle novo da mesma arquitetura, que sai do nome ("(64-bit)",
  "(32-bit)"). Um de 32 bits precisa do instalador x86 (`package fetch -app python-3.14 -arch
  x86`); instalação por usuário fica com o usuário.

Os nomes de processo que impedem a instalação (Acrobat.exe e AcroRd32.exe; python.exe e
pythonw.exe) não foram medidos em laboratório, como os dos outros programas: confirme no piloto.

### Linhas do Python, do Node.js e do Temurin

Programas com várias linhas mantidas ao mesmo tempo têm um pacote do winget por linha, e o
patchd tem uma regra de instalação para cada uma:

| Regra | Pacote do winget | Reconhece | Assinatura |
|---|---|---|---|
| `python-3.13`, `python-3.12`, `python-3.11` | `Python.Python.3.13` (e .12, .11) | "Python 3.13.x (64-bit)" e "(32-bit)", como a 3.14 | Python Software Foundation |
| `nodejs-22` | `OpenJS.NodeJS.22` (wix) | "Node.js" de 64 bits com a versão 22.x | OpenJS Foundation |
| `temurin-8-jre` … `temurin-25-jdk` | `EclipseAdoptium.Temurin.<linha>.<JRE ou JDK>` (wix) | "Eclipse Temurin JRE/JDK with Hotspot <linha>… (x64)" | Eclipse Foundation |

- O que não tem regra própria continua na regra geral do programa, que só aponta a mais nova da
  linha (endoflife.date): as outras linhas do Python e do Node.js, o Node.js e o Temurin de 32
  bits (o MSI de 64 bits instalaria outro produto ao lado) e as instalações de agentes que não
  informam a arquitetura.
- **Python 3.12 e 3.11**: a python.org só publica correções em código-fonte para essas linhas; a
  referência é o último instalador do Windows (3.12.10 e 3.11.9). A 3.10 e as anteriores estão
  fora de suporte e ficam na regra geral.
- **Node.js**: o nome é o mesmo em todas as linhas; a regra separa pela versão
  (`version_match`) e pela arquitetura (`arch`). A linha 24 não tem pacote próprio no winget.
- **Temurin**: o winget pede `ADDLOCAL=ALL`, que ligaria JAVA_HOME e as chaves do Java da Oracle
  em quem não tinha. A regra troca pelos argumentos dela (`"arguments": "/quiet /norestart"`): o
  MSI novo atualiza o da mesma linha e mantém os recursos que a máquina já tinha. Com `java.exe` ou
  `javaw.exe` aberto, a instalação espera (ou fecha com aviso, pela opção da campanha).
- As assinaturas foram conferidas nos MSI publicados (Node.js 22.23.5 e Temurin 8u512). Os nomes
  de processo e a atualização no lugar ainda pedem o piloto.

O caminho é o de sempre: na página de cada linha, **Baixar**, **Aprovar** e a campanha.

**Fora de suporte** (Visual C++ 2008 a 2013, Access Database Engine 2010, SQL Server 2012
Native Client): não existe versão mais nova em fonte nenhuma; o fabricante encerrou o produto.
As versões instaladas já são, em geral, as últimas publicadas. O que resolve é tirar onde nenhum
programa depende deles (o patchd não desinstala) ou aceitar o risco onde um sistema legado precisa.

## Localização do patrimônio (Aula 23.6)

**Configuração › Patrimônio** recebe o CSV que o sistema de patrimônio exporta, com o cabeçalho
`DEPREDIO,DESALA,UO,TOMBO,DEBEM,DESUBGRUPOBEM` (as colunas em qualquer ordem; só `TOMBO` é
obrigatória). Vale vírgula ou ponto e vírgula, UTF-8 com ou sem BOM, ou Windows-1252 (o "CSV" do
Excel no Windows). Até 20 MB.

- **Ligação pelo nome**: cada sequência de dígitos do nome da máquina, sem os zeros à esquerda,
  é comparada com o tombo, também sem os zeros. `EQ077001` é o tombo `77001`; o prefixo e o
  sufixo variam à vontade. Conta a sequência **inteira**: o tombo `1234` não liga `PC112345`.
  O nome que o Windows inventa na instalação (`DESKTOP-4F7G2H1`, `LAPTOP-…`, `WIN-…`) não liga:
  os dígitos dele são acaso (o `4` ligaria ao tombo 4 e levaria a máquina ao prédio daquele bem).
  No Mac, o `-2` que o macOS põe depois do modelo quando o nome se repete na rede
  (`Anas-MacBook-Pro-2`) também não conta.
- **Substituição**: cada envio troca a localização inteira, numa transação só. O tombo que saiu
  do arquivo some da tabela. Um arquivo sem nenhum tombo válido é recusado e não muda nada.
- **Tombo repetido** no arquivo: vale a última linha. Linhas sem tombo numérico ficam de fora; a
  tela mostra quantas e os números das primeiras.
- **Inventário**: as colunas Tombo e Local (prédio e sala; passe o mouse para ver UO, bem e
  subgrupo), o filtro de prédio, a busca por tombo, local ou descrição do bem, e as colunas
  `tombo,predio,sala,uo,bem,subgrupo_bem` no CSV.
- A aba lista as máquinas do inventário que não acharam tombo (o nome sem número, ou um número
  fora do arquivo) e as últimas importações. Cada envio fica na auditoria como
  `patrimonio.importar`; só o perfil admin envia.

## Filtro por faixa de IP ou prédio

- No **Inventário**, a busca com o campo **IP** (ou em todos os campos) aceita uma faixa:
  `10.1.2.0/24`, `10.1.2.10-10.1.2.50`, `10.1.2.10-50` (o fim muda só o último número) ou
  `10.1.2.*`. A máquina entra se algum IPv4 dela (das placas no último estado, ou o endereço
  do check-in) estiver na faixa. Um IP sozinho continua a busca por texto.
- O filtro de **prédio** vem do patrimônio (Localização do patrimônio, acima). Faixa, prédio,
  status, sistema e firmware se combinam.

### Prédios e horários

A implantação é por prédio e andar, com piloto opcional e a janela de manutenção de cada
prédio: veja [implantacao-por-predio.md](implantacao-por-predio.md). A página **Gerenciar ›
Prédios e horários** (`/painel/implantacao`) lista os prédios (recolhidos), com as janelas
individuais e em lote. Os andares vêm de **Configuração › Localizações** (expressão regular ou
faixa de IP, por prédio).

Os antigos **grupos de implantação** numéricos (0 a 9) foram removidos (migração 0094): não há
mais grupo na máquina, regras de prédio ou de faixa para grupos, janelas por grupo, nem
`patchd-server ring`. O que ficou no lugar de cada uso está em
[implantacao-por-predio.md](implantacao-por-predio.md#o-fim-dos-grupos-de-implantação).

## Descoberta de rede (Aula 23.7)

**Parque › Descoberta de rede** acha máquinas na rede que ainda não têm o agente, para você
instalar nelas.

1. **Cadastre as faixas** de IP a varrer: CIDR (`10.0.0.0/24`) ou intervalo
   (`10.0.0.10-60`, ou `10.0.0.10-10.0.0.60`). Até 64 faixas; cada uma no máximo um `/16`.
   Dá para ligar e desligar uma faixa sem removê-la.
2. **Varrer agora** sonda os endereços das faixas ligadas. A sondagem é **TCP** (portas 445 e
   3389 do Windows, 5986 do WinRM HTTPS e 22 do SSH) feita **pelo servidor**, sem ping — o container roda sem root e
   não abre soquete bruto, e muita máquina ignora o ping mas atende essas portas. Só alcança
   as sub-redes que a VM do servidor enxerga. A página se atualiza sozinha enquanto varre;
   cada varredura sonda no máximo 16 384 endereços (o resto fica para a próxima, marcada
   "parcial").
3. **Sem agente**: o host vivo é cruzado com o inventário pelo **IP** (os endereços que o
   agente reporta e o do check-in) e pelo **nome** (o reverse-DNS do host contra o hostname do
   inventário). O que casa some da lista; o que sobra é o que não tem agente. O IP só vale se o
   agente falou há menos de um dia, ou depois da varredura: o endereço de quem se calou pode já
   ser de outro. É a mesma regra da página [Sem o agente](cobertura.md#como-ele-decide). O
   palpite de SO sai das portas (445/3389/5986 → Windows; 22 → Linux/SSH).
4. **Configuração › Descoberta e instalação Windows** permite cadastrar uma conta
   administrativa e habilitar **Instalar automaticamente após a varredura**. Ao terminar a
   varredura, o servidor instala nas estações Windows sem agente das faixas ainda habilitadas.
   Máquinas já conhecidas no inventário e hosts Linux/SSH ficam de fora.
5. Para cada host, **Instalar** também abre o comando manual conforme o SO: **PowerShell remoto
   (WinRM)**, **GPO** e a **ferramenta que vocês já usam** para Windows, **SSH** para Linux/macOS. O nome
   do computador, ou o IP quando a rede não o diz, vai preenchido; falta o usuário administrador. O
   PsExec não está na lista porque os antivírus o acusam. O arquivo é o instalador da página do token
   (Configuração › Agente), que já leva o endereço do servidor, a CA e o token. Ele passa por uma pasta
   nova, com nome sorteado, apagada no fim: num nome fixo de `C:\Windows\Temp` ou do `/tmp`, um usuário
   da máquina poderia trocá-lo.

A cada varredura os hosts são regravados por inteiro (uma foto da rede). As faixas e as
últimas 50 varreduras ficam. Cada varredura e cada mudança de faixa entram na auditoria
(`descoberta.varrer`, `descoberta.faixa`); tudo é do perfil admin.

### Preparar a instalação automática Windows

1. Gere uma chave exclusiva para cifrar a credencial:
   `patchd-server discovery keygen -out /caminho/seguro/discovery.key`.
   O arquivo é criado com permissão 0600 e nunca sobrescrito. Configure
   `PATCHD_DISCOVERY_KEY_FILE=/caminho/seguro/discovery.key` no processo do servidor.
   Guarde a chave fora do banco e inclua-a no plano de backup; sem ela, cadastre a senha
   novamente. Não reutilize a chave de jobs ou da guarda da BIOS.
   No Compose de `deploy/`, configure no `.env`
   `PATCHD_DISCOVERY_KEY_HOST_FILE=/caminho/absoluto/discovery.key` e
   `PATCHD_DISCOVERY_KEY_FILE=/run/patchd/discovery.key`. Dê leitura do arquivo ao UID
   do servidor, como para os demais segredos do deploy, e recrie o serviço.
2. Publique uma versão contendo o agente **Windows amd64** em Configuração › Agente.
   O executável é conferido com o manifesto antes do envio, e o instalador, na estação. Precisa ser
   uma versão que saiba do `.msi`: com uma anterior, a tela diz para publicar a nova.
   Configure `PATCHD_PUBLIC_URL` com a URL HTTPS que as estações alcançam.
3. Nas estações, habilite **WinRM HTTPS na porta 5986**, com certificado cujo SAN contenha
   o IP varrido e cuja CA seja confiável no servidor. Libere o firewall apenas para o
   servidor patchd. A conta cadastrada deve poder abrir a sessão WinRM e instalar serviços
   como administrador local; permissões de domínio, restrições de UAC remoto e políticas
   locais continuam sendo respeitadas. Só cadastrar a senha não habilita WinRM.
4. Cadastre usuário e senha em Configuração › Descoberta e habilite a instalação automática.
   Senha vazia mantém a anterior; trocar de usuário exige informar a senha.
   A senha é cifrada com HPKE antes de ir ao banco, não volta ao HTML e não entra na auditoria.
5. Cadastre as faixas e clique em **Varrer agora**. A instalação acontece automaticamente
   ao final dessa varredura; isso não agenda varreduras periódicas. O histórico da página
   mostra o último resultado por IP e a auditoria registra `descoberta.credencial` e
   `descoberta.instalar`.

A transferência usa NTLM sobre HTTPS com verificação de certificado, sem opções para ignorar
TLS. O que vai para a estação é o [instalador de um arquivo só](instalar-no-windows.md), pelo stdin
cifrado da sessão WinRM, e quem instala é o próprio Windows. O comando vai às claras, sem o token:
quem olha os processos da estação lê o que ele faz.
O token é de uso único, vence em dez minutos e é revogado ao terminar a tentativa.
O instalador passa por uma pasta com ACL restrita a SYSTEM e Administradores, removida
no fim. Uma queda da conexão ou da estação pode impedir a limpeza;
o token continua sujeito à validade.

O resultado vira **instalado** quando o agente se registra no servidor. A próxima varredura cruza
o inventário e passa a mostrar **agente identificado no inventário**. Quando falha, o texto diz onde:
a conta não entrou, os três minutos acabaram, o Windows não terminou a instalação ou o agente não
chegou ao servidor em um minuto. Falhas não interrompem as outras estações.
Tentativas concorrentes para o mesmo IP são bloqueadas no banco; novas tentativas aguardam
15 minutos após falhas ou 24 horas depois de instalado. A instalação tem limite
de três minutos por estação e trinta minutos por lote; alvos ainda não tentados ficam para
uma nova varredura. Desabilitar a instalação ou uma faixa interrompe novos envios; a tentativa
em andamento pode terminar. Windows ARM64 e instalações por SMB não fazem
parte deste fluxo.

Um aviso: a varredura abre conexões TCP para toda a faixa. Avise a equipe de rede antes de
varrer sub-redes grandes, para a sondagem não ser confundida com um ataque pelo IDS/IPS.

### Vizinhos vistos pelos agentes

A descoberta acima é feita pelo servidor e só alcança as redes que a VM enxerga. Com
**Configuração › Parâmetros › Agentes › Vizinhos na rede** ligado, cada agente também manda as
máquinas que vê em volta (a tabela ARP dele, sondada em 445, 3389, 5986 e 22), e esta página
ganha o cartão **Vizinhos vistos pelos agentes**: as que ainda não têm o agente, por rede, com
os comandos de instalação. Cada rede tem **Incluir a faixa na descoberta** (para a instalação
automática pelo servidor) e **Varrer a rede** (o job `vizinhos`, que a página de cada máquina
também oferece). Detalhes em [docs/vizinhos.md](vizinhos.md).

Com os vizinhos ligados, o **Vigia da rede** (`PATCHD_VIZINHOS_VIGIA`, a cada 5 minutos de fábrica) diz quem está ligado e avisa no
canal quando um computador sem o agente liga: [Está ligado?](vizinhos.md#2b-está-ligado). Avise a equipe de rede: são pings constantes.

### Acompanhar e diagnosticar a descoberta

A página se atualiza a cada três segundos enquanto houver execução neste processo do servidor.
O cartão de acompanhamento mostra a etapa (sondagem, inventário ou instalação), o tempo
decorrido, os endereços processados, o último IP sondado e as respostas nas portas verificadas.
Na instalação, a atividade identifica o IP em processamento, falhas e intervalos de nova
tentativa. Os últimos 30 eventos ficam na memória do processo; reiniciar o servidor os apaga.
O histórico de varreduras e os resultados de instalação por IP continuam no banco.

**Zero respostas não significa varredura travada nem ausência de equipamentos.** A sondagem
usa TCP 445, 3389, 5986 e 22, sem ping. A página diferencia conexões recusadas, tempo esgotado
e falta de rota. Quando nenhum endereço responde, esse diagnóstico também fica salvo em
Últimas varreduras. Verifique o caminho da VM/contêiner do servidor até a faixa, o firewall
e se os serviços estão habilitados nas estações. Uma faixa cadastrada não cria uma rota
até aquela rede.

O aviso de chave de cifragem ausente bloqueia o cadastro da credencial e a instalação,
mas não a sondagem de rede. Configuração › Descoberta mostra as instruções da chave e os
demais requisitos. Ao terminar uma varredura, não há novas tentativas por simples passagem
do tempo: é necessário iniciar outra varredura.

## Execução de scripts remotos (Aula 23.8)

**Ferramentas avançadas › Pacotes de scripts** executa, nas máquinas do parque, um conjunto de arquivos que você sobe
no painel — como as automações do ITOM.

1. **Suba o bundle**: um ZIP com o que a execução precisa — o executável, o `.ini` e o script
   que começa. O script de entrada pode ser `.ps1`, `.bat`, `.cmd` ou `.exe` (Windows) ou
   `.sh` (Linux e macOS). Até 256 MiB; o servidor guarda o ZIP em
   `$PATCHD_CONTENT_DIR/bundles/<sha256>.zip`.
2. **Escolha por onde começa**: o seletor lista só os arquivos executáveis do ZIP. O script
   roda **na pasta onde o bundle foi extraído**, com os outros arquivos ao lado — ele os
   chama por caminho relativo (`.\agente.exe -c config.ini`, `./apoio.sh`).
3. **Argumentos e prazo**: argumentos opcionais, separados por espaço, pelas mesmas regras do
   job de terceiros (sem aspas, espaços dentro do token, caminhos ou barras invertidas). O
   prazo vai de 30 a 3600 s; passando dele, o script é interrompido e o job falha.
4. **Marque as máquinas** e execute. Sai um job por máquina; o script roda no próximo
   check-in de cada uma. Acompanhe em **Gerenciar › Execuções**: o resultado traz o código de
   saída e a saída do script (as últimas ~4000 letras).

O bundle só aparece para as máquinas do sistema dele: um ZIP só com `.ps1` não é oferecido a
Linux, e vice-versa. O agente confere de novo na máquina e recusa o que não for do sistema.

### O que protege a execução

- **O job não leva linha de comando.** Leva o SHA-256 do ZIP, o nome do arquivo de dentro
  dele por onde começar, e os argumentos conferidos — tudo dentro do payload assinado pela
  chave de jobs. O agente monta o comando e passa o arquivo e os argumentos como `argv`,
  nunca por um shell. Não há como apontar o ponto de entrada para `C:\Windows\System32`.
- **Nada roda antes de o hash conferir.** O agente baixa o ZIP, compara tamanho e SHA-256 com
  o que veio no job assinado, e só então extrai. Hash diferente: o job é *rejeitado*, e nada
  foi tocado na máquina.
- **A extração é conferida arquivo por arquivo** (Zip Slip): nome relativo, sem `..`, sem
  barra invertida nem unidade, no máximo 4 pastas de fundura, só arquivo comum — link
  simbólico e dispositivo não entram. Há teto de quantidade, de tamanho descompactado e de
  taxa de compressão (zip bomb).
- **O script roda com a conta do agente**: SYSTEM no Windows, root no Linux. É o que torna a
  coisa útil e perigosa ao mesmo tempo — qualquer admin do painel pode rodar o que quiser na
  parque. Tudo fica na auditoria (`script.bundle`, `script.executar`), e o bundle, o ponto de
  entrada e as máquinas aparecem lá.
- **Nada fica na máquina**: o ZIP e a pasta extraída são apagados quando o job termina.

Um detalhe que custa caro quando falta: se o script deixar um processo em segundo plano, ele
segura o cano da saída. O agente mata o processo no fim do prazo e espera no máximo mais 5 s
pela saída — sem isso, o job ficaria preso até o processo em segundo plano morrer.

## Atende+ Shield — Missão 100%

O Shield (docs/shield.md) dá a cada máquina uma pontuação de proteção e à pessoa que a usa uma
sequência, XP, nível e conquistas. Ele lê o que o servidor já tem: não muda o compliance, não
cria job e não pede nada novo ao agente além da operação `shield` da Central.

**Ligar com piloto.** Em Shield › Política, marque **Shield ligado** e um ou mais **grupos
piloto** (nenhum marcado: todos). Grave: é a versão 1 da política. Em até 5 minutos, as
máquinas do piloto aparecem em Shield › Equipamentos; a Central delas passa a mostrar a aba
**Minha Proteção** (agente com `shield-v1`; agente anterior simplesmente não mostra a aba).

**Ajustar.** Pesos, critérios obrigatórios, prazos, créditos, níveis, conquistas (JSON), XP,
textos, ranking e avisos ficam na mesma tela. Cada gravação é uma versão nova, auditada
(Shield › Auditoria), com a lista do que mudou. O servidor recusa o que tornaria a pontuação
desonesta (desconhecido valendo pontos, conforme valendo menos que 1).

**Antivírus.** O agente ainda não coleta o estado do antivírus. O critério existe, mas vem
desligado: ligado, ele fica "desconhecido" em todas as máquinas e impede o selo.

**Exceções.** Shield › Exceções: um critério de uma máquina fora da conta até a validade (até
365 dias), com motivo. Em critério obrigatório, a exceção impede o selo — exceção não é prova.

**Missões.** Shield › Missões: individual (N dias protegidos no período) ou coletiva (X% das
máquinas do escopo no selo, ou com um critério conforme). Rascunho → publicada; cancelar a
qualquer momento. O XP é pago no fechamento do dia, uma vez por pessoa.

**Ajuste de XP.** Shield › Pessoas: a compensação do administrador (por exemplo, XP perdido
numa indisponibilidade), com motivo obrigatório. Fica no livro do XP e na auditoria; o reenvio
do mesmo formulário não soma de novo. Não existe outra forma de dar XP.

**Ranking.** Os coletivos são por prédio, andar e sala (abaixo) e escondem os lugares com menos
máquinas que o mínimo (padrão 5). O individual vem desligado; ligado, mostra nome, XP, dias
protegidos e sequência — nunca máquina, CVE ou programa.

**Ranking por prédio, andar e sala.** Para a disputa entre as pessoas, o Shield também
classifica os **prédios** e as **salas** do patrimônio e os **andares** de cada prédio (das
regras de Configuração › Localizações: expressão regular ou faixa de IP, por prédio, cada uma
com o nome do andar, como "Térreo" ou "2º andar"). A Central mostra o nome, nunca a faixa. Salas com menos de 3 computadores (ajustável) e prédios ou
andares abaixo do mínimo não aparecem. Sem patrimônio importado, não há ranking por lugar.

**Relatórios.** Shield › Equipamentos e Pessoas exportam CSV (UTF-8 com BOM, `;`, campos que
começam com `=`, `+`, `-`, `@` neutralizados). A exportação entra na auditoria.

**Métricas.** `patchd_shield_avaliacoes_total{resultado}`, `patchd_shield_maquinas{faixa}` e
`patchd_shield_avaliacao_segundos` (sem rótulo de máquina ou pessoa).

**Vários servidores.** Uma passada por vez no cluster (trava consultiva do PostgreSQL); o
fechamento do dia e o XP são idempotentes (chaves únicas no banco).

**Desligar.** Desmarque **Shield ligado** e grave. A avaliação para, a Central esconde a aba;
pontuações, XP e conquistas ficam guardados para quando ligar de novo.

## Atualizações do Windows pela Central de software

Na Central, a aba **Atualizações** tem a seção **Windows**: o usuário instala, quando quiser, as
atualizações do Windows que a TI **já aprovou** em Patch e que a **busca do próprio computador**
mostra pendentes — o mesmo plano do botão "Instalar" da aba Pendências da máquina no painel.

- **O que aparece:** cada KB com o título que o Windows Update deu, "pede reinício" quando a
  atualização exige, e "corrige falha já explorada" quando corrige CVE com exploração conhecida.
  Sem nada liberado: "N atualização(ões) aguardam a liberação da equipe de TI", ou "O Windows
  está em dia". Contam como "aguardam a TI" os KBs que **alguma busca** do computador mostra
  pendentes (a da política, a do catálogo offline ou a direta na Microsoft) e que não vão no
  botão: sem CVE aprovada em Patch, ou aprovados que nenhuma fonte disponível entrega (o WSUS não
  oferece e a fonte reserva está desligada). Antes, o KB que só o catálogo offline mostrava não
  contava, e a Central dizia "em dia" com o computador pendente no Shield. "Em dia" só quando
  uma busca completa respondeu (a da política ou a direta na Microsoft) e nenhuma mostra
  atualização pendente. As que não corrigem CVE nenhuma (o .NET, a versão nova do Windows)
  aparecem como "quem cuida delas é a equipe de TI"; as definições do antivírus e os drivers não
  contam. Busca com falha na política e sem a Microsoft: a Central diz que a busca falhou, e só a
  TI instala, até a próxima busca boa.
- **Patch Tuesday:** a avaliação do patchd vê o mês novo assim que o catálogo da Microsoft
  muda, mas a Central oferece o que a **busca da máquina** mostra. O agente refaz a busca assim
  que recebe o catálogo offline novo do servidor, sem esperar as 24 h da busca anterior (agente
  desta versão em diante; o anterior espera a busca diária). Para uma máquina na hora, peça uma
  nova busca na página dela.
- **O botão** cria o job `windows_update` em nome do usuário (`autoatendimento: DOMINIO\usuario`),
  com até 20 KBs aprovados, de onde dá:
  - **pelo cache do servidor**, quando o parâmetro do cache inclui a máquina (não depende do
    WSUS: o que só o catálogo offline mostra também vai);
  - **pela fonte da política** (WSUS ou Windows Update), com o que ela oferece; com a fonte
    reserva ligada e o agente que sabe, o mesmo job refaz pela Microsoft se o WSUS não entregar
    na hora;
  - **direto da Microsoft**, com a **fonte reserva** ligada (Configuração › Parâmetros › Agentes ›
    Fonte reserva do Windows) e a máquina permitindo (sem a GPO que bloqueia), quando a
    política não oferece nenhum KB aprovado (o WSUS não aprovou: "só no catálogo offline") ou a
    busca nela falhou. Continua saindo só o que a TI aprovou em Patch; muda de onde o arquivo
    vem, e o tráfego vai para a internet.

  O KB que nenhuma busca mostra pendente (já instalado, aguardando reinício, ou com outro
  número na fonte) não vai: o botão voltaria sempre, sem nada a instalar. O servidor refaz o
  plano na hora: o app só pede. Com um `windows_update` já em aberto (de campanha, do painel ou de outro usuário), o
  pedido espera. Vai para a auditoria como `autoatendimento.pedido` e aparece em Meus pedidos.
- **Reinício:** o job nunca reinicia. Quando a atualização pede, o usuário escolhe a hora na aba
  **Reinício**, como já era.
- **Servidores** (Windows Server) ficam de fora: a atualização deles é da TI.
- **Aviso:** o ícone perto do relógio avisa quando há atualização do Windows liberada.
- **Ligar e desligar:** Configuração › Parâmetros › Agentes › **Atualizações do sistema na
  Central de software** (ligado por padrão; vale também para os pacotes do Linux). Desligado, a
  seção some e o pedido é recusado.
- **No Linux**, a seção se chama **Sistema** e leva os pacotes aprovados em Patch que a busca do
  computador mostra pendentes, até 100 por pedido ([linux.md](linux.md#atualizar-e-reiniciar-com-a-pessoa)).
- Agente ou servidor anteriores: a seção não aparece (o campo novo não chega à Central).
