# Correções rápidas

O que o atendimento repete todo dia, num botão: sem abrir o terminal, sem conectar na tela e sem
script. Ficam na aba **Diagnóstico** da máquina (ao lado do problema que resolvem) e no robô do
Telegram (`/maquina` › **🔧 Correções rápidas**, ou no fim do diagnóstico).

| Correção | O que faz | Sistemas |
|---|---|---|
| Destravar a impressão | Para o serviço, apaga os arquivos da fila, inicia de novo; no CUPS, religa a impressora que ele tinha desativado. **O que estava na fila se perde** | Windows, Linux, macOS |
| Limpar o cache de DNS | Windows: `ipconfig /flushdns` e `/registerdns`; Linux: systemd-resolved, nscd ou dnsmasq; macOS: `dscacheutil` e mDNSResponder | Windows, Linux, macOS |
| Acertar o relógio | Sincroniza com a fonte de hora **já configurada** (no domínio, o controlador): W32Time, chrony, systemd-timesyncd, `timed` | Windows, Linux, macOS |
| Iniciar serviços essenciais parados | Uma lista fixa (rede, DNS, impressão, hora, firewall, áudio, Wi-Fi...). Só os configurados para iniciar sozinhos: o que o administrador desligou fica desligado | Windows, Linux |
| Reaplicar as políticas de grupo | `gpupdate /target:computer /force` | Windows |
| Reparar o Windows Update | Para o serviço, guarda a pasta `SoftwareDistribution` como `SoftwareDistribution.patchd` (no lugar da vez anterior) e inicia com uma nova. O histórico do Windows Update fica vazio; nenhuma atualização sai | Windows |

## Por que é seguro

- **Catálogo fechado.** O job `correcao` leva só o nome da correção. O agente recusa o que não
  está na lista dele; não há campo para comando, caminho, serviço ou parâmetro. Quem controlasse
  o servidor não ganharia por aqui nada além destas seis ações.
- **Confere o efeito.** O agente só diz que deu certo com o serviço de pé e a fila vazia. Se um
  serviço não para (o Windows Update instalando, por exemplo), nada muda e o que tinha parado
  volta.
- **Uma por vez** por máquina, com validade de 30 minutos: a máquina desligada não faz a correção
  horas depois.
- **Quem pode:** o admin. No robô, com confirmação e o código do autenticador. Na trilha,
  `correcao.pedir`.
- O agente anuncia `correcao-rapida-v1`; ao anterior, o servidor não manda.

O que não está no catálogo continua em Automação › Scripts (com o pacote conferido) ou no
[terminal](terminal.md).

## Teste

A lógica (a ordem, o que fazer quando algo não para ou não volta) tem teste em qualquer sistema,
com serviços de mentira. No CI, o Windows Server roda de verdade as de DNS, serviços, impressão
e Windows Update (`PATCHD_TEST_CORRECOES=1`, que não deve ser usado numa máquina de trabalho).
Não foram testadas de verdade: relógio e política de grupo (pedem domínio), Linux e macOS como
root.
