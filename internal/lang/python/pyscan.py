"""pyscan prints the scan facts for one Python project as JSON on stdout.

Usage: pyscan.py <project-root> [<subdir-to-scan>]

One module per .py file; a package's __init__.py is the package itself.
Imports are resolved against the project's own modules, so `from a import b`
points at a.b when that is a module and at a otherwise. Standard library only.
"""
import ast
import json
import os
import sys

SKIP_DIRS = {
    ".git", ".hg", ".venv", "venv", "env", ".env", "node_modules", "__pycache__",
    ".tox", ".nox", ".mypy_cache", ".pytest_cache", ".ruff_cache", "build", "dist",
    "site-packages", ".eggs", "tests", "test", "testing", ".uml-viewer", ".metrics",
    # other languages' vendored code and test data, met when a repo mixes languages
    "testdata", "third_party", "vendor", "htmlcov", "_build",
}


def is_test_file(name):
    return (name.startswith("test_") or name.endswith("_test.py")
            or name == "conftest.py")


def mutmut_work(path):
    """Whether path is a folder mutmut keeps its work in: mutated copies of the
    code, which are none of the repo's. Its stats tell it whatever it is called
    (mutmut's mutants_dir setting names it); its results beside the copies tell
    it under mutmut's own name for it, which is all a first run whose tests
    fail leaves. One that is only called mutants is the repo's own. The same
    rule as lang.MutmutWork in Go."""
    if os.path.isfile(os.path.join(path, "mutmut-stats.json")):
        return True
    return os.path.basename(path) == "mutants" and any(
        name.endswith(".py.meta") for _, _, names in os.walk(path) for name in names)


def python_files(scan_dir):
    for dirpath, dirnames, filenames in os.walk(scan_dir):
        dirnames[:] = sorted(d for d in dirnames
                             if d not in SKIP_DIRS and not d.endswith(".egg-info")
                             and not mutmut_work(os.path.join(dirpath, d)))
        for name in sorted(filenames):
            if name.endswith(".py") and not is_test_file(name):
                yield os.path.join(dirpath, name)


def dotted_name(path):
    """Module name: climb while the directory is a package (has __init__.py)."""
    directory, filename = os.path.split(path)
    parts = [] if filename == "__init__.py" else [filename[:-3]]
    while os.path.isfile(os.path.join(directory, "__init__.py")):
        directory, package = os.path.split(directory)
        parts.insert(0, package)
    return ".".join(parts)


def stdlib_names():
    return getattr(sys, "stdlib_module_names", frozenset())


def branches(node):
    """What a node adds to its function's complexity: 1 for each branch,
    loop, handler, and short circuit."""
    if isinstance(node, (ast.If, ast.For, ast.AsyncFor, ast.While,
                         ast.ExceptHandler, ast.IfExp)):
        return 1
    if isinstance(node, ast.BoolOp):
        return len(node.values) - 1
    if isinstance(node, ast.comprehension):
        return 1 + len(node.ifs)
    if node.__class__.__name__ == "match_case":
        wildcard = (node.pattern.__class__.__name__ == "MatchAs"
                    and node.pattern.pattern is None)
        return 0 if wildcard else 1
    return 0


def complexity(fn):
    """1 for the function, plus what each node in it adds. It goes through
    them without recursion: a long sum nests as deep as it has terms."""
    return 1 + sum(branches(node) for node in ast.walk(fn))


def cover_start(fn):
    """First line that runs when the function is called, not when it is defined.

    The `def` line executes at import, so counting it would credit an uncalled
    function with coverage. A leading docstring is not a statement to coverage.
    """
    body = fn.body
    if (len(body) > 1 and isinstance(body[0], ast.Expr)
            and isinstance(getattr(body[0], "value", None), ast.Constant)
            and isinstance(body[0].value.value, str)):
        body = body[1:]
    return body[0].lineno


def is_all(node):
    return isinstance(node, ast.Name) and node.id == "__all__"


def literal_names(node):
    """The strings in a literal list or tuple, or a sum of them; None otherwise."""
    if isinstance(node, (ast.List, ast.Tuple)):
        return {e.value for e in node.elts
                if isinstance(e, ast.Constant) and isinstance(e.value, str)}
    if isinstance(node, ast.BinOp) and isinstance(node.op, ast.Add):
        left, right = literal_names(node.left), literal_names(node.right)
        return None if left is None or right is None else left | right
    return None


