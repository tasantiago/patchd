# Acesso remoto pelo RustDesk

O patchd integra o [RustDesk](https://github.com/rustdesk/rustdesk), o acesso remoto de código
aberto, com **servidor próprio**: nenhuma conexão passa pelos servidores públicos do RustDesk.
O patchd não substitui o RustDesk nem guarda senha nenhuma. Ele:

- aponta o RustDesk de cada máquina Windows para o seu servidor e a sua chave;
- liga a **aprovação na tela**: toda conexão precisa ser aceita por quem está na frente da
  máquina (a senha não abre conexão nenhuma);
- mostra na página da máquina o ID do RustDesk e o botão **Acessar remotamente**, que fica na
  auditoria e abre o RustDesk do técnico já na máquina, pelo seu servidor.

```
técnico (RustDesk) ──┐                      ┌── máquina (RustDesk, aprovação na tela)
                     └── hbbs/hbbr (pod patchd-rustdesk, no servidor do patchd) ──┘
painel do patchd: ID da máquina, botão Acessar remotamente (auditoria)
agente do patchd: configura o RustDesk da máquina e informa o ID
```

## 1. O servidor RustDesk (hbbs e hbbr)

Os dois serviços do RustDesk Server OSS rodam num pod do Podman próprio (`patchd-rustdesk`),
ao lado do patchd, sem mexer no pod do servidor nem no banco. A imagem é a oficial
(`docker.io/rustdesk/rustdesk-server`, versão fixada no `deploy/rustdesk.sh`).

No `deploy/.env`:

```
PATCHD_RUSTDESK_HOST=rustdesk.exemplo.local   # o nome ou IP deste servidor que as máquinas alcançam
#PATCHD_RUSTDESK_BIND=0.0.0.0                 # opcional: o IP do host onde as portas abrem
#PATCHD_RUSTDESK_IMAGE=docker.io/rustdesk/rustdesk-server:1.1.16   # opcional
```

Como o usuário do serviço (o mesmo do patchd):

```bash
./deploy/rustdesk.sh instalar   # gera as unidades, baixa a imagem, sobe e mostra a chave
./deploy/rustdesk.sh chave      # mostra de novo o servidor e a chave
./deploy/rustdesk.sh estado     # os serviços
./deploy/rustdesk.sh remover    # para e tira as unidades (o volume com a chave fica)
```

Na primeira subida, o hbbs gera o par de chaves no volume `patchd-rustdesk` (`id_ed25519`, a
privada, que não sai dali; `id_ed25519.pub`, a pública). Daí em diante, o servidor só aceita
clientes com essa chave. O hbbr sobe depois, com a mesma chave.

**Portas** (no host, abertas para as máquinas e os técnicos):

| Porta | Protocolo | Para quê |
|---|---|---|
| 21115 | TCP | teste do tipo de NAT |
| 21116 | TCP e **UDP** | ID e encontro (o hbbs) |
| 21117 | TCP | relé, quando a conexão direta não dá (o hbbr) |

As 21118 e 21119 (cliente web do RustDesk) ficam fechadas. Firewall do host, como root:

```bash
firewall-cmd --permanent --add-port=21115-21117/tcp --add-port=21116/udp && firewall-cmd --reload
```

**Máquinas fora da rede** (notebooks em casa) alcançam o RustDesk pelo relé na nuvem do
agente: seção 7 abaixo e docs/rele.md, seção 7.

No **compose** (Docker), o `deploy/rustdesk.sh` não serve: suba os dois serviços como no
`docker-compose.yml` do próprio RustDesk Server (`hbbs -r HOST:21117` e `hbbr`, volume em
`/root`, as portas acima) e siga do passo 2.

## 2. Ligar no painel

Em **Configuração › Parâmetros › Acesso remoto** (admin):

- **Servidor RustDesk**: o mesmo `PATCHD_RUSTDESK_HOST` (com `:porta` só se não for a 21116);
- **Chave pública do servidor RustDesk**: a que o `./deploy/rustdesk.sh chave` mostra (44
  caracteres). Não é segredo.

Com os dois preenchidos, o check-in leva servidor e chave aos agentes. Vazio: desligado (os
agentes não mexem no RustDesk, e o cartão some).

## 3. O RustDesk nas máquinas

O patchd **não instala** o RustDesk sozinho: ele é um programa de terceiros como os outros.
Cadastre-o em Programas de terceiros (o ID do winget é `RustDesk.RustDesk`; o painel lê o
pacote e preenche o tipo e a assinatura) e instale pela **Central de software**, por
**campanha** (com prédio piloto) ou pela **padronização**.

Com o RustDesk instalado, o agente do Windows (desta versão em diante, que anuncia
`acesso-remoto-rustdesk-v1`), a cada check-in em que o servidor anuncia o RustDesk:

1. acha o `rustdesk.exe` pela pasta que o instalador gravou no registro (ou
   `C:\Program Files\RustDesk`). **Só roda o executável dentro de Program Files**: o agente é
   SYSTEM, e um programa numa pasta que usuários alteram seria escalada de privilégio;
2. confere e, se precisar, ajusta pela linha de comando do próprio RustDesk (`--option`):
   - `custom-rendezvous-server` = o servidor dos Parâmetros (fora da rede, o do relé);
   - `key` = a chave dos Parâmetros;
   - `relay-server` e `disable-udp`: vazios dentro da rede; fora, o hbbr pelo relé e só TCP;
   - `approve-mode` = `click` (só aceitando na tela; durante a senha temporária, os dois);
3. lê o ID (`--get-id`) e manda no estado da máquina.

Com tudo certo, a conferência se repete a cada 6 horas (ou na hora, se os Parâmetros mudarem):
quem trocar a aprovação para senha ou outro servidor no RustDesk da máquina volta ao
configurado. O agente só define senha no job da seção 6 (e a troca por uma que ninguém conhece
no fim); as outras opções do RustDesk ficam como estão.

## 4. Acessar uma máquina

O técnico precisa do **RustDesk instalado no próprio computador** (não precisa configurar
servidor nem chave nele: o link leva os dois).

Na página da máquina, aba **Resumo**, cartão **Acesso remoto**:

1. **Acessar remotamente** (só admin): registra na auditoria (`maquina.acesso_remoto`: quem,
   quando, a máquina, o ID e o servidor) e mostra o botão **Abrir no RustDesk**. São dois passos
   porque a política de segurança do painel (CSP) não deixa um formulário redirecionar direto
   para o aplicativo, e o link só aparece depois do registro.
2. **Abrir no RustDesk**: o navegador pede para abrir o aplicativo; o RustDesk do técnico conecta
   em `ID@servidor` com a chave (`rustdesk://connection/new/ID@servidor?key=...`).
3. Na máquina, o RustDesk mostra o pedido; **a pessoa aceita ou recusa**. Sem ninguém na frente
   da máquina, não há acesso (a não ser com a senha temporária da seção 6).

O que o cartão mostra:

| Situação | O que fazer |
|---|---|
| ID, servidor e "aprovação na tela" | pronto para o acesso |
| O RustDesk não está instalado | instalar pela Central, campanha ou padronização |
| Aguardando o agente conferir | esperar o próximo check-in |
| O agente ainda não configura o RustDesk | atualizar o agente |
| Não está pronto: (motivo) | o motivo vem do agente: serviço do RustDesk parado, configurações bloqueadas no RustDesk ("Settings are disabled"), RustDesk fora de Program Files |

Máquinas Linux e macOS não têm o cartão: por enquanto, só o agente do Windows configura o
RustDesk.

## 5. Segurança e privacidade

- **Consentimento:** toda sessão depende do aceite de quem está na máquina, na tela do próprio
  RustDesk, exceto durante uma senha temporária (seção 6): pedida pelo admin, com motivo, prazo
  curto e auditoria.
- **Nenhuma senha permanente:** a temporária é gerada para cada pedido, sai fechada para a
  caixa da máquina, aparece uma vez ao admin e não fica no servidor; no fim do prazo, a máquina
  a troca por uma que ninguém conhece.
- **Auditoria:** cada "Acessar remotamente" fica em Auditoria › Máquinas.
- **A chave pública não é segredo;** a privada fica só no volume `patchd-rustdesk`. Se ela se
  perder (volume apagado), o hbbs gera outra: atualize a chave em Parâmetros, e os agentes
  reconfiguram o RustDesk na conferência seguinte.
- **Servidor do patchd comprometido:** quem controla o painel poderia apontar o RustDesk das
  máquinas para outro servidor, mas a aprovação na tela continua valendo: sem o aceite da
  pessoa, não há sessão.
- **Licença:** o RustDesk (cliente e servidor) é AGPL-3.0. O patchd usa a imagem e o cliente
  oficiais sem modificação, como programas separados.

## 6. Máquina sem ninguém: a senha temporária

Para acessar uma máquina sem ninguém na frente (um servidor de arquivos à noite, um
computador de sala vazia), o admin gera uma **senha temporária**. No cartão Acesso remoto,
**Gerar senha temporária**:

1. o **motivo** (fica na auditoria), **por quanto tempo** (15, 30, 60, 120 ou 240 minutos) e a
   confirmação de que, com a senha, a conexão entra sem o aceite na tela;
2. o servidor gera a senha (12 caracteres aleatórios), **fecha para a caixa de cifragem da
   máquina** (a mesma da senha da BIOS: só aquela máquina abre) e manda o job assinado
   `acesso_remoto`. A senha aparece **uma vez**, na página seguinte (sem cache); o servidor
   não a guarda, e ela não vai para a auditoria, o log nem o resultado do job;
3. o agente abre a senha e a entrega ao RustDesk (`--password`), aceita conexão por senha
   (`approve-mode` com os dois, `verification-method` só a permanente: a senha rotativa que o
   RustDesk mostra na tela não vale) e guarda o fim da janela no disco (vale mesmo reiniciando);
4. o técnico usa **Acessar remotamente** › **Abrir no RustDesk** e digita a senha;
5. **no fim do prazo**, o agente troca a senha por uma aleatória que ninguém conhece e volta ao
   aceite na tela, conferindo a cada minuto, sem depender do servidor. **Encerrar agora**, no
   cartão, faz o mesmo antes da hora (outro job).

Precisa do agente desta versão (que anuncia `acesso-remoto-senha-v1`), da caixa de cifragem
da máquina e da chave de jobs no servidor; sem eles, o cartão diz o que falta. Um pedido por
vez: com outro em aberto, o novo espera. **Até 5 senhas por admin por hora** (contadas na
auditoria): uma sessão roubada não sai abrindo o parque inteiro; acima disso, o painel recusa e
o log do servidor avisa. A auditoria guarda `maquina.acesso_remoto_senha`
(quem, o motivo, o prazo, o job) e `maquina.acesso_remoto_encerrar`.

**Cuidado:** durante a janela, quem tiver a senha entra sem que ninguém na máquina aceite. Use
o prazo mais curto que resolve, e encerre ao terminar. A senha passa pela linha de comando do
RustDesk na máquina (é o jeito que ele oferece): um administrador local vendo os processos
naquele instante poderia lê-la, como poderia ler qualquer coisa da máquina.

## 7. Fora da rede, pelo relé

Com o relé na nuvem do agente (docs/rele.md) e as portas do RustDesk repassadas por ele
(docs/rele.md, seção 7), preencha **Servidor RustDesk pelo relé** em Parâmetros (o IP público
do relé). Fora da rede, o agente aponta o RustDesk do notebook para o relé, com o hbbr pelo
mesmo caminho e só TCP; de volta, para o servidor de dentro. O cartão mostra "fora da rede,
pelo relé"; o técnico, de dentro, acessa como sempre (aceite na tela, ou a senha temporária).

Limites: até cerca de 300 máquinas diferentes pelo relé (o hbbs limita os IDs por IP, e todas
as de fora chegam pelo mesmo IP do túnel); o técnico fora da rede não acessa por este
caminho (use a VPN).

## 8. A frota: Inventário › Acesso remoto

Uma página com o RustDesk de todas as máquinas Windows, para achar o que falta sem abrir
máquina por máquina: indicadores por situação (clicáveis, viram filtro), busca pelo nome ou
pelo ID do RustDesk, e a lista com a situação, o ID, a rede (dentro, ou fora pelo relé), o
detalhe e a hora da última conferência. A ordem põe primeiro as **senhas temporárias
abertas** (alguém com a senha entra sem o aceite na tela até o fim do prazo), depois as
prontas, as sem RustDesk, as com erro, as que aguardam o agente e as de agente anterior. Cada
máquina leva ao cartão Acesso remoto dela. Os dois perfis veem; só o admin age (na página da
máquina).
