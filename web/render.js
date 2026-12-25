// render.js: positions in; SVG for the diagram and HTML for the header and
// card out, as strings. No DOM here, so all of it runs under node --test.
import { GEOMETRY as G, own, plural, viewAt, formatHash, lampsOf, lampsWidth, mutantGrade } from './model.js';

const ESCAPES = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
export const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ESCAPES[c]);
const fmt = (n) => n.toFixed(1);
const displayName = (key) => (key.startsWith('lib:') ? key.slice(4) : key);

export function badgeText(on, off) {
  if (on && off) return `${on}+${off}`;
  if (on) return `${on}`;
  if (off) return `+${off}`;
  return '';
}

const marker = (id) => `<marker id="${id}" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" ` +
  `markerUnits="userSpaceOnUse" orient="auto"><path class="${id}" d="M0,0 L8,4 L0,8 z"/></marker>`;
// An import that inherits or implements ends in UML's hollow triangle.
const hollow = (id) => `<marker id="${id}" viewBox="0 0 12 12" refX="11" refY="6" markerWidth="11" markerHeight="11" ` +
  `markerUnits="userSpaceOnUse" orient="auto"><path class="isa ${id}" d="M1,1 L11,6 L1,11 z"/></marker>`;
const MARKERS = ['head', 'head-hi', 'head-bad'].map(marker).join('') + ['isa', 'isa-hi', 'isa-bad'].map(hollow).join('');
const RULE = 'the dependency rule';
// The legend's sample of an arrow that breaks it: dashed, like the arrow itself.
const ISA_MARK = '<svg class="isa-mark" width="26" height="12" viewBox="0 0 26 12" aria-hidden="true">' +
  '<path class="arrow" d="M0,6 H15"/><path class="isa" d="M15,1 L25,6 L15,11 z"/></svg>';
const BAD_MARK = '<svg class="bad-mark" width="24" height="8" viewBox="0 0 24 8" aria-hidden="true">' +
  '<path class="arrow bad" d="M0,4 H17"/><path class="head-bad" d="M16,0 L24,4 L16,8 z"/></svg>';
const MARGIN = 24;

// Whether a box is a folder, with modules inside it: alone, or with a module
// of its own as well. A module and a type hold none.
const holds = (b) => b.kind === 'folder' || b.kind === 'both';

const classes = (...names) => names.filter(Boolean).join(' ');

// The boxes the selected box or library is joined to. With something
// selected, every other box is dimmed.
function partnersOf(view, sel) {
  const box = view.boxes.find((b) => b.key === sel);
  if (box) return new Set([...box.uses.on, ...box.usedBy.on]);
  const lib = view.libraries.find((l) => l.key === sel);
  return new Set(lib ? view.boxes.filter((b) => b.uses.on.includes(sel)).map((b) => b.key) : []);
}

const selected = (s, key) => (key === s.sel ? 'selected' : '');
const dimmed = (s, key) => (s.sel && key !== s.sel && !s.partners.has(key) ? 'dim' : '');

// How an arrow's tooltip names the box at one of its ends.
function nameOf(view, key) {
  const b = view.boxes.find((x) => x.key === key);
  if (!b) return displayName(key);
  return b.name + (holds(b) ? '/' : '');
}
const isFolder = (view, key) => view.boxes.some((b) => b.key === key && holds(b));

// An arrow that touches the selection is lit and the others fade; one that
// breaks the dependency rule is dashed and red either way.
function arrowClass(s, a, touches) {
  const lit = touches ? 'arrow hi' : s.sel ? 'arrow faded' : 'arrow';
  return lit + (a.breaks ? ' bad' : '');
}

function arrowHead(a, touches) {
  const shape = a.isa ? 'isa' : 'head';
  if (a.breaks) return `${shape}-bad`;
  return shape + (touches ? '-hi' : '');
}

