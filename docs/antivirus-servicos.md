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
