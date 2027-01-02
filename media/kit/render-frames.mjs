// Renders frames of a local scene page: node render-frames.mjs <name> <from s> <to s>
// PAGE=/path/local.html BRAND=<name from brand.json> OUT=/path/frames; the page must define window.render(t).
import { chromium } from 'playwright';
import fs from 'fs';
const [,, name, a, b] = process.argv; const A = +a, Bt = +b, FPS = 25;
const dir = (process.env.OUT || '/tmp/video/build/frames') + '/' + name; fs.rmSync(dir, { recursive: true, force: true }); fs.mkdirSync(dir, { recursive: true });
const br = await chromium.launch();
const p = await br.newPage({ viewport: { width: 1920, height: 1080 } });
await p.goto('file://' + (process.env.PAGE || '/tmp/video/build/local.html') + '?brand=' + encodeURIComponent(process.env.BRAND || '')); await p.waitForTimeout(800);
const n = Math.round((Bt - A) * FPS);
for (let i = 0; i < n; i++) {
  await p.evaluate((t) => window.render(t), A + i / FPS);
  await p.screenshot({ path: dir + '/' + String(i).padStart(5, '0') + '.jpg', type: 'jpeg', quality: 92 });
}
await br.close(); console.log(name, n);
