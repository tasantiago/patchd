// PATCHD_CENTRAL_NAVEGADOR=$PWD/scripts/e2e/central-navegador.js go test ./internal/userapp -run TestLayoutDaCentralNoNavegador -count=1 -v
// Requer Node e Playwright com Chromium. O Go entrega as respostas dos handlers
// pela entrada padrão. A aba de teste fica offline durante toda a conferência.
const { readFileSync } = require('node:fs');
const { chromium } = require('playwright');
const { pages, css, dark } = JSON.parse(readFileSync(0, 'utf8'));

function check({ tab, scheme }) {
  const errors = [];
  const current = document.querySelector('.lado [aria-current="page"]');
  if (!current || new URL(current.href, 'http://localhost/').searchParams.get('aba') !== tab) {
    errors.push('aba ativa incorreta');
  }
  if (!document.querySelector('main')?.innerText.trim()) errors.push('conteúdo vazio');
  for (const link of document.querySelectorAll('a[href^="#"]')) {
    if (!document.getElementById(link.hash.slice(1))) errors.push(`atalho sem destino: ${link.hash}`);
  }
  const root = document.documentElement;
  if ((getComputedStyle(root).colorScheme === 'dark') !== (scheme === 'dark')) errors.push('tema incorreto');
  if (root.scrollWidth > root.clientWidth + 1) errors.push(`largura ${root.scrollWidth} > ${root.clientWidth}`);
  for (const el of document.querySelectorAll('main button,main a,main input,main select,main textarea,.esp-mais summary')) {
    const box = el.getBoundingClientRect();
    if (!box.width || !box.height || getComputedStyle(el).visibility === 'hidden') continue;
    if (box.left < -1 || box.right > innerWidth + 1 || (el.matches('button,a,summary') && el.scrollWidth > el.clientWidth + 1)) {
      errors.push(`controle cortado: ${el.tagName} ${el.innerText.slice(0, 40)}`);
    }
    if (el.matches('input,select,textarea') && !el.labels?.length && !el.ariaLabel && !el.hasAttribute('aria-labelledby') && !el.title) {
      errors.push(`campo sem rótulo: ${el.name}`);
    }
  }
  return errors;
}

async function espaco(page, scheme, confirmar) {
  const esvaziar = page.locator('form[method="post"] button[name="acao"][value="lixeira"]');
  if (await esvaziar.count() !== Number(confirmar)) return ['confirmação da Lixeira incorreta'];
  if (confirmar) return [];

  const listas = ['.esp-arquivos', '.esp-pastas'].map(sel => page.locator(sel));
  for (const lista of listas) {
    if (await lista.locator('li:visible').count() !== 5) return ['esperava cinco itens na lista inicial'];
    await lista.locator('details.esp-mais > summary').click();
    if (await lista.locator('li:visible').count() !== 8) return ['a lista não mostrou todos os itens'];
  }
  const name = page.locator('.esp-completo').first();
  await name.locator('summary').press('Enter');
  const issues = await page.evaluate(check, { tab: 'espaco', scheme });
  if (!await name.locator(':scope > strong').isVisible()) issues.push('o nome completo não foi exibido');
  await name.locator('summary').click();
  const abrir = page.locator('.esp-arquivos button[name="acao"][value="abrir"]');
  const ok = await abrir.evaluateAll(buttons => buttons.length === 8 && buttons.every((b, n) =>
    b.ariaLabel?.startsWith('Abrir a pasta de ') && b.form.method === 'post' && new FormData(b.form).get('n') === String(n)));
  if (!ok) issues.push('ação de abrir a pasta sem rótulo ou com índice incorreto');
  for (const lista of listas) {
    await lista.locator('details.esp-mais > summary').click();
    if (await lista.locator('li:visible').count() !== 5) issues.push('a lista não recolheu');
  }
  return issues;
}

async function menu(page, mobile) {
  const sidebar = page.locator('.lado');
  const open = await sidebar.evaluate(el => el.offsetWidth);
  await page.locator('.hamb').click();
  if (mobile) {
    await page.locator('.lado a.ativo').waitFor({ state: 'visible' });
    await page.keyboard.press('Tab');
    if (!await sidebar.evaluate(el => el.contains(document.activeElement))) throw new Error('foco fora do menu aberto');
    await page.locator('.fechar-menu').click();
    await sidebar.waitFor({ state: 'hidden' });
  } else {
    await page.waitForFunction(w => document.querySelector('.lado').offsetWidth < w, open);
    await page.locator('.hamb').click();
  }
  await page.waitForFunction(() => !document.querySelector('#menu').checked);
}

(async () => {
  const browser = await chromium.launch();
  const problems = [];
  try {
    for (const width of [320, 390, 1280]) {
      for (const scheme of ['light', 'dark']) {
        const page = await browser.newPage({ viewport: { width, height: 900 }, colorScheme: scheme, offline: true, reducedMotion: 'reduce' });
        page.setDefaultTimeout(5000);
        page.on('pageerror', e => problems.push(e.message));
        page.on('console', m => { if (m.type() === 'error') problems.push(m.text()); });
        for (const [key, html] of Object.entries(pages)) {
          // Mantém o media da folha escura e evita pedidos de rede até no modo claro.
          await page.setContent(html.replace(/<link rel="stylesheet" href="[^"]+\/(estilo|escuro)\.css"([^>]*)>/g,
            (_, name, media) => `<style${media}>${name === 'escuro' ? dark : css}</style>`));
          const issues = await page.evaluate(check, { tab: key.split('&')[0], scheme });
          if (key.startsWith('espaco')) issues.push(...await espaco(page, scheme, key.includes('confirmar=lixeira')));
          for (const issue of issues) problems.push(`${width}px ${scheme} ${key}: ${issue}`);
          if (key === 'atualizacoes') await menu(page, width <= 960);
        }
        await page.close();
      }
    }
  } finally {
    await browser.close();
  }
  if (problems.length) throw new Error(problems.join('\n'));
  console.log(`ok: ${Object.keys(pages).length} telas da Central, 320, 390 e 1280 px, temas claro e escuro`);
})().catch(err => { console.error(err); process.exit(1); });
