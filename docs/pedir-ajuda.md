# Pedir ajuda

Quem usa o computador pede ajuda pela Central (o ícone perto do relógio › **Pedir ajuda**) e a
equipe de TI recebe o pedido com o computador já identificado: ninguém precisa ditar o nome da
máquina, o IP ou a versão do sistema. Não substitui o sistema de chamados da instituição: é o
caminho curto para quem já tem o patchd na máquina.

**Já há um ITSM em uso?** Deixe isto desligado e veja [itsm.md](itsm.md): a Central leva ao sistema de vocês, e nenhuma
segunda fila aparece.

## Ligar

Vem **desligado**. Em Configuração › Parâmetros › Atendimento:

- **Pedir ajuda pela Central** (`PATCHD_AJUDA`): desligado; ligado com o diagnóstico automático;
  ou ligado sem ele. Ligue quando houver quem atenda.
- **Aviso na aba Ajuda** (`PATCHD_AJUDA_AVISO`): um texto curto que a aba mostra sempre, como o
  horário de atendimento e o ramal para urgência.

- **Foto da tela no pedido de ajuda** (`PATCHD_AJUDA_FOTO`): ligada. Veja *Mostrar a tela*, abaixo.
- **Correções que a pessoa pode pedir** (`PATCHD_AJUDA_CORRECOES`): nenhuma, até você marcar. Veja
  *Tente resolver agora*, abaixo.

A aba aparece nos agentes desta versão em diante. O autoatendimento precisa estar ligado no
servidor (é ele que abre a Central).

Antes de pedir, a pessoa pode procurar em [Como fazer](como-fazer.md), os guias que a TI escreve.

## Tente resolver agora

Boa parte dos pedidos é "a impressora não imprime" e "o site não abre", e se resolve com a mesma
[correção rápida](correcoes-rapidas.md). Com alguma marcada nos Parâmetros, a aba **Pedir ajuda** mostra as
correções antes do formulário: a pessoa toca em **Tentar**, o computador faz em segundos e a página diz o
que fazer em seguida ("Mande imprimir de novo"). Não resolveu? O formulário está logo abaixo.

As mesmas correções aparecem em [Resolver um problema](resolver.md), onde o computador confere antes qual delas serve. Ali
elas valem também com os pedidos de ajuda desligados.

| Pode ser liberada | O que a pessoa lê |
|---|---|
| Destravar a impressão (`impressao`) | A impressora não imprime |
| Limpar o cache de DNS (`dns`) | Um site ou sistema não abre |
| Acertar o relógio (`relogio`) | O relógio está errado |
| Iniciar serviços essenciais parados (`servicos`) | O som, a rede ou a impressão pararam |

- As outras do catálogo (política de grupo, Windows Update, bloquear a tela, as de segurança) não podem ser
  liberadas: continuam com quem atende.
- É o mesmo job do atendimento: leva só o nome da correção, assinado, uma por vez. Até 4 por hora em cada
  computador; a que acabou de dar certo não se repete em 10 minutos.
- Destravar a impressão apaga a fila do computador inteiro. Num computador que várias pessoas usam ao mesmo
  tempo, pense antes de liberar.
- Quem atende vê no pedido **A pessoa já tentou**, com o resultado. O motivo técnico de uma falha fica com a
  TI (aba Tarefas); a pessoa lê só que não deu certo.
- **Números do atendimento** diz quantas vezes as pessoas tentaram sozinhas e em quantas não precisaram abrir
  pedido nas 24 horas seguintes. Na trilha: `ajuda.corrigir`.
- Pelo terminal: `patchd-agent selfservice help-fix` mostra o que está liberado, e `-fix impressao` pede.

## Mostrar a tela

*"Apareceu um erro."* Qual? Num pedido aberto, a pessoa abre **Mostrar a tela à TI** e manda até 3 fotos:

- **No Windows:** clica em **Fotografar a tela em 8 segundos** e abre a janela com o problema. A foto é do
  monitor em que estiver o mouse.
- **Em qualquer sistema:** escolhe uma imagem do computador (PNG ou JPEG, até 20 MB).

Nos dois casos ela vê a foto e decide: **Mandar à TI**, **Tirar outra** ou **Não mandar**. Até ali, a imagem
está só na memória da Central, por no máximo 10 minutos.

Quem atende vê as fotos no topo do pedido. A resposta pronta *Mande a tela* pede uma. O canal e o robô do
Telegram dizem que chegou uma foto; a imagem não vai para lá.

Sobre a imagem:

- Só o perfil atendimento e o admin abrem. O perfil leitura vê quantas há, e não a imagem. A primeira vez que
  cada um abre uma foto fica na trilha (`ajuda.foto`).
