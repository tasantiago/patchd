# Senha de administrador da BIOS pelo patchd (Aula 21.3)

Este documento desenha o substituto do `.bat` de senha da BIOS (achado F3 em
`docs/seguranca.md`). É a primeira escrita no firmware do Módulo 21: um erro aqui deixa a
máquina com uma senha que ninguém sabe, e a única saída é a assistência do fabricante. Por
isso o desenho vem antes do código, e as decisões do fim são de quem opera o parque.

Nenhum valor real (senha, nome de máquina, modelo exato do parque) entra neste arquivo.

## 1. O problema do `.bat`

- A senha fica **legível** na máquina: no arquivo, na linha de comando do processo e, às
  vezes, no histórico da GPO ou na pasta de onde o script rodou.
- É **uma senha para o parque inteiro**: quem a lê numa máquina entra na BIOS de todas.
- Não há **registro** de quem definiu, quando, nem de quais máquinas ficaram sem.
- Trocar a senha exige outro `.bat` com a senha velha e a nova, o mesmo problema duas vezes.

O inventário já mede o tamanho do problema (Aulas 21.1 e 21.2: cartão "BIOS sem senha" e o
filtro na lista). Falta definir e trocar a senha sem os quatro pontos acima.

## 2. O que a Aula 21.3 já entrega: a caixa de cada máquina

Cada agente (v0.18.2 em diante) cria, na primeira partida, um par de chaves só seu
(`internal/machinebox`):

- **KEM**: ML-KEM-768 + X25519 (híbrido; resiste a um computador quântico futuro e,
  enquanto isso, não depende só do algoritmo novo). **KDF**: HKDF-SHA256. **AEAD**:
  ChaCha20-Poly1305. É o HPKE da biblioteca padrão do Go (RFC 9180), sem código de
  criptografia próprio.
- A **privada** fica em `chave-cifragem.key`, na pasta de dados, com a mesma proteção da
  credencial: gravação atômica, só SYSTEM e Administradores (Windows) ou só root (Linux),
  e reaplicada pela varredura da pasta (Aula 20.6).
- A **pública** vai no estado de cada check-in (`box_key`). O painel mostra a impressão curta
  (12 hexadecimais) no resumo da máquina, em "Chave de cifragem".
- Cada mensagem fechada leva um **propósito** (`bios-senha`) amarrado na derivação da
  chave: um envelope feito para a BIOS não abre como outra coisa, nem o contrário.

Com isso, o servidor pode mandar um segredo que **só aquela máquina abre**, por dentro de um
job assinado (Aula 8.1). O servidor, o banco, a cópia do banco e o log só veem o envelope.

## 3. O fluxo (guarda na Aula 21.4, gravação na 21.5)

### 3.1 Uma senha por máquina

A recomendação é uma senha **diferente em cada máquina**, sorteada pelo servidor, no modelo
do LAPS da Microsoft. Vazou a senha de uma máquina, vazou uma máquina.

O alfabeto evita a armadilha do teclado: na tela da BIOS o teclado é sempre o americano, e no
ABNT2 os símbolos mudam de lugar. Por isso só letras minúsculas e números, sem os
ambíguos (`0`/`o`, `1`/`l`/`i`): 31 símbolos. Com 12 caracteres são cerca de 59 bits, folga
grande para uma senha que só serve com a mão no teclado da máquina. O limite de 12 cabe nos
ThinkPads mais antigos; HP e Dell aceitam mais (decisão D3).

### 3.2 Guarda antes de aplicar (duas fases)

A senha nova é **guardada antes** de ir para a máquina. A ordem inversa (aplicar e depois
guardar) perde a senha se o servidor cair no meio.

1. O servidor sorteia a senha e grava, numa tabela própria, o envelope para a chave de
   guarda (seção 3.3). Estado: `pendente`. (Feito na 21.4: como a guarda ficou no servidor,
   o envelope da caixa da máquina é feito na hora do job, com a chave da caixa mais recente.)
2. Um job `bios_password` (tipo novo, lista fechada no agente) leva o envelope da máquina e,
   na troca, o envelope da senha atual. O job é assinado pela chave de jobs, como os outros.
3. O agente abre os envelopes **só na memória**, chama o método do fabricante (seção 4) e
   apaga os bytes ao terminar. Nada vai para o disco, para a linha de comando nem para o log.
4. O agente responde `aplicada` ou o código de erro do fabricante. O servidor passa a senha
   para `ativa` e a anterior para `substituída`.
5. **Sem resposta** (queda, rede): estado `incerta`. As duas senhas continuam guardadas, e o
   painel mostra as duas na revelação até um inventário seguinte conferir qual vale.

O agente tenta **uma vez** por job. Senha errada repetida trava a BIOS em vários modelos
(HP pede reinício depois de algumas tentativas), então não há laço de nova tentativa.

### 3.3 A chave de guarda (escrow)

A senha precisa ser recuperável pela TI, senão a primeira ida à BIOS vira chamado no
fabricante. Duas formas (decisão D1):

