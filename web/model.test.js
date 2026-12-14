import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { folderExists, GEOMETRY, own, proposed, shorten, viewAt } from './model.js';

const page = JSON.parse(readFileSync(new URL('./testdata/shop.page.json', import.meta.url)));
const box = (view, key) => view.boxes.find((b) => b.key === key);

test('the top level shows one box per top-level name, plus used libraries', () => {
  const view = viewAt(page, []);
  assert.deepEqual(view.boxes.map((b) => b.key), ['cart', 'checkout', 'pricing', 'shop']);
  assert.deepEqual(view.libraries.map((l) => l.key), ['lib:zod']);
});

test('only the libraries in use are shown, in alphabetical order whatever order the page has them in', () => {
  const libraries = [{ id: 'lib:zod', name: 'zod' }, { id: 'lib:unused', name: 'unused' }, { id: 'lib:axios', name: 'axios' }];
  const modules = page.modules.map((m) => (m.id === 'src/pricing.ts' ? { ...m, uses: [...m.uses, 'lib:axios'] } : m));
  const view = viewAt({ ...page, libraries, modules }, []);
  assert.deepEqual(view.libraries.map((l) => l.name), ['axios', 'zod']);
  assert.deepEqual(box(view, 'pricing').uses.on, ['cart', 'lib:axios']);
});

test("a folder that is also a module is one box with its folder's pooled lamp", () => {
  const cart = box(viewAt(page, []), 'cart');
  assert.equal(cart.kind, 'both');
  assert.equal(cart.moduleId, 'src/cart/index.ts');
  assert.equal(cart.grade, 'amber');
  assert.deepEqual(cart.pool, page.folders.cart);
  assert.deepEqual(cart.worst, { label: 'basket', grade: 'amber', score: 9 });
  assert.equal(cart.label, 'cart/ ›');
  assert.equal(cart.detail, '2 modules · 1 measured');
  assert.equal(cart.stats, null);
});

// A pooled folder can be green with a red module inside: the box names the red
// module count so the hotspot is not hidden; a red folder needs no such hint.
const pooled = (folderGrade) => ({ ...page, libraries: [], folders: {
  orders: { grade: folderGrade, stats: { mu: 4, sigma: 3.6, max: 13 }, functions: 4 } }, modules: [
  { id: 'o/cart', tree: ['orders', 'cart'], name: 'cart', source: '', grade: 'green', stats: { mu: 2, sigma: 1, max: 3 }, functions: [], uses: [] },
  { id: 'o/pay', tree: ['orders', 'pay'], name: 'pay', source: '', grade: 'red', stats: { mu: 13, sigma: 0, max: 13 }, functions: [], uses: [] },
  { id: 'o/x', tree: ['orders', 'x', 'y'], name: 'y', source: '', grade: 'unlit', functions: [], uses: [] },
] });

test('a folder takes its grade from the page data, not its worst module', () => {
  const orders = box(viewAt(pooled('green'), []), 'orders');
  assert.equal(orders.grade, 'green');
  assert.deepEqual(orders.worst, { label: 'pay', grade: 'red', score: 13 });
  assert.equal(orders.detail, '3 modules · 2 measured · 1 red');
  assert.equal(box(viewAt(pooled('red'), []), 'orders').detail, '3 modules · 2 measured');
});

test('a folder with no data is unlit and names no worst module', () => {
  const orders = box(viewAt({ ...pooled('green'), folders: {} }, ['orders']), 'orders/x');
  assert.equal(orders.grade, 'unlit');
  assert.equal(orders.worst, null);
  assert.equal(orders.pool, null);
});

test('a folder holding one module says so in the singular', () => {
  const one = { ...page, libraries: [], modules: [
    { id: 'cmd/app', tree: ['cmd', 'app'], name: 'app', source: 'cmd/app', grade: 'green', functions: [], uses: [] },
  ] };
  const cmd = box(viewAt(one, []), 'cmd');
  assert.equal(cmd.detail, '1 module · 1 measured');
  // with no module of its own it is a folder and nothing else
  assert.equal(cmd.kind, 'folder');
  assert.equal(cmd.moduleId, null);
});