- O servidor não guarda o arquivo recebido: abre a imagem e grava outra, sem nada escondido.
- Some **30 dias** depois de o pedido encerrar, com qualquer prazo de retenção.
- O agente nunca fotografa sozinho, e a TI não consegue pedir a foto por conta própria. Para ver a tela ao vivo,
  use a [tela remota](tela-remota.md), com o aceite da pessoa.

## O caminho de um pedido

1. A pessoa escolhe o assunto, conta o que está acontecendo e, se quiser, deixa o ramal.
2. O pedido entra em **Pedidos de ajuda** (menu do painel, com o número dos que ninguém assumiu) e
   no canal do Telegram, com o botão **Abrir e assumir**. No e-mail (`ajuda` em
   `PATCHD_NOTIFY_EVENTS`) vão só o assunto, a pessoa e o computador, sem o texto.
3. Com o diagnóstico automático, o agente lê o estado do computador na mesma hora
   ([diagnostico.md](diagnostico.md): só leitura). O resumo entra no pedido.
4. A página do pedido mostra o texto, o contato, o computador como está agora (ligado, IP, local,
   quem está conectado, disco cheio, atualizações, programa não autorizado) e os outros pedidos
   dele. Os botões levam ao diagnóstico, às correções, à segurança e aos programas.
5. A resposta aparece na Central, e o ícone avisa em até 5 minutos. A pessoa responde ali mesmo
   (**Responder à TI**): a mensagem entra no pedido, e a fila mostra **a pessoa respondeu**.
6. Resolvido, ela tem 7 dias para dizer **Não resolveu? Conte o que falta**: o pedido volta para
   quem o resolveu, com o histórico, em vez de nascer outro do zero.

| Ação | O que faz | A pessoa vê |
|---|---|---|
| Assumir | O pedido fica com você (dá para assumir o de outra pessoa) | seu usuário |
| Responder | Manda uma mensagem; se ninguém assumiu, você assume | sim |
| Anotar | Nota para a equipe | não |
| Encaminhar ao N2 | Vai para a fila do N2, com o que já foi feito | não |
| Passar para um colega | O pedido fica com ele | com quem está |
| Devolver ao N1, à fila | Volta para alguém assumir | não |
| Resolver | Encerra, com o que foi feito | sim |
| Reabrir | Volta com você | sim |

Quem pediu pode encerrar: **Já resolveu, pode encerrar**.

**Como foi o atendimento?** No pedido resolvido, por 7 dias, a pessoa responde com um toque: 👍 ou 👎, e um comentário se
quiser. A avaliação aparece no pedido, na aba Encerrados e em *Números do atendimento* (quantos por cento gostaram, entre
os que responderam). O 👎 chega no privado de quem atendeu, com o comentário: é a hora de ligar de volta. Se o pedido volta
com "não resolveu", a avaliação sai e a pessoa pode avaliar de novo. Os números não separam a avaliação por pessoa da TI.

Se duas pessoas mexem no mesmo pedido ao mesmo tempo, a segunda recebe o aviso de que ele mudou.

A fila vem na ordem de quem espera a TI: primeiro *Algo suspeito* sem ninguém, depois os retornos combinados que
chegaram na hora, os outros que ninguém assumiu, os que a pessoa respondeu, o resto e, no fim, os que têm retorno
marcado para depois; em cada grupo, o mais antigo na frente.

### As perguntas certas

Boa parte da primeira resposta da TI é uma pergunta: *qual impressora? que mensagem aparece?* Ao escolher o
assunto, a Central mostra duas ou três perguntas curtas, só daquele assunto e todas opcionais. As respostas
entram no texto do pedido, uma por linha:

```
Desde cedo não sai nada
Impressora: a do corredor do 2º andar
Outra pessoa imprime: sim
```

No **pedido por telefone**, a página mostra as mesmas perguntas para quem atende fazer na ligação.

Não há nada para ligar. Na linha de comando e com um agente anterior, o pedido é como antes.

## Combinar um retorno

*"Ligo amanhã às 9h."* No pedido, **Combinar um retorno** guarda isso no lugar da memória de quem atende: em 30
minutos, 1 ou 3 horas, amanhã ou segunda às 9h, ou num dia e hora escolhidos (até 60 dias), no fuso do painel.

- O pedido fica com quem combinou e vai para o **fim da fila**: até a hora, ele não pede nada de ninguém.
- A pessoa vê a data na Central, com o que ficou combinado.
- Na hora, o pedido volta para o **começo da fila**, com **retornar agora**, e o robô lembra no privado de quem
  combinou (sem o Telegram dele, no canal).
- Responder depois da hora conta como o retorno. Resolver, encaminhar ou devolver desmarca. Se a pessoa escrever
  antes, o pedido sobe na fila do mesmo jeito.
