import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { viewAt, proposed } from './model.js';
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
  // nothing to say is no text at all, and a number is its digits, zero too
  assert.deepEqual([esc(null), esc(undefined), esc(0)], ['', '', '0']);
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
  assert.equal((svg.match(/class="arrow"/g) || []).length, top.arrows.length - 1);
  assert.equal((svg.match(/class="arrow bad"/g) || []).length, 1); // pricing→cart breaks the dependency rule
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
  const text = arrowText('a/', 'b/', imports, true).split('\n');
  assert.equal(text[0], 'a/ → b/ (12 imports)');
  assert.deepEqual(text.slice(1, 3), ['a/m0 → b', 'a/m1 → b']);
  assert.equal(text.length, 12);
  assert.equal(text[11], '… and 2 more');
  assert.equal(arrowText('a', 'b', [{ from: 'a', to: 'b' }], false), 'a → b');
  // exactly ten are all listed, with nothing left to count
  assert.equal(arrowText('a/', 'b/', imports.slice(0, 10), true).split('\n').pop(), 'a/m9 → b');
});

test('an arrow that breaks the dependency rule is red and dashed, with its own head, and says which imports', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  assert.ok(/<title>pricing → cart\/ \(1 import, ✗ 1 breaks the dependency rule\)\n✗ pricing → cart\/basket \(implements\)<\/title>/.test(svg));
  assert.equal((svg.match(/class="arrow bad"[^>]*marker-end="url\(#isa-bad\)"/g) || []).length, 1); // it also implements
  const plain = { ...page, modules: page.modules.map((m) => ({ ...m, kinds: undefined })) };
  const plainTop = viewAt(plain, []);
  assert.equal((renderDiagram(plainTop, fakePos(plainTop), on).match(/class="arrow bad"[^>]*marker-end="url\(#head-bad\)"/g) || []).length, 1);
  assert.ok(svg.includes('<marker id="head-bad"'));
  // between two modules there is no list, so the arrow says it itself
  assert.equal(arrowText('a', 'b', [{ from: 'a', to: 'b', breaks: true }], false), 'a → b\n✗ breaks the dependency rule');
  const mixed = [{ from: 'x/1', to: 'b', breaks: true }, { from: 'x/2', to: 'b', breaks: true }, { from: 'x/3', to: 'b' }];
  assert.equal(arrowText('x/', 'b', mixed, true).split('\n')[0], 'x/ → b (3 imports, ✗ 2 break the dependency rule)');
});

test('an import that inherits or implements ends in a hollow triangle and says which', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  assert.ok(svg.includes('<title>checkout → pricing (inherits)</title>'));
  assert.equal((svg.match(/class="arrow"[^>]*marker-end="url\(#isa\)"/g) || []).length, 1);
  assert.equal((svg.match(/class="arrow"[^>]*marker-end="url\(#head\)"/g) || []).length, 3); // the plain imports
  for (const id of ['isa', 'isa-hi', 'isa-bad']) assert.ok(svg.includes(`<marker id="${id}" `) && svg.includes(`<path class="isa ${id}"`));
  // in a folder arrow's list each import says its own kind, and a module arrow names every kind under it
  const mixed = [{ from: 'z/a', to: 'b', kind: 'inherits' }, { from: 'z/b', to: 'b' }, { from: 'z/c', to: 'b', kind: 'implements' }];
  assert.equal(arrowText('z/', 'b', mixed, true), 'z/ → b (3 imports)\nz/a → b (inherits)\nz/b → b\nz/c → b (implements)');
  assert.equal(arrowText('a', 'b', [{ from: 'a', to: 'b', kind: 'implements' }], false), 'a → b (implements)');
  assert.equal(arrowText('a', 'b', [{ from: 'a', to: 'b', kind: 'inherits', breaks: true }], false), 'a → b (inherits)\n✗ breaks the dependency rule');
});