test('of two modules that score the same, a folder names the first as its worst', () => {
  const module = (name) => ({ id: `lib/${name}`, tree: ['lib', name], name, source: `lib/${name}`, grade: 'amber',
    stats: { mu: 6, sigma: 3, max: 9 }, functions: [], uses: [] });
  const tied = { ...page, libraries: [], modules: [module('early'), module('late')] };
  assert.equal(box(viewAt(tied, []), 'lib').worst.label, 'early');
});

test('a plain module box carries its stats', () => {
  const checkout = box(viewAt(page, []), 'checkout');
  assert.equal(checkout.kind, 'module');
  assert.deepEqual([checkout.pool, checkout.worst], [null, null]); // those are a folder's
  assert.equal(checkout.grade, 'red');
  assert.equal(checkout.stats.mu, 16);
});

test('arrows are merged to one per pair of boxes and skip a box importing itself', () => {
  const arrows = viewAt(page, []).arrows.map((a) => `${a.from}>${a.to}`).sort();
  assert.deepEqual(arrows, ['checkout>cart', 'checkout>lib:zod', 'checkout>pricing', 'pricing>cart', 'shop>checkout']);
});

test('a merged arrow keeps the module imports it stands for, named inside the folder in view', () => {
  const imports = (view, from, to) => view.arrows.find((a) => a.from === from && a.to === to).imports;
  assert.deepEqual(imports(viewAt(page, []), 'checkout', 'cart'), [{ from: 'checkout', to: 'cart/basket' }]);
  assert.deepEqual(imports(viewAt(page, []), 'checkout', 'lib:zod'), [{ from: 'checkout', to: 'zod' }]);
  // inside cart/, the folder's own module goes by its name
  assert.deepEqual(imports(viewAt(page, ['cart']), 'cart', 'cart/basket'), [{ from: 'cart', to: 'basket' }]);
  const two = { libraries: [], modules: [
    { id: 'o/pay', tree: ['orders', 'pay'], grade: 'unlit', uses: ['m/fx', 'm'], functions: [] },
    { id: 'o/cart', tree: ['orders', 'cart'], grade: 'unlit', uses: ['m'], functions: [] },
    { id: 'm', tree: ['money'], grade: 'unlit', uses: [], functions: [] },
    { id: 'm/fx', tree: ['money', 'fx'], grade: 'unlit', uses: [], functions: [] }] };
  assert.deepEqual(imports(viewAt(two, []), 'orders', 'money'), [
    { from: 'orders/cart', to: 'money' }, { from: 'orders/pay', to: 'money' }, { from: 'orders/pay', to: 'money/fx' }]);
});

test('inside a folder, its own module is a box and outside partners become badge counts', () => {
  const view = viewAt(page, ['cart']);
  assert.deepEqual(view.boxes.map((b) => b.key), ['cart', 'cart/basket']);
  assert.equal(box(view, 'cart').kind, 'module');
  const basket = box(view, 'cart/basket');
  assert.deepEqual(basket.usedBy, { on: ['cart'], off: ['checkout', 'pricing'], bad: ['pricing'], kinds: { pricing: ['implements'] } });
  assert.deepEqual(basket.uses, { on: [], off: [], bad: [], kinds: {} });
  assert.deepEqual(view.libraries, []);
});

test('an import that breaks the dependency rule marks its arrow and the boxes at both ends', () => {
  const view = viewAt(page, []);
  const arrow = (from, to) => view.arrows.find((a) => a.from === from && a.to === to);
  assert.equal(arrow('pricing', 'cart').breaks, true);
  assert.deepEqual(arrow('pricing', 'cart').imports, [{ from: 'pricing', to: 'cart/basket', breaks: true, kind: 'implements' }]);
  assert.equal(arrow('checkout', 'cart').breaks, undefined);
  assert.deepEqual(box(view, 'pricing').uses.bad, ['cart']);
  assert.deepEqual(box(view, 'cart').usedBy.bad, ['pricing']);
  assert.deepEqual(box(view, 'checkout').uses.bad, []);
  assert.deepEqual([view.levels, view.breaks], [3, 1]);
  // inside cart/ the arrow is off screen, but the legend's count is the whole repo's
  assert.equal(viewAt(page, ['cart']).breaks, 1);
});

