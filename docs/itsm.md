# Com o sistema de chamados da instituição

Quem já tem um ITSM consolidado não precisa de uma segunda fila: dois lugares para pedir ajuda confundem quem usa o
computador e dividem quem atende. O patchd fica ao lado dele, sem competir.

## De fábrica

**Os pedidos de ajuda do patchd vêm desligados**, e desligados não aparecem para ninguém:

| Onde | Desligado |
|---|---|
| Central, para quem usa o computador | sem aba, sem formulário |
| Painel | o menu mostra *Avisos e guias* no lugar de *Pedidos de ajuda*; sem *Abrir pedido* nem *Pedido por telefone* |
| Robô do Telegram | sem `/atendimentos`, `/meus` e `/pedido`; sem o *meu dia* |

O diagnóstico, as correções rápidas, a comparação, a linha do tempo, a lentidão, os avisos, os guias e as impressoras não
dependem deles e continuam.

## Levar a pessoa ao ITSM

Em **Configuração › Parâmetros › Atendimento**:

| Parâmetro | Exemplo |
|---|---|
| `PATCHD_ITSM_NOME` | `Portal da TI` |
| `PATCHD_ITSM_URL` | `https://chamados.exemplo.local/novo` |
| `PATCHD_SUPORTE_TELEFONE` (opcional) | `ramal 1234, das 8h às 18h` |

A Central ganha **Abrir chamado**: um botão que abre o sistema de vocês no navegador e os dados do computador (nome,
patrimônio, local, IP, sistema) para copiar, se pedirem. O patchd não recebe, não guarda e não acompanha o chamado. Sem o
endereço, a Central não mostra nada.

**O telefone só aparece quando o jeito é ligar:** o computador está sem rede, e o ITSM pode não abrir, ou não há ITSM
configurado. Com ele ao alcance, a Central não puxa ligação.

Se o formulário do ITSM aceitar campos no endereço, ele já abre preenchido:

```text
https://chamados.exemplo.local/novo?equipamento={computador}&patrimonio={patrimonio}&usuario={usuario}&descricao={resumo}
```

| Campo | Vira |
|---|---|
| `{computador}`, `{patrimonio}`, `{usuario}` | o nome do computador, o tombo e a conta |
| `{resumo}` | o que a Central conferiu em [Resolver um problema](resolver.md) e os dados do computador, para a descrição. Quem escreve é a Central: o texto não passa pelo servidor do patchd |

Os campos só valem depois do nome do servidor. Confira num computador antes de anunciar.

## Antes do chamado

A aba [Resolver um problema](resolver.md) confere o computador, diz o que achou, corrige o que você liberou e, se não
bastar, deixa o chamado escrito. Quem atende começa de onde a pessoa parou. Não depende dos pedidos do patchd.

## Resumo para o chamado

Na página do computador, **Resumo para o chamado** monta, em texto puro, o que quem recebe o chamado perguntaria: patrimônio,
local, quem está conectado, IP, sistema, modelo, último início, disco cheio, o último diagnóstico (de até 7 dias) e o que mudou
nos últimos 3 dias. Um clique seleciona tudo. No robô, o botão fica em `/maquina`, e um toque copia. Com `{resumo}` no
endereço, o botão do painel já abre o chamado com ele.

O texto tem o nome de quem está conectado e o endereço do computador: cole só no chamado. O perfil leitura não o monta.

## Do chamado para o patchd

Um link com o nome de quem abriu, ou do computador, leva do ITSM à página certa: `/painel/buscar?q=ana.souza`. Veja
[Quem está ligando?](quem-ligou.md).

## Ligar os pedidos do patchd

Só faz sentido onde não há ITSM: [pedir-ajuda.md](pedir-ajuda.md). Com eles ligados, o *Abrir chamado* sai da Central: é um ou
o outro, nunca os dois.
