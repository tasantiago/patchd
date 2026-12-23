# O que quer dizer este erro?

*"Apareceu um 0x0000011b."* O código existe para ajudar, mas só ajuda quem já o conhece. O patchd traz um dicionário em
português com cerca de 350 deles: o que quer dizer, o que a TI faz e o que a própria pessoa pode fazer.

## Onde procurar

| Quem | Como |
|---|---|
| Quem atende, no painel | **Códigos de erro**, no menu, ou a **busca do topo**, em qualquer tela. Vale colar a mensagem inteira |
| Quem lê o resultado de uma tarefa | O link **o que quer dizer?**, ao lado do resultado em Execuções, nas tarefas do computador, nas campanhas e no diagnóstico (a tela azul, por exemplo) |
| Quem está no celular | `/erro 0x0000011b` no [robô do Telegram](telegram.md), com o que dizer à pessoa |
| A própria pessoa | Cola o código ou a mensagem na busca de [Resolver um problema](resolver.md), na Central. Se a TI liberou a correção que resolve, aparece o botão; se não, o chamado já abre com a mensagem |

Todos os perfis do painel veem a página.

## Que códigos ele conhece

Windows, instaladores (MSI), Windows Update, ativação, impressão, VPN, login, certificado e token, programas que fecham,
telas azuis, navegador (`ERR_…`), respostas de sites (`HTTP 503`) e os eventos mais comuns.

O mesmo número quer dizer coisas diferentes em lugares diferentes, e as palavras em volta decidem qual vem primeiro:
*0x0000007e ao imprimir* é um driver de impressora; *tela azul 0x0000007e* é um driver do sistema. O código também vale
escrito de outro jeito: `80070005`, `-2147024891` e `0x80070005` são o mesmo.

O que não está no dicionário não fica sem resposta: o painel diz de que família ele é (*"é um erro do Windows Update"*), e
a Central, no Windows, mostra o que o próprio Windows diz dele.

**Nas tarefas.** O painel conta em quantos computadores o código apareceu nos últimos 30 dias, nas tarefas que falharam:
um só, o problema é daquele computador; quarenta, é do pacote, do servidor ou da rede.

## Acrescentar um código

O dicionário é um arquivo de texto, [`internal/errcode/codigos.txt`](../internal/errcode/codigos.txt), uma linha por código:

```text
código | nome oficial | o que quer dizer | o que a TI faz | o que a pessoa pode fazer
```

- A última coluna vazia vira *"leve o código no chamado"*.
- `$dns`, `$impressao`, `$relogio` ou `$servicos` no fim da coluna da TI é a
  [correção rápida](correcoes-rapidas.md) que resolve.
- `go test ./internal/errcode` confere o formato e compara os nomes do Windows com a lista da Microsoft.

## Privacidade e limites

- Nada é procurado na internet: o dicionário vem dentro do patchd. O que a pessoa cola na Central não sai do computador, a
  não ser no chamado que ela mesma abrir.
- O que se procura no painel vai no endereço da página, e fica no registro de acesso do servidor, como em qualquer busca:
  não cole ali uma senha que tenha aparecido junto com o erro.
- **Dizer o que é não é dizer por quê.** O 1603, por exemplo, só diz que a instalação falhou: a causa está no log. O texto
  diz onde olhar.
- O número pequeno (até 255) não ganha link no resultado das tarefas: no Linux e no macOS ele quer dizer outra coisa.
- Os textos foram escritos para o dia a dia de quem atende, a partir da documentação da Microsoft e do Chromium. Achou um
  que não bate com o que vocês veem? É uma linha no arquivo.
