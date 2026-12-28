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

PROVASTABELA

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
