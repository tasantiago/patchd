# Não atrapalhar reunião nem apresentação

*O computador reiniciou no meio da videoconferência.* É a reclamação que faz a pessoa fugir das
atualizações. Com o **não atrapalhar** ligado, a campanha e a [entrega automática](entrega-automatica.md) esperam
a reunião acabar.

## Ligar

Configuração › Parâmetros › Atendimento, **Não atrapalhar reunião nem apresentação**
(`PATCHD_NAO_ATRAPALHAR`). Nasce desligado. Vale para os próximos jobs de campanha, no Windows, com
agentes desta versão em diante; os outros seguem como antes.

## O que espera

Nas campanhas: instalar ou atualizar programa, instalar atualizações do Windows e reiniciar. Na entrega automática, o
mesmo, menos o reinício, que ela não pede.

O agente considera a pessoa ocupada quando:

- o microfone ou a câmera está em uso (é o registro que o próprio Windows usa para mostrar o ícone de
  microfone perto do relógio); ou
- há uma apresentação, ou outro programa, em tela cheia. Quem vê isso é a Central: sem ela aberta, só o
  microfone e a câmera contam.

O job volta **adiado** na hora, sem tocar na máquina. Livre por 5 minutos, o agente avisa o servidor e
a campanha manda de novo, sem esperar a próxima hora.

O **reinício já marcado** que cairia no meio de uma reunião é cancelado três minutos antes e pedido de
novo depois, com o aviso completo.

## O que não espera

- O que a própria pessoa pede na Central, inclusive o reinício na hora que ela escolheu.
- O que a TI pede para uma máquina só: instalar, corrigir, reiniciar.
- Desinstalações, scripts, o Linux e o macOS. No Mac, só a atualização de programas espera a apresentação ou a
  chamada com vídeo acabar: sempre, por até 4 horas ([Programas dos Macs](macos.md#programas-dos-macs)).

## Nenhum computador fica para trás

- A espera dura no máximo **4 horas** desde o primeiro adiamento. Depois disso, o job segue, com
  reunião ou sem.
- Quem passa o dia ao telefone segura no máximo 6 vezes nesse prazo.
- Um microfone que o Windows diz estar sempre em uso segura uma vez só. Um uso de mais de 12 horas, ou
  de antes de o computador ligar, não conta.
- Depois de 8 adiamentos na mesma etapa, a campanha para de pedir que o agente espere. A reunião nunca
  esgota as tentativas nem pausa a campanha.

## Privacidade

O servidor recebe só "computador em reunião ou apresentação", no detalhe do job adiado. O programa, a
conta e a duração não saem da máquina.

## Limites

- Com a campanha em janela de manutenção curta, o job adiado perto do fim fica para a janela seguinte.
- Um programa que grava o microfone sem parar (um ditado, por exemplo) conta como reunião, até o limite.
- Se o serviço do agente parar entre cancelar o reinício e avisar o servidor, o job aparece como falha.
