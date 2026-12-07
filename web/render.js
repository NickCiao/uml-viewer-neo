// render.js: positions in; SVG for the diagram and HTML for the header and
// card out, as strings. No DOM here, so all of it runs under node --test.
import { GEOMETRY as G, own, viewAt } from './model.js';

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

export function renderDiagram(view, pos, ui) {
  if (view.boxes.length === 0) return '<p class="empty">Nothing to show here.</p>';
  const sel = ui.selected;
  const selBox = view.boxes.find((b) => b.key === sel) || null;
  const selLib = view.libraries.find((l) => l.key === sel) || null;
  const partners = new Set(selBox ? [...selBox.uses.on, ...selBox.usedBy.on]
    : selLib ? view.boxes.filter((b) => b.uses.on.includes(sel)).map((b) => b.key) : []);
  const nameOf = (key) => {
    const b = view.boxes.find((x) => x.key === key);
    return b ? b.name + (holds(b) ? '/' : '') : displayName(key);
  };
  const dim = (key) => sel && key !== sel && !partners.has(key);
  const isFolder = (key) => view.boxes.some((b) => b.key === key && holds(b));
  const drawn = new Map(view.arrows.map((a) => [`${a.from}\n${a.to}`, a]));

  const arrows = pos.edges.map((e) => {
    const touches = sel && (e.from === sel || e.to === sel);
    if (!ui.arrows && !touches) return '';
    const a = drawn.get(`${e.from}\n${e.to}`) || { imports: [] };
    const cls = (touches ? 'arrow hi' : sel ? 'arrow faded' : 'arrow') + (a.breaks ? ' bad' : '');
    const head = (a.isa ? 'isa' : 'head') + (a.breaks ? '-bad' : touches ? '-hi' : '');
    const d = 'M' + e.points.map(([x, y]) => `${x},${y}`).join(' L');
    const text = arrowText(nameOf(e.from), nameOf(e.to), a.imports, isFolder(e.from) || isFolder(e.to));
    return `<g class="edge"><title>${esc(text)}</title>` +
      `<path class="hit" d="${d}"/><path class="${cls}" d="${d}" marker-end="url(#${head})"/></g>`;
  }).join('');

  const boxes = view.boxes.map((b) => {
    const p = pos.nodes[b.key];
    const cls = ['box', holds(b) ? 'folder' : '', b.key === sel ? 'selected' : '', dim(b.key) ? 'dim' : '']
      .filter(Boolean).join(' ');
    const cy = G.padY + G.line / 2;
    const tx = G.padX + G.lamp + G.gap;
    const usedBy = badge(b.usedBy, 'used by', p.w - 4, -9);
    const uses = badge(b.uses, 'uses', p.w - 4, p.h + 14);
    return `<g class="${cls}" data-key="${esc(b.key)}" transform="translate(${p.x},${p.y})">` +
      `<rect width="${p.w}" height="${p.h}" rx="2"/>` +
      `<circle class="lamp lamp-${b.grade}" cx="${G.padX + G.lamp / 2}" cy="${cy}" r="${G.lamp / 2}"><title>${esc(lampText(b))}</title></circle>` +
      `<text class="name" x="${tx}" y="${cy + 4.5}"><title>${esc(b.name)}</title>${esc(b.label)}</text>` +
      (b.detail ? `<text class="detail" x="${tx}" y="${cy + G.line + 4}">${esc(b.detail)}</text>` : '') +
      usedBy + uses + '</g>';
  }).join('');

  const libs = view.libraries.map((l) => {
    const p = pos.nodes[l.key];
    const cls = ['lib', l.key === sel ? 'selected' : '', dim(l.key) ? 'dim' : ''].filter(Boolean).join(' ');
    return `<g class="${cls}" data-key="${esc(l.key)}" transform="translate(${p.x},${p.y})">` +
      `<ellipse cx="${p.w / 2}" cy="${p.h / 2}" rx="${p.w / 2}" ry="${p.h / 2}"/>` +
      `<text x="${p.w / 2}" y="${p.h / 2 + 4}" text-anchor="middle">${esc(l.name)}</text></g>`;
  }).join('');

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
  const kinds = [...new Set(imports.map((i) => i.kind).filter(Boolean))].sort();
  const head = `${from} → ${to}` + (!list && kinds.length ? ` (${kinds.join(', ')})` : '');
  const bad = imports.filter((i) => i.breaks).length;
  if (!list) return bad ? `${head}\n✗ breaks ${RULE}` : head;
  const n = imports.length;
  const lines = imports.slice(0, LISTED).map((i) => `${i.breaks ? '✗ ' : ''}${i.from} → ${i.to}${i.kind ? ` (${i.kind})` : ''}`);
  if (n > LISTED) lines.push(`… and ${n - LISTED} more`);
  const broken = bad ? `, ✗ ${bad} break${bad === 1 ? 's' : ''} ${RULE}` : '';
  return `${head} (${n} import${n === 1 ? '' : 's'}${broken})\n` + lines.join('\n');
}

