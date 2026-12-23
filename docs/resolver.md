# Resolver um problema

*"A impressora não imprime." "O sistema não abre." "Sumiu a minha pasta."* Quem atende faz sempre as mesmas
perguntas antes de começar. Na Central, a aba **Resolver um problema** faz essas perguntas ao computador: a pessoa diz
o que não funciona com as palavras dela, ele confere em segundos, diz o que achou e o que fazer, corrige o que a TI
liberou e, se não bastar, deixa o chamado escrito.

Não é uma fila. Funciona com os [pedidos de ajuda](pedir-ajuda.md) do patchd desligados, ao lado do
[ITSM da instituição](itsm.md).

## O que ela confere

| A pessoa escolhe | O computador confere |
|---|---|
| Um site ou sistema não abre | O caminho inteiro: a rede, o nome, a conexão, o certificado do site e a resposta. Compara com a lista de [Sistemas](sistemas.md): *está fora para todo mundo* ou *só não abre daqui* |
| Estou sem internet, ou ela cai | O cabo ou o Wi-Fi (e o sinal), o roteador, os servidores de nomes, o servidor da TI, o relógio |
| O computador está lento, ou travou | O que parou de responder (Windows), quem usa o processador e a memória, há quantos dias ele não reinicia, reinício pendente, disco cheio. O que é do sistema é dito pelo que é: *o antivírus está conferindo os arquivos* |
| A impressora não imprime | O serviço de impressão, a impressora padrão e o que ela avisa, a fila presa, o servidor de impressão, a padrão que grava PDF |
| Uma pasta de rede não abre | Cada pasta mapeada na conta: servidor, permissão, senha trocada, conta bloqueada, letra desligada |
| Minha senha não é aceita | Conta bloqueada ou vencida, senha vencida, relógio errado, fora da rede sem VPN |
| O certificado digital ou o token não funciona | A validade do certificado, se o computador vê o token ou a leitora, se há cartão nela, o relógio |
| Não ouço nada, ou ninguém me ouve | Por onde o som sai e por onde entra, o que está mudo ou baixo demais (o aparelho e, no Windows, cada programa no mixer), microfone proibido nas configurações |
| A câmera não aparece | Se o computador vê a câmera, se ela está desativada ou proibida, e quem a está usando agora |
| Um programa fecha sozinho ou não abre | O que parou de responder agora, o que fechou, travou ou ficou sem memória em 7 dias, versão nova na Central, reinício pendente, disco cheio |

No alto da aba, a pessoa também pode escrever ("o wi-fi cai toda hora"): a busca acha o problema, os guias
[Como fazer](como-fazer.md) e os sistemas que combinam. Colar a mensagem de erro também vale: a Central diz
[o que o código quer dizer](codigos.md), e o chamado já abre com ela.

A resposta tem três partes:

1. **O que explica**, numa frase, com o que fazer. O botão leva ao lugar certo: Impressoras, Reinício, Liberar espaço, a
   atualização do programa.
2. **O que tentar**, em ordem, quando nada explica: a janela anônima do navegador, sair da sessão e entrar de novo.
3. **Não resolveu?** O chamado, já com o que foi visto e tentado.

## Resolver agora

Quando a causa é uma das [correções rápidas](correcoes-rapidas.md) que a TI liberou, aparece o botão **Resolver agora**: o
agente corrige e a Central **confere de novo sozinha**, para dizer se deu certo mesmo.

Em Configuração › Parâmetros › Atendimento, **Correções que a pessoa pode pedir** (`PATCHD_AJUDA_CORRECOES`) vem sem
nenhuma marcada. Podem ser liberadas: destravar a impressão, limpar o cache de DNS, acertar o relógio e religar os serviços
essenciais. As regras (até 4 por hora em cada computador, uma por vez, na trilha como `ajuda.corrigir`) são as de
[pedir-ajuda.md](pedir-ajuda.md). Sem nenhuma, a Central diz o que achou e manda abrir o chamado.

A pasta que está desligada mas responde ganha **Ligar de novo** (Windows): é a própria conta da pessoa que religa, e só uma
letra que ela já tinha.

## O que se resolve com um clique

