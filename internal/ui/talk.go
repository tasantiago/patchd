package ui

// TalkCSS: a conversa entre o técnico e quem está no computador (docs/conversa.md), igual no painel e na Central. A lista é uma página dentro da página: ela se
// renova sozinha, e o que a pessoa está escrevendo, fora dela, não se perde. De baixo para cima (column-reverse): o navegador a abre na última mensagem.
const TalkCSS = `
.papo-quadro{display:block;width:100%;height:min(26rem,60vh);border:1px solid var(--borda);border-radius:var(--raio);background:#fff}
.papo-corpo{margin:0;height:100vh;display:flex;flex-direction:column;background:#fff;color:var(--texto)}
.papo-estado{flex:none;margin:0;padding:.5rem .9rem;border-bottom:1px solid var(--borda);background:#f7f8fa;color:#4f5a6b;font-size:.85rem}
.papo-estado.ok{background:#eaf6f0;color:#1f6b47}.papo-estado.atencao{background:#fff8e6;color:#7a4b00}
.papo-rolo{flex:1 1 auto;min-height:0;overflow-y:auto;display:flex;flex-direction:column-reverse}
.papo{list-style:none;margin:0;padding:.9rem;display:grid;gap:.5rem}
.papo li{justify-self:start;max-width:85%;padding:.5rem .8rem;border:1px solid var(--borda);border-radius:12px 12px 12px 3px;background:#f7f8fa;white-space:pre-line;overflow-wrap:anywhere}
.papo li.eu{justify-self:end;border-color:#c7dbfc;background:#eef5ff;border-radius:12px 12px 3px}
.papo li.aviso-papo{justify-self:center;max-width:95%;border-style:dashed;border-radius:8px;background:none;color:#4f5a6b;font-size:.88rem;text-align:center}
.papo li small{display:block;color:#5b6472;font-size:.78rem}
.papo-escreve{display:flex;gap:.5rem;align-items:center;margin:.7rem 0;flex-wrap:wrap}.papo-escreve input{flex:1 1 16rem;min-width:0}
.papo-fim{display:flex;gap:.6rem;flex-wrap:wrap;align-items:center;margin:.8rem 0}.papo-fim form{margin:0}
`
