# FileVault nos Macs, sem MDM

Sem o disco cifrado, quem leva o Mac lê tudo o que está nele. Com o disco cifrado e sem a chave de recuperação, uma senha
esquecida leva os arquivos junto. O patchd liga o FileVault e **guarda a chave de cada Mac, cifrada**, sem Apple Business e sem MDM.

## Usar

Na página do Mac, aba **Segurança › FileVault** (só o admin):

| O quadro diz | O que dá para fazer |
|---|---|
| sem cifra | **Ligar agora**, se a conta de suporte abre o disco deste Mac; ou **Pedir à pessoa** |
| esperando a pessoa | **Desfazer o pedido** |
| cifrado, sem a chave | **Guardar a chave** |
| cifrado, chave guardada | **Conferir**, **Trocar** ou **Revelar** a chave |

- **Ligar agora** acontece a distância, em até dois minutos, com a [conta de suporte dos Macs](admin-local.md#nos-macs). Ela precisa do
  token seguro e da senha guardada no patchd. Se ela já existe nos Macs, o patchd
  [a assume com a senha de hoje](admin-local.md#assumir-a-conta-que-já-existe-em-todos). Quem usa o Mac continua entrando com a
  senha de sempre.
- **Pedir à pessoa** mostra um recado na tela. Quando ela sair da conta e entrar de novo, o próprio macOS pergunta. Você escolhe se
  ele só pergunta, a cada entrada, ou se passa a exigir depois de 1, 3 ou 5 recusas: aí ela só entra na conta com o FileVault
  ligado. O macOS mostra a chave de recuperação à pessoa; ela não precisa anotar.
- **Guardar a chave** serve para o Mac que já estava cifrado. Uma chave nova é feita, e **a de antes deixa de valer**, inclusive a que
  a pessoa tenha no app Senhas. Com a conta de suporte, é a distância. Sem ela, alguém roda no Terminal daquele Mac:

  ```bash
  sudo patchd-agent filevault
  ```

  O macOS pede o nome curto e a senha de uma conta que abre o disco. O patchd não vê a senha.
- **Revelar** pede o motivo (o número do chamado). Fica na auditoria e vira aviso de ação sensível. **Oito horas depois, a chave é
  trocada sozinha**: a que alguém viu não abre o disco para sempre.

## Todos os Macs

Em **Computadores › Macs**, o quadro *Disco dos Macs* mostra quantos estão sem cifra, cifrados sem a chave na guarda e em ordem, com
filtro e CSV.

Para não pedir um por um: Configuração › Parâmetros › Segurança dos dispositivos › **Cifrar o disco dos Macs** (`PATCHD_FILEVAULT`).

| Valor | |
|---|---|
| `pedido` (padrão) | só o que alguém pedir no painel |
| `sozinho` | todo Mac sem cifra recebe o pedido; a pessoa pode deixar para depois |
| `exigir` | idem, e o macOS exige depois de 3 recusas |

Nos dois últimos, o Mac em que a conta de suporte abre o disco é ligado na hora, e o que já estava cifrado e nunca teve a chave na
guarda ganha uma nova. O servidor pede a até 50 Macs a cada 10 minutos, e no máximo uma vez por dia a cada um.

## Antes de ligar

1. Confira que a chave de guarda (`PATCHD_BIOS_ESCROW_KEY_FILE`, a mesma da senha da BIOS) está no backup. **Sem ela, nenhuma chave
   guardada abre, e o disco também não.**
2. O macOS só liga o FileVault com uma conta que tenha o **token seguro**: em geral, a primeira criada naquele Mac. O painel diz
   quando nenhuma tem. Para dar o token a uma conta, veja [admin-local.md](admin-local.md#nos-macs).
3. Avise as pessoas. Com o disco cifrado, o Mac pede a senha antes de o macOS subir, e um Mac reiniciado fica fora da rede até
   alguém digitá-la ([macos.md](macos.md#reiniciar)).
4. Não use junto de outro MDM que guarde essa chave: um trocaria a do outro.

## Alguém esqueceu a senha

1. Na aba Segurança do Mac, revele a chave, com o motivo.
2. Na tela de entrada, erre a senha algumas vezes, até o Mac oferecer a chave de recuperação. Digite-a com os hífens e crie uma
   senha nova.
3. Se ele não oferecer, ligue o Mac pela Recuperação (Apple Silicon: segure o botão de ligar até aparecerem as opções; Intel: ligue
   segurando Command e R) e escolha redefinir a senha com a chave. A Apple mostra o passo a passo em
   <https://support.apple.com/102633>.

A chave também abre o disco de um Mac que ficou no armário depois que a pessoa saiu. Por isso, o Mac aposentado com a chave guardada
não pode ser excluído do painel.

## Como funciona

O agente usa o `fdesetup`, da própria Apple. Uma chave que se perde é um disco que ninguém abre, então ela nunca fica só na memória:

1. o macOS a escreve num arquivo que só o root lê, na pasta do agente;
2. o agente a fecha para a chave de guarda do servidor e só então apaga o arquivo;
3. o envelope só sai do Mac depois de o servidor confirmar que o tem. Sem rede, o agente insiste.

Parar o agente ou desligar o Mac no meio não perde a chave. As senhas vão ao macOS pela entrada do comando, nunca pelos argumentos,
que qualquer pessoa daquele Mac poderia ler. No banco (`disk_keys`, migração 0137) fica só o envelope, que diz de que Mac é: trocado
por outro, não abre. As chaves de antes continuam guardadas, marcadas como anteriores.

Todo mês, o servidor manda a chave guardada, fechada para aquele Mac, e ele confirma que ela ainda abre o disco. Se não abre, alguém a
trocou no próprio Mac: o quadro avisa, e **Guardar a chave** resolve.

## Sem o servidor

A chave de cada Mac vai na [cópia de emergência](bios-senha.md) da guarda (seção 9), cifrada. Com ela e a chave de guarda, em qualquer computador:
`patchd-server bios reveal -key - -file CÓPIA -machine NOME`.

## O que o patchd não faz

- **Desligar o FileVault.** Quem decide isso está no Mac: Ajustes do Sistema › Privacidade e Segurança › FileVault.
- Ligar num Mac em que nenhuma conta tem o token seguro: o macOS não deixa.

## Conferido num Mac de verdade

macOS 26.7.3, num Mac com Intel do CI, em cada mudança do agente: o pedido adiado e o desfazer; ligar com a conta de suporte (de 9
segundos a 2 minutos), conferir, trocar e guardar a chave de novo; a chave de antes deixa de abrir o disco. O comando do Terminal foi
conferido à parte: as perguntas do macOS aparecem na tela, e a chave vai só para o arquivo.

**Não conferido:** a janela que o macOS mostra à pessoa na entrada da conta, que o CI não tem como abrir. Experimente num Mac antes de
pedir a todos.