def all_names(node):
    """The names one top-level statement adds to __all__, or None."""
    if isinstance(node, ast.Assign) and any(is_all(t) for t in node.targets):
        return literal_names(node.value)
    if isinstance(node, (ast.AnnAssign, ast.AugAssign)) and is_all(node.target):
        return literal_names(node.value)
    call = node.value if isinstance(node, ast.Expr) else None
    if (isinstance(call, ast.Call) and isinstance(call.func, ast.Attribute)
            and is_all(call.func.value) and len(call.args) == 1):
        if call.func.attr == "extend":
            return literal_names(call.args[0])
        if call.func.attr == "append":
            return literal_names(ast.List(elts=call.args))
    return None


def declared_all(tree):
    """The names a module puts in __all__ by assigning, adding, extending or
    appending literals, or None when it has no such list."""
    found = [names for names in map(all_names, tree.body) if names is not None]
    return set().union(*found) if found else None


def is_public(name):
    """Not _private; a __dunder__ method is part of the public protocol."""
    return not name.startswith("_") or (name.startswith("__") and name.endswith("__"))


def exported(path, listed):
    """Whether other modules are meant to call it: every part of its dotted
    name is public and, when the module has __all__, it starts with a listed name."""
    return all(is_public(p) for p in path) and (listed is None or path[0] in listed)


def functions(tree, rel):
    """The functions of a file in the order they are written, each by the
    classes it is in. Those inside another function are part of it. The
    tree is gone through without recursion, as in complexity."""
    out = []
    listed = declared_all(tree)
    todo = [(tree, [])]
    while todo:
        node, owner = todo.pop()
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            out.append({
                "name": ".".join(owner + [node.name]),
                "file": rel,
                "start": node.lineno,
                "end": node.end_lineno,
                "cover_start": cover_start(node),
                "cc": complexity(node),
                "exported": exported(owner + [node.name], listed),
            })
            continue
        if isinstance(node, ast.Lambda):
            continue
        if isinstance(node, ast.ClassDef):
            owner = owner + [node.name]
        todo.extend((child, owner) for child in reversed(list(ast.iter_child_nodes(node))))
    return out


def absolute_base(node, package):
    """The dotted module a `from ... import` names, relative dots resolved."""
    base = node.module or ""
    if node.level:
        parts = package.split(".") if package else []
        parts = parts[:len(parts) - (node.level - 1)]
        base = ".".join(parts + ([base] if base else []))
    return base


def raw_imports(tree, module, is_package):
    """(absolute dotted base, [names]) for every import in the file."""
    package = module if is_package else module.rpartition(".")[0]
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            for alias in node.names:
                yield alias.name, []
        elif isinstance(node, ast.ImportFrom):
            yield absolute_base(node, package), [a.name for a in node.names]


def longest_project_prefix(name, modules):
    parts = name.split(".")
    while parts:
        candidate = ".".join(parts)
        if candidate in modules:
            return candidate
        parts.pop()
    return None


def resolve(base, names, modules):
    """Project modules an import statement reaches."""
    hits = set()
    for n in names:
        full = base + "." + n if base else n
        if full in modules:
            hits.add(full)
    if len(hits) < max(1, len(names)):
        owner = longest_project_prefix(base, modules) if base else None
        if owner:
            hits.add(owner)
    return hits


def dotted(node):
    """The names in `a.b.C`, seen through a subscript like `Base[int]`."""
    if isinstance(node, ast.Subscript):
        node = node.value
    parts = []
    while isinstance(node, ast.Attribute):
        parts.insert(0, node.attr)
        node = node.value
    return [node.id] + parts if isinstance(node, ast.Name) else None


def module_level(body, top=True):
    """(statement, whether it stands directly in the body) in order, with
    those inside ifs, tries, loops, withs and matches, but not those inside
    functions or classes: the statements that bind the names a class
    statement beside them sees. It goes through them without recursion: a
    long chain of elifs nests as deep as it has branches."""
    todo = [(node, top) for node in reversed(body)]
    while todo:
        node, top = todo.pop()
        yield node, top
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            continue
        inner = []
        for field in ("body", "orelse", "finalbody"):
            part = getattr(node, field, None)
            if isinstance(part, list):
                inner += part
        for part in getattr(node, "handlers", []) + getattr(node, "cases", []):
            inner += part.body
        todo.extend((stmt, False) for stmt in reversed(inner))


# The names that make a class an interface, by the module that has them.
INTERFACES = {"typing": ("Protocol",), "typing_extensions": ("Protocol",), "abc": ("ABC", "ABCMeta")}


