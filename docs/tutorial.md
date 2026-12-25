# Reading the page

This walks through one small example, a pretend bakery app in
[`examples/bakery`](../examples/bakery), so you know what you're looking at the first time umlv
opens on your own code. It takes about five minutes.

## Boxes and folders

Run `umlv examples/bakery` and you get this:

![The bakery's top level, before any tests have run](tutorial/unmeasured.png)

A box is either a folder or a module. In Go, a module is a package; in TypeScript, Python or Rust it's just a file. 
`report`, `menu` and `money` are modules.

Boxes that are folders have names that end in `/ ›`, like `orders/ ›`, is a folder. These are
just placeholders for everything inside of it so that the page doesn't immediately overwhelm you
with a wall of boxes. You can double-click the box to navigate into the folder.

A `›` with no `/` before it, as on `report ›`, marks a module that opens too. The Arrows section
below says what is inside.

The "lamps" in this diagram are dark; this just means that umlv hasn't run any tests yet (more on 
this later in the Lamps section).

## Arrows

An arrow from A to B means A imports B, so A depends on B. `report → money` means the report code
uses the money code. An arrow between two folder boxes means some module in the first folder
imports some module in the second folder. Hover over it to see which modules those are.

In terms of page orientation, dependencies are placed below the code that uses them so you should
read from top to bottom. `cmd/`, where the program starts, is at the top, and `money`, which 
everything uses, is at the bottom. An arrow pointing upward is noteworthy because it usually
means that there's a circular dependency.

The bakery has none, but in other repos some arrows end in a hollow triangle. That is UML's sign
for "is a": a class or type at the arrow's tail extends or implements one at its head. Hover over
the arrow, or open either card, to see which.

A Go package that declares types has a `›` after its name too, like `menu ›`, and opens one level
further: a box for each type in the package and one for the functions that belong to no type, with
arrows for which type names which. Open it as you open a folder. Each type has a lamp of its own,
graded on its methods.

The dashed oval is a library from outside the repo, here the TOML parser `menu` uses to read the
menu file. The standard library isn't drawn, and you can pick which outside libraries appear in
`.umlv/policy.toml`.

## Lamps

When you run `umlv --metrics examples/bakery`. umlv runs the project's own tests with coverage turned
on, then scores the code. Later runs reuse that report, so you only need `--metrics` again when
you want fresh numbers. The header shows when the code was scanned and when coverage was last
measured, so you can tell when the lamps are out of date.

![The same view after umlv --metrics, with the lamps lit](tutorial/measured.png)

Green is low risk, amber is medium and red is high. Red lamps also have a light ring, so you can
tell them apart without relying on colour.

