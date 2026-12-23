# Programas não autorizados

Inventário › **Não autorizados**: a lista de programas que a instituição não quer nos
computadores (acesso remoto de fora, torrent, ativador, VPN particular...). A lista é do
administrador e começa vazia. O patchd compara cada inventário novo com ela, avisa quando um
programa aparece e mostra quem tem. **Nada é removido sozinho.**

## Montar a lista

1. Escolha um grupo de **sugestões**, ou digite o programa (e, se quiser, o fabricante, o sistema
   e o motivo).
2. **Conferir** mostra o que cada nome pega hoje no inventário e em quantas instalações. Desmarque
   o que não quer.
3. **Pôr na lista**. O que já estava instalado aparece na página, sem aviso no canal.

O nome vale como **palavra inteira** em qualquer parte do nome do programa, sem diferença de
maiúsculas: `AnyDesk` pega "AnyDesk 8.0" e não pega "MyAnyDeskTool". Com asterisco, ele descreve
o nome todo: `*VNC*` pega "RealVNC".

O motivo aparece para quem atende e no aviso: escreva o que dizer a quem usa o computador.

## Quando um programa aparece

- O canal do Telegram recebe o aviso `programas` (e o e-mail, se marcado em
  `PATCHD_NOTIFY_EVENTS`): o programa, os computadores e o motivo. Um por computador, sem
  repetir. Quem já gravou a lista de avisos do canal em Parâmetros precisa marcar este item.
- A aba **Software** do computador mostra o que ele tem e não devia, e o `/maquina` do robô traz a
  linha **⛔ Não autorizado**.

## O que fazer

- **Remover:** na página do programa, os marcados ou todos os que podem sair agora. É o mesmo job
  de Programas instalados: o desinstalador do próprio programa, em silêncio. O instalado só para
  um usuário, o sem desinstalação silenciosa e o do macOS aparecem com o motivo; estes saem à mão.
- **Autorizar neste computador:** a exceção tira o computador da conta e dos avisos.
- **Tirar da lista:** leva junto as exceções; nada muda nos computadores.

Na trilha: `programa.regra_incluir`, `programa.regra_tirar`, `programa.excecao` e
`programa.remover_nao_autorizado`. Quem só lê vê a página e o CSV.

## Limites

- Vê o que está no inventário: programa instalado. Um executável copiado para uma pasta (portátil)
  não aparece.
- O programa instalado só para uma pessoa só é visto com a sessão dela aberta. Com ela fechada, ele continua na página, por
  até 30 dias, e não é avisado de novo quando ela volta. O que já estava na conta de alguém ausente quando a regra foi criada
  aparece, com aviso, no dia em que a pessoa entra.
- Não bloqueia a execução. Para isso, use AppLocker ou WDAC por política de grupo.
- A comparação é no inventário novo da máquina; a do parque inteiro é refeita ao mudar a lista e,
  no máximo a cada hora, ao abrir a página.
