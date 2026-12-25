// model.js: page data and a folder in; boxes, merged arrows, badge counts,
// folder hotspots and box sizes out. A module that declares types has a view
// of its own below it, of the same shape. A proposal is the same page with
// its modules in other folders. No DOM and no layout here. Grades, folders'
// and types' included, come from the page data. How a view is written as a
// URL fragment, and read from one, is here too, for render.js to make links.

// Box geometry in pixels, shared with render.js. Text is monospaced, so a
// box's width follows from its character count.
export const GEOMETRY = { padX: 12, padY: 10, line: 18, lamp: 10, lampGap: 4, gap: 8, nameW: 7.8, detailW: 7.2, libH: 28, libPad: 16 };

// How many lamps a box of the page has: a second one, for its mutants, once
// a mutation report was read. A page that has none read draws no lamp for
// it, since one that is dark everywhere would look broken.
export const lampsOf = (page) => (page.mutation ? 2 : 1);

// The room a box's lamps take, up to where its name starts.
export const lampsWidth = (lamps) => lamps * GEOMETRY.lamp + (lamps - 1) * GEOMETRY.lampGap + GEOMETRY.gap;

// How a second lamp shows: by its grade, and unlit when there is none.
export const mutantGrade = (b) => (b.mutation ? b.mutation.grade : 'unlit');

const score = (m) => m.stats.mu + m.stats.sigma;

// A count with its noun: "1 module", "3 modules".
export const plural = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

// The measured module under a folder with the highest μ + σ, named by its
// path inside the folder, so the card can say where the risk is.
function worstModule(members, key) {
  const measured = members.filter((m) => m.stats);
  if (measured.length === 0) return null;
  const m = measured.reduce((a, b) => (score(b) > score(a) ? b : a));
  const depth = key.split('/').length;
  return { label: m.tree.slice(depth).join('/') || m.name, grade: m.grade, score: score(m) };
}

export function shorten(name, max = 24) {
  if (name.length <= max) return name;
  const keep = max - 1;
  const head = Math.ceil(keep / 2);
  return name.slice(0, head) + '…' + name.slice(name.length - (keep - head));
}

// What an object holds under a module's or folder's name. The names are the
// repo's own, and one called "toString" or "constructor" must not find what
// every object inherits.
export const own = (obj, key) => (obj && Object.hasOwn(obj, key) ? obj[key] : undefined);

const keyOf = (segs) => segs.join('/');
const under = (tree, folder) => folder.every((s, i) => tree[i] === s);

// A module as a page without the modules in `out` has it: what was said of
// its imports that reach them, the breaks and the kinds, is gone with them,
// and so is each use of their types by its own.
function without(out, m) {
  const sees = (part) => (part.uses ? { ...part, uses: part.uses.filter((u) => !out.has(u.module)) } : part);
  return {
    ...m,
    ...(m.breaks && { breaks: m.breaks.filter((b) => !out.has(b)) }),
    ...(m.kinds && { kinds: Object.fromEntries(Object.entries(m.kinds).filter(([to]) => !out.has(to))) }),
    ...(m.types && { types: m.types.map(sees) }),
    ...(m.funcs && { funcs: sees(m.funcs) }),
  };
}

// The page as one of its proposals groups it: each module the proposal moves
// in the folder it gives it, the ones it leaves out gone, along with what
// was said of imports that reach them, and its own folders' grades. Returns
// null when the page has no proposal by that id. The result is a page like
// any other, so every view of it is made the same way.
export function proposed(page, id) {
  const p = (page.proposals || []).find((x) => x.id === id);
  if (!p) return null;
  const out = new Set(p.omit || []);
  const modules = page.modules.filter((m) => !out.has(m.id))
    .map((m) => ({ ...without(out, m), tree: own(p.trees, m.id) || m.tree }));
  const proposal = { id: p.id, name: p.name, moved: Object.keys(p.trees || {}).length, omitted: out.size };
  return { ...page, modules, folders: p.folders, proposal };
}

