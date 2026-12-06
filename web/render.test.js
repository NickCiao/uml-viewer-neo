import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { viewAt } from './model.js';
import { esc, badgeText, arrowText, renderDiagram, renderHeader, renderCard } from './render.js';

// Header times are shown in local time, so pin a zone that is not UTC (+05:30, no DST)
// before any Date exists; that keeps a plain `node --test web/*.test.js` the same on every machine.
process.env.TZ = 'Asia/Kolkata';

const page = JSON.parse(readFileSync(new URL('./testdata/shop.page.json', import.meta.url)));

// Positions without ELK: boxes in a row, each arrow a straight line.
function fakePos(view) {
  const nodes = {};
  let x = 0;
  for (const n of [...view.boxes, ...view.libraries]) { nodes[n.key] = { x, y: 0, w: n.width, h: n.height }; x += n.width + 20; }
  const edges = view.arrows.map((a) => ({ from: a.from, to: a.to, points: [[nodes[a.from].x, 40], [nodes[a.to].x, 0]] }));
  return { width: x, height: 60, nodes, edges };
}
const top = viewAt(page, []);
const on = { selected: null, arrows: true };

test('esc makes markup inert', () => {
  assert.equal(esc(`<a href="x">&'`), '&lt;a href=&quot;x&quot;&gt;&amp;&#39;');
});

test('badges show on-screen partners, then outside ones, and hide zero', () => {
  assert.equal(badgeText(3, 2), '3+2');
  assert.equal(badgeText(3, 0), '3');
  assert.equal(badgeText(0, 2), '+2');
  assert.equal(badgeText(0, 0), '');
});

test('the used-by badge rides 9 above its box, clear of the arrowheads; the uses badge 14 below', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  const group = (key) => svg.match(new RegExp(`<g class="box[^"]*" data-key="${key}".*?</g>`))[0];
  const checkout = group('checkout'); // used by 1, uses 3, 38 tall
  assert.ok(/<text class="badge" x="[\d.]+" y="-9" text-anchor="end"><title>used by: shop<\/title>1<\/text>/.test(checkout));
  assert.ok(/<text class="badge" x="[\d.]+" y="52" text-anchor="end"><title>uses: [^<]*<\/title>3<\/text>/.test(checkout));
  assert.ok(!group('shop').includes('used by:')); // no badge when there is no partner
});

test('the diagram has a box per key, a lamp per box and an arrow per pair', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  for (const b of top.boxes) assert.ok(svg.includes(`data-key="${b.key}"`));
  assert.ok(svg.includes('class="lamp lamp-red"'));
  assert.equal((svg.match(/class="arrow"/g) || []).length, top.arrows.length);
  assert.ok(svg.includes('checkout → pricing'));
});

test('hovering an arrow to or from a folder lists the imports behind it; between modules it just names them', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  assert.ok(svg.includes('<title>checkout → cart/ (1 import)\ncheckout → cart/basket</title>'));
  assert.ok(svg.includes('<title>shop → checkout</title>'));
  assert.ok(svg.includes('<title>checkout → zod</title>'));
});

test('an arrow lists at most ten imports and counts the rest', () => {
  const imports = Array.from({ length: 12 }, (_, i) => ({ from: `a/m${i}`, to: 'b' }));
  const text = arrowText('a/', 'b/', imports).split('\n');
  assert.equal(text[0], 'a/ → b/ (12 imports)');
  assert.deepEqual(text.slice(1, 3), ['a/m0 → b', 'a/m1 → b']);
  assert.equal(text.length, 12);
  assert.equal(text[11], '… and 2 more');
  assert.equal(arrowText('a', 'b', []), 'a → b');
});

test('selecting a box highlights its arrows and fades and dims the rest', () => {
  const svg = renderDiagram(top, fakePos(top), { selected: 'pricing', arrows: true });
  assert.equal((svg.match(/class="arrow hi"/g) || []).length, 2); // checkout→pricing, pricing→cart
  assert.equal((svg.match(/class="arrow faded"/g) || []).length, top.arrows.length - 2);
  assert.ok(/class="box selected" data-key="pricing"/.test(svg));
  assert.ok(/class="box dim" data-key="shop"/.test(svg));
  // highlighted arrows get the cream head, the rest keep the grey one
  assert.equal((svg.match(/class="arrow hi"[^>]*marker-end="url\(#head-hi\)"/g) || []).length, 2);
  assert.equal((svg.match(/class="arrow faded"[^>]*marker-end="url\(#head\)"/g) || []).length, top.arrows.length - 2);
});

