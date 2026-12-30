# Monitoramento de desempenho e alertas

O primeiro passo do patchd para além de patch e inventário (pedido de 30/10/2026; até aqui,
"monitoramento de desempenho" estava em **Fora de escopo (v1)** em `docs/requisitos.md`). O
objetivo é saber, sem abrir a máquina, quando CPU, memória ou disco de uma estação passaram do
limite, e ver a curva de cada uma.

## 1. Decisões

| | Decisão | Consequência |
|---|---|---|
| M1 | **Check-in antecipado por mudança**, senão a cada 1 hora | O agente mede a cada minuto e manda tudo no check-in; adianta o check-in quando algo relevante muda (seção 3). Sem tráfego novo nas horas calmas; um alerta chega em minutos |
| M2 | **CPU, memória e disco** nesta versão | Disponibilidade, serviços e saúde do disco ficam para depois |
| M3 | **No painel, e avisados no e-mail e no Telegram** | Tela Alertas, contador no menu e a aba Desempenho do equipamento. Os alertas que abrem vão para o canal do Telegram (padrão) e para o e-mail com o aviso "alertas de desempenho" marcado (docs/telegram.md) |
| M4 | **48 horas por minuto + 90 dias por hora** | Pontos de minuto por 48 horas (a curva de 24 horas e a montagem das horas; eram 7 dias, ~3,6 GB num parque de 2.000 máquinas sem uso) e média e pico por hora por 90 dias (as curvas de 7 e 90 dias) |

## 2. O que o agente mede

A cada minuto, no Windows, no Linux e no macOS:

| Medida | Windows | Linux | macOS |
|---|---|---|---|
| CPU (%, média do minuto) | `GetSystemTimes` | `/proc/stat` | `ps -A -o %cpu` somado / núcleos |
| Memória em uso (%) | `GlobalMemoryStatusEx` | `/proc/meminfo` (`MemAvailable`) | `vm_stat` + `hw.memsize` |
| Disco livre (% por volume fixo) | a mesma coleta de discos do estado da máquina (Aula 12.1) | idem | idem |

As amostras ficam na memória do agente (no máximo 24 horas; reiniciar o agente perde o que
ainda não foi enviado) e vão no próximo check-in, que as tira da fila só quando o servidor
aceita.

## 3. O check-in antecipado

O agente já tinha o check-in antecipado do autoatendimento (Aula 17.3). Agora uma sentinela
também o adianta quando:

| Mudança | Como o agente percebe | Conferida a cada |
|---|---|---|
| Usuário entrou ou saiu | a lista de usuários conectados do estado da máquina | 1 min |
| IP mudou | os endereços das interfaces | 1 min |
| Programa instalado, removido ou atualizado | uma impressão da lista de software (só nome, versão e editor) | 15 min nos três sistemas. No Linux, a lista só é refeita quando o banco de pacotes mudou; no macOS, quando o `Info.plist` de um aplicativo de /Applications (inclusive um nível dentro das pastas de fabricante, como "Microsoft Office"), /Applications/Utilities ou do Safari, o histórico de instalações (`/Library/Receipts/InstallHistory.plist`) ou a pasta de recibos do pkgutil mudou, e pelo menos a cada 6 h (os aplicativos na pasta do usuário só entram aí). No Mac a lista roda em segundo plano (leva de segundos a minutos), sem parar as medidas de desempenho, e uma lista com um recibo ilegível vale assim mesmo |
| Desempenho passou do limite, ou voltou | os limites que o servidor manda no check-in (seção 4), por N minutos seguidos | 1 min |

A sentinela só **antecipa** o check-in: quem decide o alerta é o servidor (P-01). Para uma
mudança em massa (todas as máquinas recebendo um programa juntas) não virar uma avalanche, o
check-in antecipado espera um sorteio de até 2 minutos e não vem mais de uma vez a cada 5
minutos por máquina.

## 4. Os limites e os alertas

Os limites ficam em **Configuração › Parâmetros › Monitoramento**, para o parque todo:

| Parâmetro | Padrão |
|---|---|
| `PATCHD_MONITOR_CPU_PCT` | CPU acima de 90% |
| `PATCHD_MONITOR_MEM_PCT` | memória acima de 90% |
| `PATCHD_MONITOR_DISK_FREE_PCT` | disco com menos de 10% livre |
| `PATCHD_MONITOR_MINUTES` | por 10 minutos seguidos |

