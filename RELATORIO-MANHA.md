# Relatório de 22/12/2026: suporte N1 e N2, segurança dos dispositivos e Telegram

Você pediu ideias novas que facilitem a vida do suporte N1 e N2, segurança dos dispositivos e a evolução
do Telegram (robô e canal). O que entrou está na `main`, com o CI verde. Até a #131, uma entrega por PR. As 22 últimas entraram juntas na #133, um commit por
entrega: o GitHub ficou sem máquinas macOS, e cada PR esperava até uma hora. A #134 fecha o que tinha ficado para trás.
**Nada foi implantado em produção** e o `.env` não foi tocado.

## O pedido de ajuda e o ITSM de vocês

Você avisou no meio do caminho que o *Pedir ajuda* atrapalharia quem já usa o ITSM. Você tem razão, e eu devia ter perguntado antes de
investir tanto nele. Como ficou:

- **Ninguém é afetado:** a fila de pedidos do patchd vem **desligada**, e desligada agora some também do painel da TI e do robô.
- **Se quiser, a Central leva ao ITSM:** preencha o nome e o endereço em *Parâmetros › Atendimento*, e ela ganha só um botão
  *Abrir chamado*, com os dados do computador para copiar. O patchd não recebe o chamado.
- **Resumo para o chamado:** na página do computador (e no `/maquina` do robô), os dados, o diagnóstico e o que mudou saem em texto
  pronto para colar.
- Abaixo, os itens marcados com **(fila)** só existem para quem ligar os pedidos do patchd. **Pode pular todos.**

## O que muda no dia a dia

**Quem usa o computador**
- **Meu computador:** a Central avisa antes, em português simples: a senha vence em 3 dias, o certificado digital em 20,
  o disco está quase cheio, a bateria está gasta. Nada disso sai da máquina.
- **Liberar espaço:** quando o disco enche, a pessoa vê o que ocupa mais, esvazia a Lixeira e limpa os temporários.
  Nenhum documento é apagado por ali.
- **Impressoras:** a pessoa vê as do andar e do prédio dela e adiciona com um clique. Se o Windows recusar, o pedido de
  ajuda já vai escrito.
- **Modo escuro:** a Central e o painel acompanham o modo escuro do sistema de cada pessoa. Vem desligado.
- **Computador novo:** a loja mostra os programas que a pessoa tinha no computador anterior e faltam neste. Ela instala só
  o que ainda precisa.
- **Como fazer:** guias curtos que você escreve, com busca. O pedido já mostra à pessoa o guia que combina, e a solução
  de um pedido vira guia com um clique.
- **Não atrapalhar:** a instalação e o reinício de uma campanha esperam a videoconferência ou a apresentação acabar, por
  no máximo 4 horas. O servidor não sabe qual programa era.
- **(fila) Mostrar a tela:** no pedido de ajuda, a pessoa fotografa a tela com o erro, confere e manda. Só quem atende abre, e a
  foto some 30 dias depois de encerrar.
- **(fila) Tente resolver agora:** antes de abrir um pedido, a pessoa destrava a impressão, o DNS ou o relógio sozinha, com o
  que você liberar. Quem atende vê o que ela já tentou.

**Quem atende**
- **(fila) Pedido por telefone:** a pessoa liga, quem atende digita um pedaço do nome dela e o computador aparece. O pedido nasce
  com o diagnóstico, já com quem atendeu, ou já resolvido se foi na hora.
- **(fila) "Meu dia" no privado:** às 8h, nos dias úteis, cada pessoa que atende recebe os próprios pedidos: retornos, quem respondeu e o
  resto. `/meus` mostra a qualquer hora. Quem não tem pedido não recebe nada. Só sai com a fila ligada.
- **(fila) `/pedido` no robô:** alguém para você no corredor? `/pedido maria conc`, o assunto, o que ela disse e o código. O pedido nasce com
  você, no computador dela, com o diagnóstico.
- **(fila) Passar para um colega:** fim do turno ou férias, e os seus pedidos vão para outra pessoa num clique, com um recado. O robô avisa
  quem recebeu. Antes, só dava para devolver à fila.
- **(fila) As perguntas certas:** quem escolhe *Impressora* na Central já responde qual é e se outra pessoa consegue imprimir. O pedido chega
  completo, sem a primeira ida e volta. No pedido por telefone, quem atende vê o que perguntar.
- **Etiqueta com QR para colar no computador:** a pessoa lê o nome ao telefone, e quem vai até a mesa aponta a câmera do celular e
  cai na página dele. No Inventário, filtre um prédio e clique em *Etiquetas*: 24 por folha, na ordem das salas.
- **O link do aviso abre no lugar certo:** antes, quem não estava com a sessão aberta entrava e caía na página inicial. Agora
  vai direto ao pedido. E se a sessão venceu enquanto escrevia a resposta, o texto aparece para copiar, em vez de sumir.
- **(fila) "Como foi o atendimento?":** depois de resolvido, a pessoa responde com um toque na Central. O 👎 chega no privado de quem
  atendeu, a tempo de ligar de volta, e os números mostram quantos por cento gostaram.
- **"Ontem funcionava":** o *Resumo para o chamado* já mostra o que mudou no computador nos três dias antes (programas, atualizações, tarefas).
  Se a pessoa falou do Word e o Word foi atualizado, ele vem na frente. No robô também.
- **Administrador por tempo limitado:** a pessoa precisa instalar um driver e ninguém pode ir até lá. No pedido dela, um clique
  a deixa administradora do próprio computador por 1 hora, e o computador desfaz sozinho, mesmo sem rede.
- **Pastas de rede:** o diagnóstico diz qual unidade da pessoa não abre e por quê: servidor fora, nome que não se acha, pasta
  que mudou, permissão, senha velha guardada, relógio. E o que fazer em cada caso.
- **(fila) Retorno combinado:** "ligo amanhã às 9h" deixa de depender da memória. O pedido sai da frente, a pessoa vê a data na
  Central, e na hora ele volta para o começo da fila e o robô lembra quem combinou.
- **"No do colega funciona":** escolha os dois computadores e veja só o que difere: versões de programas, atualizações,
  serviços, segurança, disco, reinício. O botão **Comparar** está na página do computador e no pedido.
- **(fila) Uma resposta para vários:** a pane que gerou vinte pedidos se responde e se resolve de uma vez, com o nome de cada pessoa
  no texto e o histórico em cada pedido.
- **Lentidão e quedas:** uma página nova diz quanto cada computador demora para ligar e o que atrasa, quais programas fecham
  sozinhos no parque e se o defeito é de uma versão só, e quais computadores dão tela azul. O diagnóstico traz o mesmo.
- **(fila) Pedir ajuda:** a pessoa abre o pedido na Central (ou no terminal, no Linux). Chega com o computador, o
  lugar e o diagnóstico já feito. Ela responde por ali, e diz se não resolveu.
- **(fila) Na página do pedido:** o roteiro do assunto, as correções que costumam resolver, respostas prontas e
  **Já resolvido assim**, com o que os colegas fizeram em casos parecidos.
- **Diagnóstico e correções rápidas:** um botão diz o que está errado; outro resolve o comum (impressão,
  DNS, relógio, política de grupo, Windows Update, bloquear a tela), sem abrir terminal.
- **Linha do tempo e anotações:** o que mudou no computador, e o recado para o próximo que atender.
- **Perfil atendimento (N1):** entre a leitura e o admin. Atende sem poder aprovar, instalar nem abrir terminal.
- **Panes:** o painel mostra o prédio sem contato; vários pedidos iguais viram um quadro só; a TI publica um
  aviso que todos leem na Central.
- **A conta da pessoa:** o diagnóstico diz se ela está bloqueada, desativada ou com a senha vencida. Com a
  sessão aberta, isso costuma aparecer como "a impressora sumiu".
- **Certificado digital:** o diagnóstico diz se o da pessoa venceu ou vence em 30 dias ("não consigo assinar"), e o do
  computador, que explica VPN e Wi-Fi recusados. O CPF não sai da máquina.
  Em Perguntas ao parque, a lista de quem vence nos próximos 60 dias, para renovar antes do chamado.
- **(fila) Números do atendimento:** quanto chega, de quê, de onde, em que horário e em quanto tempo a TI responde, com CSV.
- **Computador recém-ligado:** responde ao suporte em segundos; antes, levava até 5 minutos.

**Segurança dos dispositivos**
- **Pen drives (vem desligado):** um pen drive levou um vírus; por onde mais ele passou? O agente anota o modelo e o número de série,
  nunca os arquivos, e *Proteção › Pen drives* mostra os computadores em ordem. Avise as pessoas antes de ligar.
- **Isolar da rede:** na suspeita de invasão, um botão (painel ou robô) deixa o computador falando só com o patchd e o DNS.
  O que está nele para de se espalhar, e você continua com o terminal e o diagnóstico. Tem prazo, volta sozinho, e se
  desfaz na hora se, ao isolar, o computador deixar de alcançar o servidor.
- **Iscas contra sequestro de arquivos:** o agente põe na pasta de cada pessoa arquivos que ninguém tem motivo para tocar. Se
  um programa começar a cifrar tudo, o canal avisa em cerca de um minuto, com quem mais gravava no disco. Se você quiser,
  o próprio agente isola o computador em segundos. Vem desligado.
- **Segundo fator no painel:** o login pode pedir também o código do celular, com códigos de reserva para quem perder o
  aparelho. Se alguém acertar uma senha e errar o código cinco vezes, o canal avisa: aquela senha vazou.
- **Senha do administrador local:** uma diferente para cada Windows, sorteada e guardada cifrada. Quem descobrir a de um não
  entra nos outros. O admin revela com motivo, e ela é trocada 8 horas depois. Serve também quando o computador perde o domínio.
- Uma página com o que expõe cada computador (cifra, firewall, antivírus, administradores, RDP, SMBv1...),
  aviso quando piora e botão para corrigir boa parte.
- **Evolução:** um gráfico de 30 dias mostra se o parque está melhorando, e em quê.
- **Programas não autorizados:** a lista é sua; o canal avisa quando um aparece.
- **Início suspeito:** o agente vigia o que volta sozinho depois do reinício, que é onde um golpe se
  instala. O canal avisa quando surge um item novo.
- **Perdido ou roubado:** quem atende marca o computador; a página diz o que fazer agora, o que estava protegido e os
  dados para o boletim. Se ele falar com o servidor, de dentro ou de fora, o canal avisa com o endereço e quem usa.
- **Tentativas de senha:** alguém testando senhas num computador, ou a senha velha que vive travando a conta de uma
  pessoa, vira aviso no canal com o endereço de onde vem.
- **Investigar:** o que inicia sozinho, as extensões e as pastas compartilhadas de um computador.

**Telegram**
- **Robô:** `/resumo`, `/diagnostico`, `/seguranca`, `/atendimentos`, `/avisos`; recado na tela, "avise quando
  ligar", ligar pela rede, aviso para um prédio só, anotação. Errar o código não perde mais o que você escreveu. O N1 também pode usar, se você ligar.
- **Canal:** pedidos de ajuda, queda em massa e a volta, segurança que piorou, programas não autorizados,
  relatório da semana e horário de silêncio. Numa pane, uma mensagem em vez de dezenas.

## O que você precisa decidir ou ligar

| O quê | Onde | Como está |
|---|---|---|
| **Segundo fator no login do painel** | Parâmetros › Acesso | **opcional**. É o que mais protege: cadastre o seu, teste, guarde os códigos de reserva e exija dos administradores |
| Senha do administrador local | Segurança do computador › Trocar | só a pedido. Teste em alguns computadores; a troca automática do parque fica em Parâmetros. Confira antes se algum serviço usa essa conta |
| Iscas contra sequestro de arquivos | Parâmetros › Segurança dos dispositivos | **desligadas**; sugiro ligar em "avisar" e só depois de semanas sem alarme falso pensar em "isolar" |
| Botão *Abrir chamado* na Central | Parâmetros › Atendimento | vazio; preencha o nome e o endereço do ITSM de vocês |
| Pedir ajuda pela Central (a fila do patchd) | Parâmetros › Atendimento | **desligado**; deixe assim, com o ITSM em uso |
| Anotar os pen drives | Parâmetros › Segurança dos dispositivos | **desligado**; avise as pessoas antes de ligar |
| Avisos do Meu computador no ícone | Parâmetros › Atendimento | a aba está **ligada**; os balões, desligados |
| Não atrapalhar reunião nem apresentação | Parâmetros › Atendimento | **desligado**; sugiro ligar, depois de ver num Windows em uso |
| Modo escuro | Parâmetros › Aparência | **desligado**; olhe algumas telas antes de ligar para todos |
| Impressoras da Central | Avisos e guias › Impressoras | nenhuma; dá para colar a lista de uma planilha. Instale antes os drivers nos computadores |
| Guias Como fazer | Avisos e guias › Como fazer | nenhum; escreva os 3 ou 4 assuntos que mais se repetem e a aba aparece |
| Foto da tela no pedido de ajuda | Parâmetros › Atendimento | ligada, junto com o Pedir ajuda |
| Correções que a pessoa pode pedir | Parâmetros › Atendimento | nenhuma; comece por destravar a impressão e DNS |
| Grupo do AD (ou papel do RHBK) do N1 | Parâmetros › Acesso | vazio: ninguém tem o perfil |
| Robô para o N1 | Parâmetros › Telegram | **desligado** |
| Administradores esperados | Parâmetros › Segurança dos dispositivos | vazio: toda conta de pessoa aparece como atenção |
| Inícios esperados | mesmo lugar | vazio: ponha os scripts de logon e as tarefas da casa |
| Lista de programas não autorizados | Inventário › Não autorizados | vazia; há sugestões prontas |
| Avisos do canal | Parâmetros › Telegram | se você já tinha gravado a lista, marque *computadores menos protegidos*, *programas não autorizados* e *pedidos de ajuda* |
| Queda em massa | Parâmetros › Telegram | ligada, dias úteis de 07:00 a 17:30; **com mais de um servidor, use `desligado`** |

Depois de atualizar o servidor, publique o agente novo: quase tudo acima depende dele.

## Erros que já existiam e foram corrigidos

- Ordenar o Inventário por **Senha da BIOS** dava erro 500 quando duas máquinas não tinham o dado.
- A resposta das perguntas ao parque aparecia em JSON na linha do tempo e em Execuções.
- Quem só lê via links que respondiam "sem permissão". Agora um teste percorre o painel inteiro com os três perfis.
- Um volume montado só para leitura contava como disco cheio.
- O aviso de queda em massa se perdia quando o próprio Telegram estava fora.
- As páginas do pedido e do diagnóstico se recarregavam e apagavam o texto que estava sendo escrito.
- **Uma falha de um segundo do banco virava falha do computador:** o job fechava como "falhou" para sempre, e a
  campanha podia pausar por isso. Agora o agente manda o resultado de novo.
- **Clique duplo** fazia tudo duas vezes: dois avisos, dois recados, dois jobs.
- **Apple Business escondia o motivo da recusa:** "informe um motivo e uma validade" ou "prédio sem equipamentos"
  viravam "Não foi possível concluir". Agora a tela diz. O texto de 4.000 letras com acento também passou a caber.
- **Com o disco do banco cheio, o canal seria inundado:** o PostgreSQL lê mas não grava, e o mesmo aviso (no canal, no
  privado e no e-mail) saía de novo a cada passada, sem parar. Agora sai uma vez.
- O robô prometia "aviso aqui quando terminar" mesmo sem ter guardado o pedido; e uma falha na hora do código
  perdia a ação e o texto já escrito.
- **O erro do banco aparecia cru** na tela do Vision One e na da política do Shield. Agora vai só para o log.
- O CSV das perguntas que não chegava ao fim parecia inteiro. Agora o download falha à vista.
- Um teste do robô quebrava em todo CI que rodasse perto das 8h.
- Na pergunta "O que inicia sozinho" (nova, nunca publicada), uma senha num argumento podia sair sem cobrir.
- **Apple Business: mudança sem rastro.** Quem fechava a aba logo depois de criar um Blueprint, ou de associar computadores a ele,
  deixava a mudança feita na Apple e nada na auditoria. O mesmo acontecia quando a conferência seguinte falhava. Agora fica sempre.

## O que foi testado, e como

- **Servidor, banco e agente reais** no ambiente de desenvolvimento (Linux, PostgreSQL): registro, pedido de
  ajuda, conversa, avisos, diagnóstico, correção, perguntas e início suspeito, clicando no painel com o Chromium.
- **3.480 computadores simulados:** nenhuma das 700 páginas abertas deu erro nem passou de 350 ms; o servidor
  usou 129 MB. Dois prédios "sem energia" foram percebidos em 3 minutos, no painel e no canal.
- **Robô e canal** contra um Telegram falso local, que confere os limites do verdadeiro.
- **Falha provocada:** cada consulta ao banco falhando, uma por vez, em 108 páginas (1.002 falhas): nenhuma quebrou.
  Uma parte disso virou teste permanente.
