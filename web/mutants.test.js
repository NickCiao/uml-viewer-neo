// The second lamp: what the page makes of a mutation report, from the
// boxes' sizes to the words on a card.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { GEOMETRY as G, viewAt, typesAt, proposed, lampsOf, lampsWidth, mutantGrade } from './model.js';
import { renderDiagram, renderHeader, renderCard } from './render.js';
import { zoo } from './testdata/zoo.js';

process.env.TZ = 'Asia/Kolkata'; // header times are local: see render.test.js

const read = (name) => JSON.parse(readFileSync(new URL(`./testdata/${name}`, import.meta.url)));
// The shop as the tests measured it, and the same with a mutation report read.
const plain = read('shop.page.json');
const page = read('shop.mutants.page.json');
const top = viewAt(page, []);
const on = { selected: null, arrows: true };

function fakePos(view) {
  const nodes = {};
  let x = 0;
  for (const n of [...view.boxes, ...view.libraries]) { nodes[n.key] = { x, y: 0, w: n.width, h: n.height }; x += n.width + 20; }
  const edges = view.arrows.map((a) => ({ from: a.from, to: a.to, points: [[nodes[a.from].x, 40], [nodes[a.to].x, 0]] }));
  return { width: x, height: 60, nodes, edges };
}
const box = (view, key) => view.boxes.find((b) => b.key === key);
const drawn = (view, key) => renderDiagram(view, fakePos(view), on).match(new RegExp(`<g class="box[^"]*" data-key="${key}".*?</g>`))[0];
const lamp = (grade, killed, survived, uncovered) => ({ grade, killed, survived, uncovered });

// The page as it is with checkout.ts changed since the mutation tool ran.
function changed() {
  const late = structuredClone(page);
  late.mutation.stale = ['src/checkout.ts'];
  const checkout = late.modules.find((m) => m.id === 'src/checkout.ts');
  delete checkout.mutation;
  for (const f of checkout.functions) delete f.mutants;
  return late;
}

test('the sample pages differ only in what the mutation report adds', () => {
  const without = structuredClone(page);
  delete without.mutation;
  for (const m of without.modules) { delete m.mutation; for (const f of m.functions) delete f.mutants; }
  for (const folders of [without.folders, ...without.proposals.map((p) => p.folders)]) for (const f of Object.values(folders)) delete f.mutation;
  assert.deepEqual(without, plain);
});

test('a page has second lamps only when a mutation report was read', () => {
  assert.equal(lampsOf(plain), 1);
  assert.equal(lampsOf(page), 2);
  assert.equal(viewAt(plain, []).lamps, 1);
  assert.equal(top.lamps, 2);
  assert.equal(viewAt(plain, []).mutants, null);
  assert.equal(lampsWidth(1), G.lamp + G.gap);
  assert.equal(lampsWidth(2), 2 * G.lamp + G.lampGap + G.gap);
});

test('with second lamps every box is wider by a lamp and the gap before it', () => {
  for (const b of top.boxes) assert.equal(b.width, box(viewAt(plain, []), b.key).width + G.lamp + G.lampGap, b.key);
  // a library has no lamps, and is as it was
  assert.deepEqual(top.libraries, viewAt(plain, []).libraries);
});

test('each box carries the mutants its second lamp is read from', () => {
  assert.deepEqual(box(top, 'checkout').mutation, lamp('red', 2, 5, 1));
  assert.deepEqual(box(top, 'pricing').mutation, lamp('green', 4, 0, 0));
  // a module with no functions is green, with none
  assert.deepEqual(box(top, 'shop').mutation, lamp('green', 0, 0, 0));
  // a folder has the mutants of all inside, as the page pooled them
  assert.deepEqual(box(top, 'cart').mutation, lamp('amber', 7, 1, 1));
  assert.deepEqual(box(viewAt(page, ['cart']), 'cart/basket').mutation, lamp('amber', 7, 1, 1));
  // and the first lamps are what they were
  assert.deepEqual(top.boxes.map((b) => b.grade), viewAt(plain, []).boxes.map((b) => b.grade));
  assert.deepEqual(top.boxes.map((b) => mutantGrade(b)), ['amber', 'red', 'green', 'green']);
  assert.equal(mutantGrade({ mutation: null }), 'unlit');
});