- A aba **Retornos** mostra todos, do mais próximo para o mais distante.

## Passar para um colega

O turno acabou, começam as férias, ou outra pessoa conhece melhor o caso:

- **Um pedido:** na página dele, **Passar para um colega**, com o que ele precisa saber.
- **Todos os seus:** na aba **Comigo**, **Passar os meus para um colega**. Desmarque os que ficam.

O pedido sai da sua lista e entra na dele, com o histórico e o retorno combinado: quem recebe é que será
lembrado. O robô avisa no privado de quem recebeu, numa mensagem só para os que foram juntos; sem o Telegram
dele, no canal. Quem pediu ajuda vê com quem está, e não vê o recado.

Na lista aparecem as contas locais de atendimento e de admin, as do AD ou do RHBK com Telegram vinculado e
quem atendeu nos últimos 90 dias. Uma conta do AD que nunca atendeu só aparece depois disso.

## Uma resposta para vários

A impressora do andar caiu e chegaram vinte pedidos. Quando o painel percebe que **parece um problema só**, o
quadro no topo da fila traz **Responder a todos**. Para escolher à mão, **Responder a vários de uma vez**, no fim
da fila, põe uma caixa em cada pedido.

- A página mostra os escolhidos, para desmarcar o que for outro caso, e pede um texto só. `{nome}` vira o
  primeiro nome de cada pessoa, e as respostas prontas estão ali.
- **Responder a todos** (os que ninguém assumiu ficam com você), **Resolver todos** ou **Anotar em todos**. Até
  100 por vez.
- Cada pedido guarda a sua resposta e o seu histórico, como se fosse um por um. Quem ainda tiver o problema usa
  *Não resolveu?* no próprio pedido.
- O que não deu (alguém encerrou no meio, ou mudou) volta na tela, com o motivo e o texto escrito.

Para avisar quem ainda não pediu, há o [aviso da TI](avisos.md).

## Quando a pessoa liga

**Pedidos de ajuda › Pedido por telefone.** Digite um pedaço do nome de quem ligou ("maria conc"), o nome do
computador, o IP ou o patrimônio da etiqueta. Aparecem a pessoa, o computador e o lugar, com quem está ligado
agora na frente. **É este** abre o formulário:

- O assunto, o que está acontecendo e o ramal. O diagnóstico do computador sai na hora, se você deixar marcado.
- O pedido já nasce **com você**. Para outra pessoa atender, marque *Deixar na fila*.
- Resolveu na ligação? Escreva em **O que foi feito**: o pedido já nasce resolvido, entra nos números e serve
  de *Já resolvido assim* para o próximo.
- Se aquele computador já tem pedido aberto, a página avisa: talvez seja o mesmo caso.
- Computador novo, celular, impressora: **Abrir sem computador**.

A pessoa acompanha pela Central, como se ela mesma tivesse pedido. Só quem aparece como usuário daquele
computador entra com a conta; um nome digitado à mão não dá acesso ao pedido a ninguém.

Só com o **Pedir ajuda** ligado. Nos números, os pedidos por telefone aparecem à parte e não
entram no tempo até alguém assumir. A ficha do computador também tem **Abrir pedido**. Na trilha:
`ajuda.telefone`.

## Pelo terminal

Em Linux sem ambiente gráfico, ou numa sessão remota, o pedido sai pela linha de comando, na sessão
da pessoa (sem `sudo`: a conta de sistema não usa a Central):

```bash
patchd-agent selfservice help                                            # os seus pedidos e as respostas
patchd-agent selfservice help -subject internet -detail "Sem rede desde cedo" -contact "ramal 1234"
patchd-agent selfservice help-reply -id 12 -detail "Continua igual"
patchd-agent selfservice help-close -id 12                               # já resolveu
patchd-agent selfservice help-rate -id 12 -rating bom                    # o que achou do atendimento
patchd-agent selfservice notices                                         # os avisos da TI
```

## Atalhos na página do pedido

- **Por onde começar:** o roteiro do assunto (o que perguntar, onde olhar) e as
  [correções rápidas](correcoes-rapidas.md) que costumam resolver. Pedir a correção por ali deixa uma
  nota no histórico: quem receber o caso sabe o que já foi tentado. O assunto *Outro* não tem roteiro.
- **O que mudou pouco antes:** "ontem funcionava". Até seis mudanças do computador nos três dias antes do pedido: programas
  instalados, atualizados ou removidos, tarefas da TI, alertas, segurança que piorou. O programa que a pessoa citou vem na
  frente, com **citado no pedido**. Não aparece quando nada mudou. No robô, as duas primeiras.
