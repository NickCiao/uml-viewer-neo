import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { start, fitted, panBy, zoomAt } from './app.js';

const shop = JSON.parse(readFileSync(new URL('./testdata/shop.page.json', import.meta.url)));
// A module that declares a type, so its box opens into a view below it.
const typed = {
  repo: 'zoo', editorPrefix: '', libraries: [], modules: [
    { id: 'zoo/sql', tree: ['sql'], name: 'sql', source: 'sql', grade: 'unlit', functions: [], uses: [],
      types: [{ name: 'Store', file: 'sql/sql.go', line: 3, grade: 'unlit' }] },
  ],
};

// Folders two deep with no module of their own: a/ holds only a/b/, which holds the two modules.
const deep = {
  repo: 'deep', editorPrefix: '', libraries: [], folders: {}, modules: ['c', 'd'].map((name) => (
    { id: `a/b/${name}`, tree: ['a', 'b', name], name, source: `a/b/${name}.js`, grade: 'unlit', functions: [], uses: [] })),
};

// A stand-in for the few parts of the DOM that start() touches. The stage is
// 1000 by 600 pixels and an open card covers 380 of its width.
function fakeDom(page, hash = '') {
  const listening = (o) => {
    o.on = {};
    o.options = {};
    o.addEventListener = (type, fn, options) => { o.on[type] = fn; o.options[type] = options; };
    return o;
  };
  // Setting the diagram's HTML makes a new <svg> element, as a browser does.
  const svgFrom = (html) => {
    const m = /^<svg[^>]* viewBox="([^"]*)"/.exec(html);
    if (!m) return null;
    const attrs = { viewBox: m[1] };
    return {
      clientWidth: 1000, clientHeight: 600,
      getAttribute: (k) => attrs[k],
      setAttribute: (k, v) => { attrs[k] = v; },
      getScreenCTM: () => ({ inverse: () => ({ scale: 0.5 }) }),
    };
  };
  let html = '';
  let svg = null;
  const diagram = listening({
    get innerHTML() { return html; },
    set innerHTML(v) { html = v; svg = svgFrom(v); },
    querySelector: (sel) => (sel === 'svg' ? svg : null),
  });
  const header = listening({ innerHTML: '' });
  const card = listening({ innerHTML: '', hidden: true, offsetWidth: 380 });
  const els = { data: { textContent: JSON.stringify(page) }, header, diagram, card };
  const doc = listening({ getElementById: (id) => els[id] });
  let painted = () => {};
  const win = listening({
    location: { hash, pathname: '/index.html' },
    history: { url: null, replaceState(state, title, url) { Object.assign(this, { state, title, url }); painted(); } },
    // Screen to diagram coordinates: the fake matrix halves both.
    DOMPoint: class {
      constructor(x, y) { this.x = x; this.y = y; }
      matrixTransform(m) { return { x: this.x * m.scale, y: this.y * m.scale }; }
    },
  });
  return {
    doc, win, header, diagram, card,
    svg: () => svg,
    // The diagram's viewBox, as numbers.
    box: () => svg.getAttribute('viewBox').split(' ').map(Number),
    // Runs an action that opens another view, and waits for it to be drawn.
    async after(action) {
      const done = new Promise((resolve) => { painted = resolve; });
      action();
      await done;
    },
  };
}

// An event on the element with the given data attributes, or on nothing when there are none.
const at = (data = {}, more = {}) => ({
  detail: 1, ...more,
  target: { closest: (sel) => {
    const name = /^\[data-(.+)\]$/.exec(sel)[1];
    return name in data ? { dataset: { [name]: data[name] } } : null;
  } },
});
const key = (dom, name) => dom.doc.on.keydown({ key: name });
// The diagram's own viewBox, as it was drawn before it was fitted to the stage.
const drawn = (dom) => /viewBox="([^"]*)"/.exec(dom.diagram.innerHTML)[1].split(' ').map(Number);
const crumbs = (dom) => [...dom.header.innerHTML.matchAll(/data-folder="([^"]*)"/g)].map((m) => m[1]);