// With the arrows off, only those of the selected box are drawn.
function edgeSvg(s, e) {
  const touches = Boolean(s.sel) && (e.from === s.sel || e.to === s.sel);
  if (!s.ui.arrows && !touches) return '';
  const a = s.drawn.get(`${e.from}\n${e.to}`) || { imports: [] };
  const d = 'M' + e.points.map(([x, y]) => `${x},${y}`).join(' L');
  const text = arrowText(nameOf(s.view, e.from), nameOf(s.view, e.to), a.imports, isFolder(s.view, e.from) || isFolder(s.view, e.to));
  return `<g class="edge"><title>${esc(text)}</title>` +
    `<path class="hit" d="${d}"/><path class="${arrowClass(s, a, touches)}" d="${d}" marker-end="url(#${arrowHead(a, touches)})"/></g>`;
}

// A box's second lamp, for its mutants, on a page that has them: a square,
// so that it is told from the first by more than where it is. It is drawn
// as a path, since a rect in a box is the box's own outline to the styles.
function mutantLamp(s, b, cy) {
  if (!(s.view.lamps > 1)) return '';
  return `<path class="lamp lamp-${mutantGrade(b)}" d="M${G.padX + G.lamp + G.lampGap},${cy - G.lamp / 2} h${G.lamp} v${G.lamp} h${-G.lamp} z">` +
    `<title>${esc(mutantText(b))}</title></path>`;
}

function boxSvg(s, b) {
  const p = s.pos.nodes[b.key];
  const cls = classes('box', holds(b) ? 'folder' : '', selected(s, b.key), dimmed(s, b.key));
  const cy = G.padY + G.line / 2;
  const tx = G.padX + lampsWidth(s.view.lamps || 1);
  return `<g class="${cls}" data-key="${esc(b.key)}" transform="translate(${p.x},${p.y})">` +
    `<rect width="${p.w}" height="${p.h}" rx="2"/>` +
    `<circle class="lamp lamp-${b.grade}" cx="${G.padX + G.lamp / 2}" cy="${cy}" r="${G.lamp / 2}"><title>${esc(lampText(b))}</title></circle>` +
    mutantLamp(s, b, cy) +
    `<text class="name" x="${tx}" y="${cy + 4.5}"><title>${esc(b.name)}</title>${esc(b.label)}</text>` +
    (b.detail ? `<text class="detail" x="${tx}" y="${cy + G.line + 4}">${esc(b.detail)}</text>` : '') +
    badge(b.usedBy, 'used by', p.w - 4, -9) + badge(b.uses, 'uses', p.w - 4, p.h + 14) + '</g>';
}

function libSvg(s, l) {
  const p = s.pos.nodes[l.key];
  return `<g class="${classes('lib', selected(s, l.key), dimmed(s, l.key))}" data-key="${esc(l.key)}" transform="translate(${p.x},${p.y})">` +
    `<ellipse cx="${p.w / 2}" cy="${p.h / 2}" rx="${p.w / 2}" ry="${p.h / 2}"/>` +
    `<text x="${p.w / 2}" y="${p.h / 2 + 4}" text-anchor="middle">${esc(l.name)}</text></g>`;
}

export function renderDiagram(view, pos, ui) {
  if (view.boxes.length === 0) return '<p class="empty">Nothing to show here.</p>';
  const s = { view, pos, ui, sel: ui.selected, partners: partnersOf(view, ui.selected),
    drawn: new Map(view.arrows.map((a) => [`${a.from}\n${a.to}`, a])) };
  const arrows = pos.edges.map((e) => edgeSvg(s, e)).join('');
  const boxes = view.boxes.map((b) => boxSvg(s, b)).join('');
  const libs = view.libraries.map((l) => libSvg(s, l)).join('');
  const vb = `${-MARGIN} ${-MARGIN} ${pos.width + 2 * MARGIN} ${pos.height + 2 * MARGIN}`;
  return `<svg xmlns="http://www.w3.org/2000/svg" class="diagram" viewBox="${vb}" preserveAspectRatio="xMidYMin meet">` +
    `<defs>${MARKERS}</defs><g class="edges">${arrows}</g>${boxes}${libs}</svg>`;
}

// An arrow's tooltip: the two boxes, then, when `list` says the arrow goes to
// or from a folder, the module imports it stands for, one per line. Imports
// that break the dependency rule are marked ✗ and counted, and one that
// inherits or implements says so.
const LISTED = 10;
export function arrowText(from, to, imports, list) {
  const head = `${from} → ${to}`;
  const bad = imports.filter((i) => i.breaks).length;
  return list ? listedText(head, imports, bad) : plainText(head, imports, bad);
}

