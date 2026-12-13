// app.js: the page's state and events. Everything it draws comes from
// model, layout and render; the pure helpers below are what the tests check.
import { viewAt, typesAt, moduleAt, folderExists, proposed, parseHash, formatHash } from './model.js';
import { layout } from './layout.js';
import { renderDiagram, renderHeader, renderCard } from './render.js';

export { parseHash, formatHash };

// Esc closes the card, then goes up a level. Up from a module's types is
// the folder its box is in: its own place when it has modules under it,
// and otherwise the folder above.
export function onEscape(state, page) {
  if (state.selected) return { ...state, selected: null };
  if (state.types) {
    return { ...state, types: false, folder: folderExists(page, state.folder) ? state.folder : state.folder.slice(0, -1) };
  }
  if (state.folder.length) return { ...state, folder: state.folder.slice(0, -1) };
  return state;
}

// The page a state shows: the code as built, or as the proposal it names
// groups it; null when the data has no such proposal.
export const shown = (data, state) => (state.proposal ? proposed(data, state.proposal) : data);

// What a link asks for, as far as this scan can show it: a proposal that is
// gone gives way to the code as built, and a folder or a module's types
// that are gone to the top level, each with a notice.
export function restore(data, state) {
  const page = shown(data, state);
  if (!page) {
    return { state: { ...state, proposal: null, folder: [], types: false, selected: null },
      notice: `This scan has no proposal "${state.proposal}"; showing the code as built.` };
  }
  if (state.types && moduleAt(page, state.folder)) return { state, notice: null };
  if (!state.types && folderExists(page, state.folder)) return { state, notice: null };
  return { state: { ...state, folder: [], types: false, selected: null }, notice: gone(page, state) };
}

// What to say of a place a link names and the page does not have. In a
// proposal that may be the proposal's doing and not the scan's.
function gone(page, state) {
  const [where, top] = page.proposal ? ['this proposal', 'its top level'] : ['this scan', 'the top level'];
  if (state.types) return `${state.folder.join('/') || page.repo} has no types in ${where}; showing ${top}.`;
  const lacks = page.proposal ? 'is not a folder of this proposal' : 'no longer exists in this scan';
  return `${state.folder.join('/')}/ ${lacks}; showing ${top}.`;
}

export function zoomAt([x, y, w, h], factor, fx, fy) {
  return [fx - (fx - x) / factor, fy - (fy - y) / factor, w / factor, h / factor];
}

export function panBy([x, y, w, h], dx, dy) {
  return [x + dx, y + dy, w, h];
}

// The viewBox that shows the whole diagram. A diagram bigger than the stage is
// left alone and the SVG shrinks it to fit; a smaller one is grown to the
// stage's size, so 1 unit is 1px and text never renders larger than its font
// size. The growth keeps the diagram centred across and at the top. `covered`
// is the width an open card hides at the right: the diagram is then fitted and
// centred in the width left over, so none of it lies under the card.
export function fitted([x, y, w, h], stageW, stageH, covered = 0) {
  const room = covered < stageW ? stageW - covered : stageW;
  if (w <= room && h <= stageH) return [x - (room - w) / 2, y, stageW, stageH];
  if (room === stageW) return [x, y, w, h];
  const s = Math.min(room / w, stageH / h);
  return [x - (room - w * s) / (2 * s), y, stageW / s, stageH / s];
}

