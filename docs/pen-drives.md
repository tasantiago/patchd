# Pen drives

Um pen drive levou um vírus para um computador. Por onde mais ele passou? Com a anotação ligada, o patchd
responde: o número de série é o mesmo em todo computador.

**Vem desligado.** É informação sobre o que as pessoas usam: combine com quem decide e avise antes de ligar.

## O que é anotado

| Sim | Não |
|---|---|
| modelo, número de série e tamanho (quando o sistema diz) | arquivos, nomes de arquivos, o que foi copiado |
| em qual computador, a primeira e a última vez | quem estava usando |

O agente olha a cada minuto o que está ligado e conta ao servidor no check-in, de hora em hora. Um pen drive
que entra e sai entre duas olhadas (menos de um minuto) pode não aparecer. Nada é bloqueado.

## Ligar

**Configuração › Parâmetros › Segurança dos dispositivos › Anotar os pen drives** (`PATCHD_PEN_DRIVES`). Vale no
próximo contato de cada computador com o agente desta versão em diante.

Desligar para a anotação na hora: o que os agentes ainda mandarem é jogado fora. O que já havia fica até o fim do
prazo dos jobs em *Retenção* (`docs/operacao.md`).

## Usar

- **Proteção › Pen drives:** os últimos 90 dias, com busca por número de série, modelo, computador ou local.
  **Em mais de um computador** mostra cada aparelho na ordem em que passou por eles.
- **Aba Segurança** do computador: os dele, com o link *esteve em mais N*.
- **Linha do tempo:** a primeira vez de cada aparelho naquele computador.

Vê quem é atendimento ou admin. O perfil leitura não vê.

## De onde vem

| Sistema | Fonte |
|---|---|
| Windows | a lista de discos que os drivers `disk` e `UASPStor` mantêm no Registro; nenhum aparelho é aberto |
| Linux | `/sys/block`, os discos cujo caminho passa por um USB |
| macOS | `diskutil`, só quando os discos mudam |

## Limites

- **Sem número de série** ("não tem"): alguns aparelhos baratos não têm um, e o macOS não o informa por aqui. Não dá
  para saber se é o mesmo em outro computador.
- Há fabricantes que repetem o número de série em vários aparelhos. O modelo junto ajuda, mas não prova.
- Leitores de cartão embutidos ficam de fora pelo nome. Um com nome diferente pode aparecer.
- O disco externo rápido (UAS) no Windows aparece como *Disco USB (VID_...)*, sem o nome comercial.
- Celular ligado por USB não é disco e não aparece.