function plainText(head, imports, bad) {
  const kinds = [...new Set(imports.map((i) => i.kind).filter(Boolean))].sort();
  return head + (kinds.length ? ` (${kinds.join(', ')})` : '') + (bad ? `\n✗ breaks ${RULE}` : '');
}

const importLine = (i) => `${i.breaks ? '✗ ' : ''}${i.from} → ${i.to}${i.kind ? ` (${i.kind})` : ''}`;

function listedText(head, imports, bad) {
  const n = imports.length;
  const lines = imports.slice(0, LISTED).map(importLine);
  if (n > LISTED) lines.push(`… and ${n - LISTED} more`);
  const broken = bad ? `, ✗ ${bad} break${bad === 1 ? 's' : ''} ${RULE}` : '';
  return `${head} (${plural(n, 'import')}${broken})\n` + lines.join('\n');
}

function lampText(b) {
  if (b.grade === 'unlit') return 'Not measured';
  if (b.pool) return `All functions inside, taken together: ${b.grade} (μ + σ = ${fmt(b.pool.stats.mu + b.pool.stats.sigma)})`;
  if (!b.stats) return `Grade: ${b.grade} (no functions to score)`;
  return `Grade: ${b.grade} (μ + σ = ${fmt(b.stats.mu + b.stats.sigma)})`;
}

// How many of some code's mutants were judged, and how many of those were
// killed. The share is rounded down, so that it never reads as the grade
// above the one the lamp shows.
const judged = (k) => k.killed + k.survived + k.uncovered;
const killedOf = (k) => `${k.killed} of ${judged(k)} mutants killed, ${Math.floor((100 * k.killed) / judged(k))}%`;

// What a second lamp says to whoever points at it.
function mutantText(b) {
  const k = b.mutation;
  if (!k) return 'Mutants: not measured';
  if (judged(k) === 0) return `Mutants: ${k.grade} (no functions to mutate)`;
  return `${holds(b) ? 'All mutants inside, taken together' : 'Mutants'}: ${k.grade} (${killedOf(k)})`;
}

// A badge counts a box's partners on one side. When an import to or from
// one of them breaks the dependency rule it is marked ✗ and red, which is
// the only sign of it while the partner is outside this folder or the arrows
// are off; hovering names the partners, the offending ones marked.
function badge(side, what, x, y) {
  const text = badgeText(side.on.length, side.off.length);
  if (!text) return '';
  const bad = side.bad.length > 0;
  return `<text class="badge${bad ? ' bad' : ''}" x="${x}" y="${y}" text-anchor="end">` +
    `<title>${esc(`${what}: ${partnerNames(side)}`)}</title>${bad ? '✗ ' : ''}${text}</text>`;
}

function partnerNames(side) {
  const mark = (k) => (side.bad.includes(k) ? ' ✗' : '');
  return [...side.on.map((k) => displayName(k) + mark(k)), ...side.off.map((k) => `${k} (outside)${mark(k)}`)].join(', ');
}

// A timestamp as the viewer's local YYYY-MM-DD HH:MM, with the exact ISO string on hover.
const pad = (n) => String(n).padStart(2, '0');
function stamp(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  const local = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return `<time title="${esc(iso)}">${local}</time>`;
}

// The trail of folders down to the view. Below a module the trail ends at
// its types. The module's own place is a folder to go back to only when it
// has modules under it.
function crumbs(page, view, ui) {
  const diagram = page.proposal ? page.proposal.id : null;
  const folders = view.types && !view.alsoFolder ? view.folder.slice(0, -1) : view.folder;
  const places = [[[], page.repo], ...folders.map((seg, i) => [view.folder.slice(0, i + 1), `${seg}/`])];
  const trail = places.map(([folder, name], i) => `<a href="${address(ui, diagram, folder)}" data-folder="${esc(folder.join('/'))}"` +
    `${!view.types && i === places.length - 1 ? HERE : ''}>${esc(name)}</a>`);
  const here = view.types ? [`<span class="here"${HERE}>${esc(view.name)} types</span>`] : [];
  return [...trail, ...here].join(' ');
}

