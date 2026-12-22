# Iscas contra sequestro de arquivos

O programa que sequestra arquivos (*ransomware*) cifra tudo o que encontra: primeiro o computador, depois
as pastas compartilhadas. Quando a pessoa percebe, já foi. A isca é um arquivo que **ninguém tem motivo para
tocar**: se ele mudar, alguma coisa está varrendo o computador.

**Nasce desligada.** Configuração › Parâmetros › Segurança dos dispositivos › **Iscas contra sequestro de
arquivos** (`PATCHD_ISCA`):

| Valor | O que acontece quando uma isca muda |
|---|---|
| `0` | sem iscas |
| `avisar` | o canal e o e-mail avisam, com som, em cerca de um minuto |
| `isolar` | o mesmo, e o próprio agente [isola o computador da rede](isolar.md) em até 10 segundos, por 24 horas, sem esperar ninguém |

**Comece com `avisar`.** Só passe para `isolar` depois de algumas semanas sem alarme falso: um computador
isolado por engano é uma pessoa sem trabalhar.

## O que muda no computador

Na pasta de cada usuário aparece uma pasta `0-patchd-nao-apagar` (escondida, no Windows) com um LEIA-ME e
quatro arquivos sem nada de verdade, 100 KB ao todo. O nome começa com 0 para ser dos primeiros da fila de
quem varre em ordem. Desligar o parâmetro tira as iscas, e só elas.

## O que dispara, e o que não

O agente olha a cada 10 segundos (só o tamanho e a data; lê o arquivo quando um deles muda).

- **Dispara:** o conteúdo de uma isca mudou; ou uma isca sumiu e apareceu um arquivo estranho no lugar (a cópia
  cifrada com outro nome, o pedido de resgate).
- **Não dispara:** abrir, copiar, a pessoa apagar a pasta (ela volta em até uma hora), os arquivos que o
  sistema e o Office deixam numa pasta.

O aviso diz a pasta, o que mudou e **quem mais gravava no disco** no último minuto, com o número do processo. É
uma pista, não uma prova: um backup na mesma hora também grava muito.

Depois de disparar, a pasta fica como está por 6 horas; então muda de nome para `patchd-isca-mexida-DATA`, que
serve de prova, e as iscas voltam numa pasta nova. Apague a antiga quando não precisar mais dela.

## Quando o aviso chegar

1. **Isole o computador**, se o agente ainda não isolou (o aviso diz). Não o desligue: a chave usada pelo
   programa pode ainda estar na memória.
2. Olhe as **pastas compartilhadas** que aquela pessoa alcança. Arquivos mudando: tire o compartilhamento do ar.
3. No terminal do patchd, confira o processo apontado e, em **Segurança › Investigar**, o que inicia sozinho.
4. Avisos de vários computadores juntos: trate como um ataque em andamento e avise quem responde pela segurança.

## Limites conhecidos

- **Não impede**: percebe cedo. Alguns arquivos já terão sido cifrados. Cópia de segurança fora do alcance do
  computador continua sendo o que salva.
- Um programa que cifra só algumas pastas, ou que conhece esta isca pelo nome, passa.
- As iscas ficam na pasta de cada usuário do computador. Não há iscas nas pastas compartilhadas dos servidores
  nem em outros discos.
- Um antivírus que ponha uma isca em quarentena faz só ela sumir: não dispara.
- No macOS, sem a pista de quem gravava e sem o isolamento.
- Testada no Linux com servidor, agente e um "sequestrador" de mentira. No Windows, os testes rodam no CI, sem um
  programa desses de verdade.

## Como funciona

A pasta é da pessoa, e o agente roda com poder total: ele só mexe lá por dentro da própria pasta dela, sem
seguir atalhos para fora, e só lê arquivos comuns. A política vem no check-in e fica guardada: as iscas valem
desde a partida do computador. O disparo é repetido ao servidor por 24 horas, para não se perder se ele
estiver fora do ar.