- **A atualização das entregas de hoje:** um banco criado pela `main` (#129) subiu para a versão nova (migrações 0122 a 0132) sem erro; o
  agente antigo continuou falando com o servidor novo, e depois o novo tomou o lugar dele. Um programa seguiu os links do painel: 645
  páginas, nenhuma com erro, e nenhum menu leva à fila de pedidos com ela desligada.
- **Entradas aleatórias:** o destino depois do login (90 mil tentativas) e o endereço do ITSM (33 mil) nunca levaram a outro site.
- **Detector de corrida** no painel, na Central e no agente: nada. Ele revelou um teste do segundo fator que falhava de vez em quando
  (o código de 30 segundos virava no meio); agora o relógio do teste fica parado.
- **A atualização:** um banco criado pela versão anterior a tudo isto (#84) migrou sem erro, com o agente
  velho falando com o servidor novo e o novo com o velho.
- **Início suspeito** leu Windows, macOS e Linux limpos no CI sem nenhum alarme falso.
- **Em cada entrega:** suíte completa com PostgreSQL no Linux, análise nos três sistemas, e o CI em Windows, macOS e Linux.
  **Correção:** até a entrega do CI completo (#133), o CI só testava uma lista de pacotes escrita à mão. Cerca de 80 nunca rodavam no Windows nem no
  macOS, entre eles isolamento, senha do administrador local, certificados, iscas, Não atrapalhar e Liberar espaço, e eu
  tinha escrito que rodavam. Agora rodam todos, e passaram no Windows sem mudar uma linha do produto. No fim, a
  suíte inteira com o detector de corrida, sem falha.

**Não foi testado de verdade** (vale um piloto com poucos computadores antes do parque):

- **Isolar da rede num Windows em uso.** No Linux foi, com servidor e agente reais em duas redes separadas. No Windows, o CI
  só confere que o firewall aceita as regras. **Faça um teste num computador seu antes de precisar de verdade.**
- **As iscas num Windows em uso**, com antivírus, OneDrive e backup: é onde um alarme falso pode aparecer. No Linux, um
  "sequestrador" de mentira foi percebido e o computador isolado em 2 a 9 segundos.
- **Um pen drive de verdade.** A leitura foi testada com dados montados e, no CI, contra o Registro do Windows e o diskutil do Mac,
  mas sem nenhum aparelho ligado.
- **As etiquetas numa impressora e com um celular de verdade.** Imprimi em PDF, e um leitor de QR leu as 30. O celular precisa
  chegar ao endereço do painel.
- **O segundo fator com um celular de verdade e com o AD de verdade.** O código segue o padrão que todos os aplicativos leem,
  o mesmo já usado no robô do Telegram.
- **A senha do administrador local num computador do domínio:** o CI troca e testa a senha de uma conta de mentira no Windows
  de verdade; a conta de fábrica só é lida.
- O perfil N1 vindo do AD e do RHBK; o robô e o canal no Telegram verdadeiro com as novidades.
- Num Windows em uso: recado e bloqueio da tela, fila de impressão, política de grupo, BitLocker, Central de
  Segurança, remoção do SMBv1 e as outras correções de segurança. O CI só confere em máquinas limpas.
- As correções de segurança do macOS, e as correções do Linux e do Mac como root.
- Alarmes falsos de **Início suspeito** no seu parque: é a primeira coisa a olhar depois de atualizar os agentes.
- **O administrador por tempo limitado com uma conta do domínio:** o CI cria uma conta local no Windows, põe no grupo e tira.
  Experimente num computador seu: dê 15 minutos, instale algo com a sua senha e veja se sai na hora.
- **As pastas de rede num domínio de verdade:** o CI abre uma pasta da própria máquina e uma que não existe. Permissão, senha
  guardada e conta bloqueada seguem os códigos de erro documentados da Microsoft.
- **O tempo de partida num Windows de verdade:** o Windows Server do CI não tem esse registro. A leitura foi testada só com
  eventos no formato que a Microsoft documenta. Compare um computador lento com o relógio antes de confiar nos números.
- **O Não atrapalhar numa videoconferência de verdade:** o CI só grava no registro do Windows um uso de microfone de mentira.
- **Esvaziar a Lixeira do Windows** pela Central: o CI só lê o tamanho dela.
- **Adicionar uma impressora de verdade**, com servidor de impressão e driver: o CI só confere que uma fila que não existe é recusada.
- **Uma troca de computador de verdade:** a contagem de quem usa cada um começa quando você atualizar o servidor.
- **A foto da tela num Windows em uso**, com um e com dois monitores.
- **O certificado digital de uma pessoa de verdade**, em token ou no computador: o CI instala um de mentira no Windows e lê.
- **A situação da conta num domínio de verdade:** o CI só lê uma conta local do Windows.
- Uma queda em massa real, ligar pela rede um computador real, e um computador marcado como perdido falando pelo relé.

## Escolhas que fiz por você

- **O caminho mais seguro em cada dúvida:** o que abre algo a mais nasce desligado, e nada é removido sozinho.
- **O que muda alguma coisa pelo robô pede o código do autenticador.** Diagnóstico, assumir um pedido e
  "avise quando ligar" não pedem.
- **Sem botão** para tirar administrador, cifrar disco ou ligar o firewall do Linux: o risco de trancar alguém
  para fora é maior que o ganho.
- **Nenhuma senha de serviço do AD no servidor:** quem pergunta pela conta é o próprio computador. Por isso o
  patchd mostra que a conta está bloqueada, mas não desbloqueia.
- **Bloquear a tela** não existe no macOS: não achei um jeito confiável.
- Pedidos encerrados, anotações removidas e avisos vencidos seguem a retenção das execuções (400 dias).

## As entregas

| PR | O que entrou |
|---|---|
| #85 | Diagnóstico da máquina para o atendimento (painel e robô) |
| #86 | Correções rápidas do atendimento (painel e robô) |
| #87 | Segurança dos dispositivos: cifra, firewall, antivírus, administradores e mais |
| #88 | Aviso quando um computador fica menos protegido, e critério do Shield |
| #89 | Corrigir por botão o que a aba Segurança aponta, e /seguranca no robô |
| #90 | Programas não autorizados: a lista, quem tem, aviso quando aparece |
| #91 | Pedir ajuda pela Central: fila do atendimento (N1 e N2), canal e robô |
| #92 | Linha do tempo da máquina, com as anotações da equipe |
| #93 | Robô: resumo do parque, recado na tela, avise quando ligar e menu de comandos |
| #94 | Canal: queda em massa, o que voltou ao normal, silêncio e relatório da semana |
| #95 | Perfil de atendimento (N1) no painel, entre a leitura e o admin |
| #96 | Queda em massa não se perde com o Telegram fora; retenção dos pedidos de ajuda |
| #97 | Conversa no pedido de ajuda: a pessoa responde, e a equipe fica sabendo |
| #98 | Avisos da TI na Central, e quando vários pedidos parecem um problema só |
| #99 | Atalhos no pedido de ajuda: roteiro do assunto, respostas prontas e golpe na frente |
| #100 | Bloquear a tela de um computador, pelo painel e pelo robô |
| #101 | Investigar um computador: o que inicia sozinho, extensões e pastas |
| #102 | Prova com servidor e agente reais: correções, ajuda pelo terminal e panes sem enxurrada |
| #103 | Robô do Telegram mais direto: código errado não perde a ação, e menos um toque |
| #104 | Queda em massa no painel, para quem atende sem Telegram; muitas numa mensagem só |
| #105 | Já resolvido assim: como pedidos parecidos foram resolvidos, e quem mais pede ajuda |
| #106 | Início suspeito: o agente vigia o que volta sozinho depois do reinício |
| #107 | Atendimento (N1) no robô do Telegram, com os limites do painel; desligado de fábrica |
| #108 | O computador que acabou de ligar atende o suporte em segundos |
| #110 | Robô: ligar um computador pela rede; e "ligado agora" só para quem responde agora |
| #111 | Uma falha do banco não vira falha da máquina |
| #112 | Números do atendimento: quanto chega, de quê, de onde, quando e em quanto tempo a TI responde |
| #113 | Robô: aviso da TI para um prédio só, e o botão de avisar no alerta de pedidos parecidos |
| #114 | Evolução da segurança dos dispositivos: 30 dias, por dia e por conferência |
| #115 | Diagnóstico: a situação da conta de quem está conectado |
| #116 | Clique duplo: o mesmo formulário duas vezes vale uma; e este relatório |
| #117 | A recusa diz o motivo, e a falha do banco não aparece crua na tela |
| #118 | Robô e avisos com o banco falhando: nada se repete, nada se promete à toa |
| #119 | Situação da conta: sem o falso "a senha venceu" de quem tem política própria no AD |
| #120 | Computador perdido ou roubado: o que fazer agora, e o aviso se ele der sinal |
| #121 | Tente resolver agora: a pessoa corrige o comum pela Central, antes de abrir o pedido |
| #122 | Certificados digitais que vencem: no diagnóstico e no parque |
| #123 | Tentativas de senha: ataque ou senha velha gravada, com a origem |
| #124 | Meu computador: a pessoa vê antes o que vai atrapalhar o trabalho |
| #125 | Não atrapalhar: a campanha espera a reunião ou a apresentação acabar |
| #126 | Mostrar a tela: a foto do erro no pedido de ajuda |
| #127 | Como fazer: os guias da TI na Central |
| #128 | Computador novo: a loja mostra o que a pessoa tinha no anterior |
| #129 | Modo escuro no painel e na Central |
| #130 | Impressoras: a do meu andar, com um clique |
| #131 | Liberar espaço: o que ocupa o disco, na Central |
| #133 | Isolar da rede um computador suspeito |
| #133 | Iscas contra sequestro de arquivos |
| #133 | Segundo fator no login do painel |
| #133 | Senha do administrador local, uma por computador |
| #133 | Pedido por telefone |
| #133 | Lentidão e quedas: quem demora para ligar e o que fecha sozinho |
| #133 | Uma resposta para vários pedidos |
| #133 | "No do colega funciona": comparar dois computadores |
| #133 | Retorno combinado no pedido de ajuda |
| #133 | Diagnóstico: as pastas de rede da pessoa; o CI testa todos os pacotes |
| #133 | Administrador por tempo limitado, do pedido de ajuda |
| #133 | O pedido mostra o que mudou no computador pouco antes |
| #133 | "Como foi o atendimento?", na Central |
| #133 | Depois de entrar, volta ao lugar; o texto não enviado não se perde |
| #133 | Etiqueta com QR do computador |
| #133 | As perguntas certas para cada assunto |
| #133 | Passar pedidos para um colega |
| #133 | `/pedido` no robô |
| #133 | "Meu dia" no privado de quem atende |
| #133 | Pen drives: por quais computadores passaram |
| #133 | Conviver com o ITSM: sem fila de pedidos; resumo para o chamado |
| #133 | Caça a defeitos: atualização, links, entradas aleatórias, corridas; e este relatório |
| #134 | Apple Business: toda mudança mandada à Apple fica na auditoria; os testes que faltavam |

O plano, com cada item, está em `PLANO.md`, Fases 12 e 13. A branch `autonomo-2026-12-10` continua como estava.

---

# Tarde de 16/12/2026: o Shield no Linux e no Mac (a bandeja e o ranking)

Sua pergunta: o Shield foi implantado nos agentes Linux e Mac, com o ícone na bandeja e a
exibição do ranking? **Não estava**: o servidor já calculava a pontuação dessas máquinas e as
punha no ranking, mas a pessoa na máquina não via nada — o ícone só existia no Windows, e a
Central (onde ficam a "Minha Proteção" e o ranking do prédio, do andar e da sala) rodava sem
forma de ser aberta. E nenhum Mac chegava a 100%. Agora:

| | Windows | Linux | Mac |
|---|---|---|---|
| Ícone (escudo) | bandeja | **bandeja** (StatusNotifierItem) | **barra de menus** |
| Abrir a Central (Minha Proteção, ranking) | clique no ícone, atalho | **clique no ícone, menu de aplicativos** | **menu do ícone** |
| Estado da proteção ao passar o mouse | sim | **sim** | **sim** |
| Avisos (atualização, pedido, Minha Proteção) | balão | **notificação (clique abre a aba)** | **Central de Notificações** |
| Selo e 100% | sim | sim | **sim** (o reinício pendente "não se aplica") |

| PR | Commit | O que mudou |
|---|---|---|
| #77 | `9b76dd5` | Shield: no Mac, o critério de reinício pendente não se aplica (o macOS não informa) |
| #78 | `b021e13` | Central no Linux e no Mac: abre a página no navegador, "abrir" entre execuções, menu de aplicativos do Linux, avisos nas notificações |
| #79 | `e23ec5f` | Ícone na bandeja do Linux (D-Bus; dependência nova `godbus/dbus/v5`, Go puro) |
| #80 | `bc0c4b5` | Ícone na barra de menus do Mac (sem cgo: auxiliar em JavaScript for Automation) |

Todas passaram pela verificação completa local e pelo CI. O ícone do Linux foi testado contra
um barramento D-Bus de verdade (com um painel e um servidor de notificações falsos); o do Mac,
com um auxiliar falso e o `node` conferindo a sintaxe do script. **Nada foi visto numa tela de
verdade**: falta o seu teste.

## Para testar no Mac

1. Atualize o servidor e publique o agente novo (`./deploy/agente.sh`); espere o Mac se
   atualizar e faça um novo logon (ou `launchctl kickstart -k gui/$(id -u)/com.patchd.standardization`).
2. **Barra de menus:** deve aparecer o escudo com o visto. O menu tem "Abrir <nome da Central>"
   e "Fechar este ícone".
3. **Abrir:** abre a Central no navegador; com o Shield ligado, a primeira aba é a "Minha
   Proteção", com a pontuação, o que falta e o ranking.
4. **Passar o mouse:** o estado da proteção (a primeira conferência é ~3 min depois do logon).
5. **Selo:** um Mac em dia deve chegar a 100% (antes parava no reinício "desconhecido").
6. **Fechar este ícone:** some e não volta até o próximo logon.
7. Se o ícone não aparecer: abra o Terminal na sessão e rode `/caminho/do/patchd-agent app`
   (o caminho está em `/Library/LaunchAgents/com.patchd.standardization.plist`); o erro do
   auxiliar aparece ali. Me mande a saída. Sem o ícone em 15 s, a Central segue sem ele (os
   avisos continuam na Central de Notificações).

## Para testar no Linux

1. Mesmo caminho (agente novo, novo logon).
2. KDE, XFCE, Cinnamon ou Ubuntu: o escudo na bandeja; clique abre a página; botão direito,
   o menu. No GNOME puro, só com a extensão AppIndicator; sem ela, use "Central de Software"
   no menu de aplicativos.
3. Avisos: a notificação do sistema; o clique nela abre a aba do aviso.

## Decisões

1. **Mac sem cgo.** O build do agente do Mac continua com `CGO_ENABLED=0` (cruzado a partir do
   Linux). O ícone é um processo auxiliar do próprio macOS (`osascript -l JavaScript`), que a
   Central abre e fecha. Se ele não funcionar no seu Mac, a alternativa é cgo (mudaria o build).
2. **No Mac, o clique no ícone abre o menu** (o padrão da barra de menus), não a página direto
   como no Windows; o primeiro item é "Abrir".
3. **"Fechar este ícone" no Mac vale até o próximo logon**: o LaunchAgent passou a reabrir a
   Central só quando ela cai.
4. **Dependência nova no Linux:** `github.com/godbus/dbus/v5` (BSD-2, Go puro). O
   `govulncheck` dela não roda neste ambiente (rede); a análise do CI passou.

## O que o CI pegou no caminho

- No macOS, o caminho do socket do "abrir" passava do limite de 104 bytes (corrigido antes de
  mesclar a #78: o socket fica no `TMPDIR` no Mac e no `XDG_RUNTIME_DIR` no Linux).
- Na #79, o gosec do CI acusou conversões de inteiro no desenho do ícone, e o teste do Ubuntu
  pegou uma corrida: o "Fechar este ícone" fechava a conexão antes de responder ao painel.
  Corrigido e repetido 20 vezes com `-race` antes de mesclar.
- O job do macOS no CI ficou na fila até estourar o prazo várias vezes hoje (falta de
  executor do GitHub); em cada uma, pedi outra rodada e só mesclei com ele verde.

---

# Relatório da manhã — noite de 15 para 16/12/2026: agentes Linux e macOS mais perto do Windows

Seu pedido: trabalhar a noite toda sozinho, uma tarefa por vez (terminar, testar, commit no
`main`), sem perguntar, e **evoluir os agentes Linux e macOS para ficarem o mais próximo
possível do do Windows**.

Tudo está no `main`, cada tarefa por uma PR com o CI verde, mesclada (squash), sem force push.
Nada foi publicado: sem release, sem deploy, sem mexer em `.env`, sem apagar arquivo. Os
relatórios das noites anteriores continuam abaixo, a partir de "Relatório da manhã — noite de
14 para 15/12/2026".

## O que o Linux e o Mac fazem agora que antes só o Windows fazia

| Recurso | Windows | Linux | macOS |
|---|---|---|---|
| Terminal pelo Telegram, com a permissão de quem está na máquina | já tinha | **novo** (zenity; `/sh` ou `/bash`) | **novo** (osascript) |
| Central de software: a loja (pedir/instalar programa) | já tinha | — (o Linux usa os pacotes do sistema) | **novo** (pelo Installomator) |
| Pergunta "Pastas compartilhadas" | já tinha | **novo** (Samba e NFS) | **novo** (`sharing -l`) |
| Sentinela: check-in antecipado quando a lista de programas muda | já tinha | já tinha | **novo** (carimbo dos apps e recibos, no mínimo a cada 6 h) |
| Remover programa (aba Software da máquina) | já tinha | **novo** (pacote do apt ou do rpm, com travas) | — |
| Perguntas "Processo" e "Serviço" | já tinha | já tinha | **novo** (`ps` e launchd) |
| Desligar depois da campanha com Wake on LAN | já tinha | já tinha | **novo** (`/sbin/shutdown -h`) |

## Entregas da noite

| Tarefa | PR | Commit no main | O que mudou |
|---|---|---|---|
| L1 | #61 | `7fab206` | Terminal pelo Telegram no Linux e no Mac: a pergunta na tela (`internal/askscreen`), `/sh` e `/bash` no robô, ajuda por sistema |
| L2 | #62 | `aa0aa4f` | Loja do Mac na Central de software (`selfservice/mac.go`); ofertas mostram para quais sistemas valem |
| L3 | #63 | `9efb1d4` | Pastas compartilhadas no Linux (smb.conf com include, [homes], exports do NFS) e no Mac |
| L4 | #64 | `7ecea76` | Sentinela de programas no Mac (`inventory/stamp_mac.go`) |
| bug | #65 | `d73d05e` | Descoberta: a página podia mostrar "Concluída" sem o resultado (corrida); era também o teste instável que derrubou o CI da #63 |
| L6 | #66 | `e5b2bca` | Remover pacote no Linux |
| L5 | #67 | `a783a26` | Mac: perguntas de processo (`ps`) e serviço (launchd) |
| L7 | #68 | `5d37bd1` | Mac: o job desligar da campanha com Wake on LAN |
| revisão | #69 | `8cfffe8` | Remoção de pacote no Linux: 5 brechas fechadas (veja abaixo) |
| revisão | #70 | `0a6991c` | Pergunta na tela do Linux/Mac: 5 falhas, uma delas travava o agente |
| revisão | #71 | `678508d` | Mac, processo e serviço: 4 falhas |
| revisão | #72 | `3243254` | Pastas compartilhadas no Linux/Mac: 7 pontos |
| revisão | #73 | `bb26cc0` | Loja do Mac: 2 falhas |
| revisão | #75 | `17347b6` | Mac, sentinela e desligar: 4 falhas (o desligar não devolvia o resultado) |

Testes: as tarefas L1 a L7 passaram pela verificação completa local (gofmt, `go vet` em Linux, Windows e
macOS, staticcheck inclusive com GOOS=windows, gosec e a suíte inteira com PostgreSQL) e pelo CI
do GitHub antes da mesclagem. Testes novos: `TestRoboTerminalNoLinux`, `TestSessaoDoLinux`,
`TestPerguntaNoLinux`, `TestPerguntaNoMac`, `TestLojaDoMac`, `TestAutoatendimentoNoMac`, os de
`shares_unix` (smb.conf, exports, `sharing -l`), `MacAppsStamp`, `TestRemoverPacoteNoUbuntu`,
`TestRemoverPacoteNoFedora`, `TestRemocaoDePacoteDoLinux`, `TestRemoverPacoteDoLinuxPeloPainel`,
`TestProcessoNoMac`, `TestServicoNoMac`, `TestDesligarNoMac`; e, na caça a bugs,
`TestSessaoComFifo`, `TestXauthPeloProc`, `TestXauthDoAmbiente`, `TestComandoDoMacNoPrazo`,
`TestPastasCompartilhadasRevisao`, `TestPastasDoMacLigadoOuNao`, `TestLojaDoMacRevisao` e casos
novos nos testes da remoção. As correções da revisão (#69 em diante) rodaram localmente só os
testes, o vet e o staticcheck dos pacotes tocados (o disco encheu, veja abaixo); a suíte
completa delas rodou no CI do GitHub, verde antes de cada mesclagem. Depois que você liberou a
limpeza do cache, rodei a **verificação completa local no `main` com tudo isso** (até a #74):
aprovada; e a #75 passou por ela antes de subir.

**Nada disso foi testado numa máquina Linux ou num Mac de verdade** (o ambiente é um contêiner
Linux sem tela, sem apt de verdade e sem macOS). Os comandos e os formatos de saída vieram da
documentação e do uso conhecido das ferramentas, e os testes usam saídas no formato delas. Vale
um teste em uma máquina de cada antes de publicar o agente para o parque — a lista está em
"O que testar primeiro".

## Remover pacote no Linux: as travas

Como é a tarefa de mais risco da noite, o desenho foi o mais conservador:

1. servidor e agente recusam os pacotes do sistema: o kernel e tudo que começa com `linux-`
   (inclusive os metapacotes, como o `linux-generic`), systemd, glibc/libc6, apt, dpkg, rpm, dnf,
   sudo, openssh-server, a rede (NetworkManager, netplan, wpasupplicant, dhcp), o login e o
   domínio (PAM, sssd, realmd, winbind, krb5), a tela de login (gdm, lightdm, sddm, Xorg), grub,
   shim, o próprio patchd e afins;
2. no Debian/Ubuntu: `dpkg-query` (instalado por inteiro, não *Essential*, não
   *required*/*important*, não retido, uma arquitetura só, **a versão do pedido**), depois
   `apt-get -s remove` e **recusa se qualquer outro pacote sairia junto**; só então
   `dpkg --remove`, que também se recusa se algum pacote instalado depender dele (o
   `apt-get remove` levaria junto o que fosse instalado entre a simulação e a remoção). Não é
   `purge`: a configuração fica;
3. no Fedora/RHEL: `rpm -q` (a versão e o multilib), `rpm -e --test` (recusa se algo depende) e
   `rpm -e`;
4. roda numa unidade passageira do systemd, como as atualizações; o job só conclui quando o
   inventário seguinte não mostra mais o pacote.

Página do programa, campanha de remoção e duplicados continuam só no Windows (de propósito: no
Linux, uma remoção por vez).

## Decisões que tomei sozinho (o caminho mais seguro)

1. **Reiniciar o Mac pelo patchd: não fiz.** O servidor só pede reinício com sinal de reinício
   pendente, e o macOS não expõe esse sinal; mudar a regra seria mexer no job.
2. **"Tentar assim que fechar" no Mac: não fiz.** As regras do Mac não têm o nome do processo
   (o VS Code roda como "Electron", por exemplo); adivinhar poderia fechar o programa errado.
3. **A oferta da Central é por programa.** Uma oferta que já existia para o Windows passa a
   aparecer também no Mac (quando o programa tem receita do Installomator). A página de ofertas
   agora mostra "Windows", "Mac" ou "Windows e Mac" ao lado de cada uma. **Para decidir:** se
   prefere ofertas separadas por sistema.
4. **Pergunta na tela do Linux só com o zenity.** O kdialog foi descartado (o botão padrão dele
   é o "Sim"). Sem zenity, o agente não anuncia o terminal pelo Telegram e diz isso no log.
5. **Linux: remoção sem purge**, e sem comparar a versão (os formatos de versão do inventário e
   do apt diferem); só confere que o pacote ainda está instalado.
6. **Ficaram de fora** (arriscados sem a máquina na mão): configurar a BIOS, a Tela remota e
   instalar as atualizações do macOS (no Apple Silicon o `softwareupdate` pede a senha de um
   usuário para atualizar o sistema).

## O que você precisa fazer

1. **Atualizar o servidor** com o `main` (sem migração nova nesta noite).
2. **Publicar os agentes novos** (`./deploy/agente.sh`) para Linux e Mac; os recursos novos só
   aparecem para quem anuncia a capacidade, então o agente antigo continua como estava.
3. Nos **desktops Linux** onde quiser o terminal pelo Telegram: instalar o `zenity`.
4. Apagar as branches já mescladas, se quiser: `git push origin --delete noite2/pastas-unix
   noite2/pergunta-linux-mac noite2/loja-mac noite2/sentinela-mac2 noite2/descoberta-corrida
   noite2/remover-pacote-linux noite2/sensores-mac noite2/desligar-mac noite2/faxina
   noite2/pergunta-tela-correcoes noite2/launchd-correcoes noite2/compartilhamentos-correcoes
   noite2/loja-mac-correcoes noite2/relatorio feat/telegram-lote feat/telegram-terminal` (confira antes com `git branch -r --merged origin/main`).
   **Não apague `autonomo-2026-12-10`**: tem commits que não estão no `main`.
5. Os worktrees que criei para trabalhar em paralelo continuam no disco da sessão
   (`/home/user/patchd-wt`, `-wt2`, `-wt3`); não apaguei nada.

## O que testar primeiro (numa máquina de cada)

1. Ubuntu com área de trabalho e zenity: `/sh` pelo robô → a pergunta aparece na tela de quem
   está logado → Sim → `uname -a`.
2. Mac: o mesmo pelo osascript; a pergunta Serviço `com.openssh.sshd` com o Acesso remoto
   ligado e desligado; a pergunta Processo `firefox`.
3. Ubuntu: Remover um pacote folha (ex.: `cowsay`) pela aba Software; tentar um pacote com
   dependentes e conferir a recusa com a lista.
4. Mac: a Central de software mostrando a loja com um programa oferecido.
5. Servidor Linux com Samba: a pergunta Pastas compartilhadas.

## A caça a bugs: revisão de código de cada entrega da noite

Revisei as entregas da noite com a revisão de código e corrigi o que se confirmou. Os achados
mais sérios:

- **Linux, terminal pelo Telegram: o agente podia travar.** Ele lia todo arquivo de
  `/run/systemd/sessions`, inclusive o FIFO `<id>.ref` que o logind deixa por sessão, e ler um
  FIFO trava até o logout (#70).
- **A janela que não abriu virava "recusou"**: sem acesso à tela, o robô dizia que a pessoa na
  máquina tinha recusado. Agora diz que a pergunta não foi feita, com o erro (#70).
- **Remoção de pacote:** o metapacote do kernel podia sair, e a trava "nada sai junto" era só
  a simulação (#69).
- **Mac:** comando morto pelo prazo virava "não existe"; serviço desinstalado podia sair
  "parado" (#71). Sem pasta compartilhada, a pergunta dava erro (#72).
- **Mac, desligar (#75):** o `/sbin/shutdown` com hora marcada se desdobra, e o processo filho
  segurava a saída que o agente lia: o agente ficava esperando até a máquina desligar, e o
  resultado "desligando em 2 min" não chegava ao servidor. Na mesma PR, a sentinela do Mac
  descartava para sempre a lista com um recibo ilegível e parava as medidas de desempenho
  enquanto listava.
- **Pastas compartilhadas:** alarmes falsos (`valid users` com convidado), aberturas perdidas
  (NFS para `0.0.0.0/0`, as usershares do gerenciador de arquivos) e o mesmo nome contado duas
  vezes no parque misto (#72).

Observações que ficaram como estão:

- o nome do processo no Mac é o comando do `ps` (o `argv[0]`): um programa que se apresenta com
  outro nome aparece com ele (documentado);
- o `gofmt` pendente em `internal/descoberta/descoberta.go` foi corrigido na #69 (o CI só
  confere o gofmt de uma lista de arquivos, e esse não estava nela).
- O staticcheck com GOOS=darwin acusa funções sem uso em `cmd/agent` (appcopy.go, boxkey.go,
  systemd.go: código de Windows/Linux sem a etiqueta de sistema). Não é bug; o CI não roda o
  staticcheck para o Mac.
- Às 03:00 UTC o disco da sessão encheu (o cache de compilação do Go passou de 50 GB). O modo
  automático negou limpar o cache. Daí em diante rodei só os testes dos pacotes tocados, que
  ainda cabiam, e deixei a suíte completa para o CI; no fim, nem isso coube. Às ~10:20 UTC
  você liberou a limpeza (`go clean -cache`, 57 GB livres) e voltei à verificação completa.
- O job do macOS no CI "cancelou" duas vezes (#69 e #75): era a fila sem executor do macOS
  estourando o prazo de 15 min do job, não um teste travado; rodado de novo, passou em ~4 min.
- Entre ~04:00 e 06:30 UTC o seu limite de uso parou a sessão; retomei de onde estava.

---

# Relatório da manhã — noite de 14 para 15/12/2026: o robô do Telegram para o plantão

Seu pedido: trabalhar a noite toda, uma tarefa por vez (terminar, testar, commit no `main`),
sem perguntar, foco no **Telegram**, em melhorias, automações e na facilidade para os
**plantonistas**. No meio da noite você explicou que plantão é o **suporte do atendimento**:
instalar aplicativos, corrigir o notebook. Refiz o plano para isso.

Tudo está no `main`, cada tarefa por uma PR com o CI verde, mesclada (squash), sem force push.
Nada foi publicado: sem release, sem deploy, sem mexer em `.env`, sem apagar arquivo. O
relatório das noites anteriores continua abaixo, a partir de "Relatório da manhã — trabalho
autônomo de 10/12 a 14/12/2026".

## O que o plantonista faz agora pelo celular

Tudo começa em `/maquina NOME` (ou IP, usuário, começo do ID), na conversa privada com o robô:

1. **Ver a máquina**: sistema, online agora ou há quanto tempo, IP, quem está logado, local
   do patrimônio, situação das atualizações e o link do painel.
2. **Buscar atualizações agora**: o job `rescan` do painel.
3. **Instalar ou atualizar programa**: só o que a TI já liberou: a atualização com versão
   aprovada (a mesma do botão Atualizar do painel) e a **instalação nova** de um programa que
   o autoatendimento oferece instalar, com versão aprovada e instalador guardado.
4. **Executar correção (script)**: os pacotes de scripts que você **liberar para o plantão**
   em Automação › Scripts (novo botão), sempre com o Run e os parâmetros salvos.
5. **Reiniciar com aviso**: aviso de 5 ou 15 min na tela do usuário, mostrando antes quantas
   sessões estavam ativas; só com reinício pendente (a regra do painel).
6. **O resultado volta no privado**: quando o job termina (concluído, falhou, adiado,
   expirado...), o robô manda o estado, o detalhe do agente e o link da aba Tarefas.
7. Em `/pendencias`, o pedido do autoatendimento agora tem **Recusar**, com o motivo que o
   usuário vê em Meus pedidos.

Cada ação pede **Confirmar** e o **código do autenticador** (TOTP), e vai para a trilha em nome
da conta vinculada, com "via Telegram". Um job em aberto do mesmo tipo por máquina: o robô não
repete o que já está pedido.

## Entregas da noite

| Tarefa | PR | Commit no main | O que mudou |
|---|---|---|---|
| N1 | #52 | `ef5734f` | `/maquina`: consulta rápida e "Buscar atualizações agora" |
| N2 | #53 | `f684c4a` | Instalar ou atualizar programa pelo robô; o núcleo do botão do painel virou `issueThirdParty` (o painel não mudou) |
| N3 | #54 | `0a4f6d0` | Correção por script liberado ao plantão (migração **0101**, botão no painel) e reinício com aviso |
| N4 | #55 | `a7fc0df` | Resultado do job no privado de quem pediu (migração **0102**) |
| N5 | #56 | `14b728f` | Recusar pedido do autoatendimento com motivo (também pede o código) |
| N6 | #57 | `0890ac8` | Caça a bugs: o texto das falhas do código dizia "Nada foi aprovado" em pedidos e recusas; testes que faltavam |

Testes: cada tarefa passou pela verificação completa (gofmt, `go vet` em Linux, Windows e
macOS, staticcheck, gosec e a suíte inteira com PostgreSQL), e o CI do GitHub ficou verde antes
de cada mesclagem. Testes novos: `TestRoboMaquina`, `TestRoboInstalar`,
`TestRoboCorrecaoEReinicio`, `TestRoboResultadoNoPrivado`, `TestRoboRecusaPedido` (o primeiro
teste do pedido do autoatendimento pelo robô) e os de store `testarBundles` (plantão) e
`testarTGWatch`, em memória e no PostgreSQL. O robô foi testado contra um Telegram de mentira
(servidor HTTPS local); **não** testei contra o Telegram de verdade nem num agente real.

## Decisões que tomei sozinho (o caminho mais seguro)

1. **Instalação nova pelo robô só de programa oferecido no autoatendimento.** O painel não tem
   "instalar programa novo numa máquina"; para não abrir um caminho novo, reaproveitei a lista
   que a TI já mantém (Automação › Autoatendimento, "pode instalar"), com versão aprovada e
   instalador guardado. O grupo da oferta não conta (quem pede é a TI). Programas por usuário
   ficam fora (só a Central de software instala no perfil de quem pede). **Para decidir:** se
   preferir uma lista própria "liberado para o plantão" para programas, como fiz nos scripts.
2. **Script só de pacote liberado ao plantão, com a configuração salva.** Nenhum pacote vem
   liberado; o plantonista não muda Run nem parâmetros. Mudar a configuração padrão depois
   vale também para o robô.
3. **Reinício só com reinício pendente.** É a regra do painel, e o agente confere de novo na
   hora. Reiniciar "à força" um notebook travado exige mudar o job/agente (protocolo), e a
   regra é não mexer nisso sem necessidade comprovada. **Para decidir:** se o plantão precisa
   disso, é uma tarefa própria (job novo, agente novo publicado).
4. **A recusa de pedido também pede o código do autenticador**, como as aprovações. Se o motivo
   digitado parecer o código (só dígitos), o robô apaga a mensagem e pede o motivo em palavras.
5. **Pedidos feitos no painel não avisam no Telegram**: só os pedidos feitos pelo robô voltam
   no privado de quem pediu.
6. O **resumo diário no canal** ficou de fora: com a sua correção, a prioridade foi o suporte.

## O que você precisa fazer

1. **Atualizar o servidor** com o `main`. As migrações 0101 e 0102 rodam sozinhas ao subir.
   No Podman, se ainda não rodou depois da PR #47, rode de novo `./deploy/podman/instalar.sh`
   (ele monta o segredo do Telegram).
2. **Telegram**, se ainda não terminou: o ID do canal (`-100…`) em Preferências; cada
   plantonista cadastra o autenticador em Configuração › Telegram e manda `/vincular CÓDIGO`.
   Confira com `patchd-server telegram status` e `patchd-server telegram test`.
3. **Liberar o que o plantão pode fazer**: em Automação › Scripts, abra cada pacote de correção,
   salve o Run e use **Liberar para o plantão**; em Automação › Autoatendimento, ofereça
   ("pode instalar") os programas que o plantão instala e aprove as versões.
4. Experimentar com um notebook de teste: `/maquina`, instalar, correção, reiniciar, e esperar
   o resultado no privado.
5. **Apagar os branches já mesclados** (a sessão não consegue apagar no GitHub). Os desta noite:

   ```
   git push origin --delete noite/telegram-maquina noite/telegram-instalar noite/telegram-correcao \
     noite/telegram-resultado noite/telegram-recusar noite/telegram-cacabugs noite/relatorio
   ```

   Não apague o `autonomo-2026-12-10`: ele tem commits de relatório que não foram para o `main`.

## Ideias para as próximas noites (plantão e automações)

- `/jobs` no robô: o que está em aberto nas máquinas que eu pedi, com Cancelar.
- **Ligar pela rede** (Wake-on-LAN) pelo robô antes de instalar num notebook desligado.
- Lista própria de **programas liberados para o plantão** (decisão 1).
- **Reinício forçado** para notebook travado (decisão 3), com job e agente novos.
- **Resumo diário no canal**: pedidos esperando, jobs que falharam, máquinas sem contato.
- Escalar no canal o job pedido pelo robô que **falhou**, para outro plantonista ver.

---

# Relatório da manhã — trabalho autônomo de 10/12 a 14/12/2026

**A lista completa de todas as alterações desde o início do modo autônomo está no
[`RELATORIO-FINAL.md`](RELATORIO-FINAL.md)** (gerada do histórico e refeita a cada entrega). Desde
o seu pedido de 12/12, cada entrega terminada vai para o `main` por uma PR mesclada.

Tudo está no branch **`autonomo-2026-12-10`**. Até 12/12 nada foi para o `main`; nada foi publicado: sem
release, sem deploy, sem mexer em `.env` e sem apagar arquivo. O servidor só recebe estas
mudanças depois que você revisar e mesclar (veja "Como levar para o servidor", no fim da
primeira rodada).

O relatório tem quatro partes, da mais nova para a mais antiga:

0. **o RustDesk saiu do patchd** (seu pedido de 11/12), logo abaixo;
1. **terceira rodada**: os vizinhos na rede;
2. **segunda rodada**: a Tela remota (o pedido sobre o RustDesk);
3. **primeira rodada**: auditoria, avisos e Shield.

## O RustDesk saiu do patchd

Commit `fddd0d0`. Pedido: *"Remover totalmente o rustdesk já que está sendo implementado o acesso remoto"*. O
acesso remoto do patchd passa a ser só a **Tela remota**. As duas perguntas que fiz ficaram sem
resposta (a sessão reiniciou), então segui o caminho mais seguro:

- **Saiu:** a configuração do RustDesk pelo agente, o ID no estado da máquina, o job de senha
  temporária, os três parâmetros (servidor, relé, chave), o cartão e as rotas na página da
  máquina, a parte do RustDesk em Inventário › Acesso remoto (a página ficou só com a
  supervisão das sessões da Tela remota), o alerta, `deploy/rustdesk.sh`,
  `deploy/podman/rustdesk/` e `docs/acesso-remoto.md`.
- **Ficou, de propósito:**
  - **um passo de segurança no agente do Windows**: se uma máquina estiver com a senha
    temporária do RustDesk aberta na hora da atualização, o agente novo fecha a janela ao subir
    (troca a senha por uma que ninguém conhece e volta ao aceite na tela). Quem fechava no
    prazo era o agente antigo; sem isso, a janela ficaria aberta para sempre;
  - os rótulos da auditoria e do job antigo, para o histórico continuar legível;
  - o RustDesk **instalado** nas máquinas: o patchd nunca o instalou, só configurava. Ele fica
    como está e, sem o servidor, não conecta. Para desinstalar, use a Central, uma campanha ou
    a padronização, como qualquer programa;
  - três linhas **comentadas** do RustDesk no `deploy/.env.exemplo` (sua regra: não mexo
    nele). Não têm efeito; apague quando quiser.
- **Compatibilidade:** o agente que já está na frota continua funcionando. O servidor ignora o
  RustDesk que ele ainda mandar (teste), e ele, sem a configuração no check-in, só fecha uma
  senha temporária aberta e para de mexer no RustDesk.
- **Banco:** nada a apagar. O RustDesk não tinha tabela nem coluna (ia dentro do estado da
  máquina); os valores dos três parâmetros, se gravados, ficam ignorados.

**O que você faz no servidor**, depois de mesclar (os contêineres não foram tocados):

```bash
# como o usuário que roda o patchd (o mesmo do deploy):
systemctl --user stop patchd-rustdesk-hbbr.service patchd-rustdesk-hbbs.service patchd-rustdesk-pod.service
rm -f ~/.config/containers/systemd/{patchd-rustdesk.pod,patchd-rustdesk-hbbs.container,patchd-rustdesk-hbbr.container,patchd-rustdesk.volume}
systemctl --user daemon-reload
podman volume rm patchd-rustdesk        # opcional: apaga a chave do servidor RustDesk

# como root, se o firewalld abriu as portas:
firewall-cmd --permanent --remove-port=21115-21117/tcp --remove-port=21116/udp && firewall-cmd --reload
```

Se o RustDesk passava pelo relé da nuvem, `docs/rele.md`, seção 7, tem o desfazer no relé.

**Testado:** a suíte inteira com PostgreSQL, `go vet` nos três sistemas, staticcheck e gosec;
o passo de segurança com um RustDesk falso (fecha a janela, não mexe nas outras opções, sem
RustDesk só apaga o registro, recusado tenta de novo). **Não testado:** num Windows de verdade
com o RustDesk.

## Caça a bugs depois do RustDesk (noite de 11/12 até 12:00 de 12/12, UTC-4)

Fase 7 do `PLANO.md`. Cada linha é um commit; o CI de cada um foi conferido.

**O que mais importa desta noite (leia isto primeiro):**

1. **Sugestões de programa (o seu pedido)** estão prontas de ponta a ponta: Central de
   software (Loja e Meus pedidos), painel (Automação › Autoatendimento), terminal e aviso por
   e-mail (desligado por padrão). Linhas S1 a S6.
2. **Segurança:** a credencial de cada máquina (e o segredo do OIDC) iria em texto claro se um
   proxy na frente do servidor redirecionasse de https para http; agora é recusado (B5v, B5w).
   Downloads do servidor sem SHA-256 não recuam mais para http (B5f, B5g). Teto de sugestões
   por máquina contra credencial roubada (S6).
3. **Programas duplicados podiam remover a versão nova:** a comparação de versões de terceiros
   não era consistente (B5x). Corrigida, e com versão que o patchd não sabe comparar ele não
   remove nada. O mesmo defeito estava na escolha da versão do winget, na Central, no Evergreen
   e em mais quatro lugares (B5y, B5z, B5aa).
4. **Dados que sumiam:** a resposta inteira de um computador a uma pergunta ao parque se perdia
   por um item sem identificador com nome longo (B5r); a Central de software sumia se a
   atualização dela falhasse no meio (B5i); campanhas Apple travavam umas às outras (B5m); a
   sincronização Apple com credencial ilegível ficava sem rastro e tentava a cada minuto (B5l).
5. **Texto recusado sem motivo:** limites medidos em bytes contra o formulário em caracteres
   (B5a a B5d), quebras de linha do formulário contadas em dobro (B5p), texto colado com
   quebras de outro sistema (B5o) e o tab de planilha nas sugestões (B5aj).
6. **Madrugada e manhã de 12/12 (B5ae a B5bi):**
   - **Check-in que perdia dados:** uma amostra de desempenho ruim jogava fora até 24 horas de
     gráfico (B5ae), e um item com defeito no estado (como um tipo de sessão que um agente mais
     novo conhece) apagava rede, discos e usuários da página da máquina (B5af).
   - **Privacidade nas sugestões de programa (bug meu, da funcionalidade nova):** no Mac e no
     Linux, duas pessoas com a mesma conta local em computadores diferentes viam as sugestões
     uma da outra (B5ai). O mesmo efeito no Shield ficou como decisão sua (ver abaixo).
   - **Erro meu pego por mim:** a correção B5ae fazia o check-in falhar com um lote de mais de
     24 horas de amostras; corrigido antes de chegar em produção (B5ak).
   - Mensagens com acento partido (B5ah), aviso da bandeja cortado no meio (B5al).
   - **Vision One mostrando dados do computador errado (B5aq, B5au, B5at):** o vínculo aceitava
     IPs que muitos computadores têm iguais (Docker, placas desconectadas), nomes repetidos no
     Vision One ("MacBook-Pro") e o endereço do relé, igual para todo notebook fora da rede.
   - Nome completo trocado no Autoatendimento para contas locais do Mac e do Linux (B5ar);
     espaço sobrando em nome de prédio do patrimônio, achado pelo fuzz longo (B5as).
   - **Computador no prédio errado (B5ay, B5az):** o nome automático do Windows
     ("DESKTOP-4F7G2H1") e o "-2" do Mac ligavam a tombos baixos do patrimônio.
   - **Shield (B5aw, B5ba):** em laboratório clonado sem sysprep, alunos de computadores
     diferentes viravam um jogador só; e SSH de manutenção contava como uso da máquina.
   - Aviso falso de "mesma máquina" por variantes de serial genérico (B5ax).
   - **Números que pareciam o total, mas eram só uma parte (B5bc a B5bi):** o terminal, os
     cartões do Autoatendimento (sugestões novas, aguardando a TI), o relatório de pedidos e a
     página de alertas contavam só o que cabia na lista; o filtro de alertas por medida era
     aplicado depois do limite e escondia alertas. Agora contam tudo ou avisam do corte.
   - Guardas sem bug achado: NUL no banco (B5ag), textos longos em todo formulário do painel
     (B5an), fuzz do estado, do desempenho, do CSV do patrimônio, da janela de manutenção e dos
     alertas de desempenho (B5am, B5ao, B5ap, B5av); os 37 fuzz do repositório por 90 s cada;
     detector de corrida na suíte inteira: nenhuma.
7. **Dashboards ao vivo (o seu pedido de 12/12, linhas D1 a D9):** a página nova
   **Monitoramento › Ao vivo** (`/painel/ao-vivo`) mostra o parque agora em mostradores tipo
   gauge (online agora, em dia, CPU e memória médias, disco crítico), números (jobs, alertas,
   Tela remota, pedidos), gráficos da última hora e das últimas 24 h, as 10 máquinas com mais
   CPU e com menos disco, a grade **Por prédio** (online e em dia de cada prédio do
   patrimônio) e, para o admin, a saúde do servidor. Tudo desenhado no servidor em SVG, sem
   JavaScript e sem biblioteca de fora (a CSP do painel continua a mesma): a página se
   recarrega sozinha a cada 15, 30 ou 60 s, ou fica pausada. `?tv=1` é o **modo TV**, sem o
   menu, para uma tela da equipe. **Personalizar** esconde os blocos que a conta não quer ver.
   Com várias TVs abertas, o banco vê no máximo uma leitura a cada 10 s; medida com 2.000
   máquinas, 120 mil amostras, 50 mil jobs e 40 prédios: 0,13 s. Conferida no Chromium em
   390 e 1280 px (sem rolagem lateral, com nomes de 255 caracteres) e nas checagens de
   acessibilidade, nos temas claro e escuro. Depois vieram (fase 10, D10 a D12) os **alertas
   abertos agora**, os **jobs que acabaram de terminar** e os **mostradores na aba Desempenho
   de cada máquina**, com "atualizar sozinha".
   - **Erro meu, corrigido (B9g):** a primeira versão contava como "online" quem falou nos
     últimos 5 minutos e usava medidas de 10 minutos, mas o agente só manda as medidas no
     check-in (de hora em hora, por padrão). Com isso, o "online agora" mostraria uns 8% das
     máquinas ligadas. Agora o "agora" é o intervalo de check-in configurado (com folga), e os
     gráficos avisam que os minutos recentes vão sendo preenchidos.
8. **Tudo no `main` (seu pedido de 12/12):** desde então, cada entrega terminada vai para o
   `main` por uma PR, mesclada depois do CI verde. As PRs mescladas ficam fechadas, sem force
   push. A lista completa de tudo, desde o início do modo autônomo, está no
   [`RELATORIO-FINAL.md`](RELATORIO-FINAL.md). Na primeira PR, o CI pegou seis falhas novas
   da biblioteca padrão do Go, publicadas no mesmo dia: subi para o Go 1.27.5 (B9b). **Gere a
   release nova de servidor e agente quando publicar.**
9. **Caça a bugs depois dos dashboards (fase 9):**
   - um volume com conta estranha jogava fora a amostra de desempenho inteira (B9d);
   - a lista de versões do Fedora não tinha teto de páginas (B9e);
   - a CPU saía com 0% falso quando o contador do sistema voltava (B9f);
   - testes novos da conferência do servidor no "ok" dos jobs (B9a);
   - três decisões anotadas para você (B9c).
10. **Mais leve e mais rápido (seu pedido de 12/12, fase 11, linhas P1 a P4):** medi antes de
    mexer.
    - **Painel:** com 2.000 máquinas, toda página responde em até 30 ms; não é o gargalo.
    - **Custo contínuo:** vinha do canal em tempo real (cada agente, a cada 45 s). O pedido de
      rotina não vai mais ao log (eram perto de 4 milhões de linhas por dia) e consulta o banco
      um sétimo das vezes (P1, P2).
    - **Agente:** pico de 16 a 18 MB, coletas em dezenas de milissegundos. A vigia de cada
      minuto parou de listar os serviços sem usar (1.440 processos a menos por dia em cada
      Linux e Mac, P3). No Linux, a lista de software só é refeita quando o banco de pacotes
      muda (P4).
    - **O que já estava otimizado:** compressão dos envios do agente, cache do CSS, gravação
      das amostras em lote e o Ao vivo com cópia de 10 s (0,13 s com 2.000 máquinas).

Quase todos os achados vieram de testes de entradas aleatórias (fuzzing) e de ferramentas de
análise; os testes ficaram no repositório e rodam com a suíte.

| Commit | O que muda |
|---|---|
| `36b94ec` | **Botões que apagam sem a cor de perigo:** "Remover" a senha padrão da BIOS, "Revogar" uma exceção do Shield e "Remover exceção" no Apple Business usavam o estilo comum, e não o vermelho de ação destrutiva. Corrigidos, com um teste que lê os modelos e exige a classe em todo botão de aposentar, excluir, apagar, remover, revogar, zerar, encerrar e desligar (30 botões). O "Desligar" de uma faixa da descoberta fica comum, de propósito: é um liga/desliga, com o "Ligar" ao lado. Conferi também que não sobrou texto do RustDesk no painel nem nos docs |
| `70911c2` | **Tabelas do Shield rolando a página no celular:** 15 tabelas do Shield e 1 do Vision One estavam fora da caixa que rola de lado; no celular, uma tabela larga fazia a página inteira rolar. Agora estão dentro, como as outras 110 do painel. Teste novo que lê os modelos e exige a caixa em todas as 127 |
| `d32b028` | **Tela remota, revisão de segurança (sem achados):** agora que ela é o único acesso remoto, conferi quem pode o quê. O agente só alimenta a sessão da própria máquina; só o admin que abriu vê o vídeo e manda entrada; há uma sessão por máquina e limite por hora; sessão abandonada e parada do servidor encerram; o texto digitado não vai para log. Tudo já tinha teste; acrescentei que outro admin também não manda tecla, texto, rolagem nem encerra a sessão de alguém |
| `7e5cc73` | **Apple Business, nomes com acento recusados:** os nomes da campanha (100), da integração (100) e do Blueprint (255), e a descrição (4.000), eram conferidos em **bytes**, e o formulário limita em **caracteres**. Um nome com acentos perto do limite passava no navegador e voltava recusado, com a mensagem "informe nome e Blueprint" (no nome da integração, a mensagem até dizia "até 100 caracteres"). Agora contam caracteres. Teste novo da conferência da campanha, recusa por recusa, que falha sem a correção |
| `37df1ca` | **Mais três textos com acento recusados:** o motivo da mesclagem de máquinas (até 500), o nome da campanha (até 100) e a nota da política do Shield (até 200) também contavam bytes, enquanto o formulário conta caracteres. As mensagens de erro até diziam "caracteres". O nome da campanha importa também para o Apple Business, que grava por aqui. Agora contam caracteres; testes que falham sem a correção |
| `3ad9214` | **E o motivo da exceção do Apple Business:** até 400 no formulário, conferido em bytes no banco; um motivo com acentos perto do limite voltava como "informe um motivo e uma validade". Agora conta caracteres. Conferi os outros motivos (Tela remota, terminal, BIOS, aposentar): já contavam caracteres |
| `b5a10f2` | **Fim desse tipo de bug, com guarda:** mais três textos em bytes (o nome do valor de registro nas perguntas, o usuário da instalação automática e o nome de andar na linha de comando) passam a contar caracteres. E um teste novo lê o código e quebra se alguém voltar a medir em bytes um texto digitado (nome, motivo, nota, descrição, título…), com a lista do que fica de propósito (identificadores só ASCII e dados do manifesto). Um agente antigo, como hoje, recusa a pergunta com nome de valor acentuado acima de 128 bytes (raro) |
| `6fc7b19` | **CSV em fluxo:** a tabela em fluxo (o CSV das perguntas) não tinha teste. Ela protege contra fórmulas como as outras exportações, mas alterava a linha de quem chamava (o `'` antes de `=`). Sem efeito hoje, porque o único uso passa valores soltos; ficou corrigido antes de alguém tropeçar nisso. Cobertura do pacote de 67,8% para 81,4% |
| `91e840e` | **Segurança no download de instaladores sem SHA-256:** para os fabricantes que não publicam o hash (o Chrome, pelo Evergreen), o servidor calcula o SHA-256 no caminho. Se o site redirecionasse para http, o download recuava para http mesmo assim. Esse recuo foi pensado para quando há o SHA-256 do manifesto para conferir; sem ele, quem estivesse no caminho poderia trocar o arquivo, e só a conferência da assinatura no agente segurava. Agora, sem SHA-256, só vale o https do espelho; sem ele, o download é recusado com o motivo. Teste que falha sem a correção; `docs/operacao.md` atualizado |
| `ccf802d` | **A assinatura que vira regra só por https:** no Incluir programa, o servidor lê quem assinou o instalador e já preenche a "organização aceita", que é a regra que o agente confere. Essa leitura aceitava link e redirecionamento http; quem estivesse no caminho poderia pôr ali uma organização parecida com a verdadeira, e o admin aceitaria sem perceber. Agora é só https; com http, o campo vem vazio com o motivo, para preencher à mão. Conferi os outros downloads do servidor: já eram só https (o cache de repositórios usa http por desenho, com a assinatura GPG do apt) |
| `24d5b2d` | B5h | **Evergreen com teste e conferência no próprio lugar:** a fonte Evergreen (baixar o instalador pelo link que o Evergreen informa) não tinha nenhum teste. Escrevi o teste da fonte inteira e, de quebra, o download passou a conferir o que a consulta devolve (link https, SHA-256 bem formado) em vez de confiar que o cliente já conferiu: um SHA-256 curto faria o servidor cair no corte do texto. Hoje o cliente real já filtra; é defesa em profundidade |
| `a22970c` | S1 | **Sugestões de programa (o seu pedido), parte 1, o servidor:** a rota do agente `POST /api/v1/agent/selfservice/suggest` recebe o nome do programa (2 a 100 caracteres) e, se o usuário quiser, para que precisa (até 500). Quem sugere vem do token do Windows, como no pedido. A mesma sugestão repetida (de quem ainda espera resposta) não grava, e cada conta tem no máximo 5 sem resposta final. A loja passa a trazer as sugestões da conta com a resposta da TI. Tabela nova `selfservice_suggestions` (migração 0098); fica na auditoria como `autoatendimento.sugestao` |
| `7d35a3b` | S2 | **Sugestões de programa, parte 2, a Central de software:** no fim da Loja, "Não achou o programa de que precisa?" com o nome e, se quiser, para que precisa. Se a busca não achou nada, o nome já vem preenchido; se a sugestão não for aceita (repetida, texto longo), o texto volta ao formulário. Em Meus pedidos, "Minhas sugestões" mostra cada uma com a situação (enviada, em avaliação, aceita, recusada) e a resposta da TI; quando a TI responde, o ícone avisa. Também pelo terminal: `patchd-agent selfservice suggest -name ... [-detail ...]`. Conferi no navegador (computador e celular, sem rolagem lateral) |
| `35340bc` | S3 | **Sugestões de programa, parte 3, o painel:** em Automação › Autoatendimento, o cartão "Sugestões de programa" lista as abertas e as respondidas recentes (usuário, máquina, programa, para que precisa). O admin responde ali: **Vamos avaliar** (continua aberta), **Incluído** ou **Recusado** (a recusa exige o motivo; a resposta final não muda depois). A nota é o que o usuário lê na Central, e o ícone dele avisa. As sugestões novas entram no número do menu "Pedidos de software" e num cartão próprio. Incluir o programa na loja continua pelo caminho de sempre (Terceiros + oferta); "Incluído" é só o aviso. Docs: `docs/operacao.md`, seção "Sugestões de programa no autoatendimento" |
| `2fabf86` | B5i | **A Central não some numa atualização que falha:** a CI ficou vermelha uma vez num teste da Central no Windows. A causa estava no agente: ao atualizar a Central, ele tirava a cópia em uso do caminho *antes* de gravar a nova; se a gravação falhasse (disco cheio, antivírus segurando o arquivo), a Central aberta fechava ("sumida") e ninguém a abria de novo até a próxima atualização. Agora a nova é gravada inteira ao lado e só então troca de lugar (se a troca falha, a antiga volta). Teste da gravação que falha; o teste instável passou 20 vezes seguidas com `-race` |
| `facc9bd` | S4 | **Sugestões por e-mail (opcional):** novo tipo de aviso `sugestoes`. Deixei **desligado por padrão** para não mudar a caixa de entrada de ninguém sem pedir; para ligar: Configuração › Parâmetros › Notificações › Avisos, marcar "sugestões de programa novas". O e-mail traz só o nome do programa e a conta (o texto livre do usuário fica no painel) e cada sugestão sai uma vez |
| `04347d0` | S5 | **Sugestões também pelo terminal**, como a fila de pedidos: `patchd-server selfservice suggestions [-all]` e `patchd-server selfservice answer -id N -state avaliando\|adicionado\|recusado [-note "..."]`. O painel e o terminal usam a mesma regra (o mesmo serviço) |
| `95d8a40` | B5j | **Testes que faltavam:** a ajuda das opções em português (os dois binários) e os itens de limpeza no Linux (cada ferramenta, a falta dela e a falha). Nenhum bug; só um rótulo: no Linux, "limpeza de componentes (DISM)" na verdade compacta o journal do systemd |
| `30de172` | B5k | **Conferências do protocolo com teste:** as funções que conferem o que chega dos agentes e do painel estavam sem teste próprio. Um achado pequeno: o endereço do relé aceitava quebra de linha e tab; agora recusa. Conferi também que a "Minha Proteção" nunca manda à Central mais itens do que ela aceita (se mandasse, a aba sumiria) |
| `510b6f5` | S6 | **Revisão de segurança das sugestões:** a conta de quem sugere é a que o agente informa, e quem roubasse a credencial de uma máquina poderia inventar contas e encher a lista. Agora cada máquina tem no máximo 20 sugestões sem resposta. O resto conferi e já estava certo (texto conferido e escapado, só admin responde, formulários com conferência de origem) |
| `4591e74` | B5l | **Apple Business com a credencial que não abre:** se a chave mestra fosse trocada sem regravar a credencial do Apple Business, a sincronização falhava sem deixar rastro no painel, o "Sincronizar agora" ficava pendurado na fila e o servidor tentava de novo a cada minuto (enchendo o log). Agora a falha aparece no painel com o motivo, a próxima tentativa fica para 15 minutos e o pedido sai da fila |
| `a2fbf97` | B5m | **Campanhas Apple não travam umas às outras:** uma campanha com problema (dados ilegíveis, ou algo que a Apple recuse) parava todas as outras campanhas Apple, para sempre. Agora cada uma anda por si, e a com problema aparece no log |
| `c72413d` | B5n | **Varredura de ponteiro nulo:** passei uma ferramenta de análise (só no ambiente de trabalho, nada no repositório). Os avisos que conferi nos pontos sensíveis eram falsos. Acrescentei o teste que faltava para o agente de Linux e macOS ao subir (ele chama o fechamento do resto do RustDesk com "nada", e isso não pode quebrar) |
| `c5647fa` | B5o | **Sugestão com texto colado:** um teste de entradas aleatórias (fuzzing) achou que um texto com quebras de linha de outro sistema (o "CR" solto) era recusado com "caractere de controle", mensagem que o usuário não entende. Agora essas quebras viram quebras normais, no texto do usuário e na resposta da TI |
| `5904d4c` | B5p | **Texto de várias linhas recusado sem motivo no Apple Business:** o navegador conta cada quebra de linha como um caractere, mas envia como dois. Um motivo de exceção (até 400) ou uma descrição de Blueprint (até 4000) com várias linhas, que o formulário aceitava, chegava acima do limite e voltava recusado. Corrigido |
| `11461cd` | B5q | **A ordem das versões é consistente:** um teste de entradas aleatórias conferiu que a comparação de versões (Debian/Ubuntu, Fedora/RHEL, semver e numérica) é transitiva, o que garante que "a mais nova" não muda conforme a ordem da lista. Nenhum bug; a única exceção é uma regra proposital do rpm (versão sem release vale para qualquer release) |
| `0441949` | B5r | **Resposta de pergunta ao parque que sumia:** se um computador devolvesse um item sem identificador e com nome longo (mais de 100 caracteres), o banco recusava esse item, e com ele a resposta inteira daquele computador ficava fora do resultado da pergunta. Achado por teste de entradas aleatórias; corrigido |
| `a3e11a2` | B5s | **Parâmetros dos jobs e limites do banco:** teste de entradas aleatórias nos 15 tipos de job (o servidor e o agente leem os parâmetros do mesmo jeito) e conferência dos dados que vêm de fora contra os limites do banco. Nenhum bug |
| `aba27b1` | B5t | **Mais ferramentas de análise, nada no código de produção:** conferi conexões HTTP e consultas ao banco que ficassem abertas (vazariam recursos com o servidor no ar por dias) e outros erros clássicos. Tudo limpo. Só reforcei um teste do agente que não provava o que dizia (o intervalo de check-in guardado valer ao reiniciar) |
| `cdb3fd8` | B5u | **O código só de Windows e macOS também conferido**, com as mesmas ferramentas (a Tela remota, o canal local e o ícone da Central só compilam lá). Nada achado. E um teste de entradas aleatórias para o nome de prédio e andar mostrado no painel (estável, sem depender de maiúsculas) |
| `a0e81a6` | B5v | **A credencial das máquinas não vai mais sem criptografia num redirecionamento:** se um proxy na frente do servidor redirecionasse de https para http, o agente seguia e mandava a credencial da máquina junto, em texto claro (comportamento do Go, que conferi na prática). Agora o agente recusa esse redirecionamento (e avisa no log); de http para https segue normal. Vale para o check-in, os downloads e o registro de máquina nova |
| `9f6aadd` | B5w | **O mesmo cuidado no login pelo provedor de identidade (OIDC):** o segredo do patchd junto ao provedor também iria em texto claro se a troca de código fosse redirecionada para http. Agora é recusado. As outras integrações (Apple Business, Vision One) já não seguiam redirecionamento |
| `88b1284` | B5x | **Programas duplicados: risco de remover a versão nova.** A comparação de versões dos programas de terceiros dava resultados inconsistentes quando havia versões em formatos diferentes (por exemplo "1.10" e "1.5-1"). Na tela de programas duplicados, isso podia fazer o patchd manter a versão antiga e marcar a nova para remoção. Corrigido de duas formas: a comparação ficou consistente, e quando há versão que o patchd não sabe comparar, ele não remove nada naquela máquina e diz por quê. Achado por teste de entradas aleatórias |
| `17d5c7b` | B5y | **O mesmo defeito de comparação em mais três lugares:** na escolha da versão mais nova do winget (a que o servidor baixa), no "há atualização?" da Central e na ordem das versões das respostas das perguntas. Unifiquei a regra num lugar só e testei com entradas aleatórias |
| `a009234` | B5z | **Evergreen podia escolher a "versão" errada:** se a lista do Evergreen trouxesse primeiro uma linha com versão que não é número (como "Nightly"), o patchd a tomava como a mais nova e o download falhava. Agora escolhe a maior versão de verdade |
| `7278c9e` | B5aa | **Mais quatro lugares que escolhiam a versão "mais nova" errada** quando havia uma versão fora do padrão: a referência dos instaladores enviados pelo painel, a versão aprovada que vai para os Macs, a mostrada em Configuração › Autoatendimento e a que a campanha de terceiros instala. Todas usam agora a mesma regra consistente |
| `e8c3723` | B5ab | **Teste instável da descoberta no macOS:** a CI ficou vermelha uma vez só no macOS. Era o teste lendo a página no instante entre gravar o resultado da varredura e sair do modo "varrendo" (ainda mostrava o último IP sondado). Corrigido o teste; o produto está certo |
| `2b66390` | B5ac | **Shield › Pessoas com erro 500 por um link de página absurdo**, e a busca de Pessoas e de Equipamentos cortando um acento no meio (a busca não achava nada e a página saía com caractere quebrado). Corrigidos, com teste no banco de verdade |
| `8d078a2` | B5ad | **Teste-guarda para links com números absurdos:** todas as páginas do painel são abertas com números extremos nos parâmetros (página, quantidade por página, dias...) contra o banco de verdade, e nenhuma pode dar erro de servidor. Só a do Shield falhava, e já estava corrigida |
| `5fe0e04` | B5ae | **Gráfico de desempenho perdia horas inteiras:** quando o relógio da máquina voltava (depois de hibernar) ou uma medida vinha quebrada, o servidor jogava fora o lote todo do check-in. Agora só a amostra ruim sai; as outras são gravadas em ordem |
| `19060aa` | B5af | **Página da máquina sem rede, discos e usuários por um detalhe:** um único item com defeito no estado (por exemplo, um tipo de sessão que um agente mais novo manda e este servidor não conhece) jogava fora o estado inteiro. Agora só aquele item sai, com o motivo no log |
| `9e475e3` | B5ag | **Teste-guarda (sem bug achado):** textos do agente com o caractere nulo, que o PostgreSQL recusa, não podem derrubar o inventário nem a busca. Já estava certo; o teste garante que continue |
| `0441f8f` | B5ah | **Mensagens de erro com caractere quebrado:** as mensagens longas dos comandos que o agente roda (e o resumo da atualização no Linux) eram cortadas no meio de um acento e apareciam com "�". Agora o corte respeita o caractere |
| `71aa509` | B5ai | **Privacidade nas sugestões de programa (Mac e Linux):** lá a conta não tem domínio, então duas pessoas chamadas "ana" em computadores diferentes viam as sugestões uma da outra e dividiam o limite. Agora a conta sem domínio vale só no próprio computador; a conta de domínio continua valendo em todos. Era bug meu, da funcionalidade nova de ontem |
| `070043d` | B5aj | **Sugestão recusada por texto colado de planilha:** o tab do Excel fazia a Central recusar o texto com "caractere de controle". Agora vira espaço |
| `7d9033c` | B5ak | **Corrigi um erro meu de mais cedo (B5ae):** um lote de desempenho com mais de 24 horas de amostras, todas boas, fazia o check-in falhar. Pego relendo o próprio código, antes de chegar em produção; o teste novo garante |
| `ca74469` | B5al | **Aviso da bandeja cortado no meio:** a resposta da TI a uma sugestão podia passar do tamanho que o balão do Windows mostra, e o fim sumia no meio de uma palavra. Agora o aviso termina em "…" no ponto certo; a resposta inteira continua na Central. (Testado o texto; o balão real no Windows não foi visto neste ambiente.) |
| `dd00e9f` | B5am | **Testes automáticos de entradas aleatórias (sem bug achado)** para as duas limpezas novas do check-in (estado da máquina e desempenho): garantem que um item ruim nunca derrube o resto e que a conta das amostras feche |
| `d035634` | B5an | **Teste-guarda para textos enormes no painel (sem bug achado):** todo formulário do painel recebe textos longos e acentuados em todos os campos, contra o banco de verdade, e nenhum pode dar erro de servidor |
| `21fc462` | B5ao | **Mais duas conferências sem bug achado:** teste de entradas aleatórias para a importação do CSV do patrimônio, e o detector de condição de corrida rodado na suíte inteira (99 pacotes, com o banco de verdade): nenhuma corrida |
| `d1d625d` | B5ap | **Janela de manutenção conferida com entradas aleatórias (sem bug achado):** inclusive nos dias de troca de horário de verão de vários fusos e nas janelas que passam da meia-noite |
| `59940fe` | B5aq | **Vision One mostrando vulnerabilidade do computador errado:** o vínculo pelo IP aceitava endereços que muitos computadores têm iguais (o 172.17.0.1 de quem tem Docker, o 169.254.x.x das placas desconectadas). Um servidor fora do patchd podia ser ligado a um computador do parque. Agora esses endereços não contam; no pior caso a máquina fica "sem vínculo", em vez de herdar dados de outra |
| `3eb956b` | B5ar | **Nome trocado no Autoatendimento (Mac e Linux):** duas pessoas com a mesma conta local em computadores diferentes apareciam com o mesmo nome completo nos pedidos e sugestões. Agora cada linha mostra o nome visto no próprio computador |
| `bdaffa3` | B5as | **Importação do patrimônio:** um nome de prédio ou sala muito longo podia ficar com um espaço no fim depois do corte, e aí não batia com o mesmo nome em outra linha. Achado pelo teste de entradas aleatórias rodando por mais tempo |
| `ea674d4` | B5at | **Notebook fora da rede com o endereço do relé:** pelo relé, o servidor vê o endereço do próprio relé, igual para todo notebook fora; ele era gravado como o endereço do notebook e podia ligar a máquina do relé ao notebook no Vision One. Agora, pelo relé, o endereço fica vazio até a máquina voltar para a rede |
| `a4b1398` | B5au | **Vision One, de novo o computador errado, agora pelo nome:** se o patchd tinha um só "MacBook-Pro" e o Vision One vários com esse nome, todos iam para a página dele. Agora o nome só vincula quando é único nos dois lados |
| `34e963c` | B5av | **Alertas de desempenho conferidos com entradas aleatórias (sem bug achado):** um alerta só abre depois dos minutos seguidos acima do limite, só fecha depois dos minutos seguidos abaixo, e nunca abre duas vezes |
| `a56dfcb` | B5aw | **Shield em laboratório clonado:** computadores feitos de uma imagem sem sysprep têm as contas locais com o mesmo identificador do Windows, e o Shield juntava os alunos de máquinas diferentes num jogador só, trocando a conta dele a cada abertura da Central. Agora a conta local vale por computador. Os jogadores já misturados antes da correção ficam como estão (a decisão de zerar é sua) |
| `030b993` | B5ax | **Aviso falso de "mesma máquina":** placas sem número de série gravado vêm com textos como "To be filled by OEM"; algumas variantes passavam como serial de verdade e ligavam computadores diferentes no aviso de identidade |
| `a9800bc` | B5ay | **Computador no prédio errado pelo nome automático:** um Windows recém-instalado, com nome como "DESKTOP-4F7G2H1", era ligado ao bem de tombo 4 do patrimônio e ia para o prédio dele (campanhas por prédio, ranking do Shield). Agora esses nomes automáticos não ligam a nenhum bem |
| `a1f15df` | B5az | **O mesmo no Mac:** "Anas-MacBook-Pro-2" (o "-2" que o Mac põe sozinho quando o nome se repete) ligava ao bem de tombo 2. Agora esse sufixo não conta |
| `86b5f29` | B5ba | **Shield contando manutenção como uso:** quem entrava numa máquina por SSH para manutenção ganhava a "presença" nela, e um problema daquela máquina podia quebrar a sequência dessa pessoa. A documentação já dizia que só conta console e área de trabalho remota; o código agora segue |
| `f19f333` | B5bc | **Contagem errada no terminal:** com mais de 50 sugestões abertas, o comando de listar dizia "50 esperando a resposta". Agora diz que há mais de 50 e que mostra as mais novas |
| `3d6efbf` | B5bd | **O mesmo na fila de pedidos do terminal:** com mais de 50 pedidos aguardando, dizia "50 aguardando a TI". Corrigido do mesmo jeito |
| `a4ca747` | B5be | **O mesmo no painel:** com mais de 100 sugestões abertas, o cartão contava 100 e as mais antigas sumiam da lista sem aviso. Agora conta todas (até 500, como o menu) e avisa quantas ficaram fora |
| `d8a6b5c` | B5bf | **E nos pedidos aguardando a TI:** com mais de 100, o cartão contava 100 e os mais antigos, justamente os perto de expirar, sumiam da lista sem aviso. Agora conta todos e avisa |
| `4e5c44b` | B5bg | **Filtro de alertas escondendo resultados:** a página de alertas pegava os 500 mais recentes e só depois filtrava pela medida; com muitos alertas de CPU, filtrar por disco não mostrava os de disco mais antigos. Agora o filtro vai para o banco |
| `4acb557` | B5bh | **Relatório do Autoatendimento incompleto sem aviso:** com mais de 500 pedidos no período, os números contavam só os 500 mais recentes. Agora a página avisa e sugere um período menor |
| `1c0cd51` | B5bi | **O mesmo nos alertas (90 dias):** a lista mostrava os 500 mais recentes sem dizer que havia mais. Agora avisa |
| `3b2ec86` | D1 | **Dashboards ao vivo, peça 1:** o mostrador tipo gauge, desenhado no servidor (o painel não roda JavaScript), com as cores das faixas e o número em texto para leitor de tela |
| `aa05bcd` | D2 | **Dashboards ao vivo, peça 2:** as consultas do parque (quantas máquinas falaram nos últimos minutos, CPU e memória médias, amostras por minuto, jobs por hora), rápidas e sem mudar o banco |
| `05fa36b` | D3 | **Página Ao vivo (Monitoramento › Ao vivo):** cinco mostradores (online agora, em dia, CPU e memória médias, disco crítico), números (jobs em execução, alertas, Tela remota, pedidos), gráfico das máquinas mandando dados e da CPU e memória por minuto, e barras dos jobs por hora. Atualiza sozinha a cada 15, 30 ou 60 segundos, ou fica pausada, sem JavaScript |
| `a9fd939` | D4 | **Modo TV e conferência no navegador:** `/painel/ao-vivo?tv=1` mostra a página sem o menu, para uma tela da equipe. As fotos no Chromium acharam dois defeitos de desenho (o eixo das contagens e o gráfico de barras esticado), corrigidos; a página passou nos testes de layout e acessibilidade (temas claro e escuro, celular e desktop) |
| `a3e94cb` | D5 | **Ao vivo sem pesar no banco:** com várias TVs e abas recarregando, a leitura vale por 10 segundos para todas. Medido com 2.000 máquinas: 0,15 s por leitura |
| `77b825f` | D6 | **Ao vivo: onde agir agora:** as 10 máquinas com mais CPU e as 10 com menos disco livre neste momento, com o nome e o link para o desempenho de cada uma; e os gráficos legíveis no celular |
| `65951cf` | D7 | **Ao vivo: o servidor:** para o admin, mostradores da CPU e da memória do patchd, das conexões do banco e do disco, do último minuto medido |
| `20742a2` | D8 | **Ao vivo por prédio:** grade com "online agora" e "em dia" de cada prédio do patrimônio, os piores primeiro (até 24), link para o inventário do prédio |
| `cf444ea` | D9 | **Ao vivo › Personalizar:** cada conta escolhe os blocos da página, neste navegador; a escolha volta para o endereço limpo (a recarga não regrava) |
| `e9af15c` | B9a | **Testes que faltavam:** a conferência do servidor no "ok" dos jobs de atualização (apt e dnf), reinício, troca de endereço e desinstalação não tinha teste; agora tem (nenhum defeito achado) |
| `41fa9dc` | B9b | **Segurança: Go 1.27.5:** seis falhas novas da biblioteca padrão do Go publicadas hoje (consumo de CPU e memória provocado por cliente, conexão HTTP/2 de proxy reaproveitada) fizeram o CI da PR falhar; Go 1.27.5 e `golang.org/x/net` v0.64.0 no go.mod e nos Dockerfiles. Quando publicar, gere a release nova de servidor e agente |
| `98278cd` | B9d | **Gráfico de desempenho sumindo por um volume com conta estranha:** um volume que informava mais espaço livre que o total (um sistema de arquivos com conta estranha; os de rede o agente já não lê) fazia o servidor jogar fora a amostra inteira, com CPU e memória; a máquina ficava sem gráfico. Agora o agente limita o valor e o servidor tira só aquele volume |
| `afaca5d` | B9e | **Catálogo do Fedora preso:** a lista de versões do Bodhi seguia quantas páginas o servidor dissesse; um servidor quebrado prendia a atualização do catálogo. Agora tem teto de 20 páginas |
| `b0aaadf` | B9f | **CPU 0% falso:** quando o contador de CPU do sistema volta (acontece com o iowait do Linux), a amostra saía com 0%; agora o agente mede de novo em 1 segundo |
| `6344f6f` | D10 | **Ao vivo: alertas abertos agora:** os 10 alertas de desempenho abertos mais novos, com a máquina, a medida, o valor e há quanto tempo. De quebra, corrigi o Personalizar (D9): bloco novo nascia escondido para quem já tinha personalizado |
| `97d6c3e` | D11 | **Ao vivo: acabaram de terminar:** os 10 jobs encerrados mais recentes da última meia hora (máquina, tipo, estado, quando), para acompanhar uma campanha rodando |
| `b232a23` | D12 | **Máquina ao vivo:** a aba Desempenho de cada máquina ganhou mostradores do agora (CPU, memória e o volume mais cheio) e o "atualizar sozinha", a cada minuto |
| `eaebd25` | B9g | **Erro meu nos dashboards, corrigido:** o Ao vivo contava como "online" quem falou nos últimos 5 minutos e usava medidas de 10 minutos, mas o agente só manda as medidas no check-in (de hora em hora, por padrão). Com isso, o "online agora" mostraria uns 8% das máquinas ligadas. Agora o "agora" é o intervalo de check-in configurado (com folga), e os gráficos avisam que os minutos recentes vão sendo preenchidos |
| `5aa46c0` | B9h | **Ao vivo mais leve:** com a janela nova, a leitura da página tinha subido para 0,4 s com 2.000 máquinas; agora busca a medida mais recente de cada máquina pelo índice: 0,13 s |
| `b6d50a2` | B9i | **Tabelas do Ao vivo com nome longo:** o nome da máquina empurrava as outras colunas para fora da vista; agora quebra dentro da célula |
| `78a388f` | B9j | **Jobs que sumiam do Ao vivo:** um job marcado para a janela da semana seguinte termina até 14 dias depois de criado, e a contagem só olhava os criados há até 7 dias; agora olha 15 |
| `0a68cea` | P1 | **Log do servidor mais leve:** cada pedido do canal em tempo real (todo agente, a cada 45 s) virava uma linha de log: com 2.000 máquinas, perto de 4 milhões de linhas por dia. Agora só os que falham vão ao log normal |
| `a5de276` | P2 | **Menos consultas ao banco:** a credencial do canal em tempo real fica 5 minutos em memória (era 1): de ~22 para ~6 consultas por segundo com 2.000 máquinas |
| `06ccd77` | P3 | **Agente mais leve:** a vigia de cada minuto listava os serviços da máquina sem usar (um processo a cada minuto no Linux e no macOS, uma varredura no Windows); agora só lê usuários, rede e discos. São 1.440 processos a menos por dia em cada máquina |
| `32f6b35` | P4 | **Agente no Linux:** a lista de software (dpkg ou rpm) só é refeita quando o banco de pacotes muda (antes: a cada 15 minutos). Medido aqui: ganho pequeno no Ubuntu (13 ms por lista); maior no Fedora e no RHEL, onde o rpm é mais caro (não medido nesta sessão) |
| `20ea130` | P6 | **Agente no Windows:** a leitura dos discos de cada minuto abria cada volume e perguntava ao dispositivo o modelo e o barramento, que não mudam; agora a resposta fica guardada enquanto o volume for o mesmo (pelo número de série). Não medido em Windows nesta sessão |
| `a162a77` | P7, P8 | **Conferências:** as páginas do painel com 2.000 máquinas têm de 10 a 51 KB (as listas são paginadas: nada a enxugar); a suíte inteira com o detector de corrida, depois dos caches novos, sem nenhuma corrida |

### Decisões que ficaram para você (desta noite)

- **Aviso por e-mail das sugestões de programa:** pronto, mas **desligado**. Para ligar:
  Configuração › Parâmetros › Notificações › Avisos, "sugestões de programa novas".
- **Retenção das sugestões e dos pedidos à TI:** as duas tabelas (`selfservice_suggestions` e
  `selfservice_requests`) guardam tudo para sempre; a retenção do banco não as toca. O volume é
  pequeno (escala humana), e apagar dado que hoje fica guardado é decisão sua; não automatizei.
  Se quiser, é uma linha a mais na retenção de jobs.
- **Rótulo da limpeza no Linux:** o item "limpeza de componentes (DISM)" compacta o journal do
  systemd quando roda no Linux. Mudar o rótulo mexe no texto que o painel mostra para os dois
  sistemas; deixei como está.
- **Migração 0098** (sugestões): rodou no PostgreSQL de teste, não numa cópia do banco de produção.
- **Shield com contas locais do Mac e do Linux:** lá a conta vem sem domínio (`ana`), e o Shield
  usa a conta como chave da pessoa no parque inteiro: duas pessoas chamadas `ana` em Macs
  diferentes viram um jogador só (XP, medalhas e posição juntos). Não mudei porque o outro lado
  também erra: num Mac ligado ao AD, `ana` é a mesma pessoa em todos os Macs, e separar por
  máquina dividiria uma pessoa em várias; e trocar a chave agora deixaria o XP atual num jogador
  antigo. Nas sugestões de programa escolhi separar por máquina (B5ai), porque lá o que vazava
  era o texto que a pessoa escreveu. Se o parque tem Macs e Linux fora do AD, vale decidir.
- **Jogadores do Shield já misturados (B5aw):** a correção impede que contas locais de
  computadores clonados se juntem daqui em diante, mas o jogador que já tinha juntado alunos
  de máquinas diferentes antes dela fica como está. Se o parque tem laboratórios clonados sem
  sysprep, vale conferir em Shield › Pessoas e zerar quem estiver misturado.
- **Vision One com menos vínculos (B5aq, B5au, B5at):** depois de mesclar, dispositivos que
  antes eram ligados por um IP comum (Docker, placas desconectadas), por um nome repetido no
  Vision One ou pelo endereço do relé passam a aparecer **sem vínculo**. É de propósito: antes,
  os dados deles apareciam na página de outro computador. Se algum computador verdadeiro ficar
  sem vínculo, o caminho é o nome único (o do computador) nos dois lados.
- **Formatação do `internal/descoberta/descoberta.go`:** uma linha do campo `OnProbe` está com
  espaço em vez de tab (vem do seu commit `46e31a4`), e o `gofmt -l` aponta o arquivo. Não mexi
  porque o arquivo pode ter trabalho seu em andamento; `gofmt -w internal/descoberta/descoberta.go`
  resolve (só espaço, nenhuma mudança de código).
- **Ligar pela rede marcado para uma hora (achado em 12/12, não mudei):** um pedido marcado
  (o painel, "ligar às HH:MM") manda jobs com prazo de 30 minutos a partir da hora, mas o
  painel trata o pedido como "em andamento" por 2 horas a partir dela. Se nenhum repetidor
  mandou o pacote, a máquina fica 90 minutos sem aceitar um pedido novo ("já havia um pedido
  de ligar em andamento"). A correção limpa precisa guardar o prazo do pedido (uma coluna nova
  em `wake_requests`), e não quis criar migração por isso sem você. Enquanto isso: esperar o
  fim das 2 horas.
- **Campanha Apple presa por um piloto (achado em 12/12, não mudei):** a campanha só passa dos
  pilotos quando todos os pilotos (fora os com exceção) aparecem atualizados. Um piloto que
  nunca vai atualizar (aposentado, fora da organização ou incompatível com a versão) segura a
  campanha para sempre, e com todos os pilotos em exceção ela também não anda. Avançar sem a
  confirmação do piloto tiraria a trava de segurança da implantação em etapas; por isso deixei
  como está. O caminho hoje é escolher pilotos que possam atualizar. Se preferir, a regra pode
  passar a ignorar os pilotos em estado final que não seja "atualizado", ou avisar na página.
- **Contadores com teto de 500:** o número de pedidos aguardando a TI (no menu, no
  Autoatendimento e no Ao vivo) e o de sugestões abertas param em 500. Acima disso, mostram
  500. Ficou assim de propósito, igual ao menu (B5bf).

## Para ler primeiro: a caça a bugs de 11/12

Depois dos vizinhos, segui caçando bugs (a tabela de commits da terceira rodada tem os
detalhes; o `PLANO.md`, linhas H1 a H27, tem também o que foi conferido sem achado).

**Os mais importantes (afetam máquinas de verdade):**

1. **Estado da máquina jogado fora a cada check-in** em vários casos: erro do RustDesk com
   acentos (`3f6275d`), textos longos ou de várias linhas (`6ce18df`), túnel `sit0` do Linux
   (`c06e76a`), um vizinho fora do formato (`f80079d`). O painel ficava sem rede, discos e
   usuários dessas máquinas. Corrigido no agente **e** no servidor, para valer já com os
   agentes que estão na frota.
2. **Privacidade nos vizinhos** (`d5c72c2`, `1f30f58`): um notebook em casa, pelo relé,
   mandaria os aparelhos da casa da pessoa. Agora nada é coletado nem varrido fora da rede.
3. **O agente do Windows perdia a capacidade "desligar"** (`027fe04`): o servidor guardava
   só 16 capacidades.
4. **Windows Update pelo cache desistia** com mais de 64 arquivos (`25a4e97`).
5. **Senha em log** (`5514a33`): o `?sslpassword=` da URL do banco aparecia no log.
6. **Download sem SHA-256 por http** (fase 7 abaixo): o instalador de fabricante que não
   publica o hash podia ser baixado por http quando o site redirecionava; agora só por https.

**Menores:** três campos sem nome para o leitor de tela (`58a2559`, `8472c79`), página da máquina rolando de lado com nome longo sem espaço (CSS), identidade recusada por um grupo de nome longo (`da58496`), relato de atalhos
perdido por um caractere invisível (`175d60c`), slogan do Shield (`54a2427`), nome da Central
que não vale como nome de arquivo (`43d082b`), mensagem apontando um parâmetro que não existe
(`b8f3864`).

**Antes de mesclar, vale conferir numa máquina real** (aqui não há Windows nem rede de
verdade): o Windows Update pelo cache com várias atualizações juntas; uma máquina Linux com
IPv6 (o `sit0`) aparecendo com a rede no painel; e os vizinhos numa sala conhecida.

**Observação, sem mudança:** em nove ações do painel (atualizar, reiniciar, varrer a rede,
acesso remoto…), a conferência "já há um pedido em aberto?" e a criação do pedido não são
atômicas: dois cliques **ao mesmo tempo** podem criar dois jobs iguais. É anterior a esta
sessão e o efeito é pequeno (um job repetido); mexer nas nove seria uma mudança ampla, então
deixei anotado (H27) para você decidir.

**Erros meus:** dois commits saíram com falha que a minha verificação deixou passar
(`3f6275d`, um teste; `175d60c`, formatação e staticcheck). Os dois foram corrigidos logo
depois, e o script de verificação agora falha por qualquer um desses.

---

# Terceira rodada: os vizinhos na rede

## Em uma frase

Com o parâmetro **Vizinhos na rede** ligado, cada agente conta as máquinas que vê em volta,
na mesma rede. **Administração › Descoberta** passa a mostrar as que ainda não têm o agente,
por rede, com quem viu, o palpite de sistema e os comandos de instalação. Isso vale também nas
redes que o servidor não alcança, que a descoberta antiga, feita só pelo servidor, não via.

## Como funciona

- **Passivo (padrão, com o parâmetro ligado):** cada agente lê a **tabela ARP** da máquina
  (quem já conversou com ela na rede) e sonda só esses, nas portas 445, 3389, 5986 e 22, com o
  nome pelo DNS reverso. A lista é atualizada a cada 6 h, em segundo plano, e vai no check-in.
  Não gera tráfego de varredura.
- **Varredura (por pedido):** o botão **Varrer a rede** (na Descoberta, por rede, e na página
  de cada máquina) manda à máquina o job assinado `vizinhos`. Ela sonda a rede dela, até 1.024
  endereços, e relê a tabela ARP no fim. A tentativa de conexão faz a máquina perguntar o MAC
  de cada endereço, e **toda estação ligada responde, mesmo com o firewall fechado**: elas
  também aparecem, com o MAC. Fica na auditoria (`vizinhos.varrer`).
- **Sem agente:** o cruzamento com o inventário é pelo IP, pelo nome e, agora, também pelo
  **MAC** das placas.
- **Para instalar:**
  - os comandos de cada vizinho (PowerShell remoto, PsExec, GPO, SSH), os mesmos da descoberta;
  - **Incluir a faixa na descoberta**: põe a `/24` daquela rede nas faixas do servidor. Se o
    servidor alcança a rede e a credencial está cadastrada, a instalação automática Windows
    (Aula 23.7) instala sozinha na próxima varredura.

## Commits

| Commit | O que muda |
|---|---|
| `027fe04` | **Bug corrigido, achado no caminho:** o servidor guardava só 16 capacidades por agente, e o do Windows, que passou a anunciar 17 com a Tela remota, perdia a última, o "desligar" (o servidor deixaria de mandar o job desligar a essas máquinas). O limite subiu para 48, com um teste que lê todas as capacidades do protocolo |
| `edcef97` | O plano (fase 5) |
| `fcafd5d` | Protocolo e desenho (`docs/vizinhos.md`) |
| `f866507` | Lado do agente (`internal/vizinhos`): a tabela ARP do Linux, Windows e macOS, a sondagem, a varredura |
| `e2885b0` | Servidor e painel: o cartão na Descoberta, o cartão na máquina, o parâmetro, a auditoria |
| `1eef132` | Teste de ponta a ponta e conferência no Chromium |
| `0f8b00e` | **Caça a bugs depois:** testes do download dos instaladores de terceiros: o arquivo que não bate com o SHA-256 do manifesto não fica guardado (nem o registro, nem o arquivo), e a mensagem separa a build nova do fabricante (comum) do conteúdo trocado num endereço com a versão (suspeito). Sem achados. O CI de todos os commits da rodada passou |
| `072658d` | **Três defeitos achados na revisão dos vizinhos, corrigidos com teste:** desligar e religar o parâmetro só atualizava a lista no tique seguinte (até 6 h); a varredura sondava de novo, logo em seguida, quem ela acabou de sondar sem porta aberta (até meio minuto a mais por varredura); e "já com agente" contava duas vezes o mesmo IP visto por duas máquinas |
| `f80079d` | **Robustez:** um único vizinho fora do formato fazia o servidor descartar o estado inteiro da máquina naquele check-in (rede, discos, usuários, acesso remoto). Agora sai só o vizinho, com registro no log |
| `3f6275d` | **Bug real (anterior a esta rodada):** o agente cortava o erro do RustDesk em 200 letras, e o servidor aceita no máximo 256 **bytes**. Com acentos, o erro passava do limite, e o servidor descartava o **estado inteiro** da máquina (rede, discos, usuários, Tela remota) a cada check-in, enquanto o erro durasse. Corrigido dos dois lados: o agente corta em bytes (sem partir um caractere), e o servidor descarta só a parte inválida (o RustDesk, os serviços) e mantém o resto, com registro no log |
| `2268fa3` | **Erro meu, corrigido em seguida:** o commit anterior foi enviado com um teste falhando (a verificação falhou, e o encadeamento dos comandos não parou o commit). O teste mostrou um efeito colateral: o RustDesk inválido apagava o último estado bom dele, e o cartão perdia o ID. Agora a parte com defeito fica com a última versão boa guardada, e o resto do estado novo é gravado. A verificação passou a exigir "EXIT 0" antes do commit |
| `6ce18df` | **Mais um do mesmo tipo:** a coleta do agente mandava os textos do estado sem cortar. Uma mensagem de erro com a saída de um comando, em várias linhas, ou um nome longo com acentos fazia o servidor descartar o estado inteiro da máquina. Agora os textos são normalizados (uma linha, até 256 bytes, sem partir um caractere) no agente, antes de mandar, e também **no servidor**, antes de conferir: assim vale já para os agentes que estão na frota, antes de atualizar |
| `367abf7` | **Conferido, sem bug:** o mesmo problema no inventário. Um programa com nome enorme (10 KB), de várias linhas ou com caracteres de controle não derruba o inventário: o servidor guarda o relatório e os outros programas continuam lá. Teste novo e FuzzSaveInventory 90 s com PG, sem achados |
| `175d60c` | **Mais um do mesmo tipo, nos atalhos padronizados:** o detalhe do erro de um atalho tirava só as quebras de linha. Uma tabulação, um byte inválido ou um caractere invisível no texto do erro fazia o relato falhar na conferência, e o agente desistia de mandar o relato inteiro (o painel ficava sem o resultado de todos os atalhos). Agora o detalhe é limpo antes. Teste que falha sem a correção |
| `da58496` | **Mais um do mesmo tipo, na identidade do usuário:** um grupo do Windows com nome de mais de 256 bytes (um nome longo com acentos) fazia o servidor recusar a identidade inteira, e o app do usuário e o Shield paravam para aquela pessoa. Agora o agente deixa só esse grupo de fora. Como os grupos só **liberam** ofertas, tirar um é o lado seguro. Teste novo |
| `73ae54b` | Teste instável no CI do macOS (`TestDiscoveryAutomaticInstall`, "auditoria: 0", no run do 4713b08): lia a auditoria entre a gravação do estado e a da auditoria. O teste agora espera as duas; o código do servidor não mudou |
| `b8f3864` | A mensagem "vizinhos desligados" mandava o admin para Configuração › Parâmetros › **Descoberta**, que não existe; o parâmetro está em **Agentes › Vizinhos na rede**. Corrigido, com teste. Conferi as outras mensagens que apontam um parâmetro: só um comentário estava errado também |
| `25a4e97` | **Cache do Windows Update:** o servidor aceita até 64 arquivos por pedido, e o agente **desistia do job inteiro** quando as atualizações juntas passavam disso (uma máquina atrasada, com várias atualizações). Agora o agente pede em partes de até 64, com o mesmo prazo, até 1.024 arquivos por job. Protocolo e servidor sem mudança. O teste novo falha sem a correção. A instalação real no Windows não foi testada aqui |
| `c06e76a` | **Estado das máquinas Linux descartado:** os túneis do Linux (sit0, que existe quando o módulo de IPv6 está carregado; gre0; ip6tnl0) têm um "MAC" de 4 ou 16 bytes, que a conferência do servidor recusa. O sit0 parado entrava na lista, e o servidor jogava fora o estado inteiro da máquina em todo check-in. Agora o agente só manda MAC de placa, e o servidor limpa o MAC fora do formato dos agentes que já estão na frota. No mesmo passo, um disco com espaço livre maior que o total (FUSE) não derruba mais o estado. Testes que falham sem a correção. **Erro meu, corrigido no mesmo commit:** o `175d60c` saiu com uma linha em branco faltando (gofmt) e com caracteres invisíveis literais num teste (staticcheck ST1018). Meu script de verificação mostrava esses avisos, mas não falhava por eles (nem pelo `go vet`). Agora falha por qualquer um, e os dois foram corrigidos |
| `54a2427` | **Shield, slogan:** o painel aceita um slogan de 120 caracteres, mas a Central de software recusa a "Minha Proteção" **inteira** se o slogan passar de 400 bytes (com muitos emojis, que contam 4). Caso raro, mas os limites não batiam. Agora a gravação recusa esse slogan com uma mensagem clara, e uma política já gravada assim volta ao slogan padrão na leitura (o resto fica). Conferi as quantidades da resposta (rankings, missões, conquistas, avisos): batem. Testes que falham sem a correção |
| `43d082b` | **Nome da Central:** o nome do painel (`PATCHD_APP_NAME`) também vira o atalho da Central na área de trabalho do Windows. O painel aceitava nomes como "Central: TI", que não valem como nome de arquivo; o agente então deixava o atalho com o nome padrão, sem avisar ninguém. Agora o painel recusa esses nomes com uma mensagem clara. Um nome já gravado assim continua valendo no título e na página da Central, como antes. Teste que falha sem a correção |
| `d5c72c2` | **Vizinhos e privacidade:** um notebook levado para casa (falando com o servidor pelo relé) mandava a tabela ARP da casa, e o painel listaria a TV, os celulares e o roteador da casa de alguém como "computadores sem agente". Isso é dado pessoal fora da instituição. Agora o agente não coleta nem varre fora da rede, e o servidor descarta os vizinhos que chegam pelo relé, também dos agentes anteriores. Decisão registrada no docs/vizinhos.md (D7). Testes que falham sem a correção |
| `1f30f58` | **Complemento:** o pedido de varredura para uma máquina pelo relé ainda saía; o agente que já está na frota (sem a recusa do commit anterior) varreria a rede de casa. Agora o servidor recusa com mensagem, e o cartão da máquina mostra o motivo no lugar do botão. Teste que falha sem a correção |
| `5514a33` | **Senha do banco no log:** a URL do banco no log "servidor iniciado" escondia a senha do usuário e o `?password=`, mas não o `?sslpassword=` (a senha da chave do certificado do cliente) nem o parâmetro escrito com outra caixa. Quem usasse esse parâmetro teria a senha no log. Agora todo parâmetro com "password" no nome sai mascarado. Junto, testes que faltavam no servidor e no agente (chaves de jobs do build, gravação de arquivo de root, uso errado do repo-cache). Teste que falha sem a correção |
| `a981f9c` | **Painel com nomes longos:** uma máquina com nome (ou conta de usuário, ou ponto de montagem) longo e sem espaço fazia a página da máquina inteira rolar de lado, no celular e no monitor. Corrigido no CSS. Conferência nova no Chromium (`scripts/e2e/layout-navegador.js`, ligada por `PATCHD_LAYOUT_NAVEGADOR`) em cinco páginas, 390 e 1280 px. Também um teste que abre toda página do painel com máquinas vazias, sem registro, sem nome e inexistentes: nenhuma dá erro 500 |
| `58a2559` | **Acessibilidade:** o campo "motivo" de Aposentar, na página da máquina, não tinha nome para o leitor de tela. Corrigido. Conferências novas: uma no Chromium (rótulos, textos de botões e links, contraste, foco visível pelo Tab; só checagens próprias, sem biblioteca de fora) e outra sem navegador, que roda sempre no CI e exige rótulo em todo campo de toda página do painel. Contraste e foco: sem achados. O `golang.org/x/net`, que já estava no módulo, virou dependência direta (mesma versão) |
| `8472c79` | **Mais dois campos sem rótulo:** a "Observação" da aprovação de correções (do sistema e de terceiros), que só aparece quando há pendência, não tinha nome para o leitor de tela. Achados por um teste novo que lê os modelos (421 campos), e não as páginas, para valer também nos formulários que só aparecem com dados. Conferi também que os 149 formulários POST apontam para rotas que existem: sem achados |

## Decisões que tomei sem perguntar

- **Desligado por padrão.** Liga em Configuração › Parâmetros › Agentes › Vizinhos na rede.
- **O passivo não varre.** Só sonda quem já está na tabela ARP, para não gerar barulho na rede
  nem alarme no IDS.
- **A varredura é por pedido**, uma máquina por vez, só na rede dela, e fica na auditoria. O
  servidor não manda faixa para o agente varrer, então o agente não vira scanner de rede alheia.
- **O agente não instala em outra máquina.** Isso exigiria a senha de administrador em cada
  estação. A instalação segue pelos caminhos que já existem.
- **Sem tabela nova no banco:** os vizinhos vão no estado que a máquina já manda.
- **O agente não usa o pacote da descoberta do servidor**, que traria a biblioteca de WinRM
  para dentro dele.

## O que foi testado e o que não foi

Testado, em cada commit: formatação, `go vet` nos três sistemas, `staticcheck`, `gosec` (que
achou o caminho do `arp.exe` vindo de variável de ambiente; agora vem do próprio Windows) e a
suíte inteira com o PostgreSQL. Também:

- a leitura da tabela ARP com saídas de exemplo do Linux, do Windows (em português e inglês) e
  do macOS;
- o vigia com uma rede falsa;
- o servidor e o painel;
- o teste de ponta a ponta;
- o Chromium (o cartão, os comandos, nenhum erro no console).

**Não testado:** numa rede de verdade (não há outra máquina aqui). Antes de ligar para todos:

1. ligue o parâmetro;
2. espere uma hora;
3. confira na Descoberta se os vizinhos de uma sala conhecida aparecem;
4. teste o **Varrer a rede** numa máquina, avisando antes a equipe de rede.

## Como usar

1. Depois de mesclar e atualizar servidor e agentes, ligue **Vizinhos na rede** em
   Parâmetros › Agentes.
2. Em uma hora (o check-in seguinte de cada máquina), a Descoberta mostra os vizinhos sem agente.
3. Para uma rede inteira, **Varrer a rede** na página de uma máquina daquela rede.
4. Instale pelos comandos de cada vizinho, ou **Incluir a faixa na descoberta**, para a
   instalação automática pelo servidor.

---

# Segunda rodada: a Tela remota do patchd

## Em uma frase

O patchd ganhou o próprio acesso à tela: o admin vê, ou vê e controla, a tela de uma máquina
Windows **pelo painel**, sem instalar nada e sem servidor novo. É sempre com o aceite de quem
está na máquina, e o painel continua **sem JavaScript**. Não é um clone do RustDesk em código
(ver a primeira decisão abaixo), mas faz o essencial para o suporte do dia a dia.

## A decisão mais importante: nada do código do RustDesk

Analisei o código do RustDesk (clone local, só leitura): os servidores hbbs e hbbr, a captura
(`libs/scrap`), os codecs, a injeção de entrada (`enigo`), o serviço do Windows que abre um
processo do SYSTEM na sessão do usuário e o protocolo protobuf. **A licença é AGPL-3.0.**
Copiar ou traduzir o código dele obrigaria o patchd, que é fechado, a abrir o código sob a
mesma licença. Por isso a Tela remota foi **escrita do zero**, em Go, aproveitando só ideias de
arquitetura de conhecimento geral. A análise completa está em `docs/tela-remota.md`, seção 1.

O RustDesk integrado (o da primeira rodada e de antes) continua: ele é o caminho para vídeo
fluido, arquivos, som e máquina sem ninguém na frente.

## Como funciona

1. **Pedido.** O admin pede no cartão **Tela remota** da máquina, com motivo, modo, duração e
   largura. A auditoria grava antes. Sai um **job assinado** `tela`.
2. **Aceite.** O agente mostra a pergunta na tela de quem está logado: quem pede, por quê e se
   é para ver ou controlar. "Não", ou nenhuma resposta em 1 minuto, recusa. Sem ninguém logado,
   a sessão não abre.
3. **Sessão.** Com o sim, o agente abre um auxiliar na sessão da pessoa. Ele captura a tela e
   manda quadros JPEG **só quando a tela muda**, pelo mesmo HTTPS de sempre (funciona pelo relé
   também). A pessoa vê um **aviso fixo no alto da tela**, com o botão **Encerrar**.
4. **No navegador.** O vídeo é um MJPEG dentro de um botão de imagem. Clicar na imagem envia
   as coordenadas do clique, e o servidor responde 204: a página não sai do lugar. Há também
   botões de tecla (Enter, Ctrl+C, Alt+Tab, Win+R...), rolagem e um campo para digitar.
5. **Registro.** O fim vai para a auditoria com a duração e o número de cliques, teclas e
   caracteres. **O texto digitado não fica registrado**, porque pode ser uma senha.

## Commits

| Commit | O que muda |
|---|---|
| `3b826b1` | Análise do RustDesk e desenho (`docs/tela-remota.md`) |
| `289a4bd` | Sessões no servidor (`internal/tela`): prazos, limites (1 por máquina, 3 por admin) e o job `tela` |
| `199e242` | Rotas e página, sem JavaScript; parâmetro `PATCHD_TELA` (**desligado**); auditoria; aviso de ações sensíveis. **E um bug antigo corrigido:** o gzip do servidor segurava respostas em partes |
| `ee89738` | Lado do agente: a sessão, o auxiliar por stdin e stdout, JPEG só quando muda; `-no-tela` |
| `9392f13` | Lado do Windows: a pergunta (`WTSSendMessage`), o auxiliar na sessão do usuário (token do SYSTEM, só os canos herdados), a captura GDI com o cursor e o DPI real, o `SendInput` e o aviso com Encerrar |
| `6d4ad57` | Teste de ponta a ponta, também no Chromium. **Ele achou dois problemas, já corrigidos:** o Chromium não mostrava o quadro com a tela parada, e uma regra de CSS reduzia a imagem e tiraria o clique do lugar |
| `ba3dc9f` | **Supervisão**: Inventário › Acesso remoto lista as sessões da Tela remota abertas agora, e qualquer admin encerra uma (fica na auditoria). Também os testes dos erros do pedido |
| `fc6f7eb` | **No máximo 10 pedidos por admin por hora**: cada pedido põe uma pergunta na tela de alguém. Também a revisão de segurança, em `docs/tela-remota.md` |
| `a96eb02` | **Fim visível**: quando a sessão acaba, o vídeo mostra o último quadro escurecido. Sem JavaScript, a imagem antes só congelava. Conferido no Chromium |
| `830a0aa` | Testes de fuzz do auxiliar (que roda como SYSTEM), das entradas e dos parâmetros do job. Sem achados |
| `a80e17f` | Botão do **Gerenciador de Tarefas** (Ctrl+Shift+Esc). Também a suíte inteira com o detector de corrida e o PostgreSQL: passou, sem achados |
| `902bad0` | O README aponta os dois caminhos de acesso remoto (RustDesk e Tela remota) |
| `121db44` | **Quadro grande com menos qualidade**: acima de 300 KB (uma foto, um vídeo na tela), o JPEG sai de novo com qualidade menor. Se nem assim couber no limite do servidor, sai com metade da largura |
| `76f28dd` | **CI**: a falha no Windows de duas execuções era um teste antigo instável (`TestJanelaDoPredioNoDetalhe`): o relógio de parede do Windows anda em saltos de até 15 ms, e o texto saía "3 h 00 min" em vez de "2 h 59 min". O teste aceita os dois. O macOS "cancelado" de outra execução foi a fila do GitHub, não falha |
| `ecdbb8c` | **Desempenho**: cada clique da Tela remota zerava a cópia da lista do Inventário, que serve a todos os admins, e mandava a lista de volta ao banco. Os comandos da Tela não zeram mais. Também: os 21 alvos de fuzz do projeto rodaram 10 s cada, sem achados |
| `bcae75b` e o seguinte | **Testes do que não tinha**: `config.Secret` (lê os segredos do servidor da variável ou do arquivo `_FILE`; os dois juntos, arquivo vazio e arquivo ausente são erro, e nenhuma mensagem mostra o segredo), o envio lento que passa do `ReadTimeout` (conferido que o teste falha sem a proteção) e o logger. O CI dos commits anteriores passou nos três sistemas |
| `0e345f4` | **Testes das proteções** da limpeza de temporários, que roda como SYSTEM ou root e apaga arquivos: a credencial e o estado do agente nunca saem, mesmo velhos; uma pasta "pacotes" que é link não é seguida; a raiz que é link, um fifo e um arquivo em uso são pulados. Da credencial: o servidor atual ou o anterior, e o segredo regravado sem deixar temporário e com permissão só do dono. Sem achados |
| `cffcec9` | **Testes do canal local** entre o app do usuário e o agente (Linux e macOS), por onde o agente sabe quem pede: recusa pasta que outros usuários escrevem e caminho ocupado por arquivo, remove o socket velho, recusa um segundo agente, o cliente confere que do outro lado está o root, e nem o root nem uma conta sem perfil viram "usuário da sessão". Os que exigem root rodaram aqui; no CI (sem root) são pulados. Sem achados |

## Decisões que tomei sem perguntar

- **Desligada por padrão.** Liga em Configuração › Parâmetros › Acesso remoto › Tela remota do
  patchd.
- **Aceite na tela sempre, sem exceção.** Para máquina sem ninguém, continua o RustDesk com a
  senha temporária.
- **Limites**: uma sessão por máquina, três por admin ao mesmo tempo e dez pedidos por admin
  por hora.
- **Só admin**, com motivo obrigatório. Só quem abriu vê a sessão, e o vídeo confere a cada 30
  segundos se a sessão do painel ainda vale.
- **Nada gravado**: os quadros ficam só na memória do servidor, o último de cada sessão.
- **Protocolo**: entrou um tipo de job (`tela`) e uma rota do agente. A assinatura dos jobs não
  mudou, e um agente antigo não anuncia a capacidade, então não recebe o job.
- **Um servidor só**: as sessões vivem na memória do processo. Com dois servidores atrás de um
  balanceador, é preciso afinidade de sessão.

## O que foi testado e o que não foi

Testado, em cada commit: formatação, `go vet` nos três sistemas, `staticcheck`, `gosec` e a
suíte inteira com PostgreSQL (tudo passou). Também:

- o servidor, com o detector de corrida;
- o lado do agente com uma tela falsa;
- o teste de ponta a ponta;
- **o Chromium de verdade**: o vídeo aparece, o clique com o botão direito em (100,50) chega à
  tela em (150,75), e o Enter e o texto chegam. A página não sai do lugar, sem erro no console.

Os testes do Windows (o tamanho da estrutura do `SendInput` e o código de cada tecla)
**passaram no CI do Windows** (commit `9392f13`). O CI do último commit foi disparado; confira
em Actions.

**Não testado:** a captura e a injeção num Windows com tela. Não há Windows neste ambiente, e o
código do Windows foi compilado (amd64, 386, arm64) e analisado, mas não executado. Antes de
ligar para todos, siga a lista de conferência numa máquina de laboratório em
`docs/tela-remota.md`, seção 7: a pergunta, o clique no lugar certo com zoom de 125%/150%, o
UAC, o aviso com Encerrar e nenhum processo sobrando no fim.

## Limites conhecidos (o RustDesk faz, a Tela remota não)

- Monitor principal só.
- Sem arrastar, segurar tecla ou movimento do mouse sem clicar: sem JavaScript, não dá.
- Sem área de transferência, arquivos ou som.
- Sem Ctrl+Alt+Del (o Gerenciador de Tarefas abre pelo botão Ctrl+Shift+Esc).
- 2 a 4 quadros por segundo: serve para suporte, não para vídeo.

---

# Primeira rodada: auditoria, avisos, Shield

### Em uma frase

A auditoria ficou à prova de adulteração e passou a avisar por e-mail quando alguém faz algo
sensível. A senha temporária do RustDesk ganhou limite por hora. A frota inteira cabe numa
página de acesso remoto, e o Shield ganhou a opção de mostrar só os 3 primeiros também nos
prédios e andares. A caça a bugs achou e corrigiu uma falha no agente e deu rótulo a 37 ações
que apareciam com a chave crua na trilha.

### O que foi feito (um commit por tarefa)

| # | Commit | O que muda | Onde ver |
|---|---|---|---|
| 1 | `f933090` | **Auditoria encadeada por hash** (migração 0097). Cada evento guarda o hash do anterior (SHA-256), calculado pelo próprio PostgreSQL num gatilho com trava, então nem inserções simultâneas quebram a corrente. Apagar ou alterar um evento no meio é detectado e o número do evento aparece. Os eventos antigos ficam como "legado" (anteriores à corrente). Uma vez por dia o servidor grava no log uma **âncora** (último id e hash), e uma cópia dos logs fora do servidor prova o que existia. | Painel › Configuração › Auditoria › **Conferir a integridade** (admin), ou `patchd-server audit -verify` (sai com erro se a corrente estiver quebrada). Docs: `docs/operacao.md`, seção "Auditoria à prova de adulteração". |
| 2 | `f8fd79c` | **Aviso por e-mail das ações sensíveis**: um tipo novo de aviso, `seguranca`. Cobre a senha temporária do RustDesk, a senha da BIOS revelada ou definida, o terminal do administrador, usuários e tokens criados ou trocados, parâmetros mudados pela tela ou pelo terminal, a conferência que achar a auditoria quebrada, entre outros (a lista é `SecurityActions`, em `internal/alerts/alerts.go`). Olha as últimas 48h e não repete evento já avisado. | Parâmetros › Notificações › Avisos: marque **"ações sensíveis (auditoria)"**. |
| 3 | `15dc4b4` | **Limite de 5 senhas temporárias do RustDesk por admin por hora**. Uma sessão roubada não abre a frota inteira sem aceite na tela. Quem passa do limite vê a mensagem e o servidor registra no log. | `docs/acesso-remoto.md`, seção 6. |
| 4 | `72a8f55` | **Inventário › Acesso remoto**: o RustDesk de todas as máquinas Windows numa página, com as situações senha aberta, pronto, sem RustDesk, com erro, aguardando e agente antigo. Os números do topo servem de filtro e há busca por nome ou ID. | Nova aba "Acesso remoto" no Inventário. `docs/acesso-remoto.md`, seção 8. |
| 5 | `412b857` | **Shield: só os 3 primeiros também em andares e prédios**, além do lugar da pessoa, como você tinha pedido para as salas, sem expor o resto. | Shield › Ranking: caixa **"Nos rankings de prédios e andares da Central, só os 3 primeiros e o lugar da pessoa"**. Vem **desmarcada**: marque para ligar. |
| 6a | `e69d990` | **37 ações da auditoria ganharam rótulo**: a trilha mostrava `maquina.ligar`, `shield.*`, `terceiros.*`, `visionone.*`... em vez de um texto legível. Um teste novo varre o código e falha se alguma ação nova ficar sem rótulo. Também entraram testes das funções do acesso remoto (ID, link `rustdesk://`, senha temporária, "pronto") e da leitura do resultado da conferência. | — |
| 6b | `0fd3634` | **Bug corrigido no agente**: se o RustDesk gravasse a senha temporária mas não confirmasse (travou, estourou o prazo), o job falhava sem registrar a janela e **a senha podia continuar valendo** sem nada que a trocasse. Agora a falha deixa a janela vencida na hora e o agente troca a senha por uma aleatória. Se o RustDesk ainda não responder, o agente tenta de novo a cada minuto. Também: o relé na porta 65535 passa a ser recusado (o hbbr fica na porta seguinte, que não existe). | Exige atualizar o agente para valer. |

Os detalhes de cada tarefa, com as decisões, estão em `PLANO.md`.

### Decisões que tomei sem perguntar (pelo caminho mais seguro)

- **Branch em vez de `main`.** Um `git pull` no servidor não pega nada antes da sua revisão.
- **O que muda o que as pessoas veem entrou desligado.** O aviso `seguranca` fica fora do
  padrão e o top 3 do Shield em andares e prédios vem desmarcado. **Recomendo ligar o aviso
  `seguranca`**: ele é o par natural da auditoria encadeada.
- **Limite de 5 por hora** para a senha temporária. É folgado para o uso normal (uma ou duas
  por chamado) e baixo o bastante para conter abuso. Para mudar, é a constante
  `unattendedPerHour` em `internal/api/remoteaccess.go`.
- **Protocolo dos agentes e assinatura dos jobs intactos.** Nenhuma tarefa precisou mexer neles.
  Só a 6b exige agente novo, e um agente antigo continua funcionando como hoje.
- **Nada de serviço externo novo.** A âncora diária vai para o log que já existe, sem Redis, fila
  ou serviço de carimbo de tempo.

### O que foi testado e o que não deu para testar aqui

Testado, em cada commit, antes de commitar:

- `gofmt`; `go vet` para Linux, Windows e macOS; `staticcheck`; `gosec`: nada encontrado.
- A suíte inteira com PostgreSQL de verdade (`go test -p 1 ./...`): passou em todos os commits.
  Isso inclui o teste da corrente com 30 inserções simultâneas, retenção, evento apagado no
  meio, evento alterado com a proteção desligada e inserção sem o gatilho.
- O teste novo dos rótulos foi conferido "ao contrário": tirei um rótulo, ele falhou, e
  voltei o rótulo.
- **CI** (`scripts`): passou em `f933090` e `f8fd79c`. Os disparos de `72a8f55` e `0fd3634`
  ficaram **na fila** (status `queued`) até eu fechar o relatório, então não sei o resultado.
  Confira em Actions antes de mesclar.

**Não** testado de verdade (falta ambiente aqui):

- O RustDesk num Windows real: a senha temporária, o fim da janela e o caminho pelo relé. A
  lógica está coberta por testes com um RustDesk falso, mas vale um teste numa máquina de
  laboratório, de preferência com o agente novo, por causa da 6b.
- O relé (HAProxy) e os contêineres Podman (quadlets): não há Podman neste ambiente.
- A migração 0097 rodou no PostgreSQL de teste, mas não numa cópia do banco de produção. Ela só
  acrescenta colunas, função e gatilho e não reescreve eventos antigos. Mesmo assim, faça o
  backup de sempre antes.

### Referências de mercado (ITOM e gestão de endpoints)

Consultei o que os produtos do mesmo nicho oferecem em segurança e uso: **ManageEngine
Endpoint Central / ITOM**, **NinjaOne**, **Automox** e **Tanium**. As fontes foram a página de
recursos de segurança do ITOM da ManageEngine e as comparações no G2 e no TrustRadius.

O que eles têm e o patchd já tinha: perfis de acesso (admin e leitura), sessão com prazo,
auditoria, CSP estrita e acesso remoto com aceite na tela.

O que eles têm e entrou agora:

- auditoria à prova de adulteração (tarefa 1);
- aviso de ações sensíveis (tarefa 2);
- limite contra abuso no acesso sem aceite (tarefa 3);
- visão da frota por recurso (tarefa 4).

Ficou como sugestão, porque mexe em login ou exige decisão sua:

1. **Aprovação por duas pessoas** para as ações mais perigosas (senha temporária, revelar a senha
   da BIOS, terminal): o pedido fica pendente até outro admin aprovar. É o "four-eyes" do
   Tanium e do NinjaOne.
2. **Segundo fator (TOTP)** no login com usuário local do painel. Quem entra pelo OIDC já tem o
   MFA do provedor.
3. **Gravar a sessão do RustDesk.** O hbbs não grava, só o cliente. Vale avaliar se o "Abrir
   no RustDesk" deve lembrar quem acessa de ligar a gravação.
4. **Exportar a âncora diária** para fora do servidor (e-mail ou syslog remoto). Hoje ela vai
   para o log local, e a prova só é forte se esse log for copiado para outro lugar.

### Como levar para o servidor

1. Revise no GitHub: compare `main...autonomo-2026-12-10` e confira o CI dos dois disparos que
   ficaram na fila.
2. Se estiver tudo bem, mescle o branch no `main` (pelo PR ou `git merge`) e, no servidor, rode
   o `atualizar.sh` de sempre. A migração 0097 roda sozinha.
3. Depois:
   - Parâmetros › Notificações › Avisos: marque **"ações sensíveis (auditoria)"**.
   - Configuração › Auditoria: clique em **Conferir a integridade** uma vez para ver a corrente
     começando.
   - Se quiser, Shield › Ranking: a caixa dos **3 primeiros nos rankings de prédios e andares**.
   - Atualize os agentes Windows para pegar a correção 6b e a Tela remota.
   - **Tela remota** (segunda rodada): primeiro a conferência numa máquina de laboratório
     (`docs/tela-remota.md`, seção 7). Depois, Parâmetros › Acesso remoto › **Tela remota do
     patchd**: ligada.
4. Não apaguei o branch. Depois de mesclar, ele pode ficar ou sair, como você preferir.