test('the view counts its boxes by each lamp', () => {
  assert.deepEqual(top.counts, viewAt(plain, []).counts);
  assert.deepEqual(top.mutants, { red: 1, amber: 1, green: 2, unlit: 0 });
  assert.deepEqual(viewAt(changed(), []).mutants, { red: 0, amber: 1, green: 2, unlit: 1 });
});

test('a folder can have its mutants pooled and no grade, and the other way about', () => {
  const only = structuredClone(page);
  only.folders.cart = { grade: 'unlit', functions: 0, mutation: lamp('green', 9, 0, 0) };
  const cart = box(viewAt(only, []), 'cart');
  assert.deepEqual([cart.grade, cart.pool, cart.mutation], ['unlit', null, lamp('green', 9, 0, 0)]);
  only.folders.cart = { ...page.folders.cart, mutation: undefined };
  const graded = box(viewAt(only, []), 'cart');
  assert.deepEqual([graded.grade, graded.mutation, mutantGrade(graded)], ['amber', null, 'unlit']);
  // a folder the page says nothing of has both lamps unlit
  delete only.folders.cart;
  const dark = box(viewAt(only, []), 'cart');
  assert.deepEqual([dark.grade, dark.pool, dark.mutation], ['unlit', null, null]);
});

test('a proposal\'s folders have the mutants pooled as it groups them', () => {
  const sales = proposed(page, 'sales-as-one');
  assert.deepEqual(box(viewAt(sales, []), 'sales').mutation, lamp('green', 11, 1, 1));
  assert.deepEqual(box(viewAt(sales, ['sales']), 'sales/cart').mutation, lamp('amber', 7, 1, 1));
});

test('the second lamp is a square beside the first, and the name starts after both', () => {
  const svg = drawn(top, 'checkout');
  const cy = G.padY + G.line / 2;
  assert.ok(svg.includes(`<circle class="lamp lamp-red" cx="${G.padX + G.lamp / 2}" cy="${cy}" r="${G.lamp / 2}">`), svg);
  assert.ok(svg.includes(`<path class="lamp lamp-red" d="M${G.padX + G.lamp + G.lampGap},${cy - G.lamp / 2} h${G.lamp} v${G.lamp} h-${G.lamp} z">` +
    '<title>Mutants: red (2 of 8 mutants killed, 25%)</title></path>'), svg);
  assert.ok(svg.includes(`<text class="name" x="${G.padX + lampsWidth(2)}"`), svg);
  // the two lamps of a box are read apart: pricing's code is easy to change and its tests are strong
  assert.ok(drawn(top, 'shop').includes('<circle class="lamp lamp-unlit"') && drawn(top, 'shop').includes('<path class="lamp lamp-green"'));
  // a page with no mutation report draws one lamp, where it always was
  const before = drawn(viewAt(plain, []), 'checkout');
  assert.ok(!before.includes('<path class="lamp') && before.includes(`<text class="name" x="${G.padX + G.lamp + G.gap}"`), before);
});