export function folderExists(page, folder) {
  return folder.length === 0 || page.modules.some((m) => m.tree.length > folder.length && under(m.tree, folder));
}

function size(label, detail, lamps) {
  const g = GEOMETRY;
  const text = Math.max(label.length * g.nameW, detail.length * g.detailW);
  return { width: Math.ceil(g.padX + lampsWidth(lamps) + text + g.padX), height: (detail ? 2 : 1) * g.line + 2 * g.padY };
}

// A box's partners on one side: those on screen, those outside this folder,
// and of both, those the dependency rule forbids and those the box inherits
// from or implements, with which of the two.
const newSide = () => ({ on: new Set(), off: new Set(), bad: new Set(), kinds: new Map() });
const side = (s) => ({
  on: [...s.on].sort(), off: [...s.off].sort(), bad: [...s.bad].sort(),
  kinds: Object.fromEntries([...s.kinds].sort(([a], [b]) => a.localeCompare(b)).map(([k, v]) => [k, [...v].sort()])),
});

// Notes on one side of a box what the import to or from a partner is: one
// that inherits or implements, by its kind, and one that breaks the
// dependency rule.
function note(side, key, kind, bad) {
  if (bad) side.bad.add(key);
  if (kind) side.kinds.set(key, (side.kinds.get(key) || new Set()).add(kind));
}

// How many boxes show each grade, on the lamp that gradeOf reads.
function tally(boxes, gradeOf = (b) => b.grade) {
  const counts = { red: 0, amber: 0, green: 0, unlit: 0 };
  for (const b of boxes) counts[gradeOf(b)] += 1;
  return counts;
}

// The counts of a view's boxes by each of their lamps: `mutants` is those
// of the second, and null on a page that has none.
const lampCounts = (page, boxes) => ({ counts: tally(boxes), mutants: page.mutation ? tally(boxes, mutantGrade) : null });

// A module's types, and its other functions when it has any: what its view
// below shows as boxes.
const partsOf = (m) => [...(m.types || []), ...(m.funcs ? [m.funcs] : [])];
const inherits = (part) => (part.uses || []).some((u) => u.kind);
const hasKinds = (m) => Object.keys(m.kinds || {}).length > 0;

// What is true of the whole page, wherever a view is. The legend counts
// every break in the repo: an arrow count would read 0 while breaks sat
// inside a folder box. `isa` is whether anything on the page inherits or
// implements, so the legend can say what the mark means.
const pageWide = (page) => ({
  lamps: lampsOf(page),
  levels: page.levels || 0,
  breaks: page.modules.reduce((n, m) => n + (m.breaks || []).length, 0),
  isa: page.modules.some((m) => hasKinds(m) || partsOf(m).some(inherits)),
});

// The module at exactly this place in the tree, when it declares types: the
// one whose types a view can show.
export function moduleAt(page, tree) {
  const key = keyOf(tree);
  return page.modules.find((m) => keyOf(m.tree) === key && (m.types || []).length > 0) || null;
}

// The box for a module's functions that are no type's methods. No type can
// be called this.
export const FUNCS = '(functions)';

// The boxes of the view below a module, before anything joins them: its
// types, each with its methods, and its other functions. A method is named
// "<type>.<method>"; any other function is the module's own.
function typeParts(mod) {
  const names = new Set(mod.types.map((t) => t.name));
  const owner = (f) => (f.name.includes('.') && names.has(f.name.split('.')[0]) ? f.name.split('.')[0] : null);
  const owned = (name) => mod.functions.filter((f) => owner(f) === name);
  const parts = mod.types.map((t) => ({ ...t, key: t.name, functions: owned(t.name) }));
  if (mod.funcs) parts.push({ ...mod.funcs, key: FUNCS, name: FUNCS, functions: owned(null), funcs: true });
  return parts;
}