- **(a) Guarda no servidor**: um par HPKE de guarda, com a privada em arquivo de segredo do
  compose (como a chave de jobs). O painel tem "Revelar senha da BIOS", só admin, com motivo
  obrigatório, auditoria (`bios.senha.revelar`: quem, quando, qual máquina, o motivo) e aviso
  por e-mail. Prático no dia a dia; quem tomar o servidor lê as senhas.
- **(b) Guarda fora do servidor**: o servidor tem só a **pública** de guarda. Revelar é um
  comando no host de quem guarda a privada (como a assinatura de versões, Aula 20.7), que
  abre o envelope tirado do painel. Quem tomar o servidor não lê nenhuma senha; a revelação
  fica mais lenta e depende de uma pessoa.

A recomendação era **(b)** se a ida à BIOS fosse rara (formatação, troca de placa), e **(a)** se
o suporte de campo precisasse da senha toda semana. **Decidido: (a)**, feito na Aula 21.4 (seção 7).

### 3.4 A primeira troca: a senha atual do parque

Para trocar uma senha da BIOS, o fabricante exige a senha atual. As máquinas que passaram
pelo `.bat` têm a senha padrão do parque. Na primeira rotação:

- o admin digita a senha atual do parque **uma vez**, num formulário do painel;
- o servidor a fecha para a caixa de cada máquina alvo, coloca o envelope no job e descarta o
  texto. Ela não vai para o banco aberta, nem para o log, nem para a auditoria (que registra
  só "senha atual informada para N máquinas");
- máquinas com `admin_password = false` no inventário recebem o job sem a senha atual (é uma
  definição, não uma troca).

Depois da primeira rotação, a senha atual de cada máquina é a que está na guarda, e o painel
não pede mais nada.

### 3.5 Quem pode o quê

| Ação | Quem | Registro |
|---|---|---|
| Ver se a máquina tem senha, interface e Secure Boot | leitura e admin | — |
| Definir ou trocar (uma máquina, um grupo, o parque) | admin | `bios.senha.job` com a lista de máquinas |
| Revelar a senha de uma máquina | admin (D1-a) ou quem guarda a chave (D1-b) | `bios.senha.revelar` com o motivo |
| Gerar e ver a senha para digitar, da ficha de provisionamento (seção 15) | admin e atendimento, até ela ser trocada | `bios.senha.ficha`, a cada vez |
| Remover a senha | ninguém pelo painel (D5) | — |

## 4. Os métodos de cada fabricante

O inventário (Aula 21.1) já diz qual interface cada máquina tem. A escrita usa a mesma.

| Fabricante | Classe e método (WMI) | Observações |
|---|---|---|
| HP | `root\HP\InstrumentedBIOS`, `HP_BIOSSettingInterface.SetBIOSSetting("Setup Password", nova, atual)` | Senhas com o prefixo `<utf-16/>`. **HP Sure Admin** (modo de autenticação reforçado) recusa a troca por senha e exige um pacote assinado pelo certificado da organização: a máquina nesse modo fica fora (D4). |
| Dell | `root\dcim\sysman\wmisecurity`, `SecurityInterface.SetNewPassword("Admin", atual, nova)` | Exige o handle de segurança da senha atual (bytes) quando já há senha. Só no Dell Command \| Monitor ou nos modelos com o provedor WMI de fábrica. |
| Lenovo | `root\wmi`, `Lenovo_SetBiosPassword.SetBiosPassword("pap,atual,nova,ascii,us;")` | A string separada por vírgula proíbe vírgula e ponto e vírgula na senha (o alfabeto da 3.1 já evita). Em vários modelos, a **primeira** senha de supervisor não pode ser definida pelo WMI, só trocada: conferir no lab (o Lenovo do lab está sem senha). |

