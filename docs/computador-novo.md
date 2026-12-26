# Computador novo: o que faltou instalar

Quem recebe outro computador descobre aos poucos o que ficou para trás, um pedido de cada vez. A Central
mostra a lista de uma vez.

Para o que ficou **no computador velho**, e não só os programas, veja [Antes de formatar](antes-de-formatar.md).

## O que a pessoa vê

No topo da **Loja**, **Do seu computador anterior**: os programas que o outro tinha, este não tem e a loja
oferece a ela. Cada um tem o botão de sempre, **Instalar** ou **Pedir à TI**. Nada se instala sozinho. A aba
Atualizações lembra: *"Computador novo? Faltam 3 programas do que você usava antes."*

Some quando não falta mais nada, ou 45 dias depois do primeiro uso do computador.

Quem atende vê, no pedido de ajuda, **Computador anterior**, com o nome e o último dia de uso.

## Como o servidor sabe

A cada check-in, o agente já diz quem está com a sessão aberta. O servidor soma um dia para cada conta do
domínio na frente do computador (ou na Área de Trabalho Remota), uma vez por dia. Guarda só isto: a conta, o nome
que o sistema mostra, o computador, quantos dias, o primeiro e o último. Sem horário. Some depois de 180 dias sem uso.
É também de onde sai [Quem está ligando?](quem-ligou.md).

O computador anterior é o que a pessoa:

- usou em 5 dias ou mais, e mais do que qualquer outra pessoa: o da sala de reunião não conta;
- já usava antes deste, e até no máximo 60 dias antes dele.

A contagem começa quando o servidor é atualizado: nos primeiros dias, ainda não há o que mostrar.

## Limites

- Só o que está na loja. O programa que a TI instalou à mão aparece no inventário do computador antigo, não aqui.
- Só contas do domínio: a conta local "ana" de dois computadores pode ser de duas pessoas.
- Computador aposentado continua valendo, enquanto o último inventário dele estiver guardado.
- Dois registros do mesmo equipamento, depois de mesclados no painel, somam os dias.