def bind(node, package, modules, imports, markers):
    """Record what an import statement binds. `imports` maps a name to every
    import that binds it, each (dotted module, None) for a module or
    (dotted module, name) for a name taken from one; a try/except pair of
    imports gives two. `markers` maps a name to the interface marker it
    stands for: "Protocol", "ABC" or "ABCMeta" taken from typing or abc, or
    the name of one of those modules."""
    if isinstance(node, ast.Import):
        for a in node.names:
            top = a.name.split(".")[0]
            imports.setdefault(a.asname or top, []).append((a.name if a.asname else top, None))
            if a.name in INTERFACES:
                markers[a.asname or top] = a.name
        return
    base = absolute_base(node, package)
    for a in node.names:
        full = base + "." + a.name if base else a.name
        imports.setdefault(a.asname or a.name, []).append((full, None) if full in modules else (base, a.name))
        if not node.level and a.name in INTERFACES.get(node.module, ()):
            markers[a.asname or a.name] = a.name


def rebound(node):
    """The names a statement binds some other way than by importing."""
    if isinstance(node, (ast.ClassDef, ast.FunctionDef, ast.AsyncFunctionDef)):
        return [node.name]
    targets = getattr(node, "targets", None) or [getattr(node, "target", None)]
    return [n.id for t in targets if t is not None for n in ast.walk(t)
            if isinstance(n, ast.Name) and isinstance(n.ctx, (ast.Store, ast.Del))]


def marker(node, markers):
    """The interface marker an expression names, "Protocol" say, or None:
    `Protocol` or `P` imported from typing, or `typing.Protocol`."""
    parts = dotted(node)
    if not parts:
        return None
    named = markers.get(parts[0])
    if len(parts) == 1:
        return named  # a module's name, for a module, which is no marker itself
    return parts[1] if len(parts) == 2 and parts[1] in INTERFACES.get(named, ()) else None


def declares_interface(cls, markers):
    """Whether a class statement itself says it is a Protocol or an ABC."""
    return (any(marker(b, markers) in ("Protocol", "ABC") for b in cls.bases)
            or any(k.arg == "metaclass" and marker(k.value, markers) == "ABCMeta" for k in cls.keywords))


def nested(cls, owner=()):
    """(dotted name, class statement) for a class and the classes in it."""
    name = owner + (cls.name,)
    yield ".".join(name), cls
    for node, _ in module_level(cls.body):
        if isinstance(node, ast.ClassDef):
            yield from nested(node, name)


def class_targets(parts, imports, modules):
    """(project module, dotted class name) for each thing the dotted name
    `parts` may stand for, going by the imports of its first part."""
    for path, name in imports.get(parts[0], []) if parts else []:
        if name is not None:
            target = longest_project_prefix(path, modules)
            if target:
                yield target, ".".join([name] + parts[1:])
            continue
        full = path.split(".") + parts[1:]
        if len(parts) == 1:
            continue  # a module by itself is no class
        for i in range(len(full) - 1, 0, -1):  # the longest module, then the class in it
            if ".".join(full[:i]) in modules:
                yield ".".join(full[:i]), ".".join(full[i:])
                break


def module_info(tree, module, is_package, modules):
    """What class_edges needs to know of one module: what its names stand
    for once it has run ("imports"), which of its classes say they are a
    Protocol or an ABC ("interface"), and for each class statement whether
    it says so and what it is built on ("built"), going by the names as they
    stood when the statement ran.

    A name the module binds again at its top level with a class, a def or an
    assignment is its own from there on. One bound again inside an if or a
    try stays what it was imported as too: that is the other way the same
    name is had. A class inside a function is left out: its bases may be the
    function's own names.
    """
    package = module if is_package else module.rpartition(".")[0]
    imports, markers, interface, built = {}, {}, {}, []
    for node, top in module_level(tree.body):
        if isinstance(node, (ast.Import, ast.ImportFrom)):
            bind(node, package, modules, imports, markers)
            continue
        if isinstance(node, ast.ClassDef):
            for name, cls in nested(node):
                interface[name] = declares_interface(cls, markers)
                built.append((interface[name], [t for b in cls.bases
                                                for t in class_targets(dotted(b), imports, modules)]))
        if top:
            for name in rebound(node):
                imports.pop(name, None)
                markers.pop(name, None)
    return {"imports": imports, "interface": interface, "built": built}


def is_interface(module, name, infos, modules, seen):
    """Whether the class `name` of a project module says it is a Protocol or
    an ABC, followed through re-exports to the module that defines it."""
    if (module, name) in seen:
        return False
    seen.add((module, name))
    info = infos[module]
    if name in info["interface"]:
        return info["interface"][name]
    return any(is_interface(m, n, infos, modules, seen)
               for m, n in class_targets(name.split("."), info["imports"], modules))