// Marks the folder the page is in. The grouping in use is marked as the
// one of its list that is on, since its link leads to the grouping's top.
const HERE = ' aria-current="page"';

// Where a link of the header leads, as an address: a folder of a diagram,
// with nothing selected. That makes it a link to the keyboard, and to a
// reader who asks for it in a new tab.
const address = (ui, proposal, folder) => esc(formatHash({ ...ui, proposal, folder, types: false, selected: null }) || '#');

const GRADES = [['red', 'high'], ['amber', 'medium'], ['green', 'low'], ['unlit', 'not measured']];
const counted = (counts, dot) => GRADES.map(([g, label]) => `<span><span class="${dot} lamp-${g}"></span>${counts[g]} ${label}</span>`).join(' · ');
function lampCounts(page, counts) {
  if (!page.coverageAt) return '<span><span class="lamp-dot lamp-unlit"></span>not measured: run <code>umlv --metrics</code></span>';
  return counted(counts, 'lamp-dot');
}

// On a page with second lamps the legend counts both kinds, each under
// what it is read from: the round lamps first, as on a box, then the
// square ones. High, medium and low are the risk a lamp shows, whichever
// it is read from.
function lamps(page, view) {
  if (!view.mutants) return lampCounts(page, view.counts);
  return `<span class="label">crap</span>${lampCounts(page, view.counts)}` +
    `<span class="label">mutants</span>${counted(view.mutants, SQUARE)}`;
}
const SQUARE = 'lamp-dot lamp-square';

// With levels in the policy, the legend also counts the imports that break them, repo-wide.
function ruleCount(view) {
  if (!view.levels) return '';
  return `<span>${BAD_MARK} ${view.breaks} import${view.breaks === 1 ? ' breaks' : 's break'} ${RULE}</span>`;
}

// The page's diagrams to choose from, when its policy proposes other ways to
// group the folders: the code as built, then each proposal by name.
function diagrams(page, ui) {
  const all = page.proposals || [];
  if (all.length === 0) return '';
  const shown = page.proposal ? page.proposal.id : '';
  const link = (id, name) => `<a href="${address(ui, id || null, [])}" data-proposal="${esc(id)}"${id === shown ? ' class="here" aria-current="true"' : ''}>${esc(name)}</a>`;
  return `<nav class="diagrams" aria-label="Groupings"><span class="label">grouped</span> ${[link('', 'as built'), ...all.map((p) => link(p.id, p.name))].join(' · ')}</nav>`;
}

// A proposal is marked as one wherever it is open, so nobody takes its
// folders for the code's. One that moves nothing, as when no name in its
// groups matches, says that: its folders are the code's.
function proposalMark(page) {
  if (!page.proposal) return '';
  const { name, moved, omitted } = page.proposal;
  const says = moved ? 'the code is not grouped this way.' : 'it moves nothing, so these folders are the code\'s own.';
  const left = omitted ? ` It leaves out ${plural(omitted, 'module')}.` : '';
  return `<p class="proposal"><b>Proposal</b> ${esc(name)}: ${says}${left}</p>`;
}

// A file that has changed since the tests ran is not scored by them: their
// report tells lines by number, and the file may have other code on them now.
// Every function a card or the header shows is asked of, so the files of a
// page are looked through once, and kept for as long as the page is.
const staleFiles = new WeakMap();
function among(stale, f) {
  if (!stale) return false;
  if (!staleFiles.has(stale)) staleFiles.set(stale, new Set(stale));
  return staleFiles.get(stale).has(f.file);
}
const isStale = (page, f) => among(page.stale, f);

// The same of a file that has changed since the mutation tool ran: its
// mutants are told by their lines as well.
const mutantsStale = (page, f) => Boolean(page.mutation) && among(page.mutation.stale, f);

// The header counts those files beside the time of the coverage they have
// changed since: the ones with functions on this page, as a proposal can
// leave modules out. `is` says which run they have changed since.
function staleCount(page, is = isStale) {
  const files = new Set(page.modules.flatMap((m) => m.functions).filter((f) => is(page, f)).map((f) => f.file));
  return files.size ? ` · <span class="stale">${plural(files.size, 'file')} changed since</span>` : '';
}