// One part's use of another type of its own module: an arrow between them.
function useBeside(boxes, arrows, p, u) {
  if (!boxes.has(u.type) || u.type === p.key) return;
  const uses = boxes.get(p.key).uses;
  const usedBy = boxes.get(u.type).usedBy;
  uses.on.add(u.type);
  usedBy.on.add(p.key);
  note(uses, u.type, u.kind);
  note(usedBy, p.key, u.kind);
  arrows.push({ from: p.key, to: u.type, imports: [{ from: p.key, to: u.type, ...(u.kind && { kind: u.kind }) }], ...(u.kind && { isa: true }) });
}

// A type of another module is a partner outside, named by its module's
// place and its own name.
function useOutside(uses, byId, u) {
  if (!byId.has(u.module)) return;
  const name = `${keyOf(byId.get(u.module).tree)}.${u.type}`;
  uses.off.add(name);
  note(uses, name, u.kind);
}

// A module's parts as other modules' views name them.
const namedParts = (m) => [
  ...(m.types || []).map((t) => [`${keyOf(m.tree)}.${t.name}`, t]),
  ...(m.funcs ? [[`${keyOf(m.tree)} ${FUNCS}`, m.funcs]] : []),
];

// Who outside the module uses its types: other modules' types, and their functions.
function usedFromOutside(page, mod, boxes) {
  const users = page.modules.filter((m) => m.id !== mod.id).flatMap(namedParts);
  for (const [name, user] of users) {
    for (const u of (user.uses || []).filter((u) => u.module === mod.id && boxes.has(u.type))) {
      const usedBy = boxes.get(u.type).usedBy;
      usedBy.off.add(name);
      note(usedBy, name, u.kind);
    }
  }
}

function typeDetail(p) {
  if (p.funcs) return plural(p.functions.length, 'function');
  return p.interface ? '«interface»' : '';
}

const typeBox = (lamps) => ({ part: p, uses, usedBy }) => {
  const label = shorten(p.name);
  const detail = typeDetail(p);
  return {
    key: p.key, name: p.name, kind: 'type', label, detail, moduleId: null, grade: p.grade, stats: p.stats || null,
    mutation: p.mutation || null,
    pool: null, worst: null, hidden: 0, part: p, uses: side(uses), usedBy: side(usedBy), ...size(label, detail, lamps),
  };
};

// The view below a module: a box for each type it declares and one for its
// other functions, with an arrow from each to the types of the module it
// names. Types of other modules are partners outside. Returns null when no
// module at `tree` declares types.
export function typesAt(page, tree) {
  const mod = moduleAt(page, tree);
  if (!mod) return null;
  const parts = typeParts(mod);
  const boxes = new Map(parts.map((p) => [p.key, { part: p, uses: newSide(), usedBy: newSide() }]));
  const arrows = [];
  const byId = new Map(page.modules.map((m) => [m.id, m]));
  for (const p of parts) {
    for (const u of p.uses || []) {
      if (u.module === mod.id) useBeside(boxes, arrows, p, u);
      else useOutside(boxes.get(p.key).uses, byId, u);
    }
  }
  usedFromOutside(page, mod, boxes);
  const list = [...boxes.values()].sort((a, b) => a.part.key.localeCompare(b.part.key)).map(typeBox(lampsOf(page)));
  // The view goes by the name on the module's box: its folder's, whatever the package inside is called.
  return { folder: [...tree], types: true, module: mod, name: tree[tree.length - 1] || mod.name, alsoFolder: folderExists(page, tree),
    boxes: list, libraries: [], arrows, ...lampCounts(page, list), ...pageWide(page) };
}

// The box a module belongs to in the view of a folder, or null when it is
// outside. A folder's own module (cart/index.ts inside cart/) is a box of
// its own.
const boxKey = (folder, m) => (under(m.tree, folder) ? keyOf(m.tree.slice(0, folder.length + 1)) : null);
// How a partner outside the folder is named: its top-level name, or at
// depth n its first n segments.
const outsideKey = (folder, m) => keyOf(m.tree.slice(0, Math.max(1, folder.length)));
// How a module is named in the list of imports an arrow stands for: its
// path inside the folder, or for the folder's own module its name.
const inside = (folder, m) => keyOf(m.tree.slice(folder.length)) || m.tree[m.tree.length - 1];

