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


def python_files(scan_dir):
    for dirpath, dirnames, filenames in os.walk(scan_dir):
        dirnames[:] = sorted(d for d in dirnames
                             if d not in SKIP_DIRS and not d.endswith(".egg-info"))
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


class Complexity(ast.NodeVisitor):
    """1 for the function, plus each branch, loop, handler, and short circuit."""

    def __init__(self):
        self.n = 1

    def generic_visit(self, node):
        if isinstance(node, (ast.If, ast.For, ast.AsyncFor, ast.While,
                             ast.ExceptHandler, ast.IfExp)):
            self.n += 1
        elif isinstance(node, ast.BoolOp):
            self.n += len(node.values) - 1
        elif isinstance(node, ast.comprehension):
            self.n += 1 + len(node.ifs)
        elif node.__class__.__name__ == "match_case":
            wildcard = (node.pattern.__class__.__name__ == "MatchAs"
                        and node.pattern.pattern is None)
            if not wildcard:
                self.n += 1
        super().generic_visit(node)


def complexity(fn):
    counter = Complexity()
    for child in ast.iter_child_nodes(fn):
        counter.visit(child)
    return counter.n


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
    out = []
    listed = declared_all(tree)

    def walk(node, owner):
        for child in ast.iter_child_nodes(node):
            if isinstance(child, (ast.FunctionDef, ast.AsyncFunctionDef)):
                out.append({
                    "name": ".".join(owner + [child.name]),
                    "file": rel,
                    "start": child.lineno,
                    "end": child.end_lineno,
                    "cover_start": cover_start(child),
                    "cc": complexity(child),
                    "exported": exported(owner + [child.name], listed),
                })
            elif isinstance(child, ast.ClassDef):
                walk(child, owner + [child.name])
            elif not isinstance(child, (ast.Lambda,)):
                walk(child, owner)

    walk(tree, [])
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


def abstract_classes(tree):
    """A module's top-level classes that are a Protocol or an ABC: a class
    built on one of these implements an interface more than it inherits."""
    out = set()
    for node in tree.body:
        if not isinstance(node, ast.ClassDef):
            continue
        bases = [dotted(b) for b in node.bases]
        metas = [dotted(k.value) for k in node.keywords if k.arg == "metaclass"]
        if (any(b and b[-1] in ("Protocol", "ABC") for b in bases)
                or any(m and m[-1] == "ABCMeta" for m in metas)):
            out.add(node.name)
    return out


def bindings(tree, module, is_package, modules):
    """What each imported name stands for: (dotted module, None) for a
    module, (dotted module, name) for a name imported from one."""
    package = module if is_package else module.rpartition(".")[0]
    out = {}
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            for a in node.names:
                top = a.name.split(".")[0]
                out[a.asname or top] = (a.name if a.asname else top, None)
        elif isinstance(node, ast.ImportFrom):
            base = absolute_base(node, package)
            for a in node.names:
                full = base + "." + a.name if base else a.name
                out[a.asname or a.name] = (full, None) if full in modules else (base, a.name)
    return out


def class_edges(tree, module, is_package, modules, abstract):
    """{project module: kind} for the classes here built on a class from
    another project module: "implements" when that class is a Protocol or an
    ABC, "inherits" otherwise. A module that does both to one module inherits."""
    names = bindings(tree, module, is_package, modules)
    edges = {}
    for node in ast.walk(tree):
        for base in node.bases if isinstance(node, ast.ClassDef) else []:
            parts = dotted(base)
            if not parts or parts[0] not in names:
                continue
            path, cls = names[parts[0]]
            if cls is None and len(parts) == 1:
                continue  # a module by itself is no base class
            if cls is None:  # a module: the rest is more of its path, then the class
                path, cls = ".".join([path] + parts[1:-1]), parts[-1]
            target = longest_project_prefix(path, modules)
            if not target or target == module:
                continue
            kind = "implements" if cls in abstract[target] else "inherits"
            if edges.get(target) != "inherits":
                edges[target] = kind
    return edges


def main():
    if len(sys.argv) < 2:
        sys.exit("usage: pyscan.py <project-root> [<subdir>]")
    root = os.path.abspath(sys.argv[1])
    scan_dir = os.path.join(root, sys.argv[2]) if len(sys.argv) > 2 else root

    parsed = {}
    for path in python_files(scan_dir):
        try:
            with open(path, encoding="utf-8", errors="replace") as f:
                tree = ast.parse(f.read(), filename=path)
        except (SyntaxError, ValueError):
            continue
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
    abstract = {name: abstract_classes(tree) for name, (_, tree) in parsed.items()}

    modules = []
    for name in sorted(parsed):
        path, tree = parsed[name]
        rel = os.path.relpath(path, root).replace(os.sep, "/")
        is_package = os.path.basename(path) == "__init__.py"
        imports, seen = [], set()
        kinds = class_edges(tree, name, is_package, parsed, abstract)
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
        tail = name[len(prefix) + 1:] if prefix and name != prefix else (
            "" if name == prefix else name)
        modules.append({
            "ns": rel,
            "path": tail.replace(".", "/"),
            "name": name.split(".")[-1],
            "file": rel,
            "imports": imports,
            "functions": functions(tree, rel),
        })

    json.dump({"lang": "python", "prefix": prefix, "modules": modules,
               "notes": notes}, sys.stdout)


if __name__ == "__main__":
    main()
