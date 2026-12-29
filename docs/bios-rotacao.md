# Rotação das senhas da BIOS

**Computadores › Controle da BIOS › Rotação das senhas** (`/painel/bios/rotacao`, só administrador): a troca que o patchd faz sozinho, quem é o próximo, por que
alguém espera, e o que parou.

**Nasce desligada.** Uma senha errada repetida trava a placa até reiniciar, e uma gravação sem resposta deixa duas senhas possíveis. Por isso nada muda até o
administrador escolher, e o que começa a dar errado para sozinho.

## Ligar

Antes: troque à mão a senha de **um computador de cada modelo** e entre na BIOS dele com a senha revelada. Depois, em **Configuração › Parâmetros › Senha da BIOS e padrão**:

| Parâmetro | Escolhas | O que faz |
|---|---|---|
| Trocar a senha da BIOS por prazo (`PATCHD_BIOS_SENHA_DIAS`) | só a pedido, 90, 180, 365 dias | troca a que já está na guarda há esse tempo |
| Trocar a senha que alguém viu (`PATCHD_BIOS_SENHA_VISTA`) | só a pedido, 8, 24, 72 horas | quem revelou continua sabendo dela; esta a faz deixar de valer |
| Definir a senha em quem está sem nenhuma (`PATCHD_BIOS_SENHA_SEM`) | não, sim | o computador novo, e o que perdeu a dele |
| Quantos por dia, no máximo (`PATCHD_BIOS_AUTO_DIA`) | 10, 25, **50**, 100, 200 | para 3.500 computadores em 180 dias, 20 por dia bastam |

## Como ela anda

1. A cada 10 minutos o servidor vê quem está na hora. Vão antes as que alguém viu, depois quem está sem senha, depois as mais velhas.
2. **Um computador de cada modelo** vai primeiro. Os outros do modelo esperam a resposta dele.
3. A gravação é a de sempre ([bios-senha.md](bios-senha.md), seção 8): a senha nova é guardada antes de sair, a de hoje vem da guarda, uma chamada só ao fabricante,
   sem repetir.

**Quem fica esperando**, com o motivo na página:

- quem não falou com o servidor nas últimas 2 horas (a senha mandada venceria sem chegar);
- quem está com uma ficha de [provisionamento](provisionamento.md) aberta: há um técnico na frente dele. A exceção é a senha que esse técnico
  [digitou da ficha](bios-senha.md#15-a-primeira-senha-digitada-na-bancada): ela é trocada assim que o computador volta;
- quem tem outra mudança da BIOS a caminho, ou uma senha que alguém preparou hoje;
- a senha vista há menos de 8 horas, mesmo vencida: o atendimento pode não ter acabado;
- a troca que venceu sem chegar à BIOS: a mesma senha vai de novo um dia depois.

**Quem nunca vai sozinho**: senha incerta, a que a BIOS recusou, a que o patchd não conhece, a fechada com outra chave de guarda. Esses precisam de uma pessoa.

## Quando para

| O que aconteceu | O que para |
|---|---|
| a primeira tentativa num modelo falhou, ou ficou incerta | aquele modelo |
| três ou mais nos últimos 7 dias, e ao menos uma em cada vinte | tudo |

O aviso vai para o canal e para o e-mail (tipo **seguranca**) e para o SIEM (`bios.auto.parar`). A parada **não passa sozinha**: o administrador vê o que falhou,
escreve o que encontrou e clica em **Continuar** (`bios.auto.continuar` na auditoria). A troca recomeça por um computador de cada modelo. O computador que falhou não
é tentado de novo: a senha da guarda não é a que está nele, e alguém a acerta na aba BIOS.

## O padrão que se mantém sozinho

O mesmo cuidado, para os parâmetros: em **Configuração › Parâmetros › Senha da BIOS e padrão › Manter o padrão da BIOS sozinho** (`PATCHD_BIOS_PADRAO_AUTO`), marque
o que a casa quer sempre igual: Wake on LAN ligado, boot por USB desligado, volta a ligar depois de faltar luz. Nada marcado, nada muda.

O computador que sai do padrão volta na passada seguinte: o novo, e o que alguém mudou. Vale tudo de cima (um de cada modelo antes, limite por dia, ficha aberta, parada
que só uma pessoa solta), com a conta separada: a parada das senhas não para o padrão, e a do padrão não para as senhas. O cartão **Manter sozinho**, em *Padrão da casa*,
mostra quem vai e por que alguém espera. Além daqueles motivos:

- **a última alteração falhou**: não tenta de novo, nem no dia seguinte; veja o motivo na aba BIOS;
- **a BIOS aceitou e continua com o valor antigo**: insistir não resolve. O valor novo só aparece depois do reinício, que o patchd não força; passada uma semana, confira na
  tela dela;
- **alguém pediu o contrário pelo painel**: fica como a pessoa quis por 7 dias (o boot por USB ligado para um atendimento). A tarefa automática que alguém cancela só volta
  um dia depois;
- **três vezes em 30 dias**: alguém, ou outro programa, está desfazendo. *O que mudou nesta BIOS* diz quando.

Com senha na BIOS, a de hoje sai da guarda. Quem tem uma que a guarda não conhece fica de fora até a primeira troca.

## A idade de cada uma

*Há quanto tempo valem* conta as senhas que estão na guarda, da BIOS e do [administrador local](admin-local.md), por idade: quantas têm mais de um ano, quantas
alguém viu e continuam valendo, quantas ficaram incertas, e quantos computadores estão com a BIOS sem senha. A **planilha** diz de qual computador é cada uma,
desde quando vale, quem a viu e se está na hora de trocar; nunca a senha. A exportação entra na auditoria.

## Sem ligar o automático

Em **Senha › em lote**, marque *Já com a senha da guarda* e escolha a idade: 90, 180 ou 365 dias. É a mesma troca, na hora que você quiser, com a conferência antes.

**Por dentro**: `internal/biosauto` decide a vez e a parada; `internal/api/biosrotate.go` e `biosstdauto.go` fazem; as paradas ficam em `bios_auto_holds` (migração 0171).
