# Conversa antes do acesso remoto

Pronta em 30/12/2026. Precisa do agente desta versão e da Central ligada (ela vem ligada); não há nada para configurar.

O técnico abre uma conversa com quem está no computador **agora**, antes de pedir para ver a tela: para
tentar resolver por ali mesmo, ou para explicar por que precisa acessar.

Quem começa é sempre o técnico, a partir da página do computador. Não é um lugar para abrir chamado:
não há fila, e o ITSM continua sendo a porta de entrada.

## Como funciona

1. Na página do computador, **Conversar com a pessoa**: o técnico escreve a primeira mensagem (o que
   precisa, com o número do chamado se houver) e abre a conversa.
2. O servidor chama o computador pelo canal em tempo real. Em segundos, a conversa aparece para quem está na
   tela, com o usuário do técnico e o lembrete de que **a TI nunca pede senha**: no Windows, numa **janela perto do
   relógio**; no Mac e no Linux, na página da Central, com um aviso no ícone.
3. Os dois escrevem. As mensagens novas aparecem sozinhas, sem recarregar a página.
4. O técnico termina dizendo como acabou: **Resolvido sem acessar**, ou segue para a
   [Tela remota](tela-remota.md), pedida na própria conversa: quem pediu, o motivo, por quanto tempo e se é só para ver
   aparecem nela antes da pergunta na tela. A conversa continua aberta durante o acesso, numa outra aba.
   A pessoa também pode encerrar quando quiser.

**Computadores › Inventário e programas › Acesso remoto** mostra as conversas abertas agora e, nos últimos 30 dias, quantas se
resolveram sem acessar, quantas seguiram para o acesso e quantas ficaram sem resposta.

## A janela perto do relógio (Windows)