async function opened(page, hash) {
  const dom = fakeDom(page, hash);
  await start(dom.doc, dom.win);
  return dom;
}

test('the page opens on the view its link names, fitted to the stage', async () => {
  const top = await opened(shop);
  assert.deepEqual(crumbs(top), ['']);
  assert.equal(top.card.hidden, true);
  assert.equal(top.card.innerHTML, '');
  assert.equal(top.win.history.url, '/index.html'); // nothing to say after the #
  assert.deepEqual([top.win.history.state, top.win.history.title], [null, '']);
  assert.deepEqual(top.box(), fitted(drawn(top), 1000, 600));

  const linked = await opened(shop, '#f=cart&s=cart/basket&a=off');
  assert.deepEqual(crumbs(linked), ['', 'cart']);
  assert.equal(linked.card.hidden, false);
  assert.match(linked.card.innerHTML, /basket<\/h2>/);
  assert.match(linked.header.innerHTML, /arrows off/);
  assert.equal(linked.win.history.url, '#f=cart&s=cart%2Fbasket&a=off');
  // with the card open, the diagram is fitted in the width it leaves
  assert.deepEqual(linked.box(), fitted(drawn(linked), 1000, 600, 380));
});

test('a selection the view does not hold is dropped', async () => {
  const dom = await opened(shop, '#s=cart/basket'); // basket is inside cart/, not at the top
  assert.equal(dom.card.hidden, true);
  assert.equal(dom.win.history.url, '/index.html');
});

test('a click selects a box and shows its card; a click on nothing closes it', async () => {
  const dom = await opened(shop);
  dom.diagram.on.click(at({ key: 'checkout' }));
  assert.equal(dom.card.hidden, false);
  assert.match(dom.card.innerHTML, /checkout<\/h2>/);
  assert.match(dom.diagram.innerHTML, /class="box selected" data-key="checkout"/);
  assert.equal(dom.win.history.url, '#s=checkout');

  dom.diagram.on.click(at({ key: 'lib:zod' }));
  assert.match(dom.card.innerHTML, /outside library/);

  dom.diagram.on.click(at());
  assert.equal(dom.card.hidden, true);
  assert.equal(dom.card.innerHTML, '');
  assert.equal(dom.win.history.url, '/index.html');
});

test('a double-click opens the folder its first click selected', async () => {
  const dom = await opened(shop);
  dom.diagram.on.click(at({ key: 'cart' }));
  dom.diagram.on.click(at({}, { detail: 2 })); // the second click, on whatever is under it by then
  assert.match(dom.card.innerHTML, /cart\/<\/h2>/); // still selected
  await dom.after(() => dom.diagram.on.dblclick(at()));
  assert.deepEqual(crumbs(dom), ['', 'cart']);
  assert.equal(dom.card.hidden, true);
  assert.equal(dom.win.history.url, '#f=cart');
  assert.match(dom.diagram.innerHTML, /data-key="cart\/basket"/);
});

test('a double-click on a module without types, or on nothing, opens nothing', async () => {
  const dom = await opened(shop);
  dom.diagram.on.click(at({ key: 'checkout' }));
  dom.diagram.on.dblclick(at());
  dom.diagram.on.click(at());
  dom.diagram.on.dblclick(at());
  key(dom, 'Enter');
  key(dom, 'x');
  await new Promise((resolve) => { setTimeout(resolve, 20); });
  assert.deepEqual(crumbs(dom), ['']);
});