// What the page is showing. `data` is the document the page carries and
// `state` what the URL fragment holds; the rest is worked out from them, or
// lasts only while the page is open. `page` is the data as the state's
// proposal groups it, and the data itself when it names none.
export function start(doc, win) {
  const data = JSON.parse(doc.getElementById('data').textContent);
  const app = {
    doc, win, data, page: data,
    header: doc.getElementById('header'), diagram: doc.getElementById('diagram'), card: doc.getElementById('card'),
    ...restore(data, parseHash(win.location.hash)), // state and notice
    view: null, pos: null,
    content: null, // the diagram's own viewBox, before it is fitted to the stage
    zoomed: null, // a viewBox while zoomed or panned; null means fitted
    drag: null, dragged: false,
    turn: 0, // counts the draws begun, so that only the last one begun paints
    refit: false, // a draw that was to fit its view gave way to another, which fits it in its stead
    live: false, problem: null, // under umlv --serve: whether scans are heard of, and what is wrong with them
  };
  listen(app, doc);
  follow(app, doc);
  return draw(app);
}

const svgOf = (app) => app.diagram.querySelector('svg');
const fit = (app) => fitted(app.content, svgOf(app).clientWidth, svgOf(app).clientHeight, app.card.hidden ? 0 : app.card.offsetWidth);
const current = (app) => app.zoomed || fit(app);

function setView(app, vb) {
  app.zoomed = vb;
  svgOf(app).setAttribute('viewBox', vb.join(' '));
}

// Draws the view the state names, fitted to the stage unless `keep` says to
// leave the zoom and pan alone. Laying a view out takes a while, and
// another draw may begin meanwhile: then that one paints and this one does
// not, so the page never shows one view with another's layout. The one
// that paints fits the view if any that gave way to it was to: a zoom kept
// from the view before would show the wrong part of this one. And a box
// may be clicked meanwhile that the view being laid out does not have.
async function draw(app, keep = false) {
  const { state } = app;
  const page = shown(app.data, state);
  const view = state.types ? typesAt(page, state.folder) : viewAt(page, state.folder);
  const keys = [...view.boxes, ...view.libraries].map((n) => n.key);
  app.turn += 1;
  app.refit = app.refit || !keep;
  const { turn } = app;
  const pos = await layout(view);
  if (turn !== app.turn) return;
  if (app.state.selected && !keys.includes(app.state.selected)) app.state = { ...app.state, selected: null };
  Object.assign(app, { page, view, pos });
  if (app.refit) app.zoomed = null;
  app.refit = false;
  paint(app);
}

// The links and buttons of the header and the card.
const controls = (app) => [app.header, app.card].flatMap((part) => [...part.querySelectorAll('a, button')]);
// What tells one of them from the rest: what it is for, or where it leads.
const mark = (el) => JSON.stringify(Object.keys(el.dataset).length ? { ...el.dataset } : el.getAttribute('href'));
// Those with one mark, in their order: two functions on one line of a file
// have one address.
const marked = (app, held) => controls(app).filter((el) => mark(el) === held);

// A paint writes the header and the card anew, and the link or button the
// keyboard was on goes with the old ones. This notes which it was, and
// returns what gives the keyboard to the one that took its place, so that
// Tab goes on from there and not from the top of the page. One that only a
// click of the mouse left the focus on is let go: nobody is typing there,
// and Enter would press it again.
function keyboard(app) {
  const had = controls(app).find((el) => el.matches(':focus-visible'));
  if (!had) return () => {};
  const held = mark(had);
  const nth = marked(app, held).indexOf(had);
  return () => {
    const again = marked(app, held)[nth];
    // without scrolling to it: the card stays where the person scrolled it
    if (again) again.focus({ preventScroll: true });
  };
}

function paint(app) {
  const { page, view, state } = app;
  const notices = [app.problem, app.notice].filter(Boolean);
  const keep = keyboard(app);
  app.header.innerHTML = renderHeader(page, view, notices, { ...state, live: app.live });
  // The card first: a fitted view is centred in the width it leaves.
  app.card.hidden = !state.selected;
  app.card.innerHTML = state.selected ? renderCard(page, view, state.selected) : '';
  keep();
  app.diagram.innerHTML = renderDiagram(view, app.pos, state);
  const svg = svgOf(app);
  if (svg) {
    app.content = svg.getAttribute('viewBox').split(' ').map(Number);
    svg.setAttribute('viewBox', current(app).join(' '));
  }
  app.win.history.replaceState(null, '', formatHash(state) || app.win.location.pathname);
}