// orders/ holds a (level 2) and b (level 1); deep under shared/ sits x (level 1); a also uses a library.
// a's imports of b and x break the rule; its import of c, in its own level, does not.
const ruled = { levels: 2, libraries: [{ id: 'lib:zod', name: 'zod' }], modules: [
  { id: 'o/a', tree: ['orders', 'a'], grade: 'unlit', level: 2, uses: ['lib:zod', 'o/b', 'o/c', 's/x'], breaks: ['o/b', 's/x'], functions: [] },
  { id: 'o/b', tree: ['orders', 'b'], grade: 'unlit', level: 1, uses: [], functions: [] },
  { id: 'o/c', tree: ['orders', 'c'], grade: 'unlit', level: 2, uses: [], functions: [] },
  { id: 's/x', tree: ['shared', 'deep', 'x'], grade: 'unlit', level: 1, uses: [], functions: [] }] };

test('only the imports that break the rule are marked: not a module\'s other imports, and never a library', () => {
  const view = viewAt(ruled, ['orders']);
  const arrow = (to) => view.arrows.find((a) => a.from === 'orders/a' && a.to === to);
  assert.equal(arrow('orders/b').breaks, true); // marked below the top level too
  assert.equal(arrow('orders/c').breaks, undefined);
  assert.equal(arrow('lib:zod').breaks, undefined);
  assert.deepEqual(arrow('lib:zod').imports, [{ from: 'a', to: 'zod' }]);
  assert.deepEqual(box(view, 'orders/a').uses.bad, ['orders/b', 'shared']);
  assert.deepEqual(box(view, 'orders/c').usedBy.bad, []);
});

test('a break to or from outside this folder marks the partner by the name it is listed under', () => {
  const a = box(viewAt(ruled, ['orders']), 'orders/a');
  assert.deepEqual(a.uses.off, ['shared']);
  assert.ok(a.uses.bad.includes('shared'));
  const x = box(viewAt(ruled, ['shared']), 'shared/deep');
  assert.deepEqual(x.usedBy, { on: [], off: ['orders'], bad: ['orders'], kinds: {} });
});

test('a folder box counts the breaks hidden inside it, and the legend counts imports, not arrows', () => {
  const top = viewAt(ruled, []);
  assert.equal(box(top, 'orders').hidden, 1); // a → b, both inside orders/
  assert.equal(box(top, 'orders').detail, '3 modules · 0 measured · ✗ 1 rule break inside');
  assert.equal(box(top, 'shared').hidden, 0);
  assert.equal(box(top, 'shared').detail, '1 module · 0 measured');
  assert.equal(top.breaks, 2); // two imports, though only orders/ → shared/ is an arrow here
  assert.equal(top.arrows.filter((x) => x.breaks).length, 1);
  assert.equal(viewAt(ruled, ['orders']).breaks, 2);
});

test('a page without levels has no rule to break, and breaking imports lead an arrow\'s list', () => {
  const plain = { ...page, levels: undefined, modules: page.modules.map((m) => ({ ...m, breaks: undefined, level: undefined })) };
  assert.deepEqual([viewAt(plain, []).levels, viewAt(plain, []).breaks], [0, 0]);
  const two = { libraries: [], levels: 2, modules: [
    { id: 'o/a', tree: ['orders', 'a'], grade: 'unlit', uses: ['m'], functions: [] },
    { id: 'o/z', tree: ['orders', 'z'], grade: 'unlit', uses: ['m'], breaks: ['m'], functions: [] },
    { id: 'm', tree: ['money'], grade: 'unlit', uses: [], functions: [] }] };
  assert.deepEqual(viewAt(two, []).arrows[0].imports, [
    { from: 'orders/z', to: 'money', breaks: true }, { from: 'orders/a', to: 'money' }]);
});

