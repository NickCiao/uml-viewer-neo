import { test } from 'node:test';
import assert from 'node:assert/strict';
import { viewAt, typesAt, moduleAt, FUNCS } from './model.js';
import { renderDiagram, renderHeader, renderCard } from './render.js';
import { onEscape, restore } from './app.js';
import { zoo, fn } from './testdata/zoo.js';

const on = { selected: null, arrows: true };
const box = (view, key) => view.boxes.find((b) => b.key === key);
const fakePos = (view) => ({
  width: 400, height: 300,
  nodes: Object.fromEntries(view.boxes.map((b, i) => [b.key, { x: 0, y: i * 60, w: b.width, h: b.height }])),
  edges: view.arrows.map((a) => ({ from: a.from, to: a.to, points: [[0, 0], [10, 10]] })),
});

test('a module that declares types is marked as one that opens, and a folder still opens into its modules', () => {
  const top = viewAt(zoo, []);
  assert.deepEqual(top.boxes.map((b) => [b.key, b.kind, b.label, b.types]),
    [['plain', 'module', 'plain', 0], ['ports', 'module', 'ports ›', 3], ['sql', 'both', 'sql/ ›', 0]]);
  // inside sql/ its own module is a box again, and that one opens into the types
  const inside = viewAt(zoo, ['sql']);
  assert.deepEqual(inside.boxes.map((b) => [b.key, b.kind, b.label, b.types]),
    [['sql', 'module', 'sql ›', 3], ['sql/driver', 'module', 'driver ›', 1]]);
  assert.equal(moduleAt(zoo, ['ports']).id, 'zoo/ports');
  assert.equal(moduleAt(zoo, ['plain']), null);
  assert.equal(moduleAt(zoo, ['nowhere']), null);
  assert.equal(typesAt(zoo, ['plain']), null);
});

test('below a module there is a box for each type and one for its other functions', () => {
  const view = typesAt(zoo, ['sql']);
  assert.deepEqual([view.folder, view.types, view.module.id, view.alsoFolder, view.libraries], [['sql'], true, 'zoo/sql', true, []]);
  assert.deepEqual(view.boxes.map((b) => [b.key, b.kind, b.label, b.detail, b.grade]), [
    [FUNCS, 'type', '(functions)', '2 functions', 'red'], ['Bare', 'type', 'Bare', '', 'green'],
    ['base', 'type', 'base', '', 'green'], ['Store', 'type', 'Store', '', 'green']]);
  assert.deepEqual(view.counts, { red: 1, amber: 0, green: 3, unlit: 0 });
  // a method goes with its type; a function, and a method on something the module does not declare, with the rest
  assert.deepEqual(box(view, 'Store').part.functions.map((f) => f.name), ['Store.Get', 'Store.Put']);
  assert.deepEqual(box(view, FUNCS).part.functions.map((f) => f.name), ['Open', 'missing.Lost']);
  assert.deepEqual(box(view, 'Bare').part.functions, []);
  assert.equal(box(view, FUNCS).stats.max, 14);
  assert.equal(box(view, 'Bare').stats, null);
  // a type is no module and no folder
  const store = box(view, 'Store');
  assert.deepEqual([store.moduleId, store.pool, store.worst, store.hidden], [null, null, null, 0]);
  assert.equal(typesAt(zoo, ['ports']).alsoFolder, false);
  assert.deepEqual(typesAt(zoo, ['ports']).boxes.map((b) => [b.key, b.detail]),
    [['Both', '«interface»'], ['Named', '«interface»'], ['Repo', '«interface»']]); // nothing but methods: no box for the rest
  const one = { ...zoo, modules: zoo.modules.map((m) => (m.id === 'zoo/sql' ? { ...m, functions: [fn('Open', 1)] } : m)) };
  assert.equal(box(typesAt(one, ['sql']), FUNCS).detail, '1 function');
});

