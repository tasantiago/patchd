// Teste da Tela remota num navegador de verdade (docs/tela-remota.md), chamado pelo
// TestTelaRemotaDePontaAPonta quando PATCHD_TELA_NAVEGADOR aponta este arquivo:
//
//   PATCHD_TELA_NAVEGADOR=$PWD/scripts/e2e/tela-navegador.js go test ./internal/api -run TestTelaRemotaDePontaAPonta
//
// Precisa do Node e do Playwright com o Chromium. Abre a página da sessão com o cookie do
// admin, confere que a página não tem script (a CSP do painel), espera o vídeo, escolhe o
// botão direito, clica em (100,50) na imagem, aperta Enter e digita "olá". A página tem que
// continuar a mesma depois de cada envio (o servidor responde 204).
const { chromium } = require('playwright');

(async () => {
  const [pageURL, cookie] = process.argv.slice(2);
  if (!pageURL || !cookie) {
    console.error('uso: node tela-navegador.js URL_DA_SESSAO COOKIE');
    process.exit(2);
  }
  const browser = await chromium.launch();
  try {
    const context = await browser.newContext({ viewport: { width: 1400, height: 900 } });
    await context.addCookies([{ name: (pageURL.startsWith('https:') ? '__Host-' : '') + 'patchd_sessao', value: cookie, url: pageURL, secure: pageURL.startsWith('https:') }]);
    const page = await context.newPage();
    const errors = [];
    page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
    page.on('pageerror', (e) => errors.push(String(e)));
    await page.goto(pageURL);
    if (await page.locator('script').count() > 0) throw new Error('a página tem script');
    const img = page.locator('input.tela-img');
    await img.waitFor();
    await page.waitForFunction(() => {
      const el = document.querySelector('input.tela-img');
      return el && el.getBoundingClientRect().width >= 1000;
    }, null, { timeout: 10000 });
    const box = await img.boundingBox();
    if (Math.round(box.width) !== 1280) throw new Error('a imagem não está no tamanho natural: ' + box.width);

    await page.check('input[name=botao][value=direito]');
    await img.click({ position: { x: 100, y: 50 } });
    await page.waitForTimeout(300);
    if (page.url() !== pageURL) throw new Error('o clique tirou o navegador da página: ' + page.url());
    if (!(await page.isChecked('input[name=botao][value=direito]'))) throw new Error('o botão escolhido se perdeu');

    await page.click('button[name=tecla][value=enter]');
    await page.waitForTimeout(300);
    await page.fill('#tl-texto', 'olá');
    await page.click('.tela-texto button');
    await page.waitForTimeout(300);
    if (page.url() !== pageURL) throw new Error('o envio tirou o navegador da página');
    if (errors.length) throw new Error('erros no console: ' + errors.join(' | '));
    await page.screenshot({ path: process.env.PATCHD_TELA_FOTO || '/dev/null' });
    console.log('ok: vídeo, clique (direito em 100,50), Enter e texto pelo Chromium; nenhum erro no console');
  } finally {
    await browser.close();
  }
})().catch((e) => { console.error(e.message || e); process.exit(1); });