test('an import that inherits or implements carries its kind to the arrow and to the boxes at both ends', () => {
  const view = viewAt(page, []);
  const arrow = (from, to) => view.arrows.find((a) => a.from === from && a.to === to);
  assert.equal(arrow('checkout', 'pricing').isa, true);
  assert.deepEqual(arrow('checkout', 'pricing').imports, [{ from: 'checkout', to: 'pricing', kind: 'inherits' }]);
  assert.equal(arrow('checkout', 'cart').isa, undefined);
  assert.deepEqual(arrow('checkout', 'cart').imports, [{ from: 'checkout', to: 'cart/basket' }]);
  assert.deepEqual(box(view, 'checkout').uses.kinds, { pricing: ['inherits'] });
  assert.deepEqual(box(view, 'pricing').usedBy.kinds, { checkout: ['inherits'] });
  assert.deepEqual(box(view, 'pricing').uses.kinds, { cart: ['implements'] });
  assert.equal(view.isa, true);
  // a folder that does both to another names both, and a page with neither has no mark to explain
  const both = { libraries: [], modules: [
    { id: 'z/a', tree: ['zoo', 'a'], grade: 'unlit', uses: ['b/x'], kinds: { 'b/x': 'inherits' }, functions: [] },
    { id: 'z/b', tree: ['zoo', 'b'], grade: 'unlit', uses: ['b/x', 'b/y'], kinds: { 'b/x': 'implements' }, functions: [] },
    { id: 'b/x', tree: ['base', 'x'], grade: 'unlit', uses: [], functions: [] },
    { id: 'b/y', tree: ['base', 'y'], grade: 'unlit', uses: [], functions: [] }] };
  assert.deepEqual(box(viewAt(both, []), 'zoo').uses.kinds, { base: ['implements', 'inherits'] });
  assert.deepEqual(box(viewAt(both, ['zoo']), 'zoo/a').uses.kinds, { base: ['inherits'] }); // outside partners too
  const plain = { ...both, modules: both.modules.map((m) => ({ ...m, kinds: undefined })) };
  assert.equal(viewAt(plain, []).isa, false);
  assert.equal(viewAt(plain, []).arrows[0].isa, undefined);
});

test('a module or folder named like something every object has is only itself', () => {
  // none of these has a kind or a pooled grade, though {}.toString and {}.constructor exist
  const odd = { libraries: [], folders: {}, modules: [
    { id: 'a', tree: ['a'], grade: 'unlit', uses: ['toString', 'constructor/x', '__proto__'], kinds: {}, functions: [] },
    { id: 'toString', tree: ['toString'], grade: 'unlit', uses: [], functions: [] },
    { id: '__proto__', tree: ['__proto__'], grade: 'unlit', uses: [], functions: [] },
    { id: 'constructor/x', tree: ['constructor', 'x'], grade: 'unlit', uses: [], functions: [] }] };
  const view = viewAt(odd, []);
  assert.deepEqual(view.arrows.map((a) => [a.to, a.isa, a.imports[0].kind]),
    [['toString', undefined, undefined], ['constructor', undefined, undefined], ['__proto__', undefined, undefined]]);
  assert.deepEqual(box(view, 'a').uses.kinds, {});
  assert.deepEqual([box(view, 'constructor').grade, box(view, 'constructor').pool], ['unlit', null]);
  assert.deepEqual(view.counts, { red: 0, amber: 0, green: 0, unlit: 4 });
  // and a kind such a module does have is found under its name
  odd.modules[0].kinds = { toString: 'inherits' };
  assert.deepEqual(box(viewAt(odd, []), 'a').uses.kinds, { toString: ['inherits'] });
  assert.equal(own({ a: 1 }, 'a'), 1);
  assert.equal(own({ a: 1 }, 'valueOf'), undefined);
  assert.equal(own(undefined, 'a'), undefined);
});

test('in an arrow\'s list, imports that break the rule lead, then those that inherit or implement', () => {
  const many = { libraries: [], levels: 2, modules: [
    { id: 'o/a', tree: ['orders', 'a'], grade: 'unlit', uses: ['m'], functions: [] },
    { id: 'o/b', tree: ['orders', 'b'], grade: 'unlit', uses: ['m'], kinds: { m: 'implements' }, functions: [] },
    { id: 'o/c', tree: ['orders', 'c'], grade: 'unlit', uses: ['m'], kinds: { m: 'inherits' }, functions: [] },
    { id: 'o/d', tree: ['orders', 'd'], grade: 'unlit', uses: ['m'], breaks: ['m'], functions: [] },
    { id: 'm', tree: ['money'], grade: 'unlit', uses: [], functions: [] }] };
  assert.deepEqual(viewAt(many, []).arrows[0].imports.map((i) => i.from), ['orders/d', 'orders/b', 'orders/c', 'orders/a']);
});