// When the mutation tool last ran, on a page with second lamps.
const mutantTimes = (page) => (page.mutation
  ? ` · <span class="label">mutants</span> ${stamp(page.mutation.at)}${staleCount(page, mutantsStale)}` : '');

// A file that could not be read as code, having a mistake in it, has none
// of its functions on the page, and its module no grade. The header counts
// those files beside the time of the scan that could not read them, and
// names them to whoever points at the count: the ones of the modules on
// this page.
const unreadIn = (modules) => modules.flatMap((m) => m.unread || []);
function unreadCount(page) {
  const files = unreadIn(page.modules);
  return files.length ? ` · <span class="stale" title="${esc(files.map((u) => u.file).join(', '))}">${plural(files.length, 'file')} not read</span>` : '';
}

const times = (page) => `<span class="label">scanned</span> ${stamp(page.scannedAt)}${unreadCount(page)} · <span class="label">coverage</span> ` +
  (page.coverageAt ? stamp(page.coverageAt) : 'none yet') + staleCount(page) + mutantTimes(page);

// notices is what the page has to say above the diagram: one, several or none.
export function renderHeader(page, view, notices, ui) {
  const [joins, place] = view.types ? ['uses', 'module'] : ['imports', 'folder'];
  return `<nav class="crumbs" aria-label="Folders">${crumbs(page, view, ui)}</nav>` +
    `<div class="legend">${lamps(page, view)}<span>→ ${joins}</span>` +
    (view.isa ? `<span>${ISA_MARK} inherits or implements</span>` : '') + ruleCount(view) +
    `<span><b>3+2</b> partners: used by above, uses below; +n outside this ${place}</span>` +
    `<button data-toggle-arrows>arrows ${ui.arrows ? 'on' : 'off'}</button></div>` +
    `<div class="times">${times(page)}${ui.live ? ' · <span class="label">live</span>' : ''}</div>` + diagrams(page, ui) + proposalMark(page) +
    [].concat(notices || []).map((notice) => `<p class="notice">${esc(notice)}</p>`).join('');
}

export function renderCard(page, view, key) {
  const lib = view.libraries.find((l) => l.key === key);
  if (lib) return libraryCard(view, lib);
  const b = view.boxes.find((x) => x.key === key);
  return b ? boxCard(page, view, b) : '';
}

function libraryCard(view, lib) {
  const users = view.boxes.filter((b) => b.uses.on.includes(lib.key)).map((b) => b.key);
  return `<h2>${esc(lib.name)}</h2><p class="path">outside library</p>` + partners('Used by', { on: users, off: [], bad: [], kinds: {} });
}

const moduleOf = (page, b) => (b.moduleId ? page.modules.find((x) => x.id === b.moduleId) : null);
// A box's lamps as a card or a list shows them: the second only on a page that has them.
const second = (page, b) => (lampsOf(page) > 1 ? `<span class="${SQUARE} lamp-${mutantGrade(b)}"></span>` : '');
const dots = (page, b) => `<span class="lamp-dot lamp-${b.grade}"></span>${second(page, b)}`;
const cardTitle = (page, b) => `<h2>${dots(page, b)}${esc(b.name)}${holds(b) ? '/' : ''}</h2>`;
const typesButton = (b) => (b.types ? `<p>${plural(b.types, 'type')}</p><button data-types="${esc(b.key)}">Open</button>` : '');

// A box that is both a module and a folder has two grades, so the module's is
// labelled "This module" to keep it apart from the folder's.
function boxCard(page, view, b) {
  const m = moduleOf(page, b);
  return cardTitle(page, b) +
    (b.kind === 'type' ? typeSection(page, view.name, b.part, view.module.unread) : '') +
    (m ? moduleSection(page, m, b.kind === 'both' ? 'This module' : 'Grade') : '') +
    typesButton(b) +
    (holds(b) ? folderSection(page, b, (m && m.unread) || []) : '') +
    partners('Uses', b.uses) + partners('Used by', b.usedBy);
}

const link = (page, path, line) => esc(page.editorPrefix + encodeURI(path) + (line ? `:${line}` : ''));