test('the legend explains the hollow triangle only when the page has one, and a card names the kind', () => {
  assert.ok(renderHeader(page, top, null, on).includes('<path class="isa" d="M15,1 L25,6 L15,11 z"/></svg> inherits or implements</span>'));
  assert.ok(renderHeader(page, viewAt(page, ['cart']), null, on).includes('inherits or implements')); // the same at every level
  const plain = { ...page, modules: page.modules.map((m) => ({ ...m, kinds: undefined })) };
  assert.ok(!renderHeader(plain, viewAt(plain, []), null, on).includes('inherits or implements'));
  assert.ok(renderCard(page, top, 'checkout').includes('<li>pricing <span class="kind">inherits</span></li>'));
  assert.ok(renderCard(page, top, 'pricing').includes('<h3>Used by</h3><ul><li>checkout <span class="kind">inherits</span></li></ul>'));
  const css = readFileSync(new URL('./style.css', import.meta.url), 'utf8');
  assert.ok(/\.isa \{ fill: var\(--charcoal\); stroke: var\(--arrow\); stroke-width: 1\.2px; \}/.test(css), 'the triangle is hollow, with a line to see it by');
  assert.ok(/\.isa\.isa-bad \{ stroke: var\(--lamp-red\); \}/.test(css) && /\.isa\.isa-hi \{ stroke: var\(--cream\); \}/.test(css));
  assert.ok(css.indexOf('.isa.isa-bad {') > css.indexOf('.isa.isa-hi {') && css.indexOf('.isa.isa-hi {') > css.indexOf('.isa {'), 'red wins over the highlight, and both over the plain line');
  // the legend sits on the header, so its triangle is hollow against that
  assert.ok(/#header \{[^}]*background: var\(--panel\)/.test(css) && /\.isa-mark \.isa \{ fill: var\(--panel\); \}/.test(css));
  assert.ok(css.indexOf('.isa-mark .isa {') > css.indexOf('.isa {'));
  assert.ok(/#card \.kind \{ font-size: 12px; color: var\(--cream-dim\); \}/.test(css));
});

test('the hollow triangle is a closed outline whose tip is where the arrow ends', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  assert.ok(svg.includes('<marker id="isa" viewBox="0 0 12 12" refX="11" refY="6" markerWidth="11" markerHeight="11" ' +
    'markerUnits="userSpaceOnUse" orient="auto"><path class="isa isa" d="M1,1 L11,6 L1,11 z"/></marker>'));
});

test('a card keeps what a partner is called and what the import is apart, whatever the names', () => {
  const odd = { libraries: [], modules: [
    { id: 'a', tree: ['a'], grade: 'unlit', uses: ['toString', 'b'], kinds: { b: '<b>' }, functions: [] },
    { id: 'toString', tree: ['toString'], grade: 'unlit', uses: [], functions: [] },
    { id: 'b', tree: ['b'], grade: 'unlit', uses: [], functions: [] }] };
  const card = renderCard(odd, viewAt(odd, []), 'a');
  // a partner named like something every object has gets no kind, and a kind is escaped
  assert.ok(card.includes('<h3>Uses</h3><ul><li>b <span class="kind">&lt;b&gt;</span></li><li>toString</li></ul>'));
  // a folder that does both to a partner says both
  const both = { libraries: [], modules: [
    { id: 'z/a', tree: ['zoo', 'a'], grade: 'unlit', uses: ['x'], kinds: { x: 'inherits' }, functions: [] },
    { id: 'z/b', tree: ['zoo', 'b'], grade: 'unlit', uses: ['x'], kinds: { x: 'implements' }, functions: [] },
    { id: 'x', tree: ['x'], grade: 'unlit', uses: [], functions: [] }] };
  assert.ok(renderCard(both, viewAt(both, []), 'zoo').includes('<li>x <span class="kind">implements, inherits</span></li>'));
});

test('the legend counts the imports that break the dependency rule in the whole repo, only when the policy has levels', () => {
  const mark = '<path class="arrow bad" d="M0,4 H17"/><path class="head-bad" d="M16,0 L24,4 L16,8 z"/></svg>';
  assert.ok(renderHeader(page, top, null, on).includes(`${mark} 1 import breaks the dependency rule</span>`));
  assert.ok(renderHeader(page, viewAt(page, ['cart']), null, on).includes('</svg> 1 import breaks the dependency rule</span>'));
  const clean = { ...page, modules: page.modules.map((m) => ({ ...m, breaks: undefined })) };
  assert.ok(renderHeader(clean, viewAt(clean, []), null, on).includes('</svg> 0 imports break the dependency rule</span>'));
  const plain = { ...page, levels: undefined };
  assert.ok(!renderHeader(plain, viewAt(plain, []), null, on).includes('dependency rule'));
});

test('a badge marks a side with a partner the dependency rule forbids, and names it on hover', () => {
  const svg = renderDiagram(top, fakePos(top), on);
  const group = (key) => svg.match(new RegExp(`<g class="box[^"]*" data-key="${key}".*?</g>`))[0];
  assert.ok(/<text class="badge bad" x="[\d.]+" y="\d+" text-anchor="end"><title>uses: cart ✗<\/title>✗ 1<\/text>/.test(group('pricing')));
  assert.ok(/<text class="badge bad" x="[\d.]+" y="-9" text-anchor="end"><title>used by: checkout, pricing ✗<\/title>✗ 2<\/text>/.test(group('cart')));
  assert.ok(/<text class="badge" x="[\d.]+" y="-9" text-anchor="end"><title>used by: checkout<\/title>1<\/text>/.test(group('pricing')));
  // inside cart/ the offender is outside the folder, so the badge is the only sign of it
  const inside = viewAt(page, ['cart']);
  assert.ok(renderDiagram(inside, fakePos(inside), on).includes('<title>used by: cart, checkout (outside), pricing (outside) ✗</title>✗ 1+2</text>'));
});

test('the stylesheet draws a breaking arrow red and dashed, whatever else the arrow is', () => {
  const css = readFileSync(new URL('./style.css', import.meta.url), 'utf8');
  const bad = css.match(/\.arrow\.bad \{([^}]*)\}/)[1];
  assert.ok(bad.includes('stroke: var(--lamp-red)') && bad.includes('stroke-dasharray'));
  assert.ok(css.indexOf('.arrow.bad {') > css.indexOf('.arrow.hi {'), 'red must win over the highlight colour');
  assert.ok(/\.head-bad \{ fill: var\(--lamp-red\); \}/.test(css));
  // the words of a card's note keep a text colour that passes AA; only the mark is red
  assert.ok(/#card \.bad \{[^}]*color: var\(--cream-dim\)/.test(css) && /#card \.bad \.x \{ color: var\(--lamp-red\); \}/.test(css));
});

test('a card says its module\'s level and marks the partners the dependency rule forbids', () => {
  const pricing = renderCard(page, top, 'pricing');
  const note = '<span class="bad"><span class="x">✗</span> breaks the dependency rule</span>';
  assert.ok(pricing.includes('<p class="stats">Level 3 of 3, counted from the outside in</p>'));
  assert.ok(pricing.includes(`<h3>Uses</h3><ul><li>cart <span class="kind">implements</span> · ${note}</li></ul>`)); // two facts, set apart
  const cart = renderCard(page, top, 'cart');
  assert.ok(cart.includes(`<li>pricing <span class="kind">implements</span> · ${note}</li>`));
  assert.ok(cart.includes('<li>checkout</li>'));
  // a box that is also a folder says the level is its own module's; the folder can span several
  assert.ok(cart.includes('<p class="stats">This module\'s level: 2 of 3, counted from the outside in</p>'));
  const basket = renderCard(page, viewAt(page, ['cart']), 'cart/basket');
  assert.ok(basket.includes(`<li class="off">pricing (outside) <span class="kind">implements</span> · ${note}</li>`));
  // a module no level names says nothing about levels
  const unranked = { ...page, modules: page.modules.map((m) => (m.id === 'src/pricing.ts' ? { ...m, level: undefined } : m)) };
  assert.ok(!renderCard(unranked, viewAt(unranked, []), 'pricing').includes('Level'));
});

test('a library\'s card says what it is and who uses it', () => {
  const html = renderCard(page, top, 'lib:zod');
  assert.equal(html, '<h2>zod</h2><p class="path">outside library</p><h3>Used by</h3><ul><li>checkout</li></ul>');
});

test('selecting a box highlights its arrows and fades and dims the rest', () => {
  const svg = renderDiagram(top, fakePos(top), { selected: 'pricing', arrows: true });
  assert.equal((svg.match(/class="arrow hi"/g) || []).length, 1); // checkout→pricing
  assert.equal((svg.match(/class="arrow hi bad"/g) || []).length, 1); // pricing→cart, against the dependency rule
  assert.equal((svg.match(/class="arrow faded"/g) || []).length, top.arrows.length - 2);
  assert.ok(/class="box selected" data-key="pricing"/.test(svg));
  assert.ok(/class="box dim" data-key="shop"/.test(svg));
  // highlighted arrows get the cream head, the rest keep the grey one
  // checkout→pricing inherits, so its cream head is the hollow one
  assert.equal((svg.match(/class="arrow hi"[^>]*marker-end="url\(#isa-hi\)"/g) || []).length, 1);
  // a breaking arrow stays red, head and all, whether highlighted or faded; this one also implements
  assert.equal((svg.match(/class="arrow hi bad"[^>]*marker-end="url\(#isa-bad\)"/g) || []).length, 1);
  const other = renderDiagram(top, fakePos(top), { selected: 'shop', arrows: true });
  assert.equal((other.match(/class="arrow faded bad"[^>]*marker-end="url\(#isa-bad\)"/g) || []).length, 1);
  // a plain import keeps the small filled head in every state
  assert.equal((other.match(/class="arrow hi"[^>]*marker-end="url\(#head-hi\)"/g) || []).length, 1); // shop→checkout
  assert.equal((other.match(/class="arrow faded"[^>]*marker-end="url\(#head\)"/g) || []).length, 2); // checkout→cart, checkout→zod
  assert.equal((svg.match(/class="arrow faded"[^>]*marker-end="url\(#head\)"/g) || []).length, top.arrows.length - 2);
});

test('with arrows off only the selected box keeps its arrows', () => {
  const svg = renderDiagram(top, fakePos(top), { selected: 'pricing', arrows: false });
  assert.equal((svg.match(/class="arrow/g) || []).length, 2);
  assert.equal((renderDiagram(top, fakePos(top), { selected: null, arrows: false }).match(/class="arrow/g) || []).length, 0);
});

test('libraries are drawn one after another, with nothing between them', () => {
  const two = { ...page, libraries: [...page.libraries, { id: 'lib:axios', name: 'axios' }],
    modules: page.modules.map((m) => (m.id === 'src/pricing.ts' ? { ...m, uses: [...m.uses, 'lib:axios'] } : m)) };
  const view = viewAt(two, []);
  const svg = renderDiagram(view, fakePos(view), on);
  assert.match(svg, /<g class="lib" data-key="lib:axios"[^>]*><ellipse[^>]*\/><text[^>]*>axios<\/text><\/g><g class="lib" data-key="lib:zod"/);
  assert.ok(svg.endsWith('>zod</text></g></svg>'));
});

test('names are escaped in the diagram and the card', () => {
  const evil = structuredClone(page);
  evil.modules.find((m) => m.id === 'src/pricing.ts').tree = ['<img src=x onerror=alert(1)>'];
  const view = viewAt(evil, []);
  const svg = renderDiagram(view, fakePos(view), on);
  assert.ok(!svg.includes('<img') && svg.includes('&lt;img'));
  assert.ok(!renderCard(evil, view, view.boxes.find((b) => b.name.startsWith('<')).key).includes('<img'));
  // nor as a partner in another box's card, on screen or outside the folder
  const partner = renderCard(evil, view, 'checkout');
  assert.ok(partner.includes('&lt;img') && !partner.includes('<img'));
  const outside = renderCard(evil, viewAt(evil, ['cart']), 'cart/basket');
  assert.ok(outside.includes('&lt;img') && !outside.includes('<img'));
});

test('an empty folder says so', () => {
  const empty = viewAt({ libraries: [], modules: [] }, []);
  assert.ok(renderDiagram(empty, { width: 0, height: 0, nodes: {}, edges: [] }, on).includes('Nothing to show'));
});

test('the header\'s links say where they lead, as the address bar would, with nothing selected', () => {
  const links = (html) => [...html.matchAll(/<a href="([^"]*)" data-(?:folder|proposal)="[^"]*"( class="here")?( aria-current="(?:page|true)")?>([^<]*)</g)]
    .map(([, href, , here, name]) => `${name} ${href}${here ? ' (here)' : ''}`);
  // the top leads to the page with nothing after its name: "#", not "", which would load the page again
  assert.deepEqual(links(renderHeader(page, top, null, on)), ['shop # (here)', 'as built # (here)', 'Sales as one #p=sales-as-one']);
  assert.deepEqual(links(renderHeader(page, viewAt(page, ['cart']), null, on)).slice(0, 2), ['shop #', 'cart/ #f=cart (here)']);
  // what the page shows goes with the link, but for the selection: the arrows' switch, and the diagram for a folder
  const state = { arrows: false, folder: ['cart'], types: false, selected: 'cart/basket', proposal: null, live: true };
  assert.deepEqual(links(renderHeader(page, viewAt(page, ['cart']), null, state)),
    ['shop #a=off', 'cart/ #f=cart&amp;a=off (here)', 'as built #a=off (here)', 'Sales as one #p=sales-as-one&amp;a=off']);
  const sales = proposed(page, 'sales-as-one');
  assert.deepEqual(links(renderHeader(sales, viewAt(sales, ['sales', 'cart']), null, on)),
    ['shop #p=sales-as-one', 'sales/ #p=sales-as-one&amp;f=sales', 'cart/ #p=sales-as-one&amp;f=sales%2Fcart (here)', 'as built #', 'Sales as one #p=sales-as-one (here)']);
  // each list of links says what it is a list of
  assert.match(renderHeader(page, top, null, on), /^<nav class="crumbs" aria-label="Folders">/);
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

test('a function that was not measured shows dashes, and is not marked as the worst', () => {
  const unscored = structuredClone(page);
  const checkout = unscored.modules.find((m) => m.id === 'src/checkout.ts');
  checkout.functions = [{ name: 'later', file: 'src/checkout.ts', line: 30, exported: false, cc: 3 }];
  const html = renderCard(unscored, viewAt(unscored, []), 'checkout');
  assert.ok(html.includes('<tbody><tr><td><span class="vis" title="not exported">−</span> ' +
    '<a href="vscode://file/repo/src/checkout.ts:30">later</a></td><td>–</td><td>3</td><td>–</td></tr></tbody>'));
});

const STALE = ' since the tests last ran, so there is no grade. Run <code>umlv --metrics</code> to measure again.</p>';
const bare = ({ name, file, line, exported, cc }) => ({ name, file, line, exported, cc });

test('code that has changed since the tests ran is not scored, and the header and its card say so', () => {
  const late = structuredClone(page);
  late.stale = ['src/checkout.ts'];
  const checkout = late.modules.find((m) => m.id === 'src/checkout.ts');
  Object.assign(checkout, { grade: 'unlit', stats: undefined, functions: checkout.functions.map(bare) });
  const view = viewAt(late, []);
  assert.ok(renderHeader(late, view, null, on).includes('</time> · <span class="stale">1 file changed since</span>'));
  // the card says why there is no grade, and lists the functions: each says it has changed
  const html = renderCard(late, view, 'checkout');
  assert.ok(html.includes(`<p>Grade: not measured</p><p class="stale">Changed${STALE}<h3>Functions</h3>`), html);
  assert.equal(html.match(/<td>changed<\/td>/g).length, checkout.functions.length);
  // a module that was only never measured says no such thing and lists nothing, and nor does a page with nothing changed
  for (const none of [[], undefined]) {
    const never = renderCard({ ...late, stale: none }, view, 'checkout');
    assert.ok(!never.includes('stale') && !never.includes('<h3>Functions</h3>') && never.includes('<p>Grade: not measured</p>'));
  }
  assert.ok(!renderHeader(page, top, null, on).includes('stale') && !renderCard(page, top, 'checkout').includes('stale'));
  // nor does a file whose name only starts or ends as the changed one's does: it is the whole name that tells
  const near = { ...late, stale: ['src/checkout.tsx', 'src/checkout', 'checkout.ts', 'c'] };
  assert.ok(!renderHeader(near, view, null, on).includes('stale') && !renderCard(near, view, 'checkout').includes('stale'));
  // asked again of the same page, and of the page as it was, the answers are each page's own
  assert.ok(renderCard(late, view, 'checkout').includes(`<p class="stale">Changed${STALE}`));
});

test('the header counts the changed files that have functions on the page it heads', () => {
  const late = structuredClone(page);
  const [first, second] = late.modules.filter((m) => m.functions.length > 0);
  late.stale = [first.functions[0].file, second.functions[0].file, 'src/nowhere.ts'];
  const count = (p) => (renderHeader(p, viewAt(p, []), null, on).match(/<span class="stale">([^<]*)<\/span>/) || [])[1];
  assert.equal(count(late), '2 files changed since');
  // a page without one of the modules, as a proposal that leaves it out is, counts what is left
  assert.equal(count({ ...late, modules: late.modules.filter((m) => m !== second) }), '1 file changed since');
  assert.equal(count({ ...late, modules: late.modules.filter((m) => m !== first && m !== second) }), undefined);
});

test('a module with some of its code changed since the tests has no grade, and its card says how much changed', () => {
  // as a Go package of several files is, when one of them is edited: the rest would pass for all of it
  const part = structuredClone(page);
  part.stale = ['src/late.ts'];
  const checkout = part.modules.find((m) => m.id === 'src/checkout.ts');
  const scoredRows = checkout.functions.length;
  checkout.functions.push({ name: 'late', file: 'src/late.ts', line: 3, exported: true, cc: 2 });
  Object.assign(checkout, { grade: 'unlit', stats: undefined });
  const html = renderCard(part, viewAt(part, []), 'checkout');
  assert.ok(html.includes(`<p>Grade: not measured</p><p class="stale">1 of ${scoredRows + 1} functions are in files changed${STALE}<h3>Functions</h3>`), html);
  // its row says why it has no score, where one never measured has a dash; the others keep their scores
  assert.ok(html.includes('>late</a></td><td>–</td><td>2</td><td>changed</td></tr>'));
  assert.equal(html.match(/<td>\d+%<\/td>/g).length, scoredRows);
  assert.ok(!renderCard({ ...part, stale: [] }, viewAt(part, []), 'checkout').includes('changed'));
  checkout.functions.push({ name: 'later', file: 'src/late.ts', line: 9, exported: true, cc: 1 });
  assert.ok(renderCard(part, viewAt(part, []), 'checkout').includes(`<p class="stale">2 of ${scoredRows + 2} functions are in files changed since`));
});

test('a folder that holds code changed since the tests has no grade, and its card says how much of it changed', () => {
  // as the page is told when one file of the basket's has changed: no grade for the basket, and none for the folder it is in
  const part = structuredClone(page);
  part.stale = ['src/cart/late.ts'];
  const basket = part.modules.find((m) => m.id === 'src/cart/basket.ts');
  basket.functions.push({ name: 'late', file: 'src/cart/late.ts', line: 3, exported: true, cc: 2 });
  Object.assign(basket, { grade: 'unlit', stats: undefined });
  part.folders = {};
  // a folder whose name only starts as this one's does is not in it
  part.modules.push({ id: 'src/carton/box.ts', tree: ['carton', 'box'], name: 'box', source: 'src/carton/box.ts', grade: 'unlit', uses: [],
    functions: [{ name: 'fold', file: 'src/cart/late.ts', line: 9, exported: true, cc: 1 }] });
  const html = renderCard(part, viewAt(part, []), 'cart');
  assert.ok(html.includes(`<p>Grade: not measured</p><p class="stale">1 of ${basket.functions.length} functions are in files changed${STALE}`), html);
  // with no grade, the count of its measured modules speaks of none
  assert.ok(html.includes('<p>0 of 2 modules measured</p><button'), html);
  // the folder's own module is in it too
  part.modules.find((m) => m.id === 'src/cart/index.ts').functions.push({ name: 'own', file: 'src/cart/late.ts', line: 5, exported: true, cc: 1 });
  assert.ok(renderCard(part, viewAt(part, []), 'cart').includes(`<p>Grade: not measured</p><p class="stale">2 of ${basket.functions.length + 1} functions are in files changed`));
  // a folder that was only never measured says no such thing
  assert.ok(!renderCard({ ...part, stale: [] }, viewAt(part, []), 'cart').includes('stale'));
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

test('a folder with nothing measured inside names no worst module, and lists what it holds', () => {
  const module = (name) => ({ id: `tools/${name}.ts`, tree: ['tools', name], name, source: `tools/${name}.ts`, grade: 'unlit', functions: [], uses: [] });
  const more = { ...page, modules: [...page.modules, module('saw'), module('vice')] };
  const html = renderCard(more, viewAt(more, []), 'tools');
  assert.equal(html, '<h2><span class="lamp-dot lamp-unlit"></span>tools/</h2><p>Grade: not measured</p>' +
    '<p>0 of 2 modules measured</p><button data-open="tools">Open</button>' +
    '<h3>Contents</h3><ul><li><span class="lamp-dot lamp-unlit"></span>saw</li><li><span class="lamp-dot lamp-unlit"></span>vice</li></ul>');
});

test('a card for something the view does not hold is empty', () => {
  assert.equal(renderCard(page, top, 'cart/basket'), '');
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

test('a page with proposals lists its diagrams in the header, the open one marked', () => {
  const built = renderHeader(page, viewAt(page, []), null, { arrows: true });
  assert.match(built, /<nav class="diagrams" aria-label="Groupings"><span class="label">grouped<\/span> <a href="#" data-proposal="" class="here" aria-current="true">as built<\/a> · <a href="#p=sales-as-one" data-proposal="sales-as-one">Sales as one<\/a><\/nav>/);
  assert.doesNotMatch(built, /class="proposal"/);

  const sales = proposed(page, 'sales-as-one');
  const open = renderHeader(sales, viewAt(sales, []), null, { arrows: true });
  assert.match(open, /<a href="#" data-proposal="">as built<\/a> · <a href="#p=sales-as-one" data-proposal="sales-as-one" class="here" aria-current="true">Sales as one<\/a>/);
  assert.match(open, /<p class="proposal"><b>Proposal<\/b> Sales as one: the code is not grouped this way. It leaves out 1 module.<\/p>/);

  // a proposal that leaves nothing out does not say it does, and its name is text, whatever is in it
  const named = { ...page, proposals: [{ id: 'a-b', name: 'a <b> & c', trees: { 'src/pricing.ts': ['x', 'pricing'] }, folders: {} }] };
  const marked = renderHeader(proposed(named, 'a-b'), viewAt(proposed(named, 'a-b'), []), null, { arrows: true });
  assert.match(marked, /<b>Proposal<\/b> a &lt;b&gt; &amp; c: the code is not grouped this way.<\/p>/);
  // one that moves nothing, as when its names match nothing, does not say the code is grouped otherwise
  const still = { ...page, proposals: [{ id: 'typo', name: 'Typo', trees: {}, omit: ['src/index.ts'], folders: {} }] };
  const idle = renderHeader(proposed(still, 'typo'), viewAt(proposed(still, 'typo'), []), null, { arrows: true });
  assert.match(idle, /<b>Proposal<\/b> Typo: it moves nothing, so these folders are the code's own. It leaves out 1 module.<\/p>/);
  assert.match(marked, /class="here" aria-current="true">a &lt;b&gt; &amp; c<\/a>/);

  // a page without proposals has only the one diagram, and no list of them
  for (const none of [{ ...page, proposals: undefined }, { ...page, proposals: [] }]) {
    assert.doesNotMatch(renderHeader(none, viewAt(none, []), null, { arrows: true }), /diagrams|grouped/);
  }
});

const UNREAD = ' could not be read as code. Its functions are not listed, so there is no grade.</p>';

test('a module with a file that could not be read as code has no grade, and the header and its card say which file', () => {
  // as a Go package of several files is, when one of them has a mistake: the rest of its functions keep their scores
  const broken = structuredClone(page);
  const checkout = broken.modules.find((m) => m.id === 'src/checkout.ts');
  const scoredRows = checkout.functions.length;
  Object.assign(checkout, { grade: 'unlit', stats: undefined, unread: [{ file: 'src/daily.ts', line: 52, why: "expected ')', found '{'" }] });
  const view = viewAt(broken, []);
  assert.ok(renderHeader(broken, view, null, on).includes('</time> · <span class="stale" title="src/daily.ts">1 file not read</span> · <span class="label">coverage</span>'));
  // the card names the file, with a link to where its scanner stopped and what it says is wrong there
  const html = renderCard(broken, view, 'checkout');
  assert.ok(html.includes('<p>Grade: not measured</p><p class="stale"><a href="vscode://file/repo/src/daily.ts:52">src/daily.ts</a>' +
    ` (line 52: expected &#39;)&#39;, found &#39;{&#39;)${UNREAD}<h3>Functions</h3>`), html);
  assert.equal(html.match(/<td>\d+%<\/td>/g).length, scoredRows);
  // a file that is its whole module leaves no functions to list
  checkout.functions = [];
  const alone = renderCard(broken, viewAt(broken, []), 'checkout');
  assert.ok(alone.includes(UNREAD) && !alone.includes('<h3>Functions</h3>'), alone);
  // the line and what is wrong are each said when the scanner gives them
  const said = (unread) => (renderCard({ ...broken, modules: broken.modules.map((m) => (m === checkout ? { ...m, unread } : m)) }, view, 'checkout')
    .match(/<p class="stale">(.*?) could not be read as code\. (\w+) functions/) || []).slice(1);
  assert.deepEqual(said([{ file: 'a.py' }]), ['<a href="vscode://file/repo/a.py">a.py</a>', 'Its']);
  assert.deepEqual(said([{ file: 'a.py', line: 3 }]), ['<a href="vscode://file/repo/a.py:3">a.py</a> (line 3)', 'Its']);
  assert.deepEqual(said([{ file: 'a<b>.ts', why: 'its code nests <too> deep' }]),
    ['<a href="vscode://file/repo/a%3Cb%3E.ts">a&lt;b&gt;.ts</a> (its code nests &lt;too&gt; deep)', 'Its']);
  // a page with nothing unread says no such thing, and an empty list is nothing unread
  assert.ok(!renderHeader(page, top, null, on).includes('not read') && !renderCard(page, top, 'checkout').includes('could not be read'));
  assert.deepEqual(said([]), []);
});

test('a folder that holds a file that could not be read has no grade, and its card names a few of them', () => {
  const broken = structuredClone(page);
  const basket = broken.modules.find((m) => m.id === 'src/cart/basket.ts');
  Object.assign(basket, { grade: 'unlit', stats: undefined, unread: [{ file: 'src/cart/basket.ts', line: 4, why: "'}' expected." }] });
  broken.folders = {};
  // a folder whose name only starts as this one's does is not in it
  broken.modules.push({ id: 'src/carton/box.ts', tree: ['carton', 'box'], name: 'box', source: 'src/carton/box.ts', grade: 'unlit', uses: [],
    functions: [], unread: [{ file: 'src/carton/box.ts' }] });
  const html = renderCard(broken, viewAt(broken, []), 'cart');
  // a folder lists no functions, so its card says only that the file leaves it without a grade
  assert.ok(html.includes('<p>Grade: not measured</p><p class="stale"><a href="vscode://file/repo/src/cart/basket.ts:4">src/cart/basket.ts</a>' +
    ' (line 4: &#39;}&#39; expected.) could not be read as code, so the folder has no grade.</p>'), html);
  assert.ok(!html.includes('carton') && !html.includes('functions are not listed'), html);
  // the header counts every unread file of the page, and names them to whoever points at the count
  assert.ok(renderHeader(broken, viewAt(broken, []), null, on)
    .includes('<span class="stale" title="src/cart/basket.ts, src/carton/box.ts">2 files not read</span>'));
  // with many, the card names the first few and counts the rest
  basket.unread = ['a', 'b', 'c', 'd', 'e'].map((n) => ({ file: `src/cart/${n}.ts` }));
  const many = renderCard(broken, viewAt(broken, []), 'cart');
  assert.ok(many.includes('src/cart/c.ts</a> and 2 more could not be read as code, so the folder has no grade.</p>'), many);
  assert.ok(!many.includes('d.ts'), many);
  // the folder's own module's are named once, where the card speaks of the module, and not again for the folder
  const own = broken.modules.find((m) => m.id === 'src/cart/index.ts');
  Object.assign(own, { grade: 'unlit', stats: undefined, unread: [{ file: 'src/cart/index.ts', line: 2 }] });
  const both = renderCard(broken, viewAt(broken, []), 'cart');
  assert.equal(both.split('src/cart/index.ts</a> (line 2)').length, 2, both);
  assert.ok(both.includes(`<p>This module: not measured</p><p class="stale"><a href="vscode://file/repo/src/cart/index.ts:2">src/cart/index.ts</a> (line 2)${UNREAD}`), both);
  assert.ok(both.includes('src/cart/c.ts</a> and 2 more could not be read as code, so the folder has no grade.</p>'), both);
  // and when they are all the folder has unread, its card says so in a word
  basket.unread = undefined;
  const only = renderCard(broken, viewAt(broken, []), 'cart');
  assert.equal(only.split('src/cart/index.ts:2">').length, 2, only);
  assert.ok(only.includes('<p>Grade: not measured</p><p class="stale">A file of this module could not be read as code, so the folder has no grade either.</p>'), only);
  // a folder that was only never measured says no such thing
  const never = { ...broken, modules: broken.modules.map((m) => ({ ...m, unread: undefined })) };
  assert.ok(!renderCard(never, viewAt(never, []), 'cart').includes('could not be read'));
});
