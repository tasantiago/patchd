# Para quem mexe neste repositório com o Claude Code

O que a equipe já pediu mais de uma vez. O plano está no `PLANO.md`; os requisitos, em `docs/requisitos.md`.

- **Não gerar falso positivo de antivírus.** Vale para tudo o que roda nos computadores: nada de montar ou alterar executável na máquina, PowerShell
  em base64 ou com a política em *Bypass*, ferramentas como o PsExec. O instalador é o do próprio sistema. As regras e o jeito de conferir estão em
  `docs/antivirus.md`; o teste é o `internal/semvirus`.
- Nenhum nome, domínio, endereço ou matrícula real de uma instituição no código ou nos guias: use os fictícios que já estão aqui
  (`EXEMPLO\ana.souza`, `patchd.exemplo.local`, `192.0.2.x`).
- Nada vai direto para o `main`: PR com o CI verde. Sem force push.
- Não diga que um teste passou sem o ter rodado.
