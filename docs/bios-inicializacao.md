# Por onde o computador inicia

A ordem em que a placa procura um sistema: disco, pen drive, rede. Na aba **BIOS** do equipamento, o cartão **Por onde este computador inicia** mostra essa ordem e
deixa mudá-la, sem ir até o computador, sem saber a senha da BIOS e em qualquer marca. Vale para Windows e Linux, em UEFI.

## O que dá para fazer

| Quero | Como | Quando vale |
|---|---|---|
| **Saber** por onde ele inicia | o cartão lista as entradas, na ordem, e diz se algo de fora vem antes do disco | é a do último inventário |
| **Pôr o disco primeiro** | um botão, com o motivo | no próximo reinício, e fica |
| **Outra ordem** | um número em cada entrada: escreva **1** na que vai para o topo | no próximo reinício, e fica |
| **Formatar sem apertar F12** | *Só na próxima vez*: escolha o pen drive (ou a rede, ou o DVD) e **Reiniciar por aqui** | uma vez; depois volta ao normal |

**O pen drive não está na lista?** A placa só o vê ao iniciar. Deixe-o ligado, reinicie uma vez, e volte à página.

## O parque inteiro

**Computadores › Controle da BIOS › Inicialização** (`/painel/bios/inicializacao`) separa quem tem o **disco primeiro** de quem **tenta algo antes dele**, com a ordem de
cada um. *Não se sabe* são os que iniciam no modo antigo (legado) e os que têm o agente por atualizar. Macs ficam de fora.

**Pôr o disco interno primeiro** (só admin) leva a correção por prédio, de 1 a vários por vez: conferir, escrever o motivo, aplicar. As outras entradas continuam na
mesma ordem, logo depois do disco. Não entra: quem tem um pedido a caminho, quem falhou nas últimas 24 horas, e quem já recebeu a mudança nos últimos 30 dias e voltou a
ter outra ordem (é a placa que desfaz, ou alguém; veja um a um). Combine o reinício para logo: o BitLocker fica suspenso até ele.

Uma mudança de ordem **não gera alerta**: muitas placas põem no topo, sozinhas, o pen drive que alguém acabou de ligar.

## O que não acontece

- **Nenhuma entrada é criada, alterada ou apagada.** O patchd só troca de lugar as que a placa já tem. Se a lista mudou desde que a página abriu, o pedido é recusado.
- **Uma tela da própria placa não passa na frente do disco** (o *Setup*, um *shell*). Um pen drive ausente a placa pula; uma tela dela abre, e o computador ficaria parado ali.
- **O patchd não reinicia sozinho** ao mudar a ordem. Já o *Só na próxima vez* é um reinício: avisa quem está usando, com o prazo escolhido, e vale por 20 minutos.
- **Reinício cancelado não deixa rastro**: a escolha sai da placa cinco a seis minutos depois da hora marcada, mesmo sem rede. Sem isso, o próximo reinício, por outro motivo, iniciaria pelo pen drive.

## BitLocker

- **Mudar a ordem** suspende a proteção até o próximo reinício, como nas outras mudanças da BIOS ([bios-config.md](bios-config.md), seção 4). Se o BitLocker não
  aceitar a suspensão, nada é gravado.
- **Só na próxima vez** não suspende nada: um pen drive não pode ganhar um disco aberto. Em troca, se não houver o que iniciar por ali e o computador voltar ao
  Windows, ele pode pedir a chave de recuperação. A página avisa.

## Com o bloqueio de pen drive

São duas coisas. A **ordem** diz por onde tentar primeiro. A configuração **Iniciar por pen drive** ([bios-config.md](bios-config.md), seção 9) diz se pode. Com ela
bloqueada, o pen drive em geral nem aparece na lista, e é preciso liberá-la antes; a ficha do provisionamento faz isso com um clique.

## Quando a placa não obedece

Alguns modelos reescrevem a ordem ao iniciar, e alguns sistemas também: o Ubuntu, ao iniciar pelo caminho genérico do disco, volta a pôr a própria entrada na frente. O patchd confere no inventário depois do reinício e avisa no cartão: *o pedido foi gravado, mas a ordem de agora é outra*.
Nesses, mude na tela da BIOS ([sem procurar a tecla](bios-config.md#11-abrir-a-bios-sem-procurar-a-tecla)).

## Por dentro

- As variáveis `BootOrder`, `BootNext` e `Boot####` são do padrão UEFI. No Windows, o agente usa a função do próprio sistema
  (`SetFirmwareEnvironmentVariableEx`), sem abrir programa nenhum; no Linux, os arquivos de `/sys/firmware/efi/efivars`. Só essas três são lidas, e só as duas
  primeiras, gravadas (`internal/uefiboot`).
- Mudar a ordem é o job `bios_boot`, que vai com a lista inteira ou só com `disco`. Iniciar uma vez é o job `reboot`, com `tela: "partida:0003:usb"`. Cada entrada é
  citada pelo número **e** pelo tipo: se o número passou a ser outra coisa, o agente recusa. Só vão a agentes que anunciam `partida-v1`.
- O agente grava, lê de volta e só então responde.
- Na trilha: `bios.boot.lote`, antes de um lote sair; `bios.boot.job`, com a ordem de antes e a pedida; o reinício, em `job.criar`.

## Conferido em

29/12/2026, em duas máquinas virtuais em UEFI. **Windows 11**, pelo painel: o disco primeiro, o pen drive primeiro e de volta, uma vez pelo pen drive e uma vez pela rede; nas duas, o
reinício seguinte voltou ao Windows. O reinício cancelado no computador, com o pen drive espetado: a escolha saiu da placa, e o reinício seguinte foi para o Windows. **Ubuntu 24.04**, com as proteções do serviço: a troca da ordem, a recusa da tela da placa na frente, uma vez pela rede, e a escolha desfeita.
Falta conferir numa HP, numa Dell e numa Lenovo de verdade, e com BitLocker ligado (a suspensão só passou pelos testes do código).
