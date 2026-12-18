package gates

import (
	"strings"
	"testing"
)

// A specimen story's args reach the component only through the specimen: an arg
// it never reads draws nothing, so it cannot keep two stories on one specimen distinct.
func TestStoryArgsOfASpecimenMustBeReadBySpecimen(t *testing.T) {
	root := t.TempDir()
	stories := storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"title":"Plans"},"composition":{"specimen":{"module":"./story.tsx","export":"Default"}},"expect":[{"kind":"text","value":"Plans"}]},
		{"id":"junk","name":"Junk","role":"boundary","args":{"title":"Plans","zzz":1},"composition":{"specimen":{"module":"./story.tsx","export":"Default"}},"expect":[{"kind":"text","value":"Plans"}]},
		{"id":"spread","name":"Spread","role":"boundary","args":{"title":"Other","qqq":1},"composition":{"specimen":{"module":"./story.tsx","export":"Spread"}},"expect":[{"kind":"text","value":"Other"}]}`)
	writeStoryAsset(t, root, "Card", map[string]string{
		"story.json": stories,
		"Card.tsx":   `type CardProps = { title?: string }; export function Card(props: CardProps) { return <p>{props.title}</p>; }`,
		"story.tsx":  "import { Card } from \"./Card\";\nexport function Default({ args }) { return <Card title={args.title} />; }\nexport function Spread({ args }) { return <Card {...args} />; }\n",
	})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var unknown []string
	for _, finding := range append(result.Findings, result.InformationalFindings...) {
		if finding.Code == "catalog.story_arg_unknown" {
			unknown = append(unknown, finding.Message)
		}
	}
	if len(unknown) != 1 || !strings.Contains(unknown[0], `arg "zzz"`) || !strings.Contains(unknown[0], `specimen "Default"`) {
		t.Fatalf("want exactly the junk arg zzz reported against specimen Default (a spread specimen reads everything), got %v", unknown)
	}
}
