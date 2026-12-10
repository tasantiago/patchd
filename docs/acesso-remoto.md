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

**Máquinas fora da rede** (notebooks em casa) só alcançam o RustDesk se as portas acima
estiverem acessíveis de fora (DNS e NAT do seu lado). O relé do agente (docs/rele.md) não
leva o tráfego do RustDesk.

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
   - `custom-rendezvous-server` = o servidor dos Parâmetros;
   - `key` = a chave dos Parâmetros;
   - `approve-mode` = `click` (só aceitando na tela);
3. lê o ID (`--get-id`) e manda no estado da máquina.

Com tudo certo, a conferência se repete a cada 6 horas (ou na hora, se os Parâmetros mudarem):
quem trocar a aprovação para senha ou outro servidor no RustDesk da máquina volta ao
configurado. O agente **nunca define senha**. O relé e as outras opções do RustDesk ficam como
estão.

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
   da máquina, não há acesso.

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
  RustDesk. O patchd não oferece acesso sem ninguém (máquina sozinha).
- **Nenhuma senha** é criada, guardada ou mostrada pelo patchd.
- **Auditoria:** cada "Acessar remotamente" fica em Auditoria › Máquinas.
- **A chave pública não é segredo;** a privada fica só no volume `patchd-rustdesk`. Se ela se
  perder (volume apagado), o hbbs gera outra: atualize a chave em Parâmetros, e os agentes
  reconfiguram o RustDesk na conferência seguinte.
- **Servidor do patchd comprometido:** quem controla o painel poderia apontar o RustDesk das
  máquinas para outro servidor, mas a aprovação na tela continua valendo: sem o aceite da
  pessoa, não há sessão.
- **Licença:** o RustDesk (cliente e servidor) é AGPL-3.0. O patchd usa a imagem e o cliente
  oficiais sem modificação, como programas separados.