test('the legend counts boxes at this level by lamp', () => {
  assert.deepEqual(viewAt(page, []).counts, { red: 1, amber: 1, green: 1, unlit: 1 });
});

test('an import cycle gives an arrow each way', () => {
  const cycle = { libraries: [], modules: [
    { id: 'a', tree: ['a'], grade: 'unlit', uses: ['b'], functions: [] },
    { id: 'b', tree: ['b'], grade: 'unlit', uses: ['a'], functions: [] }] };
  assert.deepEqual(viewAt(cycle, []).arrows.map((x) => x.from + x.to).sort(), ['ab', 'ba']);
});

test('shorten keeps both ends of a long name', () => {
  const s = shorten('abcdefghijklmnopqrstuvwxyz0123');
  assert.equal(s.length, 24);
  assert.ok(s.startsWith('abcdefghijkl') && s.endsWith('z0123') && s.includes('…'));
  assert.equal(shorten('short'), 'short');
});

test('folderExists only for folders with modules below them', () => {
  assert.equal(folderExists(page, []), true);
  assert.equal(folderExists(page, ['cart']), true);
  assert.equal(folderExists(page, ['pricing']), false);
  assert.equal(folderExists(page, ['gone']), false);
});

test('boxes are sized to fit their text', () => {
  const cart = box(viewAt(page, []), 'cart');
  assert.ok(cart.width >= 'cart/ ›'.length * GEOMETRY.nameW + 2 * GEOMETRY.padX);
  assert.equal(cart.height, 2 * GEOMETRY.line + 2 * GEOMETRY.padY);
  assert.equal(box(viewAt(page, []), 'shop').height, GEOMETRY.line + 2 * GEOMETRY.padY);
});

test('a proposal is the same page with its modules in other folders', () => {
  const before = JSON.stringify(page);
  const sales = proposed(page, 'sales-as-one');
  assert.deepEqual(sales.proposal, { id: 'sales-as-one', name: 'Sales as one', moved: 3, omitted: 1 });
  // the modules it moves are where it puts them, the one it leaves out is gone, and the rest stay
  assert.deepEqual(Object.fromEntries(sales.modules.map((m) => [m.id, m.tree.join('/')])), {
    'src/cart/basket.ts': 'sales/cart/basket', 'src/cart/index.ts': 'sales/cart', 'src/checkout.ts': 'checkout', 'src/pricing.ts': 'sales/pricing',
  });
  assert.equal(sales.folders, page.proposals[0].folders);
  assert.equal(sales.repo, page.repo);
  // what the page knows of files changed since the tests ran, a proposal knows too
  assert.deepEqual(proposed({ ...page, stale: ['src/checkout.ts'] }, 'sales-as-one').stale, ['src/checkout.ts']);
  assert.equal(JSON.stringify(page), before); // the page as built is left as it was
  assert.equal(proposed(page, 'no-such'), null);
  assert.equal(proposed({ ...page, proposals: undefined }, 'sales-as-one'), null);

  // its views are made like any other: sales/ is a folder with the proposal's own grade
  const top = viewAt(sales, []);
  assert.deepEqual(top.boxes.map((b) => b.key), ['checkout', 'sales']);
  assert.equal(box(top, 'sales').kind, 'folder');
  assert.deepEqual(box(top, 'sales').pool, page.proposals[0].folders.sales);
  assert.equal(box(top, 'sales').modules, 3);
  assert.deepEqual(top.arrows.map((a) => `${a.from} → ${a.to}`).sort(), ['checkout → lib:zod', 'checkout → sales']);
  // pricing's import of the basket breaks the rule; both ends are now inside sales/
  assert.equal(box(top, 'sales').hidden, 1);
  assert.equal(top.breaks, 1);
  const inside = viewAt(sales, ['sales']);
  assert.deepEqual(inside.boxes.map((b) => [b.key, b.kind]), [['sales/cart', 'both'], ['sales/pricing', 'module']]);
  assert.equal(inside.arrows[0].breaks, true);
  assert.equal(folderExists(sales, ['sales', 'cart']), true);
  assert.equal(folderExists(sales, ['cart']), false);
});