test('an arrow runs from a type to each type of its module that it names, and partners outside are named by their module', () => {
  const view = typesAt(zoo, ['sql']);
  assert.deepEqual(view.arrows, [
    { from: 'Store', to: 'base', imports: [{ from: 'Store', to: 'base' }] },
    { from: FUNCS, to: 'Store', imports: [{ from: FUNCS, to: 'Store' }] }]);
  // a type of a module that is not on the page is left out
  assert.deepEqual(box(view, 'Store').uses, { on: ['base'], off: ['ports.Repo'], bad: [], kinds: { 'ports.Repo': ['implements'] } });
  assert.deepEqual(box(view, 'Store').usedBy, { on: [FUNCS], off: ['sql/driver.Conn'], bad: [], kinds: {} });
  assert.deepEqual(box(view, FUNCS).uses, { on: ['Store'], off: ['ports.Named'], bad: [], kinds: {} });
  assert.deepEqual(box(view, 'base').usedBy.on, ['Store']);
  // seen from the other module: who is built on its types, and whose functions name them
  const ports = typesAt(zoo, ['ports']);
  assert.deepEqual(ports.arrows.map((a) => [a.from, a.to, a.isa, a.imports]), [
    ['Both', 'Named', true, [{ from: 'Both', to: 'Named', kind: 'inherits' }]],
    ['Both', 'Repo', true, [{ from: 'Both', to: 'Repo', kind: 'inherits' }]]]);
  assert.deepEqual(box(ports, 'Named').usedBy,
    { on: ['Both'], off: ['sql (functions)', 'sql.base'], bad: [], kinds: { Both: ['inherits'], 'sql.base': ['implements'] } });
  assert.deepEqual(box(ports, 'Repo').usedBy.off, ['sql.Store']);
  assert.deepEqual(box(ports, 'Both').uses.kinds, { Named: ['inherits'], Repo: ['inherits'] });
});

test('the legend knows the hollow triangle when only types have a kind, and counts what the page counts', () => {
  const bare = { ...zoo, levels: 2, modules: zoo.modules.map((m) => ({ ...m, kinds: undefined, breaks: m.id === 'zoo/sql' ? ['zoo/ports'] : undefined })) };
  assert.deepEqual([viewAt(bare, []).isa, typesAt(bare, ['ports']).isa], [true, true]);
  assert.deepEqual([typesAt(bare, ['ports']).levels, typesAt(bare, ['ports']).breaks], [2, 1]); // repo-wide, as everywhere
  const none = { ...bare, modules: bare.modules.map((m) => ({ ...m, types: (m.types || []).map((t) => ({ ...t, uses: [] })), funcs: undefined })) };
  assert.equal(viewAt(none, []).isa, false);
  // the functions of a module can only name a type, but a kind there would count too
  const odd = { ...none, modules: none.modules.map((m) => (m.id === 'zoo/sql' ? { ...m, funcs: { grade: 'green', uses: [{ module: 'zoo/ports', type: 'Repo', kind: 'implements' }] } } : m)) };
  assert.equal(viewAt(odd, []).isa, true);
});

test('the trail ends at the module\'s types, and leads back to its folder only when it has one', () => {
  const sql = renderHeader(zoo, typesAt(zoo, ['sql']), null, on);
  assert.ok(sql.includes('<nav class="crumbs" aria-label="Folders"><a href="#" data-folder="">zoo</a> <a href="#f=sql" data-folder="sql">sql/</a> <span class="here" aria-current="page">sql types</span></nav>'));
  // the link back to the folder is to the folder, not to the types the page is showing
  assert.ok(renderHeader(zoo, typesAt(zoo, ['sql']), null, { ...on, folder: ['sql'], types: true }).includes('<a href="#f=sql" data-folder="sql">sql/</a>'));
  const driver = renderHeader(zoo, typesAt(zoo, ['sql', 'driver']), null, on);
  assert.ok(driver.includes('<a href="#" data-folder="">zoo</a> <a href="#f=sql" data-folder="sql">sql/</a> <span class="here" aria-current="page">driver types</span></nav>'));
  const ports = renderHeader(zoo, typesAt(zoo, ['ports']), null, on);
  assert.ok(ports.includes('<nav class="crumbs" aria-label="Folders"><a href="#" data-folder="">zoo</a> <span class="here" aria-current="page">ports types</span></nav>'));
  // the view goes by the name on the module's box, its folder's, whatever the package inside is called
  const cmd = { ...zoo, modules: zoo.modules.map((m) => (m.id === 'zoo/sql/driver' ? { ...m, name: 'main' } : m)) };
  assert.ok(renderHeader(cmd, typesAt(cmd, ['sql', 'driver']), null, on).includes('<span class="here" aria-current="page">driver types</span>'));
  assert.ok(renderCard(cmd, typesAt(cmd, ['sql', 'driver']), 'Conn').includes('<p class="stats">Type in driver</p>'));
  // a module at the top of the repo has no folder to go by, and goes by its own name
  const flat = { ...zoo, modules: zoo.modules.map((m) => (m.id === 'zoo/ports' ? { ...m, tree: [] } : m)) };
  assert.ok(renderHeader(flat, typesAt(flat, []), null, on).includes('<nav class="crumbs" aria-label="Folders"><a href="#" data-folder="">zoo</a> <span class="here" aria-current="page">ports types</span></nav>'));
  // an arrow here is a use, not an import, and what is outside is outside the module
  assert.ok(ports.includes('<span>→ uses</span>') && ports.includes('+n outside this module</span>'));
  assert.ok(ports.includes('inherits or implements'));
  const top = renderHeader(zoo, viewAt(zoo, []), null, on);
  assert.ok(top.includes('<span>→ imports</span>') && top.includes('+n outside this folder</span>') && !top.includes('class="here"'));
});

