// Conferência de acessibilidade do painel, com checagens próprias (sem biblioteca de fora: o
// painel não usa CDN), chamada pelo TestAcessibilidadeDoPainel quando PATCHD_ACESSIBILIDADE_NAVEGADOR
// aponta este arquivo:
//
//   PATCHD_ACESSIBILIDADE_NAVEGADOR=$PWD/scripts/e2e/acessibilidade-navegador.js go test ./internal/api -run TestAcessibilidadeDoPainel
//
// Em cada página, nos temas claro e escuro: a página tem lang; todo campo de formulário visível
// tem nome acessível (label, aria-label, aria-labelledby ou title); todo botão e link tem texto;
// toda imagem tem texto alternativo; o texto tem contraste de pelo menos 4,5:1 (3:1 no texto
// grande); e, navegando com Tab, o elemento em foco tem um indicador visível.
const { chromium } = require('playwright');

const check = () => {
  const out = [];
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    const st = getComputedStyle(el);
    return r.width > 0 && r.height > 0 && st.visibility !== 'hidden' && st.display !== 'none';
  };
  const desc = (el) => {
    const id = el.id ? '#' + el.id : '';
    const cls = typeof el.className === 'string' && el.className ? '.' + el.className.split(' ')[0] : '';
    const name = el.getAttribute('name') ? `[name=${el.getAttribute('name')}]` : '';
    return el.tagName.toLowerCase() + id + cls + name;
  };
  const labelled = (el) => {
    if ((el.getAttribute('aria-label') || '').trim() || (el.getAttribute('title') || '').trim()) return true;
    const lb = el.getAttribute('aria-labelledby');
    if (lb && lb.split(/\s+/).some((i) => (document.getElementById(i)?.textContent || '').trim())) return true;
    if (el.labels && [...el.labels].some((l) => l.textContent.trim())) return true;
    return false;
  };
  if (!document.documentElement.lang) out.push('a página não tem lang');
  for (const el of document.querySelectorAll('input, select, textarea')) {
    const type = (el.getAttribute('type') || '').toLowerCase();
    if (['hidden', 'submit', 'button', 'reset', 'image'].includes(type) || !visible(el)) continue;
    if (!labelled(el)) out.push('campo sem rótulo: ' + desc(el));
  }
  for (const el of document.querySelectorAll('button, a[href], input[type=submit], input[type=button], input[type=image]')) {
    if (!visible(el)) continue;
    const text = (el.textContent || '').trim() || (el.getAttribute('aria-label') || '').trim() || (el.getAttribute('title') || '').trim() ||
      (el.getAttribute('value') || '').trim() || (el.getAttribute('alt') || '').trim() ||
      [...el.querySelectorAll('img[alt], svg[aria-label]')].map((i) => i.getAttribute('alt') || i.getAttribute('aria-label')).join('').trim();
    if (!text) out.push('botão ou link sem texto: ' + desc(el));
  }
  for (const el of document.querySelectorAll('img')) {
    if (visible(el) && !el.hasAttribute('alt')) out.push('imagem sem alt: ' + desc(el));
  }
  // Contraste: cor do texto contra o primeiro fundo opaco acima dele.
  const rgb = (s) => { const m = s.match(/[\d.]+/g); return m ? m.map(Number) : [0, 0, 0, 1]; };
  const lum = ([r, g, b]) => {
    const f = (c) => { c /= 255; return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4; };
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
  };
  const bgOf = (el) => {
    for (let e = el; e; e = e.parentElement) {
      const c = rgb(getComputedStyle(e).backgroundColor);
      if (getComputedStyle(e).backgroundImage !== 'none') return null; // fundo com imagem ou degradê: não dá para medir
      if ((c[3] ?? 1) >= 0.99) return c;
    }
    return [255, 255, 255, 1];
  };
  const seen = new Set();
  for (const el of document.querySelectorAll('body *')) {
    const own = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
    if (!own || !visible(el) || el.closest('[aria-hidden="true"]')) continue; // o decorativo, escondido do leitor de tela
    const st = getComputedStyle(el);
    if (st.opacity === '0') continue;
    const fg = rgb(st.color), bg = bgOf(el);
    if (!bg) continue;
    const a = fg[3] ?? 1;
    const mix = [0, 1, 2].map((i) => fg[i] * a + bg[i] * (1 - a));
    const l1 = lum(mix), l2 = lum(bg);
    const ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
    const size = parseFloat(st.fontSize), bold = parseInt(st.fontWeight, 10) >= 700;
    const need = size >= 24 || (bold && size >= 18.66) ? 3 : 4.5;
    if (ratio < need) {
      const key = desc(el) + ' ' + st.color + ' sobre ' + `rgb(${bg.slice(0, 3).join(', ')})`;
      if (!seen.has(key)) { seen.add(key); out.push(`contraste ${ratio.toFixed(2)} < ${need}: ${key} "${el.textContent.trim().slice(0, 30)}"`); }
    }
  }
  return out;
};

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
    console.error('uso: node acessibilidade-navegador.js URL_BASE COOKIE CAMINHO...');
    process.exit(2);
  }
  const browser = await chromium.launch();
  const problems = new Map(); // problema → páginas
  try {
    for (const scheme of ['light', 'dark']) {
      const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, colorScheme: scheme });
      await context.addCookies([{ name: (base.startsWith('https:') ? '__Host-' : '') + 'patchd_sessao', value: cookie, url: base, secure: base.startsWith('https:') }]);
      const page = await context.newPage();
      for (const p of paths) {
        await open(page, base, p);
        const found = await page.evaluate(check);
        // Foco visível: os primeiros 15 elementos pelo Tab.
        await page.locator('body').focus().catch(() => {});
        for (let i = 0; i < 15; i++) {
          await page.keyboard.press('Tab');
          const f = await page.evaluate(() => {
            const el = document.activeElement;
            if (!el || el === document.body) return null;
            const st = getComputedStyle(el);
            const ok = (st.outlineStyle !== 'none' && parseFloat(st.outlineWidth) > 0) || (st.boxShadow && st.boxShadow !== 'none');
            return ok ? null : el.tagName.toLowerCase() + (el.className ? '.' + String(el.className).split(' ')[0] : '');
          });
          if (f) found.push('foco sem indicador visível: ' + f);
        }
        for (const x of found) {
          const k = `[${scheme === 'dark' ? 'escuro' : 'claro'}] ${x}`;
          if (!problems.has(k)) problems.set(k, []);
          problems.get(k).push(p);
        }
      }
      await context.close();
    }
  } finally {
    await browser.close();
  }
  if (problems.size) {
    for (const [k, ps] of problems) console.error(`${k}  (em ${ps.length}: ${ps.slice(0, 3).join(', ')}${ps.length > 3 ? '…' : ''})`);
    process.exit(1);
  }
  console.log(`ok: ${paths.length} página(s), temas claro e escuro, sem problema de acessibilidade nas checagens`);
})().catch((e) => { console.error(e); process.exit(1); });