function open(app, folder, types = false) {
  app.state = { ...app.state, folder, types, selected: null };
  app.notice = null;
  return draw(app);
}

function set(app, changes) {
  app.state = { ...app.state, ...changes };
  paint(app);
}

// A folder opens into its modules, and a module that declares types into those.
function openSelected(app) {
  const box = app.view.boxes.find((b) => b.key === app.state.selected);
  if (!box) return;
  if (box.kind === 'folder' || box.kind === 'both') open(app, box.key.split('/'));
  else if (box.types) open(app, box.key.split('/'), true);
}

// The first click of a double-click selects the box; the second is ignored,
// and the double-click then opens whatever the first one selected.
function onDiagramClick(app, e) {
  if (app.dragged || e.detail > 1) return;
  const node = e.target.closest('[data-key]');
  set(app, { selected: node ? node.dataset.key : null });
}

// Another diagram of the page opens at its top level: a folder of one
// grouping may not be in the next.
function openDiagram(app, id) {
  app.state = { ...app.state, proposal: id || null };
  return open(app, []);
}

// A click with one of these held asks the browser for a new tab or window.
// Alt is not one: with it a browser saves the link's page to a file.
const elsewhere = (e) => e.ctrlKey || e.metaKey || e.shiftKey;

// The header's links are links, so that Tab reaches them and Enter follows
// them. A plain click, or Enter, is followed here: the page stays, and its
// history gains nothing. One that asks for a new tab is the browser's.
function onHeaderClick(app, e) {
  const crumb = e.target.closest('[data-folder]');
  const diagram = e.target.closest('[data-proposal]');
  if (e.target.closest('[data-toggle-arrows]')) return set(app, { arrows: !app.state.arrows });
  if (!(crumb || diagram) || elsewhere(e)) return undefined;
  e.preventDefault();
  if (diagram) return openDiagram(app, diagram.dataset.proposal);
  return open(app, crumb.dataset.folder ? crumb.dataset.folder.split('/') : []);
}

function onCardClick(app, e) {
  const button = e.target.closest('[data-open]');
  const types = e.target.closest('[data-types]');
  if (button) open(app, button.dataset.open.split('/'));
  else if (types) open(app, types.dataset.types.split('/'), true);
}

// Esc that changes the level draws the view again; one that only closes the card repaints.
function onEscapeKey(app) {
  const next = onEscape(app.state, app.page);
  if (next.folder.length !== app.state.folder.length || next.types !== app.state.types) open(app, next.folder, next.types);
  else set(app, next);
}

// Enter on a link or a button is theirs: it follows the link or presses the
// button, and does not open the selected box as well.
function onKey(app, e) {
  if (e.key === 'Escape') onEscapeKey(app);
  else if (e.key === 'Enter' && !e.target.closest?.('a, button')) openSelected(app);
  else if (e.key === '0' && svgOf(app)) {
    app.zoomed = null;
    paint(app);
  }
}

// The wheel pans; with Ctrl or ⌘ held, as a pinch sends it, it zooms about the pointer.
function onWheel(app, e) {
  const svg = svgOf(app);
  if (!svg) return;
  e.preventDefault();
  if (e.ctrlKey || e.metaKey) {
    const pt = new app.win.DOMPoint(e.clientX, e.clientY).matrixTransform(svg.getScreenCTM().inverse());
    setView(app, zoomAt(current(app), Math.exp(-e.deltaY * 0.002), pt.x, pt.y));
  } else {
    const perPixel = current(app)[2] / svg.clientWidth;
    setView(app, panBy(current(app), e.deltaX * perPixel, e.deltaY * perPixel));
  }
}

function onPointerDown(app, e) {
  if (svgOf(app)) app.drag = { x: e.clientX, y: e.clientY, vb: current(app) };
  app.dragged = false;
}