Aparece por cima das outras, no canto do monitor em que a pessoa está trabalhando, e **não tira o teclado** de quem está
digitando. Tem as mensagens, três respostas prontas até a pessoa escrever ("Pode falar", "Só um minuto", "Pode me
ligar?"), o campo de escrever (Enter envia, Shift+Enter pula linha) e **Encerrar a conversa**, que pede um segundo
clique. Dá para arrastar pelo cabeçalho. Minimizada, vira uma **bolinha** com as iniciais do técnico, e a mensagem nova
fica marcada nela.

**Para quem tem mais de um monitor**, enquanto a pessoa não percebe:

- cada um dos **outros** monitores mostra um cartão no canto, com o nome do técnico, o começo da mensagem e **Responder
  aqui**, que traz a conversa para aquele monitor;
- a **borda de todos os monitores** acende devagar, em laranja, por uns 4 segundos;
- toca o som de mensagem do próprio Windows (o que a pessoa escolheu, ou nenhum) e o botão da barra de tarefas pisca.

Clicar, escrever ou parar o mouse em cima da janela já conta como percebido, e tudo isso some. Sem sinal, a chamada se
repete aos 25 segundos, 1 minuto depois e 2 minutos depois; depois disso, só os cartões ficam. Quem saiu da mesa é chamado
quando volta a usar o computador. Já na conversa, a mensagem nova só toca. Com uma apresentação em tela cheia, nada
aparece por cima dela.

O pedido para ver a tela (ou para rodar comandos), **com conversa ou sem ela**, também acende a borda e põe os cartões,
que dizem para responder **Sim ou Não na pergunta do Windows**: ela aparece num monitor só, e tem 1 minuto. A resposta
continua sendo só nela.

Se a janela não puder abrir, a conversa abre no navegador, como no Mac e no Linux.

## O que o painel diz enquanto isso

| Situação | O que quer dizer |
|---|---|
| Chamando | o computador ainda não mostrou a conversa |
| Na tela de EXEMPLO\ana.souza | a conversa apareceu para essa conta |
| Viu a conversa | a pessoa mexeu na janela, e ainda não respondeu (só no Windows) |
| Conversando | a pessoa escreveu |
| Apresentação em tela cheia | há uma apresentação: a conversa aparece quando ela terminar |
| Não está com a conversa à mostra | a pessoa minimizou a janela, ou fechou a página; a mensagem nova chama de novo |
| Ainda não apareceu para ninguém | o computador está desligado, ou ninguém está com a sessão aberta |

**Chamar a atenção** repete a chamada inteira na hora (borda, cartões, som, e a janela treme se já estava à mostra); no Mac
e no Linux, a página abre de novo. Só quem está na conversa tem o botão, uma vez a cada 15 segundos, e a trilha guarda.

Se ninguém ler, o [recado na tela](mensagem.md) continua ao lado: ele não depende da Central.

## Regras

- **Conversar não dá acesso.** A Tela remota continua pedindo a autorização na tela da pessoa, com "Não"
  como padrão. A conversa só leva o motivo.
- **Com quem.** A conversa é de uma conta só: a primeira com a sessão ativa a receber, ou a que o técnico
  escolheu quando há mais de uma pessoa no computador. Quem diz qual é a conta é o agente, pelo que o
  sistema informa, e não a página. Outra conta do mesmo computador não lê nem escreve.
- **Uma por vez** em cada computador. Outro técnico vê quem está conversando.
- **Só texto**, de até 1.000 caracteres por mensagem. Sem anexo, e um endereço escrito não vira link.
- **Quem pode começar:** o atendimento e o admin ([perfis.md](perfis.md)). Pedir a tela continua só do admin.
- **Meia hora sem mensagem** encerra a conversa.
- **30 conversas por hora**, no máximo, por técnico: cada uma abre uma página na tela de alguém.
- **Depois de um acesso autorizado**, a conversa termina sempre como "seguiu para o acesso remoto": não dá para
  marcá-la como resolvida sem acessar. A recusa da pessoa não conta como acesso.
- **Guarda:** o texto fica 30 dias, na página do computador, e sai com a limpeza do banco. A trilha guarda
  quem abriu, com quem, quando e como terminou, e não o texto.

## Por dentro

- Nada novo escuta no computador, e nenhum comando roda nele. O servidor diz ao agente, na resposta do
  check-in, que há uma conversa esperando; o agente só responde à Central de quem está com a sessão ativa.
- A Central pergunta ao agente da própria máquina, de poucos em poucos segundos, se há conversa. A pergunta
  não sai do computador: só com uma conversa aberta o agente fala com o servidor.
- Não há job, e a assinatura dos jobs não muda: a conversa é texto mostrado numa página, e não algo que o
  agente executa.
- A janela é da própria Central (`internal/chatwin`), feita só com o que o Windows oferece a qualquer programa: não há
  programa novo, biblioteca de fora, navegador embutido nem nada instalado. Ela não captura a tela nem lê o teclado das
  outras janelas.
- O agente anuncia `conversa-v1`. No anterior, o painel oferece o recado na tela.

## O que já existia, e por que não bastava

| Peça | Falta para conversar |
|---|---|
| Recado na tela | não tem resposta |
| Pedido de ajuda | quem começa é a pessoa, nasce uma fila, e vem desligado onde há ITSM |
| Pergunta da Tela remota | só Sim ou Não, em um minuto |

## Teste

De ponta a ponta, com o painel, o servidor, o agente, o canal local e a Central de verdade, e as duas páginas no
Chromium: a mensagem chega ao outro lado em cerca de 1 segundo, e o que a pessoa estava digitando não se perde.
Cada página e cada ação, dos dois lados, também foi repetida com cada consulta do banco falhando: a mensagem que deu erro
não ficou gravada, e a que ficou não dá erro. Foram trocados por peças de teste só o ícone, a abertura do navegador e a
identificação da conta.

A janela foi aberta num Windows Server 2025 de verdade, no CI, com o monitor dele e com a tela repartida em três: chegar,
responder, minimizar, ser chamada, trocar de monitor, o pedido da tela e o fim, com foto de cada passo. A Central com a
janela também, com o clique da pessoa chegando ao agente. Repetir cada ação não deixa janela nem recurso do Windows para
trás. O ClamAV, as regras do YARA e o Defender não acusaram a Central com ela dentro.

**Não foi conferido:** três monitores físicos, com zoom diferente em cada um (só simulados, no Wine), o som, o leitor de
tela, e um computador da instituição com o antivírus dela.
