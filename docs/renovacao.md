# Qual trocar primeiro

Veio verba para 20 computadores. Quais 20? E dos outros, quantos voltam a servir com um SSD de baixo custo? A resposta estava
em cinco telas. **Renovação** junta o que o patchd já sabe e põe na frente quem tem mais motivos, com o motivo escrito.

## Como usar

- **Computadores › Renovação.** Os números do alto escolhem a lista; o prédio, embaixo.
- **Para comprar** soma o pedido: *12 computadores; 30 SSDs; 14 pentes de memória*.
- **Preparar a troca**, em cada computador, abre a ficha do novo já com o destino e a pessoa dele
  ([provisionamento.md](provisionamento.md#trocar-um-computador-por-outro)).
- **Baixar planilha** traz a lista inteira, com tombo, sala, modelo e motivos. **No papel:** Ctrl+P (⌘P no Mac).

## As cinco listas

| Lista | Quem entra |
|---|---|
| **Trocar** | O processador não aceita o Windows 11 e o computador ainda usa outro Windows; ou o processador tem 10 anos ou mais; ou tem 7 ou mais **e** dá problema (cai, o disco avisa que vai falhar, demora 3 minutos ou mais para ligar mesmo com SSD) |
| **Uma peça resolve** | O disco é mecânico ou vai falhar (SSD); tem menos de 8 GB (memória); a bateria segura menos da metade da carga (bateria) |
| **Parado** | Sem contato há 30 dias ou mais. Antes de comprar, veja se um destes serve no lugar de outro |
| **Manter** | Nada a comprar |
| **Sem dados** | O inventário ainda não chegou |

Quem está em *Trocar* não entra na conta das peças. Dentro de cada lista, a ordem é a soma dos motivos: não aceitar o Windows
11 pesa mais; depois a idade; depois o disco que vai falhar, as quedas, o disco mecânico, a memória, a demora e a bateria.

## De onde vem cada dado

- **Processador e memória:** o inventário. O ano é o da geração do processador, pelo nome (*i5-6500*: 6ª geração, 2015). Não é a
  data da compra: um computador novo pode ter vindo com processador do ano anterior.
- **Aceita o Windows 11:** pela geração, conforme a lista da Microsoft: Intel da 8ª em diante, Ryzen da série 2000 em diante.
  Onde o nome não basta (Xeon, alguns Ryzen 2000 com vídeo, i7-7820HQ), o patchd não afirma nada, e isso não pesa.
- **Disco e bateria:** o [diagnóstico](diagnostico.md) mais novo, de até 180 dias; sem ele, o tipo do disco sai do modelo que o
  Windows informa. Sem nenhum dos dois, o disco não entra na conta.
- **Quedas e demora para ligar:** [Lentidão e quedas](lentidao.md), a leitura mais nova.

## Os limites

- É uma ordem para começar a conversa, não um laudo. Confira os primeiros da lista antes do pedido.
- Se couber mais memória, ou se a placa aceita SSD, o patchd não sabe: veja um de cada modelo.
- Quem aceita o Windows 11 mas aparece sem TPM 2.0 costuma ter só o TPM desligado na BIOS; a página avisa.
- Servidores, máquinas virtuais e os [desaparecidos](desaparecidos.md) ficam de fora. Todos os perfis veem ([perfis.md](perfis.md)): não há nome de pessoa na lista.
- Nada novo é lido dos computadores, e nada é guardado: a lista é montada na hora.