O servidor manda os limites no check-in, e o agente os usa só para decidir quando adiantar o
próximo. O servidor confere cada lote: N amostras seguidas acima do limite **abrem** um alerta
(máquina, medida e, no disco, o volume); N seguidas abaixo o **fecham**. Um alerta aberto
guarda o pico e o último valor. O admin pode **reconhecer** um alerta (com nota), o que o tira
do contador sem fechá-lo; ele só fecha quando a medida volta.

A tela mostra 50 alertas por página, com o lugar do computador embaixo do nome. A **busca** olha o
nome, o prédio e a sala, sem diferença de acento ou maiúscula. **Reconhecer** é um clique; para deixar
uma nota, abra "com nota". Depois de cada ação, a tela volta para o mesmo filtro, busca e página.

**Em lote** (tela Alertas, só admin): marque os alertas na tabela, ou escolha "todos os
abertos" (do filtro de medida e da busca em uso), e clique **Fechar** ou **Reconhecer**. Nada muda antes
da conferência, que mostra quantos e quais (até 50, e a contagem do resto); se a lista mudar
entre a conferência e a confirmação (um alerta fechou sozinho, abriu ou foi reconhecido), a
tela volta para conferir de novo. Cada lote vai para a auditoria (`alerta.fechar-lote` ou
`alerta.reconhecer-lote`), com a nota e os IDs.

Fechar à mão serve para o que não vai voltar sozinho: a máquina desligada ou aposentada com
alerta aberto, o volume que saiu (um disco removido), a manutenção já resolvida. O alerta fica
"fechado à mão", com quem fechou e a nota, e a contagem da medida recomeça: **se o problema
continuar, um alerta novo abre** depois dos minutos seguidos. Fechar não esconde problema que
continua.

### Limpar temporários (alertas de disco)

Num alerta de disco aberto, o botão **Limpar temporários** da linha (ou o mesmo botão do lote,
que pega só os alertas de disco entre os marcados ou os do filtro) abre a conferência: as
máquinas, uma vez cada, com os volumes em alerta, e os itens da limpeza, de uma lista fechada:

| Item | Windows | Linux | Padrão |
|---|---|---|---|
| temporários do sistema | `%SystemRoot%\Temp` | `systemd-tmpfiles --clean` | marcado |
| temporários dos usuários | `AppData\Local\Temp` de cada perfil | não se aplica | marcado |
| restos do patchd | `pacotes`, `tmp` e `bundles` da pasta de dados do agente | idem | marcado |
| cache de download de atualizações | `SoftwareDistribution\Download` (o serviço Windows Update é parado e religado se estava rodando) | `apt-get clean`, `dnf clean packages` ou `zypper clean` | desmarcado |
| componentes antigos do sistema | `DISM /Online /Cleanup-Image /StartComponentCleanup` (até 2 horas; usa disco e CPU) | `journalctl --vacuum-size=200M`, a versão anterior de cada programa do Snap e as peças do Flatpak sem uso | desmarcado |

Confirmada (com a mesma lista da conferência), cada máquina recebe um job assinado `limpeza`
(validade de 2 horas), e a auditoria guarda `limpeza.criar` com os itens e os IDs dos jobs. O
resultado do job diz o espaço livre no disco do sistema antes e depois e quanto cada item
liberou; com o disco de volta abaixo do limite, o alerta fecha sozinho pela regra de sempre.

O agente roda como SYSTEM (root) e as pastas de temporários dos usuários são graváveis por
eles, então a varredura é defensiva:

- só sai **arquivo comum sem mudança há mais de 48 horas**; arquivo em uso fica e conta como
  pulado; as pastas velhas que esvaziaram saem depois, da mais funda para a mais rasa;
- **não segue link**: link simbólico, junção ou qualquer ponto de nova análise não é aberto
  nem apagado (no Windows o arquivo é aberto pelo próprio handle, sem seguir o ponto de nova
  análise, o caminho final é conferido dentro da pasta e a exclusão é pelo handle, o que fecha
  a troca da pasta por uma junção entre a conferência e a exclusão);
- a pasta raiz também é conferida: se `C:\Windows\Temp` ou o `Temp` de um perfil for uma
  junção, o item é pulado; perfis que são junção também;
- nada de Downloads, Documentos, Lixeira ou caminhos vindos do painel: o job leva só os nomes
  dos itens, e o agente conhece as pastas.

Agente anterior: rejeita o job (tipo desconhecido) e o job aparece como falho com o motivo.

## 5. Guardar e mostrar

- **Banco:** `perf_samples` (máquina, minuto, CPU, memória, disco livre por volume) por 48 horas;
  `perf_hourly` (média e pico por hora) por 90 dias, montada pela passada da retenção: as 3
  últimas horas a cada passada, mais as horas que receberam amostra atrasada (`perf_late`); a
  primeira passada depois da partida refaz as 48 horas;
  `perf_alerts` (abertos e os fechados dos últimos 90 dias).