test('a type is drawn as a box that holds nothing, and an arrow between two says its kind', () => {
  const view = typesAt(zoo, ['ports']);
  const svg = renderDiagram(view, fakePos(view), on);
  assert.ok(svg.includes('<g class="box" data-key="Both"') && !svg.includes('class="box folder"'));
  assert.ok(svg.includes('<text class="detail" x="30" y="41">«interface»</text>'));
  assert.ok(svg.includes('<title>Both → Named (inherits)</title>'));
  assert.equal((svg.match(/marker-end="url\(#isa\)"/g) || []).length, 2);
  const sql = typesAt(zoo, ['sql']);
  const drawn = renderDiagram(sql, fakePos(sql), on);
  assert.ok(drawn.includes('<title>(functions) → Store</title>') && drawn.includes('<title>uses: base, ports.Repo (outside)</title>1+1</text>'));
  // a folder is still drawn as one where modules are
  const top = viewAt(zoo, []);
  assert.ok(renderDiagram(top, fakePos(top), on).includes('<g class="box folder" data-key="sql"'));
});

test('a type\'s card says what it is, links to its declaration and grades its methods', () => {
  const view = typesAt(zoo, ['sql']);
  const store = renderCard(zoo, view, 'Store');
  assert.ok(store.startsWith('<h2><span class="lamp-dot lamp-green"></span>Store</h2>' +
    '<a class="path" href="vscode://file/r/sql/sql.go:12">sql/sql.go:12</a><p class="stats">Type in sql</p>' +
    '<p>Grade: green (μ + σ = 4.0; green is at most 8)</p>'));
  assert.ok(store.includes('>Store.Put</a>') && !store.includes('>Open</a>'));
  assert.ok(store.includes('<h3>Uses</h3><ul><li>base</li><li class="off">ports.Repo (outside) <span class="kind">implements</span></li></ul>'));
  assert.ok(store.includes('<h3>Used by</h3><ul><li>(functions)</li><li class="off">sql/driver.Conn (outside)</li></ul>'));
  const rest = renderCard(zoo, view, FUNCS);
  assert.ok(rest.startsWith('<h2><span class="lamp-dot lamp-red"></span>(functions)</h2>' +
    '<p class="stats">The functions of sql that are no type\'s methods</p><p>Grade: red (μ + σ = 14.0; red is over 12)</p>'));
  assert.ok(rest.includes('>Open</a>') && rest.includes('>missing.Lost</a>') && !rest.includes('>Store.Get</a>'));
  assert.ok(renderCard(zoo, view, 'Bare').includes('<p>Grade: green (no functions to score)</p>'));
  const repo = renderCard(zoo, typesAt(zoo, ['ports']), 'Repo');
  assert.ok(repo.includes('<p class="stats">Interface in ports</p>'));
  assert.ok(renderCard(zoo, typesAt(zoo, ['sql', 'driver']), 'Conn').includes('<p>Grade: not measured</p>'));
});

test('a module\'s card offers its types, and a folder\'s card does not', () => {
  const ports = renderCard(zoo, viewAt(zoo, []), 'ports');
  assert.ok(ports.includes('<p>3 types</p><button data-types="ports">Open</button>'));
  assert.ok(!renderCard(zoo, viewAt(zoo, []), 'plain').includes('data-types'));
  assert.ok(!renderCard(zoo, viewAt(zoo, []), 'sql').includes('data-types')); // it opens into its folder
  assert.ok(renderCard(zoo, viewAt(zoo, ['sql']), 'sql').includes('<button data-types="sql">Open</button>'));
  assert.ok(renderCard(zoo, viewAt(zoo, ['sql']), 'sql/driver').includes('<p>1 type</p><button data-types="sql/driver">Open</button>'));
});