test('a module a proposal leaves out takes with it what was said of imports that reach it', () => {
  const mod = (id, more) => ({ id, tree: [id], name: id, source: id, grade: 'unlit', functions: [], uses: [], ...more });
  const data = {
    repo: 'r', levels: 2, libraries: [], folders: {}, modules: [
      mod('a', { uses: ['b', 'c'], breaks: ['b', 'c'] }), mod('b', { uses: ['c'] }), mod('c', { uses: ['a'], breaks: ['a'] }),
    ],
    proposals: [
      { id: 'no-b', name: 'No b', trees: {}, omit: ['b'], folders: {} },
      { id: 'all', name: 'All', trees: { toString: ['x'] }, folders: {} },
    ],
  };
  const page = proposed(data, 'no-b');
  assert.deepEqual(page.modules.map((m) => [m.id, m.breaks]), [['a', ['c']], ['c', ['a']]]);
  const view = viewAt(page, []);
  assert.deepEqual(view.boxes.map((b) => b.key), ['a', 'c']);
  assert.equal(view.breaks, 2); // of the three breaks as built, the one into b is gone with it
  assert.deepEqual(view.arrows.map((a) => `${a.from} → ${a.to}`), ['a → c', 'c → a']);
  // a proposal that leaves nothing out says so, and a module with no breaks gains none
  const all = proposed(data, 'all');
  assert.equal(all.proposal.omitted, 0);
  assert.equal('breaks' in all.modules[1], false);
  assert.deepEqual(all.modules.map((m) => m.tree), [['a'], ['b'], ['c']]);
  // a module named as something every object has is moved only when the proposal says so
  const odd = { ...data, modules: [...data.modules, mod('constructor')] };
  assert.deepEqual(proposed(odd, 'no-b').modules.at(-1).tree, ['constructor']);
  assert.deepEqual(proposed(odd, 'all').proposal, { id: 'all', name: 'All', moved: 1, omitted: 0 });
  assert.equal(proposed({ ...odd, proposals: [{ id: 'bare', name: 'Bare', folders: {} }] }, 'bare').proposal.moved, 0);
});

test('a module a proposal leaves out takes with it what it was inherited or implemented by', () => {
  const mod = (id, more) => ({ id, tree: [id], name: id, source: id, grade: 'unlit', functions: [], uses: [], ...more });
  const base = { name: 'Base', file: 'b.go', line: 1, grade: 'unlit' };
  const data = {
    repo: 'r', libraries: [], folders: {}, modules: [
      mod('a', { uses: ['b', 'c'], kinds: { b: 'implements' },
        types: [{ name: 'A', file: 'a.go', line: 1, grade: 'unlit', uses: [{ module: 'b', type: 'Base', kind: 'implements' }, { module: 'c', type: 'C' }] }],
        funcs: { grade: 'unlit', uses: [{ module: 'b', type: 'Base' }] } }),
      mod('b', { types: [base] }), mod('c', { types: [{ ...base, name: 'C' }] }),
    ],
    proposals: [{ id: 'no-b', name: 'No b', trees: {}, omit: ['b'], folders: {} }, { id: 'all', name: 'All', trees: {}, folders: {} }],
  };
  // as built, and in a proposal that keeps b, the legend has something to explain
  assert.equal(viewAt(data, []).isa, true);
  assert.equal(viewAt(proposed(data, 'all'), []).isa, true);
  assert.deepEqual(proposed(data, 'all').modules[0], data.modules[0]);
  // with b left out, nothing on the page inherits or implements, and no type of a's uses one of b's
  const page = proposed(data, 'no-b');
  const [a] = page.modules;
  assert.deepEqual(a.kinds, {});
  assert.deepEqual(a.types[0].uses, [{ module: 'c', type: 'C' }]);
  assert.deepEqual(a.funcs.uses, []);
  assert.equal(viewAt(page, []).isa, false);
  assert.equal('types' in page.modules[1] && 'kinds' in page.modules[1], false); // c gains no kinds
});
