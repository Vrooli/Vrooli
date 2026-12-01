package storymodule

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestArgReadsNamesWhatTheSpecimenTakesFromArgs(t *testing.T) {
	for name, test := range map[string]struct {
		source string
		names  []string
		all    bool
	}{
		"member access":         {`export function Default({ args }) { return <Card title={args.title}>{args?.body}</Card>; }`, []string{"body", "title"}, false},
		"index access":          {`export function Default({ args }) { return <p>{args["long title"]}</p>; }`, []string{"long title"}, false},
		"destructured":          {`export function Default({ args }) { const { title, count = 2 } = args; return <p>{title}{count}</p>; }`, []string{"count", "title"}, false},
		"nested in the param":   {`export function Default({ args: { title, tone } }) { return <p>{title}{tone}</p>; }`, []string{"title", "tone"}, false},
		"reads nothing":         {`export function Default() { return <Card title="Fixed" />; }`, nil, false},
		"takes args but unused": {`export function Default({ args, environment }) { return <Card dir={environment.dir} />; }`, nil, false},
		"spread whole":          {`export function Default({ args }) { return <Card {...args} />; }`, nil, true},
		"passed on whole":       {`export function Default({ args }) { return <Inner args={args} />; }`, nil, true},
		"rest element":          {`export function Default({ args }) { const { title, ...rest } = args; return <Card title={title} {...rest} />; }`, []string{"title"}, true},
		"through a helper":      {"export function Default({ args }) { return <Helper title={args.title} />; }\nfunction Helper({ title }) { return <p>{args.extra}{title}</p>; }", []string{"extra", "title"}, false},
	} {
		names, all := Parse(test.source).ArgReads("Default")
		got := make([]string, 0, len(names))
		for n := range names {
			got = append(got, n)
		}
		sort.Strings(got)
		if len(got) == 0 {
			got = nil
		}
		if !reflect.DeepEqual(got, test.names) || all != test.all {
			t.Errorf("%s: reads %v (all=%v), want %v (all=%v)", name, got, all, test.names, test.all)
		}
	}
}

func TestReachableSourceFollowsEveryDeclarationTheExportNames(t *testing.T) {
	module := Parse(`export function Default() { return <Helper />; }
function Helper() { return <Leaf />; }
function Leaf() { return <p />; }
function Unused() { return <i />; }
`)
	reached := module.ReachableSource("Default")
	for _, want := range []string{"Helper", "Leaf"} {
		if !strings.Contains(reached, "function "+want) {
			t.Errorf("reachable source misses %s: %q", want, reached)
		}
	}
	if strings.Contains(reached, "Unused") {
		t.Errorf("reachable source includes a declaration nothing reaches: %q", reached)
	}
	if !module.Declared("Unused") || module.Declared("Missing") {
		t.Error("Declared reports top-level declarations only")
	}
}

func TestBodyIdentityIgnoresNamesAliasesCommentsAndWhitespace(t *testing.T) {
	module := Parse(`export function One() { return <Card title="x" />; }
// a comment
export function Two() {
  return (<Card title="x" />);
}
export const Three = One;
export function Four() { return <Card title="y" />; }
`)
	one := module.BodyIdentity("One")
	if one == "" || one != module.BodyIdentity("Two") || one != module.BodyIdentity("Three") {
		t.Errorf("same code under another name, alias or layout has one identity: %q %q %q", one, module.BodyIdentity("Two"), module.BodyIdentity("Three"))
	}
	if one == module.BodyIdentity("Four") {
		t.Error("different code must not share an identity")
	}
	if module.BodyIdentity("Imported") != "" {
		t.Error("an export the file does not declare has no body identity")
	}
}

func TestChromeHelperAroundNeedsRealChromeContent(t *testing.T) {
	scene := Parse(`export function Default() { return <Showcase><Card /></Showcase>; }
function Showcase({ children }) { return <section><h2>Title</h2>{children}</section>; }
`)
	if helper := scene.ChromeHelperAround("Default"); helper != "Showcase" {
		t.Errorf("a helper that renders a heading is chrome, got %q", helper)
	}
	forwarding := Parse(`export function Default() { return <Live />; }
function Live() { return <Card />; }
`)
	if helper := forwarding.ChromeHelperAround("Default"); helper != "" {
		t.Errorf("a helper that only forwards to the component is not chrome, got %q", helper)
	}
	imported := Parse(`import { PreviewShowcase } from "./harness";
export function Default() { return <PreviewShowcase />; }
`)
	if helper := imported.ChromeHelperAround("Default"); helper != "PreviewShowcase" {
		t.Errorf("an imported chrome helper counts as declared, got %q", helper)
	}
}