// The boxes of a folder's view, before anything joins them: one for each
// module in it and one for each folder, holding the modules under it.
function groupBoxes(page, folder) {
  const boxes = new Map();
  for (const m of page.modules) {
    const key = boxKey(folder, m);
    if (key === null) continue;
    if (!boxes.has(key)) {
      boxes.set(key, { key, name: key.split('/').pop(), module: null, members: [], folder: false, hidden: 0,
        uses: newSide(), usedBy: newSide() });
    }
    const b = boxes.get(key);
    b.members.push(m);
    if (keyOf(m.tree) === key) b.module = m;
    else b.folder = true;
  }
  return boxes;
}

// One arrow per pair of boxes, keeping the module imports it stands for.
// An import that breaks the dependency rule is marked, and so is its arrow;
// so is one that inherits or implements, by its kind.
function addArrow(arrows, from, to, imp, bad, kind) {
  const key = `${from}\n${to}`;
  if (!arrows.has(key)) arrows.set(key, { from, to, imports: [] });
  const a = arrows.get(key);
  a.imports.push({ ...imp, ...(bad && { breaks: true }), ...(kind && { kind }) });
  if (bad) a.breaks = true;
  if (kind) a.isa = true;
}

// An import of a listed library by a module in the view.
function useLibrary(v, m, lib) {
  const from = boxKey(v.folder, m);
  if (from === null) return;
  v.shownLibs.set(lib.id, lib);
  v.boxes.get(from).uses.on.add(lib.id);
  addArrow(v.arrows, from, lib.id, { from: inside(v.folder, m), to: lib.name });
}

// An import between two boxes of the view.
function useBetween(v, m, t, { from, to, kind, bad }) {
  // Both ends in one folder box: no arrow at this level, so the box counts the break.
  if (from === to) {
    if (bad) v.boxes.get(from).hidden += 1;
    return;
  }
  const uses = v.boxes.get(from).uses;
  const usedBy = v.boxes.get(to).usedBy;
  uses.on.add(to);
  usedBy.on.add(from);
  note(uses, to, kind, bad);
  note(usedBy, from, kind, bad);
  addArrow(v.arrows, from, to, { from: inside(v.folder, m), to: inside(v.folder, t) }, bad, kind);
}

// An import with one end outside the view: a partner the box only counts.
function partnerOutside(side, key, kind, bad) {
  side.off.add(key);
  note(side, key, kind, bad);
}

// An import of one module by another, wherever the two are.
function useModule(v, m, t) {
  const from = boxKey(v.folder, m);
  const to = boxKey(v.folder, t);
  const bad = (m.breaks || []).includes(t.id);
  const kind = own(m.kinds, t.id);
  if (from !== null && to !== null) useBetween(v, m, t, { from, to, kind, bad });
  else if (from !== null) partnerOutside(v.boxes.get(from).uses, outsideKey(v.folder, t), kind, bad);
  else if (to !== null) partnerOutside(v.boxes.get(to).usedBy, outsideKey(v.folder, m), kind, bad);
}

function joinBoxes(page, v) {
  const byId = new Map(page.modules.map((m) => [m.id, m]));
  const libs = new Map(page.libraries.map((l) => [l.id, l]));
  for (const m of page.modules) {
    for (const target of m.uses) {
      if (libs.has(target)) useLibrary(v, m, libs.get(target));
      else if (byId.has(target)) useModule(v, m, byId.get(target));
    }
  }
}

const measuredIn = (members) => members.filter((m) => m.grade !== 'unlit').length;

// A folder's lamp pools its functions, so a red module inside a calmer
// folder is named on the box rather than hidden by the average. Nor is a
// break of the dependency rule between two modules inside it hidden.
function folderDetail(b, grade) {
  const red = b.members.filter((m) => m.grade === 'red').length;
  return `${plural(b.members.length, 'module')} · ${measuredIn(b.members)} measured` +
    (red && grade !== 'red' ? ` · ${red} red` : '') +
    (b.hidden ? ` · ✗ ${plural(b.hidden, 'rule break')} inside` : '');
}