test('Enter opens the selected box; Esc closes the card, then goes up', async () => {
  const dom = await opened(shop);
  dom.diagram.on.click(at({ key: 'cart' }));
  await dom.after(() => key(dom, 'Enter'));
  assert.deepEqual(crumbs(dom), ['', 'cart']);

  dom.diagram.on.click(at({ key: 'cart/basket' }));
  key(dom, 'Escape');
  assert.equal(dom.card.hidden, true);
  assert.deepEqual(crumbs(dom), ['', 'cart']); // the first Esc only closed the card
  await dom.after(() => key(dom, 'Escape'));
  assert.deepEqual(crumbs(dom), ['']);
  key(dom, 'Escape'); // at the top there is nowhere to go
  assert.equal(dom.win.history.url, '/index.html');
});

test('a folder with no module of its own opens too, and Esc goes up one level at a time', async () => {
  const dom = await opened(deep);
  dom.diagram.on.click(at({ key: 'a' }));
  await dom.after(() => key(dom, 'Enter'));
  assert.deepEqual(crumbs(dom), ['', 'a']);
  dom.diagram.on.click(at({ key: 'a/b' }));
  await dom.after(() => dom.diagram.on.dblclick(at()));
  assert.deepEqual(crumbs(dom), ['', 'a', 'a/b']);
  assert.equal(dom.win.history.url, '#f=a%2Fb');

  await dom.after(() => key(dom, 'Escape'));
  assert.deepEqual(crumbs(dom), ['', 'a']);
  await dom.after(() => key(dom, 'Escape'));
  assert.deepEqual(crumbs(dom), ['']);
});

test('a module that declares types opens into them, by Enter or by its card', async () => {
  const dom = await opened(typed);
  dom.diagram.on.click(at({ key: 'sql' }));
  assert.match(dom.card.innerHTML, /<button data-types="sql">Open<\/button>/);
  await dom.after(() => dom.card.on.click(at({ types: 'sql' })));
  assert.match(dom.header.innerHTML, /<span class="here">sql types<\/span>/);
  assert.equal(dom.win.history.url, '#f=sql&v=types');
  assert.match(dom.diagram.innerHTML, /data-key="Store"/);

  await dom.after(() => key(dom, 'Escape'));
  assert.equal(dom.win.history.url, '/index.html');
  dom.diagram.on.click(at({ key: 'sql' }));
  await dom.after(() => key(dom, 'Enter'));
  assert.equal(dom.win.history.url, '#f=sql&v=types');
});

test('a folder\'s card opens it, and a click elsewhere on the card does nothing', async () => {
  const dom = await opened(shop);
  dom.diagram.on.click(at({ key: 'cart' }));
  dom.card.on.click(at());
  assert.equal(dom.card.hidden, false);
  await dom.after(() => dom.card.on.click(at({ open: 'cart' })));
  assert.deepEqual(crumbs(dom), ['', 'cart']);
});

