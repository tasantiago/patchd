# Computador perdido ou roubado

*"Levaram o meu notebook."* Quem atende essa ligação precisa saber o que fazer nos próximos dez minutos,
e a TI precisa saber se o computador reaparecer.

## Marcar

Na página do computador, aba **Resumo**, **Perdido ou roubado**: o que houve (*roubado ou furtado*,
*perdido* ou *não localizado* na conferência do patrimônio) e uma linha sobre onde, quando e quem avisou.
Marca o atendimento (N1) e o admin. No robô, `/maquina nome` › **🚨 Perdido ou roubado**, com o texto e o
código do autenticador.

**Nada é apagado nem travado à distância.** Marcar só faz o patchd observar e avisar.

## O que a página do caso mostra

**Proteção › Desaparecidos**, no painel:

- **O que fazer agora**, na ordem: trocar a senha de quem usava e encerrar as sessões, cancelar a VPN do
  computador, avisar quem cuida da proteção de dados (o texto muda se o disco estava cifrado ou não),
  registrar o boletim.
- **Dados do equipamento** para o boletim e o seguro: patrimônio, modelo, número de série, endereços
  físicos das placas.
- **O que protegia os arquivos** no último contato: cifra do disco, logon automático, senha da BIOS
  ([seguranca-dispositivos.md](seguranca-dispositivos.md)).
- **De onde ele falou** desde que o caso abriu.

## Se ele der sinal

Cada vez que o agente fala com o servidor, o patchd guarda se foi de dentro ou de fora da rede, o endereço,
os endereços das placas e quem estava com a sessão ativa. Um **lugar novo** avisa no canal do Telegram e
por e-mail, uma vez. O aviso sai mesmo com os outros tipos desligados, e toca no horário de silêncio:
alguém marcou aquele computador justamente para saber disto.

Fora da rede, ele fala pelo [relé](rele.md), e o servidor não vê o endereço de internet de origem: ele fica
no log do HAProxy do relé, no horário do aviso (`journalctl -u haproxy`). Guarde esse trecho logo, porque
o log gira.

Se foi roubo, não aborde ninguém: leve o horário e o endereço à segurança institucional ou à polícia.

## Aposentar, não

Aposentar tira a validade da credencial, e o computador nunca mais daria sinal. Com o caso aberto, o patchd
recusa (página, lote do Inventário e linha de comando). Encerre o caso primeiro.

## Encerrar

**Encerrar o caso** pede o que aconteceu ("devolvido pela portaria"). O histórico fica na página e na
[linha do tempo](linha-do-tempo.md) do computador, e segue o equipamento quando dois registros são
mesclados. Marcar e encerrar vão para a auditoria (`desaparecido.abrir`, `desaparecido.encerrar`) e para o
aviso de ações sensíveis. Os casos encerrados saem no prazo de retenção das execuções.

## Limites

- Ele só fala ligado, com internet e com o agente. Se o disco for formatado, o agente vai junto.
- Sem o relé configurado, um computador fora da rede não alcança o servidor.
- O endereço de internet leva à operadora, não a uma rua. Quem pede os dados à operadora é a polícia.
- Com dois servidores no mesmo banco, o outro percebe a marca em até 30 segundos.
- Até 300 lugares por caso.
