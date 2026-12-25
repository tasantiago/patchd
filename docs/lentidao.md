# Lentidão e quedas

*"Meu computador demora para ligar."* *"O sistema fecha sozinho."* São as queixas que mais se repetem e as mais
difíceis de provar. O Windows já mede quanto cada partida demorou e anota cada programa que caiu; o patchd só
lê, junta o parque inteiro e diz por onde começar.

**Computadores › Lentidão e quedas** (qualquer perfil do painel):

| Quadro | O que responde |
|---|---|
| Programas que fecham sozinhos | Qual programa cai, em quantos computadores e em quais versões. **"Só a 2.4"** quer dizer que todas as quedas, em três computadores ou mais, vieram de uma versão só: o defeito é dela, e não dos computadores |
| O que mais atrasa a partida | Em ordem do tempo que tomaria de volta se fosse resolvido: um programa que abre junto em 800 computadores vem antes do driver que trava um |
| Computadores que demoram para ligar | Os que passam de 2 minutos (em vermelho, de 5), com o que os atrasa |
| Computadores que caem | Tela azul, erro de disco, desligamento por calor, ou 3 desligamentos sem encerrar em 7 dias |

O clique no programa mostra os computadores dele; o clique no computador abre o diagnóstico.

## Começou depois de uma atualização

*"Desde a atualização de terça, o editor fecha sozinho."* A [entrega automática](entrega-automatica.md) para quando a instalação **falha**.
Este quadro é para quando ela **dá certo e faz mal**: um programa que passou a fechar, a tela azul ou o vídeo que passou a parar, em vários
computadores, nos sete dias depois de receberem a mesma atualização.

O quadro só aparece quando há algo. Ele diz em quantos computadores começou, qual atualização eles tinham em comum, e os dois números que
separam a causa da coincidência: quantos já vinham com isso **na semana anterior**, e quantos começaram **entre os que não a receberam**. Se a
atualização ainda está indo para os outros, ele diz, e o clique leva à página onde fica **Parar a entrega**.

O mesmo aviso aparece no alto da página da correção ou do programa, e vai ao canal do Telegram e ao e-mail uma vez, junto com o das campanhas,
com o nome de quem aprovou. **O patchd não para nada sozinho:** segurar uma correção de segurança também tem risco, e quem decide é uma pessoa.

| Pergunta | Resposta |
|---|---|
| Quais atualizações entram na conta? | As que o patchd instalou, e as que o Windows e o macOS instalaram por conta própria, como o driver que o Windows Update trouxe |
| Quais não entram? | As definições do antivírus e o que se atualiza sozinho todo dia |
| Quantos computadores são precisos? | Três, num grupo pequeno; mais, quanto maior o parque e quanto mais atualizações houver para comparar |
| Entraram duas juntas. Qual foi? | O quadro lista as duas. Para saber, tire uma num computador e espere |
| Por que não apareceu? | O começo leva até 6 horas para chegar, e poucos computadores não bastam. O que já caía antes de o servidor ser atualizado para esta versão não conta como começo |

A conta é conferida em parques sorteados, de 30 a 2.000 computadores, com programas que caem de vez em quando e trinta atualizações ao mesmo
tempo. Uma atualização que derruba 15% dos computadores apareceu em todos os parques de 300 ou mais. Num de 30, ela aparece em um de cada quatro.
Alarme falso, menos de um em cada vinte parques.

O [diagnóstico](diagnostico.md) de um computador traz o mesmo, lido na hora, com o próximo passo (*"Demora para
ligar: 3 min 20 s. O que mais atrasa: políticas de grupo do computador"*). Vai junto no pedido de ajuda.

## Como é medido

| | Windows | Linux | macOS |
|---|---|---|---|
| Tempo para ligar | O registro de desempenho do próprio Windows (evento 100): as 10 últimas partidas em 30 dias | A última, pelo `systemd-analyze` | não há |
| O que atrasa | Programas, serviços, drivers e políticas que o Windows aponta (eventos 101 a 110), e o perfil da pessoa | A cadeia de serviços que segurou a partida | não há |
| Quedas (7 dias) | Registros de sistema e de aplicativos | O apport, o `systemd-coredump` ou o núcleo, conforme a distribuição ([linux.md](linux.md#programa-que-fecha-e-computador-que-desliga)) | Relatórios de falha |

- O número é o **do meio** entre as partidas medidas: uma atualização numa segunda-feira não estraga a conta. A
  partida logo depois de instalar atualizações não entra, a não ser que seja a única.
- No Windows, o tempo vai até o computador parar de trabalhar sozinho. A área de trabalho aparece antes; o
  diagnóstico mostra os dois.
- O agente lê a cada 6 horas, à parte do check-in, e nunca nos primeiros 10 minutos depois de ligar, para não
  atrasar ainda mais quem já está lento.

## O que sai do computador

O nome e a versão do programa, o componente em que ele caiu, quantas vezes e quando. Nunca o arquivo que estava
aberto, o título da janela nem o conteúdo da memória. Fica só a última leitura de cada computador
(`machine_experience`, migração 0127); as com mais de 14 dias não aparecem. Do que caiu, fica também quando começou, por 60 dias
(`crash_onsets`, migração 0146).

## Limites conhecidos

- O Windows não mede toda partida, e o Windows Server não tem esse registro. Sem medida, o computador não
  entra na conta.
- Quem só suspende ou fecha a tampa quase não gera partidas.
- Um programa que fica lento sem parar de responder não aparece.
