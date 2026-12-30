# Relatório: o agente que volta sozinho

Pedido de 29/12/2026: *"técnicas de recuperação de falhas, o agente parou, ou foi excluído sem querer ou pelo antivírus, alguém finalizou o serviço (...) Preciso de uma solução automática para
esse problema"*. O relatório anterior, da BIOS, passou a se chamar `RELATORIO-2026-12-29-bios-rotacao.md`.

## O que você precisa saber primeiro

- **Funciona sozinho, em Windows, Linux e Mac.** Uma segunda peça em cada computador, a recuperação, confere o agente e o põe de volta em poucos minutos. O agente que se atualizar já a instala.
- **O Apex One não foi testado:** só vocês têm um. O serviço novo se chama *patchd recovery*. Publique o agente para um grupo pequeno e olhe a console no dia seguinte, antes de publicar para todos.
- **Se o antivírus levar os dois arquivos, nada dentro do computador resolve.** Eles são o mesmo arquivo, de propósito: cópia disfarçada é o que um vírus faz. Quem conserta é a GPO, na próxima
  partida, e **a linha dela precisa ser trocada** pela nova, que está em [docs/recuperacao.md](docs/recuperacao.md#a-gpo-que-conserta).
- **Nada foi publicado nem instalado.** O código está no `main` do GitHub. O servidor de vocês não foi tocado.

## O que acontece agora

| O que houve | O que a recuperação faz |
|---|---|
| O processo caiu ou foi encerrado | O próprio sistema o reabre |
| Alguém parou ou desativou o serviço | Espera 5 minutos, liga e inicia |
| O serviço ou o programa foi apagado | Cria o serviço de novo e devolve o programa, no máximo uma vez por dia |
| O agente está aberto, mas travado | Depois de 30 minutos sem sinal de vida, encerra e inicia |
| A versão nova não fica de pé | Volta para a última que falou com o servidor, e recusa a ruim por 7 dias |
| O servidor está atualizando o agente | Espera |
| Um técnico quer o agente parado | `patchd-agent service pause 8h` |

No servidor:

- **Onde ver:** *Inventário e programas › Sem o agente › Agente que parou*, com o motivo, se voltou e em quanto tempo. Também na página do computador, na linha do tempo e no robô.
- **Quando avisa:** só se falta uma pessoa. Quem voltou sozinho não vira mensagem no canal.
- **SIEM:** evento novo, `maquina.agente_parado`, com regra pronta.
- **Desligar para todos:** *Configuração › Parâmetros › Agentes › Recuperação automática do agente*.

## Defeitos achados pelo caminho

| Defeito | Correção |
|---|---|
| O exemplo antigo da GPO pulava quem já tinha a credencial, mesmo sem o programa: o computador ficava sem agente para sempre | A linha nova confere os três: credencial, programa e serviço |
| Credencial estragada impedia até o instalador de registrar o computador de novo | Ela sai do caminho com outro nome, sem ser apagada, e o registro acontece |
| No Mac, reinstalar logo depois de desinstalar falhava com *Input/output error* | O agente espera o sistema terminar de descarregar o serviço |
| Um agente que abria e caía em seguida podia ser visto de pé por um instante e contar como recuperado | Ele precisa continuar de pé por 10 segundos |
| A parada pedida por alguém às vezes aparecia como queda do programa | O agente anota a parada antes de sair |
| Desinstalar no instante em que o agente punha a recuperação podia deixá-la para trás, e ela o traria de volta | Ela é conferida de novo no fim da desinstalação |

## Como foi conferido

Nas máquinas do GitHub, o teste para o agente, desativa, apaga o serviço e o programa, espera voltar, confere que o servidor soube, testa a pausa e desinstala:

| Sistema | Resultado |
|---|---|
| Windows Server 2025 | passou |
| Ubuntu 24.04 | passou. Antes falhou três vezes, por erros do próprio teste, e foi investigando isso que apareceram dois defeitos do programa |
| Mac com Intel | passou. Antes falhou na reinstalação, já corrigida |
| Mac com Apple Silicon | passou |

Os quatro resultados são do código final, `46063207`. O teste adianta em dez minutos o relógio de cada problema, para não esperar os cinco de verdade. O Defender e o ClamAV leram os arquivos publicados e não acusaram nada.

Aqui, no código do último commit que mexe no programa, contra PostgreSQL 16 de teste, contando os subtestes:

| | Passaram | Falharam | Pulados |
|---|---|---|---|
| Painel e todos os pacotes, menos o do banco | 3.549 | 0 | 22 |
| Banco | 317 | 0 | 0 |

- São 33 funções de teste novas. Dos pulados, o layout e a acessibilidade rodaram à parte, em 98 páginas cada, e passaram.
- **Uma falha que não expliquei:** `TestRoboDeAprovacao`, do robô do Telegram, falhou numa das conferências e passou em mais de 430 repetições. O robô recusou como já usado um código que devia
  valer. Não mexi nessa parte. Se alguém reclamar disso, o próximo código, em 30 segundos, resolve.
- **Não foi testado:** o Apex One, a GPO num domínio de verdade (a linha dela rodou num Windows do GitHub, fora de um domínio) e, num computador inteiro, o agente travado e a versão ruim que volta para a anterior: esses dois só foram simulados.

## O que decidi sem perguntar

- **Quem é administrador continua conseguindo parar e remover.** Tirar essa permissão pareceria vírus. O que muda é que fica registrado.
- **Espera de 5 minutos antes de agir,** para não brigar com um técnico no meio de um reparo.
- **Uma devolução do programa por dia.** Se ele some de novo é o antivírus, e insistir só gera alerta.
- **Não guardei uma segunda cópia da credencial.** Numa imagem clonada, ela faria dois computadores se dizerem o mesmo.
- **Commits direto no `main` do GitHub,** como você respondeu durante o trabalho.

## O que fazer agora

1. Atualizar o servidor de teste. As migrações vão até a 0173.
2. Trocar a linha da GPO.
3. Publicar o agente para um grupo pequeno. Num deles, parar o serviço *patchd-agent* e ver se volta em 5 a 7 minutos.
4. No dia seguinte, olhar a console do Apex One e a página *Agente que parou*. Só então publicar para todos.

Continuam esperando vocês, dos dias anteriores: a BIOS de cada marca e a ISO na bancada, o script que apaga as branches já mescladas, a wiki, o certificado com a infra, o coletor do SIEM e a
proteção do `main`.

## Commits

| Hash | O que é |
|---|---|
| `096417be` | feat(recuperacao): as regras de quando pôr o agente de volta, esperar ou desistir |
| `aec02a7f` | feat(recuperacao): o agente parado, apagado, travado ou com versão ruim volta sozinho, nos três sistemas |
| `a6d860c9` | feat(recuperacao): o painel, o canal, o robô e o SIEM sabem onde o agente parou, e a GPO conserta quem perdeu tudo |
| `700884ae` | fix(recuperacao): o serviço preso em "parando", o computador sem credencial e o servidor fora do ar |
| `e0f4eda2` | fix(recuperacao): desinstalar no instante em que o agente põe a recuperação não a deixa para trás |
| `4ca9661f` | test(recuperacao): o temporizador do Linux e o motivo que o systemd dá |
| `45827d07` | fix(mac): reinstalar o agente espera o launchd terminar de descarregar o serviço |
| `aace7eab` | test(recuperacao): o programa esvaziado conta como sumido, no Linux e no Mac |
| `8a654c68` | docs: relatório e plano da recuperação do agente |
| `46063207` | fix(recuperacao): o agente visto de pé por um instante não conta como recuperado, e a parada pedida fica sempre anotada |
| `e5ace2d2` | docs: os dois defeitos que o teste do Linux achou |
| (este) | docs: o resultado final nos três sistemas |