def class_edges(module, infos, modules):
    """{project module: kind} for the classes here built on a class from
    another project module: "implements" when that class says it is a
    Protocol or an ABC, "inherits" otherwise, and when the class built on it
    says so too, as an interface extends an interface. A module that does
    both to one module inherits."""
    edges = {}
    for own, targets in infos[module]["built"]:
        for target, name in targets:
            if target == module:
                continue
            kind = "inherits"
            if not own and is_interface(target, name, infos, modules, set()):
                kind = "implements"
            if edges.get(target) != "inherits":
                edges[target] = kind
    return edges


def unreadable(err):
    """Why a file could not be read: what the parser says of it, or the
    system, without the path."""
    if isinstance(err, RecursionError):
        return "its code nests too deep to read"
    return getattr(err, "msg", None) or getattr(err, "strerror", None) or str(err)


def read(path, rel):
    """A file's tree and its functions. A file that cannot be opened or
    does not parse, or that nests deeper than Python's parser goes, is
    taken for an empty one, with the line it stopped on and why. It is read
    as bytes, so that Python finds its encoding as it does when it runs the
    file."""
    try:
        with open(path, "rb") as f:
            tree = ast.parse(f.read(), filename=path)
        return tree, functions(tree, rel), None
    except (SyntaxError, ValueError, RecursionError, OSError) as err:
        wrong = {"line": getattr(err, "lineno", None) or 0, "why": unreadable(err)}
        return ast.Module(body=[], type_ignores=[]), [], wrong


def main():
    if len(sys.argv) < 2:
        sys.exit("usage: pyscan.py <project-root> [<subdir>]")
    root = os.path.abspath(sys.argv[1])
    scan_dir = os.path.join(root, sys.argv[2]) if len(sys.argv) > 2 else root

    # A file that does not parse is a module all the same, with nothing in
    # it: what imports it still finds it, and it is noted as unread, with
    # what the parser says is wrong.
    parsed, found, unread = {}, {}, {}
    for path in python_files(scan_dir):
        rel = os.path.relpath(path, root).replace(os.sep, "/")
        tree, found[path], wrong = read(path, rel)
        if wrong:
            unread[path] = wrong
        name = dotted_name(path)
        if name and name not in parsed:
            parsed[name] = (path, tree)

    # Scripts outside every package are entry points, not architecture. A
    # project with no packages at all keeps everything.
    notes = []
    packaged = {name for name, (path, _) in parsed.items()
                if "." in name or os.path.basename(path) == "__init__.py"}
    if packaged and len(packaged) < len(parsed):
        loose = len(parsed) - len(packaged)
        notes.append("Left out %d script%s outside any package."
                     % (loose, "" if loose == 1 else "s"))
        parsed = {name: parsed[name] for name in packaged}

    tops = {name.split(".")[0] for name in parsed}
    prefix = next(iter(tops)) if len(tops) == 1 else ""
    std = stdlib_names()
    infos = {name: module_info(tree, name, os.path.basename(path) == "__init__.py", parsed)
             for name, (path, tree) in parsed.items()}

    modules = []
    for name in sorted(parsed):
        path, tree = parsed[name]
        rel = os.path.relpath(path, root).replace(os.sep, "/")
        is_package = os.path.basename(path) == "__init__.py"
        imports, seen = [], set()
        kinds = class_edges(name, infos, parsed)
        for base, names in raw_imports(tree, name, is_package):
            targets = resolve(base, names, parsed)
            if targets:
                for t in sorted(targets):
                    if t != name and ("p", t) not in seen:
                        seen.add(("p", t))
                        target = os.path.relpath(parsed[t][0], root).replace(os.sep, "/")
                        imports.append({"to": target, "project": True})
                        if t in kinds:
                            imports[-1]["kind"] = kinds[t]
            elif base:
                top = base.split(".")[0]
                if ("f", top) not in seen:
                    seen.add(("f", top))
                    imp = {"to": top, "project": False, "module": top}
                    if top in std:
                        imp["std"] = True
                    imports.append(imp)
        for t in sorted(kinds):  # a class reached with no import of its own module
            if ("p", t) not in seen:
                target = os.path.relpath(parsed[t][0], root).replace(os.sep, "/")
                imports.append({"to": target, "project": True, "kind": kinds[t]})
        tail = name[len(prefix) + 1:] if prefix and name != prefix else (
            "" if name == prefix else name)
        modules.append({
            "ns": rel,
            "path": tail.replace(".", "/"),
            "name": name.split(".")[-1],
            "file": rel,
            "imports": imports,
            "functions": found[path],
        })
        if path in unread:
            modules[-1]["unread"] = [dict(unread[path], file=rel)]

    json.dump({"lang": "python", "prefix": prefix, "modules": modules,
               "notes": notes}, sys.stdout)


if __name__ == "__main__":
    main()
