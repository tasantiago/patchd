# Saúde do servidor

Pedido de 03/11/2026: um painel para saber a saúde do próprio servidor do patchd e **o que
aumentar** (CPU, memória, banco, disco) quando o parque cresce. Fica em **Configuração ›
Saúde**, só para o admin, e funciona sem o Prometheus (as métricas da Aula 10.2 continuam
como estão, para quem já tem um).

## 1. Decisões

| | Decisão | Consequência |
|---|---|---|
| S1 | **O servidor mede a si mesmo** a cada minuto, sem agente externo | `internal/srvhealth`: só a biblioteca padrão e `golang.org/x/sys`. No Linux, `/proc` e o cgroup v2 (dentro do container vale o limite do container); fora do Linux, só o runtime do Go |
| S2 | **24 horas por minuto na memória + 90 dias por hora no banco** | Os minutos não vão para o banco (seriam mais escrita no que se quer medir). Reiniciar o servidor zera as 24 horas; a hora fechada fica em `server_health_hourly` (migração 0054) |
| S3 | **Recomendações por regra fixa**, sobre o **p95** das 24 horas | Um pico isolado (o catálogo de madrugada) não pede hardware; o que acontece em 5% dos minutos, sim. Os limites ficam no código (`advise.go`): são regras de dimensionamento, não preferência de tela |
| S4 | **Downloads fora do tempo de resposta** | Catálogo offline, pacotes, versões do agente e os arquivos da aba Agente levam o tempo da rede de quem baixa; contam no volume, não no p95 |
| S5 | **Sem segredo na tela** | Nada de URL do banco nem de usuário; os números do PostgreSQL vêm de `pg_stat_database` e `pg_stat_activity`, visíveis a qualquer papel (sem superusuário) |

## 2. O que é medido

| Medida | De onde | Observação |
|---|---|---|
| CPU do patchd | `getrusage` | em % da capacidade: os núcleos, ou a cota `cpu.max` do cgroup se menor |
| CPU da máquina | `/proc/stat` | a máquina inteira (o PostgreSQL também, se estiver nela) |
| Memória do patchd | `memory.current` / `memory.max` do cgroup; sem limite, o RSS contra `MemTotal` | é o limite que mata o processo |
| Memória da máquina | `/proc/meminfo` (`MemAvailable`) | |
| Carga | `/proc/loadavg` | |
| Go | `runtime.MemStats` | heap, goroutines, pausas do GC no minuto |
| Requisições | o registro de acesso (a mesma rota do ServeMux das métricas) | por minuto: volume, das máquinas, lentas (> 1 s), 5xx, média e p95 (histograma de baldes); por rota, desde a partida. Os downloads de arquivo e o **canal em tempo real** (que o servidor segura até 45 s de propósito) contam no volume, não no tempo |
| Pool do banco | `pgxpool.Stat`, olhado a cada 5 s | pico de conexões em uso no minuto, conexões pedidas e as que esperaram pool vazio |
| PostgreSQL | `pg_database_size`, `pg_stat_database`, `pg_stat_activity` | tamanho, conexões contra `max_connections`, leituras da memória (cache), arquivos temporários, deadlocks, a consulta ativa mais longa, as maiores tabelas |
| Disco | `statfs` das pastas de dados | `PATCHD_CONTENT_DIR`, `PATCHD_REPO_CACHE_DIR`, `PATCHD_RELEASES_DIR`; o mesmo volume conta uma vez |

## 3. As regras

Com menos de 30 minutos medidos (o servidor acabou de subir), as regras das 24 horas esperam;
disco e banco já valem.

