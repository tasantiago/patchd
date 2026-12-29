# Os certificados do Secure Boot

O Secure Boot só deixa iniciar o que foi assinado por alguém em quem a placa confia. Essa confiança está em certificados da Microsoft gravados na placa, e os de 2011
**venceram em 2026**:

| Certificado de 2011 | Venceu em | Para que serve | O novo |
|---|---|---|---|
| Microsoft Corporation UEFI CA 2011 | 27/06/2026 | outros sistemas (Linux) e placas de expansão | Microsoft UEFI CA 2023 |
| Microsoft Windows Production PCA 2011 | 19/10/2026 | a partida do Windows | Windows UEFI CA 2023 |

**O que acontece com quem ficou para trás.** Segundo a Microsoft, o computador continua ligando e recebendo as atualizações comuns do Windows. O que ele perde são as
correções da própria partida, e com elas a proteção contra o que vier daqui para a frente. Não é uma urgência de parar tudo. É uma lista para zerar.

## Onde ver

**Computadores › Controle da BIOS › Certificados do Secure Boot** (`/painel/bios/certificados`), por modelo, com a planilha. A aba **BIOS** de cada computador tem a
mesma linha no resumo.

| Situação | Quer dizer | O que fazer |
|---|---|---|
| **A troca falhou** | o Windows tentou e anotou um erro | quase sempre, a BIOS mais nova do fabricante, e depois reiniciar |
| **Só os de 2011** | o Windows ainda não começou | manter o Windows atualizado, ou ligar a política abaixo |
| **A caminho** | começou, e falta terminar | reiniciar |
| **Com os de 2023** | pronto | nada |
| **Secure Boot desligado** | os certificados não contam | decidir se deve ser ligado, computador por computador |
| **Não se sabe** | o agente, ou o Windows, é anterior a esta leitura | atualizar os dois |

Um modelo em que uns já estão com os de 2023 e outros não anda: falta tempo ou reinício. Um modelo em que **nenhum** passou, e aparecem falhas, pede a BIOS nova: veja em
[bios-versoes.md](bios-versoes.md).

## Quem troca

O Windows, sozinho, aos poucos. Para não esperar, a Microsoft tem a política de grupo **Enable Secure Boot certificate deployment** (Configuração do Computador › Modelos
Administrativos › Componentes do Windows › Secure Boot). Antes de ligá-la no parque:

1. Escolha **um computador de cada modelo** e atualize a BIOS dele.
2. Tenha a **chave do BitLocker** à mão: mexer nas chaves da partida pode fazer o Windows pedi-la.
3. Ligue a política nele, reinicie duas vezes e veja a situação mudar aqui.
4. Depois, um grupo por vez.

O patchd **não liga essa política nem mexe nos certificados**: numa placa com defeito no firmware, o estrago não se desfaz de longe. Ele mostra onde está cada um.

## O pen drive de instalação

A mídia do Windows também é assinada. Onde o certificado de 2011 já foi **proibido** (é um passo à parte, que a casa escolhe dar), um pen drive feito antes não inicia. Se
um computador recusar o pen drive por causa do Secure Boot, refaça-o com a mídia atual da Microsoft; não desligue o Secure Boot.

## Por dentro

- **Windows**: o agente lê o que o próprio Windows anota em `HKLM\SYSTEM\CurrentControlSet\Control\SecureBoot\Servicing`: `UEFICA2023Status` (`NotStarted`, `InProgress`,
  `Updated`) e `UEFICA2023Error`.
- **Linux**: ele lê a lista de certificados da placa (`db`, em `/sys/firmware/efi/efivars`) e procura o *Microsoft UEFI CA 2023*, que assina a partida das distribuições. Uma
  placa com chaves próprias fica em *Não se sabe*.
- Só leitura, com o inventário. O código está em `internal/secureboot`.
- Conferido em 29/12/2026 num Windows Server 2025 e num Windows 11 (as entradas do Registro, uma delas com a troca recusada, `0x80071149`) e num Ubuntu 24.04 (a `db` da placa).
  Eram máquinas virtuais: numa placa de verdade, ainda não.

**Fontes**: [validade dos certificados](https://support.microsoft.com/help/5036210), [quando eles vencem](https://support.microsoft.com/help/5079373),
[as chaves do Registro](https://support.microsoft.com/help/5068202), [guia de problemas](https://support.microsoft.com/help/5085046) e
[a mídia de instalação](https://support.microsoft.com/help/5053484).