test('the trail goes back up, and the switch turns the arrows off and on', async () => {
  const dom = await opened(shop, '#f=cart');
  await dom.after(() => dom.header.on.click(at({ folder: '' })));
  assert.deepEqual(crumbs(dom), ['']);
  await dom.after(() => dom.header.on.click(at({ folder: 'cart' })));
  assert.deepEqual(crumbs(dom), ['', 'cart']);
  await dom.after(() => dom.header.on.click(at({ folder: '' })));

  assert.match(dom.diagram.innerHTML, /<path class="arrow/);
  dom.header.on.click(at({ 'toggle-arrows': '' }));
  assert.match(dom.header.innerHTML, /arrows off/);
  assert.doesNotMatch(dom.diagram.innerHTML, /<path class="arrow/);
  assert.equal(dom.win.history.url, '#a=off');
  dom.header.on.click(at({ 'toggle-arrows': '' }));
  assert.match(dom.diagram.innerHTML, /<path class="arrow/);

  const before = dom.header.innerHTML;
  dom.header.on.click(at()); // the header's own background
  assert.equal(dom.header.innerHTML, before);
});

const wheel = (more) => ({ clientX: 0, clientY: 0, deltaX: 0, deltaY: 0, ctrlKey: false, metaKey: false, preventDefault() { this.prevented = true; }, ...more });

test('the wheel pans, and with Ctrl or ⌘ zooms about the pointer; 0 fits the view again', async () => {
  const dom = await opened(shop);
  const fit = dom.box();
  assert.deepEqual(dom.diagram.options.wheel, { passive: false }); // or the page would scroll as well

  // the pointer at (200, 100) on screen is at (100, 50) in the diagram
  const turn = wheel({ ctrlKey: true, deltaY: -100, clientX: 200, clientY: 100 });
  dom.diagram.on.wheel(turn);
  assert.equal(turn.prevented, true);
  const zoomed = zoomAt(fit, Math.exp(0.2), 100, 50);
  assert.deepEqual(dom.box(), zoomed);

  // zoomed in, a pixel of the wheel moves the view by less than a unit
  const perPixel = zoomed[2] / 1000;
  assert.ok(perPixel < 1);
  dom.diagram.on.wheel(wheel({ deltaX: 10, deltaY: 20 }));
  const panned = panBy(zoomed, 10 * perPixel, 20 * perPixel);
  assert.deepEqual(dom.box(), panned);
  dom.diagram.on.wheel(wheel({ metaKey: true, deltaY: 100, clientX: 200, clientY: 100 }));
  const out = zoomAt(panned, Math.exp(-0.2), 100, 50);
  assert.deepEqual(dom.box(), out);

  // a selection repaints the diagram and keeps the zoom, and so does any other key
  dom.diagram.on.click(at({ key: 'checkout' }));
  assert.deepEqual(dom.box(), out);
  dom.diagram.on.click(at());
  key(dom, 'x');
  assert.deepEqual(dom.box(), out);

  key(dom, '0');
  assert.deepEqual(dom.box(), fit);

  // another view is fitted when it opens, however the one before it was left
  dom.diagram.on.wheel(wheel({ ctrlKey: true, deltaY: -100 }));
  dom.diagram.on.click(at({ key: 'cart' }));
  await dom.after(() => key(dom, 'Enter'));
  assert.deepEqual(dom.box(), fitted(drawn(dom), 1000, 600));
});

test('dragging pans, and the click that ends a drag selects nothing', async () => {
  const dom = await opened(shop);
  dom.diagram.on.wheel(wheel({ ctrlKey: true, deltaY: -100 })); // zoomed in, so a pixel is not a unit
  const from = dom.box();
  const perPixel = from[2] / 1000;
  dom.win.on.pointermove({ clientX: 500, clientY: 500 }); // no button down: not a drag
  assert.deepEqual(dom.box(), from);

  dom.diagram.on.pointerdown({ clientX: 100, clientY: 100 });
  dom.win.on.pointermove({ clientX: 102, clientY: 101 }); // a shaky press is still a click
  assert.deepEqual(dom.box(), from);
  dom.win.on.pointermove({ clientX: 102, clientY: 102 }); // four pixels in all, across and down, is a drag
  assert.deepEqual(dom.box(), panBy(from, -2 * perPixel, -2 * perPixel));
  dom.win.on.pointermove({ clientX: 130, clientY: 80 });
  assert.deepEqual(dom.box(), panBy(from, -30 * perPixel, 20 * perPixel));
  dom.win.on.pointermove({ clientX: 101, clientY: 100 }); // back near the start, the drag goes on
  assert.deepEqual(dom.box(), panBy(from, -1 * perPixel, 0));
  dom.win.on.pointerup({});
  dom.diagram.on.click(at({ key: 'checkout' }));
  assert.equal(dom.card.hidden, true);
  dom.win.on.pointermove({ clientX: 300, clientY: 300 }); // the button is up
  assert.deepEqual(dom.box(), panBy(from, -1 * perPixel, 0));

  dom.diagram.on.pointerdown({ clientX: 100, clientY: 100 });
  dom.win.on.pointerup({});
  dom.diagram.on.click(at({ key: 'checkout' }));
  assert.equal(dom.card.hidden, false);
});

test('resizing the window fits the view again, unless it is zoomed or panned', async () => {
  const dom = await opened(shop);
  const content = drawn(dom);
  dom.svg().clientWidth = 1600;
  dom.svg().clientHeight = 900;
  dom.win.on.resize({});
  assert.deepEqual(dom.box(), fitted(content, 1600, 900));

  dom.diagram.on.wheel(wheel({ deltaX: 16 }));
  const panned = dom.box();
  dom.svg().clientWidth = 800;
  dom.win.on.resize({});
  assert.deepEqual(dom.box(), panned);
});

test('a page with nothing to draw still answers the keys, the wheel and the window', async () => {
  const dom = await opened({ ...shop, modules: [], libraries: [] });
  assert.match(dom.diagram.innerHTML, /Nothing to show here/);
  const turned = wheel({ deltaY: 10 });
  dom.diagram.on.wheel(turned);
  assert.equal(turned.prevented, undefined);
  key(dom, '0');
  dom.win.on.resize({});
  dom.diagram.on.pointerdown({ clientX: 1, clientY: 1 });
  dom.win.on.pointermove({ clientX: 90, clientY: 90 });
  dom.win.on.pointerup({});
  dom.diagram.on.click(at());
  assert.equal(dom.card.hidden, true);
});

test('a link to a folder that is gone opens the top with a notice, until another view is opened', async () => {
  const dom = await opened(shop, '#f=gone');
  assert.match(dom.header.innerHTML, /<p class="notice">gone\/ no longer exists in this scan; showing the top level.<\/p>/);
  assert.deepEqual(crumbs(dom), ['']);
  dom.diagram.on.click(at({ key: 'cart' })); // a selection keeps the notice
  assert.match(dom.header.innerHTML, /class="notice"/);
  await dom.after(() => key(dom, 'Enter'));
  assert.doesNotMatch(dom.header.innerHTML, /class="notice"/);

  // the browser's back and forward buttons change the link under the page
  dom.win.location.hash = '#f=nowhere&v=types';
  await dom.after(() => dom.win.on.hashchange({}));
  assert.match(dom.header.innerHTML, /nowhere has no types in this scan/);
  dom.win.location.hash = '#f=cart&s=cart/basket';
  await dom.after(() => dom.win.on.hashchange({}));
  assert.deepEqual(crumbs(dom), ['', 'cart']);
  assert.match(dom.card.innerHTML, /basket<\/h2>/);
  assert.doesNotMatch(dom.header.innerHTML, /class="notice"/);
});

test('the header\'s list opens a proposal at its top, and the code as built again', async () => {
  const dom = await opened(shop, '#f=cart&s=cart/basket');
  await dom.after(() => dom.header.on.click(at({ proposal: 'sales-as-one' })));
  assert.equal(dom.win.history.url, '#p=sales-as-one');
  assert.deepEqual(crumbs(dom), ['']);
  assert.equal(dom.card.hidden, true);
  assert.match(dom.header.innerHTML, /<p class="proposal"><b>Proposal<\/b> Sales as one/);
  assert.match(dom.diagram.innerHTML, /data-key="sales"/);
  assert.doesNotMatch(dom.diagram.innerHTML, /data-key="cart"/);

  // inside it, everything works as it does in the code as built
  dom.diagram.on.click(at({ key: 'sales' }));
  assert.match(dom.card.innerHTML, /sales\/<\/h2>/);
  assert.match(dom.card.innerHTML, /<h3>Contents<\/h3><ul><li>[^/]*<\/span>cart\/ ›<\/li><li>[^/]*<\/span>pricing<\/li><\/ul>/); // the proposal's own
  await dom.after(() => key(dom, 'Enter'));
  assert.deepEqual(crumbs(dom), ['', 'sales']);
  assert.equal(dom.win.history.url, '#p=sales-as-one&f=sales');
  await dom.after(() => key(dom, 'Escape'));
  assert.equal(dom.win.history.url, '#p=sales-as-one');
  key(dom, 'Escape'); // Esc goes up a level; it does not leave the proposal
  assert.equal(dom.win.history.url, '#p=sales-as-one');

  await dom.after(() => dom.header.on.click(at({ proposal: '' })));
  assert.equal(dom.win.history.url, '/index.html');
  assert.doesNotMatch(dom.header.innerHTML, /class="proposal"/);
  assert.match(dom.diagram.innerHTML, /data-key="cart"/);
});

test('Esc from a module\'s types in a proposal goes up through the proposal\'s own folders', async () => {
  // As built sql/ is a folder too, with the driver in it. The proposal moves the driver out.
  const mod = (id, tree, more) => ({ id, tree, name: tree.at(-1), source: id, grade: 'unlit', functions: [], uses: [], ...more });
  const data = {
    repo: 'zoo', editorPrefix: '', libraries: [], folders: {},
    modules: [
      mod('zoo/sql', ['sql'], { types: [{ name: 'Store', file: 'sql/sql.go', line: 3, grade: 'unlit' }] }),
      mod('zoo/sql/driver', ['sql', 'driver']),
    ],
    proposals: [{ id: 'apart', name: 'Apart', trees: { 'zoo/sql/driver': ['tools', 'driver'] }, folders: {} }],
  };
  const built = await opened(data, '#f=sql&v=types');
  await built.after(() => key(built, 'Escape'));
  assert.equal(built.win.history.url, '#f=sql');

  const dom = await opened(data, '#p=apart&f=sql&v=types');
  assert.match(dom.diagram.innerHTML, /data-key="Store"/);
  await dom.after(() => key(dom, 'Escape'));
  assert.equal(dom.win.history.url, '#p=apart');
  assert.deepEqual(crumbs(dom), ['']);
});

test('a link opens a proposal, and one to a proposal that is gone opens the code as built', async () => {
  const dom = await opened(shop, '#p=sales-as-one&f=sales&s=sales/pricing');
  assert.deepEqual(crumbs(dom), ['', 'sales']);
  assert.match(dom.card.innerHTML, /pricing<\/h2>/);
  assert.equal(dom.win.history.url, '#p=sales-as-one&f=sales&s=sales%2Fpricing');

  dom.win.location.hash = '#p=dropped&f=sales';
  await dom.after(() => dom.win.on.hashchange({}));
  assert.match(dom.header.innerHTML, /<p class="notice">This scan has no proposal &quot;dropped&quot;; showing the code as built.<\/p>/);
  assert.equal(dom.win.history.url, '/index.html');
  assert.match(dom.diagram.innerHTML, /data-key="cart"/);

  dom.win.location.hash = '#p=sales-as-one';
  await dom.after(() => dom.win.on.hashchange({}));
  assert.match(dom.diagram.innerHTML, /data-key="sales"/);
  assert.doesNotMatch(dom.header.innerHTML, /class="notice"/);

  // A link that names no proposal is to the code as built, whichever diagram is open when it comes:
  // a folder only the code has opens, and one only the proposal has is gone.
  dom.win.location.hash = '#f=cart';
  await dom.after(() => dom.win.on.hashchange({}));
  assert.deepEqual(crumbs(dom), ['', 'cart']);
  assert.doesNotMatch(dom.header.innerHTML, /class="notice"|class="proposal"/);
  dom.win.location.hash = '#p=sales-as-one';
  await dom.after(() => dom.win.on.hashchange({}));
  dom.win.location.hash = '#f=sales';
  await dom.after(() => dom.win.on.hashchange({}));
  assert.deepEqual(crumbs(dom), ['']);
  assert.match(dom.header.innerHTML, /<p class="notice">[^<]*sales/);
  assert.match(dom.diagram.innerHTML, /data-key="cart"/);
});