function lampText(b) {
  if (b.grade === 'unlit') return 'Not measured';
  if (b.pool) return `All functions inside, taken together: ${b.grade} (μ + σ = ${fmt(b.pool.stats.mu + b.pool.stats.sigma)})`;
  if (!b.stats) return `Grade: ${b.grade} (no functions to score)`;
  return `Grade: ${b.grade} (μ + σ = ${fmt(b.stats.mu + b.stats.sigma)})`;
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

export function renderHeader(page, view, notice, ui) {
  // Below a module the trail ends at its types. The module's own place is a
  // folder to go back to only when it has modules under it.
  const folders = view.types && !view.alsoFolder ? view.folder.slice(0, -1) : view.folder;
  const crumbs = [`<a data-folder="">${esc(page.repo)}</a>`].concat(folders.map((seg, i) =>
    `<a data-folder="${esc(view.folder.slice(0, i + 1).join('/'))}">${esc(seg)}/</a>`),
  view.types ? [`<span class="here">${esc(view.module.name)} types</span>`] : []).join(' ');
  const c = view.counts;
  const legend = page.coverageAt
    ? [['red', 'high'], ['amber', 'medium'], ['green', 'low'], ['unlit', 'not measured']]
        .map(([g, label]) => `<span><span class="lamp-dot lamp-${g}"></span>${c[g]} ${label}</span>`).join(' · ')
    : '<span><span class="lamp-dot lamp-unlit"></span>not measured: run <code>umlv --metrics</code></span>';
  const times = `<span class="label">scanned</span> ${stamp(page.scannedAt)} · <span class="label">coverage</span> ` +
    (page.coverageAt ? stamp(page.coverageAt) : 'none yet');
  // With levels in the policy, the legend also counts the imports that break them, repo-wide.
  const rule = view.levels
    ? `<span>${BAD_MARK} ${view.breaks} import${view.breaks === 1 ? ' breaks' : 's break'} ${RULE}</span>` : '';
  return `<nav class="crumbs">${crumbs}</nav>` +
    `<div class="legend">${legend}<span>→ ${view.types ? 'uses' : 'imports'}</span>` +
    (view.isa ? `<span>${ISA_MARK} inherits or implements</span>` : '') + rule +
    `<span><b>3+2</b> partners: used by above, uses below; +n outside this ${view.types ? 'module' : 'folder'}</span>` +
    `<button data-toggle-arrows>arrows ${ui.arrows ? 'on' : 'off'}</button></div>` +
    `<div class="times">${times}</div>` +
    (notice ? `<p class="notice">${esc(notice)}</p>` : '');
}

export function renderCard(page, view, key) {
  const lib = view.libraries.find((l) => l.key === key);
  if (lib) {
    const users = view.boxes.filter((b) => b.uses.on.includes(key)).map((b) => b.key);
    return `<h2>${esc(lib.name)}</h2><p class="path">outside library</p>` + partners('Used by', { on: users, off: [], bad: [], kinds: {} });
  }
  const b = view.boxes.find((x) => x.key === key);
  if (!b) return '';
  const m = b.moduleId ? page.modules.find((x) => x.id === b.moduleId) : null;
  let html = `<h2><span class="lamp-dot lamp-${b.grade}"></span>${esc(b.name)}${holds(b) ? '/' : ''}</h2>`;
  if (b.kind === 'type') html += typeSection(page, view.module, b.part);
  if (m) html += moduleSection(page, m, b.kind === 'both' ? 'This module' : 'Grade');
  if (b.types) html += `<p>${b.types} type${b.types === 1 ? '' : 's'}</p><button data-types="${esc(b.key)}">Open</button>`;
  if (holds(b)) html += folderSection(page, b);
  return html + partners('Uses', b.uses) + partners('Used by', b.usedBy);
}

const link = (page, path, line) => esc(page.editorPrefix + encodeURI(path) + (line ? `:${line}` : ''));

// A type's card, or the card of a module's other functions: what it is,
// where it is declared, and its methods graded as a module's functions are.
function typeSection(page, mod, part) {
  const what = part.funcs ? `The functions of ${esc(mod.name)} that are no type's methods`
    : `${part.interface ? 'Interface' : 'Type'} in ${esc(mod.name)}`;
  const where = part.funcs ? '' : `<a class="path" href="${link(page, part.file, part.line)}">${esc(part.file)}:${part.line}</a>`;
  return where + `<p class="stats">${what}</p>` + gradeSection(page, part, 'Grade');
}

const statsLine = (s) => `<p class="stats">CRAP mean ${fmt(s.mu)} · spread ${fmt(s.sigma)} · worst ${fmt(s.max)}</p>`;

// A box that is both a module and a folder has two grades, so the module's is
// labelled "This module" to keep it apart from the folder's.
function moduleSection(page, m, title) {
  let html = `<a class="path" href="${link(page, m.source)}">${esc(m.source || '.')}</a>`;
  // On a box that is also a folder the level is the module's own; the folder can span several.
  if (m.level) html += `<p class="stats">${title === 'This module' ? 'This module\'s level: ' : 'Level '}${m.level} of ${page.levels}, counted from the outside in</p>`;
  return html + gradeSection(page, m, title);
}

// The grade of a module, or of a type or the other functions inside one,
// with the functions it was read from, worst first.
function gradeSection(page, m, title) {
  let html = '';
  if (m.grade === 'unlit') return html + `<p>${title}: not measured</p>`;
  if (!m.stats) return html + `<p>${title}: ${m.grade} (no functions to score)</p>`;
  const band = (page.bands || {})[m.grade] || '';
  html += `<p>${title}: ${m.grade} (μ + σ = ${fmt(m.stats.mu + m.stats.sigma)}; ${m.grade} is ${esc(band)})</p>`;
  html += statsLine(m.stats);
  const fns = [...m.functions].sort((a, b) => (b.crap ?? -1) - (a.crap ?? -1));
  const rows = fns.map((f, i) =>
    `<tr${i === 0 && f.crap != null ? ' class="worst"' : ''}>` +
    `<td>${visibility(f)} <a href="${link(page, f.file, f.line)}">${esc(f.name)}</a></td>` +
    `<td>${f.crap != null ? fmt(f.crap) : '–'}</td><td>${f.cc}</td>` +
    `<td>${f.coverage != null ? Math.round(f.coverage * 100) + '%' : '–'}</td></tr>`).join('');
  return html + '<h3>Functions</h3><table><thead><tr><th>function</th><th>crap</th><th>cc</th><th>cov</th></tr></thead>' +
    `<tbody>${rows}</tbody></table><p class="hint">+ callable from other modules · − not</p>`;
}

// The UML mark for whether other modules can call a function.
const visibility = (f) => f.exported
  ? '<span class="vis" title="exported">+</span>'
  : '<span class="vis" title="not exported">−</span>';

function folderSection(page, b) {
  const children = viewAt(page, b.key.split('/')).boxes.filter((c) => c.key !== b.key);
  const items = children.map((c) => `<li><span class="lamp-dot lamp-${c.grade}"></span>${esc(c.label)}</li>`).join('');
  let html = '<p>Grade: not measured</p>';
  if (b.pool) {
    const s = b.pool.stats;
    const band = (page.bands || {})[b.grade] || '';
    html = `<p>Grade: ${b.grade} (μ + σ = ${fmt(s.mu + s.sigma)} over all ${b.pool.functions} measured functions inside; ` +
      `${b.grade} is ${esc(band)})</p>` + statsLine(s);
  }
  if (b.worst) html += `<p>Worst module: ${esc(b.worst.label)}, ${b.worst.grade} (μ + σ = ${fmt(b.worst.score)})</p>`;
  html += b.measured === b.modules
    ? `<p>${b.measured} of ${b.modules} measured</p>`
    : `<p>${b.measured} of ${b.modules} modules measured; the grade covers only those</p>`;
  return html + `<button data-open="${esc(b.key)}">Open</button>` +
    `<h3>Contents</h3><ul>${items}</ul>`;
}

// A box's partners on one side; an import that breaks the dependency rule is
// marked on both of its ends, and so is one that inherits or implements. The
// two are separate facts about a partner, and are set apart as such.
function partners(title, side) {
  if (side.on.length + side.off.length === 0) return '';
  const notes = (k) => {
    const kinds = own(side.kinds, k);
    const said = [
      kinds ? `<span class="kind">${esc(kinds.join(', '))}</span>` : '',
      side.bad.includes(k) ? `<span class="bad"><span class="x">✗</span> breaks ${RULE}</span>` : '',
    ].filter(Boolean);
    return said.length ? ' ' + said.join(' · ') : '';
  };
  const items = side.on.map((k) => `<li>${esc(displayName(k))}${notes(k)}</li>`).join('') +
    side.off.map((k) => `<li class="off">${esc(k)} (outside)${notes(k)}</li>`).join('');
  return `<h3>${title}</h3><ul>${items}</ul>`;
}
