# Testes de segurança pela OWASP

O que foi atacado, o que segurou e o que falhou e foi corrigido, pelas listas da OWASP (Top 10 de
2025 e API Security Top 10 de 2023), com o ASVS 5.0 e o CWE como referência de cada achado. O
modelo de ameaças fica em [seguranca.md](seguranca.md); este documento é a prova de cada controle.

Toda falha corrigida tem um teste que falha no código anterior.

## Achados

| # | Gravidade | O que era | Referência | Correção e teste |
|---|---|---|---|---|
| W1 | **Alta** | **O limite de tentativas de senha caía numa rajada.** O painel conferia o limite antes e anotava a falha só depois de testar a senha: 40 pedidos ao mesmo tempo tinham as 40 senhas conferidas, com limite de 5. No segundo fator, 24 códigos em vez de 5 | A07 · CWE-307, CWE-362 · ASVS 6.3.1 | A tentativa é reservada antes da conferência e devolvida se deu certo (`loginLimiter.take`). `TestLoginRajadaNaoFuraOLimite`, `TestSegundoFatorRajadaNaoFuraOLimite` |
| W2 | Média | **IPv6 fugia do limite por IP.** Um computador escolhe entre bilhões de endereços da própria rede; cada um contava como outra pessoa | A07 · CWE-307 | A rede /64 conta como um endereço só (`limitAddr`), também nos logins pelo RHBK em andamento |
| W3 | Média | **Trocar o autenticador não tirava quem estava com outra sessão da conta.** Quem troca por desconfiar de alguém deixava esse alguém dentro por até 8 horas | A07 · CWE-613 · ASVS 7.4.3 | Cadastrar, trocar, remover ou zerar o segundo fator encerra as outras sessões daquela conta, e a tela diz quantas. `TestTrocarOSegundoFatorEncerraAsOutrasSessoes` |
| W4 | Média | **Um QR de cadastro aberto antes trocava o autenticador cadastrado depois**, em até 15 minutos, sem pedir o código do atual | A07 · CWE-308 · ASVS 7.5.1 | O bilhete leva o cadastro que ele substitui; se a conta mudou, não serve. No mesmo teste |
| W5 | Baixa | **Conta local apagada e recriada com o mesmo nome** devolvia o robô do Telegram à pessoa anterior (o vínculo ficava no banco) | A01 · CWE-672 | Apagar a conta local apaga o vínculo, como já fazia com o segundo fator. `TestSegundoFatorPostgres`, `TestRoboContaLocalRemovida` |
| W6 | **Alta** | **A resposta das Perguntas ao parque aparecia para quem só lê.** A página é só do administrador (valor de registro, contas, pastas), mas a mesma resposta saía em *Execuções* e no resumo para o chamado, para os perfis de leitura e atendimento | A01 · API3:2023 · CWE-200, CWE-862 | Fora do administrador, o detalhe diz onde a resposta fica. `TestSegredosDoAdminNaoVazamParaOutrosPerfis` marca cada segredo com um texto único e percorre todas as páginas (perto de 350) com cada perfil |
| W7 | Média | **O servidor buscava endereços dele mesmo.** O link do instalador digitado no painel, ou um redirecionamento, podia apontar para o próprio servidor (loopback) ou para o serviço de metadados das nuvens (169.254.169.254) | A01 (SSRF) · API7:2023 · CWE-918 | `httpx.Outbound` recusa no endereço IP da conexão, depois do DNS; a rede interna e o proxy do ambiente continuam valendo. `TestOutboundRecusaOProprioServidor` |
| W8 | **Alta** | **Um usuário comum podia virar SYSTEM pela desinstalação.** Ao remover um programa (o botão, a regularização), o agente roda como SYSTEM o desinstalador que está no disco. Num programa instalado em `C:\Programa`, com as permissões de fábrica de `C:\`, qualquer usuário autenticado troca esse arquivo e espera | A08, A01 · CWE-732, CWE-427 | Antes de rodar, o agente lê as permissões do arquivo, da pasta dele e das de cima; se quem não é administrador pode trocá-lo, recusa e diz quem e onde. `TestDesinstaladorTrocavelNaoRoda` e, no Windows do CI, `TestWritableByUsers` |
| W9 | Média | **Outro site do mesmo domínio podia plantar a sessão.** O cookie da sessão tinha um nome que qualquer endereço de `*.exemplo.local`, ou uma página em HTTP, consegue gravar no navegador: a pessoa passaria a usar o painel na conta de quem plantou | A07 · CWE-384 · ASVS 3.3.1 | Por HTTPS, o nome leva o prefixo `__Host-`, que o navegador só aceita deste endereço exato, por HTTPS. `TestCookieDaSessaoPresoAoEndereco` |
| W10 | Média | **O CI usava ações do GitHub pela etiqueta** (`@v5`), que o dono da ação pode apontar para outro código | A03 · CWE-829 · SLSA | Todas presas ao commit, com a versão no comentário. `TestCadeiaDeSuprimentosFixada` confere, e também que o token do CI só lê e que o Go das imagens é o do go.mod |
| W11 | Baixa | **O contêiner do banco rodava com as permissões de fábrica do Docker** (o do servidor já era endurecido) | A02 · CIS Docker 5.3, 5.25, 5.28 | `cap_drop: ALL` com as cinco da partida, `no-new-privileges` e limite de processos; `/tmp` do servidor sem execução. Testado com o compose inteiro de pé, volume novo e volume já criado |
| W12 | **Alta** | **Os dados de uma máquina podiam derrubar o servidor inteiro.** Em Go, um pânico numa tarefa de fundo encerra o processo. As requisições já eram protegidas; as cerca de 30 tarefas de fundo (avaliação do parque, avisos, robô, catálogos, campanhas) não. Um dado que causasse um defeito ali tiraria do ar o painel e os check-ins de todos, de novo a cada partida | A10, A06 · API4:2023 · CWE-248, CWE-755 | `internal/safego`: a tarefa que cai deixa a pilha no log e volta em um minuto; a máquina com o dado ruim não leva as outras. `TestUmaMaquinaNaoDerrubaAAvaliacao`; `TestServidorSemGoroutineSolta` quebra se surgir outra tarefa sem proteção |
| W13 | Média | **O mesmo no agente**, que roda como SYSTEM: um pedido de um usuário comum pelo canal local, ou a resposta de um aparelho qualquer da rede na descoberta, podia parar o serviço | A10 · CWE-248 | O mesmo pacote no canal local, na descoberta de vizinhos e nas vigias (isolamento, iscas, administrador temporário). `TestPedidoQueEstouraNaoDerrubaOAgente` |
| W14 | Média | **Dava para encher o banco sem senha nenhuma.** Cada tentativa de login já bloqueada, e cada volta falsa do RHBK, gravava uma linha na auditoria, guardada por 400 dias | A06, A09 · API4:2023 · CWE-770, CWE-779 | 40 linhas por endereço a cada 15 minutos; a última diz que o resto está no log. `TestRecusasNaoEnchemAAuditoria` |
| W15 | Média | **Ninguém era avisado de um ataque de adivinhação** contra o painel: só quem abrisse a auditoria veria | A09 · CWE-778 · ASVS 16.3 | 20 senhas erradas do mesmo endereço em 15 minutos viram `login.ataque`, um por ataque, que entra no aviso `seguranca` do e-mail e do Telegram (**esse aviso vem desligado**: marque em Parâmetros › Notificações e Telegram) |
| W16 | Média | **Um quadro da Tela remota podia gastar mais de 1 GB de memória do servidor.** O limite era só em bytes, e uma imagem de uma cor só de 16.384 × 16.384 cabe em 1 MB | A06 · CWE-409, CWE-789 | Limite também em pontos (`MaxScreenPixels`), no teste da Tela remota |
| W17 | Baixa | **A senha da conta local do painel só era conferida pelo tamanho:** `password1234` e `Admin@123456` passavam, na conta que entra quando o AD está fora | A07 · CWE-521 · ASVS 6.2.4 | Recusa senha feita só de palavras das listas vazadas, do nome da conta, de sequência ou de repetição. As que o painel gera nunca caem na regra (2 mil sorteios). `TestSenhaFacil` |
| W18 | Baixa | **Um número grande demais no endereço da página dava erro 500** (o campo é de 32 bits no banco): três telas de máquinas desaparecidas e do inventário, e os filtros da auditoria. Não expunha dado, só enchia o log de erro | A10 · CWE-190, CWE-755 | A consulta compara em 64 bits: o número que não existe dá "não encontrado". Achado pelo ZAP. `TestRotasComNumerosExtremos`, `TestParametroOpcionalComTipo` |
| W19 | Média | **No Linux, outro usuário da mesma máquina podia usar a Central de alguém.** A página local é protegida por um segredo no endereço, e o endereço fica na linha de comando do navegador, que qualquer usuário lê com o `ps`: dava para ver os pedidos de ajuda e pedir programas em nome da pessoa | A01 · CWE-214, CWE-497 | A conexão tem de vir de um processo da própria pessoa (o dono está nas tabelas do kernel). `TestPaginaSoParaODono` tenta como outro usuário, com o endereço certo |
| W20 | Média | **O comando de instalar que a Descoberta mostra usava nomes fixos em pastas de todos.** Em `C:\Windows\Temp` ou no `/tmp`, um usuário da máquina deixava antes um arquivo com o nome do instalador, continuava dono dele e o trocava antes de o administrador rodar. No `/tmp`, também lia o token. O roteiro da GPO não dizia para fechar a leitura do compartilhamento com o token | A01, A02 · CWE-377, CWE-379 | Pasta nova com nome sorteado, apagada no fim mesmo se a instalação falhar. `TestComandoSSHRoda` roda o comando com ssh e sudo de mentira |
| W21 | Média | **O certificado da CA ficava onde foi deixado na instalação.** O serviço guardava o caminho do `-ca-file`. Na instalação automática pela Descoberta, essa pasta é apagada no fim, e **o agente não subia mais depois de reiniciar**; em pasta de temporários, a limpeza tinha o mesmo efeito, e quem escrevesse nela escolhia em que servidor o agente confia | A02, A08 · CWE-427, CWE-295 | O `install` copia a CA para a pasta protegida do agente. `TestCADeUmaPastaDePassagemFicaNaPastaDeDados` |
| W22 | Média | **Um comando que deixa um serviço em segundo plano parava o agente.** O prazo não valia: o agente esperava a saída do comando fechar, e ela ficava com o processo que continuou rodando. Enquanto ele existisse, nenhum outro comando daquele trabalho seguia | A10 · CWE-400, CWE-772 | Três segundos depois de o comando terminar, ou do prazo, o agente segue. `TestComandoQueDeixaFilhoNaoPrende` (12 segundos com prazo de 1, no código anterior) |
| W23 | Baixa | **Uma queda de energia na hora errada podia deixar alguém administrador para sempre.** O prazo do administrador temporário era gravado sem esperar o disco: o arquivo podia voltar vazio, e o agente não saberia mais quem tirar | A10, A01 · CWE-460, CWE-636 | O prazo, o estado do isolamento e o das iscas só valem depois de estarem no disco (`platform.WriteAtomic`). A queda de energia em si não foi simulada |
| W24 | Média | **Pela internet, e sem token nenhum, dava para encher o disco do servidor.** O registro atende pelo relé, e o que o computador diz de si ia inteiro para o log: um pedido comprimido de 20 KB virava uma linha de 20 MB. Com token, os mesmos 20 MB iam para o banco | A09, A06 · API4:2023 · CWE-770, CWE-779, CWE-409 | O registro aceita até 64 KB depois de aberto (`decodeJSONUpTo`), só 32 são atendidos ao mesmo tempo, e o token inventado é recusado antes da trava dos registros. Em todo o servidor, um valor do log tem no máximo 16 KB. `TestRegistroSemTokenNaoEncheOLog`, `TestTokenInventadoNaoEsperaATrava`, `TestValorGiganteNoLog` |
| W25 | Média | **Quem copiasse um instalador podia registrar milhares de computadores que não existem.** O token da GPO não tem limite de máquinas, e nada contava quantas entravam do mesmo lugar: 2.000 em poucos segundos, pela internet | A06, A07 · API6:2023 · CWE-799 | 200 a cada 15 minutos pelo relé, e 200 por endereço dentro da rede (a GPO segue sem limite, porque cada computador tem o seu endereço). O excesso espera, fica na auditoria (`registro.ataque`) e entra no aviso `seguranca`. `TestRegistroEmMassaComOMesmoToken` |
| W26 | **Alta** | **Um Mac que não existe recebia a senha de administrador de todos os outros.** Com a senha de hoje da conta de suporte guardada e a troca automática ligada, o servidor a mandava, em minutos, a qualquer Mac que se registrasse. Bastava copiar o instalador da rede e registrar um Mac inventado, também pela internet. O botão *Assumir nos que faltam* fazia o mesmo, sem mostrar quais eram | A01, A06 · API5:2023 · CWE-522, CWE-668 | A senha comum só vai para o Mac que uma pessoa marcou numa lista com nome, serial, pessoa e data do registro; o de menos de 7 dias vem desmarcado. A troca automática nunca a leva. `TestSenhaDeHojeNaoVaiSozinhaParaUmMacFalso` |
| W27 | Média | **No Linux, um usuário comum parava o agente do computador.** O inventário lê, como root, a ficha dos programas do Flatpak na pasta de cada pessoa. Um cano (`mkfifo`) no lugar da ficha prendia a leitura para sempre: sem inventário novo e sem atualização dali em diante. O mesmo valia para a pasta das iscas, cuja vigia é uma só para todos, e para a pergunta *existe este arquivo?* | A10, A06 · CWE-400, CWE-367 | `platform.OpenPlain`, `OpenPlainIn` e `OpenDirIn`: abrem sem esperar e só devolvem um arquivo comum (ou uma pasta), o mesmo que foi conferido. As fichas de uma pessoa somam no máximo 64 MB. `TestCanoNoLugarDaFichaNaoPrendeOAgente`, `TestCanoNoLugarDaPastaDasIscas`, `TestPerguntaDeArquivoSobreUmCano`, `TestAbrirSoArquivoComum` |
| W28 | Média | **Quem invadisse o servidor podia apagar a única cópia da trilha**, e vários eventos de segurança só existiam no log de texto: computador registrado ou recusado, credencial recusada, identidade repetida, formulário vindo de outro site, isolamento desfeito no próprio computador | A09 · CWE-778, CWE-223 · ASVS 16.2, 16.4 | A trilha e esses eventos vão ao SIEM na hora, com o hash de cada um ([siem.md](siem.md)). Vem desligado: precisa do endereço. `TestEventosDeSegurancaParaOSIEM`, `TestEnvioDoComecoAoFim`, `TestSIEMFalso` |
| W29 | Média | **Um computador falso podia se passar por um verdadeiro no painel.** O nome é o computador quem diz. Com o instalador copiado, alguém registrava outro "PC-DIRETORIA", e nada na tela dizia que havia dois: a TI abriria o terminal ou digitaria uma senha no errado | A01, A06 · CWE-290, CWE-451 | A página do computador e o robô avisam que há outro com o mesmo nome, com o serial, a data do registro e qual é o mais novo. `TestOutroComputadorComOMesmoNome` |
| W30 | Baixa | **O que se digitava voltava inteiro no endereço de duas páginas** (Perguntas e Programas duplicados): com 70 mil letras, o cabeçalho passava do que o navegador aceita, e a página não abria | A10 · CWE-770 | Primeiro, o corte dos campos; depois, com o motivo do erro ainda voltando inteiro, um limite de 8 KB no ponto por onde passa toda resposta (`shortLocation`). `TestVoltaDoFormularioCabeNoCabecalho`, `TestEnderecoDeVoltaCurto` |
| W31 | Baixa | **O formulário com arquivo não conferia o texto dos campos.** Um byte inválido na descrição de um script dava erro 500, e o arquivo ficava no disco sem cadastro. Só um administrador chega lá | A10 · CWE-20, CWE-459 | `parseUpload`, o mesmo exame dos outros formulários, em todos os que recebem arquivo. `TestFormularioComArquivoETextoInvalido` |
| W32 | Média | **O mesmo comando do terminal pelo Telegram podia rodar duas vezes, ou horas depois.** Se a rede caía antes de o servidor confirmar a leitura, o Telegram entregava a mensagem de novo; e o que ficava na fila com o servidor parado rodava quando ele voltava, com o terminal ainda aberto | A04, A10 · CWE-294, CWE-672 | Cada mensagem é guardada antes de agir e roda uma vez; com mais de 5 minutos, não roda. `TestAtaqueComandoRepetidoOuVelho` |
| W33 | Média | **Quem perdia o perfil ainda recebia no Telegram a saída do que tinha pedido**, inclusive a do terminal: o envio só olhava o vínculo | A01 · CWE-613 | O envio confere a conta e o perfil de agora; a saída do terminal é só do administrador. `TestAtaqueDeQuemSaiu` |
| W34 | Baixa | **O robô respondia a tudo que um estranho mandasse**, e contava a ele, no `/ajuda`, tudo o que sabe fazer. Uma enxurrada atrasava a equipe e gastava o limite de mensagens do robô | A06 · API4:2023 · CWE-770, CWE-200 | Limite por pessoa e no total, e um `/ajuda` próprio. `TestAtaqueEnxurrada`, `TestLimiteDosEstranhos` |
| W35 | Média | **A tela sugeria um canal com `@nome`**, que é público: qualquer pessoa leria os nomes dos computadores e o que falta corrigir neles | A02 · CWE-200 | A tela pede o ID do canal privado e avisa quando ele é público. `TestCanalPublicoAvisa` |

## O que foi atacado e segurou

| Ataque | Como foi conferido |
|---|---|
| Injeção de SQL (A05, CWE-89) | Todas as consultas lidas pelo código: cada uma é texto fixo, ou montada com pedaços de lista fechada. `TestConsultasSemTextoDeFora` quebra se surgir outra |
| Injeção de comando no agente (CWE-78, CWE-88) | Programas por caminho fixo e argumentos separados; nome de pacote, versão, conta e etiqueta conferidos por expressão que não aceita `-` no começo, aspas nem operadores; o `cmd.exe` recusa operadores e variáveis |
| Injeção de LDAP (CWE-90) | O filtro é montado em BER, com o valor como dado: não há texto de filtro para escapar |
| Injeção de cabeçalho no e-mail (CWE-93) | O assunto sai codificado (RFC 2047) quando tem controle ou acento |
| Fórmula em planilha (CWE-1236) | Um só escritor de CSV, com proteção e fuzz |
| HTML no Telegram e no painel (CWE-79) | `telegram.Fmt` e `html/template` escapam tudo; os três usos de `template.HTML` recebem só texto do próprio código |
| Uma máquina no lugar de outra (API1:2023) | O ID vem da credencial; job, Tela remota e pedido de outra máquina são recusados, com teste em cada um |
| TLS (A04) | Contra o servidor de pé: 1.0 e 1.1 recusados; no 1.2, só cifras com sigilo direto; HSTS presente |
| Portas (A02) | A porta HTTP recusa o painel e a API, também com `..`, `%2f` e maiúsculas no caminho; o cache recusa CONNECT, porta e origem fora da lista, e `usuario@host`; as métricas recusam sem o token; TRACE, OPTIONS, PUT, DELETE e PATCH dão 405 |
| Segredo no repositório público (CWE-798) | O histórico inteiro (1.120 commits) com o gitleaks: 22 alertas, todos valores de teste ou o alfabeto do gerador de senhas |
| Job e atualização forjados (A08, CWE-347) | Assinatura Ed25519 conferida antes de interpretar; máquina, prazo, ordem e tipo; versão igual ou mais velha recusada; o manifesto tem de ser o da versão pedida |
| ZIP malicioso (CWE-22, CWE-409) | Caminho, link, quantidade, tamanho e taxa de compressão conferidos no servidor e de novo no agente |
| Criptografia (A04) | Nenhum sorteio de segurança com `math/rand`; segredos comparados em tempo constante ou pelo hash; senha com PBKDF2 de 600 mil iterações; TLS sempre conferido, menos a leitura de cumprimento de vizinhos, que não manda nada |

## Varredura com o servidor de pé

O servidor de verdade, com TLS e PostgreSQL, e um parque inventado com nomes de máquina, programa, usuário e etiqueta cheios de
HTML, fórmulas e caracteres que invertem o texto.

| Varredura | Tamanho | Resultado |
|---|---|---|
| Todas as páginas, com os três perfis, à procura de texto sem escape | 4.180 páginas | nada |
| Parâmetros de endereço (XSS, SQL, redirecionamento, cabeçalho, demora) | perto de 980 | nada |
| Formulários: corpo inteiro e um campo de cada vez | 1.469 e 4.752 envios, e 462 páginas seguintes | nenhum erro 500, nenhum texto executável |
| OWASP ZAP 2.17.1, ataque ativo com sessão de administrador | 696 endereços, perto de 80 mil pedidos | W18 |
| Token de cadastro disputado ao mesmo tempo (30 pedidos) | uso único e três usos | 1 e 3 aceitos |
| Fuzz de tudo o que lê dado de fora | 48 alvos, 12 segundos cada | nada |

**Segunda passagem, em 25/12**, já com o relé, o registro dos instaladores e o envio ao SIEM, e com um parque ainda mais hostil:

| Varredura | Tamanho | Resultado |
|---|---|---|
| Todas as páginas, com os três perfis e sem sessão | 5.957 páginas | nada sem escape, nenhum erro 500 |
| Formulários, um campo de cada vez | 17.371 envios | W30; nenhum erro 500 |
| O que cada perfil alcança; formulário vindo de outro site | todas as rotas do painel | só o permitido; o de outro site é recusado |
| Rotas do agente, com pedidos malformados | mais de 13 mil | nenhum erro 500; o limite por máquina funciona |
| Porta do relé | todas as rotas | só as do agente respondem |
| OWASP ZAP 2.17.1, ataque ativo com sessão de administrador | 1.789 endereços, 25 minutos (parou no limite de tempo) | nada novo |
| De novo os formulários, com Descoberta, Apple, Vision One, Telegram e envio de arquivos ligados | 12.678 envios | W30 outra vez, W31 |
| Servidor compilado com o detector de corrida, com 12 clientes ao mesmo tempo | perto de 20 mil pedidos | nenhuma corrida, nenhum pânico |
| O banco cai no meio do uso (parada brusca) | 2 vezes, uma com carga | recusa tudo sem dizer o motivo a quem está fora, e volta sozinho quando o banco volta |
| Fuzz dos leitores que não tinham: apt, dnf, zypper, rpm, snap, flatpak, ferramentas do Mac, catálogos | 19 alvos novos, 10 segundos cada | uma linha só de espaços interrompia a leitura do estado do Mac (o agente seguia); corrigido |

**Aprendido:** na primeira varredura, o servidor de teste estava sem a pasta de conteúdo e sem duas chaves, e os formulários que dependem delas
respondiam *não configurado* antes de ler qualquer campo. Uma varredura só vale com tudo ligado.

**Alarmes falsos do ZAP**, conferidos um a um: *Path Traversal* no campo `maquina` do cancelamento (só aceita o formato do ID da
máquina, e não abre arquivo); *Absence of Anti-CSRF Tokens* (o controle é pela origem do pedido, `CrossOriginProtection`
em todo POST, e pelo cookie `SameSite=Strict`, não por token); *Private IP Disclosure* (os endereços das máquinas são o assunto do painel);
*Path Traversal* no cadastro de scripts (a página traz um exemplo com `Program Files`, que o ZAP toma por conteúdo do disco);
*Application Error Disclosure* em Erros (a página explica o que é o "HTTP 500" que a pessoa procurou); *Cookie Poisoning* na
escolha dos gráficos (só entram no cookie os nomes da lista pronta).

**No Mac**, o endereço da Central passa pela linha de comando do `open` por uma fração de segundo; o navegador o recebe por
outro caminho. A janela existe, mas é curta. No Windows, um usuário comum não lê a linha de comando dos outros.

**Limite conhecido:** quem está na máquina é dito pelo agente dela. Uma máquina tomada pode dizer que é outra pessoa do
domínio e ler os pedidos de ajuda dessa pessoa. A fila de pedidos vem desligada.

## O que depende do dono do repositório ou do servidor

- **Proteger a branch `main` no GitHub.** Hoje ela não é protegida: qualquer credencial com escrita empurra direto. Exija PR
  com o CI verde e proíba o push forçado (Settings › Branches).
- **Ligar os alertas do Dependabot** (Settings › Code security). A varredura de segredos já está ligada.
- **Podman:** o endurecimento do contêiner do banco (W11) entrou só no compose. No pod, `NoNewPrivileges=true` e as mesmas
  capabilities em `patchd-postgres.container` são o equivalente, mas não havia Podman para testar aqui.