test('a type with a method in a file changed since the tests has no grade, and its card says how many', () => {
  // as the page is told when sql/more.go has changed: Store has a method there, and the module a function of no type
  const late = structuredClone(zoo);
  late.stale = ['sql/more.go'];
  const sql = late.modules.find((m) => m.id === 'zoo/sql');
  sql.functions.push({ name: 'Store.Drop', file: 'sql/more.go', line: 4, exported: true, cc: 1 },
    { name: 'Shut', file: 'sql/more.go', line: 9, exported: true, cc: 1 });
  for (const part of [sql.types[0], sql.funcs]) Object.assign(part, { grade: 'unlit', stats: undefined });
  const view = typesAt(late, ['sql']);
  const why = ' functions are in files changed since the tests last ran, so there is no grade. Run <code>umlv --metrics</code> to measure again.</p><h3>Functions</h3>';
  const store = renderCard(late, view, 'Store');
  assert.ok(store.includes(`<p>Grade: not measured</p><p class="stale">1 of 3${why}`), store);
  // the method in that file says why it has no score, and the two others keep theirs
  assert.ok(store.includes('>Store.Drop</a></td><td>–</td><td>1</td><td>changed</td></tr>'), store);
  assert.equal(store.match(/<td>100%<\/td>/g).length, 2);
  // the functions that are no type's methods are counted the same way: Open, missing.Lost and Shut
  assert.ok(renderCard(late, view, FUNCS).includes(`<p>Grade: not measured</p><p class="stale">1 of 3${why}`));
  // a type with nothing in that file is graded as it was
  const base = renderCard(late, view, 'base');
  assert.ok(base.includes('<p>Grade: green') && !base.includes('stale') && !base.includes('changed'), base);
});

test('Esc leaves a module\'s types for the folder its box is in', () => {
  const at = (folder, selected = null) => ({ folder, types: true, selected, arrows: true });
  assert.deepEqual(onEscape(at(['sql'], 'Store'), zoo), at(['sql']));
  assert.deepEqual(onEscape(at(['sql']), zoo), { folder: ['sql'], types: false, selected: null, arrows: true }); // its own folder
  assert.deepEqual(onEscape(at(['sql', 'driver']), zoo), { folder: ['sql'], types: false, selected: null, arrows: true });
  assert.deepEqual(onEscape(at(['ports']), zoo), { folder: [], types: false, selected: null, arrows: true });
});

test('a link to the types of a module that has none any more opens the top with a notice', () => {
  const kept = restore(zoo, { folder: ['ports'], types: true, selected: 'Repo', arrows: true });
  assert.deepEqual(kept, { state: { folder: ['ports'], types: true, selected: 'Repo', arrows: true }, notice: null });
  const { state, notice } = restore(zoo, { folder: ['plain'], types: true, selected: 'X', arrows: false });
  assert.deepEqual(state, { folder: [], types: false, selected: null, arrows: false });
  assert.equal(notice, 'plain has no types in this scan; showing the top level.');
  // a folder that exists is no place for types unless a module sits exactly there
  assert.equal(restore({ ...zoo, modules: zoo.modules.filter((m) => m.id !== 'zoo/sql') }, { folder: ['sql'], types: true, selected: null, arrows: true }).notice,
    'sql has no types in this scan; showing the top level.');
  // a link that asks for types and names no module
  assert.equal(restore(zoo, { folder: [], types: true, selected: null, arrows: true }).notice, 'zoo has no types in this scan; showing the top level.');
});

test('a type of a module with a file that could not be read says why it has no grade', () => {
  // any of the module's types may have methods in the file, so none of them is graded
  const broken = structuredClone(zoo);
  const sql = broken.modules.find((m) => m.id === 'zoo/sql');
  sql.unread = [{ file: 'sql/more.go', line: 7, why: "expected ';', found 'EOF'" }];
  for (const part of [...sql.types, sql.funcs]) Object.assign(part, { grade: 'unlit', stats: undefined });
  const view = typesAt(broken, ['sql']);
  const WHY = '<p>Grade: not measured</p><p class="stale"><a href="vscode://file/r/sql/more.go:7">sql/more.go</a>' +
    ' (line 7: expected &#39;;&#39;, found &#39;EOF&#39;) could not be read as code. Its functions are not listed, so there is no grade.</p>';
  for (const key of ['Store', FUNCS]) {
    const html = renderCard(broken, view, key);
    assert.ok(html.includes(WHY), html);
  }
  // the methods that were read are listed with their scores all the same
  assert.ok(renderCard(broken, view, 'Store').includes(`${WHY}<h3>Functions</h3>`));
  // and a type of a module that was read whole says no such thing
  assert.ok(!renderCard(zoo, typesAt(zoo, ['sql']), 'Store').includes('could not be read'));
});
