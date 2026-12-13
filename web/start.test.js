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

// The links and buttons in a piece of HTML, as far as the page asks about
// them: what each is, what it carries, and its attributes as they are written.
// focus() is the keyboard coming to one, by Tab or by the page's own doing:
// the browser then shows where it is, and scrolls there unless told not to.
const controlsIn = (html, doc) => [...html.matchAll(/<(a|button)\b([^>]*)>/g)].map(([, tag, written]) => {
  const attrs = Object.fromEntries([...written.matchAll(/([\w-]+)(?:="([^"]*)")?/g)].map(([, name, value]) => [name, value ?? '']));
  const dataset = Object.fromEntries(Object.entries(attrs).filter(([name]) => name.startsWith('data-'))
    .map(([name, value]) => [name.slice(5).replace(/-(\w)/g, (_, c) => c.toUpperCase()), value]));
  const el = { tagName: tag.toUpperCase(), dataset, getAttribute: (name) => (name in attrs ? attrs[name] : null),
    focus: (how = {}) => Object.assign(doc, { activeElement: el, shown: true, scrolledTo: how.preventScroll ? doc.scrolledTo : el }),
    matches: (sel) => sel === ':focus-visible' && doc.activeElement === el && doc.shown,
    closest: (sel) => (sel === 'a, button' ? el : null) };
  return el;
});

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
  // Setting the header's HTML, or the card's, makes new links and buttons,
  // and the one that had the keyboard is gone: the body has it then.
  const part = (more) => {
    let written = '';
    let controls = [];
    return listening(Object.defineProperties(more, {
      innerHTML: {
        get: () => written,
        set: (v) => {
          if (controls.includes(doc.activeElement)) doc.activeElement = doc.body;
          written = v;
          controls = controlsIn(v, doc);
        },
      },
      querySelectorAll: { value: (sel) => (sel === 'a, button' ? controls : []) },
    }));
  };
  const header = part({});
  const card = part({ hidden: true, offsetWidth: 380 });
  const els = { data: { textContent: JSON.stringify(page) }, header, diagram, card };
  const body = { dataset: {}, closest: () => null };
  const doc = listening({ getElementById: (id) => els[id], body, activeElement: body });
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
    // A click of the mouse on a link or button: it has the focus, and the browser does not show it.
    pressed: (el) => Object.assign(doc, { activeElement: el, shown: false }),
    // The header's or the card's link or button that carries the given data, or leads to the given address.
    control: (part, data) => part.querySelectorAll('a, button').find((el) => (
      typeof data === 'string' ? el.getAttribute('href') === data : Object.keys(data).every((name) => el.dataset[name] === data[name]))),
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

// An event on the element with the given data attributes, or on nothing when
// there are none. It notes whether the page kept the browser from acting on it.
const at = (data = {}, more = {}) => ({
  detail: 1, ...more,
  prevented: false,
  preventDefault() { this.prevented = true; },
  target: { closest: (sel) => {
    const name = /^\[data-(.+)\]$/.exec(sel)[1];
    return name in data ? { dataset: { [name]: data[name] } } : null;
  } },
});
// A key, pressed where the keyboard is: on the body unless a link or button has it.
const key = (dom, name) => dom.doc.on.keydown({ key: name, target: dom.doc.activeElement });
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
  assert.match(dom.header.innerHTML, /<span class="here" aria-current="page">sql types<\/span>/);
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

  // 0 fits it again, also while a link of the header has the keyboard
  dom.control(dom.header, { folder: '' }).focus();
  key(dom, '0');
  assert.deepEqual(dom.box(), fit);
  dom.doc.activeElement = dom.doc.body;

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

test('a plain click on a link of the header is followed in the page; one that asks for a new tab is the browser\'s', async () => {
  const dom = await opened(shop, '#f=cart');
  for (const held of ['ctrlKey', 'metaKey', 'shiftKey']) {
    for (const link of [{ folder: '' }, { proposal: 'sales-as-one' }]) {
      const click = at(link, { [held]: true });
      dom.header.on.click(click);
      assert.equal(click.prevented, false, held);
    }
  }
  // the page went nowhere: its next paint is of the folder it was in.
  // The switch is no link: it is pressed whatever is held.
  dom.header.on.click(at({ 'toggle-arrows': '' }, { ctrlKey: true }));
  assert.equal(dom.win.history.url, '#f=cart&a=off');

  const up = at({ folder: '' });
  await dom.after(() => dom.header.on.click(up));
  assert.equal(up.prevented, true);
  assert.equal(dom.win.history.url, '#a=off');
  // Alt asks for no new tab: a browser would save the page to a file, so the click is followed here
  const other = at({ proposal: 'sales-as-one' }, { altKey: true });
  await dom.after(() => dom.header.on.click(other));
  assert.equal(other.prevented, true);
  assert.equal(dom.win.history.url, '#p=sales-as-one&a=off');
  // what is no link of the page's is left to the browser
  const [button, background] = [at({ 'toggle-arrows': '' }), at()];
  dom.header.on.click(button);
  dom.header.on.click(background);
  assert.deepEqual([button.prevented, background.prevented], [false, false]);
});

test('Enter on a link or a button is theirs, and does not open the selected box as well', async () => {
  const dom = await opened(shop);
  dom.diagram.on.click(at({ key: 'cart' }));
  for (const [part, data] of [[dom.header, { toggleArrows: '' }], [dom.header, { folder: '' }], [dom.card, { open: 'cart' }]]) {
    dom.control(part, data).focus();
    key(dom, 'Enter');
  }
  // nothing was opened: the next paint is of the top, with the box still selected
  dom.header.on.click(at({ 'toggle-arrows': '' }));
  assert.equal(dom.win.history.url, '#s=cart&a=off');
  // the other keys are the page's wherever the keyboard is, and Enter is when no link or button has it
  key(dom, 'Escape');
  assert.equal(dom.win.history.url, '#a=off');
  dom.diagram.on.click(at({ key: 'cart' }));
  dom.doc.activeElement = dom.doc.body;
  await dom.after(() => key(dom, 'Enter'));
  assert.equal(dom.win.history.url, '#f=cart&a=off');
  // and when a script sends the key to the document, which is inside nothing
  await dom.after(() => key(dom, 'Escape'));
  dom.diagram.on.click(at({ key: 'cart' }));
  assert.equal(dom.win.history.url, '#s=cart&a=off');
  await dom.after(() => dom.doc.on.keydown({ key: 'Enter', target: {} }));
  assert.equal(dom.win.history.url, '#f=cart&a=off');
});

test('the link or button that has the keyboard has it still when the page is painted anew', async () => {
  const dom = await opened(shop, '#f=cart');
  const has = () => dom.doc.activeElement;
  const toggle = () => dom.header.on.click(at({ 'toggle-arrows': '' }));
  toggle();
  assert.equal(has(), dom.doc.body); // nothing had it, and nothing is given it

  // the switch, pressed: a new button is in its place, and has the keyboard
  const pressed = dom.control(dom.header, { toggleArrows: '' });
  pressed.focus();
  toggle();
  assert.notEqual(has(), pressed);
  assert.equal(has(), dom.control(dom.header, { toggleArrows: '' }));

  // a link is known by what it is for: where it leads changes with the switch
  dom.control(dom.header, { folder: 'cart' }).focus();
  assert.equal(has().getAttribute('href'), '#f=cart');
  toggle();
  assert.equal(has(), dom.control(dom.header, { folder: 'cart' }));
  assert.equal(has().getAttribute('href'), '#f=cart&amp;a=off');
  // followed, the link to the top is there again; the one to the folder left behind is not
  dom.control(dom.header, { folder: '' }).focus();
  await dom.after(() => dom.header.on.click(at({ folder: '' })));
  assert.equal(has(), dom.control(dom.header, { folder: '' }));
  dom.diagram.on.click(at({ key: 'cart' }));
  await dom.after(() => dom.card.on.click(at({ open: 'cart' })));
  dom.control(dom.header, { folder: 'cart' }).focus();
  await dom.after(() => dom.header.on.click(at({ folder: '' })));
  assert.equal(has(), dom.doc.body);

  // in the card too: a button by what it is for, and a link, which carries nothing, by where it leads
  dom.diagram.on.click(at({ key: 'cart' }));
  dom.control(dom.card, { open: 'cart' }).focus();
  toggle();
  assert.equal(has(), dom.control(dom.card, { open: 'cart' }));
  dom.diagram.on.click(at({ key: 'pricing' }));
  const links = dom.card.querySelectorAll('a, button').filter((el) => el.tagName === 'A').map((el) => el.getAttribute('href'));
  assert.ok(links.length > 1 && links[1] !== links[0], `${links}`);
  dom.control(dom.card, links[1]).focus();
  toggle();
  assert.equal(has(), dom.control(dom.card, links[1]));
  assert.equal(has().getAttribute('href'), links[1]);
  // it is given the keyboard where it is: the card is not scrolled back to it
  dom.doc.scrolledTo = null;
  toggle();
  assert.equal(has(), dom.control(dom.card, links[1]));
  assert.equal(dom.doc.scrolledTo, null);

  // one the mouse was pressed on has the focus, but nobody is typing there: it is let go
  dom.pressed(dom.control(dom.header, { toggleArrows: '' }));
  toggle();
  assert.equal(has(), dom.doc.body);
});

test('of two links of the card that lead to one place, the one that had the keyboard keeps it', async () => {
  // two functions on one line of a file
  const page = structuredClone(shop);
  const pricing = page.modules.find((m) => m.name === 'pricing');
  pricing.functions = [1, 1, 2].map((line, i) => ({ ...pricing.functions[0], name: `f${i}`, line }));
  const dom = await opened(page, '#s=pricing');
  const links = () => dom.card.querySelectorAll('a, button').filter((el) => /:\d$/.test(el.getAttribute('href') ?? ''));
  assert.deepEqual(links().map((el) => el.getAttribute('href').slice(-2)), [':1', ':1', ':2']);
  for (const nth of [1, 0, 2]) {
    links()[nth].focus();
    dom.header.on.click(at({ 'toggle-arrows': '' }));
    assert.equal(dom.doc.activeElement, links()[nth], `link ${nth}`);
  }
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

// A page that umlv --serve serves: its body says where the scans after its
// own are told and which scan it holds, and a stand-in for the browser's
// EventSource hands the test what the page listens for there.
function servedDom(page, hash) {
  const dom = fakeDom(page, hash);
  Object.assign(dom.doc.body.dataset, { live: 'events', scan: 'abc' });
  dom.sources = [];
  dom.win.EventSource = class {
    constructor(url) { this.url = url; this.on = {}; this.closed = false; dom.sources.push(this); }
    addEventListener(type, fn) { this.on[type] = fn; }
    close() { this.closed = true; }
  };
  // every paint is counted, to tell a draw that painted from one that gave way
  dom.paints = 0;
  const { replaceState } = dom.win.history;
  dom.win.history.replaceState = function replace(...args) { dom.paints += 1; return replaceState.apply(this, args); };
  return dom;
}

async function served(page, hash) {
  const dom = servedDom(page, hash);
  await start(dom.doc, dom.win);
  return dom;
}

const scan = (page, change) => ({ data: JSON.stringify(change(structuredClone(page))) });
const notices = (dom) => [...dom.header.innerHTML.matchAll(/<p class="notice">([^<]*)<\/p>/g)].map((m) => m[1]);
const LIVE = /· <span class="label">live<\/span><\/div>/;

test('a page that nothing serves follows nothing', async () => {
  const dom = fakeDom(shop);
  dom.win.EventSource = class { constructor() { throw new Error('a page opened from a file asked for events'); } };
  await start(dom.doc, dom.win);
  assert.doesNotMatch(dom.header.innerHTML, LIVE);
});

test('a served page draws each scan in place: the same view, card, zoom and pan', async () => {
  const dom = await served(shop, '#f=cart&s=cart/basket');
  const [source] = dom.sources;
  assert.equal(dom.sources.length, 1);
  assert.equal(source.url, 'events?since=abc');
  assert.doesNotMatch(dom.header.innerHTML, LIVE); // not before the server has answered
  source.on.open();
  assert.match(dom.header.innerHTML, LIVE);

  dom.diagram.on.wheel({ ctrlKey: true, deltaY: -200, clientX: 500, clientY: 300, preventDefault() {} });
  const zoomed = dom.box();
  assert.match(dom.card.innerHTML, /Basket\.full/);
  const before = dom.header.innerHTML;

  // the basket's long function is split in two, a minute later
  await dom.after(() => source.on.page(scan(shop, (page) => {
    page.scannedAt = '2026-09-30T20:01:00Z';
    const basket = page.modules.find((m) => m.id === 'src/cart/basket.ts');
    basket.functions = basket.functions.map((f) => (f.name === 'Basket.full' ? { ...f, name: 'Basket.brimming' } : f));
    return page;
  })));
  assert.deepEqual(crumbs(dom), ['', 'cart']);
  assert.match(dom.card.innerHTML, /basket<\/h2>/);
  assert.match(dom.card.innerHTML, /Basket\.brimming/);
  assert.doesNotMatch(dom.card.innerHTML, /Basket\.full/);
  assert.deepEqual(dom.box(), zoomed);
  assert.notEqual(dom.header.innerHTML, before); // the time it was scanned
  assert.match(dom.header.innerHTML, LIVE);
  assert.deepEqual(notices(dom), []);
  assert.equal(dom.win.history.url, '#f=cart&s=cart%2Fbasket');

  // the selected box is gone from the next scan, its folder is not: the card closes, the view stays
  await dom.after(() => source.on.page(scan(shop, (page) => {
    page.modules.find((m) => m.id === 'src/cart/basket.ts').tree = ['cart', 'trolley'];
    return page;
  })));
  assert.deepEqual(crumbs(dom), ['', 'cart']);
  assert.equal(dom.card.hidden, true);
  assert.equal(dom.win.history.url, '#f=cart');
  assert.deepEqual(dom.box(), zoomed);

  // the folder is gone from the scan after that: the top level, fitted, with a notice
  await dom.after(() => source.on.page(scan(shop, (page) => {
    page.modules = page.modules.filter((m) => m.id !== 'src/cart/basket.ts');
    return page;
  })));
  assert.deepEqual(crumbs(dom), ['']);
  assert.deepEqual(notices(dom), ['cart/ no longer exists in this scan; showing the top level.']);
  assert.deepEqual(dom.box(), fitted(drawn(dom), 1000, 600));
  assert.equal(dom.win.history.url, '/index.html');
});

test('a served page keeps to its proposal from scan to scan, until the policy drops it', async () => {
  const dom = await served(shop, '#p=sales-as-one&f=sales');
  const [source] = dom.sources;
  await dom.after(() => source.on.page(scan(shop, (page) => ({ ...page, scannedAt: '2026-09-30T20:01:00Z' }))));
  assert.deepEqual(crumbs(dom), ['', 'sales']);
  assert.match(dom.header.innerHTML, /class="proposal"/);

  await dom.after(() => source.on.page(scan(shop, (page) => ({ ...page, proposals: [] }))));
  assert.deepEqual(crumbs(dom), ['']);
  assert.deepEqual(notices(dom), ['This scan has no proposal &quot;sales-as-one&quot;; showing the code as built.']);
  assert.doesNotMatch(dom.header.innerHTML, /class="proposal"/);
  assert.match(dom.diagram.innerHTML, /data-key="cart"/);
});

test('a served page says when a scan fails and when the server is gone, until it is not so', async () => {
  const dom = await served(shop, '#f=gone');
  const [source] = dom.sources;
  const gone = 'gone/ no longer exists in this scan; showing the top level.';
  source.on.open();
  assert.deepEqual(notices(dom), [gone]);

  source.on.problem({ data: JSON.stringify('.umlv/policy.toml: each of proposals needs a <name>') });
  assert.deepEqual(notices(dom), ['The scan after this one failed: .umlv/policy.toml: each of proposals needs a &lt;name&gt;', gone]);
  assert.match(dom.header.innerHTML, LIVE); // the server is there; it is the scan that is not
  assert.match(dom.diagram.innerHTML, /data-key="cart"/); // and the last good scan stays

  source.on.problem({ data: '""' });
  assert.deepEqual(notices(dom), [gone]);

  source.on.error();
  assert.deepEqual(notices(dom), ['umlv --serve is not answering, so this page no longer follows the code.', gone]);
  assert.doesNotMatch(dom.header.innerHTML, LIVE);

  // the browser says so again every few seconds: nothing is painted for it
  dom.paints = 0;
  source.on.error();
  source.on.error();
  assert.equal(dom.paints, 0);

  source.on.open(); // the browser asks again by itself, and the server is back
  assert.deepEqual(notices(dom), [gone]);
  assert.match(dom.header.innerHTML, LIVE);
});

test('a served page keeps saying why it moved, scan after scan, until the reader goes somewhere', async () => {
  const dom = await served(shop, '#f=cart');
  const [source] = dom.sources;
  const gone = 'cart/ no longer exists in this scan; showing the top level.';
  const without = (page) => ({ ...page, modules: page.modules.filter((m) => m.id !== 'src/cart/basket.ts') });
  await dom.after(() => source.on.page(scan(shop, without)));
  assert.deepEqual(notices(dom), [gone]);
  await dom.after(() => source.on.page(scan(shop, (page) => ({ ...without(page), scannedAt: '2026-09-30T20:02:00Z' }))));
  assert.deepEqual(notices(dom), [gone]);
  await dom.after(() => dom.header.on.click(at({ folder: '' })));
  assert.deepEqual(notices(dom), []);
});

test('a served page takes the name of the repo each scan is of', async () => {
  const dom = await served(shop);
  await dom.after(() => dom.sources[0].on.page(scan(shop, (page) => ({ ...page, repo: 'bakery' }))));
  assert.equal(dom.doc.title, 'bakery · umlv');
});

test('a served page that is out of sight stops listening, and asks for what it missed when looked at again', async () => {
  const dom = await served(shop);
  const [first] = dom.sources;
  first.on.open();
  await dom.after(() => first.on.page({ ...scan(shop, (page) => ({ ...page, repo: 'shop again' })), lastEventId: 'def' }));

  dom.doc.hidden = true;
  dom.doc.on.visibilitychange({});
  assert.equal(first.closed, true);
  assert.equal(dom.sources.length, 1);
  dom.doc.on.visibilitychange({}); // still out of sight
  assert.equal(dom.sources.length, 1);

  dom.doc.hidden = false;
  dom.doc.on.visibilitychange({});
  assert.equal(dom.sources.length, 2);
  assert.equal(dom.sources[1].url, 'events?since=def'); // the scan it holds now, not the one it was served with
  assert.equal(dom.sources[1].closed, false);
  dom.doc.on.visibilitychange({}); // still in sight
  assert.equal(dom.sources.length, 2);
});

test('a served page opened out of sight listens once it is looked at', async () => {
  const dom = servedDom(shop);
  dom.doc.hidden = true;
  await start(dom.doc, dom.win);
  assert.equal(dom.sources.length, 0);
  dom.doc.hidden = false;
  dom.doc.on.visibilitychange({});
  assert.equal(dom.sources.length, 1);
  assert.equal(dom.sources[0].url, 'events?since=abc');
});

test('a folder opened as a scan lands is fitted, not seen through the zoom of the view before', async () => {
  const dom = await served(shop);
  const [source] = dom.sources;
  dom.diagram.on.wheel({ ctrlKey: true, deltaY: -200, clientX: 500, clientY: 300, preventDefault() {} });
  dom.win.location.hash = '#f=cart';
  const opened = dom.win.on.hashchange({});
  const landed = source.on.page(scan(shop, (page) => ({ ...page, scannedAt: '2026-09-30T20:01:00Z' })));
  await Promise.all([opened, landed]);
  assert.deepEqual(crumbs(dom), ['', 'cart']);
  assert.deepEqual(dom.box(), fitted(drawn(dom), 1000, 600));
});

test('a box clicked while the scan that drops it is laid out leaves no card behind', async () => {
  const dom = await served(shop, '#f=cart');
  const [source] = dom.sources;
  const landed = source.on.page(scan(shop, (page) => {
    page.modules.find((m) => m.id === 'src/cart/basket.ts').tree = ['cart', 'trolley'];
    return page;
  }));
  dom.diagram.on.click(at({ key: 'cart/basket' }));
  assert.equal(dom.card.hidden, false); // the view on screen still has the box
  await landed;
  assert.equal(dom.card.hidden, true);
  assert.equal(dom.win.history.url, '#f=cart');
});

test('what a served page hears before it has drawn anything is said when it draws', async () => {
  const dom = servedDom(shop);
  const drawing = start(dom.doc, dom.win);
  const [source] = dom.sources;
  source.on.open();
  source.on.problem({ data: '"no go.mod here"' });
  assert.equal(dom.paints, 0);
  await drawing;
  assert.equal(dom.paints, 1);
  assert.match(dom.header.innerHTML, LIVE);
  assert.deepEqual(notices(dom), ['The scan after this one failed: no go.mod here']);
});

test('of draws begun one upon another, only the last one paints', async () => {
  for (const [first, last, want] of [['#f=cart', '', ['']], ['', '#f=cart', ['', 'cart']]]) {
    const dom = await served(shop, last);
    const [source] = dom.sources;
    dom.paints = 0;
    dom.win.location.hash = first;
    const one = dom.win.on.hashchange({});
    dom.win.location.hash = last;
    const two = dom.win.on.hashchange({});
    // and a scan that comes while both are being laid out
    const three = source.on.page(scan(shop, (page) => ({ ...page, repo: 'shop again' })));
    await Promise.all([one, two, three]);
    assert.equal(dom.paints, 1, `${first || 'top'} then ${last || 'top'}`);
    assert.deepEqual(crumbs(dom), want);
    assert.match(dom.header.innerHTML, /shop again/);
  }
});
