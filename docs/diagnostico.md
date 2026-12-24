# Diagnóstico da máquina para o atendimento

A aba **Diagnóstico** da máquina (e o `/diagnostico` do robô do Telegram) responde a primeira
pergunta de um chamado: **o que está errado nesta máquina, e o que eu faço?** Um botão pede; o
agente lê, sem mudar nada, o que costuma explicar um chamado; o servidor diz o que achou, do
pior para o melhor, com o próximo passo de cada item.

Com a máquina no canal em tempo real, a resposta leva menos de um minuto.

## O que é lido

| Bloco | Windows | Linux | macOS |
|---|---|---|---|
| Rede: roteador, ping dele, cada DNS da placa respondendo pelo nome do servidor, Wi-Fi, velocidade do cabo, proxy | sim | sim (sem proxy) | sim (sem Wi-Fi e proxy) |
| O que o próprio sistema acha da saída para a internet: há, não há, ou a rede pede uma confirmação antes (hotel, visitantes, firewall) | sim | sim (NetworkManager) | — |
| Quedas da rede em 7 dias: quantas, a hora de cada uma e em quanto tempo voltou | sim | sim (NetworkManager, systemd-networkd) | — |
| Servidor do patchd: responde? em quanto tempo? o relógio bate? | sim | sim | sim |
| Domínio e canal seguro (relação de confiança) | sim (`nltest`) | só se está no domínio (`realm`) | só se está no domínio |
| A conta de quem está conectado: bloqueada, desativada, com a senha vencida ou perto de vencer | sim (domínio e local) | só a local, a senha (`passwd -S`) | — |
| Certificados digitais: o da pessoa (e-CPF, e-CNPJ) e o do computador (VPN, Wi-Fi), vencidos ou vencendo em 30 dias | sim | — | — |
| Serviços automáticos parados ou em falha | sim | sim (`systemctl`) | — |
| Impressão: serviço, fila, impressoras | sim | sim (CUPS) | sim (CUPS) |
| Pastas de rede: cada unidade mapeada abre, com a conta da pessoa? | sim | as montadas, até a porta do servidor | as montadas, até a porta do servidor |
| Erros do log nas últimas 24 h, agrupados | System e Application | `journalctl` | — |
| Quedas em 7 dias: tela azul, falta de energia, programa que fecha sozinho, erro de disco, falta de memória | sim | sim ([onde cada distribuição guarda](linux.md#programa-que-fecha-e-computador-que-desliga)) | sim (relatórios de falha) |
| Quanto demora para ligar e o que atrasa ([lentidao.md](lentidao.md)) | sim | sim (`systemd-analyze`) | — |
| Processos que mais pesam, CPU e memória | sim | sim | sim |
| Saúde dos discos (o que o próprio disco informa) | sim | com o `smartctl` instalado | disco 0 |
| Bateria do notebook | sim | sim | sim |
| Gerenciador de pacotes travado, `/boot` cheio, disco que passou para só leitura ([linux.md](linux.md)) | — | sim | — |

Entram também o que o servidor já sabia: espaço em disco do último check-in e reinício pendente.

**A conta:** com a sessão já aberta, a conta bloqueada ou com a senha vencida se esconde: a pessoa diz que
a impressora sumiu ou que a pasta não abre. O agente pergunta ao controlador de domínio com a conta da
própria máquina, como o `net user /domain`: nenhuma senha de serviço no servidor, e nada muda na conta.
Desbloquear continua sendo no diretório.

**Os certificados:** "não consigo assinar" e "o sistema não me deixa entrar" muitas vezes são o certificado
digital vencido. O agente lê o repositório Pessoal do computador e o de cada pessoa com sessão aberta (este,
com a identidade dela: o agente não abre por conta própria um caminho que a pessoa controla). Só saem o nome,
quem emitiu e a validade: nunca a chave, e o CPF ou CNPJ que a ICP-Brasil põe no nome é cortado antes de
sair do computador. O vencido que já tem um mais novo com o mesmo nome não é citado, nem os que o próprio
Windows cria e renova.

**As pastas de rede:** "o M: sumiu" pode ser o servidor fora, o nome que não se acha, a pasta que mudou de lugar,
a permissão, a senha velha guardada ou o relógio errado, e cada um se resolve de um jeito. O agente vê se o servidor
responde e, se sim, abre a pasta **com a identidade da pessoa** (nunca com a dele), como ela faria. Diz qual é o caso e
o que fazer; o servidor que não responde é um achado só, com todas as pastas dele. Só vê as unidades que o Windows
refaz a cada logon, de quem está com a sessão aberta. O endereço da pasta aparece no resultado; o que há dentro, não.

**A rede que cai:** "cai toda hora" é difícil de provar, e quem atende chega quando já voltou. O próprio sistema anota cada vez
que a rede some e volta; o agente conta as de 7 dias, com a hora e quanto durou. Só conta a que **voltou em até 10 minutos, na
mesma rede**: quem levou o notebook para a reunião demora mais. Suspender, desligar, reiniciar e desligar o Wi-Fi de propósito
não contam. A partir de três, vira atenção. **Compare as horas com as dos vizinhos:** iguais, é o switch ou o ponto de acesso;
só neste, é o cabo, a tomada ou a placa. O cabo a 10 Mbps também é dito: é quase sempre um par rompido. A 100, a placa pode
estar atrás de um telefone IP ou de um switch antigo, e fica só como informação.

**O que não é lido:** nome de documento da fila de impressão ou de quem imprimiu, título de
janela, linha de comando de processo, conteúdo de arquivo. As impressoras conectadas pela rede
no perfil de cada pessoa não aparecem (o agente roda como sistema).

## Corrigir

O problema que tem correção pronta traz o botão ao lado (impressão, DNS, relógio, serviços). Veja
[correcoes-rapidas.md](correcoes-rapidas.md). Depois, **Diagnosticar de novo** confirma.

## Quem pode

- Pedir: o atendimento e o admin ([perfis.md](perfis.md)). No robô, a conta vinculada, **sem o código do autenticador**: é só leitura,
  como o `/maquina`. Cada pedido fica na trilha (`job.criar`).
- Ver o resultado: qualquer perfil do painel. As mensagens do log do sistema (podem citar
  arquivos e contas) só aparecem para eles.

## Comparar

Ficam os 10 últimos diagnósticos de cada máquina, em **Diagnósticos anteriores**. O que não
aparecia no diagnóstico anterior vem marcado como **novo**: bom para conferir se a correção
resolveu, ou para ver o que piorou desde o último chamado.

## Como funciona

- O job `diagnostico` é assinado como os outros e não leva parâmetro nenhum: o que o agente lê é
  fixo no código (`internal/diag`). O agente anuncia `diagnostico-v1`; ao anterior, o servidor
  não manda o job, e a aba diz para atualizar.
- Cada bloco tem o seu prazo e roda ao mesmo tempo que os outros: um WMI preso vira uma linha em
  "O que o agente não conseguiu ler" e não segura o resto.
- O agente manda **fatos**; quem julga é o servidor (`internal/diagnose`). Uma regra nova vale
  para todas as máquinas sem atualizar agente, e o diagnóstico guardado é relido com ela.
- O que é normal não alarma: serviço que o Windows inicia só quando precisa (parado com código
  0), roteador que não responde ping, servidor Linux ligado há meses.
- Guardado em `machine_diagnostics` (migração 0104); sai junto com o job ou com a máquina.

## Limites conhecidos

- A conta é a de quem está **conectado** no computador. Quem não consegue entrar e pede ajuda por outro
  computador não aparece ali. A conta só da nuvem (Entra ID, conta Microsoft) também não.
- O vencimento da senha vem da política geral do domínio: com uma política por grupo (PSO), a data pode
  não bater; "venceu" e "bloqueada" vêm da própria conta. Quando a data calculada já passou e a
  conta diz que a senha vale, a data não aparece.
- O certificado em token ou cartão só aparece se ele já foi ligado naquele computador. Vencido ali e renovado
  em outro token, o aviso diz para ligar o novo e diagnosticar de novo.
- O diagnóstico é um retrato do momento: um travamento que só acontece à tarde pede o
  diagnóstico à tarde.
- O canal seguro falha tanto com a confiança perdida quanto sem rede com o controlador: o texto
  avisa das duas coisas, e a linha de DNS e rede ajuda a separar.
- No CI, a coleta roda de verdade em Windows Server, Ubuntu e macOS; notebooks (bateria, Wi-Fi),
  impressoras e domínio reais não foram testados lá.
