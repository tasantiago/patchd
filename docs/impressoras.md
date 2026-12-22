# Impressoras: a do meu andar, com um clique

*"Mudei de sala e não consigo imprimir."* A pessoa não sabe o nome da fila nem do servidor. Na Central, a aba
**Impressoras** mostra primeiro as do andar dela, depois as do prédio, depois as outras. Ela clica em
**Adicionar**, e a impressora aparece quando mandar imprimir. **Usar como padrão** também fica ali.

## Cadastrar

**Pedidos de ajuda › Impressoras**, no painel. Só o admin grava e apaga.

- **Uma:** nome, fila (`\\servidor\fila`), prédio, andar e como achar ("ao lado da copa").
- **Várias:** cole a lista, uma por linha: `nome; fila; prédio; andar; como achar`. Dá para colar direto de uma
  planilha. Uma linha errada, e nada é gravado: a tela diz qual linha e por quê. Até 500 por vez, 1000 no total.

A mesma fila de novo troca os dados, sem repetir. O **prédio** é o do patrimônio; o **andar**, o nome usado em
Configuração › Prédios e salas. Sem prédio, a impressora aparece em "Outras" para todos.

A aba só aparece quando há a primeira impressora, no Windows, com o agente desta versão em diante.

## Como o servidor sabe onde a pessoa está

Pelo mesmo caminho dos avisos de um prédio e das campanhas: o prédio vem do patrimônio (o tombo no nome do
computador), e o andar, das faixas de IP. Um computador que troca de andar vê as impressoras novas em até 5
minutos. Sem prédio conhecido, a lista vem inteira, sem separar, com a busca.

## Quando não dá certo

Quem adiciona é a própria Central, na conta da pessoa, sem administrador e sem abrir janela. O motivo volta em
palavras. O mais comum: **o Windows pede que um administrador instale o driver**. Desde 2021, o Windows só deixa
administradores instalarem drivers de impressora de um servidor. O caminho é instalar o driver uma vez nos
computadores (por GPO ou por um [pacote de script](pacotes-de-scripts.md)); depois, todos adicionam sozinhos.

Com o Pedir ajuda ligado, a falha já abre o pedido escrito, com a impressora e o motivo: a pessoa só confere e
envia. Num pedido sobre impressora, quem atende vê **Impressoras de perto**, com as filas.

## Segurança

- O caminho nunca vem da página: a Central manda o número, e lê a fila de novo da lista da TI.
- Só passa `\\servidor\fila`. O servidor confere ao gravar, o agente ao repassar e a Central ao usar.
- Conectar numa fila manda a autenticação da pessoa para aquele servidor: cadastre só servidores da instituição.
- Na trilha: `impressora.cadastro`.

## Limites

- Apagar do cadastro não tira a impressora de quem já a adicionou.
- No Linux e no Mac, adicionar uma fila pede administrador: a aba não aparece.
- A permissão da fila continua valendo: a lista mostra todas, e o servidor de impressão recusa quem não pode.
