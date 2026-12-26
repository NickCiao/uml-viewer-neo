# uml-viewer-neo: design

`umlv` reads a code repository and writes one HTML page that shows its
structure: which parts exist, which use which, and how risky each one is to
change. You open the page in a browser, double-click into folders, and click
a box to see its functions and their scores.

A few words carry the rest of this doc:

- A **module** is the unit a language imports: a Go package, a TypeScript
  file, a Python file. Modules live in **folders**.
- A **box** is one module or folder at the level you are looking at. Folder
  boxes read `name/ ›` and say how many modules they hold.
- An **arrow** from one box to another means the first imports the second.
- A **lamp** on each box grades how risky its code is to change, from the
  CRAP scores of the functions in it (see [Metrics](#metrics)). An unlit lamp means "not measured".
- A **card** is the side panel that opens when you click a box: its
  functions, their scores, and what it uses and is used by.

`umlv` replaces the uml-viewer-polyglot fork (`~/Documents/Repos/uml-viewer-polyglot`)
of unclebob's [uml-viewer](https://github.com/unclebob/uml-viewer). The ideas
come from there: folders as nested components, risk scores painted on the
diagram. The machinery changes: the fork needs Java and draws into a desktop
window with Quil, a Clojure graphics library, and its picture is hard to
read.

## Goals

Version 1 is done when it replaces the fork for everyday reading of Go,
TypeScript and Python repos (Rust came after):

- One Go binary. Nothing else to install beyond the scanned repo's own
  toolchain (`go`, `node`, `python3` or `cargo`) and, for `--metrics`, its
  own test tools.
- One self-contained HTML file per scan that works offline and can be sent
  to someone.
- Drill-down by folder, one arrow per pair of boxes, and a card for every
  box.
- `--metrics` runs the repo's tests with coverage and lights the lamps.
- `--mutate` runs the repo's mutation tool and lights a second lamp on
  every box: how much of what the tests run they would notice going wrong.
  It came after version 1, for Go first (see [Mutants](#mutants)).
- Selecting a box fades every other arrow, arrows can be switched off, and
  hovering one names its two ends, because arrow spaghetti was the fork's
  worst readability problem.
- A legend on the page itself, because the page will reach people who have
  never read this doc.
- A calm 1970s mission-control look (see [Look](#look)).
- `umlv` holds itself to its own numbers: run on this repo, every module is
  green, the page's own JavaScript included.
- Other agents can use it well: the page data is also written as plain
  JSON, and a skill teaches agents to run `umlv` and query that file.

Still to come: mutation testing for the other languages. See
[Later](#later).

## Command line

```
umlv [--metrics] [--mutate] [--serve [--port n]] [--lang go|typescript|python|rust] [--no-open] [repo]
```

`repo` defaults to the current directory. `--metrics` runs the repo's tests
with coverage first. `--mutate` runs the repo's mutation tool first, which
can take a long while: it runs the tests again for every change it tries.
The two can be given together, and the tests then run first. `--lang` scans that one language from the top of the
repo, whatever else is there. `--no-open` writes the
page without opening a browser, for scripts and agents. Every run ends with
one summary line: how many modules, how many of each grade, and where the
page is. Once a mutation report has been read it counts the second lamps
too: `umlv: 16 modules: 0 red, 1 amber, 15 green, 0 unlit; mutants: 2 red,
3 amber, 10 green, 1 unlit → …`.

`--serve` does not end: it serves the page on this machine and scans again
whenever a file changes, and the open page draws each scan by itself (see
[Live](#live)). `--port` names its port, 8658 unless you say otherwise;
`--port 0` takes any free one.

## Two halves

```mermaid
flowchart LR
  repo[(Repo)] --> scan[Scan]
  repo --> tests["Run tests (--metrics)"]
  repo --> mutate["Run the mutation tool (--mutate)"]
  subgraph cli[umlv, in Go: gathers facts]
    scan --> data[Page data]
    tests --> data
    mutate --> data
  end
  data -->|embedded in index.html| views
  subgraph browser[Browser: builds views]
    views[Fold, lay out, draw]
  end
```

The Go side **gathers facts**: the modules, their functions, what they
import, and every score, including each module's grade. The page **builds
views**: for the folder you are looking at, it folds deeper modules into
their folders, merges arrows, lays the boxes out and draws them.

Folding happens in the page because drill-down is interactive: the page
needs the whole tree to open any folder without asking anything else.
Grading happens in Go, folders included, because the thresholds must live in
one language and the self-check runs there.

The page needs no server. A page opened from disk cannot read other files,
so the facts are embedded in the page itself; you re-run `umlv` and refresh,
and the page keeps your place. `umlv --serve` is the one thing a server
adds: the same page, kept up to date while you work (see [Live](#live)).

## The page

The page shows one folder level at a time, laid out top-down: a box sits
above the boxes it imports, so arrows point down, drawn as right-angled
lines rather than curves.

The **header** holds the breadcrumb and a legend that doubles as a status
board: the four lamp states with their counts at this level ("● 3 high · ●
5 medium · ● 12 low · ○ 2 not measured") and "→ imports". The page is meant
to be sent to people who have never read this doc, so every mark it uses is
explained there. Until coverage has run, the legend says "○ not measured:
run `umlv --metrics`". The header also says, under small uppercase labels,
when the repo was scanned and when coverage last ran, and beside that how
many files on the page have changed since ("2 files changed since"), when
any has. On a page that has read a mutation report the legend counts both
kinds of lamp, each under a label: "CRAP ● 3 high · …" and then "MUTANTS ■
1 high · ■ 2 medium · ■ 12 low · □ 5 not measured". High, medium and low
are the risk a lamp shows, whichever it is read from. The header then also
says when the mutation tool ran, and how many files have changed since
that.

Each **box** shows its lamp and its name. On a page with a mutation report
a second lamp follows the first: a square, where the first is round, so the
two are told apart by shape as well as by place (see [Mutants](#mutants)).
Hovering a lamp says what it is read from. Long names are shortened in the
middle and shown in full on hover and in the card. A folder box reads
`name/ ›`, with a dim second line such as "9 modules · 6 measured", which
adds "· 1 red" when a red module sits inside a folder whose lamp is not red. A folder
that is also a module (a Go package with sub-packages, a TypeScript
`index.ts`) is one box with both. Two **badges** count a box's partners: "used
by" on its top edge and "uses" on its bottom edge, written `3+2` for three
partners on screen and two outside this folder. Zeros are hidden; hovering a
badge lists the boxes behind it. **Libraries** named in the policy are ovals
with a dashed border and no lamp or badges, so they don't compete with the
repo's own boxes.

Boxes do not list their functions; the card does. That keeps every box
small, so the layout stays compact and does not move when arrows are hidden.

| Action | Result |
|---|---|
| Click a box | Select it: its arrows brighten, other arrows fade, unrelated boxes dim; its card opens |
| Click empty space | Deselect |
| Double-click a folder, Enter, or Open on its card | Open the folder |
| The same on a module whose box reads `name ›` | Open its types |
| Esc | Close the card; press again to go up a level |
| Click the breadcrumb | Go to that level |
| Hover an arrow | Name the box it comes from and the box it points to; an arrow to or from a folder also lists the module imports it stands for, up to ten: those that break the dependency rule first, marked ✗, then those that inherit or implement |
| Arrows switch | Hide every arrow except the selected box's, so a crowded folder becomes a focus mode |
| Click a name after "grouped" | Open that diagram at its top level: the code as built, or a proposal |
| Tab | Move through the breadcrumb, the arrows switch and the names after "grouped", then the card's links and buttons. The one the keyboard is on is outlined in cream, and the keyboard stays on it when the page is drawn again, so Tab goes on from there. When the new page has no such link, as after going up from the last folder of the breadcrumb, Tab starts again from the top. A link or button the mouse was pressed on is not kept this way |
| Enter on a link or a button | Follow it or press it. The selected box is not opened as well |
| Ctrl, ⌘ or Shift with a click on the breadcrumb or a name after "grouped" | The browser opens that view in a new tab or window |
| Wheel, drag | Pan |
| ⌘ or Ctrl with the wheel, pinch | Zoom |
| `0` | Fit to view, as on load and after every drill-down; a big diagram shrinks to the window, a small one stays at 1:1 so text keeps its size |

An import can be more than an import. When a class or interface in one
module extends one from another, the arrow between them ends in UML's hollow
triangle instead of the small filled head, and its tooltip and the cards at
both ends say "inherits"; when it implements an interface from there, they
say "implements". Both draw the same, as they do upstream: a reader needs to
see where the is-a relations run before telling the two apart. A merged
arrow has the hollow head when any import under it has a kind, and its list
gives each import's own. A card sets a partner's kind apart from a broken
rule with a dot: they are two facts about one import. The legend explains the triangle only on a page
that has one.

A module that declares **types** (a Go package, so far) opens one level
further, into a view of its own. Its box reads `name ›`; a module that is
also a folder opens into the folder as before, and its own box in there
opens the types. The view has a box for each type the package declares, an
interface saying `«interface»`, and one box called `(functions)` for the
functions that are no type's methods. An arrow runs from a box to each type
of the package it names, and ends in the hollow triangle where a type
implements an interface or an interface embeds one. A type's lamp is graded
on its methods, as a module's is on its functions, and its card lists them;
a type with no methods is green with "no functions to score". Its second
lamp is read from its methods' mutants in the same way. Types of
other packages are partners outside the view: the badges count them and the
cards name them, `orders.Repo` for a type and `orders (functions)` for a
package's functions. The breadcrumb ends in `name types`, the legend says
"→ uses", and the dependency rule is not drawn here: it is a rule about
modules. Types are parts of a package, not modules: they add nothing to the
module counts, the folder grades or the summary.

When the policy sets `levels`, the **dependency rule** is checked: an import
may point to a level further in or stay in its own, and one that points back
out breaks the rule. Its arrow is drawn red and dashed, so it reads without
colour, and a merged arrow is red when any import under it breaks the rule.
A break is never left without a sign. The legend counts the breaking imports
in the whole repo, the same number at every level. A folder box whose two
ends of a break both lie inside it, where no arrow shows, says "✗ 1 rule
break inside". A badge turns red and gains a ✗ when a partner on its side is
part of a break, which is the only sign while that partner is outside the
folder or the arrows are off. The card marks the partner at both ends, and a
module's card says which level it is in. A module the levels do not name is
not judged; a note says how many there are.

A module's **card** starts with its path, as a link that opens it in your
editor, and the number its lamp is judged on, spelled out: "Grade: amber (μ
+ σ = 9.4; amber is 8 to 12)". Below that come its CRAP mean, spread and
worst, and a table of its functions with CRAP, CC and coverage, sorted worst
first with the worst row marked. Each function is marked, as in UML, `+` when
other modules can call it and `−` when they cannot, and a line under the table
says so. With a mutation report the card spells out the second lamp after
the first, "Mutants: amber (7 of 9 mutants killed, 77%; amber is 60% or
more, under 80%)", then how many survived and how many no test ran, and the
table has a column `killed`, such as `5/6`: the function's mutants that
were killed, of those judged. A folder's card shows its grade spelled out
the same way, its worst module, how many of its modules were measured, its
children, and an Open link; a box that is both labels its module's grade
"This module" to keep the two apart. A folder's mutants are spelled out the
same way, pooled over all the functions inside, or "over the functions of 5
of 6 modules inside" when a module there has no second lamp of its own, as
one of a source with no mutation report; on a page with second lamps the
count of measured modules reads "5 of 6 modules have a grade", to say which
lamp it is of. Both list what the box uses and what
uses it. The card opens over the right of the stage,
so selecting a box never re-lays-out the diagram; while it is open, the
fitted view is centred in the width the card leaves, so the box's partners
are not hidden behind it. A zoomed or panned view is left where it is.

A **proposal** is another way to group the folders, to look at before any
code is moved: "what if `orders` and `menu` were one component?" The policy
names each one and says which folders or modules go where. A page that has
proposals lists its diagrams in the header after the label "grouped": "as
built" first, then each proposal by name. A proposal is drawn by the same
code as the page as built, from the same modules in other folders, so
everything above holds inside it: arrows are merged again for its boxes,
badges count again, and a folder's lamp pools the functions that are under
it there. What is true of a module does not change: its own lamp, its
card, its types, its level in the dependency rule and the imports that
break it. Only what was said of its imports that reach a module the
proposal leaves out goes with that module: the break, and that it inherits
or implements. A break between two modules that a proposal puts in one
folder is counted on that folder's box, as anywhere. While a proposal is
open the header says so in a dashed frame, "Proposal … the code is not
grouped this way", with the number of modules the proposal leaves out, so
that nobody takes its folders for the code's. A proposal that moves
nothing, as when no name in its groups matches, says that instead. Esc goes
up a level but does not leave the proposal; "as built" does.

The proposal that is open (`p=`, by its name in lower case with hyphens),
the current folder, whether it is a module's types that are open
(`v=types`), the selected box and the arrows switch live in the URL
fragment, so refreshing after a re-scan keeps your place, and a sent page
can point straight at a card. If that folder no longer exists, or that
module no longer has types, the page opens at the top with a one-line
notice; if the proposal is gone, it opens the code as built.

## Metrics

**CRAP** (Change Risk Anti-Patterns) measures how risky a function is to
change: `CC² × (1 − coverage)³ + CC`, where **CC** (cyclomatic complexity)
is 1 plus one for every branch point: `if`, conditional expression, loop,
`case`, `catch` or `except`, `&&`, `||`, `??`. In Rust that is each `if`,
`while`, `for` and `loop`, each arm of a `match` after the first, the `else`
of a `let ... else`, `&&`, `||`, and each `?`, which is the early return
that Go writes as `if err != nil`. A fully tested function
scores its CC; an untested complex one scores far higher.

**Coverage** counts only what runs inside a function's body. A `def` line,
or the `const f =` of a one-line arrow function, runs when the file is
imported and would credit a function nobody called; this is why the
scanners report where each body starts, down to the column. Four edge
cases the fork got wrong:

| Case | Treated as |
|---|---|
| The module's file is absent from the coverage report | Not measured, not 100% covered |
| The file has changed since the tests that wrote the report ran | Not measured, and nothing that has one of its functions is graded: see below |
| The function has no statements to cover | Covered |
| The module has no functions (only types or constants) | Green once coverage has run, with "no functions to score", so it never reads as a gap in the tests |

A module's functions are summarised by mean (μ), spread (σ, the standard
deviation) and worst (max). Its grade reads μ + σ, so one very bad function
darkens a module whose average looks fine.

| Lamp | μ + σ of the CRAP of the module's functions, or the folder's |
|---|---|
| Green: low risk | 8 or less |
| Amber: medium risk | over 8, up to 12 |
| Red: high risk | over 12 |
| Unlit: not measured | none of its functions measured, or one of them is in a file that has changed since the tests ran, or one of its files could not be read as code |

The cut-offs come from the fork, which took them from unclebob's tool; we
revisit them once `umlv` has numbers of its own.

A folder's lamp pools every **measured** function under it, its own
module's included, and reads μ + σ of that pool against the same cut-offs.
Taking the worst module instead, as the fork first did, turns nearly every
top-level folder red in a big repo, so the top level says nothing. Pooling
dilutes a small hotspot, so the box's second line counts red modules inside
a folder that is not red, and the card names the worst module.

Unmeasured functions stay out of the pool, unlike upstream, which counts
them as red: an unmeasured module never passes for a bad one. A folder is
unlit when nothing under it was measured, or when a file under it has
changed since the tests ran or could not be read as code (see below). Its card says how many of its
modules were measured ("6 of 9 measured"), so an unmeasured module cannot
hide either.

`--metrics` runs the repo's own test tools (see [Languages](#languages)).
Without it, `umlv` reuses the coverage report from the last run if there is
one, and the header shows when that report was written.

**A report older than the code.** A report tells lines by number. Add ten
lines at the top of a file and every function below them would be scored by
lines that belong to something else: a lamp could turn red or green for no
reason. So a file that has changed since the tests ran is not scored by
their report:

- **What "changed" is.** When `umlv` is to run the tests, it takes a hash
  of every source file that has functions as it scans, before any test
  runs, and when the tests have written their report it keeps the hashes
  beside it, in `.umlv/raw/<language>.tested.json` (under the source's
  folder there for a source in a sub-folder). A file whose hash is another
  when the report is read has changed. So has one that was saved while the
  tests ran, those of another language included: nobody can tell which of
  the two the tests ran. So has a file with functions that was not there
  when the tests began, as a new file is, or a renamed one. A file that was
  only touched, or that a change of branch and back wrote anew, has not.
- **What it does.** The file's functions are left unmeasured, as if the
  report had never named the file. A module with such a function has no
  grade, and nor has a type with such a method, or a folder with such a
  function anywhere under it: the functions left would pass for all of
  them, and a red lamp could turn green for a file being saved. Their
  other functions keep their scores, and what has no function in such a
  file is graded as it was: a type whose methods are all in other files, a
  folder beside. (When every file of a package has changed, the package is
  not measured at all, and a type of it with no methods is unlit with it.)
- **Where it shows.** The terminal names the files, up to three. The header
  counts them beside the coverage time. A card with such a function says
  how many it has ("2 of 5 functions are in files changed since the tests
  last ran, so there is no grade"); a module's or a type's lists them all,
  with "changed" where the coverage of each would be. `data.json` lists the
  files under `stale`, and says with `staleKnown` that they are all of
  them.
- **What mends it.** Running the tests again with `umlv --metrics`, or
  putting the file back as it was.
- **A report `umlv` did not see written** is taken as it is: one from a
  test run of your own, or one fetched from CI into a fresh checkout.
  `umlv` knows what the files held only for its own run, and the hashes it
  kept are of the report that run wrote, told by a hash of the report
  itself: a copy of the folder, or a report that was only touched, is still
  that run's. The times of files say too little to go by instead: a
  checkout dates every file to the moment it was made, and a file can be
  touched without a change. So with such a report an edited file is still
  scored by the old lines, and `data.json` has no `staleKnown`. Let
  `umlv --metrics` run the tests, with your own command under `[coverage]`
  if need be, and it keeps track.
- **While the tests run** the report before them stays where it is read.
  Tests can take minutes and write their report in steps, and a served
  page reads the report whenever it changes: half a report would score
  the code wrongly, and as a report `umlv` knows nothing of yet. So each
  test run is told to write in a folder of its own, which `umlv` makes
  for it in `.umlv/running/`: no other run shares it, so two runs at once
  do not cross, and a command that clears the report's folder before it
  builds does not clear this one. When the tests end `umlv` first keeps
  what the files held, then moves the report into place, and after it
  whatever else the tool wrote beside it; a file among those that cannot
  be moved is said, and does not keep the report back. What `umlv` keeps
  holds the same for the report that was in place, so whoever reads in
  the moment between the two still finds the old report known. A command
  that is told where to write and writes to the report's place all the
  same has its report left there, when it writes it anew at every run.
  Tests that run to their end and write no report leave none: the one
  before them is removed, and the terminal says so.
- **A run that is stopped** leaves the report before it as it was: of the
  tests that were running, and of those that had not begun. (Tests of
  another source that had ended by then have their report in place.)
  Stopped means `umlv` is: by Ctrl-C, or by the signal a plain `kill`
  sends. The tests are not killed for it. A Ctrl-C typed at the terminal
  `umlv` runs at the front of reaches them as it reaches `umlv`. Any
  other signal is taken to have come to `umlv` alone, and is passed on to
  the command `umlv` started, which is to tell what it started in turn.
  `umlv` cannot see who sent a signal, so it is wrong twice: a script
  that signals a whole group of programs, `umlv` among them, tells the
  tests twice; and the signal of a Ctrl-C sent to a `umlv` alone that
  runs at the front of a terminal is taken for one typed there, and not
  passed on. The tests then have ten seconds to end, clearing up after
  themselves as they would with no `umlv` there, and are killed only
  when that is up. `umlv` waits for them, clears their folder away, and
  ends with exit code 130 (a served page's `umlv` ends as it always
  does). Told a second time, `umlv` ends at once, with nothing cleared.
  However the tests took the stop, what they wrote is dropped. Tests
  that are killed by themselves, with `umlv` left running, are tests
  that failed: `umlv` uses whatever report they wrote, as it does for
  any failing run. An `umlv` that is killed outright clears nothing; a
  later run with `--metrics` clears away the folders of runs a day old.
- **What the tests say** goes straight to where `umlv`'s own words go, not
  by way of `umlv`: a terminal is one to them too, and `umlv` does not
  wait for what they leave running once they have ended.
- **What it cannot tell.** Three things are left:
  - Two runs of the tests that end in the same instant can leave the
    report of one in place with what `umlv` keeps of the other. The
    report is then one `umlv` knows nothing of, and is taken as it is
    until the tests next run.
  - A coverage command of your own that is not told where to write, having
    neither `{report}` nor `{reportdir}` in it, writes straight to the
    report's place. While it runs under `umlv --metrics`, a page served
    from another terminal reads what is there: nothing at first, then a
    report that may be half written, and that `umlv` knows nothing of
    until the run ends. A file saved meanwhile is then scored by the old
    lines. When the run ends the page is right. Stopped half way, such a
    run leaves there whatever it had written by then, and not the report
    before it.
  - A coverage command that itself writes into a source file on every run
    leaves that file changed "while the tests ran" each time.

**A file that cannot be read as code** leaves a hole of the same kind. A
file saved half typed, or left with the marks of a merge in it, has a
mistake no parser reads past with any certainty: the functions after it may
be lost, or all of them. If the rest of its module were graded, saving a
file with a mistake in it could turn a red lamp green. So:

- **What "cannot be read" is.** Each scanner says it of its own files.
  - *Go* asks its parser, and a file with a syntax error is one. So is a
    file `go list` will not take into its package, which it then builds
    without: one whose `//go:build` line it cannot read, say.
  - *Python* asks its own parser, and reads the file as Python does when
    it runs it: by the encoding the file names, past a byte order mark.
  - *TypeScript's* parser makes a tree of any text, so a file is one when
    the parser reports a mistake in it. What it reports of code that runs
    is none: an octal number or escape, a number that starts with a zero,
    a `>` or `}` in the text of JSX.
  - *Rust* has no parser here to ask, and its scanner goes by what no Rust
    that compiles has: a bracket with no other half, a string or comment
    that never ends, or a line that starts with the marks of a merge. A
    mistake that leaves all of those in order it does not see (a keyword
    misspelt, an angle bracket too many), and what it loses there is lost
    without a word.
  - In any of them, a file that cannot be opened is one, and so is a
    generated file that nests deeper than its parser goes.
- **What it does.** None of the file's functions is on the page, not even
  the ones before the mistake. Its module has no grade, nor have the
  module's types, nor has any folder the module is in. The module's other
  functions, in files that were read, keep their scores. Where a file is a
  module (TypeScript, Python, Rust) the module stays on the page with no
  functions, so that what imports it still points at it. A Rust file still
  says which other files its crate has: where the mistake kept a `mod`
  line from being read as code, the line is taken as it stands.
- **Where it shows.** The terminal names the files, up to three, each with
  the line its scanner stopped on and what it said. The header counts them
  beside the time of the scan. The card of the module, of each of its
  types and of each folder it is in names them, each a link to that line.
  `data.json` lists them under the module's `unread`. What a scanner said
  is kept to one plain line, for a parser quotes the code it stopped at.
- **What mends it.** Mending the file. It is then a file that has changed
  since the tests ran, where `umlv` knows what they ran.
- **What it gets wrong.** Code the scanner's parser does not know is a
  mistake to it, though it runs: JavaScript with Flow's type syntax or an
  old script's `<!--` comments, Go newer than the Go `umlv` was built
  with, Python newer than the `python3` that scans it. A Rust `mod` line
  that a mistake kept from being read is looked for beside the file's
  other modules, so one declared inside a module written out in that file
  is not found, and goes from the page until the file is mended.
- **What it does not do.** A lamp that goes out is not a red one, and the
  summary line counts it as unlit. A check that fails a build on red
  lamps passes while a file cannot be read, unless it looks at `unread`
  as well.

### Mutants

Coverage says which code the tests run. It does not say whether they would
notice that code going wrong: a test that calls a function and checks
nothing covers every line of it. A mutation tool finds out. It makes one
small change to the code, a **mutant** (`<` for `<=`, `+` for `-`), runs the
tests that reach it, and sees whether one of them fails. A mutant some test
fails on was **killed**. One that every test still passes on **survived**.
One in code that no test runs was never tried: nothing could have killed
it.

`umlv --mutate` runs the repo's mutation tool (see [Languages](#languages))
and gives every box a **second lamp**, read from the share of its mutants
that were killed:

| Second lamp | Mutants killed, of those judged in the module's functions, or in the folder's |
|---|---|
| Green: low risk | 80% or more |
| Amber: medium risk | 60% or more, under 80% |
| Red: high risk | under 60% |
| Unlit: not measured | no mutant was judged in its functions, or its source has no mutation report, or one of its functions is in a file that has changed since the mutation tool ran, or one of its files could not be read as code |

- **What is counted.** Killed, over killed and survived and not run by any
  test. A mutant no test runs counts as not killed: the tests would not
  notice it. Stryker's own score counts it so too. Upstream, and
  gremlins' own "test efficacy", leave those mutants out, and a module
  with one well-tested function and nine that no test runs would then read
  green on the tool's word. The cut-offs are Stryker's own (80 and 60);
  upstream's are 90 and 80, of its narrower count. Both are a first
  choice, to revisit once `umlv` has numbers of its own. The share shown
  on the page is rounded down, so that it never reads as the grade above.
- **What is not.** A mutant the tool tried and could not judge counts
  neither way: its tests timed out, could not be run, or did not fail the
  same way twice. Nor does one the tool made and left untried, in a file
  its own settings leave out, or because it was stopped. After a run with
  `--mutate` the terminal says how many there were of each. A mutant that
  does not compile is no mutant at all, nor is one a type checker turns
  down before any test runs. Nor is one outside every function,
  such as a changed constant: it belongs to no function's row, as code
  outside a function is in no CRAP score.
- **A run of only some of the mutants is refused.** A tool can be told to
  try only the mutants in the lines changed since a commit, or only those
  named (gremlins' `diff` and `mutant`), or only those in some lines of a
  file (a line range in Stryker's `mutate`). A lamp read from those few
  would speak for a whole function, or a whole module, on the word of one
  changed line, and the report would stand where the one of all the
  mutants did. gremlins and Stryker write the settings of a run into its
  report, so `umlv` can tell, and reads no such report: it says which
  setting, and that source has no second lamps. cargo-mutants writes no
  settings into its outcomes. Its command line, where most of them are
  given, is `umlv`'s to write and keeps a run to no part; the one setting
  of the repo's own that keeps a run to the mutants it names is read
  before the run, and no run is made while it is set (see
  [Languages](#languages)). Its outcomes do say whether the run reached
  its end, and those of one that did not are refused.
- **Where a mutant belongs.** A report tells a mutant by its file and
  line, and it belongs to the innermost function written on that line. A
  module's second lamp reads the mutants of all its functions together, a
  type's those of its methods, and `(functions)` the rest. A folder's
  pools the mutants of every function under it, its own module's
  included, and reads the same cut-offs: pooled, not the worst inside, for
  the reason the first lamp is. A module with no functions is green, with
  "no functions to mutate". A module with functions and no mutant judged
  in any is unlit: the report does not say whether the tool found nothing
  to change there or never looked.
- **Two lamps, two reports.** Each lamp is read from its own report, of
  its own run. `--metrics` and `--mutate` are asked for apart, and either
  report can be older than the other. A page is given second lamps only
  when a mutation report was read, so a repo that never runs a mutation
  tool has the page it always had, with no lamp left dark for good. On a
  page with several sources, the modules of one that has no mutation
  report have their second lamps unlit.
- **A report older than the code** is treated as a coverage report is
  ([above](#metrics)), for it tells its mutants by line too. When `umlv`
  runs the mutation tool it keeps what each file held, beside the report:
  the report in `.umlv/raw/<language>.mutants.json`, what it keeps in
  `.umlv/raw/<language>.mutated.json` (both under the source's folder
  there for a source in a sub-folder). The mutants of a file that has
  changed since are dropped, and nothing that has a function in such a
  file has a second lamp: not its module, a type with such a method, or a
  folder above. The terminal names the files; the header counts them
  beside the time the mutation tool ran; a card says how many of its
  functions are in them, with "changed" where each function's mutants
  would be; `data.json` lists them under `mutation.stale`, and says with
  `mutation.staleKnown` that they are all of them. Running
  `umlv --mutate` again mends it. Each kind of run mends only its own
  report: tests run again by `--metrics` say nothing new of the mutants.
  A report `umlv` did not see written, such as one from CI, is taken as
  it is.
- **What is not told: a change to the tests.** The files `umlv` keeps
  track of are those with functions on the page. A test that is added,
  weakened or removed changes what a mutation run would find, and no
  file on the page: the second lamps stay as the last run left them, and
  the time in the header is what says how old that is. The same holds for
  the first lamp, and for a file whose own code is as it was while a
  function it calls changed in another. Run `umlv --mutate` after
  changing tests. (Later: [the tests as part of what a run saw](#later).)
- **While it runs,** the tool writes in a folder of the run's own in
  `.umlv/running/`, as the tests do, and the report is moved into place
  when the run ends. A run that is stopped leaves the report before it. A
  tool that ends badly having written its report, as gremlins does when
  the repo's own settings set a threshold the run is under, has the
  report read all the same. A tool that says what it found by how it
  ends has not ended badly: cargo-mutants ends with 2 when a mutant was
  missed and with 3 when one timed out, and nothing is said of either
  when its report is there. A tool that runs to its end and writes none,
  as gremlins does when the repo's tests fail before any mutant is tried,
  leaves none, as tests do: the report before it is removed, and the
  terminal says so. The tool has just found the repo in a state it cannot
  measure, and the report before it is of another.
  (A tool that could not be started at all, such as one that is not
  installed, leaves the report before it: nothing was found out. So does
  one its language can tell is not to be run as things are, which is
  asked before every run: one too old for its report to be read, or under
  settings that would keep the run to a part.)
- **A tool that does not write its report where it is told** has it
  gathered: when the tool has run to its end, `umlv` makes the report of
  what the tool left, in the run's own folder, and places it as any
  other. It takes only what is of this run. mutmut keeps what it found in
  files of its own, one for each code file, from one run to the next.
  When it has ended well, `umlv` makes the report of what is there of
  this run; what mutmut still keeps of a file it no longer mutates is of
  an earlier run, and is left out. When it ended badly, all that it keeps
  is of an earlier run, and nothing is gathered. Stryker writes its
  report at a path of its own, and `umlv` takes it when it was written
  since the run began, however the run ended; the one that was there
  before is of an earlier run. cargo-mutants writes a folder of results
  where it is told, and is told the run's own folder: the report is the
  one file there that says how each mutant ended, and the rest goes with
  the run's folder. A tool that was stopped has nothing
  gathered. What cannot be gathered is said, with what to do about it,
  and the run then counts as one that wrote no report.
- **It takes long.** A mutation tool runs tests once for every mutant, so
  minutes for a small repo and far longer for a big one. That is why it
  has a flag of its own, and why a served page runs it on the first scan
  only (see [Live](#live)). What to mutate, how long to wait for a test
  and how many to run at once are the tool's settings, which it reads
  from the repo's own file for them (`.gremlins.yaml`); the policy has no
  keys for mutation. (mutmut's are in `pyproject.toml` or `setup.cfg`,
  Stryker's in `stryker.config.json` or one of its other names,
  cargo-mutants' in `.cargo/mutants.toml`.)
- **What it does not do yet.** The card counts a function's surviving
  mutants and does not list them: the tool's own report does, in
  `.umlv/raw/`. A language `umlv` comes to read before its mutation tool
  is known has no second lamps, and with `--mutate`, `umlv` says so.

## Live

`umlv --serve` scans once, as any run does, then stays: it serves the page
at `http://127.0.0.1:8658/`, watches the repo, scans again when a file
changes, and tells the open copies of the page, which draw the new scan in
place. You keep the folder, the proposal, the selected box and its card, and
the zoom and pan, when the new scan still has them. When it no longer has
the folder or the proposal, the page goes where a reloaded link would and
says why, until you go somewhere yourself; a selected box that is gone
closes its card. The header says `live` while the page is being told.

Ctrl-C stops it, in the middle of a scan too. A scan that was running is
given up: its tests are stopped, and nothing of it is written, served or
opened. So the page on disk is always a scan that finished. Tests that
were running are waited for as a plain run waits for them, ten seconds
at most, so that they can clear up and what they wrote can be cleared
away; a second Ctrl-C ends `umlv` at once.

**Watching.** Twice a second `umlv` takes a stamp of the files a scan
reads: the path, size and time of writing of every source of the languages
it knows and of the files it knows them by (`go.mod`, `package.json` and
the like), plus the policy and the coverage reports, wherever they are.
Other files are not looked at: a log that is written all day changes
nothing on the page. Nor are the folders nobody edits by hand (those whose
names start with a dot, `node_modules`, `__pycache__`, `site-packages`,
cargo's `target`, Python virtual environments and the folder mutmut keeps
its copies of the code in). When the stamp is no
longer the scanned one and has held still for one look, it scans again, so
files saved together are scanned together; sources that will not hold
still, because a tool writes them over and over, are scanned as they are
after six more looks. In a repo so big that a look takes long it looks less
often, so that looking never takes more than a tenth of the time.

It scans the whole repo each time: a scan is the only thing that knows what
a change means. A scan reads the code and runs none of it, so in most repos
it takes well under a second; in a very large one it takes as long as a
plain run, and the page is that far behind. What is saved during a scan,
the first one too, is caught by the next look. Only the first scan writes a
policy where there is none: a later one never does, or switching to a
branch without a policy would leave a file in git's way.

**Tests run once.** With `--metrics` the first scan runs the tests. The
scans after it only read the coverage reports again, as a plain run does:
running a test suite on every save would make the page lag behind the
editor by minutes. The reports are watched where `umlv` reads them, in
`.umlv/raw/` unless the policy names another place, so `umlv --metrics` in
another terminal brings the lamps up to date, and so does a test run of
your own that writes its report there. Between test runs the report is
older than the code, and each file changed since is left unscored, as on
any run (see [above](#metrics)): the lamp of its module goes out at the scan
that follows the file being saved with something else in it, and comes back
when `umlv --metrics` has run the tests again. What `umlv` keeps of a test run
is watched with the reports. The header gives the time of both, and counts
those files. The mutation tool is the same: `--mutate` runs it on the first
scan only, its reports and what `umlv` keeps of its runs are watched, and
`umlv --mutate` in another terminal brings the second lamps up to date.

**Telling the page.** The served page is the page on disk with one mark
added: where to listen, and which scan it holds. It listens with the
browser's `EventSource` (server-sent events): one request that stays open,
on which the server sends the page data of each scan the page does not hold
yet. The browser asks again by itself after a break, saying the last scan it
was sent, so a page left open over a restart of `umlv --serve` catches up
without a reload, and takes the name of another repo if that is what is
served there now. A browser keeps only six such requests open to one
place, so a page that is out of sight, in a tab behind another, closes its
own and asks for what it missed when it is looked at again. A scan that
fails (a policy that no longer parses, a scanner error) is printed, and
told to the open pages, which show it as a notice above the last good scan;
the next scan that works clears it. If the server stops answering, the page
says that it no longer follows the code.

**Only this machine.** The server listens on 127.0.0.1 alone, and turns
away any request whose `Host` is not this machine by name or number, so a
page on another site cannot read your code through the browser by pointing
a name of its own here. It serves two things, the page and its events, to
`GET` alone, marked as not to be kept and not to be taken in by a page from
elsewhere, and nothing from the disk by path.

## Decisions

| Decision | Choice | Why |
|---|---|---|
| Language | Go | One static binary; no JVM. |
| Output | One HTML file with the facts, code and styles inside | Works offline, survives being emailed, needs no server. |
| Layout | [ELK.js](https://github.com/kieler/elkjs) (layered), vendored | A mature layout and arrow-routing library replaces about 1,400 lines of hand-written layout in the fork. It is most of the page's size, about 1.5 MB. |
| Page code | Plain JavaScript files, bundled into the page by esbuild's Go API each time `umlv` runs | No npm and no generated files to go stale; the files stay importable by tests. Costs several MB of binary. |
| Drawing | The page's render functions return SVG and HTML as strings | Testable in Node without a browser. |
| Page tests | Node's built-in `node --test` | Node is already needed for TypeScript scans. |
| Policy file | TOML | Comments and hand editing; one small dependency. |
| Output folder | `.umlv/` in the scanned repo | One folder to ignore: the policy, `index.html`, `data.json`, raw reports and what `umlv` keeps of the runs that wrote them, and the folder a running test or mutation run writes in. The fork's `.uml-viewer/` is left alone. |
| Fonts | The system's monospaced font | Nothing to embed or license; a fixed-width font also lets layout size boxes from character counts. |
| Folder grade | Pooled over the functions under it; unmeasured ones left out | Worst-module grades saturate to red in big repos; upstream pools too but counts missing data as red. |
| A second lamp | Drawn only on a page that has read a mutation report; a square beside the round first lamp | A second lamp left dark for good, in a repo that never runs a mutation tool, would read as broken. The square is told from the round lamp without colour, and without knowing which side is which. |
| Mutation score | Killed over every judged mutant, those no test runs included; green from 80%, amber from 60% | Leaving out the mutants no test runs, as upstream and gremlins' own score do, lets barely tested code read green whenever `--metrics` has not run beside it. The cut-offs are Stryker's defaults: something to start from until `umlv` has numbers of its own. |
| Mutation tool settings | The tool's own file in the repo; no policy keys | Which packages to mutate and how long to wait are the tool's business, and its file already says so to anyone who runs the tool by hand or in CI. Two places would drift apart. |
| Live rescan: noticing | Look at the size and time of every file a scan reads, twice a second; no file-watching library | Works the same on every system, with no dependency and nothing to register per folder; a repo of a few thousand files costs a few milliseconds a look. The price: on a disk that keeps times only to the second, a file saved twice within one second at the same size is seen once. |
| Live rescan: scanning | The whole repo again | One code path with a plain run, so a live page shows what a fresh run without `--metrics` would. Scanning only the changed files would need each scanner to know what else a change touches. |
| Live rescan: telling | Server-sent events carrying the whole page data | One-way news is all there is to send. `EventSource` is in every browser, reconnects by itself, and is plain HTTP: no WebSocket library. Sending the data rather than "reload" lets the page keep its zoom and pan. |
| Live rescan: tests | Run on the first scan only, and so is the mutation tool | A test suite takes longer than a save, and a mutation run far longer; the reports are watched instead. |
| A file changed since the tests ran | Its functions are left unmeasured, and nothing that has one is graded. "Changed" is told by a hash of the file, taken at the scan before `umlv` runs the tests and kept with a hash of the report they wrote | A report tells lines by number, so an older one would score the wrong code, and unlit never lies. A hash is sure where the times of files are not: a checkout or a touch makes a file newer without a change, a clock can be wrong, and a file saved while the tests ran is older than their report. The same goes for the report: its hash says whose it is where its time would not after a copy. The price is that a report `umlv` did not see written is taken as it is. Grading a module on the functions that are left would let a saved file turn a red lamp green. Keeping the score of a function whose text is unchanged would need the text as it was when the tests ran, and running the tests whenever the code holds still can take minutes in a big suite. |
| Live rescan: stopping | Ctrl-C gives up a running scan and writes nothing of it | A scan cut short has read half of what is there; a page made of it would be wrong, and it would stay on disk. |
| Output files | Written beside their place, then moved into it | An agent or a script that reads `data.json` while a scan writes it never finds half a file. |
| Header links | The breadcrumb and the names after "grouped" are links with an address, the one the address bar would show there | Tab, Enter, a new tab and a screen reader's list of links then come from the browser. The page still follows a plain click itself, without adding to the history, so Back leaves the page as it always has. |
| Proposals | Written in the policy; regroup folders and nothing else | A proposal is a few lines a person edits, beside `omit` and `levels`, which name folders the same way. The dependency rule stays the policy's: it is a rule about modules, which a proposal does not move, so trying another rule means editing `levels`. Upstream ranks a proposal by the order of its groups instead. |

## Contracts

Three boundaries are internal; the policy file is the contract with you.

### Scan facts: scanner to CLI

Every scanner produces the same JSON: the modules, their imports and their
functions. Nothing downstream knows which scanner produced it, which is what
makes a language pluggable. The facts must carry:

- **Two names per module:** its id, which imports point at (an import path
  in Go, a file path in TypeScript and Python), and its place in the folder
  tree, which can differ (`index.ts` stands for its directory; a leading
  `src/` is dropped).
- **Where every function is:** its file (a Go package spans several), its
  lines, and where its body starts, down to the column. The TypeScript
  scanner also says which of the function's lines hold no code, because
  Node's report counts every line.
- **Imports resolved** to a project module, a library by its real name
  (`github.com/spf13/pflag`, `@scope/pkg`), or the standard library.
  Type-only imports count.
- **The files of a module that could not be read as code** (`unread`),
  each with the line the scanner stopped on and what it said, where it
  says. None of their functions is among the module's, which is why the
  module is not graded (see [Metrics](#metrics)).
- **What an import is for,** when it is more than an import: "inherits"
  when a class or interface here extends one imported from that module,
  "implements" when it implements one. A module that does both to one
  module inherits.
  - Go has no such statement, so the scanner works it out from the types
    below: an import is "implements" when a type here has every method of
    an interface declared there, and "inherits" when an interface here
    embeds one from there. The kind is a fact about an import, so it needs
    one: a type that fits an interface of a package its own never imports,
    as Go allows, shows that in the types view only.
  - Rust says it outright: `impl Trait for Type` implements the trait, and
    `trait A: B` inherits from `B`. The trait is found by the path written
    there, or by the `use` that brought its name in; one that came in with
    a `use a::*` is not found.
  - TypeScript reads `extends` and `implements` of names brought in by
    `import`, through `ns.Base`, brackets, `!` and casts. A name that a
    parameter, a type parameter, or a declaration in a function or namespace
    around the class takes over is not the import. A base imported from a
    package keeps its kind too, for when the package is another source of
    the repo.
  - Python reads the bases of classes at module level and of the classes
    nested in them, by the names as they stand at the class: `from` imports,
    module aliases and dotted names, wherever at module level they are
    imported (under an `if` or in either half of a `try`), but not names a
    class, a `def` or an assignment at the top level has taken over since. A
    base is followed through re-exports to the class that defines it, and
    that class makes it "implements" when it names `Protocol` or `ABC` as a
    base, or `ABCMeta` as its metaclass, and those are `typing`'s (or
    `typing_extensions`') and `abc`'s own. Only what the class says itself
    counts: a plain subclass of an ABC is a class to inherit from. A class
    that says it is a `Protocol` or an `ABC` itself inherits from whatever
    it is built on, as an interface extends an interface. An arrow goes to
    the module the name was imported from; a class reached through a package
    with no import of its module (`import zoo`, then `zoo.animals.Animal`)
    gets one. Classes inside functions and names from `import *` are not
    read, and a base from another source of the repo is a plain import.
- **A module's types,** from Go: every type a package declares outside its
  functions, with whether it is an interface, where it is declared, and the
  project types it names in its declaration and in its methods. The
  package's other functions report the types they name the same way; what
  a package-level variable or constant names is not read. All of it is read
  from the syntax alone, so a scan needs no build that works and takes
  little longer than it did.
  - A bare name is the package's own type unless the function it stands in
    declares that name itself, anywhere in it: a parameter, a variable, a
    type parameter. `alias.Name` is a type of the package the file imports
    under that name. A name the scanner cannot place is left out.
  - A type implements an interface of the project when it has a method for
    each one the interface asks for, with the same parameter and result
    types as they are spelled, read through each file's own import names.
    Methods promoted from an embedded struct count where Go would pick
    them: the shallowest of a name wins, and a name met twice at one depth,
    or one a field has taken, is nobody's. So do the methods an interface
    gets from the ones it embeds. Only the project's own types are looked
    into: what a struct gets from an outside type it embeds
    (`bytes.Buffer`) is not seen. A method that is not exported matches
    only in its own package, and one with type parameters of its own
    matches nothing. Pointer and value receivers are not told apart. Two
    spellings of one type, through an alias say, count as two types:
    without type-checking they cannot be matched.
  - Embedding a struct is a plain use. An interface that embeds another
    inherits from it. An empty interface, a generic one, a constraint
    (`~int | ~string`) and one that embeds an interface from outside the
    project (other than `error`) are matched by nobody: what they ask for
    is unknown or everything.
- **Methods and object-literal methods** as functions, named `Type.method`
  or `object.method`. Everything inside a TypeScript namespace is named
  behind it: `N.f`, and `A.B.f` for `namespace A.B`. Rust names them as
  Rust does: `Type::method`, a trait's own `Trait::method`, and `inner::f`
  for a function in a `mod inner { }` written inside a file. Two methods a
  type has by one name from two traits are told apart by the trait:
  `<Id as Display>::fmt` and `<Id as Debug>::fmt`.
- **A name of its own for every function of a module.** A function's scores
  are kept under its name, so two that still share one (Go's `init`, a Rust
  function written once for each system) each get where they start added:
  `init (a.go:3)`.
- **Whether each function is exported**, so other modules can call it: in Go
  an exported name outside a main package, and for a method an exported type
  too; in TypeScript an `export`, a name in `export { }`, `export default`,
  `module.exports` or `exports.x`, or a public member of an exported class or
  object. Inside a namespace it also needs every namespace around it to be
  reachable: exported (by `export`, `export { N }`, `export =`,
  `export default` or an `export import` alias), or at the top of a script,
  a file with no import or export, whose namespaces are global. In Python,
  no leading underscore in any part of its name (`__dunder__` methods count
  as public), and a listed name when the module has `__all__`. In Rust, a
  `pub` of any width but `pub(self)`, with every `mod { }` around it in the
  file `pub` too; a method of a trait wherever its type is not private to
  the file; a method of a type's own when both are `pub`; a method a
  trait gives a body when the trait is `pub`; and a `#[tauri::command]`,
  which the front end calls.
- **Notes** for anything the scanner left out, such as Python scripts
  outside every package, or a Rust module whose file was not found, so the
  CLI can say so.

Tests, vendored code and build output are skipped.

**Rust** has no parser in its toolchain that a program can borrow, so the
scanner brings a small one: a lexer that knows comments, strings and
lifetimes, and a reader of declarations that matches brackets and looks no
deeper than it must. It does not expand macros and does not check types.

- `cargo metadata` names the packages and their targets, without looking at
  dependencies, so it needs no network. A scan installs nothing: rustup is
  told not to fetch a toolchain the project asks for and the machine lacks,
  and Cargo's word on what is missing stops the scan. Each library and
  program is read from its root file, following `mod name;` to `name.rs` or
  `name/mod.rs` as Rust does, and `#[path]` where one is given. Tests,
  benchmarks, examples and build scripts are not targets it reads. A file
  no `mod` reaches is not part of the build and is left out; a `mod` whose
  file is missing, or outside the folder scanned, gets a note.
- A `cfg` is not worked out: the scanner does not know which system or
  features the code is built for, so it reads every side. Two `mod`s of
  one name, each under its own `cfg`, are both read, and a path by that
  name leads to the first. A `#[cfg_attr(unix, path = "unix.rs")]` names a
  file that is read, as is each other one and the usual place besides.
  Only a `cfg` that holds in a test build alone is acted on (below).
- A module is a file. `lib.rs` stands for its package and `mod.rs` for its
  folder, and the folder the first target's root is in (usually `src`) is
  dropped from the tree. Two files can then have one place, like
  `src/shop.rs` or `src/shop/mod.rs` in the package `shop`: the scanner
  says so of both, and the merge settles it as for any language (see
  [Languages](#languages)). A file that would come to a folder another
  package is in keeps that level instead: with a package in `util/`, or
  deeper in it, the top package's `src/util.rs` is at `src/util`, and
  what is in its `src/util/` below that. A `mod name { }` inside a file
  is part of that file.
- An import is a path that leads to another file: in a `use`, or written
  out in code (`crate::db::open()`, `#[derive(serde::Serialize)]`). A path
  is followed from `crate`, `self`, `super`, a child module, a name a `use`
  brought in, or a dependency in `Cargo.toml`, as far as it names modules;
  the rest is something in the last one. A `use` can build on a name only
  when the `use` that brings it in is written above it, and a name that
  came in with a `use a::*` is not known. A `use` whose first name is none
  of those is tried from the crate's root, as the 2015 edition reads it.
  `mod name;` declares a module and is not an import of it. A dependency
  that is another package of the workspace is an arrow to its files; any
  other is a library, under the name `Cargo.toml` gives it. What only
  tests or the build script depend on is no library of a module's.
- Anything under a `cfg` that only holds when tests are built
  (`#[cfg(test)]`, `#[cfg(all(test, not(miri)))]`, but not
  `#[cfg(any(test, feature = "testing"))]`), a file or `mod { }` that opens
  with `#![cfg(test)]`, and any `#[test]` or `#[bench]` function, is left
  out, with its imports.
- What a macro is given where an item stands is read as the items it
  nearly always is: `cfg_unix! { mod sys; pub fn open() {} }`, and the
  branches of a `cfg_if!`. That is how many crates declare most of their
  modules. Inside a function, a macro call is read only as far as paths and
  branches go, and a `macro_rules!` is not read at all: a function a macro
  defines is not seen. A function declared inside another's body is counted
  as part of it.
- A crate under the scanned folder that its workspace leaves out (an
  `exclude`, or a `[workspace]` of its own, as `fuzz/` has) is not one of
  Cargo's packages and is not read. To see it too, list its folder under
  `sources` in the policy.

### Coverage units: report reader to CRAP

Every test tool reports coverage differently: Go by blocks of statements,
istanbul by statement, coverage.py and lcov by line. Each language's reader
turns its report into the same units, each a span of a file with a weight
and whether it ran. CRAP is computed from units and function positions only,
so it never needs to know which tool ran.

A report can say the same thing twice: a Go profile lists each block once
for each test binary, and an lcov report joined from several can name one
file in more than one record. A block or a line then counts once, and it
ran if any of them says it ran. So does a function, which an lcov report
knows only by its name and the line it starts on. Where it stands in a
record's list says nothing: two runs of one Node command list a file's
functions in different orders, each lists only those it came to, and one
without a name is called by its number in that run's list. Two of one name
on one line, or two there without a name, are told apart by their order on
the line, so when a run lists only one of the two, what ran of it can be
counted for the other.

A line is a coarse unit, and Node's report counts one as run unless code
that never ran covers the whole of it. `const double = (n) => n * 2` is a
statement that runs when its file is loaded, so its line counts as run
whether or not `double` was ever called. So does the line a function closes
on, and each line of an arrow function's parameters. An lcov report also
says how often each function was called. For a TypeScript or JavaScript
source the reader takes that count, not the line's, on any line where a
function starts; and a function the report says was never called is not
covered at all, whatever the report says of its lines. What the report
says of a function is looked for on the lines from where the function
starts to where its body does. When it says nothing there, as when the
line is left out of the report, the function's lines decide; what the
report says of the functions inside it is never taken for its own.

Node also counts a line of comment, and an empty one, as it counts the
code around it. The TypeScript scanner says which lines of a function hold
no code, and nothing is counted there, so a function reads the same with
its lines of comment and its empty lines as without them.

Some limits remain:

- Functions that start on the same line share what ran of them: of two on
  a line, one called and one not, each reads half covered.
- A line where a function starts reads as that function does, so a called
  function whose whole body is the start of one that never is, as in
  `(a) =>` with `(b) => a + b` on the next line, reads as not covered.
- A comment or white space after code, on the last line of code that never
  ran, makes Node count that line as run.
- A line that holds only types counts as code. Node, where it runs
  TypeScript by leaving the types out, counts it as it counts the code
  around it.
- A line end that is not LF or CRLF (a lone CR, U+2028, U+2029) is a new
  line to the scanner and none to Node's report, so from there on the two
  number the lines of the file apart. No line of such a file is left out,
  and a function below that line end can read more or less covered than
  it is.

### Mutants: report reader to second lamp

Every mutation tool writes its own report. Each language's reader turns its
tool's into the same list: for each mutant the tool judged, its file, its
line and how it ended (killed, survived, or not run by any test), a
count of the mutants it tried and could not judge, and one of those it
left untried. A reader refuses a report of a run that was kept to a part
of the mutants, when the report can tell it. Files are told from the
source's folder, as coverage units are, and placed in the repo with them.
The second lamps are worked out from that list and the scan's function
positions only, so they never need to know which tool ran.

### Page data: CLI to page

The CLI embeds one JSON document in the page: when the repo was scanned and
measured, the files that have changed since the tests ran and so are not scored (`stale`)
and whether `umlv` knows them all (`staleKnown`: it does for reports its own test runs wrote),
the scan facts with each function's scores and each module's
grade filled in, each module's files that could not be read as code (`unread`), each folder's pooled grade, and for a module with types a
grade for each type and for its other functions together. When a mutation
report was read there is a `mutation` object as well: when the mutation
tool ran (`at`), the files changed since (`stale`, `staleKnown`) and the
cut-offs in words (`bands`). Each function then has the `mutants` judged
in it (`killed`, `survived`, `uncovered`), where any were, and each module,
type and folder a `mutation` with its second lamp's `grade` and the same
three counts; one with no `mutation` has that lamp unlit. Without a
mutation report none of these keys is written. Policy is resolved before embedding (libraries are marked,
the editor becomes a link prefix), so the page knows nothing about policy.
A proposal is embedded as what differs from the page as built: the folder
path of each module it moves, the modules it leaves out, and the grades of
its folders, which only the CLI can work out. `model.js` turns that into a
page of the same shape, and views it like any other.
One Go type owns this shape; `model.js` and `render.js` are its only readers. The same
document is also written to `.umlv/data.json`, so agents and scripts can
query a scan without opening the page. A Go test writes it from a sample
scan with scores, and again with mutants, and the page tests read those
same files, so the two languages cannot drift apart.

### Policy

`umlv` writes `.umlv/policy.toml` on the first scan and never overwrites it.

| Key | Meaning | Default |
|---|---|---|
| `libraries` | Outside libraries drawn as ovals; a name also covers its sub-packages (`ai` covers `ai/test`) | The 8 imported by the most modules |
| `levels` | The dependency rule: lists of folders or modules, named as `omit` names them, from the outside in (entry points first, the core last). When several names cover a module the closest wins: the one covering the fewest modules, whichever way each is spelt, so `internal/policy` can sit in another level than `internal`. An import that points to a level further out is marked in the page data; `umlv` says how many there are on standard error. A name in two levels stops the run, and so do two spellings of one folder in two levels. A name that matches nothing gets a note, and so do modules no level covers. Levels that rank no module put no rule on the page | None: nothing is checked |
| `sources` | What to scan, as `[[sources]]` tables: a `lang`, a `root` folder inside the repo (the repo itself when left out) and, optionally, that source's own coverage `command` and `report`, relative to its root. The same language and folder twice stops the run | Every language found by its marker file |
| `omit` | Folders or modules left out of the page, its grades and the summary, named by their place in the tree (`orders/legacy`) or, when no box goes by that name, their path in the repo (`src/generated`); an entry also covers what is inside it. A note says how many were left out and names any entry that matched nothing | Nothing |
| `proposals` | Other ways to group the folders, as `[[proposals]]` tables: a `name`, a `groups` table and, optionally, an `omit` list. Under `groups`, a place in the proposal's tree (`shop`, `"shop/pricing"`) is given the folders or modules to put there, named as the page names them. Each keeps its own name under the new place and what is inside it comes along, so `shop = ["orders"]` turns `orders/cart` into `shop/orders/cart`. When two names cover a module, the longer wins, so a module can leave a folder that goes elsewhere. `omit` leaves modules out of that proposal only, named as the policy's own `omit` names them. Proposals read the scan after `omit` and do not change the page as built, its grades or the summary. A proposal with no letter or digit in its name stops the run; so do two whose names read the same in a link, a group that is not a path, and a name in two groups. So does a group called `omit` or `libraries`: every key written below `[proposals.groups]` is one of its groups, so a list of the policy's own written there by mistake would be taken for one without a word. A proposal that would put two modules on one place is left off the page with a note, and the rest of the page is made: the code can come to that with the policy as it was. So is one with a group at or below the name of the repo's top module while that module stays where it is, since the page would draw the top module as the own module of the folder that makes. A name that matches nothing gets a note | None |
| `editor` | Editor for source links: `vscode` or `cursor` | `vscode` |
| `coverage.command`, `coverage.report` | Replace the first source's test command and report path, where that source does not set its own. In the command, `{report}` becomes the path to write the report to and `{reportdir}` the folder that is in: a folder of the run's own in `.umlv/running/`, from which `umlv` moves what was written into place when the tests end. A command with neither writes to the report path itself. A report path must be a file inside the folder its tests run in: `umlv` removes or replaces the old report at a run | See [Languages](#languages) |

The mutation tool has no keys here: it reads its settings from its own file
in the repo (see [Mutants](#mutants)).

## Languages

Everything `umlv` knows about one language lives in its own package: how to
recognise it, how to scan it, how to run and read its coverage and, where
it has one, its mutation tool, along with its scanner script, its sample
repo and its captured reports. A
language can be read, tested and removed on its own; adding one means adding
a package and naming it in `cmd/umlv`, nothing else.

A repo can hold several languages. Each language scanned from one folder is
a **source**. Left alone, `umlv` takes every language with a marker file at
the top of the repo, then looks up to three folders down for languages no
folder above already has: a Go repo with `web/package.json` gets a
TypeScript source at `web`, while a Go module nested in a Go module stays a
project of its own. It does not look in vendored code, build output, or
folders of tests and examples, where a marker file is someone else's project
or a fixture. The policy's `sources` lists them by hand instead.

Every source is scanned from its own folder and placed in the repo: its
files and, where modules go by file, its module IDs get the folder in front.
A scanner that has the repo to itself shortens the folder tree, dropping a
`src` level or the one package everything sits in. Beside other sources that
would put a file into a folder it is not in, so then every module sits where
its file really is. The scans are then merged, each module saying its
language:

- A module two sources both scanned is kept once.
- Two different modules with one ID, as two Go modules both named `app`
  have, are told apart: the later one has its folder added, `app (b)`, and a
  note says so.
- Two modules on one place in the tree both show: one of them makes way and
  goes by something else it has. One source can have two on a place as
  several can, since the module at the top of the repo goes by its name and
  a folder or a file beside it can have the same one. Who makes way goes by
  what each is:
  - A folder keeps its place before all, since what is in it hangs below
    it: a Go package, the file that stands for a folder (`index.ts`,
    `__init__.py`, `mod.rs`), or the `lib.rs` that stands for a Rust
    package in one.
  - The module at the top of the repo keeps its place before a plain file.
    A policy may name it, and its name is all it has.
  - A plain file makes way for either, and goes by its file name: `page.ts`
    beside a Go package `page`, `shop.py` in a Python package `shop`.
  - The top module makes way for a folder of its name. It goes by its own
    file's name, `__init__.py`, or with no one file of its own by
    `shop (root)`. That is then its name in the policy too, and a note says
    so, because a policy written before the folder came may still mean it
    by `shop`. A folder that has no module of its own, only modules in it,
    counts as well: the top module is not in that folder, and on its place
    it would be drawn as the folder's own module. A plain file of the name
    then has the place. The folders are those of every source that was
    scanned, before `omit`: a folder the policy leaves out still counts,
    and one in a source that was not scanned, for a missing tool or under
    `--lang`, does not, so the top module can go by its plain name there.
  - Of two alike, the one with a file makes way for one with none, and
    otherwise the later one. It goes by its place with the file's extension
    added, or with no file by a number, `shop (2)`.

  Rust goes by the same rules. In a package `shop` that has the repo to
  itself, `src/shop/mod.rs` stands for the folder `shop` and has its
  place, and so has a `src/shop.rs` with files in `src/shop/` below it;
  the package's own module makes way and goes by `lib.rs`. A
  `src/shop.rs` with no folder is a plain file: the package's own module
  keeps `shop`, and the file goes by `shop.rs`. Another package of the
  workspace in a folder `shop/` has that place too, and the top
  package's module makes way for it.
- An import one source could only call a library becomes an arrow when
  another source has what it means: a Go import path that is a module's ID,
  a package name another TypeScript source goes by, or a relative import
  that leaves the folder. Python imports are not joined across sources.

Sources are measured one by one, each by its own command run in its own
folder, so one language's missing report leaves only its own lamps unlit,
and a source the policy omits altogether is not measured. The page's
coverage time is the oldest report's. A source in a sub-folder keeps its raw
report under the repo's own `.umlv/raw/`, in a folder named after it, so
`umlv` still writes in one place.

| Language | Recognised by | A module is | Scanned by | Coverage | Mutants |
|---|---|---|---|---|---|
| Go | `go.mod` | a package | `go list` and `go/parser`, inside the binary | `go test -coverprofile` | `gremlins unleash` |
| TypeScript, JavaScript | `tsconfig.json`, `package.json` | a file | TypeScript's own parser, through `node` | vitest or jest, istanbul JSON; or Node's own `node --test`, lcov | `stryker run`, the repo's own, by `node` |
| Python | `pyproject.toml`, `setup.py` | a file | Python's `ast`, through `python3` | `python3 -m pytest --cov`, coverage.py JSON | `mutmut run` |
| Rust | `Cargo.toml` | a file | `cargo metadata` and a lexer of its own, inside the binary | `cargo llvm-cov --lcov` | `cargo mutants --workspace` |

Go's mutants are made by [gremlins](https://github.com/go-gremlins/gremlins),
which is not part of Go: install it with
`go install github.com/go-gremlins/gremlins/cmd/gremlins@latest` (0.9 or
later, whose report says `schema_version` 1). `umlv --mutate` runs
`gremlins unleash --output <report>` in the source's folder and adds
nothing else, so the run is the one `gremlins unleash` gives by hand there,
settings from `.gremlins.yaml` included. gremlins needs the tests to pass
before it starts, and says so when they do not. Of its report `umlv` reads
each mutant's file, line and status:

| gremlins says | `umlv` counts it as |
|---|---|
| `KILLED` | killed |
| `LIVED` | survived |
| `NOT COVERED` | not run by any test |
| `TIMED OUT`, `RUN TIMED OUT`, `ERRORED`, `FLAKY`, or a status `umlv` does not know | not judged: neither way |
| `SKIPPED` | left untried: neither way |
| `NOT VIABLE` | no mutant |

A report of a dry run (`RUNNABLE`) judges nothing and is not read. Nor is
one of a run its `diff` or `mutant` setting kept to a part of the mutants
(`unleash.diff`, `unleash.mutant` under the report's `config`). A file
is told as the report's `file_name` has it, from the folder gremlins ran
in; a mutant's `id` tells it from the module's folder instead, which is
another where a source sits below its `go.mod`.

Python's mutants are made by [mutmut](https://github.com/boxed/mutmut),
which is not part of Python: install it in the repo's Python environment
with `pip install mutmut` (3.9 or later, which is the first to say which
line each mutant is on). `umlv --mutate` runs `mutmut run` in the source's
folder and adds nothing, so the run is the one `mutmut run` gives by hand
there, settings from `pyproject.toml` or `setup.cfg` included. mutmut needs
the tests to pass under pytest before it starts.

mutmut writes no one report. It keeps mutated copies of the code in
`mutants/`, in the folder it runs in; beside each copy a `.meta` file that
says how each mutant of that file ended and where it is; and in
`mutmut-stats.json` there, among other things, the functions it made
mutants of in its last run. When mutmut has ended well, `umlv` gathers
those into `.umlv/raw/python.mutants.json`: each mutant of each of those
functions, with the name mutmut gave it, the exit code of the tests that
ran on it, and the line its change starts on. mutmut never clears a
`.meta` away, so what it wrote of a file that is gone, or that its
settings have come to leave out, stays in its folder, and is not gathered.

A mutmut that ends badly has nothing gathered, because it keeps its
results from one run to the next and those in its folder are then of an
earlier run. Nor has one that did not write its stats anew in `mutants/`,
as every run that ends well does: where mutmut's `mutants_dir` setting has
it keep its work elsewhere, `umlv` says so and there is no report, also
when a `mutants/` of earlier runs is still there. What `umlv` cannot read
in the folder it says, with what to do. Results that do not say where the
mutants are were left by a mutmut before 3.9, and a `.meta` that is cut
short by a mutmut that was killed as it wrote it. mutmut keeps either as
it is for as long as the code is as it was, so the folder has to be
deleted for mutmut to make them anew.

Which of its results still hold is mutmut's to say: it tries a mutant
again when the file it is in has been written since, and `umlv` takes its
word. And with its `mutate_only_covered_lines` setting mutmut makes no
mutant in a line no test runs, so code no test runs then counts for
nothing, where otherwise its mutants count as not killed.
`umlv` reads an exit code as mutmut itself does:

| The tests' exit code, as mutmut names it | `umlv` counts it as |
|---|---|
| 1, 3: killed | killed |
| 0: survived | survived |
| 5, 33: no tests | not run by any test |
| 36, 24, -24, 152, 255: timeout; 35: suspicious; -11, -9: segfault; any other code | not judged: neither way |
| none: not checked; 2: interrupted; 34: skipped | left untried: neither way |
| 37: caught by type check | no mutant |

mutmut's folder is none of the repo's code, in any language: mutmut copies
all that is under the code it mutates, and the tests, and the repo's
`pyproject.toml`. No source starts in it; the Python and Go scans leave it
out (the TypeScript scan leaves out every folder called `mutants`);
`umlv`'s pytest run passes it by with `--ignore=mutants`, since pytest
would take the copies of the tests in it for more tests and stop at two
files of one name; and a served page does not watch it. `umlv` knows the
folder by what mutmut writes in it. Its `mutmut-stats.json` tells it
whatever it is called, so one that `mutants_dir` has moved is left out and
passed by as well. A first run whose tests fail leaves no stats, only a
`.meta` file beside each copy, and those tell it under the name `mutants`.
A package of the repo's own that is only called `mutants` is read as code.
The folder is best left out of version control, which `umlv` says when
mutmut is about to make it for the first time. A policy that sets its own
test command has to pass the folder by itself.

TypeScript's and JavaScript's mutants are made by
[Stryker](https://stryker-mutator.io), which is a package of the repo's
own: `npm init stryker@latest` sets it up, with the plugin for the repo's
test runner (7.0 or later, which is the first that can be told to clear
away its copies of the repo however a run ends). `umlv --mutate` runs it
in the source's folder as `npx stryker run --reporters json,progress
--cleanTempDir always` would, with one difference: it has `node` run
Stryker's own program, the one the package names for `stryker`
(`node_modules/@stryker-mutator/core/bin/stryker.js`), with the programs
of the repo's packages first on `PATH` as npx has them. npx does not pass
a stop on to what it runs, so a stopped `umlv` would leave Stryker
running, to write a report that a later run could take for its own; and
where the repo has no Stryker, npx offers to fetch a package of that
name. The settings are the repo's, from its `stryker.config` file; with
none, Stryker runs the tests by `npm test`. Two things are `umlv`'s. The
reporters: Stryker's JSON report, and its progress on the terminal, in
place of the ones the repo lists for its own runs. And that Stryker
clears away `.stryker-tmp`, its copies of the repo, when the run ends,
well or badly: left alone it keeps the copy of a run whose tests failed,
tests and all. (A run that is stopped leaves its copy all the same.)

Stryker has to be among the repo's packages: in
`node_modules/@stryker-mutator/core` of the source's folder or of one
above it, as a workspace has it, looked for from where the folder really
is, as `node` does. Where it is not, `umlv` says so and runs nothing:
`npm install` puts it there when the repo's `package.json` lists it, and
`npm init stryker@latest` sets it up when not. One that is installed
another way (for the whole machine, or by Yarn's Plug'n'Play) is not
found.

Stryker writes its JSON report at `reports/mutation/mutation.json` in the
folder it runs in, and only a settings file can tell it another place. So
`umlv` takes a copy for `.umlv/raw/typescript.mutants.json` when the run
wrote it, which it tells by the file's time and length as the run began.
A run whose score is under the repo's own `thresholds.break` writes the
report and then ends badly, and is read. A run whose tests fail before any
mutant is tried writes none, and the report Stryker left there before is of
an earlier run: there is no report. Nor is there one where Stryker ends
well and has written none there, which `umlv` says, with what makes it
so: the repo's `jsonReporter.fileName` puts the report elsewhere, and
Stryker writes none of a dry run (`dryRunOnly`) or of a run that finds no
tests (`allowEmpty`). `reports/mutation/` is best left out of version
control. Of the report `umlv` reads each mutant's file, the line it
starts on, and its status:

| Stryker says | `umlv` counts it as |
|---|---|
| `Killed` | killed |
| `Survived` | survived |
| `NoCoverage` | not run by any test |
| `Timeout`, `RuntimeError`, or a status `umlv` does not know | not judged: neither way |
| `Ignored`, `Pending` | left untried: neither way |
| `CompileError` | no mutant |

Stryker's own score takes a `Timeout` for noticed, so it can read a little
higher than the lamp's, which counts a mutant whose tests ran out of time
neither way for every tool. A report is not read when the run's `mutate`
setting, which is under the report's `config`, has a pattern that names
some lines of a file, such as `src/app.ts:10-20`. That holds also where
another pattern takes in the whole of that file and Stryker mutates all
of it, since the report does not say that it did. A run kept to whole
files is read: the files left out have no mutants, so a module with
functions in them has no mutant judged and its second lamp is unlit. A
file is told by its path from the folder Stryker ran in.

A `.stryker-tmp` is none of the repo's code. A stopped run leaves one,
and so does a run by hand whose tests fail, where it ran: in the project
or in a package below it. The scan and a served page leave it out, as
they do every folder whose name starts with a dot. `umlv`'s vitest run
passes every one by with `--exclude=**/.stryker-tmp/**` when the source
has one, since vitest would run the copies of the tests in it as more
tests. Its jest run is given nothing for it: jest's patterns on the
command line take the place of the repo's own, so a repo that uses jest
has to keep the folder out itself (`testPathIgnorePatterns`), as it does
for its own runs.

Rust's mutants are made by [cargo-mutants](https://mutants.rs), which is
not part of Cargo: install it with `cargo install --locked cargo-mutants`
(26.0 or later, whose outcomes say when the run ended, and so whether it
did). `umlv --mutate` runs `cargo mutants --workspace --output <the run's
own folder>` in the source's folder. The settings are the repo's, from
`.cargo/mutants.toml` at the root of the workspace. Two things are
`umlv`'s. `--workspace`, so that every package of the workspace is
mutated, as `cargo llvm-cov --workspace` takes the coverage of every one:
left to itself cargo-mutants mutates only the package it is run in, and
the other packages of a workspace whose root is a package would have no
second lamps. And where its results go. cargo-mutants makes a folder,
`mutants.out`, with a log and a diff for every mutant, in the repo unless
it is told another place. `umlv` has it made in the run's own folder under
`.umlv/running/`, keeps the one file of it that says how each mutant
ended, `outcomes.json`, as `.umlv/raw/rust.mutants.json`, and clears the
rest away with the run's folder. Nothing is left in the repo:
cargo-mutants builds and tests in a copy of the workspace's folder, which
it makes in the system's temporary folder and removes when it ends, also
when it is stopped. (One that is killed outright leaves its copy there,
and tests it had running; `umlv` kills a tool only when it has not ended
ten seconds after a stop.)

Before a run `umlv` asks Cargo for its cargo-mutants (`cargo mutants
--version`), and reads the repo's settings. Three things are against a
run, and with any of them nothing is run and the report before it stays:

- Cargo has no such command. `umlv` says how to install it. Where Cargo
  looks for one is its own affair (the programs it installed, and
  `PATH`), so it is asked and not second-guessed.
- The cargo-mutants it has is before 26.0. Its outcomes would be refused,
  which a run of hours would find out at its end.
- The repo's `examine_re` setting is set. It keeps cargo-mutants to the
  mutants whose names match a pattern, and a name has the line and the
  column in it, so this is a run of only some of the mutants (see
  [Mutants](#mutants)): the outcomes do not say that a run
  was so kept, so `umlv` reads the setting instead, and says to take it
  out.

The repo's other settings are its choice of what is worth trying, as a
tool's settings are for every language. `examine_globs` and
`exclude_globs` keep or leave out whole files: the files left out have no
mutants, so a module with functions in them has none judged and its second
lamp is unlit. `exclude_re` leaves out the mutants whose names match, such
as those of every `Debug` implementation, and the lamp is read from the
rest. It can leave out as much as `examine_re` can keep, and `umlv` does
not second-guess what a repo chose to leave out. A run of the lines of a
diff, of one shard, or of what an earlier run missed (`--in-diff`,
`--shard`, `--iterate`) can only be asked for on the command line, so a
run of `umlv`'s is never one. Outcomes of any such run that are put in the
report's place by hand are read as whole, for they do not say how the run
was kept.

cargo-mutants says what it found by how it ends, as well as in its
outcomes:

| cargo-mutants ends with | Which means | `umlv` |
|---|---|---|
| 0 | every mutant was caught | reads the outcomes |
| 2 | a mutant was missed | reads the outcomes; says nothing of how it ended |
| 3 | a mutant's tests timed out | the same |
| 4 | the build or the tests fail in its copy as they are, or the tests hang, so no mutant was tried | says how it ended; the outcomes are refused, which says why |
| anything else, or 2 or 3 with no outcomes | it could not run, as with settings it cannot read | says how it ended; with no outcomes there is no report |

A cargo-mutants that finds nothing to mutate ends well and writes no
outcomes. `umlv` says so, and that the examine and exclude settings of
`.cargo/mutants.toml` can leave it nothing; there is no report. Of the
outcomes `umlv` reads each mutant's file, the line its change starts on,
and how it ended:

| cargo-mutants says | `umlv` counts it as |
|---|---|
| `CaughtMutant` | killed |
| `MissedMutant` | survived |
| `Timeout`, or a word `umlv` does not know | not judged: neither way |
| `Unviable` | no mutant |

cargo-mutants does not ask which tests run a line, so it has no word for a
mutant that no test runs: that one is missed, and counts as survived,
which the lamp reads the same. Nor does it run all the tests on a mutant.
In a workspace it runs those of the package the mutant is in, unless the
repo's settings say otherwise (`test_workspace = true`, or
`test_package`). Code that only another package's tests run is covered,
by the first lamp, and has every mutant missed, by the second: the two
lamps then say different things of the same tests, and
`test_workspace = true` has them agree, for a longer run. `umlv` leaves
that to the repo, as it does every setting of what a run costs.

cargo-mutants writes its outcomes again as each mutant ends, and the time
the run ended only when it did. Outcomes without that time are of a run
that was killed part way and are refused, as are those of a cargo-mutants
before 26.0, which never say it. So are those of a run whose build or
tests fail as they are.

cargo-mutants names a file by its path from the root of the workspace,
wherever it is run. Where the source's folder is a package below that root,
`umlv` asks Cargo where the workspace starts (`cargo locate-project
--workspace`), leaves out the mutants of the packages outside the folder,
and tells the others by their paths in it. Where Cargo does not say, the
outcomes are not read: taken for the root, such a package would be given
the mutants of another. From such a folder `--workspace` still has the
whole workspace mutated, as the coverage run has all of its tests run:
scanning the workspace's root gives the lamps of all that the run pays
for. A workspace with a member outside its own folder has no second
lamps: cargo-mutants copies the workspace's folder alone, the build in
the copy fails for want of the member, and it ends with 4.

The TypeScript and Python scanners are scripts carried inside the binary and
piped into `node -` or `python3 -` on standard input, so nothing is written
to disk. The TypeScript scanner also needs TypeScript's compiler library,
which Node does not include. Rather than look for it in the repo's
`node_modules` or download it, `umlv` carries a pinned copy (about 1.6 MB
compressed) and pipes it in ahead of the scanner, inside a small wrapper
that hands the scanner the loaded library. Any clone can be scanned without
`npm install`, and every run parses with the same TypeScript version;
upgrading it means replacing the vendored copy.

A TypeScript or JavaScript source is tested with vitest or jest when its
`package.json` depends on one; with vitest when on both. Otherwise Node's
own runner runs the tests written for it: the `.js`, `.mjs` and `.cjs`
files that `node --test` would take for tests by their names, and that
import or require `node:test`. umlv hands the runner those files and no
others, so a test written for another runner is not run, and nor is a
script that only sits in a `test` folder. That also leaves out a test
written in TypeScript, and one that reaches `node:test` through a helper,
so when Node would have run more files by their names, umlv says how many
were left out and names the first few: code that only they test reads as
not covered. Folders that hold no test of the project's own are not
searched: the ones the scanner leaves out, such as `dist`, `fixtures` and
`testdata`, but for `test`, `tests` and `__tests__`. A file name Node
would read as a pattern (one with `*`, `?`, `[` or `{`) cannot be handed
over, and nor can a list too long for one command line; `node --test` is
then left to find the tests itself. All this needs Node 20.11 or later and
nothing installed. A project tested any other way names its own `command`
and `report` in the policy, and the report may be istanbul's JSON or lcov:
one whose tests are written in TypeScript, or need flags of their own, or
do not import `node:test` themselves.

## Look

A 1970s mission-control console, tuned for long reading rather than
nostalgia: warm, dim and quiet, with no glow or scanlines to tire the eyes.
Boxes are plain panels and the lamp alone carries the grade, because the
fork's whole-box colour fills made its canvas murky. Red is the one lamp
with a bright ring, so risky code is the first thing the eye finds.

Colour is never the only signal. A lit green and a lit red have almost the
same brightness, so they look alike in greyscale and to a red-green
colour-blind reader. The ring on red and an amber about twice as bright as
green keep the four states apart; a greyscale screenshot of the page must
still show four distinct lamps. Amber is used only for lamps: headings use a
duller brass, and the selected box gets a cream border, so selection never
looks like a warning.

| Token | Hex | Use | Contrast |
|---|---|---|---|
| Charcoal | `#1C1A17` | Page background | |
| Panel | `#2E2924` | Box, card and header fill | |
| Rule | `#534C43` | Box borders, table rules, the unlit lamp's ring | 2.1:1 on Charcoal |
| Arrow | `#8A8070` | Arrows and their heads | 4.5:1 on Charcoal |
| Cream | `#E8DCC4` | Names and body text, the selection border, highlighted arrows, the outline of the link or button the keyboard is on | 12.8:1 on Charcoal |
| Cream dim | `#A89E8C` | Paths, badges, hints, second lines | 5.4:1 on Panel |
| Brass | `#C9A86A` | Header labels, headings, breadcrumb, the worst row | 6.4:1 on Panel |
| Lamp green | `#3B8A4E` | Low risk | 3.4:1 on Panel |
| Lamp amber | `#E0A030` | Medium risk | 6.3:1 on Panel |
| Lamp red | `#E8503A`, with a cream ring | High risk; also arrows that break the dependency rule, which are dashed as well, their red badges, and the ✗ marks | 3.9:1 on Panel, 4.7:1 on Charcoal |
| Lamp unlit | `#221F1B`, with a Rule ring | Not measured | |

The second lamp, for mutants, has the same four states in the same
colours, red's ring included, and is a square of the first lamp's size, 4px
after it. In the legend each kind is under its own label.

Every text colour passes WCAG AA, and the lamps pass the 3:1 minimum for
non-text marks. Red is a text colour only on Charcoal, where a badge sits;
on a card the note's words stay Cream dim and only its ✗ is red. Type is the system's monospaced font at four sizes: 11px
uppercase for header labels, 12px for badges, paths and tables, 13px for box
names (bold only when selected), and 15px for the card title. Identifiers
are never uppercased. Lines are 1px and stay 1px at any zoom; a highlighted
arrow is 1.5px, the selection border 2px, and a lamp 10px across.

## Code organisation

| Package | Job | Depends on |
|---|---|---|
| `cmd/umlv` | Flags, the list of languages, wiring, all printing and exit codes | everything |
| `internal/facts` | The shared types: modules, functions, scores, grades, page data | nothing |
| `internal/lang` | What every language provides (recognise, scan, coverage command, report reader and, where it has one, its mutation tool's command and report reader); finding a repo's sources, placing each one's scan, coverage and mutants in the repo, and merging the scans; the code that runs a scanner script; and telling the folder mutmut keeps its copies of a repo in, which no language scans | `facts`, `metrics` |
| `internal/lang/golang` | The Go scanner, inside the binary; the cover-profile reader; the gremlins report reader | `lang`, `facts`, `metrics` |
| `internal/lang/typescript` | `tsscan.js` and a pinned TypeScript compiler, embedded; the istanbul reader; which test runner a project uses; what takes Stryker's report for the run's own, and its reader | `lang`, `facts`, `metrics` |
| `internal/lang/python` | `pyscan.py`, embedded; the coverage.py reader; what gathers mutmut's results into one report, and its reader | `lang`, `facts`, `metrics` |
| `internal/lang/rust` | The Rust scanner, inside the binary: `cargo metadata` for the packages, and a lexer and reader of its own for their files; what there is against a run of cargo-mutants, asked of Cargo and the repo's settings; what keeps its outcomes of a run and clears away the rest, and their reader | `lang`, `facts`, `metrics` |
| `internal/metrics` | Coverage units, the lcov reader, running a command, once its language has nothing against the run, telling what its tool found from a failure in how it ends, and gathering its report where it does not write it where told, CRAP, module and folder stats and grades; mutants, whose function each belongs to, and the second lamp's grade | `facts` |
| `internal/policy` | Read, default, write and apply the policy | `facts` |
| `internal/page` | Build the page data, bundle the page code, write `index.html` | `facts`, `metrics`, `web` |
| `internal/live` | For `--serve`: the stamp of a repo's files and the loop that watches it; the server that hands out the page and tells open copies of each scan | nothing |
| `web` | The page's files, embedded for `page` | nothing |

Packages return errors and warnings and never print or exit; `cmd/umlv`
decides what to tell you. A run with `--metrics` ends by printing a one-line
grade summary, which is also how the self-check is read.

The page's code follows the same one-way rule:

| File | Job | Depends on |
|---|---|---|
| `model.js` | Page data and a folder in; boxes, merged arrows, badge counts, folder hotspots and box sizes out. Also how a view is written as a URL fragment and read from one | nothing |
| `layout.js` | Boxes and arrows in; positions and arrow routes out, via ELK.js (asynchronous) | ELK.js |
| `render.js` | Positions in; SVG for the diagram and HTML for the header and card out | `model.js` |
| `app.js` | Events and state, kept in the URL fragment; calls the others | all of the above |

## Errors

Stop when the picture would be wrong; carry on with unlit lamps when it
would only be incomplete.

| Situation | Behaviour |
|---|---|
| The repo's toolchain (`go`, `node`, `python3`, `cargo`) is missing | Stop; name the tool and how to install it |
| No language recognised | Stop; suggest `--lang` |
| A scanner fails | Stop; show its error output |
| A source `umlv` found by itself, other than the first, cannot be scanned | Leave it out with a note; the first source still makes a page, and no policy is written until a whole scan can fill it in. The first source, or one named by `--lang` or the policy, stops the run instead |
| A source's `root` is not a folder, or leads out of the repo; a report path leaves its folder | Stop; say which |
| `policy.toml` does not parse | Stop; give the file and line |
| `policy.toml` has a key `umlv` does not know, such as a typo or a key written below a `[table]` header | Stop; name the key |
| `levels` is not a list of lists, or puts one folder in two levels | Stop; say which |
| A proposal has no name, shares its link with another, or has a group that cannot be one | Stop; say which |
| A proposal would put two modules on one place, or makes a folder of the top module's name while the top module stays where it is | Leave that proposal out with a note; the page and the other proposals are made |
| `--serve`: the port is taken | Stop before scanning; name the port and `--port` |
| `--serve`: the first scan fails | Stop, as a plain run does |
| `--serve`: a later scan fails | Say why, in the terminal and on the open pages; keep serving the last good scan; scan again at the next change |
| `--port` without `--serve`, or not a port | Stop; usage |
| The test run fails | Warn; use whatever report it wrote |
| `umlv` is stopped while the tests run, or before they begin | The tests are left ten seconds to end by themselves; their report from before stays as it was, where the command can be told where to write; a stopped plain run ends with exit code 130 |
| The tests cannot start | The report before them stays as it was, where the command can be told where to write |
| The report a test run wrote cannot be moved to its place | Warn; that source is not measured in this run |
| Another file a test run wrote beside its report cannot be moved to its place | Warn, naming up to three such files; the report is in place and is used |
| A source file has changed since the tests that wrote its coverage report ran | Warn, naming up to three such files and counting the rest; leave their functions unmeasured, and what has one of them ungraded |
| A source file cannot be read as code: it has a mistake in it, cannot be opened, or nests deeper than its parser goes | Warn, naming up to three such files with the line and what the scanner said, and counting the rest; leave their functions off the page, and what holds one of them ungraded |
| What the files held when the tests ran cannot be kept | Warn; this run still leaves out what changed during it, and later runs take the report as it is |
| The coverage tool is not installed | Warn; name the package; continue unlit |
| `--mutate`: the mutation tool is not installed | Warn; say how to install it; the page has no second lamps for that source in this run. The older report is kept, and read by the runs after |
| `--mutate`: the mutation tool ends badly | Warn; use whatever report it wrote |
| `--mutate`: the mutation tool is not to be run as things are, as with a cargo-mutants before 26.0, or settings of the repo's that keep it to the mutants they name | Say which, and what to do about it; nothing is run. The older report is kept, and read by the runs after |
| `--mutate`: the mutation tool ends with a code that says what it found, as cargo-mutants does with 2 when a mutant was missed, and has its report | Read its report; say nothing of how it ended |
| `--mutate`: the mutation tool runs to its end and writes no report, as when the tests fail before any mutant is tried | Remove the report before it, and say so; say that there is no report and what the tool needs; no second lamps for that source until it runs again |
| `--mutate`: what a tool left cannot be gathered into a report, as with a mutmut before 3.9, one whose `mutants_dir` setting moves its folder, results cut short by a kill, a Stryker that ends well with no report where it writes one by default, or a cargo-mutants that finds nothing to mutate | Say why, and what to do about it; remove the report before it, and say so; no second lamps for that source until it runs again |
| `--mutate`: the report cannot be read, is of a run kept to a part of the mutants, of one that did not reach its end or whose build or tests fail with no mutant in the code, or is of a version `umlv` does not read | Warn; say which; no second lamps for that source |
| `--mutate`: the tool tried mutants it could not judge, or left some untried | Say how many of each; they count neither way |
| `--mutate`: a source's language has no mutation tool yet | Say so; its second lamps stay unlit, or the page has none when no source has a report |
| A source file has changed since the mutation tool ran | Warn, naming up to three such files and counting the rest; leave the mutants of their functions out, and what has one of those functions without a second lamp |
| `umlv` is stopped while the mutation tool runs | As for the tests: the tool is left ten seconds to end, and its report from before stays as it was |

## Testing

Red/green TDD throughout. Each language package tests its scanner against a
small sample repo, and its report reader against a report in the tool's
format: a real Go profile from the sample repo, the lcov report Node's
runner wrote for a sample project (a test runs Node again and checks that
the fresh report covers the same functions), and coverage.py and istanbul files written
by hand until real ones are captured. The Go package also has the reports gremlins
wrote of its sample repo, from the module's folder and from a folder below it, the Python package the `.meta` files mutmut wrote of its own and the report `umlv` gathered of them, the TypeScript package the report Stryker wrote of its own, and the Rust package the outcomes cargo-mutants wrote of its own and of a package below the root of a workspace. (The Rust sample is there to be read and is not built as it is: for that run it was given serde's derive feature and a stand-in for tauri's `command` attribute, and the tests in its `tests/shop.rs`.) All live in the package's own `testdata/`.
CRAP, stats and grading are table-driven, including the coverage edge
cases. The page's `model.js` and `render.js` run under
`node --test web/*.test.js` against the page data a Go test writes; the
glob, because Node 22 does not take a folder there. `app.js` runs there too,
against a stand-in for the few parts of the browser it touches, so its
clicks, keys and drags are tested without one. One test pins every drawing of
the two sample pages to a file of the text they give, so any change to what
the page draws shows up as a diff;
`UPDATE_GOLDEN=1 node --test web/golden.test.js` writes the file again.
Those tests are what `umlv --metrics` runs to grade the page's code in the
self-check.
`--mutate` is tested end to end with a stand-in for gremlins, for mutmut
or for cargo-mutants, put first on `PATH`, or for Stryker's program among
the sample repo's packages, which writes what the real tool was captured
writing, so the
tests need no mutation tool installed; the real ones were run by hand
against the sample repos.
`--serve` is tested whole: a test starts it on a free port against a copy
of a sample repo, reads the event stream as a page would, changes files and
waits for the scans, and stops it in the middle of one; the page's side runs
against a stand-in `EventSource`.
An end-to-end test scans each sample repo and checks that the HTML carries
its data. The tutorial's example, `examples/bakery`, is a Go module of its
own, so the self-check skips it, and a test pins its lamps so the tutorial's
words and screenshots stay true. The look is checked by eye from a browser screenshot of a real
repo, once in colour and once in greyscale.

## Later

| Feature | Notes |
|---|---|
| Surviving mutants on the card | Which mutants survived in a function and what each changed, where today the card only counts them |
| Mutating only what changed | A mutation run over the files changed since the last one, for big repos where a whole run takes too long |
| The tests as part of what a run saw | Keep what the test files held as well as the code's, for both lamps, and leave unlit what a changed test could have measured otherwise; and have the page say when a report came from elsewhere and nothing can be told (`staleKnown` is in `data.json` only) |
