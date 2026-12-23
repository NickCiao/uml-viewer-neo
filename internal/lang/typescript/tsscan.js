// tsscan prints the scan facts for one TypeScript/JavaScript project as JSON.
//
// Usage: node tsscan.js <project-root>
//
// One module per source file; index.* is its directory. Imports are resolved
// with TypeScript's own resolver against the nearest tsconfig, so path aliases
// and ESM-style "./x.js" specifiers land on the right file. Nothing needs to
// be installed in the project: a bare import is third-party by its name alone.
//
// TypeScript arrives as `ts`, defined by the wrapper umlv pipes in ahead of
// this script (see typescript.go). Nothing is looked up in node_modules.
'use strict';
const fs = require('fs');
const path = require('path');
const { builtinModules } = require('module');

const SOURCE = /\.(ts|tsx|mts|cts|js|jsx|mjs|cjs)$/;
const SKIP_DIRS = new Set([
  'node_modules', 'dist', 'build', 'out', 'coverage', 'vendor', 'tmp', 'temp',
  '__tests__', '__mocks__', '__fixtures__', 'test', 'tests', 'e2e', 'fixtures',
  'mutants', 'reports',
  // other languages' build output, test data and installed packages, met when a repo mixes languages
  'testdata', 'third_party', 'site-packages', 'venv', 'htmlcov', '_build', '__pycache__',
]);
const SKIP_FILE = /(\.d\.[cm]?ts$)|(\.(test|spec|stories|config)\.[^.]+$)|(^\..+rc\.[cm]?js$)/;

function sourceFiles(dir, out = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (!entry.name.startsWith('.') && !SKIP_DIRS.has(entry.name)) sourceFiles(full, out);
    } else if (SOURCE.test(entry.name) && !SKIP_FILE.test(entry.name)) {
      out.push(full);
    }
  }
  return out.sort();
}

// Tree path of a file: no extension, no "src" level, index is its directory.
function treePath(rel) {
  const parts = rel.replace(SOURCE, '').split('/').filter((p) => p !== 'src');
  if (parts[parts.length - 1] === 'index') parts.pop(); // the root index is the project itself
  return parts.join('/');
}

