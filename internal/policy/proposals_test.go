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
		"[[proposals]]\nomit = []\n":       "each of proposals needs a name",
		"[[proposals]]\nname = \" !? \"\n": "each of proposals needs a name",
		"[[proposals]]\nname = \"Shop core\"\n[[proposals]]\nname = \"shop  CORE!\"\n":             `two proposals are named "shop  CORE!"`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"\" = [\"a\"]\n":                        `proposal "P": "" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"/\" = [\"a\"]\n":                       `proposal "P": "/" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"a//b\" = [\"a\"]\n":                    `"a//b" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"../x\" = [\"a\"]\n":                    `"../x" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\n\"a/./b\" = [\"a\"]\n":                   `"a/./b" is no place for a group`,
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\nb = [\"./orders/\"]\na = [\"orders\"]\n": `proposal "P": "./orders/" is in two groups, a and b; a folder or module goes in one`,
		"[[proposals]]\nname = \"P\"\ngroups = [\"orders\"]\n":                                     "groups must be a table of places",
		"[[proposals]]\nname = \"P\"\ngroups = \"orders\"\n":                                       "groups must be a table of places",
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\na = \"orders\"\n":                        "groups must be a table of places",
		"[[proposals]]\nname = \"P\"\n[proposals.groups]\na = [\"b\", 3]\n":                        "groups must be a table of places",
		"[[proposals]]\nname = \"P\"\n[proposals.groups.a]\nb = [\"c\"]\n":                         "groups must be a table of places",
		"[[proposals]]\nname = \"P\"\ngroup = {a = [\"b\"]}\n":                                     `unknown key "proposals.group"`,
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
	got, groupings, err := p.Regrouped(scan)
	if err != nil {
		t.Fatal(err)
	}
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
	if _, none, err := (Policy{}).Regrouped(scan); err != nil || none != nil {
		t.Fatalf("no proposals: %v, %v", none, err)
	}
}

func TestRegroupedNotesNamesThatMatchNothing(t *testing.T) {
	scan := shop()
	scan.Notes = []string{"from the scanner"}
	p := Policy{Proposals: []Proposal{{Name: "P", Omit: []string{"reprot", "report"}, Groups: map[string][]string{
		"b": {"ordres", "menu"},
		"a": {"shop/money"}, // a path in the repo is not what the page calls it
		"c": {"report"},     // a name whose module the proposal leaves out is still a name that matches
	}}}}
	got, _, err := p.Regrouped(scan)
	if err != nil {
		t.Fatal(err)
	}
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

func TestRegroupedRefusesToPutTwoModulesInOnePlace(t *testing.T) {
	at := func(place string) facts.Module {
		return facts.Module{ID: "id:" + place, Path: place, Name: filepath.Base(place)}
	}
	scan := facts.Scan{Modules: []facts.Module{at("a/util"), at("b/util"), at("shared/core"), at("twin"), at("twin")}}
	for name, c := range map[string]struct {
		groups map[string][]string
		omit   []string
		want   string
	}{
		"two moved to one place":          {map[string][]string{"shared": {"a/util", "b/util"}}, nil, `proposal "P": a/util and b/util would both be at shared/util`},
		"one moved onto one that stayed":  {map[string][]string{"shared": {"b/core"}, "b": {"a/util"}}, nil, `a/util and b/util would both be at b/util`},
		"one moved onto one further down": {map[string][]string{"shared": {"x/core"}, "a": {"b/util"}}, nil, `a/util and b/util would both be at a/util`},
		// one of the two left out, or moved elsewhere, and there is room
		"one of them left out":                {map[string][]string{"shared": {"a/util", "b/util"}}, []string{"b"}, ""},
		"one moved to where one left out was": {map[string][]string{"b": {"a/util"}}, []string{"b/util"}, ""},
		"each in its own group":               {map[string][]string{"shared": {"a/util"}, "shared/b": {"b/util"}}, nil, ""},
		"a move to where it was":              {map[string][]string{"a": {"a/util"}, "shared": {"shared/core"}}, nil, ""},
		// two the scan itself has in one place are not the proposal's doing
		"nothing moved": {nil, nil, ""},
	} {
		_, got, err := Policy{Proposals: []Proposal{{Name: "P", Groups: c.groups, Omit: c.omit}}}.Regrouped(scan)
		if c.want == "" {
			if err != nil || len(got) != 1 {
				t.Errorf("%s: %+v, err = %v", name, got, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// a move to where the module already is moves nothing
	_, got, _ := Policy{Proposals: []Proposal{{Name: "P", Groups: map[string][]string{"a": {"a/util"}}}}}.Regrouped(scan)
	if len(got[0].Places) != 0 {
		t.Fatalf("places = %v", got[0].Places)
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