Each function gets "CRAP" score. "CRAP" is calculated from two things: how complicated the function 
is, and how much of it the tests actually cover. The formula is in the [design doc](design/architecture.md#metrics).

In the bakery example:

- `main` has 2 paths through it and no tests. It scores 6, green. Simple code is low risk even
  without tests.
- `Discount` in `orders/checkout` has 10 paths, and the tests run 92% of it. It scores 10.1,
  amber. Tests can't bring a score below the number of paths, so the only way to green is to
  split the function up.
- `Daily` in `report` has 16 paths and no tests at all. It scores 272, red.

A module's lamp comes from its functions' scores: their average plus how spread out they are, so
one bad function can't hide behind the average. The module is green if that comes to 8 or less,
amber up to 12, and red above 12 (these cut-offs are a matter of opinion, carried over from
unclebob's uml-viewer). `report` has a small tested `Takings` function that scores 2 but the module 
is red anyway because of `Daily`.

A folder's lamp takes every function inside it together and grades them the same way. `orders/`
is green: its four functions come to 7.6, even though `checkout` on its own is amber. This way one
small risky module doesn't turn a big folder red, and the top-level lamps show where most of the
risk actually is. So that hotspots can't hide, a folder's card names its worst module, and if a
red module sits inside a folder that isn't red, the box's second line says so (`· 1 red`).

![The orders folder's card, naming checkout as its worst module](tutorial/orders-card.png)

If a lamp stays dark after `--metrics`, the coverage report didn't include that code, probably because
there aren't any tests that load it. Or a file was saved while the tests ran: the terminal says so
when it happens, and running `umlv --metrics` again measures it.

## The second lamp

Coverage tells you which code the tests run. It doesn't tell you whether the tests would notice
that code going wrong: a test that calls a function and checks nothing still covers it. Mutation
testing finds out. A mutation tool makes one small change to the code (a `<` becomes `<=`, a `-`
becomes `+`), runs the tests, and sees whether any of them fails. Each change is called a mutant.
If a test fails, the mutant was killed, which is what you want. If every test still passes, it
survived: the tests don't check that line closely enough.

`umlv --mutate examples/bakery` runs the mutation tool and gives every box a second lamp, a square
one beside the round one. For Go the tool is [gremlins](https://github.com/go-gremlins/gremlins),
which you install once with `go install github.com/go-gremlins/gremlins/cmd/gremlins@latest`. For
Python it is [mutmut](https://github.com/boxed/mutmut) (`pip install mutmut`, version 3.9 or
later), which keeps its work in a `mutants/` folder in your repo: add that to `.gitignore`.
For TypeScript and JavaScript it is [Stryker](https://stryker-mutator.io), which you set up in
the repo with `npm init stryker@latest` (version 7 or later); it writes a report of its own in
`reports/mutation/`, and a run that is stopped leaves copies of the code in `.stryker-tmp/`: both
belong in `.gitignore` too. For Rust it is [cargo-mutants](https://mutants.rs)
(`cargo install --locked cargo-mutants`, version 26 or later), which leaves nothing in your repo.
Expect `--mutate` to take much longer than
`--metrics`, because the tests run again for every mutant: a few seconds for the bakery, but
minutes or hours for a big repo. The result is kept like the coverage report, so later runs reuse
it until you ask again.

![The orders folder with both lamps lit, and checkout's card](tutorial/mutants.png)

The square lamp is green when the tests kill at least 80% of a module's mutants, amber from 60%,
and red below that. A mutant in code that no test runs counts as not killed. (These cut-offs are
a matter of opinion too: they are the defaults of Stryker, another mutation tool.)

In the bakery example:

- `Pay` in `orders/checkout` is fully covered and scores 1, as low as the first lamp goes. But
  change the `-` in its `c.Total() - d` to a `+` and every test still passes, because the one test
  that calls `Pay` uses no discount code. Only the second lamp shows that: `Pay` has 0 of 1
  mutants killed, and `checkout` is amber with 5 of 7.
- `report` is red on both lamps. `Daily` has 29 mutants and no test runs any of them.
- `main` in `cmd/bakery` is green on the first lamp, because it is simple, and red on the second,
  because nothing tests it.

A card spells the second lamp out ("Mutants: amber (5 of 7 mutants killed, 71%; …)") and its
`killed` column gives each function's share. A folder takes the mutants of everything inside it
together, as it does for the first lamp: `orders/` is green with 11 of 13.

The two lamps are measured separately. You can pass `--metrics` and `--mutate` together or on
different days, and each lamp shows what its own last run found. If you edit a code file after
`umlv` has run them, both of its lamps go dark, and each comes back when its own kind of run
happens again. Editing a test doesn't do that: the lamps keep what the last run found, so run
`--mutate` again after you change tests. If you never run `--mutate`, the page has only the
round lamps.

## The numbers on a box

The small numbers at the corners of a box count the boxes it's connected to. The number on top
counts the boxes that use it. The number underneath counts the boxes it uses. The key in the
header calls these partners.

These numbers belong to the box, not to the arrows that can sometimes be placed next to them.
In the screenshot above, `cmd/` has a 3 underneath because it uses three boxes: `report`, `orders/` 
and `menu`. The 1 above `report` is a separate count: one box, `cmd/`, uses `report`.

Inside a folder you'll also see a `+`. Here's `orders/` opened up:

![Inside the orders folder](tutorial/orders.png)

![How to read the numbers around a box](tutorial/anatomy.svg)

`cart` has `1+2` on top: one box in this folder uses it (`checkout`), and so do two boxes outside
the folder (`report` and `cmd/`). Underneath, `+2` means it uses two boxes outside, `menu` and
`money`, and none in here. Hover over any number to see the boxes it's counting.

## Clicking a box

Click `report` and a card opens on the right:

![report selected, with its card open](tutorial/card.png)

The card starts with the module's grade and the number behind it (μ + σ is the average plus the
spread). Below that it lists each function with its score (`crap`), its complexity (`cc`, roughly
the number of paths) and how much of it the tests run (`cov`). A `+` before a name means other
modules can call it, as with both of `report`'s functions; a `−` means only its own module can.
The card shows why `report` is red: `Daily` has 16 paths and no test touches it. The path under
the name and each function name open the code in VS Code, or in whichever editor you set in
`.umlv/policy.toml`. Under the table, `1 type` and its Open button lead to the package's types,
as the `›` on the box does.

## The dependency rule

If your code is meant to be layered, you can have umlv check it. In `.umlv/policy.toml`, list the
levels from the outside in, the entry points first and the core last:

    levels = [["cmd"], ["report"], ["orders"], ["menu"], ["money"]]

An import may point further in, or stay in its level. One that points back out, say
`orders/checkout` importing `report`, breaks the rule: its arrow turns red and dashed, the legend
counts it, and the cards of the two boxes say so. Hover over a red arrow between folders to see
which imports are the ones at fault. Name the folders as the page does, not by Go import path;
umlv tells you when a name matches nothing, and how many modules no level covers.

## Trying another grouping

Before you move any code, you can see what a different grouping would look like. Say you wonder
whether `orders` and `menu` belong together as one `shop` component, with `money` beside them. Add
a proposal to `.umlv/policy.toml`:

    [[proposals]]
    name = "Shop as one component"
    [proposals.groups]
    shop = ["orders", "menu"]
    "shop/pricing" = ["money"]

Run `umlv` again. The header now offers two diagrams after the word "grouped": "as built" and
"Shop as one component". Click the proposal and the same code is drawn in the proposed folders:
the arrows are merged again, and each new folder gets its own lamp. A dashed frame says that the
code is not grouped this way, so a screenshot cannot be mistaken for the real thing. Nothing in
the repo changes, and "as built" takes you back. A proposal can also leave modules out with a line
`omit = ["report"]` under its `name` (above `[proposals.groups]`, because everything below that line
is a group), and you can keep as many proposals as you like.

## Keeping the page up to date

Running `umlv` again after every change gets old. `umlv --serve examples/bakery` scans, opens the
page at `http://127.0.0.1:8658/` and stays: each time you save a file it scans again, and the page
redraws by itself, in the folder you were in, with the same box selected and the same zoom. The
word `live` in the header says the page is following the code.

The tests are the slow part, so `--serve --metrics` runs them once, at the start (and
`--serve --mutate` the mutation tool, which is slower still). After that the
report is older than whatever you change, and it counts lines by number, so `umlv` does not score
a file you have changed since by it: the functions in that file go unscored, the lamps of its
module and of the folders it is in go out, and the header says `1 file changed since` beside the
time of the coverage. The card of the module lists its functions, with `changed` on the ones that
are waiting. Run `umlv --metrics` in another terminal when you want the lamps back: the page keeps
the last report while the tests run, and takes up the new one by itself when they end. A plain `umlv` treats an old report the same way. `umlv` knows what
changed because it remembers each file as it was when it ran the tests, so let it run them: a
report from a test run of your own is taken as it is. A file that is new or renamed since the
tests ran counts as changed too.

A file you save half typed often cannot be read as code, and then `umlv` does not guess at it:
its functions leave the page, the lamps of its module and of the folders it is in go out, and the
header says `1 file not read`. The terminal and the module's card name the file and the line where
the reading stopped. Mend the file and its functions are back at the next save. After
`umlv --metrics` they come back as changed since the tests, so the lamps stay out until you run
the tests again.

If a scan fails, say because of a typo in the policy, the page keeps the last good picture and says
what went wrong until the next scan works. A tab you leave in the background catches up when you
come back to it. Ctrl-C stops `umlv --serve`. The page is only served to your own machine.

## Getting around

- Click a box to select it. Click empty space to clear it.
- Double-click a folder, or select it and press Enter, to go inside.
- Escape clears the selection. With nothing selected, it takes you up a folder. The names at the
  top left (`bakery orders/`) take you back up too.
- Scroll or drag to pan. To zoom, pinch, or hold Ctrl or ⌘ while you scroll. Press 0 to fit the
  diagram back on screen.
- The `arrows on` button hides the arrows when a view gets busy.
- The header works from the keyboard too. Tab moves through the folder names, the `arrows on`
  button and the names after "grouped"; the one you are on is outlined, and Enter follows it.
  Hold Ctrl or ⌘ as you click a name to open it in a new tab.
- The address bar keeps the folder you're in and the box you've selected, so you can bookmark a
  view or send it to someone.
