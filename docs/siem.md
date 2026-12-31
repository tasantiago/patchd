# Eventos de segurança no SIEM

O patchd manda ao SIEM da instituição a trilha de auditoria inteira e os eventos de segurança dos computadores, na hora em que acontecem. Quem
manda é o próprio servidor, por syslog: nada a instalar. **Vem desligado.**

Para que serve:

- **Correlacionar:** a senha errada no painel, o login na VPN e o alerta do antivírus ficam no mesmo lugar.
- **Guardar uma cópia fora do alcance:** quem invadisse o servidor do patchd poderia apagar o banco. A cópia do SIEM fica, com o hash da trilha
  em cada evento ([operacao.md](operacao.md), "Auditoria à prova de adulteração").

## Ligar

1. No SIEM, abra uma entrada de **syslog por TLS** (a porta de costume é a 6514). O certificado dela tem de ser de uma CA pública ou da CA interna do
   patchd, com o nome do servidor.
2. No firewall, libere a saída do servidor do patchd para essa porta.
3. Em **Configuração › Parâmetros › SIEM**, preencha o endereço: `tls://siem.exemplo.local:6514`. Em segundos, o SIEM recebe o evento `siem.iniciar`.
4. Em **Configuração › Histórico de alterações**, o quadro *Envio ao SIEM* mostra o último envio e tem o botão **Mandar um evento de teste**.

| Endereço | Quando usar |
|---|---|
| `tls://servidor:6514` | sempre que der: cifrado, e o patchd confere com quem fala |
| `tcp://servidor:514` | o SIEM não tem TLS; só dentro de uma rede protegida |
| `udp://servidor:514` | último caso: o que se perde no caminho ninguém fica sabendo |

| Formato | Quem lê |
|---|---|
| **CEF** (o de fábrica) | Trend Vision One (coletor de logs de terceiros), QRadar, ArcSight, Sentinel |
| **JSON**, com os campos do Elastic Common Schema | Elastic, Wazuh, Splunk, Graylog |

O cabeçalho é o do syslog moderno (RFC 5424). Por TLS, o tamanho vai na frente de cada evento (RFC 5425); por TCP, cada evento é uma linha. Se o SIEM
estiver no mesmo computador do patchd, use o nome dele na rede: o patchd não se conecta a `127.0.0.1`.

## O que vai

| De onde | O que |
|---|---|
| A trilha de auditoria | tudo: login certo e errado, aprovação, senha revelada, terminal, tela remota, parâmetro alterado, o que se fez na linha de comando |
| Os computadores | registro novo e recusado; credencial recusada; identidade repetida; antivírus, firewall e as outras proteções que caíram ou voltaram; isca mexida; programa não autorizado; isolamento desfeito nele; desaparecido que deu sinal |
| O servidor | iniciou; formulário vindo de outro site; um sinal de vida por hora (`siem.vivo`) |

**O que não vai:** senha nenhuma, em caso nenhum. O texto dos comandos do terminal também não, porque pode ter uma: vão quem, em que computador e
quando, e o comando fica na trilha do patchd. Também não vai o que é de antes de ligar.

## Os campos

| CEF | JSON | O que é |
|---|---|---|
| `act` | `event.action` | a ação: `login.recusado`, `maquina.isca_mexida` |
| gravidade | `event.severity` | de 0 a 10; de 7 em diante, alguém deve olhar |
| `cat`, `outcome` | `event.category`, `event.outcome` | a categoria do Elastic; `failure` é o que foi recusado |
| `suser` | `user.name` | quem fez |
| `src` | `source.ip` | de onde. Pelo Telegram, ou pelo terminal do servidor, não há endereço: `cs6` ou `patchd.por` diz por onde |
| `dhost`, `deviceExternalId` | `host.name`, `host.id` | o computador atingido |
| `msg` | `message`, `patchd.detalhe` | o detalhe |
| `cs2` | `threat.technique.id` | as técnicas do MITRE ATT&CK (20.2) que a ação **pode** ser: uma senha revelada é quase sempre trabalho |
| `cs5` | `patchd.hash_da_trilha` | o hash do evento na trilha encadeada |
| `externalId` | `event.id` | único. Se a conexão cair no meio de um lote, ele vai de novo com os mesmos números: descarte o repetido |

## Se o SIEM cair

Os eventos esperam e vão todos quando ele voltar, em ordem. Os da trilha esperam o tempo que for preciso; os dos computadores, até 7 dias. A página
inicial de quem administra avisa depois de 10 minutos parado, e o quadro da aba Auditoria diz o motivo.

O syslog não confirma a chegada. O patchd sabe que a conexão estava de pé e que tudo foi escrito nela; o que o SIEM fez depois, só ele sabe.

## Regras de detecção

Em [siem/](siem/) há 34 regras no formato [Sigma](https://sigmahq.io), que se converte para a linguagem de cada SIEM. Usam os campos do JSON.

| Arquivo | O que pega |
|---|---|
| [acesso.yml](siem/acesso.yml) | senha testada em várias contas; adivinhação que deu certo; segundo fator removido; conta local criada; computador que passa a abrir a tela sem perguntar |
| [segredos-e-implantacao.yml](siem/segredos-e-implantacao.yml) | senhas de vários computadores reveladas; instalador enviado e aprovado pela mesma pessoa; terminal em muitos computadores; exportação em série |
| [computadores.yml](siem/computadores.yml) | isca mexida; proteção que cai em um ou em muitos; início suspeito; senha em texto na memória; conta de suporte mexida |
| [patchd.yml](siem/patchd.yml) | trilha adulterada; envio ao SIEM desligado; registro em massa; chave gerada |

```bash
pipx install sigma-cli && sigma plugin install splunk
sigma convert -t splunk --without-pipeline docs/siem
```

As quantidades (cinco computadores em uma hora, oito senhas erradas) são um ponto de partida: ajuste ao tamanho da equipe. O conversor do Elastic (ES|QL)
ainda não faz as que dependem da ordem (`temporal_ordered`): no Elastic, escreva essas duas em EQL (`sequence`).

**Mais uma, que o Sigma não escreve:** avise quando ficar **duas horas sem nenhum evento do patchd**. O `siem.vivo` vem de hora em hora; o silêncio é o
servidor parado, o firewall fechado ou alguém que desligou o envio.

## Como funciona

Um servidor por vez manda, com uma trava no banco, a cada 5 segundos. A tabela `siem_state` guarda até onde a trilha já foi, e a `security_events`, os
eventos dos computadores até uma hora depois do envio. Com o SIEM desligado, nenhuma das duas é usada. Ao trocar o endereço, o destino antigo ainda
recebe quem o trocou.
