// The page's drawing, pinned. Every view of the two sample pages must render
// to exactly the text in testdata/rendered.golden.txt, so a change to what
// the page draws shows up as a diff. When the change is meant, write the
// file again and read what moved:
//
//   UPDATE_GOLDEN=1 node --test web/golden.test.js
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { viewAt, typesAt, proposed } from './model.js';
import { renderDiagram, renderHeader, renderCard } from './render.js';
import { zoo } from './testdata/zoo.js';

const shop = JSON.parse(readFileSync(new URL('./testdata/shop.page.json', import.meta.url)));
// The same shop with a mutation report read: every box has a second lamp.
const mutants = JSON.parse(readFileSync(new URL('./testdata/shop.mutants.page.json', import.meta.url)));
const FILE = new URL('./testdata/rendered.golden.txt', import.meta.url);

// Positions as plain as a layout can be: one box below the other, each arrow a straight line.
function stacked(view) {
  const nodes = {};
  [...view.boxes, ...view.libraries].forEach((n, i) => { nodes[n.key] = { x: i * 40, y: i * 90, w: n.width, h: n.height }; });
  const edges = view.arrows.map((a) => ({ from: a.from, to: a.to,
    points: [[nodes[a.from].x, nodes[a.from].y + nodes[a.from].h], [nodes[a.to].x, nodes[a.to].y]] }));
  return { width: 600, height: 90 * Object.keys(nodes).length, nodes, edges };
}

// Every drawing of one view: its header, its diagram with nothing selected,
// then with each box selected while the arrows are off, and each box's card.
function drawings(name, page, view) {
  const pos = stacked(view);
  const keys = [...view.boxes, ...view.libraries].map((n) => n.key);
  const out = [
    [`${name}: header`, renderHeader(page, view, null, { arrows: true })],
    [`${name}: header, arrows off, with a notice`, renderHeader(page, view, 'gone/ no longer <exists>', { arrows: false })],
    [`${name}: diagram`, renderDiagram(view, pos, { selected: null, arrows: true })],
    [`${name}: diagram, arrows off`, renderDiagram(view, pos, { selected: null, arrows: false })],
    [`${name}: diagram, ${keys[0]} selected`, renderDiagram(view, pos, { selected: keys[0], arrows: true })],
  ];
  for (const key of keys) {
    out.push([`${name}: diagram, ${key} selected, arrows off`, renderDiagram(view, pos, { selected: key, arrows: false })]);
    out.push([`${name}: card of ${key}`, renderCard(page, view, key)]);
  }
  return out;
}

