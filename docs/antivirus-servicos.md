# Evidência do antivírus por serviços

Em Shield › Política › Critérios › Serviços obrigatórios do antivírus, informe
os nomes internos, um por linha, separados por sistema. Não há fabricante
fixo: três serviços Windows e um Linux/macOS são a configuração inicial
esperada; a lista pode mudar sem recompilar o agente.

Windows: ServiceName (Get-Service). Linux: unidade systemd com sufixo .service.
macOS: label do launchd no domínio em que o agente roda (serviço de sistema).
O agente informa os serviços em execução no check-in. A política compara nomes
exatos (exceto caixa no Windows). Todos os nomes exigidos devem aparecer.

Ausência de coleta, coleta com erro, lista não configurada ou estado recebido
há mais de 48 horas: desconhecido. Lista válida e serviço ausente: não
conforme, responsabilidade da TI. Todos presentes: conforme neste critério.
Isso não prova proteção em tempo real, assinaturas atualizadas ou comunicação
com a console do fabricante.

Sem lista para o sistema, vale o que o Windows informa na Central de Segurança (ou o Defender, no
Windows Server): [seguranca-dispositivos.md](seguranca-dispositivos.md).

## O alerta: computadores sem antivírus

Em **Visão geral › Alertas › Antivírus**, os cartões **Não instalado** e
**Instalado, mas parado** abrem os alertas de cada tipo. Os cartões **Serviços
ativos** e **Sem leitura há 48 h** levam aos detalhes da conferência. Uma leitura
ausente deixa a proteção desconhecida. Os arquivos Excel e CSV dessa tela
incluem todos os alertas abertos, mesmo quando a lista está filtrada.


**Alertas › Antivírus** lista os computadores em que algum dos serviços cadastrados não está rodando. Basta ter os nomes na política: o Shield
e o critério podem continuar desligados. O servidor confere a cada 5 minutos, com o que os agentes já mandam.

| Situação | Quer dizer |
|---|---|
| **Não instalado** | Nenhum dos serviços roda, e não há sinal do antivírus no inventário, na Central de Segurança do Windows nem na Trend |
| **Instalado, mas parado** | Falta serviço rodando, e há sinal dele: outro serviço rodando, o programa no inventário, o Windows ou a Trend |

- **Abre** quando uma segunda leitura, pelo menos 30 minutos depois, confirma a primeira. Quem acabou de ligar não entra.
- **Fecha sozinho** quando todos os serviços voltam a rodar. Quem ganha exceção de *Antivírus ativo* no Shield, ou fica sem serviço cadastrado para
  o sistema dele, sai da conferência.
- **Sem leitura nas últimas 48 horas**, nada muda: a tela conta esses à parte, porque não dá para dizer.
- O Defender ativo não tira o computador da lista, a não ser que o serviço dele (`WinDefend`) seja um dos cadastrados. A tela diz quando ele é o único ativo.
- Se quase todos aparecerem de uma vez, a tela avisa: em geral é um nome cadastrado errado.
- "Não instalado" é o que os sinais mostram, e não uma prova. Um antivírus com nome que o patchd não conhece, num servidor sem a Trend, aparece assim.

O administrador e o atendimento **reconhecem**, um, vários ou todos os do filtro, com uma nota. O reconhecido sai do contador do menu e dos avisos novos.
A lista baixa em **Excel** ou **CSV**, com tipo, modelo, prédio, sala, IP e usuário ([Resumo e planilhas](resumo.md)).

No Telegram e no e-mail, o aviso é o de **Computadores menos protegidos** (`dispositivos`): uma mensagem com os novos, os não instalados antes. O
`/resumo` traz o total.

## Antes de ligar o critério no Shield

Atualize primeiro servidor e agentes, confira a coleta e só então habilite
o critério. Não há reinício automático de serviços. A política versionada
existente guarda os nomes, sem nova migração SQL.

## "Sem coleta recente de serviços" com os serviços em execução

O agente do Windows lista os serviços numa chamada só ao Gerenciador de Serviços, pedindo só o
direito de enumerar. Agentes anteriores a esta correção abriam cada serviço pedindo acesso
total, e os serviços com autoproteção (os do Trend Micro, como o `TMBMServer`, recusam até ao
SYSTEM) derrubavam a coleta inteira: o critério ficava "desconhecido" mesmo com a lista certa.
Atualize o agente; o primeiro check-in depois já traz os serviços. A lista de serviços no
estado da máquina (aba do agente) e a mensagem "serviços: coleta indisponível" nos erros do
estado mostram se a coleta está funcionando.
