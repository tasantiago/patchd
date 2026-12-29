# Quem está sem o agente

*"Instalei pela GPO. Pegou em todos?"* Esta página cruza o inventário com outras fontes e mostra **quem está sem o agente**,
**quem tem o agente sem contato** e o que fazer em cada caso.

Fica em **Computadores › Inventário e programas › Sem o agente**. Todos os perfis veem a página. Só quem administra envia lista e dispensa computadores.

## Os cinco números

| Número | O que é |
|---|---|
| **Cobertura** | de cada cem computadores que se sabe em uso, quantos têm o agente funcionando |
| **Com o agente funcionando** | falaram com o servidor há menos de 7 dias e ficaram fora do grupo *Agente sem contato* |
| **Agente sem contato** | o agente está há pelo menos 24 h sem falar com o servidor e outra fonte registrou atividade posterior |
| **Sem o agente** | vistos no último mês, ou na sua lista, e nunca se registraram |
| **Em silêncio** | há pelo menos 7 dias sem contato e sem sinal posterior que atenda aos critérios de *Agente sem contato* |

O silêncio fica fora da cobertura. Pode ser um computador desligado, guardado ou fora de uso.

Quando a Central some de algum computador, aparece um sexto número, **Sem a Central**. Confira a [quarentena do antivírus](antivirus.md#o-patchd-avisa).

## De onde vem

- A [Trend Vision One](visionone.md) informa quando o antivírus falou com cada computador.
- Os [vizinhos na rede](vizinhos.md) vêm do que os próprios agentes veem em volta.
- A **Descoberta** traz o que o servidor achou nas faixas que você mandou varrer.
- Os [registros recusados](registros-recusados.md) mostram quem tentou entrar e não pôde.

A página usa o que já foi coletado, sem varreduras adicionais. Impressoras, roteadores e câmeras ficam de fora.

### A sua lista

Para incluir quem nenhuma fonte viu, cole a lista do AD, do ITSM ou do patrimônio em um dos formatos aceitos.

- **Um nome por linha**, com o domínio ou sem (`EXEMPLO\PC01$`, `pc01.exemplo.local`).
- **As células copiadas do Excel**, com o cabeçalho.
- **Um CSV**, com vírgula ou ponto e vírgula, até 4 MB e 20.000 computadores.

A coluna do computador pode se chamar Nome, Computador, Hostname, Name ou algo parecido. A página mostra quais usou. Também servem **Serial** e **Tombo**.
A do **último logon**, se vier, separa o que ninguém usa há mais de 90 dias. Esses aparecem como *fora de uso* e não contam. As contas
desabilitadas do AD também ficam de fora.

Para exportar do AD, use o PowerShell num computador com as ferramentas do AD. O comando só consulta o diretório e cria o CSV.

```powershell
Get-ADComputer -Filter 'Enabled -eq $true' -Properties OperatingSystem, LastLogonDate |
  Select-Object Name, OperatingSystem, LastLogonDate |
  Export-Csv computadores.csv -NoTypeInformation -Encoding UTF8
```

A lista fica guardada, e a página se refaz sozinha conforme os computadores entram. Enviar outra troca a anterior. Do arquivo, o patchd guarda só o
nome, o serial, o tombo, o sistema e o último uso.

Com a lista, a página mostra também **quem tem o agente e não está nela**. Pode ser um computador novo, fora do domínio, com outro nome ou que não devia estar aqui.

## O que fazer

### Agente sem contato

O alerta exige **24 h ou mais sem contato do agente** e um sinal de outra fonte nos últimos **7 dias**, pelo menos **12 h depois** do último contato.
Isso não confirma que o computador continua ligado ou que o serviço parou. Uma tarefa enviada pelo PatchD depende do agente para chegar ao computador.

Abra **Agente sem contato** e confira quem viu o computador e quando. Cada computador entra no primeiro grupo aplicável, nesta ordem.

| Filtro | Por onde começar |
|---|---|
| **Registro recusado** | Um administrador confere o motivo em **Configuração › Agente** ou pelo comando `/registros` do Telegram. Se o token venceu ou esgotou, pode [renová-lo](registros-recusados.md). Se foi revogado ou é desconhecido, valide a origem e use um instalador com token novo. |
| **Visto na rede** | A Descoberta ou um vizinho viu o computador. Confirme a identidade do equipamento e verifique o serviço e a conexão. |
| **Só na Trend** | A Trend pode ver o computador fora da instituição. Confira se ele alcança o servidor pela rede interna ou pelo [relé](rele.md) antes de reinstalar. |

Selecione o grupo e clique em **CSV** para obter todos os resultados do filtro e da busca, inclusive os que não cabem na tela.

#### Diagnóstico no Windows

No computador afetado, abra o PowerShell como administrador. Confira o endereço gravado, principalmente se a porta mudou. Adapte o destino e a porta do teste à rede da instituição.

```powershell
Get-Service -Name patchd-agent | Select-Object Name, Status, StartType
(Get-Content "$env:ProgramData\patchd\credential.json" -Raw | ConvertFrom-Json).server_url
Test-NetConnection -ComputerName patchd.exemplo.local -Port 8443
Get-Content "$env:ProgramData\patchd\logs\agent.log" -Tail 30
```

Consulte apenas o campo `server_url`. Preserve o sigilo do arquivo de credenciais e do log.

- Se o serviço estiver **Stopped**, confirme que a parada foi involuntária e o serviço está habilitado antes de usar `Start-Service -Name patchd-agent`.
- Se estiver **Running** e `TcpTestSucceeded` for falso, verifique DNS, rota, porta e firewall. Mesmo com a porta aberta, confira no log o endereço usado e
  possíveis erros de certificado ou autenticação. O MSI preserva o servidor já registrado.
- Se **faltar o serviço ou o executável**, confira a [quarentena do antivírus](antivirus.md) e valide o arquivo com a equipe de segurança.
  Rode o [MSI atual do mesmo servidor](instalar-no-windows.md) por cima. Preserve `C:\ProgramData\patchd` e mantenha o instalador e as credenciais protegidos.

Confirme no inventário que o último contato avançou. Para muitos computadores, a GPO de instalação conserta também quem perdeu o programa ou o serviço, na próxima partida. Confira se a linha
dela é a nova: a antiga pulava quem já tinha a credencial ([a GPO que conserta](recuperacao.md#a-gpo-que-conserta)).

Nos agentes que têm a [recuperação](recuperacao.md), o serviço parado, desativado ou apagado volta sozinho em minutos. O que houve aparece em **Agente que parou**, nesta mesma página.

### Outros casos

**Sem o agente.** Em muitos, a [GPO com o instalador](instalar-no-windows.md) pega os que ligarem na rede. Num só, dois cliques
no arquivo. Quando disponível, use *Renovar o token* se ele tentou se registrar e foi recusado, ou *Instalar pela rede* se
ele foi visto na rede e a instalação à distância está configurada.

**Não precisa do agente.** Para um servidor cuidado por outra ferramenta ou um equipamento de terceiros, clique em **Dispensar** na linha dele. Para vários de uma vez, em
*dispensados*, escreva o começo do nome com `*`, como `SRV-*`, e o motivo. Eles saem da conta, e dá para voltar atrás. Fica na auditoria
(`cobertura.dispensar`, `cobertura.contar`).

## Onde mais aparece

- A **página inicial**, em *Onde agir primeiro*, mostra *Agente sem contato* e, para quem administra, os sem o agente.
- A **página do computador** mostra quem o viu, quando e o que fazer.
- O **robô** informa pelo `/maquina` e pelo `/resumo`, que vai também no relatório da semana do canal.
- **CSV**, com o mesmo filtro da tela, para levar ao chamado ou à planilha.

Nesses lugares, o número pode ter até 5 minutos.

## Como ele decide

- O computador é reconhecido pelo endereço físico da placa, pelo nome, pelo serial ou pelo tombo. Se dois têm o mesmo nome, só o nome não basta para o alerta.
- Um IP pode mudar de dono ou se repetir em casa (192.168.0.x). Sem outro nome à vista, se o agente daquele IP falou por perto da mesma hora ou depois, é ele.
  Caso contrário, a linha aparece sem nome.
- O nome que o próprio computador disse vale mais que o do **DNS reverso**, que costuma guardar o dono anterior do endereço. Só com o nome do DNS, ele não
  indica *Agente sem contato*, a não ser que o endereço seja o mesmo da última fala.
- Uma base ou um adaptador de rede muda de mãos. Se quem está com ele disse outro nome, vale o nome.
- O Windows corta o nome da rede em 15 letras. O cortado e o inteiro contam como um só.
- A [Descoberta](operacao.md) usa as mesmas regras. O atalho *Instalar pela rede* leva ao computador da linha, com o nome dele no comando.
- Um sinal da Trend com mais de 7 dias fica fora do alerta *Agente sem contato*. Após 30 dias, o sinal também deixa de contar para *Sem o agente*.
- Quem está sem o agente há muito tempo e ninguém viu, nem a lista, não tem como aparecer. Por isso a lista vale a pena.