// A press that moves more than a few pixels is a drag, and the click that ends it selects nothing.
function onPointerMove(app, e) {
  if (!app.drag) return;
  const dx = e.clientX - app.drag.x;
  const dy = e.clientY - app.drag.y;
  if (Math.abs(dx) + Math.abs(dy) > 3) app.dragged = true;
  if (!app.dragged) return;
  const perPixel = app.drag.vb[2] / svgOf(app).clientWidth;
  setView(app, panBy(app.drag.vb, -dx * perPixel, -dy * perPixel));
}

function onPointerUp(app) {
  app.drag = null;
}

function onResize(app) {
  if (svgOf(app) && !app.zoomed) svgOf(app).setAttribute('viewBox', fit(app).join(' '));
}

function onHashChange(app) {
  Object.assign(app, restore(app.data, parseHash(app.win.location.hash)));
  return draw(app);
}

// Another scan of the repo, drawn in place: the page stays where it is, zoom
// and pan too, when the scan still has that place. When it does not, the
// notice that says so stays until the reader goes somewhere: the scans
// that follow do not take it away. The scan may be of another repo, when
// umlv --serve was started on one where it had been stopped on another.
function update(app, data) {
  const before = app.state;
  const { state, notice } = restore(data, before);
  Object.assign(app, { data, state, notice: notice || app.notice });
  app.doc.title = `${data.repo} · umlv`;
  return draw(app, state === before);
}

// Says what has changed about following the code: whether scans are still
// heard of, or what is wrong with them. What has not changed is not
// painted again: a browser says every few seconds that a server is still
// away, and a paint takes the reader's selection of text with it. Before
// the first draw there is nothing to paint over: that draw will say it.
function tell(app, change) {
  const news = Object.keys(change).some((key) => app[key] !== change[key]);
  Object.assign(app, change);
  if (app.view && news) paint(app);
}

// A page that umlv serves says where each scan after its own is told, and
// which scan it holds. The browser asks there again by itself when the
// server has been away. A page that is out of sight does not listen: a
// browser keeps only a few such lines open to one place, and the pages in
// front need them. Looked at again, it hears of the scans it missed.
function follow(app, doc) {
  const from = doc.body.dataset.live;
  if (!from) return;
  const away = 'umlv --serve is not answering, so this page no longer follows the code.';
  let held = doc.body.dataset.scan;
  let source = null;
  const hear = () => {
    source = new app.win.EventSource(`${from}?since=${held}`);
    source.addEventListener('open', () => tell(app, { live: true, problem: null }));
    source.addEventListener('error', () => tell(app, { live: false, problem: away }));
    source.addEventListener('page', (e) => {
      held = e.lastEventId || held;
      return update(app, JSON.parse(e.data));
    });
    source.addEventListener('problem', (e) => {
      const why = JSON.parse(e.data);
      tell(app, { problem: why && `The scan after this one failed: ${why}` });
    });
  };
  const look = () => {
    if (!doc.hidden && !source) hear();
    if (doc.hidden && source) source = source.close();
  };
  doc.addEventListener('visibilitychange', look);
  look();
}

function listen(app, doc) {
  const on = (target, type, handler, options) => target.addEventListener(type, (e) => handler(app, e), options);
  on(app.diagram, 'click', onDiagramClick);
  on(app.diagram, 'dblclick', openSelected);
  on(app.header, 'click', onHeaderClick);
  on(app.card, 'click', onCardClick);
  on(doc, 'keydown', onKey);
  on(app.diagram, 'wheel', onWheel, { passive: false });
  on(app.diagram, 'pointerdown', onPointerDown);
  on(app.win, 'pointermove', onPointerMove);
  on(app.win, 'pointerup', onPointerUp);
  on(app.win, 'resize', onResize);
  on(app.win, 'hashchange', onHashChange);
}
