// model.js: page data and a folder in; boxes, merged arrows, badge counts,
// folder hotspots and box sizes out. No DOM and no layout here. Grades,
// folders' included, come from the page data.

// Box geometry in pixels, shared with render.js. Text is monospaced, so a
// box's width follows from its character count.
export const GEOMETRY = { padX: 12, padY: 10, line: 18, lamp: 10, gap: 8, nameW: 7.8, detailW: 7.2, libH: 28, libPad: 16 };

const score = (m) => m.stats.mu + m.stats.sigma;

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

export function folderExists(page, folder) {
  return folder.length === 0 || page.modules.some((m) => m.tree.length > folder.length && under(m.tree, folder));
}

function size(label, detail) {
  const g = GEOMETRY;
  const text = Math.max(label.length * g.nameW, detail.length * g.detailW);
  return { width: Math.ceil(g.padX + g.lamp + g.gap + text + g.padX), height: (detail ? 2 : 1) * g.line + 2 * g.padY };
}

// A box's partners on one side: those on screen, those outside this folder,
// and of both, those the dependency rule forbids and those the box inherits
// from or implements, with which of the two.
const newSide = () => ({ on: new Set(), off: new Set(), bad: new Set(), kinds: new Map() });
const side = (s) => ({
  on: [...s.on].sort(), off: [...s.off].sort(), bad: [...s.bad].sort(),
  kinds: Object.fromEntries([...s.kinds].sort(([a], [b]) => a.localeCompare(b)).map(([k, v]) => [k, [...v].sort()])),
});