function main() {
  const root = fs.realpathSync(path.resolve(process.argv[2] || '.'));
  const rel = (file) => path.relative(root, file).split(path.sep).join('/');

  const files = sourceFiles(root);
  const known = new Set(files);

  // Compiler options of the nearest tsconfig, cached per directory.
  const optionCache = new Map();
  const fallback = {
    allowJs: true,
    moduleResolution: ts.ModuleResolutionKind.Bundler || ts.ModuleResolutionKind.NodeJs,
  };
  function optionsFor(dir) {
    if (optionCache.has(dir)) return optionCache.get(dir);
    let options = fallback;
    const config = ts.findConfigFile(dir, ts.sys.fileExists, 'tsconfig.json');
    if (config && config.startsWith(root)) {
      const read = ts.readConfigFile(config, ts.sys.readFile);
      if (!read.error) {
        const parsed = ts.parseJsonConfigFileContent(read.config, ts.sys, path.dirname(config));
        options = { ...parsed.options, allowJs: true };
        if (options.moduleResolution === undefined) options.moduleResolution = fallback.moduleResolution;
      }
    }
    optionCache.set(dir, options);
    return options;
  }

  // Workspace packages by name, so "@scope/pkg" finds its source entry.
  const workspaces = new Map();
  (function findPackages(dir, depth) {
    if (depth > 4) return;
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (!entry.isDirectory() || entry.name.startsWith('.') || entry.name === 'node_modules') continue;
      const sub = path.join(dir, entry.name);
      const manifest = path.join(sub, 'package.json');
      if (fs.existsSync(manifest)) {
        try {
          const name = JSON.parse(fs.readFileSync(manifest, 'utf8')).name;
          if (name) workspaces.set(name, sub);
        } catch (_) { /* not a readable manifest */ }
      }
      findPackages(sub, depth + 1);
    }
  })(root, 0);

  function firstKnown(bases) {
    for (const base of bases) {
      for (const ext of ['', '.ts', '.tsx', '.mts', '.cts', '.js', '.jsx', '.mjs', '.cjs']) {
        if (known.has(base + ext)) return base + ext;
      }
    }
    return null;
  }

  function workspaceEntry(spec) {
    for (const [name, dir] of workspaces) {
      if (spec === name) {
        return firstKnown([path.join(dir, 'src', 'index'), path.join(dir, 'index'),
          path.join(dir, 'src', 'main'), path.join(dir, 'lib', 'index')]);
      }
      if (spec.startsWith(name + '/')) {
        const tail = spec.slice(name.length + 1);
        return firstKnown([path.join(dir, 'src', tail), path.join(dir, tail),
          path.join(dir, 'src', tail, 'index'), path.join(dir, tail, 'index')]);
      }
    }
    return null;
  }

  function resolveImport(spec, from) {
    const hit = ts.resolveModuleName(spec, from, optionsFor(path.dirname(from)), ts.sys).resolvedModule;
    if (hit && !hit.isExternalLibraryImport) {
      const file = fs.existsSync(hit.resolvedFileName) ? fs.realpathSync(hit.resolvedFileName) : hit.resolvedFileName;
      if (known.has(file)) return file;
    }
    if (spec.startsWith('.')) {
      const base = path.resolve(path.dirname(from), spec);
      const bare = base.replace(/\.[cm]?jsx?$/, '');
      const bases = [base, bare, path.join(base, 'index'), path.join(bare, 'index')];
      return firstKnown(bases) || outside(bases);
    }
    return workspaceEntry(spec);
  }

  // A relative import can leave the scanned folder for a sibling project in
  // the same repo. The file is reported as it is on disk, so that umlv can
  // join the two when it scans the sibling as well.
  function outside(bases) {
    for (const base of bases) {
      for (const ext of ['', '.ts', '.tsx', '.mts', '.cts', '.js', '.jsx', '.mjs', '.cjs']) {
        const file = base + ext;
        if (!file.startsWith(root + path.sep) && SOURCE.test(file) && fs.existsSync(file) && fs.statSync(file).isFile()) return file;
      }
    }
    return null;
  }

  function packageName(spec) {
    const parts = spec.split('/');
    return spec.startsWith('@') ? parts.slice(0, 2).join('/') : parts[0];
  }

  const builtins = new Set(builtinModules);

  // Whether something nearer than the file's imports gives `name` another
  // meaning at `node`: a parameter or a type parameter, or a declaration in
  // a function body, block or namespace around it. (At the top of a file a
  // second declaration of an imported name is an error, so none is looked for.)
  function shadowed(node, name) {
    const K = ts.SyntaxKind;
    const named = (n) => n !== undefined && n.kind === K.Identifier && n.text === name;
    const binds = (b) => b !== undefined && (named(b) || (b.elements || []).some((e) => binds(e.name)));
    const declares = (st) => named(st.name) ||
      (st.kind === K.VariableStatement && st.declarationList.declarations.some((d) => binds(d.name)));
    for (let at = node.parent; at.kind !== K.SourceFile; at = at.parent) {
      if ((at.typeParameters || []).some((p) => named(p.name))) return true;
      if ((at.parameters || []).some((p) => binds(p.name))) return true;
      if ((at.kind === K.Block || at.kind === K.ModuleBlock) && at.statements.some(declares)) return true;
    }
    return false;
  }

  // What the file's classes and interfaces extend or implement, by where
  // the name was imported from: a project file, or 'package:' and a
  // package's name. 'inherits' for `extends`, 'implements' for
  // `implements`, and 'inherits' when it does both to one place.
  function heritageOf(file, sf) {
    const K = ts.SyntaxKind;
    const from = new Map(); // a local name -> the specifier it was imported from
    for (const st of sf.statements) {
      if (st.kind !== K.ImportDeclaration || !st.importClause) continue;
      const clause = st.importClause;
      const names = clause.namedBindings;
      if (clause.name) from.set(clause.name.text, st.moduleSpecifier.text);
      if (names && names.kind === K.NamespaceImport) from.set(names.name.text, st.moduleSpecifier.text);
      for (const el of names && names.kind === K.NamedImports ? names.elements : []) from.set(el.name.text, st.moduleSpecifier.text);
    }
    // ns.Base, (Base), Base!, (Base as any), <any>Base: each leads to a name.
    const wraps = new Set([K.PropertyAccessExpression, K.ParenthesizedExpression, K.NonNullExpression,
      K.AsExpression, K.SatisfiesExpression, K.TypeAssertionExpression]);
    const kinds = new Map();
    const todo = [sf]; // a list, not recursion: an expression can nest deeper than the stack
    while (todo.length > 0) {
      const node = todo.pop();
      for (const clause of node.heritageClauses || []) {
        const kind = clause.token === K.ExtendsKeyword ? 'inherits' : 'implements';
        for (const type of clause.types) {
          let name = type.expression;
          while (wraps.has(name.kind)) name = name.expression;
          const spec = name.kind === K.Identifier && !shadowed(node, name.text) ? from.get(name.text) : undefined;
          if (spec === undefined) continue;
          const target = resolveImport(spec, file) || (isPackage(spec) ? 'package:' + packageName(spec) : null);
          if (target && target !== file && kinds.get(target) !== 'inherits') kinds.set(target, kind);
        }
      }
      ts.forEachChild(node, (child) => { todo.push(child); });
    }
    return kinds;
  }

  // Whether an import no project file answers to names a package, not a
  // path or a path alias.
  const isPackage = (spec) => !spec.startsWith('.') && !spec.startsWith('/') && !/^[@~#]\//.test(spec);

  function importsOf(file, text, sf) {
    const out = [];
    const seen = new Set();
    const kinds = heritageOf(file, sf);
    const kindOf = (key) => (kinds.has(key) ? { kind: kinds.get(key) } : {});
    for (const { fileName: spec } of ts.preProcessFile(text, true, true).importedFiles) {
      const target = resolveImport(spec, file);
      if (target) {
        if (target !== file && !seen.has(target)) {
          seen.add(target);
          out.push({ to: rel(target), project: true, ...kindOf(target) });
        }
      } else if (isPackage(spec)) {
        const bare = spec.replace(/^node:/, '');
        const std = spec.startsWith('node:') || builtins.has(bare);
        const name = std ? 'node:' + bare.split('/')[0] : packageName(spec);
        if (!seen.has(name)) {
          seen.add(name);
          // A package may turn out to be another source of this repo, so
          // what is built on it is kept for umlv to draw if it is.
          out.push(std ? { to: name, project: false, std: true, module: name }
            : { to: name, project: false, module: name, ...kindOf('package:' + name) });
        }
      }
    }
    return out;
  }

  // 1 for the function, plus each branch, loop, case, catch, and short circuit.
  function complexity(fn) {
    const K = ts.SyntaxKind;
    let n = 1;
    (function visit(node) {
      switch (node.kind) {
        case K.IfStatement: case K.ConditionalExpression: case K.ForStatement:
        case K.ForInStatement: case K.ForOfStatement: case K.WhileStatement:
        case K.DoStatement: case K.CatchClause: case K.CaseClause:
          n++;
          break;
        case K.BinaryExpression: {
          const op = node.operatorToken.kind;
          if (op === K.AmpersandAmpersandToken || op === K.BarBarToken || op === K.QuestionQuestionToken) n++;
          break;
        }
        default:
      }
      ts.forEachChild(node, visit);
    })(fn);
    return n;
  }

  // The lines of a file that hold code: some part of a token is on them.
  // Any other line is empty or all comment. Only what spans lines is opened,
  // so most of a file is not read a second time. Null for a file with a line
  // end that is not LF or CRLF: a report that ends its lines at LF alone, as
  // Node's does, numbers the lines after it another way.
  function codeLines(sf) {
    if (/\r(?!\n)|[\u2028\u2029]/.test(sf.text)) return null;
    const lines = new Set();
    const lineOf = (pos) => sf.getLineAndCharacterOfPosition(pos).line + 1;
    const open = [sf];
    while (open.length > 0) {
      const node = open.pop();
      if (ts.isJSDoc(node)) continue;
      const from = lineOf(node.getStart(sf));
      const to = lineOf(node.getEnd());
      const parts = from === to ? [] : node.getChildren(sf);
      for (const part of parts) open.push(part);
      // one token, however many lines it is on: the text of a template is code
      for (let line = from; parts.length === 0 && line <= to; line++) lines.add(line);
    }
    return lines;
  }

  function functionsOf(file, sf) {
    const K = ts.SyntaxKind;
    const out = [];
    const code = codeLines(sf);
    const isFn = (n) => n && (n.kind === K.ArrowFunction || n.kind === K.FunctionExpression);
    const nameOf = (n) => (n && n.name && n.name.getText(sf)) || null;
    const flags = (n) => ts.getCombinedModifierFlags(n);

    // Top-level names exported by a statement of their own: `export { a, b as c }`,
    // `export default a`, or CommonJS `module.exports = { a }` and `exports.b = b`.
    const exportedNames = new Set();
    const addName = (n) => { if (n && n.kind === K.Identifier) exportedNames.add(n.text); };
    const isExports = (n) => /^(module\.exports|(module\.)?exports\.[\w$]+)$/.test(n.getText(sf));
    for (const st of sf.statements) {
      if (st.kind === K.ExportDeclaration && !st.moduleSpecifier && st.exportClause && st.exportClause.kind === K.NamedExports) {
        for (const el of st.exportClause.elements) exportedNames.add((el.propertyName || el.name).text);
      } else if (st.kind === K.ExportAssignment) {
        addName(st.expression);
      } else if (st.kind === K.ExpressionStatement && st.expression.kind === K.BinaryExpression &&
          st.expression.operatorToken.kind === K.EqualsToken && isExports(st.expression.left)) {
        const value = st.expression.right;
        addName(value);
        for (const p of value.kind === K.ObjectLiteralExpression ? value.properties : []) {
          addName(p.kind === K.ShorthandPropertyAssignment ? p.name : p.initializer);
        }
      }
    }
    // Whether a declaration is exported: by its own `export`, or, at the top
    // level, by name in one of the statements above.
    const top = (n) => n.parent === sf || (n.parent.parent.kind === K.VariableStatement && n.parent.parent.parent === sf);
    const isExported = (n) => (flags(n) & ts.ModifierFlags.Export) !== 0 ||
      (top(n) && n.name !== undefined && exportedNames.has(n.name.getText(sf)));
    // A private, protected or #private class member stays inside the class.
    const hidden = (member) => (flags(member) & (ts.ModifierFlags.Private | ts.ModifierFlags.Protected)) !== 0 ||
      (member.name !== undefined && member.name.kind === K.PrivateIdentifier);
    // A script, a file with no import or export, puts its top-level namespaces
    // in the global scope, where every other file can reach them.
    const script = !ts.isExternalModule(sf) && !/\.[cm]ts$/.test(file) &&
      optionsFor(path.dirname(file)).moduleDetection !== ts.ModuleDetectionKind.Force;
    // Namespaces made public through an alias, `export import Pub = Internal.Deep`,
    // by their path from the alias's own namespace and from the top.
    const aliased = new Set();
    (function aliases(node, at) {
      if (node.kind === K.ModuleDeclaration && node.name.kind === K.Identifier) at = [...at, node.name.text];
      if (node.kind === K.ImportEqualsDeclaration && (flags(node) & ts.ModifierFlags.Export) !== 0 &&
          node.moduleReference.kind !== K.ExternalModuleReference) {
        const target = node.moduleReference.getText(sf);
        aliased.add([...at, target].join('.')).add(target);
      }
      ts.forEachChild(node, (child) => aliases(child, at));
    })(sf, []);

    function record(name, fn, exported) {
      if (!fn.body) return; // an overload or an abstract method
      const start = sf.getLineAndCharacterOfPosition(fn.getStart(sf));
      const end = sf.getLineAndCharacterOfPosition(fn.getEnd());
      // Coverage counts from the body. `const f = () => ...` is itself a
      // statement that runs at import, on the same line as a one-line body.
      const body = sf.getLineAndCharacterOfPosition(fn.body.getStart(sf));
      // Node's report counts a line of comment, and an empty one, as run.
      // In rising order: the lines are looked up by halving.
      const blank = [];
      for (let line = start.line + 1; code && line <= end.line + 1; line++) {
        if (!code.has(line)) blank.push(line);
      }
      out.push({
        name, file: rel(file), start: start.line + 1, end: end.line + 1,
        cover_start: body.line + 1, cover_col: body.character, cc: complexity(fn), exported,
        ...(blank.length > 0 && { blank }),
      });
    }

    // The function a class or object-literal member defines, or null.
    function memberFn(member) {
      if (member.kind === K.MethodDeclaration || member.kind === K.GetAccessor || member.kind === K.SetAccessor) return member;
      if ((member.kind === K.PropertyDeclaration || member.kind === K.PropertyAssignment) && isFn(member.initializer)) {
        return member.initializer;
      }
      return null;
    }

    // An expression seen through `satisfies`, `as`, and parentheses.
    const isWrapper = (n) => n.kind === K.SatisfiesExpression || n.kind === K.AsExpression || n.kind === K.ParenthesizedExpression;
    function unwrap(n) {
      while (n && isWrapper(n)) n = n.expression;
      return n;
    }
    const objectOf = (n) => (unwrap(n) && unwrap(n).kind === K.ObjectLiteralExpression ? unwrap(n) : null);
    const classOf = (n) => (unwrap(n) && unwrap(n).kind === K.ClassExpression ? unwrap(n) : null);

    // Whether an expression is what its module exports: `export default …`,
    // `export = …`, or a top-level CommonJS `module.exports = …` or `exports.x = …`.
    function isExportedValue(n) {
      let p = n.parent;
      while (isWrapper(p)) p = p.parent;
      if (p.kind === K.ExportAssignment) return true;
      return p.kind === K.BinaryExpression && p.operatorToken.kind === K.EqualsToken && isExports(p.left) &&
        p.parent.kind === K.ExpressionStatement && p.parent.parent === sf;
    }

    // Members of an exported class or object are exported unless hidden.
    function recordMembers(owner, members, exported) {
      for (const member of members) {
        const open = exported && !hidden(member);
        if (member.kind === K.Constructor) record([...owner, 'constructor'].join('.'), member, open);
        else if (memberFn(member)) record([...owner, nameOf(member)].join('.'), memberFn(member), open);
      }
    }

    // `open` is whether other files can reach the namespaces around a node: a
    // member of an unreachable namespace stays inside it, whatever its own `export`.
    (function visit(node, owner, open) {
      const exported = (n) => open && isExported(n);
      if (node.kind === K.ModuleDeclaration) {
        const at = [...owner, ...(node.name.kind === K.Identifier ? [node.name.text] : [])]; // not `declare module "x"`
        // TypeScript marks B in `namespace A.B {}` exported, so B is as open as A.
        const reachable = exported(node) || (script && node.parent === sf) || aliased.has(at.join('.'));
        if (node.body) visit(node.body, at, reachable);
        return;
      }
      if (node.kind === K.FunctionDeclaration) {
        record([...owner, nameOf(node) || 'default'].join('.'), node, exported(node));
        return; // nested functions belong to their parent
      }
      if (node.kind === K.ClassDeclaration || node.kind === K.ClassExpression) {
        const classExported = node.kind === K.ClassDeclaration ? exported(node) : open && isExportedValue(node);
        recordMembers([...owner, nameOf(node) || 'default'], node.members, classExported);
        return;
      }
      if (node.kind === K.VariableDeclaration && node.name.kind === K.Identifier) {
        if (isFn(node.initializer)) {
          record([...owner, node.name.text].join('.'), node.initializer, exported(node));
          return;
        }
        if (objectOf(node.initializer)) {
          recordMembers([...owner, node.name.text], objectOf(node.initializer).properties, exported(node));
          return;
        }
        if (classOf(node.initializer)) {
          recordMembers([...owner, node.name.text], classOf(node.initializer).members, exported(node));
          return;
        }
      }
      if (node.kind === K.ExportAssignment) {
        if (isFn(node.expression)) {
          record('default', node.expression, true);
          return;
        }
        if (objectOf(node.expression)) {
          recordMembers(['default'], objectOf(node.expression).properties, true);
          return;
        }
      }
      ts.forEachChild(node, (child) => visit(child, owner, open));
    })(sf, [], true);
    return out;
  }

  // What the parser says of a file that is no mistake in code that runs: an
  // octal number or escape, as old scripts have, a number that starts with
  // a zero, an escape that means nothing, and a > or } in the text of JSX,
  // which the tools that build JSX take. It reads all of them as what they
  // are.
  const HARMLESS = new Set([1121, 1487, 1488, 1489, 1381, 1382]);

  // What the parser found wrong with a file, and on which line: the first
  // thing that is a mistake. It makes a tree of any text, so what it read
  // past a mistake is a guess, and a file with one is not read as code.
  function mistake(sf) {
    const found = sf.parseDiagnostics.find((d) => !HARMLESS.has(d.code));
    if (!found) return null;
    return { line: sf.getLineAndCharacterOfPosition(found.start).line + 1, why: ts.flattenDiagnosticMessageText(found.messageText, ' ') };
  }

  // Why a file could not be read at all: it is a generated one that nests
  // deeper than the stack goes, or it could not be opened, which the system
  // says with a path that is not the repo's.
  function lost(err) {
    if (err instanceof RangeError) return { why: 'its code nests too deep to read' };
    if (!err.code) throw err;
    return { why: err.message.replace(/^\w+: /, '').replace(/, \w+ '.*$/s, '') };
  }

  // A file's text and its tree. A file that could not be read at all is
  // taken for an empty one, with why.
  function open(file) {
    try {
      const text = fs.readFileSync(file, 'utf8');
      return { text, sf: ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true) }; // parsed once, read twice
    } catch (err) {
      return { text: '', sf: ts.createSourceFile(file, '', ts.ScriptTarget.Latest, true), unopened: lost(err) };
    }
  }

  // A file's functions, or why they could not be read: the file has a
  // mistake in it, or it nests an expression deeper than the stack goes.
  function read(file, sf) {
    const wrong = mistake(sf);
    if (wrong) return { functions: [], unread: wrong };
    try {
      return { functions: functionsOf(file, sf) };
    } catch (err) {
      return { functions: [], unread: lost(err) };
    }
  }

  const taken = new Set();
  const modules = files.map((file) => {
    const { text, sf, unopened } = open(file);
    let tree = treePath(rel(file));
    if (taken.has(tree)) tree = rel(file).replace(SOURCE, ''); // foo.ts beside foo/index.ts
    taken.add(tree);
    // An unread file is a module all the same, with no functions: what
    // imports it still finds it, and its own imports are read without
    // recursion, unless it could not be read at all.
    const { functions, unread } = unopened ? { functions: [], unread: unopened } : read(file, sf);
    return {
      ns: rel(file), path: tree, name: path.basename(tree) || path.basename(root),
      file: rel(file), imports: importsOf(file, text, sf), functions,
      ...(unread && { unread: [{ file: rel(file), ...unread }] }),
    };
  });

  // A single shared top level (usually "packages" or "apps") adds nothing.
  const tops = new Set(modules.map((m) => m.path.split('/')[0]));
  let prefix = '';
  if (tops.size === 1 && modules.every((m) => m.path.includes('/'))) {
    prefix = [...tops][0];
    for (const m of modules) m.path = m.path.slice(prefix.length + 1);
  }

  // The names other code imports this project's folders by: its own package
  // name and its workspaces', each with its folder.
  const packages = {};
  for (const [name, dir] of workspaces) packages[name] = rel(dir);
  try {
    const own = JSON.parse(fs.readFileSync(path.join(root, 'package.json'), 'utf8')).name;
    if (own) packages[own] = '';
  } catch (_) { /* no manifest at the top, or not a readable one */ }

  process.stdout.write(JSON.stringify({ lang: 'typescript', prefix, modules, packages }));
}

main();