- **Já resolvido assim:** até três soluções de pedidos parecidos do último ano, tiradas do que a equipe
  escreveu ao resolver. Vêm antes as deste computador, as com mais palavras em comum e as que serviram
  mais vezes. **Usar este texto** põe a solução na caixa. Quanto melhor o texto de quem resolve, mais
  ele ajuda o próximo; "ok" e "feito" não contam. No robô, as duas primeiras vêm no pedido.
- **Respostas prontas:** um toque põe o texto na caixa, com o primeiro nome da pessoa no lugar de
  `{nome}`, para ajustar antes de mandar. O patchd vem com seis; em **editar**, o admin grava as da
  equipe, e aí ficam só elas. Na trilha: `ajuda.resposta_pronta`.
- **Algo suspeito** (golpe, vírus): a pessoa recebe na hora o que não fazer (não clicar, não digitar a
  senha, não desligar), o pedido vai para a frente da fila e o canal toca mesmo no horário de silêncio.

No Telegram, o pedido traz os botões das duas primeiras correções do assunto.

Na fila, **Computadores que mais pedem** lista os que abriram três pedidos ou mais em 30 dias, com o
assunto que mais se repete: vale olhar a causa em vez de resolver de novo.

## Números do atendimento

**Pedidos de ajuda › Números do atendimento**, dos últimos 7, 30 e 90 dias ou do último ano: quantos
pedidos chegaram (e a diferença para o período anterior), o tempo até alguém assumir e até resolver, quanto ficou no N1,
quantos voltaram com "não resolveu"; de quê, de onde e em que horário chegam. Serve para pôr gente no
horário de pico e resolver de vez o assunto que mais se repete.

- Os tempos são os do meio (a mediana) e contam as horas corridas: noite e fim de semana entram.
- **Quem resolveu** só o administrador vê. Quem fica com os casos difíceis resolve menos e demora
  mais: use para dividir o trabalho, não para comparar pessoas.
- O CSV tem uma linha por pedido, sem o texto e sem quem pediu. Na trilha: `exportar.csv`.

## No Telegram

O que chega sozinho, uma vez cada:

| O que houve | Para onde vai |
|---|---|
| Pedido novo | canal; mais de quatro de uma vez (uma pane) viram uma mensagem só, com quantos de cada assunto e os suspeitos na frente |
| A pessoa respondeu, mandou uma foto da tela ou disse que não resolveu | conversa privada de quem atende; sem o Telegram dele vinculado, canal |
| A pessoa encerrou (já resolveu) | conversa privada de quem atende |
| Encaminhado ao N2, com o que já foi feito | canal; no e-mail, sem o texto |
| Um colega passou pedidos para você | sua conversa privada; sem o Telegram vinculado, canal |
| Ninguém assumiu em uma hora | canal, um lembrete só por pedido |
| Vários pedidos parecidos na última hora ([avisos.md](avisos.md)) | canal |


`/atendimentos` mostra a fila; o botão de cada pedido abre tudo sobre ele. **Assumir** e
**Devolver à fila** valem na hora: só dizem à equipe com quem está. Responder, resolver, anotar,
encaminhar e reabrir pedem o texto e o **código do autenticador**: um Telegram roubado não fala
com quem usa os computadores em nome da TI.

**Pedido no corredor:** `/pedido maria conc` acha a pessoa pelo nome (ou o computador). Um toque escolhe quem é, outro
o assunto; o robô mostra o que perguntar, você escreve com as palavras dela e manda o código do autenticador. O pedido
nasce com você, no computador dela, com o diagnóstico, e ela vê na Central. Se já houver um aberto, o robô avisa antes.
Sem um computador no patchd, abra pelo painel.

## Segurança

- Quem pede é a conta do token do sistema de quem abriu a Central, não o que a página diz. Cada
  pessoa vê só os próprios pedidos; a conta sem domínio (Mac, Linux), só na própria máquina.
- Até 3 pedidos abertos por pessoa e 6 por computador; até 30 mensagens dela por pedido; pelo canal
  local, 5 envios em 10 minutos, somando pedidos e mensagens.
- A aba avisa para nunca escrever a senha. O texto do pedido fica no banco e no canal do
  Telegram (os primeiros 300 caracteres): quem está no canal lê.
- Na trilha: `ajuda.pedir`, `ajuda.responder`, `ajuda.foto`, `ajuda.encerrar` e `ajuda.atender`.

## Limites

- Só imagem: não anexa documento, planilha nem vídeo.
- A foto da tela pede o agente e o servidor desta versão em diante.
- A resposta da pessoa pede o agente e o servidor desta versão em diante; com um dos dois antigo, a
  Central mostra só a última resposta da TI, como antes.
- Computador sem rede não manda pedido: o aviso da aba deve trazer o ramal.
