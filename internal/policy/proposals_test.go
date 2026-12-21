package policy

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func load(t *testing.T, text string) (Policy, error) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".umlv"), 0o755)
	if err := os.WriteFile(filepath.Join(root, File), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	p, _, err := Load(root)
	return p, err
}

func TestLoadReadsProposalsWithTheirGroupsAndWhatTheyOmit(t *testing.T) {
	p, err := load(t, `
[[proposals]]
name = "Shop as one component"
omit = ["report"]
[proposals.groups]
shop = ["orders", "menu"]
"shop/pricing" = ["money"]

[[proposals]]
name = "Nothing moved"
`)
	if err != nil {
		t.Fatal(err)
	}
	want := []Proposal{
		{Name: "Shop as one component", Omit: []string{"report"},
			Groups: Groups{"shop": {"orders", "menu"}, "shop/pricing": {"money"}}},
		{Name: "Nothing moved"},
	}
	if !reflect.DeepEqual(p.Proposals, want) {
		t.Fatalf("proposals = %+v", p.Proposals)
	}
}

func TestLoadRejectsAProposalItCouldNotShow(t *testing.T) {
	for text, want := range map[string]string{
		"[[proposals]]\nomit = []\n":       `each of proposals needs a name with a letter or a digit in it; one is named ""`,
		"[[proposals]]\nname = \" !? \"\n": `each of proposals needs a name with a letter or a digit in it; one is named " !? "`,
		"[[proposals]]\nname = \"Shop core\"\n[[proposals]]\nname = \"shop  CORE!\"\n":             `the proposals "Shop core" and "shop  CORE!" would share a link, "shop-core"`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\" \" = [\"a\"]\n":                       `proposal "P": " " is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"shop \" = [\"a\"]\n":                   `"shop " is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"a/ b\" = [\"a\"]\n":                    `"a/ b" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"\" = [\"a\"]\n":                        `proposal "P": "" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"/\" = [\"a\"]\n":                       `proposal "P": "/" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"a//b\" = [\"a\"]\n":                    `"a//b" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"../x\" = [\"a\"]\n":                    `"../x" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"a/./b\" = [\"a\"]\n":                   `"a/./b" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\nb = [\"./orders/\"]\na = [\"orders\"]\n": `proposal "P": "./orders/" is in two groups, a and b; a folder or module goes in one`,
		"[[proposals]]\nname = \"P\"\ngroups = [\"orders\"]\n":                                     "groups must be a table of places",
		"[[proposals]]\nname = \"P\"\ngroups = \"orders\"\n":                                       "groups must be a table of places",
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\na = \"orders\"\n":                        `the group "a" is not a list of names; a key written below [proposals.groups] is one of its groups`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\na = [\"b\", 3]\n":                        `the group "a" is not a list of names`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups.a]\nb = [\"c\"]\n":                         `the group "a" is not a list of names`,
		// a key of the policy's own, written where the groups have not ended, is not taken for a group
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\nshop = [\"a\"]\nomit = [\"report\"]\n":    `proposal "P": no group can be called "omit": a key written below [proposals.groups] is one of its groups, so the proposal's own name and omit go above that line, and the policy's own keys above the first [[proposals]]`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\nshop = [\"a\"]\nlibraries = [\"toml\"]\n": `no group can be called "libraries"`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"/omit/\" = [\"a\"]\n":                   `no group can be called "omit"`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\nshop = [\"a\"]\nlevels = [[\"a\"]]\n":     `the group "levels" is not a list of names`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\nshop = [\"a\"]\neditor = \"cursor\"\n":    `the group "editor" is not a list of names`,
		"[[proposals]]\nname = \"P\"\ngroup = {a = [\"b\"]}\n":                                      `unknown key "proposals.group"`,
	} {
		if _, err := load(t, text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q:\n  err = %v\n  want %q in it", text, err, want)
		}
	}
	// twice in one group is said once too often, not wrongly; and so is one group written two ways
	for _, text := range []string{
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\na = [\"orders\", \"orders/\"]\n",
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\na = [\"orders\"]\n\"/a/\" = [\"orders\"]\n",
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\na = [\"\", \"/\"]\n",
		// a folder called omit can still be a place further down, and a thing to move
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"shop/omit\" = [\"omit\", \"libraries\"]\n",
	} {
		if _, err := load(t, text); err != nil {
			t.Errorf("%q: err = %v", text, err)
		}
	}
}

func TestAProposalsNameIsCarriedInALinkByItsLettersAndDigits(t *testing.T) {
	for name, want := range map[string]string{
		"Shop as one component": "shop-as-one-component",
		"  A&B -- c ":           "a-b-c",
		"提案 2":                  "提案-2",
		"v1.2":                  "v1-2",
		"!!!":                   "",
		"":                      "",
	} {
		if got := slug(name); got != want {
			t.Errorf("slug(%q) = %q, want %q", name, got, want)
		}
	}
}

func shop() facts.Scan {
	at := func(place string) facts.Module {
		return facts.Module{ID: "shop/" + place, Path: place, Name: filepath.Base(place), Dir: place}
	}
	return facts.Scan{Modules: []facts.Module{
		at("cmd/shop"), at("menu"), at("money"), at("orders"), at("orders/store"), at("orders/storefront"), at("report"),
	}}
}

func TestRegroupedPutsWhatAGroupNamesUnderItAndLeavesTheRestWhereItIs(t *testing.T) {
	scan := shop()
	before := shop()
	p := Policy{Proposals: []Proposal{
		{Name: "Shop as one", Omit: []string{"cmd"}, Groups: map[string][]string{
			"shop":          {"orders", "./menu/"},
			"shop/pricing/": {"money"},
			"tools":         {"orders/store", "cmd/shop"}, // the closest name wins: this module leaves the folder that shop takes
		}},
		{Name: "As it is"},
	}}
	got, groupings := p.Regrouped(scan)
	want := []facts.Regrouping{
		{ID: "shop-as-one", Name: "Shop as one", Omit: map[string]bool{"shop/cmd/shop": true}, Places: map[string]string{
			"shop/menu": "shop/menu", "shop/money": "shop/pricing/money", "shop/orders": "shop/orders",
			"shop/orders/store": "tools/store", "shop/orders/storefront": "shop/orders/storefront",
		}},
		{ID: "as-it-is", Name: "As it is", Omit: map[string]bool{}, Places: map[string]string{}},
	}
	if !reflect.DeepEqual(groupings, want) {
		t.Fatalf("regroupings\n got %+v\nwant %+v", groupings, want)
	}
	if !reflect.DeepEqual(got, before) || !reflect.DeepEqual(scan, before) {
		t.Fatalf("the scan was changed: %+v", got)
	}
	// with no proposals there is nothing to resolve
	if _, none := (Policy{}).Regrouped(scan); none != nil {
		t.Fatalf("no proposals: %v", none)
	}
}

func TestRegroupedNotesNamesThatMatchNothing(t *testing.T) {
	scan := shop()
	scan.Notes = []string{"from the scanner"}
	p := Policy{Proposals: []Proposal{{Name: "P", Omit: []string{"reprot", "report"}, Groups: map[string][]string{
		"b": {"ordres", "menu"},
		"a": {"shop/money"}, // a path in the repo is not what the page calls it
		"c": {"report"},     // a name whose module the proposal leaves out is still a name that matches
		"d": {"cmd/shop"},
		"e": {"cmd"}, // and so is one whose every module goes by a closer name
	}}}}
	got, _ := p.Regrouped(scan)
	want := []string{"from the scanner",
		`Nothing matches "reprot" under omit of proposal "P" in .umlv/policy.toml.`,
		`Nothing matches "shop/money" in proposal "P" in .umlv/policy.toml.`,
		`Nothing matches "ordres" in proposal "P" in .umlv/policy.toml.`}
	if !reflect.DeepEqual(got.Notes, want) {
		t.Fatalf("notes = %q", got.Notes)
	}
	if len(scan.Notes) != 1 {
		t.Fatalf("the scan's own notes were changed: %q", scan.Notes)
	}
}

func TestRegroupedLeavesOutAProposalThatPutsTwoModulesInOnePlace(t *testing.T) {
	at := func(id, place string) facts.Module {
		return facts.Module{ID: id, Path: place, Name: filepath.Base(place)}
	}
	scan := facts.Scan{Modules: []facts.Module{at("a", "a/util"), at("b", "b/util"), at("core", "shared/core")}}
	for name, c := range map[string]struct {
		groups map[string][]string
		omit   []string
		want   string
	}{
		"two moved to one place":          {map[string][]string{"shared": {"a/util", "b/util"}}, nil, `a/util and b/util would both be at shared/util`},
		"one moved onto one that stayed":  {map[string][]string{"b": {"a/util"}}, nil, `a/util and b/util would both be at b/util`},
		"one moved onto one further down": {map[string][]string{"a": {"b/util"}}, nil, `a/util and b/util would both be at a/util`},
		// one of the two left out, or moved elsewhere, and there is room
		"one of them left out":                {map[string][]string{"shared": {"a/util", "b/util"}}, []string{"b"}, ""},
		"one moved to where one left out was": {map[string][]string{"b": {"a/util"}}, []string{"b/util"}, ""},
		"each in its own group":               {map[string][]string{"shared": {"a/util"}, "shared/b": {"b/util"}}, nil, ""},
		"a move to where it was":              {map[string][]string{"a": {"a/util"}, "shared": {"shared/core"}}, nil, ""},
		"nothing moved":                       {nil, nil, ""},
	} {
		p := Policy{Proposals: []Proposal{{Name: "P", Groups: c.groups, Omit: c.omit}, {Name: "Another"}}}
		after, got := p.Regrouped(scan)
		if c.want == "" {
			if len(got) != 2 || len(after.Notes) != 0 {
				t.Errorf("%s: %+v, notes %q; want both proposals and no note", name, got, after.Notes)
			}
			continue
		}
		// the proposal is left out and said to be; the one after it is not held up
		note := `Proposal "P" in .umlv/policy.toml is not shown: ` + c.want + "; put them in different groups, or leave one out."
		if len(got) != 1 || got[0].Name != "Another" || !reflect.DeepEqual(after.Notes, []string{note}) {
			t.Errorf("%s: %+v\n  notes %q\n   want %q", name, got, after.Notes, note)
		}
	}
	// a move to where the module already is moves nothing
	_, got := Policy{Proposals: []Proposal{{Name: "P", Groups: map[string][]string{"a": {"a/util"}}}}}.Regrouped(scan)
	if len(got[0].Places) != 0 {
		t.Fatalf("places = %v", got[0].Places)
	}
	// a name that matched nothing is still said of a proposal that is left out
	after, _ := Policy{Proposals: []Proposal{{Name: "P", Groups: map[string][]string{"shared": {"a/util", "b/util", "nowhere"}}}}}.Regrouped(scan)
	if len(after.Notes) != 2 || !strings.Contains(after.Notes[0], `Nothing matches "nowhere"`) || !strings.Contains(after.Notes[1], "is not shown") {
		t.Errorf("notes = %q", after.Notes)
	}
	// two that came on one place are told of as any two are, moved or not: a scan leaves none
	// there, and a page with one drawn over the other is not a proposal to show
	twins := facts.Scan{Modules: []facts.Module{at("one", "shop"), at("two", "shop")}}
	after, got = Policy{Proposals: []Proposal{{Name: "P"}}}.Regrouped(twins)
	if len(got) != 0 || len(after.Notes) != 1 || !strings.Contains(after.Notes[0], "shop and shop would both be at shop") {
		t.Errorf("of two on one place: %+v, notes %q", got, after.Notes)
	}
}

func TestRegroupedLeavesOutAProposalThatMakesAFolderOfTheTopModulesName(t *testing.T) {
	// the top module has no path and goes by its name. A group of that name is a folder the top
	// module is not in, and the page would draw the top module as that folder's own.
	// It is not the first module of every scan: a scanner that tells modules in the order of their
	// files has the top module's file among the others.
	scan := facts.Scan{Modules: []facts.Module{{ID: "m/cart", Path: "cart", Name: "cart"}, {ID: "m", Name: "shop"}, {ID: "m/till", Path: "till", Name: "till"}}}
	note := `Proposal "P" in .umlv/policy.toml is not shown: shop is the repo's top module, and would be drawn as the folder shop the proposal has; give the group another name, or put the top module in a group.`
	for name, c := range map[string]struct {
		groups map[string][]string
		omit   []string
		shown  bool
	}{
		"a group of its name":              {map[string][]string{"shop": {"cart"}}, nil, false},
		"a group in one of its name":       {map[string][]string{"shop/back": {"cart"}}, nil, false},
		"with the top module in a group":   {map[string][]string{"shop": {"cart"}, "front": {"shop"}}, nil, true},
		"with the top module in the group": {map[string][]string{"shop": {"cart", "shop"}}, nil, true},
		"with the top module left out":     {map[string][]string{"shop": {"cart"}}, []string{"shop"}, true},
		"a group of another name":          {map[string][]string{"shopping": {"cart"}}, nil, true},
		"a group of its name further down": {map[string][]string{"all/shop": {"cart"}}, nil, true},
	} {
		after, got := Policy{Proposals: []Proposal{{Name: "P", Groups: c.groups, Omit: c.omit}}}.Regrouped(scan)
		if c.shown && (len(got) != 1 || len(after.Notes) != 0) {
			t.Errorf("%s: %+v, notes %q; want the proposal and no note", name, got, after.Notes)
		}
		if !c.shown && (len(got) != 0 || !reflect.DeepEqual(after.Notes, []string{note})) {
			t.Errorf("%s: %+v, notes %q; want it left out and said to be", name, got, after.Notes)
		}
	}
}

func TestTheDefaultPolicyShowsHowToWriteAProposalButHasNone(t *testing.T) {
	root := t.TempDir()
	if err := Write(root, Policy{Editor: "vscode"}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(root, File))
	example := "# [[proposals]]\n# name = \"Shop as one component\"\n# omit = [\"report\"]\n# [proposals.groups]\n# shop = [\"orders\", \"menu\"]\n# \"shop/pricing\" = [\"money\"]\n"
	if !strings.HasSuffix(string(text), example) {
		t.Fatalf("written policy:\n%s", text)
	}
	if p, _, err := Load(root); err != nil || p.Proposals != nil {
		t.Fatalf("proposals = %v, err = %v", p.Proposals, err)
	}
	// the example, with its comment marks taken off, is a proposal umlv reads
	p, err := load(t, strings.ReplaceAll(example, "# ", ""))
	if err != nil || len(p.Proposals) != 1 || len(p.Proposals[0].Groups) != 2 {
		t.Fatalf("the example: %+v, err = %v", p.Proposals, err)
	}
}