test('with arrows off only the selected box keeps its arrows', () => {
  const svg = renderDiagram(top, fakePos(top), { selected: 'pricing', arrows: false });
  assert.equal((svg.match(/class="arrow/g) || []).length, 2);
  assert.equal((renderDiagram(top, fakePos(top), { selected: null, arrows: false }).match(/class="arrow/g) || []).length, 0);
});

test('names are escaped in the diagram and the card', () => {
  const evil = structuredClone(page);
  evil.modules.find((m) => m.id === 'src/pricing.ts').tree = ['<img src=x onerror=alert(1)>'];
  const view = viewAt(evil, []);
  const svg = renderDiagram(view, fakePos(view), on);
  assert.ok(!svg.includes('<img') && svg.includes('&lt;img'));
  assert.ok(!renderCard(evil, view, view.boxes.find((b) => b.name.startsWith('<')).key).includes('<img'));
});

test('an empty folder says so', () => {
  const empty = viewAt({ libraries: [], modules: [] }, []);
  assert.ok(renderDiagram(empty, { width: 0, height: 0, nodes: {}, edges: [] }, on).includes('Nothing to show'));
});

test('the header has a breadcrumb, a legend with counts, and when it was measured', () => {
  const html = renderHeader(page, viewAt(page, ['cart']), null, on);
  assert.ok(html.includes('data-folder=""') && html.includes('data-folder="cart"'));
  assert.ok(html.includes('1 medium') && html.includes('1 not measured'));
  assert.ok(html.includes('<span class="label">coverage</span> <time '));
});

test('the legend explains the badges, the one mark it did not', () => {
  const html = renderHeader(page, viewAt(page, ['cart']), null, on);
  const note = '<span><b>3+2</b> partners: used by above, uses below; +n outside this folder</span>';
  assert.ok(html.includes(note), 'a badge note in the legend');
  assert.ok(html.indexOf('→ imports') < html.indexOf(note));
});

test('header times are local to the viewer, with the exact ISO string on hover', () => {
  const html = renderHeader(page, viewAt(page, ['cart']), null, on);
  // 19:59 UTC on the 30th is 01:29 on the 1st at +05:30
  assert.ok(html.includes('<time title="2026-09-30T19:59:00Z">2026-10-01 01:29</time>'));
  assert.ok(html.includes('<time title="2026-09-30T20:00:00Z">2026-10-01 01:30</time>'));
});

test('before any coverage the legend says how to get it, and a notice shows', () => {
  const html = renderHeader({ ...page, coverageAt: '' }, top, 'Folder gone/ was removed.', on);
  assert.ok(html.includes('umlv --metrics'));
  assert.ok(html.includes('class="notice"'));
});

test('a module card spells out its grade and lists functions worst first', () => {
  const html = renderCard(page, top, 'checkout');
  assert.ok(html.includes('Grade: red (μ + σ = 30.0; red is over 12)'));
  assert.ok(html.indexOf('>run<') < html.indexOf('>neverCalled<'));
  assert.ok(html.includes('class="worst"'));
  assert.ok(html.includes('href="vscode://file/repo/src/checkout.ts:9"'));
});

test('a module card marks each function + when other modules can call it, − when not, and says so', () => {
  const html = renderCard(page, top, 'checkout');
  assert.ok(html.includes('<td><span class="vis" title="exported">+</span> <a href="vscode://file/repo/src/checkout.ts:9">run</a></td>'));
  assert.ok(html.includes('<td><span class="vis" title="not exported">−</span> <a href="vscode://file/repo/src/checkout.ts:19">neverCalled</a></td>'));
  assert.ok(html.includes('<p class="hint">+ callable from other modules · − not</p>'));
});

test('a folder card spells out its pooled grade, worst module and what was measured, and offers Open', () => {
  const html = renderCard(page, top, 'cart');
  assert.ok(html.includes('lamp-dot lamp-amber'));
  assert.ok(html.includes('This module: not measured'));
  assert.ok(html.includes('Grade: amber (μ + σ = 9.0 over all 2 measured functions inside; amber is over 8, up to 12)'));
  assert.ok(html.includes('CRAP mean 6.6 · spread 2.4 · worst 9.0'));
  assert.ok(html.includes('Worst module: basket, amber (μ + σ = 9.0)'));
  assert.ok(html.includes('1 of 2 modules measured; the grade covers only those'));
  assert.ok(html.includes('data-open="cart"'));
  assert.ok(html.includes('basket'));
});

test('a fully measured folder just counts, and an unmeasured one says so', () => {
  const all = structuredClone(page);
  all.modules.find((m) => m.id === 'src/cart/index.ts').grade = 'green';
  assert.ok(renderCard(all, viewAt(all, []), 'cart').includes('<p>2 of 2 measured</p>'));
  const none = { ...page, folders: {} };
  assert.ok(renderCard(none, viewAt(none, []), 'cart').includes('Grade: not measured'));
});

test('a folder lamp says it pools every function inside', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  assert.ok(svg.includes('<title>All functions inside, taken together: amber (μ + σ = 9.0)</title>'));
});

test('a module with no functions says it has none to score, on its card and its lamp', () => {
  const empty = structuredClone(page);
  empty.modules.find((m) => m.id === 'src/cart/index.ts').grade = 'green';
  const inside = viewAt(empty, ['cart']);
  assert.ok(renderCard(empty, inside, 'cart').includes('<p>Grade: green (no functions to score)</p>'));
  assert.ok(renderDiagram(inside, fakePos(inside), on).includes('<title>Grade: green (no functions to score)</title>'));
});

test('source links encode spaces', () => {
  const spaced = structuredClone(page);
  spaced.modules.find((m) => m.id === 'src/pricing.ts').source = 'src/my file.ts';
  assert.ok(renderCard(spaced, viewAt(spaced, []), 'pricing').includes('src/my%20file.ts'));
});
