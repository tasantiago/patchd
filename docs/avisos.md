# Avisos da TI

*"A internet do Anexo I caiu. A operadora já foi acionada; a previsão é voltar às 14h."*

Quando algo cai para muita gente, cada pessoa abre um pedido e quem atende responde a mesma coisa
vinte vezes. O aviso aparece para quem usa os computadores antes de o pedido nascer.

## Publicar

**Pedidos de ajuda › Avisos para quem usa os computadores**, no painel. Só o admin publica e encerra;
os outros perfis veem a lista.

- **Texto:** de 5 a 300 caracteres. Diga o que houve e quando volta.
- **Para quem:** todos, ou um prédio do patrimônio.
- **Tipo:** *algo fora do ar* (amarelo, vem primeiro) ou *informação*.
- **Some sozinho em:** de 1 hora a 3 dias. Todo aviso tem hora para sumir; **Encerrar** tira antes.

Valem até 10 avisos ao mesmo tempo no parque, e cada computador mostra no máximo 5. Publicar e
encerrar ficam na auditoria (`aviso.publicar`, `aviso.encerrar`).

No Telegram, `/avisos` mostra os que estão valendo, encerra e publica, por 4 horas, para todos ou para
um prédio. `/avisos anexo` já mostra só os prédios com "anexo" no nome. Publicar e encerrar pedem o
código do autenticador.

Quando o que caiu é um sistema cadastrado em [Sistemas](sistemas.md), o aviso sai sozinho, e some quando ele volta. Vai
mexer num deles? Marque a **manutenção programada** lá mesmo: o aviso sai na véspera, muda durante e acaba com ela.

## Onde a pessoa vê

- No topo de todas as abas da Central, até vencer.
- Num balão perto do relógio, uma vez por aviso. O ícone pergunta ao servidor a cada 15 minutos: é o
  tempo que o balão pode levar.

## Parece um problema só

Na última hora, pedidos do mesmo assunto:

- de pelo menos **3 pessoas do mesmo lugar** (o prédio; sem patrimônio, a rede `/24`); ou
- de pelo menos **5 pessoas em lugares diferentes**, fora o que um lugar só já explica.

Quando três ou mais lugares passam do limite ao mesmo tempo, o problema é geral: sai um quadro só, no
lugar de um por prédio.

A fila mostra um quadro com os números dos pedidos e, para o admin, o link do aviso já endereçado ao
prédio. O canal do Telegram recebe a mesma notícia, uma vez a cada 4 horas por assunto e lugar, com os
botões **Avisar** o prédio e **Avisar todos**, que continuam na conversa privada de quem tocar. O assunto *Outro* não conta. Vários pedidos de *Algo suspeito* costumam ser o mesmo golpe por e-mail.

## Limites

- O balão e o topo da Central precisam do agente desta versão em diante, com alguém conectado e a
  Central aberta no ícone. Para falar com uma máquina só, na hora, use o [recado na tela](mensagem.md).
- Um computador sem rede não recebe o aviso de que a rede caiu. O aviso serve aos que ainda têm.
- O computador sem patrimônio não recebe os avisos de um prédio, só os de todos.
