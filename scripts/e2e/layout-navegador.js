// Conferência de layout com dados extremos (nomes longos sem espaço), chamada pelo
// TestLayoutComNomesLongos quando PATCHD_LAYOUT_NAVEGADOR aponta este arquivo:
//
//   PATCHD_LAYOUT_NAVEGADOR=$PWD/scripts/e2e/layout-navegador.js go test ./internal/api -run TestLayoutComNomesLongos
//
// Precisa do Node e do Playwright com o Chromium. Abre cada página com o cookie do admin, na
// largura de um celular e na de um monitor, e falha se a página inteira rolar de lado (o
// conteúdo largo deve rolar dentro da própria tabela) ou se houver erro no console.
const { chromium } = require('playwright');

// open abre uma página; "POST /caminho" é a que só aparece por um botão (a senha que se mostra uma vez).
async function open(page, base, p) {
  if (!p.startsWith('POST ')) return page.goto(base + p);
  await page.goto(base + '/painel/parque');
  const [res] = await Promise.all([page.waitForNavigation(), page.evaluate((action) => {
    const f = document.createElement('form');
    f.method = 'post';
    f.action = action;
    document.body.append(f);
    f.submit();
  }, p.slice(5))]);
  return res;
}

(async () => {
  const [base, cookie, ...paths] = process.argv.slice(2);
  if (!base || !cookie || paths.length === 0) {
    console.error('uso: node layout-navegador.js URL_BASE COOKIE CAMINHO...');
    process.exit(2);
  }
  const browser = await chromium.launch();
  const problems = [];
  try {
    for (const width of [390, 1280]) {
      const context = await browser.newContext({ viewport: { width, height: 900 } });
      await context.addCookies([{ name: (base.startsWith('https:') ? '__Host-' : '') + 'patchd_sessao', value: cookie, url: base, secure: base.startsWith('https:') }]);
      const page = await context.newPage();
      const errors = [];
      page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
      page.on('pageerror', (e) => errors.push(String(e)));
      for (const p of paths) {
        const res = await open(page, base, p);
        if (!res || res.status() >= 400) { problems.push(`${width}px ${p}: HTTP ${res && res.status()}`); continue; }
        if (p === '/painel/') {
          // Navegação sem JavaScript, inclusive em frente à busca e aos botões da página.
          const sidebar = page.locator('.lado');
          if (width === 390 && await sidebar.isVisible()) problems.push('a gaveta fechada ainda é acessível pelo Tab');
          await page.locator('.hamb').click();
          if (width === 390) {
            await sidebar.waitFor({ state: 'visible' });
          } else {
            // Recolhido, o menu sinaliza pendências no ícone. Ao expandir, cada
            // contador precisa ter nome e destino próprios.
            const updates = sidebar.locator('a[title="Atualizações"]');
            const marked = await updates.evaluate(link => {
              const dot = getComputedStyle(link, '::after');
              return dot.content !== 'none' && parseFloat(dot.width) > 0 && parseFloat(dot.height) > 0;
            });
            if (!marked) problems.push('faltou o indicador de atualizações no menu recolhido');
            await page.locator('.hamb').click();
          }
          const separated = await sidebar.locator('.nav-pendencias a').evaluateAll(links => {
            if (links.length !== 2) return false;
            const [sources, installers] = links;
            if (!sources.href.includes('aba=fontes') || !installers.href.includes('instalador=pendentes')) return false;
            const [a, b] = links.map(link => link.querySelector('.cont').getBoundingClientRect());
            return a.height > 0 && b.height > 0 && a.bottom <= b.top && links.every(link => link.scrollWidth <= link.clientWidth);
          });
          if (!separated) problems.push(width + 'px: contadores de atualizações sem destino, ocultos ou sobrepostos');
          if (width === 390) {
            await page.locator('.fechar-menu').click();
            await sidebar.waitFor({ state: 'hidden' });
          }
          await page.locator('.dash-personalizar summary').click();
          await page.locator('.dash-personalizar form').waitFor({ state: 'visible' });
          await page.locator('.page-guide summary').click();
          if (await page.locator('.dash-personalizar form').isVisible()) problems.push('o seletor de gráficos cobriu a ajuda');
          await page.locator('.conta summary').click();
          if (await page.locator('.page-guide-body').isVisible()) problems.push('a ajuda cobriu a conta');
          await page.locator('.conta summary').click();
        }
        // As partes recolhidas também: é onde ficam os formulários menos usados.
        await page.evaluate(() => { for (const d of document.querySelectorAll('main details')) d.open = true; });
        const over = await page.evaluate(() => {
          const d = document.documentElement;
          if (d.scrollWidth <= d.clientWidth + 1) return null;
          // O elemento mais largo que estoura, para a mensagem.
          let worst = null;
          for (const el of document.body.querySelectorAll('*')) {
            const r = el.getBoundingClientRect();
            if (r.right > d.clientWidth + 1 && (!worst || r.width > worst.w)) {
              worst = { w: Math.round(r.width), tag: el.tagName.toLowerCase(), cls: el.className, text: (el.textContent || '').slice(0, 40) };
            }
          }
          return { scroll: d.scrollWidth, client: d.clientWidth, worst };
        });
        if (over) problems.push(`${width}px ${p}: a página rola de lado (${over.scroll} > ${over.client}); mais largo: ${JSON.stringify(over.worst)}`);
      }
      if (errors.length) problems.push(`${width}px: erros no console: ${errors.join(' | ')}`);
      await context.close();
    }
  } finally {
    await browser.close();
  }
  if (problems.length) {
    console.error(problems.join('\n'));
    process.exit(1);
  }
  console.log(`ok: ${paths.length} página(s), 390 e 1280 px, sem rolagem lateral nem erro no console`);
})().catch((e) => { console.error(e); process.exit(1); });