// A type's card, or the card of a module's other functions: what it is,
// where it is declared, and its methods graded as a module's functions are.
// unread is the files of its module that could not be read as code: any of
// them may hold methods of the type, so it has no grade either.
function typeSection(page, name, part, unread) {
  const what = part.funcs ? `The functions of ${esc(name)} that are no type's methods`
    : `${part.interface ? 'Interface' : 'Type'} in ${esc(name)}`;
  const where = part.funcs ? '' : `<a class="path" href="${link(page, part.file, part.line)}">${esc(part.file)}:${part.line}</a>`;
  return where + `<p class="stats">${what}</p>` + gradeSection(page, part, 'Grade', unread);
}

const statsLine = (s) => `<p class="stats">CRAP mean ${fmt(s.mu)} · spread ${fmt(s.sigma)} · worst ${fmt(s.max)}</p>`;
// What a grade's lamp means, in the page's own words.
const bandOf = (page, grade) => esc((page.bands || {})[grade] || '');

function moduleSection(page, m, title) {
  let html = `<a class="path" href="${link(page, m.source)}">${esc(m.source || '.')}</a>`;
  // On a box that is also a folder the level is the module's own; the folder can span several.
  if (m.level) html += `<p class="stats">${title === 'This module' ? 'This module\'s level: ' : 'Level '}${m.level} of ${page.levels}, counted from the outside in</p>`;
  return html + gradeSection(page, m, title);
}

// The grade of a module, or of a type or the other functions inside one,
// with the functions it was read from, worst first. One with a function
// that has changed since the tests ran has no grade, and nor has one with
// a file that could not be read as code: the rest of its functions are
// listed with their scores all the same.
// On a page with second lamps the mutants follow, read from the same
// functions: which is why one that has only those measured lists them too.
function gradeSection(page, m, title, unread = m.unread) {
  const why = unreadLine(page, unread) + staleLine(page, m.functions);
  const mutants = mutantSection(page, m.mutation, m.functions, title === 'Grade' ? 'Mutants' : `${title}'s mutants`);
  // With no grade the functions are listed all the same where the card has something to say of them:
  // why there is none, how many of their mutants were killed, or that those are not counted.
  const told = why || m.mutation || mutantsChanged(page, m.functions) > 0;
  const listed = told && m.functions.length ? functionTable(page, m.functions) : '';
  if (m.grade === 'unlit') return `<p>${title}: not measured</p>` + why + mutants + listed;
  if (!m.stats) return `<p>${title}: ${m.grade} (no functions to score)</p>` + mutants;
  return `<p>${title}: ${m.grade} (μ + σ = ${fmt(m.stats.mu + m.stats.sigma)}; ${m.grade} is ${bandOf(page, m.grade)})</p>` +
    statsLine(m.stats) + mutants + functionTable(page, m.functions);
}

// What a second lamp's grade means, in the page's own words.
const killedBand = (page, grade) => esc((page.mutation.bands || {})[grade] || '');

// A mutant that was not killed either survived the tests that ran it, or is
// in code no test runs: the two call for different tests.
const notKilled = (k) => `<p class="stats">${k.survived} survived · ${k.uncovered} not run by any test</p>`;

// What a card says of the mutants of a module, of a type or of a folder: its
// second lamp, and the mutants that lamp is read from. `title` says whose
// they are, and `over` what a folder's were made of. With the lamp unlit, a
// file changed since the mutation tool ran is the reason the card can give.
function mutantSection(page, k, functions, title = 'Mutants', over = '') {
  if (!page.mutation) return '';
  if (!k) return `<p>${title}: not measured</p>` + mutantStaleLine(page, functions);
  if (judged(k) === 0) return `<p>${title}: ${k.grade} (no functions to mutate)</p>`;
  return `<p>${title}: ${k.grade} (${killedOf(k)}${over}; ${k.grade} is ${killedBand(page, k.grade)})</p>` + notKilled(k);
}