Todos devolvem um código; o agente traduz os conhecidos ("acesso negado", "senha atual
errada", "parâmetro inválido") e manda o número cru dos outros. Nenhum desses métodos devolve
a senha, e o agente nunca tenta lê-la.

**BitLocker**: trocar a senha de administrador não mexe nos PCRs que o TPM mede no padrão do
Windows (PCR 7 e 11); mudar outras opções da BIOS pode mexer. O job não muda nada além da
senha. Conferir no lab que a máquina sobe sem pedir a chave de recuperação.

## 5. O que este desenho não resolve

- **Senha de inicialização** (power-on) e **senha do disco** (HDD/NVMe): fora do escopo; o
  inventário mostra a de inicialização, e o parque não usa nenhuma das duas.
- **Máquina sem agente** ou com agente anterior à v0.18.2: sem caixa, sem job. O resumo
  mostra "não informada" em "Chave de cifragem".
- **Troca de placa-mãe**: a senha some com a placa; a guarda continua com a antiga. O
  inventário seguinte mostra `admin_password = false`, e a máquina entra na próxima rotação.
- **Chave da caixa perdida** (pasta de dados apagada, reinstalação limpa): o agente cria
  outra, e os envelopes antigos param de abrir. O servidor fecha de novo para a chave nova; a
  senha em si não se perde, porque a guarda é separada da caixa.

## 6. Decisões

Respondidas antes da Aula 21.4:

| | Decisão | Consequência |
|---|---|---|
| D1 | **(a) guarda no servidor** | "Revelar" no painel: só admin, motivo obrigatório, auditoria antes de mostrar e aviso por e-mail. Quem tomar o servidor lê as senhas (aceito; seção 7) |
| D2 | **uma senha por máquina** | sorteada pelo servidor |
| D3 | **12 caracteres em todos** | o alfabeto da 3.1 |
| D4 | **não se sabe** se há HP com Sure Admin | a Aula 21.5 lê esse modo no inventário antes de qualquer gravação, e a máquina nesse modo fica de fora |
| D5 | não oferecer remoção (recomendação mantida) | — |
| D6 | piloto | proposta da Aula 21.5: uma HP de bancada, depois um grupo pequeno de HP, depois o parque HP; Dell e Lenovo (desde `docs/bios-config.md`, seção 8) pelo mesmo caminho, uma máquina de bancada de cada |

O texto original das perguntas fica abaixo, para registro.

- **D1 — Onde fica a chave de guarda**: (a) no servidor, com "Revelar" no painel; (b) fora do
  servidor, com a revelação por comando no host. Recomendação: (b), salvo uso semanal.
- **D2 — Senha por máquina ou do parque**: por máquina (recomendação) ou uma senha padrão do parque,
  digitada no painel e entregue fechada (corrige a leitura na máquina, não o alcance do vazamento).
- **D3 — Tamanho e alfabeto**: 12 caracteres, minúsculas e números sem ambíguos, ou mais
  longo onde o fabricante aceitar (perde a uniformidade entre modelos).
- **D4 — HP Sure Admin**: deixar as máquinas nesse modo de fora (o inventário marca) ou
  planejar o pacote assinado (outro desenho, com o certificado da organização).
- **D5 — Remover a senha pelo painel**: não oferecer (recomendação) ou oferecer, só admin,
  com motivo e aviso.
- **D6 — Piloto**: em quais máquinas a primeira rotação roda (uma de cada fabricante do
  lab, depois um grupo pequeno, depois o parque), e quem confere a entrada na BIOS com a
  senha revelada antes de seguir para o grupo seguinte.

## 7. A guarda (Aula 21.4)

O que já existe, antes de qualquer gravação na BIOS:

- **Chave de guarda.** Um par HPKE como o da caixa (`patchd-server bios keygen`), com outro
  propósito (`bios-guarda`). A privada fica no servidor, em `PATCHD_BIOS_ESCROW_KEY_FILE`
  (segredo do compose). Sem a variável, a guarda fica desligada e o painel diz isso.
- **Preparar.** Na aba BIOS da máquina, "Preparar senha nova" (só admin) sorteia 12
  caracteres e grava só o envelope (tabela `bios_passwords`, migration 0042), com a impressão
  da chave que fechou. Estado `pendente`: nada muda na máquina. No máximo uma pendente por
  máquina; pedir de novo devolve a mesma. Máquina aposentada não ganha senha nova, mas as
  guardadas dela continuam (a senha segue na placa).
- **O envelope leva o ID da máquina.** Trocar envelopes entre máquinas no banco faz a
  abertura falhar, em vez de mostrar a senha de outra máquina.
- **Revelar.** Só admin, com motivo (10 a 200 caracteres). A auditoria (`bios.senha.revelar`,
  com o motivo e sem a senha) é gravada **antes** de a senha aparecer; se ela não gravar, a
  senha não aparece. A página não fica em cache, a contagem de revelações aparece na linha, e
  a lista de notificações recebe um e-mail (sem a senha). O log registra quem, qual máquina e
  de onde, nunca a senha.
- **Fora da retenção.** A tabela não é limpa pela retenção: a senha vale enquanto a placa existir.

O risco aceito em D1: quem tomar o servidor (o processo, com o arquivo da chave) lê todas as
senhas guardadas. O banco sozinho, ou a cópia dele, não: só tem envelopes. Por isso a chave de
guarda **não** vai junto da cópia do banco, e tem duas cópias fora do servidor (perder a chave
é perder todas as senhas guardadas: a saída passa a ser a assistência do fabricante).

A gravação é a Aula 21.5 (seção 8).

## 8. A gravação (Aula 21.5)

**HP primeiro.** É onde o `.bat` rodou e onde o laboratório confere. Dell e Lenovo entraram
na lista do job (`jobs.BIOSVendors`) depois (`docs/bios-config.md`, seção 8), com o mesmo
fluxo e o piloto começando por uma máquina de bancada de cada.

**No painel** (aba BIOS, cartão Senha, só admin), a senha pendente ganha o botão
**Gravar na BIOS**. Antes de criar o job, o servidor confere:

| Conferência | De onde | Se falhar |
|---|---|---|
| interface HP respondendo | inventário (Aula 21.1) | "por enquanto o patchd grava só na BIOS da HP" |
| HP Sure Admin desligado | inventário (`sure_admin`, Aula 21.5) | "esta BIOS só aceita mudanças por pacote assinado" |
| o inventário diz se há senha | inventário | "o inventário não diz se a BIOS tem senha" |
| chave da caixa no estado | estado (Aula 21.3) | "a máquina não informou a chave de cifragem" |
| nenhuma senha incerta | guarda | "confira na BIOS qual vale e resolva antes" |

**A senha atual.** BIOS sem senha: não há atual (é uma definição). BIOS com senha e uma ativa
na guarda: a atual sai da guarda. BIOS com senha e nada na guarda (a primeira troca, depois do
`.bat`): o admin digita a senha padrão do parque no próprio formulário; ela vai fechada para a caixa e
não é gravada em lugar nenhum (nem no banco, nem na trilha, que registra só "senha atual
informada pelo admin").

**O job `bios_password`** leva a linha da guarda, a interface (`hp`), a impressão da chave da
caixa e os dois envelopes (propósitos `bios-senha` e `bios-senha-atual`). Assinado como todo
job; prazo de 24 h; não entra em campanha nem na linha de comando.

**No agente** (Windows), antes de tocar na BIOS: a chave da caixa é a mesma do pedido, os
envelopes abrem, a senha nova tem o formato da guarda, a interface HP responde e o Sure Admin
está desligado. Qualquer falha aqui volta como **rejeitado**, com "a BIOS não foi tocada", e a
senha volta a pendente. Passando, uma chamada: `HP_BIOSSettingInterface.SetBIOSSetting("Setup
Password", "<utf-16/>nova", "<utf-16/>atual")`. Depois, o inventário de depois vai antes do
resultado.

**A resposta decide a guarda:**

| O que aconteceu | Job | Guarda |
|---|---|---|
| código 0 e o inventário mostra a senha definida | concluído | **ativa** (a ativa anterior vira substituída) |
| código 0, mas o inventário não mostra a senha | falhou (incerto) | **incerta** |
| código 1, 4, 5 ou 6 (6 = a senha atual não confere) | falhou | **falhou**; a anterior continua |
| código 2, 3, desconhecido, ou o COM quebrou no meio | falhou (incerto) | **incerta** |
| recusado antes da chamada; expirou sem entrega | rejeitado / expirado | volta a **pendente** |
| entregue e sem resposta até expirar | expirado | **incerta** |

**Incerta trava.** Enquanto houver uma senha incerta na máquina, nada mais é gravado nela. Um
admin revela as duas (a nova e a anterior), confere qual a BIOS aceita na frente da máquina e
clica em "A nova vale" ou "A anterior vale" (auditado em `bios.senha.resolver`).

**Sem nova tentativa.** Senha atual errada repetida trava a BIOS da HP até reiniciar. O job
chama o fabricante uma vez; o código 6 aparece no cartão com o aviso, e a próxima tentativa é
uma decisão de alguém.

**O que ainda não está conferido** (o laboratório da 21.5 confere): o nome exato da
configuração do Sure Admin (`Enhanced BIOS Authentication Mode`) nos modelos do parque; que a
troca vale sem reiniciar; que a máquina com BitLocker sobe sem pedir a chave de recuperação.

## 9. A cópia de emergência fora do servidor (decisão R1 de `docs/bios-config.md`)

O pedido: se o servidor cair (ou o banco se perder), a equipe N1/N2 precisa entrar na BIOS.
A senha legível na máquina foi recusada (é o problema do `.bat`); a cópia é **o envelope da
guarda**, que só a chave privada de guarda abre. São três peças, e só quem junta a chave com
uma das cópias vê a senha:

| Peça | Onde fica | Quem lê |
|---|---|---|
| A chave privada de guarda | duas cópias offline: o cofre de senhas da N1/N2 e um envelope lacrado no cofre físico, longe do backup do banco | quem tem acesso ao cofre |
| `patchd-server bios export -out ARQUIVO` | qualquer backup (agendado; o arquivo é trocado inteiro, nunca fica pela metade) | ninguém, sem a chave |
| O Registro da máquina: `HKLM\SOFTWARE\patchd\BIOS`, valor `Copia` | a própria máquina | ninguém, sem a chave |

**O formato** (`internal/biospw/copy.go`) é uma linha:
`patchd-bios-1:<máquina>:<guarda>:<impressão da chave>:<envelope>`. O envelope é preso ao ID
da máquina: trocar o ID na linha não abre a senha de outra.

**O export** leva as senhas ativas, incertas e pendentes (uma pendente pode estar sendo
gravada agora), de máquinas ativas e aposentadas, com o nome de cada uma; e também as do
[administrador local](admin-local.md) e as chaves do [FileVault](filevault.md), que ficam na mesma guarda. Não precisa da chave
de guarda: dá para agendar no servidor sem mais um segredo por perto.

**Pelo painel**, o mesmo arquivo: *Rotação das senhas* › **Baixar a cópia cifrada** (só administrador;
`bios.copia.baixar` na auditoria, no canal e no e-mail). A página diz quando saiu a última, pelo painel ou pelo
terminal, e quantas senhas mudaram depois dela. Com a troca automática ligada elas mudam todo dia: agende o
`bios export`.

**A chave do cofre serve?** Uma cópia que ninguém consegue abrir não é cópia. Ao guardar a chave, e de tempos em
tempos, num computador qualquer:

```
patchd-server bios check -key - -file patchd-guarda-20261229-1500.json
```

Ele abre todas com a chave, diz quantas abriram e não mostra nenhuma.

**O Registro.** O job `bios_password` leva a cópia da senha nova (campo `copy`), e o agente a
grava depois do código 0 (`Copia`, `CopiaEm`), apagando a incerta. Numa gravação incerta, a
nova vai para `CopiaIncerta` e a anterior fica em `Copia`: quem estiver na frente da máquina
tenta as duas. Falha ao gravar o Registro não desfaz nada (a BIOS já mudou): fica anotada no
resultado do job. O agente recusa, antes de tocar a BIOS, uma cópia de outra máquina. O
servidor só manda a cópia para agentes que avisam que a entendem (`bios_copy` no estado da
máquina); um agente anterior recusaria o campo novo. A máquina que já tinha senha antes desta
versão ganha a cópia na próxima troca pela guarda.

**A revelação offline**, num computador qualquer, sem servidor e sem banco:

```
patchd-server bios reveal -key guarda.key -copia "patchd-bios-1:..."           # valor lido no Registro
patchd-server bios reveal -key - -file bios-export.json -machine pc-lab-01        # chave colada do cofre
```

Ela **não entra na trilha** do patchd (não há banco). A regra: anotar no chamado e, com o
servidor de volta, trocar a senha pela guarda (Preparar senha nova), o que também renova as
cópias.

**O que isto não cobre:** quem tem a chave de guarda e uma cópia lê a senha sem deixar
rastro no patchd; por isso a chave fica em cofre com acesso registrado, não num notebook. E a
senha que o `.bat` deixou legível na máquina sai do Registro quando a primeira troca pela guarda
é confirmada (seção 11); o histórico do `.bat`, que fica em outra chave, continua lá até alguém
apagar.

## 10. A senha padrão de cada fabricante

O pedido (30/10/2026): parte das Lenovo do parque tem uma senha de supervisor padrão, posta à
mão. Na primeira troca pela guarda, o admin digitava essa senha máquina por máquina (seção 8).
Agora ela pode ser cadastrada uma vez, por fabricante, em **Configuração › BIOS**.

- **Guardada como a guarda:** fechada para a chave de guarda (`biospw.SealFleet`, rótulo
  `bios-frota`, presa ao fabricante; tabela `bios_fleet_passwords`, migração 0050). A tela
  nunca a mostra de volta; gravar de novo troca, e há "Remover". Motivo obrigatório; a trilha
  (`bios.senha.padrao`, `bios.senha.padrao.remover`) guarda quem, quando e o motivo, nunca a
  senha.
- **Usada só na primeira troca:** quando a BIOS tem senha e a guarda não tem a ativa, o campo
  "senha atual" do cartão Senha da BIOS fica opcional; em branco, o servidor usa a padrão do
  fabricante da máquina e a fecha para a caixa dela, como faria com a digitada. A trilha da
  gravação diz que foi a padrão. Uma máquina com outra senha recebe a digitada.
- **Lenovo:** a senha vai como teclado americano numa linha separada por vírgula e ponto e
  vírgula: o cadastro e a senha digitada recusam acento, espaço, vírgula e ponto e vírgula
  antes de qualquer job.
- **Chave de guarda trocada:** a padrão fechada com a chave antiga deixa de ser usada (a tela
  avisa para cadastrar de novo).
- **Fora da cópia de emergência** (seção 9): a padrão só vale antes da primeira troca, e a
  equipe já a conhece; depois da troca, cada máquina tem a própria senha, que está nas cópias.

Errar a senha padrão tem o custo de sempre: a BIOS recusa ("acesso negado" / código 6 / 3), o
agente não repete e a senha da guarda volta a pendente. Conferir numa máquina antes de seguir
com as outras.

## 11. As máquinas em que o `.bat` sorteou a senha (o marcador no Registro)

O pedido (10/11/2026): nas HP, o `.bat` não deixou uma senha padrão. Cada execução sorteou uma
senha por máquina e a gravou, legível, no Registro da própria máquina. Não há o que cadastrar
em Configuração › BIOS (seção 10), e digitar máquina por máquina exigiria ler a senha de algum
lugar.

**Onde ela está.** O `.bat` cria um programa de mentira para o inventário de software de outra
ferramenta coletar a senha: a chave `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\BIOS_password`
(visão de 64 bits), com `DisplayName = BIOS_password`, `SystemComponent = 1` e a senha em uso no
valor `DisplayVersion`. Versões anteriores usavam também `PendingPassword`. Um histórico de
todas as trocas (a anterior e a nova de cada uma) fica em outra chave, fora do `Uninstall`.

**O achado.** O inventário do patchd lê todas as chaves `Uninstall`, inclusive as ocultas, e
guardava o `DisplayVersion` como a versão do programa. A senha da BIOS de cada HP veio para o
banco do patchd como "versão" do programa `BIOS_password`: aparecia na aba Software, nas
exportações e nas cópias do banco. Corrigido em quatro pontos (`internal/bioslegacy`):

| Onde | O que mudou |
|---|---|
| agente, inventário | a entrada do marcador segue na lista, **sem a versão** |
| agente, perguntas ao parque | a pergunta "programa" ignora o marcador; a de "registro" recusa a chave do marcador e a do histórico |
| servidor, ao receber | tira a versão do marcador do inventário de um agente anterior (com aviso no log, sem o valor) e retém a resposta de pergunta que cite o marcador; a pergunta de registro nessas chaves nem é criada |
| banco (migração 0070) | apaga a versão do marcador de todos os inventários guardados e retém as respostas antigas que o citavam |

O nome é exato (`BIOS_password`, no nome exibido ou no nome da chave): procurar por "password"
esconderia a versão de programas de verdade.

**O que a correção não alcança:** as cópias do banco feitas antes da migração 0070, o
inventário da outra ferramenta e o próprio Registro das máquinas continuam com as senhas. O que
as invalida é a troca de cada máquina pela guarda, abaixo. O terminal do administrador
(`docs/terminal.md`) roda o que o admin digitar e guarda a saída: não ler essas chaves por ele.

**A primeira troca, sem ninguém digitar.** A senha em uso já está na máquina, e é o agente
quem vai usá-la: ela não precisa passar pelo servidor.

1. O agente (Windows, com a caixa) confere a cada estado se o marcador tem um valor com
   formato de senha (1 a 32 caracteres ASCII visíveis) e avisa o servidor com `bios_legacy` no
   estado. Só o fato vai; a senha não sai da máquina.
2. No cartão Senha da BIOS, com a BIOS já com senha, a guarda sem a ativa e o aviso do agente
   (só nas HP), o campo "senha atual" fica opcional. Em branco, o job `bios_password` vai com
   `current_from: "marcador"` e **sem** envelope de senha atual. A digitada continua valendo e
   tem prioridade; sem o marcador, vale a padrão do fabricante (seção 10).
3. O agente lê o `DisplayVersion` na hora do job, só na memória, e faz a mesma chamada única ao
   fabricante. Marcador sem valor, ilegível ou fora do formato: **recusado**, "a BIOS não foi
   tocada", e a senha da guarda volta a pendente.
4. Código 0: a senha da guarda vale. O agente guarda a cópia cifrada (seção 9) e **apaga do
   marcador** o `DisplayVersion` e o `PendingPassword`. A chave do marcador fica, sem senha.
5. Código 6 (a do marcador não é a que a BIOS aceita): falhou, sem nova tentativa, e o marcador
   fica como está. O `.bat` avisa no próprio log que o marcador pode ficar desatualizado quando
   a troca dele deu certo e a gravação do Registro não; a senha certa pode estar no histórico
   dele. Alguém a confere e a digita no campo.
6. Resultado incerto: nada é apagado, e a regra da senha incerta (seção 8) vale igual.

O campo novo só vai para o agente que anuncia `bios_legacy`: um agente anterior recusaria o
job inteiro (parâmetro desconhecido), e para ele o painel continua pedindo a senha digitada.

**Por que apagar.** Depois da troca, a senha do marcador não abre mais nada, e deixá-la lá tem
um custo: o `.bat` usa o `DisplayVersion` como senha anterior, e uma nova execução dele
tentaria a senha velha na BIOS (senha errada repetida trava a BIOS até reiniciar). Sem o valor,
o `.bat` para antes de tocar na BIOS ("senha anterior indisponível"). A limpeza vale para
qualquer troca confirmada, também a feita com a senha digitada.

**O que fica por conta de quem opera:**

- **Tirar o `.bat` da distribuição** nas máquinas que passarem para a guarda. Enquanto ele
  rodar numa máquina ainda não trocada, a senha muda de novo (o marcador acompanha, e a troca
  pela guarda continua funcionando); o problema é a senha legível continuar sendo criada.
- **O histórico do `.bat`** guarda todas as senhas antigas, legíveis. O patchd não o toca (o
  caminho leva o nome da organização e não é do patchd). Depois de conferir a troca nas
  máquinas, ele pode ser apagado.
- **Conferir numa máquina antes das outras**, como em toda primeira troca.

## 12. Em lote

O pedido (10/11/2026): muitas máquinas estão com a BIOS sem senha, com uma das senhas padrão
ou com a que o `.bat` sorteou. Preparar e gravar uma por uma, na aba BIOS de cada máquina,
não escala. **Computadores › Controle da BIOS › Senha** (`/painel/bios/lote`, só admin)
faz para várias o que o cartão faz para uma: sorteia a senha da guarda de cada máquina e cria
o job `bios_password`. As regras da gravação (seção 8) não mudam: uma chamada ao fabricante por
job, e nenhuma nova tentativa automática.

**A contagem.** A tela classifica a frota inteira (uma consulta: o firmware do inventário
atual, a caixa e os avisos do estado, e as senhas da guarda):

| Situação | Entra em lote? | O que o lote faz |
|---|---|---|
| sem senha na BIOS | sim | define a senha da guarda |
| com a senha do `.bat` no Registro (seção 11) | sim | troca; o agente lê a atual na máquina e a apaga depois |
| com senha, sem marcador | sim | troca, com a padrão do fabricante (seção 10) ou a digitada no lote |
| gravação a caminho | não | o job espera o check-in (até 24 h) |
| com a senha da guarda, **já vista por alguém** | sim | sorteia outra e troca; a atual sai da guarda |
| **tinha a da guarda, e hoje está sem senha** | sim | define outra: alguém a tirou na tela da BIOS, ou a placa foi trocada |
| já com a senha da guarda | se marcada | troca por outra as que têm a idade escolhida (qualquer uma, 90, 180 ou 365 dias) |
| senha incerta | não | alguém confere na BIOS (seção 8) |
| precisa de uma pessoa | não | a tela da máquina decide (por exemplo, a BIOS recusou a senha do marcador) |
| fora do alcance | não | sem interface de fabricante, Sure Admin ligado, agente sem a caixa... |

Cada número abre a lista das máquinas daquela situação, com o motivo.

**O lote.** O admin marca as situações, escolhe o prédio (ou todos) e o tamanho
(1, 10, 50, 200 ou 500 máquinas, na ordem do nome) e pede a conferência: a lista das máquinas,
com a senha atual que cada uma vai usar. Nada é enviado nesse passo. Para enviar: o motivo
(obrigatório) e, quando o lote tem máquinas "com senha, sem marcador", o campo da senha atual.

- **Em branco:** cada máquina usa a padrão cadastrada do fabricante dela. Uma máquina de
  fabricante sem padrão cadastrada só entra com a senha digitada.
- **Digitada:** vale para todas as "com senha, sem marcador" do lote, no lugar da cadastrada.
  Vai fechada para a caixa de cada máquina e não é guardada. É o caminho de quem tem **mais de
  uma senha padrão** no mesmo fabricante: um lote com a primeira e, para as que falharem,
  outro lote com a segunda.
- As do marcador usam sempre a do Registro; as já vistas, a da guarda; as sem senha não têm atual.

O servidor refaz a lista no envio e a compara com a conferida (uma impressão das máquinas e da
situação de cada uma): se algo mudou no meio, nada sai e a tela pede nova conferência.

**A trilha.** `bios.senha.lote` é gravada **antes** de qualquer job, com quantas máquinas de
cada situação, a origem da senha atual (nunca a senha), o grupo, a impressão da conferência e
o motivo; se ela não gravar, nada é enviado. Cada máquina ganha ainda os registros de sempre
(`bios.senha.preparar`, `bios.senha.gravar`), com a impressão do lote.

**Falhas.** Uma máquina cuja última tentativa falhou sai dos lotes seguintes. Ela só volta
com a caixa "incluir as que falharam" marcada, e então:

- as sem senha tentam de novo como estão (não há senha a errar);
- as com senha só entram com uma senha **digitada** (repetir a padrão que acabou de ser
  recusada é errar de novo);
- as do marcador não voltam: a senha do Registro já foi recusada, e alguém confere a senha em
  uso;
- com 2 falhas em 24 horas a máquina sai de qualquer lote. Senha errada repetida trava a BIOS
  até reiniciar; a terceira tentativa é de uma pessoa, na tela da máquina.

**Senha vista, senha trocada.** Quem revela uma senha para um atendimento continua sabendo dela depois. A tela conta os computadores nessa situação, com quem viu e
quando, e um lote troca todas de uma vez: a que foi vista deixa de valer. O cartão **Senha** de cada computador lembra a mesma coisa. Se a BIOS recusar a troca, a
máquina sai desta lista: a senha da guarda não é a que está nela, e alguém confere na tela da máquina.

**O que o lote não faz:** não resolve senha incerta e não revela nada. Uma máquina desligada não grava: o job expira em 24 h sem
entrega, a senha volta a pendente e a máquina reaparece na contagem para o próximo lote.

**A ordem recomendada:** 1 máquina de cada situação, conferida na frente dela (entrar na BIOS
com a senha revelada); depois 10; depois o resto, prédio a prédio.

## 13. O computador formatado

Formatar não apaga a BIOS: a placa continua com a mesma senha. O que muda é o registro no patchd. O agente entra de novo, com um registro novo, e a guarda é **por
registro**: a senha fica no de antes, e o patchd deixa de conseguir mudar a BIOS daquele computador.

O administrador a traz com um clique, na aba **BIOS** do registro novo (*Trazer a senha para cá*) ou na entrega da ficha de [provisionamento](provisionamento.md#a-bios),
junto com o padrão. O servidor abre o envelope, fecha outro para o registro novo e guarda como **ativa**.

- **De onde ela vem**: do registro que foi [mesclado](operacao.md#mesclar-registros-duplicados-de-um-equipamento) a este, ou do que a ficha de provisionamento diz ser o de antes. **A série tem de ser a mesma** nos dois.
- **Por que não sozinho**: quem diz a série é o próprio computador, ao se registrar. Um que mentisse a de outro receberia, no job seguinte, a senha dele. Por isso é um
  ato de uma pessoa, com trilha (`bios.senha.herdar`).
- **O registro antigo não muda**: a senha continua lá, como história.
- **Não passa por cima**: se o registro novo já tem uma senha ativa, pendente ou incerta, nada acontece. Se a do antigo está *incerta*, resolva lá antes.

## 14. Trocar a chave de guarda

Quando a chave vazou, ou quando saiu alguém que tinha acesso a ela. As senhas continuam as mesmas; muda a chave que as fecha.
A mesma chave guarda seis coisas, e as seis passam juntas: as senhas da BIOS, a padrão de cada fabricante, as que o técnico ainda vai
digitar (seção 15), as do administrador local, a de hoje da conta de suporte dos Macs e as chaves do FileVault.

1. `patchd-server bios keygen -out nova.key`, e duas cópias dela fora do servidor.
2. Ensaio, com o servidor no ar: `patchd-server bios rekey -old-key antiga.key -new-key nova.key`. Ele abre e fecha tudo, confere e
   não grava nada.
3. Faça a cópia de segurança do banco. **Pare o servidor** e repita com `-apply`. É tudo ou nada: um envelope que não abre desfaz a troca
   inteira e o comando diz qual é.
4. Ponha a chave nova no segredo de `PATCHD_BIOS_ESCROW_KEY_FILE` e suba o servidor. O log mostra a impressão dela. Revele uma senha
   para conferir.
5. Rode o ensaio mais uma vez dali a um dia. Um Mac que estava no meio do pedido pode ter mandado a chave do FileVault fechada com a antiga: se
   aparecer algum número, repita com `-apply` (aqui não precisa parar nada).
6. Baixe uma cópia de emergência nova e confira com `bios check`.

**Guarde a chave antiga** até as senhas serem trocadas: as cópias de emergência já feitas e a do Registro de cada computador só abrem com ela.

**Se a chave vazou, isto não basta.** Quem a tem e tem uma cópia antiga continua lendo as senhas daquele dia. O que as invalida é trocar as
senhas: *Rotação das senhas*, ou o lote. A idade de cada senha não muda com a troca da chave, então a fila continua certa.

## 15. A primeira senha, digitada na bancada

O computador foi para formatação e a BIOS está sem senha. Há um técnico na frente dele, e é a melhor hora: a [ficha de provisionamento](provisionamento.md#a-bios)
gera uma senha fácil de digitar, ele a põe na BIOS, e a troca pela definitiva parte dela.

**Por que à mão.** Em parte dos modelos da Dell e da Lenovo a **primeira** senha não pode ser gravada pelo Windows (seção 4): só na tela da BIOS. Onde pode,
*Definir a senha em quem está sem nenhuma* ([rotação](bios-rotacao.md#ligar)) também resolve, sem ninguém digitar.

1. Na ficha autorizada, **Gerar a senha para digitar**. O quadro aparece quando o inventário diz que a BIOS está sem senha. Se o patchd não sabe, fica recolhido, como *A BIOS
   está sem senha?*. Se ela já tem senha, ou se é uma máquina virtual, não aparece.
2. A senha é como `bafe tuka 2749`: quatro sílabas e quatro números, sem os espaços, só com minúsculas. A página diz a tecla e o campo da marca, e qual **não** é: a *Power-On*
   (na Dell, *System*) pede senha toda vez que o computador liga.
3. O técnico a digita antes ou depois de formatar. Pode vê-la de novo na ficha enquanto ela não for trocada; não precisa anotar.
4. O computador volta, e o inventário diz que há senha na BIOS. A senha da ficha entra na guarda como a de hoje (`bios.senha.adotar`), e o servidor já pede a
   definitiva, de 12 caracteres sorteados. Isso vale mesmo com a rotação automática desligada; daí em diante, quem decide são os parâmetros dela.

| O que pode acontecer | O que a ficha diz, e o que fazer |
|---|---|
| Não digitou, ou não salvou ao sair | a BIOS continua sem senha: o quadro segue ali, e a entrega aponta para ele |
| Digitou outra coisa | a BIOS recusou a troca. O patchd tentou **uma** vez e não insiste, porque a senha errada repetida trava a placa. Entre com a que foi digitada, ponha a da ficha no lugar, e o administrador grava de novo na aba **BIOS** |
| A troca ficou sem resposta | a senha fica *incerta*, como em qualquer gravação (seção 8) |
| As trocas automáticas estão paradas | a senha vai para a guarda e espera; ao soltar, a troca segue |
| A ficha foi cancelada e refeita | a nova usa a **mesma** senha: a BIOS pode já ter recebido a primeira |
| O registro já tem senha na guarda | a da ficha não passa por cima; a ficha avisa |

**A segurança desta senha.** Ela nasce fechada com a chave de guarda, como todas; não vai para o log, a auditoria, o Telegram nem a folha impressa. É mais fraca do que a definitiva, porque
é feita para ser lida e digitada: são mais de 13 bilhões de combinações. A placa trava depois de poucos erros, e ela vale até o computador voltar. Quem atende pode vê-la; a definitiva,
só o administrador, na guarda.

**O que ela aceita e a seção 13 não.** A troca leva a senha de hoje até o computador que voltou, e quem o reconhece é o token do pen drive ou, sem ele, a **série** que o próprio computador diz.
Um que tivesse um token de registro válido e mentisse a série de outro, com a ficha aberta, receberia esta senha provisória. A guardada de um computador em uso nunca vai assim: trazer aquela continua sendo ato de uma pessoa.
Com o pen drive feito pelo patchd, vale o token da ficha.

Um erro de digitação não para a troca automática do parque: a troca sai em nome de quem gerou a senha, e não conta como falha do modelo.
