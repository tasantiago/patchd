# Entrega automática

*Aprovei a atualização. E agora, quem instala?* O próprio patchd. Aprovar já manda: cada computador que precisa recebe a
correção no contato seguinte com o servidor, sem ninguém abrir a página dele.

Vale para o que se aprova em **Atualizações**: as correções do Windows, do Linux e do macOS, e as versões novas dos programas de
terceiros. Tanto faz aprovar pelo painel ou pelo robô do [Telegram](telegram.md).

## Quando vai

Configuração › Parâmetros › **Atualizações**. Há uma escolha para as estações e outra para os servidores:

| Escolha | O que acontece |
|---|---|
| **no próximo contato do computador** | a instalação sai na resposta do contato seguinte. É o padrão das estações (`PATCHD_ENTREGA=contato`) |
| **na janela de manutenção do prédio** | a instalação espera a [janela](implantacao-por-predio.md#janela-de-manutenção-por-prédio) do prédio do computador, definida em **Prédios e horários**. É o padrão dos servidores (`PATCHD_ENTREGA_SERVIDORES=janela`) |
| **só quando alguém pede** | a aprovação só libera: instala-se pela página do computador, pela Central ou por campanha |

O computador fala com o servidor uma vez por hora, ou no *Intervalo de check-in* que estiver em Parâmetros. Quem está desligado
recebe quando voltar.

**Servidor**, aqui, é o Windows Server e o Linux sem área de trabalho. Atualizar um servidor reinicia serviços na hora, por isso ele
espera a janela. Sem janela ativa no prédio, nada vai sozinho, e a página dele diz isso. Um Linux com agente antigo, que não informa se
tem área de trabalho, conta como servidor até o agente ser atualizado.

**Nada reinicia por causa da entrega.** A exceção é o Mac com a escolha *na janela*: dentro dela, ele instala o macOS e reinicia se
ninguém estiver usando ([Atualizar o macOS](macos.md#atualizar-o-macos)).

## Ao aprovar

O formulário traz **Entregar já a cada computador que precisa**, marcado. Desmarque para só aprovar e levar aos poucos, numa campanha com
piloto.

**Uma campanha não segura o que já vai sozinho,** nem com piloto. A conferência dela diz quais atualizações estão assim, e o botão **Parar a
entrega e levar só por campanha** resolve ali mesmo: elas continuam aprovadas, e deixam de ir sozinhas no parque todo.

**O que já estava aprovado antes desta versão não vai sozinho.** Atualizar o servidor não instala nada no parque. A lista de Patch mostra
quantas aprovações estão assim, e **Conferir e entregar também** liga todas, depois de mostrar o que são e em quantos computadores.

## Acompanhar

A página da correção tem o cartão **Entrega**: quantos já instalaram, quantos estão com ela agora, quantos esperam e quantos não
conseguiram. Na tabela, cada computador traz a situação e o motivo. A aba **Pendências** do computador responde o mesmo para ele. Nos
Macs, a situação dos programas fica em **Macs › Programas**.

**Parar a entrega** mantém a correção aprovada e não a manda a mais ninguém; o que já está com os computadores segue até o fim. Revogar a
aprovação também cancela o que esperava a janela.

No Windows e no macOS, uma atualização fecha muitas CVEs. Ligar, parar e retomar, na página de qualquer uma delas, valem para a atualização
inteira. Revogar é só da CVE: a atualização continua indo enquanto houver outra aprovada, e a página avisa.

## O que a entrega faz em cada caso

| Situação | O que acontece |
|---|---|
| há uma instalação em andamento, de quem for | espera ela terminar |
| deu certo, mas a avaliação ainda mostra a pendência | tenta de novo depois de 24 horas |
| o Windows já instalou e só falta reiniciar | não manda de novo; a tela diz o que falta |
| não deu certo | tenta de novo depois de 24 horas, até três vezes |
| adiou: programa aberto, reunião, outra instalação | tenta de novo em uma hora, ou quando o programa fecha; depois de 24 adiamentos, uma vez por dia |
| o Mac já tem a encomenda do macOS | não manda outra: ele cuida dela até o fim, e a pessoa escolhe a hora ([macOS](macos.md#atualizar-o-macos)) |
| o computador desligou no meio | vai de novo no contato seguinte |
| alguém cancelou | não insiste até haver aprovação nova |
| o instalador de pacotes do Linux está quebrado | espera o [conserto](linux.md#quando-nada-instala-nem-atualiza) |
| o computador está [isolado](isolar.md) | espera voltar à rede |

O [não atrapalhar](nao-atrapalhar.md), quando ligado, vale aqui como nas campanhas.

## Quando muitos não conseguem

A entrega de uma correção **para sozinha** quando ela falha em cinco computadores ou mais, e eles são pelo menos metade dos últimos vinte em
que ela terminou; de cada computador, vale a última tentativa. As outras correções seguem, também nos computadores que precisam das duas. O que
esperava a janela dos servidores é cancelado.

O aviso aparece na lista de Patch e na página da correção, e vai ao canal do Telegram ou por e-mail, junto com o das campanhas pausadas. Ele
diz quem aprovou.
Correções que foram nos mesmos pedidos param juntas e vão num aviso só: pode ter sido uma delas que segurou as outras.

**A parada dura até alguém retomar.** Veja o motivo, conserte, e use **Retomar a entrega** na página da correção, ou **Retomar as N** na lista:
a conta recomeça. Quem falha costuma terminar antes de quem instala; por isso, se os computadores que já estavam com a correção conseguirem, ela
volta sozinha.

**E quando instala, mas faz mal?** O programa que passou a fechar sozinho depois da atualização aparece em
[Lentidão e quedas](lentidao.md#começou-depois-de-uma-atualização), no alto da página da correção e no canal. A entrega não para sozinha por isso: use
**Parar a entrega**.

## Limites

- **Programa de terceiros:** a entrega atualiza quem já tem o programa. Instalar em quem não tem é da
  [padronização](padronizacao.md), da campanha ou da Central.
- **Programas dos repositórios do Linux, do Snap e do Flatpak** não têm versão a aprovar, e por isso não passam por aqui.
- Vão até cinco programas por contato, um pedido para cada; os outros vão no seguinte. As correções do sistema vão juntas, as exploradas
  primeiro: até 100 pacotes no Linux e 20 KBs no Windows.
- Sem a chave dos jobs no servidor, nada vai sozinho.

## Para quem audita

Quem pede é `entrega automática`. O pedido tem a mesma assinatura e as mesmas conferências de uma campanha, e o agente ainda confere na
busca dele antes de instalar.

| Na auditoria | O que é |
|---|---|
| `patch.aprovar`, `terceiros.aprovar` e os lotes, com "vai sozinha" no fim | quem aprovou também mandou instalar |
| `entrega.automatica` | cada pedido criado: o computador e o que ele leva |
| `patch.entrega`, `terceiros.entrega` | alguém ligou, parou ou retomou |

Pela linha de comando, `patchd-server package approve -app ID -version V -entregar` aprova e manda.
