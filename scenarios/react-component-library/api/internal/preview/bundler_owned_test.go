package preview

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	esbuild "github.com/evanw/esbuild/pkg/api"
	"github.com/stretchr/testify/require"
)

// renderOwnedBundle renders the bundle's `Story` export to static markup with
// the real React the scenario installs, so the test sees what a browser would
// be given. It skips when React or Node is not installed.
func renderOwnedBundle(t *testing.T, bundle string) string {
	t.Helper()
	nodePath, err := filepath.Abs(filepath.Join("..", "..", "..", "ui", "node_modules"))
	require.NoError(t, err)
	if _, statErr := os.Stat(filepath.Join(nodePath, "react-dom", "server.node.js")); statErr != nil {
		t.Skip("react-dom is not installed under ui/node_modules")
	}
	node, lookErr := exec.LookPath("node")
	if lookErr != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bundle.mjs"), []byte(bundle), 0o600))
	result := esbuild.Build(esbuild.BuildOptions{
		Stdin: &esbuild.StdinOptions{
			Contents: `import { renderToStaticMarkup } from "react-dom/server";
import { createElement } from "react";
import * as bundle from "./bundle.mjs";
const markup = renderToStaticMarkup(createElement(bundle.Story));
const probe = bundle.probe ? bundle.probe(globalThis.__rclOwnedProps) : "";
console.log(markup + (probe ? "\n" + probe : ""));`,
			ResolveDir: dir,
			Loader:     esbuild.LoaderJS,
		},
		Bundle:    true,
		Platform:  esbuild.PlatformNode,
		Format:    esbuild.FormatCommonJS,
		NodePaths: []string{nodePath},
		Define:    map[string]string{"process.env.NODE_ENV": `"development"`},
		Outfile:   filepath.Join(dir, "run.cjs"),
		Write:     true,
		LogLevel:  esbuild.LogLevelSilent,
	})
	require.Empty(t, result.Errors)
	output, runErr := exec.Command(node, filepath.Join(dir, "run.cjs")).CombinedOutput()
	require.NoError(t, runErr, string(output))
	return strings.TrimSpace(string(output))
}

// ownedSubjectTree writes a Card asset (a JSX entry, a helper written with
// createElement, and a story) beside another asset's Other component.
func ownedSubjectTree(t *testing.T) (root string, cardDir string) {
	t.Helper()
	root = t.TempDir()
	cardDir = filepath.Join(root, "components", "Card", "versions", "1.0.0")
	otherDir := filepath.Join(root, "components", "Other", "versions", "1.0.0")
	for dir, files := range map[string]map[string]string{
		cardDir: {
			"Card.tsx": `import React from "react";
import { caption } from "./caption";
import { Other } from "../../../Other/versions/1.0.0/Other";
export function Card({ title }: { title: string }) {
  return <article><h3>{title}</h3>{caption()}{React.createElement("b", null, "bold")}<Other /></article>;
}`,
			"caption.ts": `import { createElement } from "react";
export const caption = () => createElement("i", null, "caption");`,
			"story.tsx": `import { Card } from "./Card";
import { Other } from "../../../Other/versions/1.0.0/Other";
export function Story() {
  return <section data-testid="primitives.card"><h2>Chrome</h2><Other /><Card title="Title" /></section>;
}`,
		},
		otherDir: {"Other.tsx": `export function Other() { return <span>decoration</span>; }`},
	} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		for name, body := range files {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
		}
	}
	return root, cardDir
}

func TestMarkSubjectMarksOnlyTheElementsTheSubjectSourceCreates(t *testing.T) {
	root, cardDir := ownedSubjectTree(t)
	story, err := os.ReadFile(filepath.Join(cardDir, "story.tsx"))
	require.NoError(t, err)
	sourcePath := "components/Card/versions/1.0.0/story.tsx"

	// The probe asks the registry about two elements of another asset's Other
	// component: the one Card renders (the subject delegates to it, so it is the
	// subject, found through its fiber) and the one the story renders itself.
	probe := `
import { Card as SubjectCard } from "./Card";
export const probe = (registry) => {
  const delegated = SubjectCard({ title: "x" }).props.children.find((child) => child && child.type === Other);
  return JSON.stringify({ delegatedRecorded: registry.has(delegated.props), storyRecorded: registry.has((<Other />).props) });
};`
	bundle, _, err := NewEsbuilderWithRoot(root).BuildBundle(context.Background(), string(story)+probe, sourcePath, MarkSubject())
	require.NoError(t, err)
	output := renderOwnedBundle(t, bundle)
	markup, recorded, _ := strings.Cut(output, "\n")
	require.Contains(t, recorded, `"delegatedRecorded":true`)
	require.Contains(t, recorded, `"storyRecorded":false`)

	owned := regexp.MustCompile(`<([a-z0-9]+)[^>]*data-rcl-owned=""`).FindAllStringSubmatch(markup, -1)
	var tags []string
	for _, match := range owned {
		tags = append(tags, match[1])
	}
	require.ElementsMatch(t, []string{"article", "h3", "i", "b"}, tags, "JSX, createElement from a named import and React.createElement are all the component's own; the story's section, its heading and another asset's span are not marked: %s", markup)

	unmarked, _, err := NewEsbuilderWithRoot(root).BuildBundle(context.Background(), string(story), sourcePath)
	require.NoError(t, err)
	require.NotContains(t, renderOwnedBundle(t, unmarked), "data-rcl-owned", "a build that does not ask to mark the subject leaves the page as authored")
}

func TestMarkSubjectMarksTheComponentEntryButNeverTheStory(t *testing.T) {
	root, cardDir := ownedSubjectTree(t)
	component, err := os.ReadFile(filepath.Join(cardDir, "Card.tsx"))
	require.NoError(t, err)
	bundle, _, err := NewEsbuilderWithRoot(root).BuildBundle(context.Background(), string(component)+"\nexport const Story = () => <Card title=\"Entry\" />;", "components/Card/versions/1.0.0/Card.tsx", MarkSubject())
	require.NoError(t, err)
	require.Contains(t, renderOwnedBundle(t, bundle), `<article data-rcl-owned="">`)

	require.True(t, ownedSource(cardDir, filepath.Join(cardDir, "Card.tsx")))
	require.True(t, ownedSource(cardDir, filepath.Join(cardDir, "parts", "Body.tsx")))
	require.False(t, ownedSource(cardDir, filepath.Join(cardDir, "story.tsx")), "the story is authored around the component")
	require.False(t, ownedSource(cardDir, filepath.Join(cardDir, "Card.test.tsx")))
	require.False(t, ownedSource(cardDir, filepath.Join(filepath.Dir(cardDir), "1.0.1", "Card.tsx")), "another version is not this subject")
}
