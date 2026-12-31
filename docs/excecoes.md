# Exceções por computador, servidores e VMs

Alguns computadores não seguem a regra de todos: a TV do saguão, sem teclado para aceitar o acesso, e o servidor cuja BIOS não é com o patchd.
**Computadores › Exceções** (`/painel/excecoes`) lista quais são, por quê, quem autorizou e até quando. Só administradores entram nela.

## A TV que não tem quem aceite

A [Tela remota](tela-remota.md) pergunta a quem está no computador antes de abrir. No micro ligado à TV que mostra gráficos ou o painel de
senhas, ninguém responde. A exceção faz a tela abrir sem a pergunta **naquele computador**.

1. Ligue o micro e espere o login automático entrar.
2. Na página dele, no cartão **Tela remota**, abra *É uma TV ou um painel, sem teclado para aceitar?*
3. Escreva o motivo, escolha o prazo (30, 90, 180 ou 365 dias) e confirme que ninguém trabalha ali.

Para vários, use **Exceções › Autorizar**, com um nome por linha (até 100). O que não puder entrar volta com a causa.

| Garantia | Como |
|---|---|
| Vale só para a conta que está na tela | a exceção guarda a conta do login automático. O agente confere na hora: com outra pessoa no computador, ele pergunta, como sempre |
| Tem prazo | vencido, a pergunta volta sozinha. A lista avisa 15 dias antes |
| Quem estiver na frente fica sabendo | o aviso no alto da tela, com o nome de quem vê e o botão *Encerrar*, continua |
| O computador pode recusar | com `-no-tela`, o agente não abre a tela, com exceção ou sem ela |
| Sem registro, não acontece | a trilha é gravada antes. Se ela falhar, nem a exceção nem a sessão saem |

O agente precisa conhecer a exceção (`tela-sem-pergunta-v1`). O anterior continua perguntando, e a página diz isso até ele se atualizar.
Sem ninguém logado, a tela não abre: nesse caso, o login automático não entrou.

## O motivo

Um ponto, letras repetidas ou "teste teste" não passam. Na exceção, o motivo tem de 15 a 200 caracteres e pelo menos três palavras que digam
algo (*painel de senhas do saguão, TV sem teclado*). Ao abrir a tela, bastam duas, e o número do chamado conta (*chamado 4821*). A mesma
conferência, mais leve, vale para revelar uma senha.

Ela barra o que não diz nada. Se o motivo é verdadeiro, só quem lê a trilha sabe.

## As máquinas virtuais e a BIOS

A BIOS de uma VM é a do servidor que a hospeda: não há senha nem parâmetro que o patchd possa mudar, e cada tentativa dava erro. Agora toda VM
**fica fora sozinha**, pelo fabricante e pelo modelo do inventário (VMware, Hyper-V, KVM, VirtualBox, Xen, Nutanix e outros). Ela não entra na
troca de senha, no padrão, nos parâmetros em lote, na ordem de inicialização nem na entrega do provisionamento. A falha de uma VM também não
conta mais para parar a troca automática do modelo.

**O servidor físico** começa dentro. Para tirá-lo, na aba **BIOS** dele, abra *É um servidor, e a BIOS dele não é com o patchd?* e escreva o
motivo. Vale até alguém encerrar. A senha que já estava guardada continua lá e pode ser revelada.

**Computadores › Servidores e VMs** (`/painel/servidores`) mostra à parte as máquinas virtuais, os servidores físicos e quem roda um sistema de
servidor, com o hospedeiro, o sistema, o IP, o contato e a situação na BIOS.

## Para investigar

Tudo está em **Configuração › Histórico de alterações**, e vai para o [SIEM](siem.md):

| Ação | Quando |
|---|---|
| `tela.sem_pergunta.autorizar` | a exceção foi dada: a conta, o prazo e o motivo |
| `tela.abrir_sem_pergunta` | alguém pediu a tela de um computador com exceção: qual, dada por quem, e o motivo desta vez |
| `tela.encerrar` | o fim, dizendo se abriu sem perguntar e com que conta, ou se a pessoa aceitou |
| `tela.sem_pergunta.encerrar` | a exceção foi encerrada, com quantos usos teve |
| `bios.excecao.criar`, `bios.excecao.encerrar` | o computador saiu do controle da BIOS, ou voltou |

Dar uma exceção e abrir a tela sem perguntar também avisam por e-mail e no canal, como as outras ações sensíveis. A que terminou não some: a
página guarda quem deu, quem encerrou e quantas vezes foi usada.

Quando dois registros do mesmo computador são [mesclados](operacao.md#mesclar-registros-duplicados-de-um-equipamento), a exceção da tela termina, porque a conta pode ser outra, e a da BIOS
segue com ele.
