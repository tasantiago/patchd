# O antivírus e o patchd

O agente é uma ferramenta de administração: roda como SYSTEM, instala programas, executa comandos da TI. É também o que muito vírus faz. Esta
página diz o que fazer quando um antivírus desconfia dele, e o que o projeto evita para isso não acontecer.

## O antivírus acusou. E agora?

1. **Não restaure ainda.** Compare o SHA-256 do arquivo que ele segurou com o do publicado:

   | Arquivo | Onde está o SHA-256 certo |
   |---|---|
   | `patchd-agent.exe` | no servidor, em `releases/VERSÃO/manifest.json`, assinado |
   | `patchd-app.exe` (a Central) | no fim do `deploy/agente.sh`, e em `dist/SHA256SUMS` |

   No computador: `Get-FileHash "C:\Program Files\patchd\patchd-agent.exe"`.
2. **É igual**: alarme falso. Libere a pasta (abaixo), restaure o arquivo e mande a amostra ao fabricante como falso positivo: ele corrige para
   todos.
3. **É diferente**: não é o nosso arquivo. [Isole o computador](isolar.md) e trate como incidente.

Restaurado o arquivo, o serviço põe a Central de volta sozinho, na próxima partida.

## O que liberar

- **A pasta `C:\Program Files\patchd\`.** É a exceção mais estável: só os administradores e o SYSTEM escrevem nela, e o hash muda a cada versão.
- Os arquivos são iguais em todos os computadores da mesma versão: nada é montado nem alterado na máquina.
- O agente não tem assinatura digital de empresa. Com um certificado de assinatura de código, o alarme falso fica bem mais raro.

## O que o projeto evita

Vale para tudo o que roda nos computadores. O teste `internal/semvirus` lê os textos do código que entra no agente e na Central do Windows e
falha se algum destes voltar.

| Não se faz | Por quê | Como se faz |
|---|---|---|
| Montar ou alterar um executável no computador | É o que um *dropper* faz. Em novembro de 2026, o Apex One pôs a Central em quarentena por isso (`Troj.Win32.TRX.XXPE50FFF111`) | O arquivo sai pronto do build |
| Comando do PowerShell em base64, ou com a política em *Bypass* | É a linha de comando da maioria dos ataques | O texto vai às claras, e a política é `RemoteSigned`, que roda o que o agente gravou |
| Escrever no executável as palavras que o próprio agente procura | Um programa com a lista dos truques dentro parece o truque | A lista vai pelo resumo (SHA-256) de cada palavra |
| Ferramentas de invasão conhecidas, mesmo as legítimas, como o PsExec | O antivírus acusa a ferramenta | O que o Windows já tem |
| Escrever na memória de outro programa, escutar o teclado, mexer no antivírus | Não há motivo de suporte que justifique | — |

## O que foi medido

Em 25/12/2026, os executáveis do Windows (AMD64 e ARM64), antes e depois das mudanças desta página:

| Motor | Antes | Depois |
|---|---|---|
| Microsoft Defender, assinaturas de 24/12/2026 | nada | DEFENDER_DEPOIS |
| Regras públicas YARA (YARA Forge completo, 11.873 regras) | uma: a do ataque EternalRomance, que casava com palavras comuns e com o nome de um compartilhamento | YARA_DEPOIS |
| Regras do `signature-base` | nada | YARA_DEPOIS |
| ClamAV | CLAM_ANTES | CLAM_DEPOIS |

**O Apex One não foi testado**: só a instituição tem um. Antes de publicar uma versão para todos, publique para um grupo pequeno e olhe a console
dele no dia seguinte.

A Tela remota, o terminal e os scripts são recursos de acesso remoto, e um antivírus rigoroso pode apontá-los pelo que fazem. Onde não forem
usados, o serviço aceita `-no-screen` e `-no-terminal` ([operacao.md](operacao.md)).
