# Quem está sem o agente

*"Instalei pela GPO. Pegou em todos?"* O patchd só conhece quem fala com ele: o computador que ficou de fora não aparece em lista nenhuma. Esta página
junta o que as outras fontes já viram e diz **quem não tem o agente**, **quem o tem parado** e o que fazer em cada caso.

Fica em **Computadores › Inventário e programas › Sem o agente**. Todos os perfis veem; só quem administra envia lista e dispensa computadores.

## Os cinco números

| Número | O que é |
|---|---|
| **Cobertura** | de cada cem computadores que se sabe em uso, quantos têm o agente funcionando |
| **Com o agente funcionando** | falaram com o servidor nos últimos 7 dias |
| **Ligados, com o agente parado** | outra fonte os viu ligados, e o agente não fala há mais de um dia |
| **Sem o agente** | vistos no último mês, ou na sua lista, e nunca se registraram |
| **Em silêncio** | não falam há mais de 7 dias, e ninguém os viu ligados: desligados, guardados, fora da rede ou já fora de uso |

O silêncio não entra na cobertura: um computador desligado não é um defeito.

Quando a Central some de algum computador, aparece um sexto número, **Sem a Central**: em geral foi o antivírus ([antivirus.md](antivirus.md#o-patchd-avisa)).

## De onde vem

Sem configurar nada além do que já está ligado:

- **a Trend** (Vision One): os computadores que o antivírus conhece, e quando falou com cada um ([visionone.md](visionone.md));
- **os vizinhos na rede**: o que os próprios agentes veem em volta ([vizinhos.md](vizinhos.md));
- **a Descoberta**: o que o servidor achou nas faixas que você mandou varrer;
- **os registros recusados**: quem tentou entrar e não pôde ([registros-recusados.md](registros-recusados.md)).

O patchd não faz nenhuma varredura a mais por causa desta página: ela só cruza o que já foi coletado. Impressoras, roteadores e câmeras ficam de fora.

### A sua lista

Para saber de quem ninguém viu, cole a lista dos computadores que existem, do AD, do ITSM ou do patrimônio. Serve:

- **um nome por linha**, com o domínio ou sem (`EXEMPLO\PC01$`, `pc01.exemplo.local`);
- **as células copiadas do Excel**, com o cabeçalho;
- **um CSV**, com vírgula ou ponto e vírgula, até 4 MB e 20.000 computadores.

A coluna do computador pode se chamar Nome, Computador, Hostname, Name ou algo parecido; a página mostra quais usou. Também servem **Serial** e **Tombo**.
A do **último logon**, se vier, separa o que ninguém usa há mais de 90 dias: esses aparecem como *fora de uso* e não contam. As contas
desabilitadas do AD também ficam de fora.

Do AD, num computador com as ferramentas dele, no PowerShell (só lê):

```powershell
Get-ADComputer -Filter 'Enabled -eq $true' -Properties OperatingSystem, LastLogonDate |
  Select-Object Name, OperatingSystem, LastLogonDate |
  Export-Csv computadores.csv -NoTypeInformation -Encoding UTF8
```

A lista fica guardada, e a página se refaz sozinha conforme os computadores entram. Enviar outra troca a anterior. Do arquivo, o patchd guarda só o
nome, o serial, o tombo, o sistema e o último uso.

Com a lista, a página mostra também **quem tem o agente e não está nela**: computador novo, fora do domínio, com outro nome, ou que não devia estar aqui.

## O que fazer

**Sem o agente.** Em muitos, a GPO com o instalador ([instalar-no-windows.md](instalar-no-windows.md)) pega os que ligarem na rede. Num só, dois cliques
no arquivo. Quando dá para fazer daqui, a linha traz o botão: *Renovar o token*, se ele tentou se registrar e foi recusado, ou *Instalar pela rede*, se
ele foi visto na rede e a instalação à distância está configurada.

**Ligado, com o agente parado.** Ele não recebe atualização nem atendimento, e o antivírus diz que está vivo. O que costuma ser:

- o serviço foi parado ou removido: abra o instalador por cima. Ele repõe o serviço e mantém o computador, com o histórico;
- o antivírus tirou o arquivo do agente: veja [antivirus.md](antivirus.md) antes de instalar de novo;
- o computador está fora da rede. A Trend fala com ele de qualquer lugar; o agente, só pelo [relé](rele.md);
- foi formatado e está com o token recusado: renove o token.

**Não precisa do agente.** Um servidor cuidado por outra ferramenta, um equipamento de terceiros: **Dispensar**, na linha dele. Para vários de uma vez, em
*dispensados*, escreva o começo do nome com `*`, como `SRV-*`, e o motivo. Eles saem da conta, e dá para voltar atrás. Fica na auditoria
(`cobertura.dispensar`, `cobertura.contar`).

## Onde mais aparece

- **Página inicial**, em *Decisões e acompanhamentos*: os ligados com o agente parado e, para quem administra, os sem o agente.
- **Na página do computador** com o agente parado: quem o viu ligado, quando, e o que fazer.
- **No robô**: no `/maquina` dele e no `/resumo`, que vai também no relatório da semana do canal.
- **CSV**, com o mesmo filtro da tela, para levar ao chamado ou à planilha.

Nesses lugares, o número pode ter até 5 minutos.

## Como ele decide

- O computador é reconhecido pelo endereço físico da placa, pelo nome, pelo serial ou pelo tombo. Com dois do mesmo nome, ele não aponta nenhum como parado.
- Só o endereço IP não basta: amanhã ele pode ser de outro computador, e o de casa (192.168.0.x) se repete. Sem outro nome à vista, e se o agente
  daquele IP falou por perto da mesma hora, ou depois, é ele; senão, a linha aparece sem nome.
- O nome que o próprio computador disse vale mais que o do **DNS reverso**, que costuma guardar o dono anterior do endereço. Só com o nome do DNS, ele não
  aponta ninguém como parado, a não ser que o endereço seja o mesmo da última fala.
- Uma base ou um adaptador de rede muda de mãos: se quem está com ele disse outro nome, vale o nome.
- O Windows corta o nome da rede em 15 letras. O cortado e o inteiro contam como um só.
- A [Descoberta](operacao.md) usa as mesmas regras: o atalho *Instalar pela rede* leva sempre ao computador da linha, com o nome dele no comando.
- *Parado* exige que outra fonte o tenha visto **12 horas ou mais depois** da última fala do agente: o computador desligado no fim do dia não entra.
- O sinal da Trend com mais de 7 dias não diz que o computador está ligado; o de mais de 30 não diz que ele existe.
- Quem está sem o agente há muito tempo e ninguém viu, nem a lista, não tem como aparecer. Por isso a lista vale a pena.