Isto não depende de a TI liberar nada: é o que a pessoa já pode fazer na conta dela, sem achar o lugar certo.

| Botão | O que faz |
|---|---|
| **Ligar o som**, **Ligar o microfone** | Tira do mudo (o aparelho e os programas silenciados no mixer) e, se o volume está perto de zero, sobe até dar para ouvir. A Central confere de novo |
| **Escolher a saída**, **Abrir as configurações** | Abre a tela do próprio sistema, no lugar certo (Windows e macOS) |
| **Fechar Excel** | O mesmo que o X da janela: o programa ainda pergunta se é para salvar (Windows) |
| **Fechar Excel…** | Só para o que parou de responder, e depois de uma pergunta: o que não foi salvo nele se perde (Windows) |

A Central só fecha programa com janela na tela da própria pessoa. O navegador não ganha botão (ela pode estar aberta nele), nem
o Explorador de Arquivos, que é também a barra de tarefas.

## O chamado já escrito

Com o [ITSM configurado](itsm.md), o botão abre o sistema de vocês, e o texto está pronto para colar:

```text
A impressora não imprime
Conferido no computador em 23/12/2026 09:41:
- [problema] 3 documentos na fila, e o mais antigo espera há 45 minutos
- [ok] A sua impressora padrão, Corredor, não avisa de nenhum problema
Já tentado: Destravar a impressão (não deu certo às 09:42)

Computador: SALA-900001
Patrimônio: 900001
```

Se o formulário aceitar a descrição no endereço, ponha `{resumo}` nela: ele já abre preenchido.

```text
https://chamados.exemplo.local/novo?equipamento={computador}&descricao={resumo}
```

O texto do endereço é cortado perto de 1.500 letras (há servidor que recusa endereço longo); o inteiro fica na tela. Com os
pedidos do patchd ligados, o botão abre o **Pedir ajuda** já escrito.

## Quem vê a aba

Segue o [Meu computador](meu-computador.md): ligado (o de fábrica), a aba existe; desligado, as duas somem. Só os agentes
desta versão em diante.

## Privacidade e segurança

- **Nada do que é conferido vai ao servidor.** Quem confere é a própria Central, com a conta e as permissões da pessoa; a
  rede e a conta são lidas pelo agente daquele computador. O resultado fica na memória, por 2 horas.
- **O endereço digitado** é usado sem o que vem depois do `?`, que pode ter um dado da pessoa, e sem usuário e senha. A
  Central faz o que o navegador faria: uma visita à página, sem conta, sem cookie e pelo proxy configurado.
- **O resumo só sai do computador se a pessoa abrir o chamado.** Com `{resumo}`, ele vai no endereço do ITSM de vocês, e
  fica no registro de acesso dele. O servidor do patchd não o recebe.
- O problema, a correção e a letra vêm de listas fechadas; o formulário só vale vindo da própria página.
- Do token, só a presença: nada do cartão é lido, e nenhum PIN é pedido.
- Do som e da câmera, só o estado (nome do aparelho, volume, mudo, em uso): nada é gravado, e nenhum microfone ou câmera é
  aberto para conferir.
- O que está aberto e o que pesa fica na tela da pessoa. No chamado, só o que explica o problema: quem travou e os três
  que mais usam a memória, sem o título das janelas.

## Limites

- **Proxy que pede a conta, ou que vem de um script** que não respondeu: a Central diz que não dá para conferir daqui, e não
  que o site caiu.
- **Impressora:** o que ela avisa depende do driver; muitas não dizem que estão sem papel.
- **Token:** só no Windows. No Linux e no macOS a linha não aparece.
- **Conta e senha:** quem responde é o controlador de domínio, dentro da rede ou com a VPN.
- **Programa travado e fechar:** só no Windows, onde o sistema diz quem parou de responder. No macOS e no Linux, a Central
  mostra o que pesa.
- **Som no Linux:** pelo PulseAudio ou PipeWire (`pactl` ou `wpctl`). Sem eles, a Central diz que não deu para ler.
- **Permissão do navegador para o microfone e a câmera** é de cada site, e a Central não a vê: a dica do cadeado aparece
  sempre.
- **Programas que fecharam:** no Linux, a Central não vê o registro sem ser administrador, e diz isso.