function everything() {
  // the shop with nothing measured, no levels, no bands and nothing inherited
  const bare = { ...shop, coverageAt: undefined, levels: 0, bands: undefined, modules: shop.modules.map((m) => ({ ...m, kinds: undefined })) };
  const sales = proposed(shop, 'sales-as-one');
  // the shop with checkout changed since the tests ran: nothing of it is scored
  const late = { ...shop, stale: ['src/checkout.ts'], modules: shop.modules.map((m) => (m.id === 'src/checkout.ts'
    ? { ...m, grade: 'unlit', stats: undefined, functions: m.functions.map((f) => ({ ...f, coverage: undefined, crap: undefined })) } : m)) };
  // and with one file of the basket's two changed: the other's function keeps its score, and neither the basket nor
  // the folder it is in has a grade
  const part = { ...shop, stale: ['src/cart/more.ts'], folders: {}, modules: shop.modules.map((m) => (m.id === 'src/cart/basket.ts'
    ? { ...m, grade: 'unlit', stats: undefined, functions: [...m.functions, { name: 'more', file: 'src/cart/more.ts', line: 2, exported: true, cc: 2 }] } : m)) };
  // and with a file of the basket's that could not be read as code: its functions are not on the page, and neither
  // the basket nor the folder it is in has a grade
  const broken = { ...shop, folders: {}, modules: shop.modules.map((m) => (m.id === 'src/cart/basket.ts'
    ? { ...m, grade: 'unlit', stats: undefined, unread: [{ file: 'src/cart/more.ts', line: 7, why: "'}' expected." }] } : m)) };
  // the shop with checkout changed since the mutation tool ran: its mutants are not counted, and its grade stands
  const lateMutants = { ...mutants, mutation: { ...mutants.mutation, stale: ['src/checkout.ts'] }, modules: mutants.modules.map((m) => (m.id === 'src/checkout.ts'
    ? { ...m, mutation: undefined, functions: m.functions.map((f) => ({ ...f, mutants: undefined })) } : m)) };
  // and with the mutation tool run and no tests: the second lamps are lit and the first are not
  const onlyMutants = { ...mutants, coverageAt: undefined, folders: { cart: { grade: 'unlit', functions: 0, mutation: mutants.folders.cart.mutation } },
    modules: mutants.modules.map((m) => ({ ...m, grade: 'unlit', stats: undefined, functions: m.functions.map((f) => ({ ...f, coverage: undefined, crap: undefined })) })) };
  const salesMutants = proposed(mutants, 'sales-as-one');
  return [
    ...drawings('shop', shop, viewAt(shop, [])),
    ...drawings('shop, cart/', shop, viewAt(shop, ['cart'])),
    ...drawings('shop as proposed', sales, viewAt(sales, [])),
    ...drawings('shop as proposed, sales/', sales, viewAt(sales, ['sales'])),
    ...drawings('bare shop', bare, viewAt(bare, [])).filter(([name]) => /header$|card of checkout$/.test(name)),
    ...drawings('shop, checkout changed', late, viewAt(late, [])).filter(([name]) => /header$|card of checkout$/.test(name)),
    ...drawings('shop, part of basket changed', part, viewAt(part, ['cart'])).filter(([name]) => /header$|card of cart\/basket$/.test(name)),
    ...drawings('shop, part of basket changed, from the top', part, viewAt(part, [])).filter(([name]) => /card of cart$/.test(name)),
    ...drawings('shop, a file of basket unread', broken, viewAt(broken, ['cart'])).filter(([name]) => /header$|card of cart\/basket$/.test(name)),
    ...drawings('shop, a file of basket unread, from the top', broken, viewAt(broken, [])).filter(([name]) => /card of cart$/.test(name)),
    ...drawings('shop with mutants', mutants, viewAt(mutants, [])),
    ...drawings('shop with mutants, cart/', mutants, viewAt(mutants, ['cart'])),
    ...drawings('shop with mutants, as proposed', salesMutants, viewAt(salesMutants, [])).filter(([name]) => /header$|diagram$|card of sales$/.test(name)),
    ...drawings('shop with mutants, checkout changed', lateMutants, viewAt(lateMutants, [])).filter(([name]) => /header$|diagram$|card of checkout$/.test(name)),
    ...drawings('shop with only mutants', onlyMutants, viewAt(onlyMutants, [])).filter(([name]) => /header$|diagram$|card of (checkout|cart)$/.test(name)),
    ...drawings('zoo', zoo, viewAt(zoo, [])),
    ...drawings('zoo, sql/', zoo, viewAt(zoo, ['sql'])),
    ...drawings('zoo, types of ports', zoo, typesAt(zoo, ['ports'])),
    ...drawings('zoo, types of sql', zoo, typesAt(zoo, ['sql'])),
    ...drawings('zoo, types of sql/driver', zoo, typesAt(zoo, ['sql', 'driver'])),
  ];
}

// One tag to a line, so a diff points at the tag that changed. The arrowheads
// every diagram defines are written out once.
function text(all) {
  let heads = null;
  const once = (defs) => {
    if (defs === heads) return '<defs>the same</defs>';
    heads = heads || defs;
    return defs;
  };
  return all.map(([name, html]) => `## ${name}\n${html.replace(/<defs>.*<\/defs>/, once).replaceAll('><', '>\n<')}\n`).join('\n');
}

// The header shows times in the viewer's zone. The zone is set for as long as
// the pages are drawn and no longer, so that the file reads the same when
// every test file is run in one process, where another pins a zone of its own.
function inUTC(draw) {
  const zone = process.env.TZ;
  process.env.TZ = 'UTC';
  try {
    return draw();
  } finally {
    if (zone === undefined) delete process.env.TZ;
    else process.env.TZ = zone;
  }
}

test('the zone the pages are drawn in is put back as it was', () => {
  const before = process.env.TZ;
  try {
    for (const zone of ['Asia/Tokyo', undefined]) {
      if (zone === undefined) delete process.env.TZ;
      else process.env.TZ = zone;
      assert.equal(inUTC(() => process.env.TZ), 'UTC');
      assert.equal(process.env.TZ, zone);
      assert.throws(() => inUTC(() => { throw new Error('a draw that fails'); }));
      assert.equal(process.env.TZ, zone, 'after a draw that failed');
    }
  } finally {
    if (before === undefined) delete process.env.TZ;
    else process.env.TZ = before;
  }
});

test('the sample pages draw exactly what they drew before', () => {
  const drawn = inUTC(() => text(everything()));
  if (process.env.UPDATE_GOLDEN) writeFileSync(FILE, drawn);
  const want = readFileSync(FILE, 'utf8').replaceAll('\r\n', '\n'); // as Git may check the file out on Windows
  if (drawn === want) return;
  const now = drawn.split('\n');
  const then = want.split('\n');
  const at = now.findIndex((line, i) => line !== then[i]);
  const under = now.slice(0, at + 1).reverse().find((line) => line.startsWith('## '));
  assert.fail(`${under}\nline ${at + 1} drew\n  ${now[at]}\nnot\n  ${then[at]}\nIf that is meant: UPDATE_GOLDEN=1 node --test web/golden.test.js`);
});