// What differs between a folder's box and a module's. A folder opens into
// its modules; a module that declares types opens too, into them. A folder
// can have either of its lamps lit without the other: `pool` is what its
// first is read from, and null when that one is unlit.
function folderFacts(page, b) {
  const score = own(page.folders, b.key) || null;
  const pool = score && score.stats ? score : null;
  const grade = pool ? pool.grade : 'unlit';
  return { kind: b.module ? 'both' : 'folder', label: `${shorten(b.name)}/ ›`, detail: folderDetail(b, grade), grade,
    stats: null, mutation: (score && score.mutation) || null, pool, worst: worstModule(b.members, b.key), types: 0 };
}

function moduleFacts(b) {
  const types = (b.module.types || []).length;
  return { kind: 'module', label: shorten(b.name) + (types ? ' ›' : ''), detail: '', grade: b.module.grade,
    stats: b.module.stats || null, mutation: b.module.mutation || null, pool: null, worst: null, types };
}

function boxOf(page, b) {
  const f = b.folder ? folderFacts(page, b) : moduleFacts(b);
  return {
    key: b.key, name: b.name, kind: f.kind,
    label: f.label, detail: f.detail, moduleId: b.module ? b.module.id : null, grade: f.grade,
    stats: f.stats, mutation: f.mutation,
    pool: f.pool, worst: f.worst,
    modules: b.members.length, measured: measuredIn(b.members), hidden: b.hidden, types: f.types,
    uses: side(b.uses),
    usedBy: side(b.usedBy),
    ...size(f.label, f.detail, lampsOf(page)),
  };
}

const libraryBox = (l) => ({
  key: l.id, id: l.id, name: l.name,
  width: Math.ceil(l.name.length * GEOMETRY.detailW + 2 * GEOMETRY.libPad), height: GEOMETRY.libH,
});

// Rule-breaking imports first, then those that inherit or implement, so a
// long list never cuts off what the arrow's colour and head are showing.
const first = (is) => (a, b) => (is(b) ? 1 : 0) - (is(a) ? 1 : 0);
const breaksFirst = first((i) => i.breaks);
const kindsFirst = first((i) => i.kind);
const byName = (a, b) => breaksFirst(a, b) || kindsFirst(a, b) || a.from.localeCompare(b.from) || a.to.localeCompare(b.to);

export function viewAt(page, folder) {
  const v = { folder, boxes: groupBoxes(page, folder), arrows: new Map(), shownLibs: new Map() };
  joinBoxes(page, v);
  const list = [...v.boxes.values()].sort((a, b) => a.key.localeCompare(b.key)).map((b) => boxOf(page, b));
  const libraries = [...v.shownLibs.values()].sort((a, b) => a.id.localeCompare(b.id)).map(libraryBox);
  const arrows = [...v.arrows.values()];
  for (const a of arrows) a.imports.sort(byName);
  return { folder: [...folder], boxes: list, libraries, arrows, ...lampCounts(page, list), ...pageWide(page) };
}

// What the page shows, as the address bar keeps it, and back again.
export function parseHash(hash) {
  const p = new URLSearchParams(String(hash || '').replace(/^#/, ''));
  const f = p.get('f') || '';
  // p names a proposal, by its id. v=types is the view below the module at f: its types.
  return { proposal: p.get('p') || null, folder: f ? f.split('/') : [], types: p.get('v') === 'types',
    selected: p.get('s') || null, arrows: p.get('a') !== 'off' };
}

export function formatHash(state) {
  const p = new URLSearchParams();
  if (state.proposal) p.set('p', state.proposal);
  if (state.folder.length) p.set('f', state.folder.join('/'));
  if (state.types) p.set('v', 'types');
  if (state.selected) p.set('s', state.selected);
  if (!state.arrows) p.set('a', 'off');
  const s = p.toString();
  return s ? `#${s}` : '';
}