| Recurso | Atenção | Aumentar | O que a tela manda fazer |
|---|---|---|---|
| CPU do patchd | p95 ≥ 70% | p95 ≥ 85% | aumentar a CPU (ou a cota `cpus:` do container, se ela é menor que a máquina) |
| CPU da máquina, com o patchd folgado | p95 ≥ 75% | p95 ≥ 90% | é outro processo (em geral o PostgreSQL): mais CPU na máquina, ou o banco em outra |
| Memória do patchd | p95 ≥ 80% do limite | p95 ≥ 90% | aumentar `mem_limit:` do container (ou a memória da máquina) para 1,5× o pico |
| Memória da máquina | p95 ≥ 90% | pico ou p95 ≥ 95% | aumentar a memória da máquina (o cache do banco usa a mesma) |
| Pool do banco | ≥ 5% das conexões esperaram, ou o pool cheio em ≥ 2% dos minutos | ≥ 20% esperaram, ou ≥ 5% com espera média ≥ 100 ms | aumentar `pool_max_conns` na `PATCHD_DATABASE_URL` (o dobro), sem passar do `max_connections`; se o banco está sem CPU, CPU antes |
| Conexões no PostgreSQL | ≥ 80% do `max_connections` | ≥ 90% | aumentar `max_connections` (e a memória do banco) |
| Leituras da memória do banco (com ≥ 10.000 blocos lidos) | < 97% | < 90% | aumentar `shared_buffers` e a memória da máquina do banco |
| Disco livre (por volume) | < 20% | < 10% | aumentar o disco, ou liberar versões antigas e o cache |
| Disco: dias até encher no ritmo do banco (7 dias de crescimento) | < 90 dias | < 30 dias | aumentar o disco, ou encurtar a retenção |
| Tempo de resposta (p95 dos p95 por minuto) | ≥ 1 s | ≥ 3 s | aponta a causa: CPU, espera do banco, máquina ocupada, ou as rotas mais lentas |
| Erros 5xx (com ≥ 1.000 requisições) | ≥ 1% | — | não é falta de recurso: o log do servidor |

