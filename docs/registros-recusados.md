# Quem não consegue se registrar

O instalador do agente leva um token, e o token tem prazo e quantidade. Quando ele vence, o arquivo que ficou na GPO ou na pasta da rede para de
registrar computadores, e ninguém percebe: na tela do computador novo não aparece nada. O patchd diz quem ficou de fora e resolve com um botão,
**sem trocar o instalador**.

## O que aparece, e onde

- **Configuração › Agente**, no quadro *Computadores que não conseguem se registrar*: por token, quantos são, quais, desde quando e o que fazer.
- **Na página inicial** de quem administra, em *Decisões e acompanhamentos*.
- **No canal do Telegram**, com o botão que renova o token, e por e-mail para quem marcar o aviso (`registros`,
  [operacao.md](operacao.md#avisos-automáticos-aula-186)).
- **No robô**: `/registros` mostra a mesma lista, com os botões, e o `/resumo` diz quantos são.
- **No terminal do servidor**: `patchd-server token refused`.

| O painel diz | O que fazer |
|---|---|
| *venceu em…* | **Renovar o token** |
| *já registrou os computadores que podia* | **Renovar o token**, com mais computadores |
| *revogado em…* | Um token revogado não volta. Crie outro, baixe o instalador e troque o arquivo. Se ninguém deveria estar usando este, veja na lista de onde os pedidos vêm |
| *Um token que este servidor não conhece* | O instalador é de outro servidor, ou o token foi digitado errado. Crie um token aqui e use o instalador dele |
| *valendo* | Já renovaram: é só esperar, ou rodar o instalador de novo |

## Renovar o token

O botão dá ao **mesmo token** um prazo e uma quantidade novos. O valor não muda, e por isso nada muda no instalador:

- **Quem já tem o agente instalado entra sozinho em até 5 minutos**, se estiver ligado: o agente posto pelo instalador do painel (`.msi`, `.pkg`,
  `.deb` ou `.rpm`) continua tentando, mesmo recusado.
- Quem ainda não tem entra na próxima vez que o instalador rodar: com a GPO, quando o computador ligar.
- Os instaladores de Linux e de Mac baixados antes de 25/12/2026, ou feitos com um agente publicado antes disso, não deixam o agente num computador
  recusado. Renovado o token, rode-os de novo: no Linux, basta `sudo /usr/lib/patchd-instalador/instalar.sh`, que ficou lá.

O prazo conta a partir de agora: até 30 dias, ou sem vencimento.

Pelo robô, o token ganha o prazo de costume (30 dias) e lugar para todos os que esperam. O que não tinha limite de computadores continua sem. A
confirmação pede o código do autenticador, como uma aprovação. No terminal:

```bash
patchd-server token renew -id 12 -ttl 720h -uses 50
```

Só quem administra renova, e cada renovação fica na auditoria (`token.renovar`), entre as ações sensíveis.

**Renovar ou criar outro?** Renove o que você sabe onde está. Se o arquivo pode ter ido parar em outras mãos, revogue-o e crie outro: quem tem o
instalador registra um computador, de dentro da rede ou, pelo [relé](rele.md), de fora dela.

## Antes de vencer

O token em uso avisa antes: faltando uma semana ou, nos de prazo mais curto, um quarto do prazo. O aviso diz quantos computadores entraram com ele e
quando foi o último, para saber se o instalador ainda está em uso. Não avisam o token que ninguém usou, o de um computador só e o de menos de três
dias.

Para um instalador que fica numa GPO, crie o token com **30 dias** e **Máquinas: 0**, e renove quando o aviso chegar. Ou sem vencimento, se a pasta
onde ele está for bem guardada.

## Como a lista funciona

- Um computador ocupa uma linha, com a última recusa e quantas vezes tentou. Quando entra, sai da lista. Quem para de tentar sai em 30 dias.
- **Limpar a lista** serve para o que não interessa mais. Quem ainda tenta volta em minutos.
- O aviso do canal espera 10 minutos, para não falar de quem está sendo resolvido na hora, e sai no máximo uma vez por dia para cada token, com quem
  apareceu desde o último.
- O nome, o sistema e o endereço são o que o computador disse de si: ele ainda não provou quem é. Pelo relé, o endereço não aparece.
- Depois de registrado, o nome continua sendo o que ele diz. Com dois computadores do parque de mesmo nome, a página de cada um (e o robô) avisa, com
  o serial e a data de registro do outro. Quase sempre é um só, reinstalado: aposente o registro antigo.
- Qualquer um na rede pode mandar um pedido com um token inventado. Por isso a lista tem teto (200 com token desconhecido, 2.000 com os outros), e um
  endereço que insiste demais fica só no log do servidor. O token nunca aparece, nem aqui nem no log.
