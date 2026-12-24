# Impressoras: a do meu andar, com um clique

*"Mudei de sala e não consigo imprimir."* A pessoa não sabe o nome da fila nem do servidor. Na Central, a aba
**Impressoras** mostra primeiro as do andar dela, depois as do prédio, depois as outras. Ela clica em
**Adicionar**, e a impressora aparece quando mandar imprimir. **Usar como padrão** também fica ali.

## Cadastrar

**Pedidos de ajuda › Impressoras**, no painel. Só o admin grava e apaga.

- **Uma:** nome, fila ou endereço, prédio, andar e como achar ("ao lado da copa").
- **Várias:** cole a lista, uma por linha: `nome; fila ou endereço; prédio; andar; como achar`. Dá para colar direto
  de uma planilha. Uma linha errada, e nada é gravado: a tela diz qual linha e por quê. Até 500 por vez, 1000 no total.

| Para | O que se cadastra | Exemplo |
|---|---|---|
| Windows | a fila do servidor de impressão | `\\impressao.exemplo.local\sede-2a-cor` |
| Linux | o endereço da impressora na rede | `ipp://192.0.2.10` |

Cada sistema só vê as dele. A mesma impressora nos dois é uma linha para cada. O endereço sem o fim ganha `/ipp/print`,
o que as impressoras usam.

A mesma fila de novo troca os dados, sem repetir. O **prédio** é o do patrimônio; o **andar**, o nome usado em
Configuração › Prédios e salas. Sem prédio, a impressora aparece em "Outras" para todos.

A aba só aparece quando há a primeira impressora daquele sistema. No Linux, com o agente de 24/12/2026 em diante.

## Como o servidor sabe onde a pessoa está

Pelo mesmo caminho dos avisos de um prédio e das campanhas: o prédio vem do patrimônio (o tombo no nome do
computador), e o andar, das faixas de IP. Um computador que troca de andar vê as impressoras novas em até 5
minutos. Sem prédio conhecido, a lista vem inteira, sem separar, com a busca.

## No Linux

Adicionar uma impressora pede administrador, e quem adiciona é o agente. Por isso ela vale para todos que usam o
computador. A **padrão** continua sendo de cada pessoa.

- Serve para as impressoras que se entendem sem driver (IPP Everywhere e AirPrint): quase todas as de rede desde 2012.
  Uma antiga, que precisa de driver, volta com esse motivo: instale-a por um [pacote de script](pacotes-de-scripts.md).
- O computador fala direto com a impressora, e não com o servidor de impressão do Windows. A rede precisa deixar a
  porta 631 passar.
- Impressora desligada: a Central diz, e nada fica pela metade.
- O computador precisa do CUPS, que as distribuições com área de trabalho já trazem.
- O nome na janela de imprimir é o do cadastro, sem espaço nem acento: `Colorida_do_3o_andar`.

## Quando não dá certo

No Windows, quem adiciona é a própria Central, na conta da pessoa, sem administrador e sem abrir janela. O motivo volta em
palavras. O mais comum: **o Windows pede que um administrador instale o driver**. Desde 2021, o Windows só deixa
administradores instalarem drivers de impressora de um servidor. O caminho é instalar o driver uma vez nos
computadores (por GPO ou por um [pacote de script](pacotes-de-scripts.md)); depois, todos adicionam sozinhos.

Com o Pedir ajuda ligado, a falha já abre o pedido escrito, com a impressora e o motivo: a pessoa só confere e
envia. Num pedido sobre impressora, quem atende vê **Impressoras de perto**, com as filas.

## Segurança

- O caminho nunca vem da página: ela manda o número, e a fila ou o endereço sai de novo da lista da TI.
- Só passa `\\servidor\fila` ou `ipp://endereço`, sem usuário, senha nem parâmetros. O servidor confere ao gravar, e o
  agente ao usar.
- No Linux, a pessoa só põe no computador o que está na lista: no máximo 20 pedidos a cada 10 minutos.
- Conectar numa fila manda a autenticação da pessoa para aquele servidor: cadastre só servidores da instituição.
- Na trilha: `impressora.cadastro`.

## Limites

- Apagar do cadastro não tira a impressora de quem já a adicionou.
- No Mac, adicionar uma fila pede administrador: a aba não aparece.
- A permissão da fila continua valendo: a lista mostra todas, e o servidor de impressão recusa quem não pode.