export function viewAt(page, folder) {
  const depth = folder.length;
  const byId = new Map(page.modules.map((m) => [m.id, m]));
  const libs = new Map(page.libraries.map((l) => [l.id, l]));

  // The box a module belongs to at this level, or null when it is outside.
  // A folder's own module (cart/index.ts inside cart/) is a box of its own.
  const boxKey = (m) => {
    if (!under(m.tree, folder)) return null;
    if (m.tree.length === depth) return keyOf(m.tree);
    return keyOf(m.tree.slice(0, depth + 1));
  };
  // How a partner outside this folder is named: its top-level name, or at
  // depth n its first n segments.
  const outsideKey = (m) => keyOf(m.tree.slice(0, Math.max(1, depth)));
  // How a module is named in the list of imports an arrow stands for: its
  // path inside this folder, or for the folder's own module its name.
  const inside = (m) => keyOf(m.tree.slice(depth)) || m.tree[m.tree.length - 1];

  const boxes = new Map();
  for (const m of page.modules) {
    const key = boxKey(m);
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

  // One arrow per pair of boxes, keeping the module imports it stands for.
  // An import that breaks the dependency rule is marked, and so is its arrow;
  // so is one that inherits or implements, by its kind.
  const arrows = new Map();
  const arrow = (from, to, imp, bad, kind) => {
    const key = `${from}\n${to}`;
    if (!arrows.has(key)) arrows.set(key, { from, to, imports: [] });
    arrows.get(key).imports.push({ ...imp, ...(bad && { breaks: true }), ...(kind && { kind }) });
    if (bad) arrows.get(key).breaks = true;
    if (kind) arrows.get(key).isa = true;
  };
  // Notes on a pair of partner boxes what the import between them is.
  const note = (side, key, bad, kind) => {
    if (bad) side.bad.add(key);
    if (kind) side.kinds.set(key, (side.kinds.get(key) || new Set()).add(kind));
  };
  const shownLibs = new Map();
  for (const m of page.modules) {
    const from = boxKey(m);
    for (const target of m.uses) {
      if (libs.has(target)) {
        if (from === null) continue;
        shownLibs.set(target, libs.get(target));
        boxes.get(from).uses.on.add(target);
        arrow(from, target, { from: inside(m), to: libs.get(target).name });
        continue;
      }
      const t = byId.get(target);
      if (!t) continue;
      const to = boxKey(t);
      const bad = (m.breaks || []).includes(target);
      const kind = own(m.kinds, target);
      if (from !== null && to !== null) {
        // Both ends in one folder box: no arrow at this level, so the box counts the break.
        if (from === to && bad) boxes.get(from).hidden += 1;
        if (from === to) continue;
        boxes.get(from).uses.on.add(to);
        boxes.get(to).usedBy.on.add(from);
        note(boxes.get(from).uses, to, bad, kind);
        note(boxes.get(to).usedBy, from, bad, kind);
        arrow(from, to, { from: inside(m), to: inside(t) }, bad, kind);
      } else if (from !== null) {
        boxes.get(from).uses.off.add(outsideKey(t));
        note(boxes.get(from).uses, outsideKey(t), bad, kind);
      } else if (to !== null) {
        boxes.get(to).usedBy.off.add(outsideKey(m));
        note(boxes.get(to).usedBy, outsideKey(m), bad, kind);
      }
    }
  }

  const counts = { red: 0, amber: 0, green: 0, unlit: 0 };
  const list = [...boxes.values()].sort((a, b) => a.key.localeCompare(b.key)).map((b) => {
    const measured = b.members.filter((m) => m.grade !== 'unlit').length;
    const pool = b.folder ? own(page.folders, b.key) || null : null;
    const grade = b.folder ? (pool ? pool.grade : 'unlit') : b.module.grade;
    // A folder's lamp pools its functions, so a red module inside a calmer
    // folder is named on the box rather than hidden by the average.
    const red = b.members.filter((m) => m.grade === 'red').length;
    const label = shorten(b.name) + (b.folder ? '/ ›' : '');
    const n = b.members.length;
    // Nor is a break of the dependency rule between two modules inside it hidden.
    const detail = b.folder
      ? `${n} module${n === 1 ? '' : 's'} · ${measured} measured` + (red && grade !== 'red' ? ` · ${red} red` : '') +
        (b.hidden ? ` · ✗ ${b.hidden} rule break${b.hidden === 1 ? '' : 's'} inside` : '')
      : '';
    counts[grade] += 1;
    return {
      key: b.key, name: b.name, kind: b.folder ? (b.module ? 'both' : 'folder') : 'module',
      label, detail, moduleId: b.module ? b.module.id : null, grade,
      stats: b.module && !b.folder ? b.module.stats || null : null,
      pool, worst: b.folder ? worstModule(b.members, b.key) : null,
      modules: b.members.length, measured, hidden: b.hidden,
      uses: side(b.uses),
      usedBy: side(b.usedBy),
      ...size(label, detail),
    };
  });
  const libraries = [...shownLibs.values()].sort((a, b) => a.id.localeCompare(b.id)).map((l) => ({
    key: l.id, id: l.id, name: l.name,
    width: Math.ceil(l.name.length * GEOMETRY.detailW + 2 * GEOMETRY.libPad), height: GEOMETRY.libH,
  }));
  // Rule-breaking imports first, then those that inherit or implement, so a
  // long list never cuts off what the arrow's colour and head are showing.
  const first = (is) => (a, b) => (is(b) ? 1 : 0) - (is(a) ? 1 : 0);
  const byName = (a, b) => first((i) => i.breaks)(a, b) || first((i) => i.kind)(a, b) ||
    a.from.localeCompare(b.from) || a.to.localeCompare(b.to);
  for (const a of arrows.values()) a.imports.sort(byName);
  const drawn = [...arrows.values()];
  // The legend counts every break in the repo, wherever this view is: an
  // arrow count would read 0 while breaks sat inside a folder box.
  return {
    folder: [...folder], boxes: list, libraries, arrows: drawn, counts,
    levels: page.levels || 0, breaks: page.modules.reduce((n, m) => n + (m.breaks || []).length, 0),
    // whether anything on the page inherits or implements, so the legend can say what the mark means
    isa: page.modules.some((m) => m.kinds && Object.keys(m.kinds).length > 0),
  };
}