// What a card says of the functions in files that have changed since the
// mutation tool ran, and what measures them again.
const mutantsChanged = (page, functions) => functions.filter((f) => mutantsStale(page, f)).length;
function mutantStaleLine(page, functions) {
  const n = mutantsChanged(page, functions);
  if (n === 0) return '';
  const what = n === functions.length ? 'Changed' : `${n} of ${functions.length} functions are in files changed`;
  return `<p class="stale">${what} since the mutation tool last ran, so the mutants are not counted. Run <code>umlv --mutate</code> to measure again.</p>`;
}

// The most unread files a card names: a folder can hold any number.
const UNREAD_NAMED = 3;

// Why a file could not be read: the line its scanner stopped on, when it
// gives one, and what it says is wrong there.
function because(u) {
  const said = [u.line ? `line ${u.line}` : '', u.why || ''].filter(Boolean).join(': ');
  return said ? ` (${said})` : '';
}

// The first few of the files that could not be read as code, each a link
// to where its scanner stopped, and how many more there are.
function unreadFiles(page, unread) {
  const named = unread.slice(0, UNREAD_NAMED).map((u) => `<a href="${link(page, u.file, u.line)}">${esc(u.file)}</a>${esc(because(u))}`);
  const more = unread.length - named.length;
  return named.join(', ') + (more > 0 ? ` and ${more} more` : '');
}

// What a module's or a type's card says of them. Their functions are not
// in the list below, which is why there is no grade.
function unreadLine(page, unread) {
  if (!unread || unread.length === 0) return '';
  const their = unread.length === 1 ? 'Its' : 'Their';
  return `<p class="stale">${unreadFiles(page, unread)} could not be read as code. ${their} functions are not listed, so there is no grade.</p>`;
}

// What a folder's card says of them: a folder lists no functions. named is
// those of the folder's own module, when the card has just named them.
function unreadInFolder(page, b, named) {
  const rest = unreadIn(modulesIn(page, b.key)).filter((u) => !named.includes(u));
  if (rest.length) return `<p class="stale">${unreadFiles(page, rest)} could not be read as code, so the folder has no grade.</p>`;
  return named.length ? '<p class="stale">A file of this module could not be read as code, so the folder has no grade either.</p>' : '';
}

// What a card says of the functions in files that have changed since the
// tests ran, and what measures them again. It is the file that is known to
// have changed: which of its functions did, nobody has looked.
function staleLine(page, functions) {
  const n = functions.filter((f) => isStale(page, f)).length;
  if (n === 0) return '';
  const what = n === functions.length ? 'Changed' : `${n} of ${functions.length} functions are in files changed`;
  return `<p class="stale">${what} since the tests last ran, so there is no grade. Run <code>umlv --metrics</code> to measure again.</p>`;
}

// On a page with second lamps each function says how many of its mutants
// were killed, of those judged.
function functionTable(page, functions) {
  const fns = [...functions].sort((a, b) => (b.crap ?? -1) - (a.crap ?? -1));
  const rows = fns.map((f, i) => functionRow(page, f, i === 0)).join('');
  const killed = page.mutation ? ['<th>killed</th>', ' · killed: mutants killed, of those judged'] : ['', ''];
  return `<h3>Functions</h3><table><thead><tr><th>function</th><th>crap</th><th>cc</th><th>cov</th>${killed[0]}</tr></thead>` +
    `<tbody>${rows}</tbody></table><p class="hint">+ callable from other modules · − not${killed[1]}</p>`;
}

const orDash = (value, show) => (value != null ? show(value) : '–');

// The first row is the worst function, when it has a score at all. One
// whose file has changed since the tests ran says so where its coverage would be.
function functionRow(page, f, top) {
  const covered = isStale(page, f) ? 'changed' : orDash(f.coverage, (c) => `${Math.round(c * 100)}%`);
  return `<tr${top && f.crap != null ? ' class="worst"' : ''}>` +
    `<td>${visibility(f)} <a href="${link(page, f.file, f.line)}">${esc(f.name)}</a></td>` +
    `<td>${orDash(f.crap, fmt)}</td><td>${f.cc}</td>` +
    `<td>${covered}</td>${killedCell(page, f)}</tr>`;
}

