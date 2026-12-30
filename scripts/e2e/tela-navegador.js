// Teste da Tela remota num navegador de verdade (docs/tela-remota.md), chamado pelo
// TestTelaRemotaDePontaAPonta quando PATCHD_TELA_NAVEGADOR aponta este arquivo:
//
//   PATCHD_TELA_NAVEGADOR=$PWD/scripts/e2e/tela-navegador.js go test ./internal/api -run TestTelaRemotaDePontaAPonta
//
// Precisa do Node e do Playwright com o Chromium. Abre a página da sessão com o cookie do
// admin, confere que a página não tem script (a CSP do painel), espera o vídeo, escolhe o
// botão direito, clica em (100,50) na imagem, aperta Enter e digita "olá". A página tem que
// continuar a mesma depois de cada envio (o servidor responde 204). Por fim, a senha do administrador:
// coberta, sem estar no HTML; exibida com um clique; coberta de novo; e digitada na máquina.
// Enquanto a senha está à mostra, a conta é ligada no computador (o teste faz a parte do agente).
const { chromium } = require('playwright');

(async () => {
  const [pageURL, cookie, password] = process.argv.slice(2);
  if (!pageURL || !cookie || !password) {
    console.error('uso: node tela-navegador.js URL_DA_SESSAO COOKIE SENHA');
    process.exit(2);
  }
  const browser = await chromium.launch();
  try {
    const context = await browser.newContext({ viewport: { width: 1400, height: 900 },
      deviceScaleFactor: process.env.PATCHD_TELA_FOTO ? 2 : 1, colorScheme: process.env.PATCHD_TELA_ESCURO ? 'dark' : 'light' });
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

    const foto = async (nome) => { if (process.env.PATCHD_TELA_FOTO) await page.screenshot({ path: process.env.PATCHD_TELA_FOTO.replace('.png', '-' + nome + '.png') }); };
    const quadro = page.frameLocator('iframe.tela-senha');
    const coberta = quadro.locator('button.tela-senha-coberta');
    await coberta.waitFor();
    if ((await quadro.locator('html').innerHTML()).includes(password)) throw new Error('a senha coberta está no HTML');
    if (!(await coberta.locator('span').evaluate((e) => getComputedStyle(e).filter)).includes('blur')) throw new Error('o campo não está borrado');
    // Tudo tem de caber no quadro, sem barra de rolagem.
    const cabe = async (quando) => {
      const [conteudo, altura] = await quadro.locator('body').evaluate(() => [document.documentElement.scrollHeight, innerHeight]);
      if (conteudo > altura) throw new Error(quando + ': o quadro da senha não cabe (' + conteudo + ' em ' + altura + ')');
    };
    await cabe('coberta');
    await page.evaluate(() => scrollTo(0, 0));
    await foto('coberta');
    const video = await img.evaluate((e) => { e.dataset.mesmo = '1'; return e.src; });
    await coberta.click();
    await quadro.locator('.tela-senha-valor').waitFor();
    if (await quadro.locator('.tela-senha-valor').innerText() !== password) throw new Error('a senha exibida não é a guardada');
    const conta = quadro.frameLocator('iframe.tela-senha-estado');
    await conta.getByText('Ligando a conta no computador').waitFor();
    await cabe('ligando a conta');
    await foto('ligando');
    await conta.getByText('Conta ligada').waitFor();
    if (await quadro.locator('.tela-senha-valor').innerText() !== password) throw new Error('a senha sumiu enquanto a conta era ligada');
    await cabe('exibida');
    await foto('exibida');
    if (page.url() !== pageURL || await img.getAttribute('data-mesmo') !== '1' || !video) throw new Error('exibir a senha recarregou a tela da máquina');
    await quadro.getByRole('link', { name: 'Esconder' }).click();
    await coberta.waitFor();
    await quadro.getByRole('button', { name: 'Digitar na máquina' }).click();
    await quadro.getByText('Digitada onde está o cursor').waitFor();
    if ((await quadro.locator('html').innerHTML()).includes(password)) throw new Error('digitar mostrou a senha');
    await cabe('digitada');
    await foto('digitada');

    if (errors.length) throw new Error('erros no console: ' + errors.join(' | '));
    console.log('ok: vídeo, clique (direito em 100,50), Enter, texto e a senha do administrador (exibida e digitada) pelo Chromium; nenhum erro no console');
  } finally {
    await browser.close();
  }
})().catch((e) => { console.error(e.message || e); process.exit(1); });
