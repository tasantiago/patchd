# Queda em massa de um lugar

Quando muitos computadores do mesmo lugar perdem o contato quase juntos, é rede ou energia, e não gente
desligando. O patchd percebe em cerca de quatro minutos e conta a quem atende, para ninguém tratar
quarenta telefonemas como quarenta problemas.

## Onde aparece

- **No painel**, para todos os perfis, enquanto durar: em Início, em Pedidos de ajuda, na página do
  pedido e na página do computador (só quando é o lugar dele). Diz o lugar, desde quando, quantos
  faltam e os primeiros nomes. Mais de três lugares viram um quadro só. Não precisa do Telegram e
  aparece a qualquer hora.
- **No canal do Telegram**, quando começa e quando volta, no horário de
  `PATCHD_TELEGRAM_QUEDA` ([telegram.md](telegram.md)). Três lugares ou mais ao mesmo tempo saem numa
  mensagem só, com a lista. O botão **Avisar quem usa os computadores** abre, na conversa privada com o
  robô, o [aviso da TI](avisos.md): texto e código do autenticador.

## O que conta como queda

- Pelo menos **5 computadores**, e **60%** dos que estavam conectados no lugar, sem o canal em tempo
  real há 3 minutos, e que caíram dentro de 2 minutos.
- O lugar é o prédio do patrimônio; sem ele, a rede `/24` do IP principal.
- Reinício e desligamento pedidos pela TI não contam. O fim do expediente, com um desligando de cada
  vez, também não.
- Volta quando 60% dos que caíram reaparecem.

## Limites

- Precisa do canal em tempo real ligado (Configuração › Parâmetros › Agentes). Um computador com só o
  contato de hora em hora não conta.
- O detector fica na memória do servidor: reiniciado no meio de uma queda, ele começa de novo, e só vê
  quem voltar a se conectar. Um computador novo, ou que mudou de lugar, entra na conta em até 10
  minutos.
- Com mais de um servidor atrás de um balanceador, cada um só vê os agentes conectados nele: use
  `desligado`, que desliga também o quadro do painel.
- Três lugares ou mais ao mesmo tempo podem ser a rede **deste servidor**, e não a deles. A mensagem diz.
