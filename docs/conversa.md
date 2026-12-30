# Conversa antes do acesso remoto

Pronta em 30/12/2026. Precisa do agente desta versão e da Central ligada (ela vem ligada); não há nada para configurar.

O técnico abre uma conversa com quem está no computador **agora**, antes de pedir para ver a tela: para
tentar resolver por ali mesmo, ou para explicar por que precisa acessar.

Quem começa é sempre o técnico, a partir da página do computador. Não é um lugar para abrir chamado:
não há fila, e o ITSM continua sendo a porta de entrada.

## Como funciona

1. Na página do computador, **Conversar com a pessoa**: o técnico escreve a primeira mensagem (o que
   precisa, com o número do chamado se houver) e abre a conversa.
2. O servidor chama o computador pelo canal em tempo real. Em segundos, a página da conversa abre para
   quem está na tela, com um aviso no ícone da Central, o usuário do técnico e o lembrete de que **a TI
   nunca pede senha**.
3. Os dois escrevem. As mensagens novas aparecem sozinhas, sem recarregar a página.
4. O técnico termina dizendo como acabou: **Resolvido sem acessar**, ou segue para a
   [Tela remota](tela-remota.md), pedida na própria conversa: quem pediu, o motivo, por quanto tempo e se é só para ver
   aparecem nela antes da pergunta na tela. A conversa continua aberta durante o acesso, numa outra aba.
   A pessoa também pode encerrar quando quiser.

**Computadores › Inventário e programas › Acesso remoto** mostra as conversas abertas agora e, nos últimos 30 dias, quantas se
resolveram sem acessar, quantas seguiram para o acesso e quantas ficaram sem resposta.

## O que o painel diz enquanto isso

| Situação | O que quer dizer |
|---|---|
| Chamando | o computador ainda não mostrou a conversa |
| Na tela de EXEMPLO\ana.souza | a página abriu para essa conta |
| Apresentando em tela cheia | há uma apresentação: chegou um aviso, e a página abre quando ela terminar |
| Respondeu | a pessoa escreveu |
| Sem ninguém | o computador está desligado, ou ninguém está com a sessão aberta |

A pessoa que fecha a página recebe um aviso no ícone a cada mensagem nova, e o painel diz que a página não está aberta.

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
não ficou gravada, e a que ficou não dá erro. Foram trocados por peças de teste só o ícone, a abertura do navegador e a identificação da conta. Num computador da instituição, com o ícone e o
navegador de cada um, ainda não.
