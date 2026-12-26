# Provisionamento de computadores

Formatar um computador envolve muita coisa que hoje mora na cabeça de quem faz: qual imagem ele leva, com que nome volta para a rede, para qual
setor vai, se alguém já guardou os arquivos. **Gerenciar › Provisionamento** põe isso numa **ficha** por computador, que vai do pedido à entrega.

**O patchd não apaga disco nenhum, nem à distância nem sozinho.** Quem formata é o técnico, na frente do computador, com o instalador do Windows
ou do Linux, ou com a ferramenta que vocês já usam (Clonezilla, FOG, WDS). O patchd diz o que instalar e para onde vai, e guarda a história.

## 1. As imagens

**Provisionamento › Imagens de instalação** é a lista do que vocês usam para instalar: a ISO do Windows, a do Ubuntu, a imagem pronta do
Clonezilla. Quem cadastra é o administrador; todos veem.

| Campo | Para quê |
|---|---|
| **Nome** | Como ela aparece para escolher na ficha. Não se repete |
| **Sistema** e **Instalador** | Windows ou Linux, e de que família é o instalador. *Outra ferramenta* serve para a imagem pronta |
| **Versão** e **Edição** | "25H2", "Windows 11 Pro" |
| **Onde está o arquivo** | O caminho na rede, o endereço ou a gaveta do pen drive. O arquivo não é enviado ao patchd |
| **SHA-256** | Opcional: para o técnico conferir que o arquivo é o certo |
| **Observações** | O que ela já traz e o que falta fazer depois. Nada de senhas |

A imagem que deixou de ser usada não se apaga: desmarque **Em uso**. Ela some das escolhas e continua nas fichas antigas.

## 2. Preparar um computador

Em **Provisionamento**, escreva o **tombo**, o **número de série** ou o **nome**. O patchd procura no parque e no patrimônio, e preenche o que já
sabe: a série, o setor, a sala, o prédio, quem usa.

- **A imagem** vem sugerida: a última que aquele setor recebeu; se o setor nunca recebeu nenhuma, a mais usada do sistema que o computador tem.
- **O nome na rede** também: o computador do parque fica com o que já tem; o novo ganha um no costume da casa. Se o parque é `PC-041200`,
  `PC-041201`…, o tombo 50300 vira `PC-050300`. Tudo pode ser trocado antes de gravar.
- **Já tem ficha aberta?** A busca leva a ela. Um computador só está numa ficha aberta por vez, e um nome não vai para dois ao mesmo tempo.
- **O computador novo**, que não está em lugar nenhum, entra com o tombo e a série da etiqueta.

A **série** é o que faz o patchd reconhecer o computador depois de formatado, porque é o que não muda. Há fabricantes que gravam ali um texto igual
em todos ("Default string", "To be filled by O.E.M."): esse não serve, e o patchd avisa. Sem a série, o nome na rede precisa ter o tombo.

Se o computador já está em uso, a ficha lembra da folha [Antes de formatar](antes-de-formatar.md): o que só existe nele e se perderia.

## 3. A ficha

Mostra o computador, o que ele vai ser, a imagem e a **história**: quem abriu, quem mudou o quê, e quando. Enquanto ninguém autorizou a
formatação, dá para alterar tudo. **Cancelar** pede o porquê e libera o computador para outra ficha.

As fichas não entram na limpeza automática do banco: são a memória do que foi feito em cada equipamento.

## Quem pode

| | Leitura | Atendimento | Administrador |
|---|---|---|---|
| Ver as fichas e as imagens | sim | sim | sim |
| Abrir, alterar e cancelar uma ficha | não | sim | sim |
| Cadastrar e alterar imagens | não | não | sim |

Tudo fica no Histórico de alterações: `provisionamento.imagem`, `provisionamento.preparar`, `provisionamento.alterar`, `provisionamento.cancelar`.