O veredito no alto junta os recursos: **Aumente agora** (algum crítico), **Fique de olho**
(alguma atenção) ou **Nada a aumentar agora**, com a folga da CPU ("aguenta cerca de 3× a
carga de hoje antes de chegar a 70%") e o crescimento do banco por dia, para planejar.

### Em que disco o banco cresce

A previsão "o disco enche em N dias" divide o crescimento do banco pelo espaço livre **do
volume onde o banco fica**. Nos containers (compose e Podman), o PostgreSQL mora nos volumes
nomeados, junto com o Conteúdo e o Cache de repositórios: a conta usa esse volume. As Versões
do agente são uma pasta do host (no Podman, em `/home/USUARIO/patchd/releases`), que pode
estar noutra partição: a tela mostra o espaço dela, mas o banco não a enche. Fora de container
(sem como saber onde o banco grava), a conta usa, por cautela, o disco mais cheio.

Para ver onde fica cada coisa no Podman: `podman info --format '{{.Store.GraphRoot}}'` (os
volumes, com o banco) e `df -h` dessa pasta e do `/home`.

### O que o próprio servidor faz para não pesar no pool

Antes de aumentar, confira se a versão já traz estes cuidados (desde 09/11/2026):

- **O que fica preso a uma sessão não usa o pool.** O `LISTEN` do canal em tempo real e as
  travas de sessão (o motor de campanhas, os e-mails, a sincronização do catálogo) usam uma
  conexão própria. Antes, o `LISTEN` tirava uma das 4 vagas para sempre, e cada trava prendia
  uma vaga enquanto o trabalho usava outra. Essas conexões contam no `max_connections` do
  PostgreSQL (até 4 a mais), não no `pool_max_conns`.
- **A avaliação do parque usa um quarto do pool** (1 conexão no pool padrão de 4; no máximo
  4), em vez de 4 em paralelo, que ocupavam o pool inteiro por quase um minuto a cada 5.
- **A avaliação guardada vale 1 hora** sem mudança (era 15 minutos; desde 14/11/2026, 6 horas). Inventário, busca ou
  catálogo novos refazem a máquina na hora, como antes.
- **As amostras de minuto do desempenho ficam 48 horas** (eram 7 dias, ~3,6 GB num parque de
  2.000 máquinas): só a curva de 24 horas e a montagem das horas as leem. O espaço apagado é
  reaproveitado pelo PostgreSQL (não volta para o disco), então o banco **para de crescer**
  em vez de encolher; o "cresce X por dia" da tela, que olha os últimos 7 dias, cai sozinho
  nos dias seguintes.
- **O motor de campanhas não traz o payload dos jobs** a cada minuto: o programa de cada job
  sai do payload no próprio banco.

Desde 11/11/2026:

- **O canal em tempo real saiu do tempo de resposta.** O agente deixa um pedido aberto e o
  servidor o segura até 45 s, até ter um job para ele; com o parque inteiro, esses pedidos eram
  quase todos os do minuto e punham o p95 perto de um minuto ("o servidor está lento"), sem
  nada estar lento. Eles seguem contando no volume de requisições.
- **No canal em tempo real, a credencial do agente fica 5 minutos em memória.** O agente
  refaz esse pedido a cada 45 s, e cada um consultava o banco só para saber de quem é a
  credencial: era a maior parte das conexões tiradas do pool. Com 1 minuto de memória, metade
  dos pedidos ainda ia ao banco (com 2.000 máquinas, ~22 consultas por segundo); com 5, um em
  cada sete (~6 por segundo). Os outros pedidos (check-in, relatórios, resultados, downloads)
  conferem no banco sempre. Aposentar, mesclar ou registrar pelo painel limpa na hora; pela
  linha de comando (outro processo), a aposentada ainda segura o canal por até 5 minutos, sem
  mandar nem receber nada pelas outras rotas (o canal só diz "venha agora").
- **O pedido do canal que deu certo não vai ao log no nível info.** Era a maior parte do log
  (2.000 máquinas: ~44 linhas por segundo, perto de 4 milhões por dia, só para dizer "nada de
  novo"). Fica no nível debug; o que falha continua no info, e as métricas contam todos.
- **A lista de pendências do parque é feita uma vez por minuto.** As telas de Patch (Sistema,
  Visão geral, Terceiros, os lotes) montavam a cada clique a lista de todas as pendências de
  todas as máquinas; com o Windows atrasado, são milhões de itens e mais de 1 GB por clique, e
  quem clicava de novo porque a tela "travou" começava outro cálculo por cima, até o servidor
  parar de responder. Agora há um cálculo por vez, quem chega no meio espera o mesmo, e a
  lista vale um minuto (aprovar e revogar aparecem na hora: as aprovações são lidas a cada
  pedido). A lista do Windows também deixou de criar um texto novo por CVE para a correção e
  o build instalado.
- **Limite brando de memória do Go.** Sem ele, o coletor do Go deixava o heap chegar ao dobro
  do que estava vivo antes de limpar, e o processo segurava essa memória, que numa máquina
  pequena falta ao PostgreSQL e ao cache de disco. O servidor define o limite em 40% da memória
  da máquina (75% do limite do container, se houver), com piso de 512 MB; o coletor trabalha
  mais perto dele (um pouco mais de CPU) e devolve a sobra ao sistema. `GOMEMLIMIT` no ambiente
  (inclusive `off`) vale no lugar do cálculo. A linha Memória do cartão Processo mostra o
  limite em uso.

Desde 13/11/2026, medido com um parque simulado de 4.000 máquinas Windows (230 programas
cada), 400 mil jobs, 300 mil eventos de auditoria, 4,5 milhões de amostras de desempenho e 90
dias de horas (banco de 2,4 GB):

| O que | Antes | Depois |
| --- | --- | --- |
| Avaliar o parque inteiro (partida, catálogo novo, de hora em hora) | 104 s | 9 s |
| Memória do processo com o parque avaliado | ~990 MB | ~110 MB (até ~240 MB com as telas de Patch em uso) |
| Montar as horas do desempenho, a cada hora | 19 s, 80 mil linhas regravadas | 1,8 s, 8 mil linhas |
| Início | 420 a 890 ms | ~110 ms |
| Página de uma máquina (qualquer aba) | 140 a 280 ms | 50 a 90 ms |
| Padrão da BIOS e senha em lote | 550 a 700 ms | ~80 ms |
| Parque | 1,8 MB de HTML numa tabela só | 66 KB por página |
| Visão geral do Patch (primeira abertura no minuto / as seguintes) | 1,2 s / 190 a 250 ms | 0,4 s / ~120 ms |

- **O catálogo é consultado uma vez por passada, não uma vez por máquina.** Os produtos do
  Windows, as CVEs do produto, as versões de referência dos terceiros e a situação das fontes
  são os mesmos para o parque inteiro; cada máquina refazia as mesmas consultas (com o
  catálogo real do MSRC, a das CVEs é a mais cara do sistema). A avaliação do Windows é feita
  uma vez por produto e build, e todas as máquinas com esse build apontam para a mesma lista
  de CVEs pendentes: um parque tem dezenas de builds, não milhares. As respostas valem
  enquanto o catálogo não sincroniza de novo, e no máximo 5 minutos.
- **A lista dos programas sem regra não fica na memória.** Ela é quase o inventário inteiro
  de cada máquina e só serve ao `patchd-server compliance -v`; guardada com a avaliação, era
  metade da memória do servidor.
- **O JIT do PostgreSQL fica desligado nas conexões do patchd.** O PostgreSQL compila as
  consultas de custo estimado alto; as listas do parque com uma subconsulta por máquina passam
  do limite na estimativa e levam dezenas de milissegundos na execução, e a compilação custava
  300 a 400 ms a cada chamada (a lista das fontes falhando, que alimenta o contador do menu a
  cada 20 s: de 437 ms para 23 ms). `jit=on` na `PATCHD_DATABASE_URL` liga de volta. Quem põe
  um PgBouncer na frente do banco precisa de `ignore_startup_parameters = jit` nele.
- **As horas do desempenho são montadas aos poucos.** A passada de hora em hora refazia as
  últimas 48 horas de todas as máquinas, para não perder a amostra que chega atrasada (o
  notebook que ficou fora da rede). Agora refaz as 3 últimas horas, e a amostra atrasada marca
  a hora dela (`perf_late`) para a passada seguinte. A primeira passada depois da partida
  ainda refaz as 48 horas, para cobrir o tempo em que o servidor ficou parado.
- **Índices para os jobs** (migração 71): por máquina (a aba Tarefas, a padronização a cada
  pedido do agente e a mesclagem varriam a tabela inteira), por término, por data com tipo e
  estado (as contagens do Início não visitam a tabela), e dois parciais (os pedidos do
  autoatendimento e o último job de configuração da BIOS de cada máquina).
- **O firmware numa coluna só dele** (`inventory_reports.fw_detail`): as telas de BIOS em lote
  liam o relatório inteiro de cada máquina, com a lista de programas, para tirar dele as
  configurações da BIOS.
- **O Parque em páginas de 100**, com o filtro e a busca nos links; o CSV traz todas.
- **A junção por item nas telas de Patch** resolve cada item uma vez por lista compartilhada
  e ordena o parque uma vez, em vez de ordenar as máquinas de cada item; o resumo "correções
  aguardando" conta as máquinas por posição, não por nome em mapa.

O que foi medido e ficou como está: o check-in (60 ms no p50 com 32 agentes ao mesmo tempo,
cerca de 500 por segundo: um parque de 4.000 máquinas com check-in a cada 5 minutos pede 13
por segundo); o inventário (15 ms), a busca (8 ms) e o registro (5 ms); a auditoria com filtro
(rápida quando o filtro acha eventos recentes; um filtro que não acha nada percorre a tabela,
~50 ms por 300 mil eventos).

A migração 71 levou cerca de 2 s nesse banco: cria os índices com a tabela de jobs travada
para escrita (1,1 s com 400 mil jobs) e copia o firmware do inventário atual de cada máquina
(1 s para 4.000). O servidor demora esse tanto a mais para subir na primeira vez.

Desde 14/11/2026 (segunda rodada, medida com 7.000 máquinas):

| O que | Antes | Depois |
| --- | --- | --- |
| Um check-in: idas ao banco | 13 | 7 |
| 7.000 check-ins, 32 de cada vez | 9 a 11 s | 7,2 s |
| Montar as horas do desempenho na partida do servidor | 38 s (as 48 horas) | 6 s (desde a última hora montada) |
| Alertas (400 abertos), pela rede | 388 KB | 29 KB |
| Pendências de uma máquina, pela rede | 116 KB | 9 KB |
| CSV do inventário / JSON do parque, pela rede | 1,7 MB / 3,5 MB | 262 KB / 334 KB |
| Aba Autoatendimento da Configuração | 519 KB | sem a lista de máquinas |

- **O check-in grava a linha da máquina uma vez.** Eram quatro comandos regravando a mesma
  linha (o contato, o estado, o relé, as capacidades: quatro versões da linha a cada
  check-in, com o estado dentro, para o PostgreSQL limpar depois) e mais um para a resposta
  ao "ligar pela rede"; agora vão num envio só. As amostras de desempenho, que eram de seis
  idas ao banco, são quatro, com as gravações juntas. A conexão do pool fica ocupada por
  menos tempo a cada check-in.
- **O painel comprime as respostas** (gzip) quando o navegador aceita: as tabelas em HTML
  encolhem de oito a treze vezes. Só as respostas de GET, de texto, com mais de 1 KB; nunca
  as de POST nem as rotas do agente (o porquê está em `docs/seguranca.md`).
- **A partida do servidor monta as horas do desempenho desde a última hora montada**, não as
  48 horas: quem só reiniciou (uma atualização) refaz poucas horas. As 48 inteiras ficam para
  a instalação nova e para a parada longa.
- **A limpeza das horas de mais de 90 dias roda uma vez por dia.** Ela varre a tabela inteira
  (milhões de linhas) e rodava a cada hora.
- **A avaliação guardada vale 6 horas** sem mudança (era 1 hora). Refazer o parque sem nada
  ter mudado é ler o inventário completo de cada máquina; o que depende só do relógio (catálogo
  atrasado, fim de suporte) muda de um dia para o outro. Inventário, busca ou catálogo novos
  continuam refazendo a máquina na hora.
- **A prévia da loja** (Configuração › Autoatendimento) recebe a máquina digitada, pelo nome
  ou pelo ID, em vez de uma caixa de seleção com o parque inteiro.

O que ficou medido e sem mexer: a tela Padronização ainda traz todas as máquinas numa lista
de seleção múltipla (950 KB com 7.000; 213 KB comprimida) e pede outro desenho de escolha; as
listas do parque são relidas do banco a cada página (25 a 50 ms com 7.000), o que só pesaria
com muita gente no painel ao mesmo tempo.

### Dimensionamento: 7.000 máquinas

Medido em 14/11/2026 com o mesmo parque simulado, levado a 7.000 máquinas (banco de 4,5 GB:
8,4 milhões de amostras de desempenho, 4,5 milhões de horas, 700 mil jobs):

| O que | Com 7.000 máquinas |
| --- | --- |
| Avaliar o parque inteiro | 13 s |
| Memória do servidor: parque avaliado / com as telas de Patch em uso | 150 MB / 365 MB |
| Canal em tempo real: 7.000 conexões TLS em espera | mais 350 MB (uns 50 KB por máquina), 8% de um núcleo, nenhuma falha |
| Telas do painel | até 160 ms |
| Montar as horas do desempenho na partida (as 48 horas, uma vez) | 37 s |

O servidor do patchd, então, pede perto de 1 GB de memória com tudo ligado. O que cresce
com o parque e precisa ser conferido:

- **Memória da máquina: 8 GB** (16 GB se o banco e os arquivos de atualização ficam nela e
  o banco passa de 10 GB). O servidor usa pouco; quem precisa é o PostgreSQL e o cache de
  disco do sistema, que servem o banco e os instaladores.
- **`shared_buffers` do PostgreSQL: 25% da memória** (2 GB com 8 GB). A imagem do PostgreSQL
  vem com 128 MB, pouco para um banco de vários GB: a linha "Leituras da memória do banco" da
  aba Saúde cai abaixo de 97%. `ALTER SYSTEM SET shared_buffers = '2GB'` no banco e reinício
  do PostgreSQL e do servidor.
- **Pool do banco: `pool_max_conns=16`** na URL do banco (o padrão é 4, ou o número de
  núcleos). A avaliação do parque usa um quarto do pool.
- **CPU: 4 núcleos**, mais pelo PostgreSQL (a passada de hora em hora, a retenção, as cópias)
  do que pelo servidor.
- **Arquivos abertos**: cada máquina no canal em tempo real segura uma conexão. O limite de
  arquivos abertos do processo tem de passar, com folga, do número de máquinas:
  `grep "open files" /proc/$(pgrep -f patchd-server | head -1)/limits` deve mostrar bem mais
  que 7.000 (o Go já sobe o limite brando até o rígido). Com o limite em 1.024 ou 4.096, as
  conexões acima dele são recusadas, e o sintoma é o agente dizendo que a conexão foi
  fechada. O encaminhamento de porta do container e qualquer proxy na frente (o HAProxy do
  relé vem com `maxconn 4000`) têm o próprio limite.
- **Disco**: o banco cresce com o parque na mesma proporção (a aba Saúde mostra o tamanho e
  o crescimento por dia: multiplique pela razão entre os parques). Os arquivos pesam mais: o
  cache do Windows Update, de 5 a 10 GB por mês, não depende do número de máquinas, mas as
  cópias do banco e os instaladores guardados, sim.
- **Rede nas campanhas**: é o limite de verdade. Uma atualização cumulativa de 500 MB para
  7.000 máquinas são 3,5 TB saindo do servidor (ou do WSUS) num ciclo; num enlace de 1 Gbit/s,
  8 horas no máximo teórico. Divida a campanha em etapas menores (prédios e andares, com piloto) e use a janela
  ou o horário fixo, para cada onda ficar em mil máquinas ou menos.

O intervalo de check-in pode ficar em 1 hora (2 check-ins por segundo com 7.000 máquinas; o
servidor mediu 500 por segundo): quem dá a resposta rápida é o canal em tempo real, não o
check-in mais frequente.

### Terceira rodada (16/11/2026): o que um parque real mostrou

Num parque em produção, com 2 núcleos, a aba Saúde mostrou o pool cheio em 16% dos minutos (922
mil esperas por conexão, 8 s em média), o p95 em 58 s e a CPU da máquina em 88% ou mais, quase
toda do PostgreSQL. As rotas que pesavam: `POST /api/v1/agent/standardization` (140 mil pedidos
num dia, 21 s em média, 11 mil erros 5xx), o check-in (25 s em média, porque avaliava a
padronização dentro dele) e `standardization/report` (105 mil). A causa: o app de cada usuário
conectado pede a padronização a cada 5 minutos e relata o resultado a cada 5 minutos, e cada
avaliação fazia umas dez idas ao banco, duas delas lendo o inventário inteiro da máquina
(centenas de KB de JSON) e três gravando, mesmo quando nada tinha mudado.

O que mudou:

| Onde | Antes | Agora |
|---|---|---|
| Pool de conexões | o padrão do pgx: o número de núcleos, no mínimo 4 | 4 por núcleo, de 8 a 16; `pool_max_conns` na URL manda |
| Políticas da padronização | lidas do banco a cada avaliação | em cache por 30 s; gravar uma política pelo painel renova na hora |
| Sistema da máquina (para saber que atalhos valem) | o inventário inteiro | a coluna `os_family` do inventário atual |
| Máquina só com atalhos (nenhum aplicativo nem instalador) | trava, jobs, pacotes e aprovações | só o plano; nada de trava nem de inventário |
| Máquina com aplicativo | o inventário inteiro duas vezes | uma vez |
| Estado da padronização | gravado a cada avaliação | só quando o plano muda (sem contar a hora em que foi gerado); a hora da avaliação é renovada de hora em hora |
| Relato dos atalhos | gravado a cada 5 minutos | só quando muda (ou de hora em hora) |
| Padronização no check-in | a cada check-in, dentro dele | só se a máquina não foi avaliada nos últimos 10 minutos (pelo check-in ou pelo app do usuário) |
| App do usuário (agente novo) | pede a cada 5 min e relata sempre; todos 15 s depois do logon | pede a cada 4 a 6 min, o primeiro entre 15 e 75 s depois do logon; relata só o que mudou |

As do servidor valem assim que ele for atualizado; as do app do usuário, conforme os agentes se
atualizam. Com o pool maior e o PostgreSQL na mesma máquina, a CPU passa a ser o limite: 6
núcleos dão folga para o pico da manhã. Se a aba ainda mostrar "Arquivos temporários" crescendo
(41 GB naquele parque), suba o `work_mem` do PostgreSQL para 16 MB e veja as consultas mais caras
em `pg_stat_statements`.

**"Arquivos temporários" não é espaço em disco.** O número vem de `pg_stat_database.temp_bytes`:
o total já escrito em arquivos temporários desde a última limpeza das estatísticas. Cada
arquivo é apagado quando a consulta que o criou termina; não há nada a limpar no disco. A
linha mostra a data da limpeza e o ritmo por dia, que é o que importa: depois da atualização,
o ritmo deve cair. Para zerar o contador e medir do zero (opcional; zera também as outras
contagens do banco, como leituras da memória e deadlocks):

```bash
podman exec -it patchd-postgres psql -U patchd -d patchd -c 'SELECT pg_stat_reset()'
```

### Quarta rodada (16/11/2026): o painel não espera atrás dos agentes

Com a terceira rodada no ar (a padronização caiu de 23 s para 2,5 s e o check-in de 25 s para
4 s), a máquina seguia com 2 núcleos e 3,6 GB, e os downloads do cache do Windows, agora
inteiros, somaram mais de cem transferências simultâneas de arquivos de 1 GB. O pool (8)
ficou cheio em 78% dos minutos, e abrir uma máquina no Inventário levava dezenas de segundos:
cada tela faz várias consultas, e cada uma esperava conexão na mesma fila dos check-ins.

| O que | Antes | Agora |
|---|---|---|
| Conexões do banco | uma fila só, para agentes e painel | **fila dos agentes**: as rotas dos agentes que usam o banco entram, no máximo, três quartos do pool menos uma de cada vez (5 de 8, 11 de 16); o resto fica para o painel e para os trabalhos do servidor |
| Agente sem vaga | esperava conexão sem prazo; passados 60 s, o servidor fazia o trabalho e a resposta já não chegava | espera até 30 s e recebe `503 busy` com `Retry-After`: tenta de novo depois, como em qualquer falha passageira |
| Downloads (versões do agente, pacotes, cache do Windows) | | a vaga cobre só a conferência da credencial: a transferência não segura conexão do banco |
| Canal em tempo real | | fora da fila (não usa o banco) |
| Busca do topo e lista do Inventário | a lista inteira lida do banco na busca e de novo na tela seguinte, e a cada clique | guardada por 15 s; qualquer formulário do painel zera a cópia |

A linha **Fila dos agentes** do quadro Banco mostra as vagas em uso, quantos esperaram e
quantos receberam "ocupado". "Ocupado" de vez em quando é a fila funcionando; o tempo todo, a
máquina está pequena para o parque (CPU e memória, ver o dimensionamento acima): a fila
protege o painel, não cria capacidade.

**O que o banco está executando.** O `pg_stat_statements` pede mudar a configuração e
reiniciar o PostgreSQL. O quadro novo da aba Saúde não pede nada: a cada 5 segundos o servidor
lê o `pg_stat_activity` e soma, por consulta, quantas vezes ela foi vista em execução e onde
estava (processando, lendo o disco, esperando trava, entregando o resultado). "Em execução, em
média" de 1,00 é uma conexão ocupada o tempo todo por aquela consulta. As do topo são onde o
banco gasta o tempo: é por elas que a próxima otimização começa. O texto é o do comando, com
`$1`, `$2` no lugar dos valores.

### Quinta rodada (30/12/2026): todas as páginas, com 3.500 computadores

Medido numa máquina de 4 núcleos, com 3.500 computadores e meses de histórico de mentira. Quem monta o parque e abre cada
página é o `TestPainelComOParqueInteiro` (`cmd/server/panel_scale_test.go`).

| Página | Antes | Primeira vez | Depois |
| --- | --- | --- | --- |
| Programas do parque | 4,5 s | 1,7 s | 3 ms |
| Programas duplicados | 1,3 s | 0,9 s | 5 ms |
| Parâmetros da BIOS | 0,53 s | 0,24 s | 0,24 s |
| Relatório do mês | 0,40 s | 0,40 s | 0,22 s |
| Plano de renovação | 0,19 s | 0,19 s | 0,10 s |
| Resumo de um computador | 39 ms | 39 ms | 10 ms |
| Prédios e implantação | 41 ms | 41 ms | 8 ms |

- **Programas e duplicados não fazem ninguém esperar.** A página mostra a lista que já existe e diz de quando ela é. Com mais
  de 10 minutos, a lista nova é feita atrás, por uma pessoa só, e aparece na próxima abertura. Passadas 12 horas sem ninguém
  abrir, a página espera pela conta.
- **A conta também ficou mais leve**: cada computador entra uma vez por programa antes de somar, e o banco não ordena mais no disco.
- **A lista do Inventário guardada por 15 s vale agora para todas as páginas**, e não só para três. Abrir uma página só mostra; o
  formulário, a campanha, o robô e os lotes seguem lendo do banco, e qualquer formulário do painel zera a cópia.
- **A sincronização do catálogo parava as campanhas.** As duas usavam o mesmo número de trava no banco. Durante a sincronização
  nenhuma etapa era liberada, e o log dizia que outro servidor estava com a trava. Cada trabalho tem a sua, e um teste confere.
- **Páginas menores no navegador**: Alertas de 38 mil para 5 mil pixels de altura, com busca; Sem o agente em páginas de 100; a
  Padronização recebe os computadores colados, em vez de uma lista com o parque inteiro.

As outras páginas respondem em menos de 0,4 s; a mais lenta é o Controle da BIOS.

O que foi medido e ficou como está: 3.500 check-ins com estado, segurança e uma hora de amostras, 32 ao mesmo tempo, levaram de
1,5 a 2,9 s (de 1.200 a 2.300 por segundo, com 6 a 11 consultas cada; `TestCheckinComOParqueInteiro`). Um parque desse tamanho, com
check-in de hora em hora, faz um por segundo. Sem nenhum agente falando, as rotinas do servidor usaram 5 ms do banco em 2 minutos.

## 4. A tela

- O veredito e as recomendações (o porquê, com os números, e o que fazer).
- Um medidor por recurso: CPU, memória, banco, disco e tempo de resposta, com a palavra do
  nível (ok, atenção, aumentar), não só a cor.
- Os gráficos (o mesmo desenho da aba Desempenho, em SVG, sem JavaScript): 24 horas por
  minuto; 7, 30 e 90 dias por hora, com o tamanho do banco e o disco livre.
- Onde o servidor gasta tempo: as rotas que mais somam tempo desde a partida.
- O que o banco está executando: as consultas mais vistas em execução desde a partida.
- Downloads agora (no quadro "Processo e disco"): quantos downloads estão em andamento e de
  quantas máquinas, por tipo de arquivo (cache do Windows, versões do agente, instaladores,
  catálogo offline, scripts), o pico desde a partida do servidor, com a hora, o limite e
  quantos ele recusou. A tabela de rotas só conta o download quando ele termina; esta linha
  conta o que está no meio do caminho.

### Limite de downloads ao mesmo tempo

**Configuração › Parâmetros › Agentes › Downloads ao mesmo tempo** (`PATCHD_DOWNLOAD_MAX`,
padrão 40; 0 é sem limite; vale na hora). Conta os arquivos que o servidor entrega às
máquinas: atualizações do cache do Windows, versões do agente, instaladores de terceiros e o
catálogo offline. Ficam de fora:

- os **pedidos do autoatendimento**: o instalador da máquina com um pedido do usuário em
  andamento passa mesmo com o limite cheio e não ocupa vaga (o usuário está esperando na frente
  da máquina). O servidor só confere isso quando o limite recusaria; a linha da aba Saúde conta
  quantos passaram assim;
- os pacotes de scripts (são pequenos, e o agente marcaria o job como falho).

A máquina que passaria do número recebe "ocupado" (`503`, com `Retry-After`) antes de baixar
qualquer coisa. O agente trata como falha passageira: tenta de novo algumas vezes, com espera
crescente, e, se não der, o job fica **adiado** (cache do Windows, instaladores; a campanha
tenta de novo depois) ou o arquivo vem no próximo check-in (versão do agente, catálogo
offline). Agentes anteriores a 14/11/2026 marcam o job do cache do Windows como falho; o
Reenviar da campanha resolve.

Como escolher o número: cada download de 1 GB numa rede de 1 Gbit/s leva cerca de 10 s
sozinho; 40 ao mesmo tempo dividem o link e o disco e ainda deixam folga para o banco e o
painel numa máquina de 2 núcleos. Com o servidor maior, ou o PostgreSQL em outra máquina,
suba. Se a linha mostrar muitos recusados e as campanhas demorarem demais, suba aos poucos;
se o painel ficar lento durante as campanhas, desça.
- Banco (pool, conexões, cache, temporários, maiores tabelas), processo e as pastas de dados.

## 5. Fora desta versão

Alerta por e-mail da saúde do servidor, as consultas lentas do PostgreSQL
(`pg_stat_statements` exige extensão e privilégio), o disco do volume do banco quando ele está
em outra máquina (o patchd só mede o próprio disco) e limites configuráveis pela tela.
