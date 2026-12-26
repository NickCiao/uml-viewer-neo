---
name: umlv
description: Use when exploring an unfamiliar Go, TypeScript, Python or Rust repo, deciding which code is risky to change before editing it, finding what imports a module, or showing a human how a codebase fits together.
---

# umlv

`umlv` scans a repo and writes two files: `.umlv/index.html`, a diagram for humans, and
`.umlv/data.json`, the same facts for you. Read the JSON with `jq`. Never parse the HTML.

## Run it

```bash
umlv --no-open <repo>             # structure only: seconds
umlv --metrics --no-open <repo>   # also runs the repo's tests with coverage: can take minutes
umlv --mutate --no-open <repo>    # also runs the repo's mutation tool: can take far longer
```

- Always pass `--no-open`; without it a browser opens on the human's screen.
- `--metrics` runs the repo's own test suite. Do it only when running tests is acceptable here.
  A plain run reuses the last coverage report, so grades survive between runs, except for files
  that have changed since those tests ran (`stale` below).
- `--mutate` runs the repo's mutation tool, which must be installed already (Go: gremlins;
  Python: mutmut 3.9 or later; TypeScript and JavaScript: Stryker 7 or later, set up in the repo;
  Rust: cargo-mutants 26 or later), and gives each module a second
  grade: the share of its mutants the tests killed (`mutation`
  below). It runs the tests once for every mutant, so ask before running it. A plain run reuses
  the last mutation report. `--metrics` and `--mutate` can be passed together or apart: each
  refreshes only its own report. mutmut leaves a `mutants/` folder of mutated copies in the repo:
  it is not source, `umlv` skips it, and it should not be committed. If `umlv` says it cannot
  read what mutmut left there, delete `mutants/` and run `--mutate` again. Nor should Stryker's
  `reports/mutation/` be committed, where it writes the report `umlv` takes a copy of, or the
  `.stryker-tmp/` a stopped run leaves. Stryker must be in the repo's `node_modules`: if `umlv`
  says it is not installed, run `npm install` (or `npm init stryker@latest` to set it up).
  cargo-mutants leaves nothing in the repo; it mutates every package of the Cargo workspace, so
  scan the workspace's root. `umlv` makes no run while the repo's `.cargo/mutants.toml` sets
  `examine_re`, which keeps a run to the mutants it names: it says so, and the setting has to
  come out first.
- Stdout is one summary line: how many modules, and how many of each grade. Once a mutation report
  exists it also counts the second grades, after `; mutants:`. When imports break the
  policy's dependency rule, a line on stderr says how many. So does one when files could not be
  read as code (`unread` below), or have changed since the tests or the mutation tool ran.
- It writes only inside `<repo>/.umlv/` and does not git-ignore it. Keep it out of commits. The one
  exception: with `--metrics`, a policy that sets its own `report` path has the coverage report (and
  what else the test tool writes beside it) put there.
- A plain `--metrics` run stopped by Ctrl-C or `kill` exits 130 (it may wait up to ten seconds for
  the tests to end). The coverage report of the tests that were running, or had not begun, is left
  as it was, unless a custom command names neither `{report}` nor `{reportdir}`.
- A repo with several languages is scanned as one: every language with a marker file at the top,
  plus other languages found in sub-folders (Go with a `web/package.json` also scans `web` as
  TypeScript). `--lang` scans just that one from the top. `--metrics` runs each language's tests.
  With several, `tree` follows the real folders (`web/src/app`), with no `src` level dropped.
- Exit 1 means it stopped (read stderr: a missing tool, an unreadable policy); exit 2 means bad flags.
- Never pass `--serve` yourself: it is for a human who keeps the page open, and it does not exit. It
  scans again each time a file changes and rewrites `data.json` with every scan. If the human has
  one running, read `data.json` as usual and skip your own run.

## data.json