test('a second lamp says what it is read from to whoever points at it', () => {
  const title = (view, key) => drawn(view, key).match(/<path class="lamp[^>]*><title>([^<]*)<\/title>/)[1];
  assert.equal(title(top, 'pricing'), 'Mutants: green (4 of 4 mutants killed, 100%)');
  assert.equal(title(top, 'shop'), 'Mutants: green (no functions to mutate)');
  assert.equal(title(top, 'cart'), 'All mutants inside, taken together: amber (7 of 9 mutants killed, 77%)');
  assert.equal(title(viewAt(changed(), []), 'checkout'), 'Mutants: not measured');
});

test('the share of mutants killed is rounded down, so it never reads as the grade above', () => {
  const near = structuredClone(page);
  near.modules.find((m) => m.id === 'src/pricing.ts').mutation = lamp('amber', 799, 201, 0);
  const view = viewAt(near, []);
  assert.ok(drawn(view, 'pricing').includes('Mutants: amber (799 of 1000 mutants killed, 79%)'));
  assert.ok(renderCard(near, view, 'pricing').includes('<p>Mutants: amber (799 of 1000 mutants killed, 79%; amber is 60% or more, under 80%)</p>'));
});

test('the legend counts both kinds of lamp, each under its name, and the header says when the mutation tool ran', () => {
  const html = renderHeader(page, top, null, on);
  assert.ok(html.includes('<div class="legend"><span class="label">crap</span><span><span class="lamp-dot lamp-red"></span>1 high</span>'), html);
  assert.ok(html.includes('<span class="label">mutants</span><span><span class="lamp-dot lamp-square lamp-red"></span>1 high</span> · ' +
    '<span><span class="lamp-dot lamp-square lamp-amber"></span>1 medium</span> · <span><span class="lamp-dot lamp-square lamp-green"></span>2 low</span> · ' +
    '<span><span class="lamp-dot lamp-square lamp-unlit"></span>0 not measured</span><span>→ imports</span>'), html);
  assert.ok(html.includes(' · <span class="label">mutants</span> <time title="2026-09-30T19:40:00Z">2026-10-01 01:10</time></div>'), html);
  // without a report the header is as it was: one row of lamps with no name, and no third time
  const before = renderHeader(plain, viewAt(plain, []), null, on);
  assert.ok(!before.includes('mutants') && !before.includes('lamp-square') && !before.includes('>crap<'));
  assert.ok(before.includes('<div class="legend"><span><span class="lamp-dot lamp-red"></span>1 high</span>'), before);
});

test('before any coverage the legend still says how to get it, beside the mutants', () => {
  const only = { ...page, coverageAt: undefined };
  const html = renderHeader(only, viewAt(only, []), null, on);
  assert.ok(html.includes('<span class="label">crap</span><span><span class="lamp-dot lamp-unlit"></span>not measured: run <code>umlv --metrics</code></span>' +
    '<span class="label">mutants</span>'), html);
});

test('a module card spells out its mutants after its grade, and each function says how many of its were killed', () => {
  const html = renderCard(page, top, 'checkout');
  assert.ok(html.includes('<h2><span class="lamp-dot lamp-red"></span><span class="lamp-dot lamp-square lamp-red"></span>checkout</h2>'), html);
  assert.ok(html.includes('<p class="stats">CRAP mean 16.0 · spread 14.0 · worst 30.0</p>' +
    '<p>Mutants: red (2 of 8 mutants killed, 25%; red is under 60%)</p><p class="stats">5 survived · 1 not run by any test</p><h3>Functions</h3>'), html);
  assert.ok(html.includes('<th>cov</th><th>killed</th></tr>'));
  assert.ok(html.includes('<td>30.0</td><td>5</td><td>0%</td><td title="2 killed, 5 survived, 1 not run by any test">2/8</td></tr>'), html);
  // a function with no mutant judged has a dash
  assert.ok(html.includes('>neverCalled</a></td><td>2.0</td><td>1</td><td>0%</td><td>–</td></tr>'), html);
  assert.ok(html.includes('<p class="hint">+ callable from other modules · − not · killed: mutants killed, of those judged</p>'));
  // without a report the card is as it was
  const before = renderCard(plain, viewAt(plain, []), 'checkout');
  assert.ok(!/[Mm]utants|killed|lamp-square/.test(before), before);
  assert.ok(before.includes('<h2><span class="lamp-dot lamp-red"></span>checkout</h2>') && before.includes('<th>cov</th></tr>'));
});

test('a module with no functions says it has none to mutate', () => {
  assert.ok(renderCard(page, top, 'shop').includes('<p>Grade: not measured</p><p>Mutants: green (no functions to mutate)</p>'));
});

test('with only the mutants measured a card lists the functions all the same', () => {
  const only = structuredClone(page);
  only.coverageAt = undefined;
  only.folders = { cart: { grade: 'unlit', functions: 0, mutation: page.folders.cart.mutation } };
  for (const m of only.modules) {
    Object.assign(m, { grade: 'unlit', stats: undefined });
    for (const f of m.functions) { delete f.crap; delete f.coverage; }
  }
  const view = viewAt(only, []);
  const html = renderCard(only, view, 'checkout');
  assert.ok(html.includes('<p>Grade: not measured</p><p>Mutants: red (2 of 8 mutants killed, 25%; red is under 60%)</p>' +
    '<p class="stats">5 survived · 1 not run by any test</p><h3>Functions</h3>'), html);
  assert.ok(html.includes('>run</a></td><td>–</td><td>5</td><td>–</td><td title="2 killed, 5 survived, 1 not run by any test">2/8</td></tr>'), html);
  assert.ok(!html.includes('class="worst"'));
  // and a folder says what its mutants were pooled over, with no grade above it
  const cart = renderCard(only, view, 'cart');
  assert.ok(cart.includes('<p>Grade: not measured</p><p>Mutants: amber (7 of 9 mutants killed, 77%, over all the functions inside; amber is 60% or more, under 80%)</p>' +
    '<p class="stats">1 survived · 1 not run by any test</p>'), cart);
});

const STALE = ' since the mutation tool last ran, so the mutants are not counted. Run <code>umlv --mutate</code> to measure again.</p>';

test('code changed since the mutation tool ran has no second lamp, and the header and its card say so', () => {
  const late = changed();
  const view = viewAt(late, []);
  // the header counts the file beside the time it has changed since, and the tests' report is as fresh as it was
  const header = renderHeader(late, view, null, on);
  assert.ok(header.includes('<span class="label">mutants</span> <time title="2026-09-30T19:40:00Z">2026-10-01 01:10</time> · <span class="stale">1 file changed since</span></div>'), header);
  assert.equal(header.match(/class="stale"/g).length, 1);
  const html = renderCard(late, view, 'checkout');
  assert.ok(html.includes(`<p>Mutants: not measured</p><p class="stale">Changed${STALE}<h3>Functions</h3>`), html);
  // its grade stands, as the tests ran since, and each function says its mutants are of a file that changed
  assert.ok(html.includes('<p>Grade: red (μ + σ = 30.0; red is over 12)</p>'));
  assert.ok(html.includes('<td>30.0</td><td>5</td><td>0%</td><td>changed</td></tr>') && html.includes('<td>2.0</td><td>1</td><td>0%</td><td>changed</td></tr>'), html);
  assert.ok(html.includes('<span class="lamp-dot lamp-red"></span><span class="lamp-dot lamp-square lamp-unlit"></span>checkout'));
  // a module with nothing changed says no such thing
  assert.ok(!renderCard(late, view, 'pricing').includes('stale'));
  // and one that is only without a report, as a module of another source is, just says it is not measured
  const other = structuredClone(page);
  delete other.modules.find((m) => m.id === 'src/pricing.ts').mutation;
  const none = renderCard(other, viewAt(other, []), 'pricing');
  assert.ok(none.includes('<p>Mutants: not measured</p><h3>Functions</h3>') && !none.includes('stale'), none);
});

test('with nothing else measured, a card still lists the functions whose mutants are of a changed file', () => {
  const late = changed();
  late.coverageAt = undefined;
  const checkout = late.modules.find((m) => m.id === 'src/checkout.ts');
  Object.assign(checkout, { grade: 'unlit', stats: undefined });
  for (const f of checkout.functions) { delete f.crap; delete f.coverage; }
  const html = renderCard(late, viewAt(late, []), 'checkout');
  assert.ok(html.includes(`<p>Grade: not measured</p><p>Mutants: not measured</p><p class="stale">Changed${STALE}<h3>Functions</h3>`), html);
  assert.equal(html.match(/<td>changed<\/td>/g).length, 2);
});

test('a card says how much of a module changed since the mutation tool ran, and a folder how much of what it holds', () => {
  const part = structuredClone(page);
  part.mutation.stale = ['src/cart/more.ts'];
  delete part.folders.cart.mutation;
  const basket = part.modules.find((m) => m.id === 'src/cart/basket.ts');
  delete basket.mutation;
  basket.functions.push({ name: 'more', file: 'src/cart/more.ts', line: 2, exported: true, cc: 2 });
  const card = renderCard(part, viewAt(part, ['cart']), 'cart/basket');
  assert.ok(card.includes(`<p>Mutants: not measured</p><p class="stale">1 of 3 functions are in files changed${STALE}`), card);
  // the functions of the file that did not change keep what was counted of them
  assert.ok(card.includes('<td title="5 killed, 1 survived, 0 not run by any test">5/6</td>') && card.includes('<td>changed</td>'), card);
  const folder = renderCard(part, viewAt(part, []), 'cart');
  assert.ok(folder.includes(`<p>Mutants: not measured</p><p class="stale">1 of 3 functions are in files changed${STALE}`), folder);
  // the folder's grade is as it was: its lamps are read apart
  assert.ok(folder.includes('<p>Grade: amber (μ + σ = 9.0 over all 2 measured functions inside'), folder);
});

test('a folder card says what its mutants were pooled over, tells its own module\'s apart, and lists what it holds with both lamps', () => {
  const html = renderCard(page, top, 'cart');
  assert.ok(html.includes('<p>This module: not measured</p><p>This module\'s mutants: green (no functions to mutate)</p>'), html);
  assert.ok(html.includes('<p class="stats">CRAP mean 6.6 · spread 2.4 · worst 9.0</p>' +
    '<p>Mutants: amber (7 of 9 mutants killed, 77%, over all the functions inside; amber is 60% or more, under 80%)</p>' +
    '<p class="stats">1 survived · 1 not run by any test</p>'), html);
  assert.ok(html.includes('<li><span class="lamp-dot lamp-amber"></span><span class="lamp-dot lamp-square lamp-amber"></span>basket</li>'), html);
  // with two lamps on the page, the count of modules says which lamp it is of
  assert.ok(html.includes('<p>1 of 2 modules have a grade; the grade covers only those</p><button'), html);
  const before = renderCard(plain, viewAt(plain, []), 'cart');
  assert.ok(before.includes('<li><span class="lamp-dot lamp-amber"></span>basket</li>') && !before.includes('utants'));
  assert.ok(before.includes('<p>1 of 2 modules measured; the grade covers only those</p><button'), before);
});

test('a folder card says so when its mutants are of only some of the modules inside', () => {
  // a module with no second lamp of its own, as one of a language that has no mutation tool: it adds no mutants
  const some = structuredClone(page);
  delete some.modules.find((m) => m.id === 'src/cart/index.ts').mutation;
  const html = renderCard(some, viewAt(some, []), 'cart');
  assert.ok(html.includes('<p>Mutants: amber (7 of 9 mutants killed, 77%, over the functions of 1 of 2 modules inside; amber is 60% or more, under 80%)</p>'), html);
  // and with every module measured both ways, both lines say all
  const all = structuredClone(page);
  for (const m of all.modules) if (m.grade === 'unlit') { m.grade = 'green'; m.stats = { mu: 1, sigma: 0, max: 1 }; }
  const whole = renderCard(all, viewAt(all, []), 'cart');
  assert.ok(whole.includes(', over all the functions inside;') && whole.includes('<p>2 of 2 modules have a grade</p><button'), whole);
  // a page with one lamp keeps the shorter word for it
  const one = structuredClone(all);
  delete one.mutation;
  assert.ok(renderCard(one, viewAt(one, []), 'cart').includes('<p>2 of 2 measured</p><button'));
});

test('a type has a second lamp read from its methods\' mutants, and the other functions one of theirs', () => {
  const mutated = structuredClone(zoo);
  mutated.mutation = { at: '2026-09-30T19:40:00Z', bands: page.mutation.bands };
  const sql = mutated.modules.find((m) => m.tree.join('/') === 'sql');
  sql.types[0].mutation = lamp('red', 1, 2, 3);
  if (sql.funcs) sql.funcs.mutation = lamp('green', 5, 0, 0);
  const view = typesAt(mutated, ['sql']);
  const first = view.boxes.find((b) => b.name === sql.types[0].name);
  assert.equal(view.lamps, 2);
  assert.deepEqual(first.mutation, lamp('red', 1, 2, 3));
  assert.ok(drawn(view, first.key).includes('<title>Mutants: red (1 of 6 mutants killed, 16%)</title>'));
  assert.ok(renderCard(mutated, view, first.key).includes('<p>Mutants: red (1 of 6 mutants killed, 16%; red is under 60%)</p><p class="stats">2 survived · 3 not run by any test</p>'));
  // a type the report has nothing of is unlit, and counted so
  assert.ok(view.mutants.unlit >= 1 && view.mutants.red === 1);
  assert.equal(typesAt(zoo, ['sql']).lamps, 1);
});
