package jobs

// TypeDiagnose (docs/diagnostico.md): o agente lê o que costuma explicar um chamado (rede, DNS,
// relógio, domínio, serviços, impressão, erros recentes, quedas, saúde do disco) e devolve em
// JobResult.Diagnosis. Só leitura e sem parâmetros: o que é lido é fixo no agente.
const TypeDiagnose = "diagnostico"
