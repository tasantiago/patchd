# Relatório da manhã: o provisionamento evoluiu (27 e 28/12/2026)

**O módulo ganhou seis coisas novas, todas no `main`.** Agora um pen drive só instala a bancada inteira, o computador já volta **no domínio**, a troca do
antigo pelo novo é acompanhada até o fim, e há uma tela para deixar na parede da oficina.

Nada foi instalado em produção, e o `.env` não foi tocado.

**Uma falha minha:** parei no meio da madrugada de 27/12, por volta de 1h20 no seu horário, e só voltei com o seu *Continuar*, no dia 28. Terminei o plano nesse dia.

## O que você precisa fazer

1. **Atualizar o servidor.** As migrações 0159 e 0160 rodam sozinhas na partida. O agente não mudou.
2. **Escrever o roteiro da casa**, em Provisionamento › Roteiro da casa: os passos que só vocês conhecem e o termo que a pessoa assina.
3. **Se quiser o domínio pelo pen drive**, escreva o domínio e a unidade organizacional na imagem do Windows. Quem administra o Active Directory roda um comando que
   a ficha já mostra pronto.
4. **Testar com um computador de bancada.** Tudo o que instala foi provado só em máquina virtual.

## O que há de novo

| | O que faz |
|---|---|
| **Um pen drive para vários** | Um pacote para até 30 computadores da mesma imagem. Cada um acha a própria ficha pela série; quem não está na lista para antes de tocar no disco |
| **Entrar no domínio** | O pen drive põe o Windows no domínio **sem a senha de ninguém**, com o arquivo do `djoin`, da Microsoft. A entrega confere se ele entrou mesmo |
| **Trocar um computador por outro** | O novo herda o setor, a sala, a pessoa e os programas do antigo. A entrega diz o que o antigo tinha e o novo não tem, e a lista avisa do antigo que continua ligado |
| **Roteiro e termo** | Cada passo da casa fica marcado com quem fez e quando. O termo sai preenchido, para assinar |
| **A bancada** | Todos os computadores em andamento numa tela que se atualiza, com o que está parado em destaque, o modo TV e o tempo que cada parte leva |
| **Driver do disco** | Quando nenhum disco aparece, o pen drive diz que falta o driver e o que fazer. Ele também pergunta antes de refazer uma instalação |

## Como foi testado

Instalações de verdade, em máquinas virtuais, com o pacote que o painel gera:

| O que | Resultado |
|---|---|
| Um pen drive para vários, no **Windows 11 em português** e no domínio | Dois computadores, um depois do outro com o mesmo pen drive: 15 minutos cada, com o nome certo e no domínio |
| O mesmo no Ubuntu 24.04, no Fedora 45 e no Debian 13 | 5 a 7 minutos, com o nome e a senha da ficha certa |
| Um computador que não está no pen drive | Para e mostra a série dele, com o disco intocado, nos quatro |
| O domínio | O controlador reconhece o computador, a senha inicial da conta é trocada, e o arquivo não fica no disco nem no pen drive |
| Um disco que pede driver | Sem o driver, o aviso certo. Com ele, 15 minutos |
| Ligar de novo com o pen drive no lugar | Ele pergunta, e não recomeça |

Cada entrega passou pela verificação completa aqui, com PostgreSQL, e pelo CI no Linux, no Windows e no Mac. Com 3.500 computadores, as páginas do
provisionamento respondem em menos de meio segundo.

## Defeitos que achei e consertei

- **Meus, antes de chegar ao `main`:** no Windows, o pen drive para vários deixava todos com o mesmo nome; e carregar o driver do disco cedo demais fazia o instalador da
  Microsoft falhar. Só apareceram nas máquinas virtuais.
- O arquivo do domínio, dentro das respostas do instalador, ficava em duas cópias no disco. Agora vai por um comando à parte.
- O computador que dá a partida pelo pen drive antes do disco recomeçava a instalação do zero.
- O computador atualizado sem formatar aparecia na história como se tivesse sido formatado.
- Títulos muito longos alargavam a página no celular.

## O que não foi testado de verdade

- **Um computador físico**, e processadores arm64.
- **O arquivo feito pelo `djoin` da Microsoft** e um Active Directory de verdade. O domínio do teste era um Samba, que faz o mesmo arquivo.
- **Um computador com Intel VMD ou RST.** Usei um disco virtual que o Windows também não enxerga sem driver.
- **O Apex One.** Os arquivos do pen drive passam pelo ClamAV, pelo YARA e pelo Defender no CI.

## Escolhas que fiz sozinho

- **O arquivo do domínio não fica no patchd.** Ele tem a senha inicial da conta do computador: vai no pacote, e só.
- **No máximo 30 computadores por pen drive.** Perdido, ele vale por todos: se acontecer, desfaça as autorizações ou baixe outro, que invalida o perdido.
- **O pen drive de um computador só continua existindo**, igual ao de antes.
- O atendimento baixa o pen drive para vários, mas só depois de a formatação ser autorizada por quem pode.

## Pendências que dependem de você

- Publicar o texto do wiki, que deixei pronto antes.
- O certificado, com a infraestrutura.
- A PR #241, que é sua: não mexi nela.
- Proteger o `main` e apagar os quatro ramos de teste (`inst/sonda`, `inst/sonda-arm`, `av/sonda` e `linux/sonda`): este ambiente não me deixa apagar.

O relatório da primeira noite passou a se chamar [RELATORIO-2026-12-27-provisionamento.md](RELATORIO-2026-12-27-provisionamento.md).