- **Painel:** a tela **Alertas** (abertos primeiro, depois os fechados, com o filtro por medida)
  e o contador no menu; a aba **Desempenho** do equipamento com as curvas de 24 horas (por
  minuto) e de 7 e 90 dias (por hora), desenhadas no servidor em SVG (o painel continua sem
  JavaScript), e os alertas da máquina. No alto da aba, três mostradores do agora (CPU, memória
  e o volume mais cheio, da medida mais recente dentro do intervalo de check-in, com as faixas dos limites dos
  alertas); "atualizar sozinha" recarrega a aba a cada minuto (meta refresh, sem JavaScript).
- **Ao vivo** (`/painel/ao-vivo`): o parque agora, para acompanhar numa tela. O "agora" é o
  intervalo de check-in (Configuração › Parâmetros › Agentes; padrão dos agentes, 1 hora), com
  10% de folga pelo sorteio e mais 5 minutos: o agente mede a cada minuto, mas só manda as
  medidas no check-in (M1), então uma janela de minutos contaria só quem fez check-in há pouco.
  Mostradores tipo gauge (quantas máquinas falaram dentro desse intervalo, quantas estão em dia,
  CPU e memória médias da medida mais recente de cada máquina nesse intervalo, e quantas têm um
  volume abaixo do limite de disco livre), os números de jobs, alertas, sessões da Tela remota e
  pedidos, e os gráficos por minuto (máquinas com medida; CPU e memória médias) de um período
  com o dobro do intervalo, em horas inteiras (3 horas com o padrão: os minutos mais recentes
  vão sendo preenchidos com os check-ins, e a página avisa), e por
  hora das últimas 24 h (jobs concluídos e com falha). Com o patrimônio importado, a grade
  **Por prédio** mostra, para cada prédio com máquinas, os mostradores "online agora" e "em
  dia", os de pior situação primeiro (até 24; o resto fica na Implantação), e conta as máquinas
  sem prédio. Para o admin, a seção **O servidor** mostra a CPU e a memória do processo, as
  conexões do banco e o disco, do último minuto que a saúde do servidor mediu. **Personalizar** escolhe os blocos que a página
  mostra para a conta, neste navegador (um cookie com os blocos ocultos: um bloco novo de uma
  versão seguinte aparece para quem já personalizou; tudo oculto, a página não lê nada). A lista
  **Alertas abertos agora** mostra os 10 alertas de desempenho abertos mais novos, com a medida,
  o valor de agora e há quanto tempo estão abertos; **Acabaram de terminar**, os 10 jobs
  encerrados mais recentes da última meia hora (máquina, tipo, estado e quando), para
  acompanhar uma campanha rodando. Sem JavaScript: a página se recarrega
  sozinha (meta refresh) a cada 15, 30 ou 60 segundos, ou fica pausada; `?tv=1` é o modo TV,
  sem o menu. Um dado que não veio aparece como "—", nunca como zero. Com o PostgreSQL, a
  leitura serve a todas as telas por 10 segundos (dez TVs recarregando juntas fazem uma leitura
  só); medida com 2.000 máquinas, uma hora de amostras, 50 mil jobs e 40 prédios: cerca de 0,13 s
  (`TestAoVivoComDoisMilEquipamentos`, com `PATCHD_AOVIVO_PERF=1`).

## 6. Compatibilidade

- Agente anterior: não manda amostras; o servidor anterior ignora o campo novo do check-in
  (o decodificador aceita campos desconhecidos), e o agente novo ignora a falta dos limites
  (usa os padrões).
- O check-in leva no máximo 1.440 amostras (24 horas). O servidor confere cada amostra: as fora
  do formato (hora inválida, CPU ou memória fora de 0 a 100) e as repetidas no mesmo instante
  saem com aviso no log; as outras são gravadas em ordem de hora (o relógio que volta depois de
  hibernar não perde o lote). Um volume inválido (nome vazio ou longo demais, "% livre" fora de 0
  a 100) sai sozinho, e a amostra fica com a CPU, a memória e os outros volumes; o agente já
  manda o "% livre" limitado a 100 (um sistema de arquivos que informa mais livre que o total; os
  volumes de rede o agente já deixa de fora).
  O check-in não cai por causa delas.

## 7. Fora desta versão

Disponibilidade (máquina crítica que parou de responder), serviços do Windows e do systemd,
saúde do disco (SMART), limites por grupo de máquinas, e-mail, Teams ou webhook, e integração
com sistema de chamados.