| Field | Meaning |
|---|---|
| `modules[].id` | What imports point at: a repo-relative file path (TypeScript, Python, Rust), or a Go import path. Two Go modules in one repo with the same name are told apart by folder: `app` and `app (b)` |
| `modules[].lang` | `go`, `typescript`, `python` or `rust` |
| `modules[].tree` | Array: the module's place in the folder tree, ending with its own name, e.g. `["cart","basket"]` for `src/cart/basket.ts`. Not the file path. The repo's top module, when a folder or another module has its name, ends with another one instead (`["shop (root)"]`, `["index.ts"]`, `["lib.rs"]`, `["__init__.py"]`) while `name` stays as it was; a note says so |
| `modules[].source` | Repo-relative file, or directory for a Go package |
| `modules[].grade` | `green`, `amber`, `red`, or `unlit` (not measured, or a file of it has changed since the tests ran or could not be read as code) |
| `modules[].stats` | `mu`, `sigma`, `max` of the module's function CRAP scores; absent when unlit, or when the module has no functions (then green) |
| `modules[].functions[]` | `name`, `file`, `line`, `exported` (other modules can call it), `cc`, and when measured `coverage` (0 to 1) and `crap`. With a mutation report, also `mutants` when any mutant was judged in the function: `killed`, `survived` (tests ran it and still passed) and `uncovered` (no test runs it). A `name` is the module's only one by that name: two that would share one have where they start added, as in `init (a.go:3)` |
| `modules[].unread[]` | Optional: the module's source files that could not be read as code, usually for a syntax error. `file` (repo-relative), and when the scanner says, `line` (where it stopped) and `why` (what it said). None of such a file's functions is in `functions`. The module is `unlit` with no `stats`, though the functions that were read keep their scores; so are its Go types, and no folder it is in is in `folders` |
| `modules[].uses` | IDs of the modules it imports, and `lib:<name>` for libraries listed in the policy |
| `modules[].kinds` | Optional: for the IDs in `uses` that are more than an import, `"inherits"` (a class or interface here extends one from there) or `"implements"` (in Python: the base's own class statement names `typing.Protocol`, `abc.ABC` or `ABCMeta`; in Go: a type here has every method of an interface declared there, and `"inherits"` is an interface embedding one; in Rust: `impl Trait for Type`, and `"inherits"` is `trait A: B`) |
| `modules[].types[]` | Go only: the types the package declares. `name`, `file`, `line`, `interface` (true or absent), `grade` and `stats` over its methods (the functions named `<name>.<method>`), and `uses`: the project types it names, each `{module, type}` plus `kind` (`"implements"` or `"inherits"`) when it is more than a use. Read from syntax, not type-checked |
| `modules[].funcs` | Go only, beside `types`: `grade`, `stats` and `uses` for the package's functions that are no type's methods |
| `levels`, `modules[].level`, `modules[].breaks` | Only when the policy sets `levels` (the dependency rule): how many levels there are, the module's level counted from the outside in (absent when unranked), and the IDs in `uses` that sit in a level further out, which the rule forbids. The policy names levels by folder as in `tree` (`"internal/lang"`) or by repo path, never by `id` |
| `folders` | Keyed by folder path (`"cart"`, `"internal/lang"`): `grade`, `stats` and `functions`, pooled over every measured function under the folder; absent when nothing under it was measured, or when a file under it is in `stale` or in a module's `unread`. With a mutation report a folder also has `mutation`, pooled over the mutants under it, and is then present whenever it has either: with only mutants it has `grade: "unlit"` and `stats: null`, so check `stats` before reading it |
| `mutation` | Only when a mutation report was read: `at` (when the mutation tool ran), `bands` (each second grade's cut-off, in words), and `stale` and `staleKnown`, which are to the mutation run what the top-level ones are to the tests |
| `modules[].mutation` | Only with a mutation report: the module's second grade. `grade` (`green` from 80% killed, `amber` from 60%, else `red`), and `killed`, `survived`, `uncovered` summed over its functions; the share killed is `killed / (killed + survived + uncovered)`. Absent means not measured: no mutant was judged in its functions, its language has no mutation tool yet, a file of it is in `mutation.stale`, or it has a file in `unread`. A module with no functions is `green` with three zeros. `modules[].types[].mutation`, `modules[].funcs.mutation` and `folders[<path>].mutation` have the same shape |
| `coverageAt` | When the coverage report was written, the oldest when several languages each have one; absent means never measured |
| `stale` | Optional: repo-relative source files that have changed since the tests behind the report ran. Their functions have no `coverage` or `crap`. A module with such a function is `unlit` and has no `stats`, though its other functions keep their scores; so is a Go type with such a method, and a folder with such a function anywhere under it has no `stats` (it is not in `folders` at all, unless it has a `mutation`). A file with functions that is new or renamed since those tests counts as changed. Absent when no file has, and also when `umlv` cannot tell: see `staleKnown` |
| `staleKnown` | `true` when `stale` is every such file, an absent `stale` meaning none: every report read came from a test run of `umlv --metrics`. Only code files are tracked, here and in `mutation.stale`: a changed test file is in neither list and unlights nothing. Absent when a report came from elsewhere (your own test run, CI), or there is none: then files edited after `coverageAt` are scored by the old report and `stale` does not name them |
| `bands` | Each grade's cut-off on μ + σ, in words |
| `proposals[]` | Only when the policy has `[[proposals]]`: other ways to group the folders, which the code does not have. `id` (the name as the page's link carries it, `#p=<id>`), `name`, `trees` (for each module the proposal moves, by `id`, its `tree` there), `omit` (IDs of the modules it leaves out; absent when none) and `folders` (as the top-level `folders`, for the proposal's own tree). A module not in `trees` or `omit` is where `modules[].tree` says |
| `notes` | Optional: what the scan or the policy left out, names in the policy's `omit`, `levels` or `proposals` that matched nothing, proposals left off the page, and the place the repo's top module goes by when it is not its name (also on stderr as `umlv: note:`) |

## Recipes

```bash
D=<repo>/.umlv/data.json
# Modules by risk, worst first
jq -r '.modules[] | select(.stats) | "\(.stats.mu + .stats.sigma | . * 100 | round / 100)\t\(.grade)\t\(.id)"' "$D" | sort -rn
# The ten worst functions anywhere
jq -r '[.modules[] as $m | $m.functions[] | select(.crap) | {crap, cc, coverage, at: "\($m.id) \(.name) \(.file):\(.line)"}]
  | sort_by(-.crap) | .[:10][] | "\(.crap | floor)\tcc \(.cc)\tcov \(.coverage * 100 | floor)%\t\(.at)"' "$D"
# One module's functions, worst first
jq -c --arg id src/db.ts '.modules[] | select(.id == $id) | .functions | sort_by(-(.crap // 0))[] | {name, line, cc, coverage, crap}' "$D"
# What imports a module, and what it imports
jq -r --arg id src/db.ts '.modules[] | select(.uses | index($id)) | .id' "$D"
jq -r --arg id src/db.ts '.modules[] | select(.id == $id) | .uses[]' "$D"
# Who extends or implements something in a module
jq -r --arg id src/shapes.ts '.modules[] | select((.kinds // {})[$id]) | "\(.kinds[$id])\t\(.id)"' "$D"
# Go: the types that implement an interface, as "module.Type"
jq -r --arg m example.com/shop/ports --arg t Repo '.modules[] | .id as $id | (.types // [])[]
  | select(any(.uses[]?; .module == $m and .type == $t and .kind == "implements")) | "\($id).\(.name)"' "$D"
# Never measured, or not graded because a file changed since the tests ran or could not be read
jq -r '.modules[] | select(.grade == "unlit") | .id' "$D"
# Modules by share of mutants killed, weakest tests first (needs a mutation report)
jq -r '.modules[] | select(.mutation) | .mutation as $k | ($k.killed + $k.survived + $k.uncovered) as $n | select($n > 0)
  | "\($k.killed * 100 / $n | floor)%\t\($k.killed)/\($n)\t\($k.grade)\t\(.id)"' "$D" | sort -n
# Functions with mutants the tests ran and did not catch: where a test needs a sharper check
jq -r '.modules[] | .id as $m | .functions[] | select((.mutants.survived // 0) > 0) | "\(.mutants.survived)\t\($m) \(.name) \(.file):\(.line)"' "$D" | sort -rn
# The files that changed since the tests ran, and whether umlv knows them all
jq -r '(.stale // [])[]' "$D"
jq -r '.staleKnown // false' "$D"
# The files that could not be read as code, with the line and what the scanner said
jq -r '.modules[] | (.unread // [])[] | "\(.file):\(.line // "?")\t\(.why // "")"' "$D"
# Imports that break the dependency rule (needs levels in the policy)
jq -r '.modules[] | .id as $from | (.breaks // [])[] | "\($from) -> \(.)"' "$D"
```

## Reading the numbers

- CRAP = CC² × (1 − coverage)³ + CC, where CC counts a function's branches. CRAP close to CC means
  tested but complex: split the function. CRAP far above CC means under-tested: write tests first.
- A module's grade reads μ + σ of its functions' CRAP (cut-offs in `bands`), so one very bad
  function can make a module red. A folder's grade pools all the functions under it, so a red
  module can sit inside a green folder: look at the modules, not just the folders.
- `unlit` means not measured: no coverage report yet, none covers the module's files, one of its
  files is in `stale`, or it has a file in `unread`. It is not a bad grade. Say so when you report.
- Grades are as fresh as `coverageAt`. A file changed since then is in `stale`, and its module and
  the folders it is in are `unlit` until `--metrics` runs again. `umlv` knows what changed only
  for tests it ran itself with `--metrics`, and says so with `staleKnown`. Without `staleKnown`,
  treat the grades of files edited after `coverageAt` as out of date.
- The second grade (`mutation`) asks another question than the first: not "is this code run by
  tests" but "would the tests notice it going wrong". `survived` mutants mean a test runs the
  code and checks too little: strengthen its assertions. `uncovered` mutants mean no test runs
  the code: write one. A function can be 100% covered with a low CRAP and still have every mutant
  survive.
- A module with no `mutation` is not measured, not bad. The whole page has none until someone runs
  `--mutate`; then `mutation.at` says how fresh it is and `mutation.stale` which code files
  changed since. Changed tests are not tracked, so after tests are added or removed the second
  grades are out of date until `--mutate` runs again, with nothing in `data.json` to say so. Which mutants survived, and what each changed, is in the tool's own report:
  `.umlv/raw/go.mutants.json` (gremlins' JSON; `files[].mutations[]` with `status`, `line`,
  `original`, `mutated`), or `.umlv/raw/python.mutants.json` (gathered by `umlv` from mutmut;
  `files[].mutants[]` with `name`, `line` and `exit_code`, where 0 is survived and 33 is no test;
  `mutmut show <name>` prints the change), or `.umlv/raw/typescript.mutants.json` (Stryker's JSON;
  `files["<path>"].mutants[]` with `status`, `mutatorName`, `replacement` and `location`), or
  `.umlv/raw/rust.mutants.json` (cargo-mutants' `outcomes.json`; `outcomes[]` with `summary` and,
  under `scenario.Mutant`, `file`, `span`, `replacement` and, from cargo-mutants 26.1, `name`,
  which says the change in words). For Rust `uncovered` is always 0: cargo-mutants does not tell
  a mutant no test runs from one the tests run and miss, so both are `survived`. In a workspace
  it runs only the tests of the package a mutant is in, so code that is tested from another
  package can be fully covered and have every mutant survive; `test_workspace = true` in the
  repo's `.cargo/mutants.toml` has all the workspace's tests run on every mutant.
- A file that does not parse has none of its functions in the scan. Its module names it under
  `unread`, and the module and the folders it is in are `unlit` until the file is mended: a line
  on stderr says which files, and `line` and `why` say where to look. JavaScript with Flow's type
  syntax counts as not parsing. Rust is checked more loosely (brackets, strings, comments, merge
  marks), so a Rust typo that leaves those in order is not caught.
- A broken file turns its module `unlit`, not `red`, and the exit code stays 0. When you check
  that nothing is red, check that `unread` is empty too.
- `uses` counts type-only imports too. Libraries appear only if listed in `.umlv/policy.toml`.
- Folders and modules listed under `omit` in `.umlv/policy.toml` are absent from `data.json`
  altogether, grades included; stderr says how many were left out.
- Tests, vendored code and build output are not scanned.

## Showing a human

Link to a module's card: `file://<absolute repo path>/.umlv/index.html` followed by the fragment this
prints (percent-encode spaces in the path; a raw `/` in the fragment is fine):

```bash
jq -r --arg id src/cart/basket.ts '.modules[] | select(.id == $id) | .tree
  | "#" + (if length > 1 then "f=" + (.[:-1] | join("/")) + "&" else "" end) + "s=" + join("/")' "$D"
# #f=cart&s=cart/basket
```

`s` names a box and selects it only in the folder view `f` that holds it. So `f` is the module's
parent folders, and `#s=cart/basket` alone selects nothing. `#s=cart` is the card of the folder
`cart/`. Or tell them to run `umlv <repo>`, which opens the page.

## Proposing another grouping

When the human asks what the code would look like grouped another way, add a proposal to
`.umlv/policy.toml`, run `umlv --no-open <repo>` again and link to `#p=<id>`. Add one only when
asked, keep the ones already there, and say what you added. Nothing in the repo moves.

```toml
[[proposals]]
name = "Shop as one component"
omit = ["report"]              # optional: modules left out of this proposal only
[proposals.groups]
shop = ["orders", "menu"]      # a place in the proposal = the folders or modules put there
"shop/pricing" = ["money"]     # a path nests the place
```

Name folders and modules as in `tree` (`"orders/cart"`), never by `id`. Each keeps its own name
under its new place, and what is inside it comes along. `proposals[].id` in `data.json` is the id
to link to; inside a proposal, `f` and `s` use the proposal's own tree. Write `name` and `omit`
above `[proposals.groups]`: every key below that line is a group. stderr says when a name matches
nothing, and when a proposal is left off the page: because two modules would land on one place, or
because a group is at or below the name of the repo's top module while that module stays where it is (give
the group another name, or put the top module in a group).

## Common mistakes

| Mistake | Instead |
|---|---|
| Parsing `index.html` | Read `data.json` |
| Reporting unlit modules as risky | Report them as not measured |
| Running `--metrics` where tests are slow or touch real services | Ask first, or use the last report |
| Running `--mutate` unasked | Ask first: it runs the tests once for every mutant |
| Reading `folders[...].stats` without checking it is there | With a mutation report a folder can have `mutation` and `stats: null` |
| Forgetting `--no-open` | Always pass it |
| Building a link from the file path or `#s=` alone | Use the fragment recipe |
| Editing `.umlv/policy.toml` silently | It belongs to the human; say what you changed |
