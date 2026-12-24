# Recado na tela

A TI escreve, e uma janela aparece para quem está no computador **agora**: "já arrumei a
impressora, pode tentar de novo", "vou reiniciar o servidor de arquivos às 18h". Fica na aba
**Diagnóstico** da máquina e no robô do Telegram (`/maquina` › **💬 Recado na tela**).

- Só texto, de 3 a 500 caracteres, com o título fixo **Recado da equipe de TI**, o usuário de quem
  mandou e o lembrete "a TI nunca pede sua senha por aqui". Sem link, sem botão que faz algo e sem
  resposta: para conversar, use o [pedido de ajuda](pedir-ajuda.md).
- Vale 15 minutos: o computador desligado não mostra o recado horas depois.
- O resultado diz se apareceu e para quem; sem ninguém com a sessão aberta, falha e diz isso.

| Sistema | Como aparece |
|---|---|
| Windows | uma janela em cada sessão ativa (na mesa e pela área de trabalho remota) |
| Linux | o `zenity`, na sessão gráfica de quem está na tela; sem ele, o `kdialog` (KDE) ou uma notificação da área de trabalho |
| macOS | uma janela do sistema, na sessão do console |

No Linux e no macOS, a janela some sozinha em 10 minutos.

**Quem pode:** o atendimento e o admin ([perfis.md](perfis.md)). Pelo robô, o admin, com confirmação, texto e o código do autenticador: um Telegram
roubado não fala com quem usa os computadores em nome da TI. O job `mensagem` é assinado como os
outros, e a trilha guarda o texto (`maquina.recado`).

O agente anuncia `mensagem-v1`; no anterior, o quadro e o botão não aparecem.

## Teste

As regras do texto, a janela que não abriu, a que fica aberta e a sessão certa têm teste, com
programas de mentira. No Linux, a janela foi vista no GNOME; no Windows e no macOS, ainda não, num computador de verdade.