// A function's mutants: how many were killed of those judged, with the rest
// told apart for whoever points at it. One whose file has changed since the
// mutation tool ran says so, and one with no mutant judged has a dash.
function killedCell(page, f) {
  if (!page.mutation) return '';
  if (mutantsStale(page, f)) return '<td>changed</td>';
  const k = f.mutants;
  if (!k) return '<td>–</td>';
  return `<td title="${k.killed} killed, ${k.survived} survived, ${k.uncovered} not run by any test">${k.killed}/${judged(k)}</td>`;
}

// The UML mark for whether other modules can call a function.
const visibility = (f) => f.exported
  ? '<span class="vis" title="exported">+</span>'
  : '<span class="vis" title="not exported">−</span>';

// The modules in a folder, its own module among them, and their functions.
const modulesIn = (page, key) => page.modules.filter((m) => `${m.tree.join('/')}/`.startsWith(`${key}/`));
const inside = (page, key) => modulesIn(page, key).flatMap((m) => m.functions);

// Whose mutants a folder's second lamp is read from: those of the modules
// inside that have one of their own. A module of a language with no
// mutation tool, or with no mutant judged, adds none, and the card says
// when there is such a module.
function mutantsOver(page, b) {
  const all = modulesIn(page, b.key);
  const lit = all.filter((m) => m.mutation).length;
  return lit === all.length ? ', over all the functions inside' : `, over the functions of ${lit} of ${all.length} modules inside`;
}

// How many of a folder's modules the first lamp is read from. On a page
// with second lamps the card says which lamp it speaks of.
function measuredLine(page, b) {
  const [modules, measured] = page.mutation ? ['modules ', 'have a grade'] : ['', 'measured'];
  return b.measured === b.modules
    ? `<p>${b.measured} of ${b.modules} ${modules}${measured}</p>`
    : `<p>${b.measured} of ${b.modules} modules ${measured}${b.pool ? '; the grade covers only those' : ''}</p>`;
}

// A folder that holds a function changed since the tests ran has no grade,
// as a module that holds one has none; nor has a folder that holds a file
// that could not be read as code.
function folderGrade(page, b, named) {
  const mutants = mutantSection(page, b.mutation, inside(page, b.key), 'Mutants', mutantsOver(page, b));
  if (!b.pool) return '<p>Grade: not measured</p>' + unreadInFolder(page, b, named) + staleLine(page, inside(page, b.key)) + mutants;
  const s = b.pool.stats;
  return `<p>Grade: ${b.grade} (μ + σ = ${fmt(s.mu + s.sigma)} over all ${b.pool.functions} measured functions inside; ` +
    `${b.grade} is ${bandOf(page, b.grade)})</p>` + statsLine(s) + mutants;
}

function folderSection(page, b, named) {
  const children = viewAt(page, b.key.split('/')).boxes.filter((c) => c.key !== b.key);
  const items = children.map((c) => `<li>${dots(page, c)}${esc(c.label)}</li>`).join('');
  const worst = b.worst ? `<p>Worst module: ${esc(b.worst.label)}, ${b.worst.grade} (μ + σ = ${fmt(b.worst.score)})</p>` : '';
  return folderGrade(page, b, named) + worst + measuredLine(page, b) + `<button data-open="${esc(b.key)}">Open</button>` +
    `<h3>Contents</h3><ul>${items}</ul>`;
}

// What is said beside a partner: an import that breaks the dependency rule
// is marked on both of its ends, and so is one that inherits or implements.
// The two are separate facts about a partner, and are set apart as such.
function partnerNotes(side, k) {
  const kinds = own(side.kinds, k);
  const said = [
    kinds ? `<span class="kind">${esc(kinds.join(', '))}</span>` : '',
    side.bad.includes(k) ? `<span class="bad"><span class="x">✗</span> breaks ${RULE}</span>` : '',
  ].filter(Boolean);
  return said.length ? ' ' + said.join(' · ') : '';
}

// A box's partners on one side.
function partners(title, side) {
  if (side.on.length + side.off.length === 0) return '';
  const items = side.on.map((k) => `<li>${esc(displayName(k))}${partnerNotes(side, k)}</li>`).join('') +
    side.off.map((k) => `<li class="off">${esc(k)} (outside)${partnerNotes(side, k)}</li>`).join('');
  return `<h3>${title}</h3><ul>${items}</ul>`;
}
