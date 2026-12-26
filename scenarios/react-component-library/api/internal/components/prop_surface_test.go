package components

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPropFieldStoryDefaultsKeepTheirJSONKinds(t *testing.T) {
	for _, test := range []struct {
		kind     StoryFieldKind
		value    string
		wantJSON string
	}{
		{kind: StoryFieldBoolean, value: "false", wantJSON: "false"},
		{kind: StoryFieldNumber, value: "12", wantJSON: "12"},
		{kind: StoryFieldText, value: "Example", wantJSON: `"Example"`},
	} {
		field := (PropField{Path: "value", Kind: test.kind, Default: test.value}).StoryField()
		require.JSONEq(t, test.wantJSON, string(field.Default))
		var decoded any
		require.NoError(t, json.Unmarshal(field.Default, &decoded))
	}
}

// writeSurfaceAsset lays out `<library>/components/<name>/versions/1.0.0/<name>.tsx`
// with a manifest the library specifier resolver accepts, and returns the
// version directory.
func writeSurfaceAsset(t *testing.T, library, name, source string) string {
	t.Helper()
	assetDir := filepath.Join(library, "components", name)
	versionDir := filepath.Join(assetDir, "versions", "1.0.0")
	require.NoError(t, os.MkdirAll(versionDir, 0o755))
	manifest := `{"libraryId":"react-component-library:` + name + `","assetKind":"component","latest":"1.0.0"}`
	require.NoError(t, os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(manifest), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(versionDir, name+".tsx"), []byte(source), 0o600))
	return versionDir
}

func deriveSurfaces(t *testing.T, sources map[string]string) map[string]PropSurface {
	t.Helper()
	root := t.TempDir()
	library := filepath.Join(root, "scenarios", "react-component-library", "library")
	dirs := make([]string, 0, len(sources))
	names := map[string]string{}
	for name, source := range sources {
		dir := writeSurfaceAsset(t, library, name, source)
		dirs = append(dirs, dir)
		names[dir] = name
	}
	deriver, err := NewPropSurfaceDeriver(root, library)
	require.NoError(t, err)
	byDir, err := deriver.Derive(context.Background(), dirs...)
	require.NoError(t, err)
	surfaces := map[string]PropSurface{}
	for dir, surface := range byDir {
		surfaces[names[dir]] = surface
	}
	return surfaces
}

func fieldKinds(surface PropSurface) map[string]StoryFieldKind {
	kinds := map[string]StoryFieldKind{}
	for _, field := range surface.Fields {
		kinds[field.Path] = field.Kind
	}
	return kinds
}

func TestDeriveSurfacesReadsPropsThroughAliasesIntersectionsGenericsAndImports(t *testing.T) {
	surfaces := deriveSurfaces(t, map[string]string{
		"Base": `import * as React from "react";
export interface BaseProps extends React.HTMLAttributes<HTMLDivElement> {
  /** The tone. @default quiet */
  tone?: "quiet" | "loud";
  title: string;
  onSelect?: (id: string) => void;
}
export function Base(props: BaseProps) { return <div data-tone={props.tone}>{props.title}</div>; }`,
		"Wrapped": `import * as React from "react";
import { Base, type BaseProps } from "@vrooli/react-component-library/Base/1";
export type WrappedProps = Omit<BaseProps, "title"> & { heading: string; count?: number };
export function Wrapped({ heading, ...rest }: WrappedProps) { return <Base title={heading} {...rest} />; }`,
		"Listing": `import * as React from "react";
export interface ListingProps<Item extends { id: string; kind: "a" | "b" }> { items: readonly Item[]; selected?: string | number; }
export function Listing<Item extends { id: string; kind: "a" | "b" }>({ items }: ListingProps<Item>) { return <ul>{items.map((item) => <li key={item.id}>{item.id}</li>)}</ul>; }`,
	})

	base := surfaces["Base"]
	require.Equal(t, PropSurfaceResolved, base.Status)
	require.Equal(t, map[string]StoryFieldKind{"title": StoryFieldText, "tone": StoryFieldEnum}, fieldKinds(base), "DOM attributes, callbacks and className are not own props")
	tone, _ := base.Field("tone")
	require.Equal(t, []string{"quiet", "loud"}, tone.Options)
	require.Equal(t, "quiet", tone.Default)
	require.Equal(t, "The tone", tone.Label)

	wrapped := surfaces["Wrapped"]
	require.Equal(t, PropSurfaceResolved, wrapped.Status)
	require.Equal(t, map[string]StoryFieldKind{"count": StoryFieldNumber, "heading": StoryFieldText, "tone": StoryFieldEnum}, fieldKinds(wrapped),
		"Omit<> and & resolve through a props type imported from another library asset")

	listing := surfaces["Listing"]
	require.Equal(t, PropSurfaceResolved, listing.Status)
	items, _ := listing.Field("items")
	require.Equal(t, StoryFieldArray, items.Kind)
	require.NotNil(t, items.Item)
	require.Equal(t, StoryFieldKind("object"), items.Item.Kind, "a generic element type is read through its constraint")
	kinds := map[string]StoryFieldKind{}
	for _, field := range items.Item.Fields {
		kinds[field.Path] = field.Kind
	}
	require.Equal(t, map[string]StoryFieldKind{"id": StoryFieldText, "kind": StoryFieldEnum}, kinds, "nested item props are part of the surface")
	selected, _ := listing.Field("selected")
	require.Equal(t, StoryFieldKind("structured"), selected.Kind, "a mixed primitive union is resolved, not underived")
	require.Empty(t, listing.Underived)
}

func TestDeriveSurfacesFailsClosedWhenPropsCannotBeRead(t *testing.T) {
	surfaces := deriveSurfaces(t, map[string]string{
		"Opaque":   `export function Opaque(props: any) { return <div>{props.label}</div>; }`,
		"Partial":  `import * as React from "react"; import type { Gone } from "./missing"; export function Partial(props: { label: string; data: Gone; rows: Gone[]; json: unknown; blob?: any }) { return <p>{props.label}</p>; }`,
		"Nothing":  `export const helper = 1;`,
		"Crowd":    `export function A() { return null; } export function B() { return null; }`,
		"useThing": `export function useThing(options: { delay?: number }) { return options.delay; }`,
		"Bare":     `export function Bare() { return <p>no props</p>; }`,
	})
	require.Equal(t, PropSurfaceUnderived, surfaces["Opaque"].Status)
	require.True(t, surfaces["Opaque"].Unread())
	require.Equal(t, PropSurfacePartial, surfaces["Partial"].Status)
	paths := []string{}
	for _, prop := range surfaces["Partial"].Underived {
		paths = append(paths, prop.Path)
	}
	require.ElementsMatch(t, []string{"data", "rows[]"}, paths, "an unresolved type is underived; a prop deliberately typed any or unknown is an opaque structured field")
	json, _ := surfaces["Partial"].Field("json")
	require.Equal(t, StoryFieldKind("structured"), json.Kind)
	require.Equal(t, PropSurfaceUnderived, surfaces["Nothing"].Status)
	require.Contains(t, surfaces["Crowd"].Reason, "candidates: A, B", "no export is named for the asset, so the component is not guessed")
	require.Equal(t, PropSurfaceNotComponent, surfaces["useThing"].Status)
	require.Equal(t, PropSurfaceResolved, surfaces["Bare"].Status)
	require.Empty(t, surfaces["Bare"].Fields)
}

func TestDeriveSurfacesFollowsEachPropToWhereItIsRendered(t *testing.T) {
	surfaces := deriveSurfaces(t, map[string]string{
		"Leaf": `import * as React from "react";
export function Leaf({ text, hint }: { text: string; hint?: string }) { return <span title={hint}>{text}</span>; }`,
		"Probe": `import * as React from "react";
import { Leaf } from "@vrooli/react-component-library/Leaf/1";
export interface ProbeProps { label: string; caption?: string; hover?: string; placeholder?: string; rows: string[]; note?: string; aria: string; unused?: string }
export function Probe({ label, caption, hover, placeholder, rows, note, aria }: ProbeProps) {
  const shown = caption ?? "x";
  return <section aria-label={aria}>
    <h1 title={hover}>{label}</h1><em>{shown}</em><input placeholder={placeholder} />
    <Leaf text={note ?? ""} hint={hover} />
    {rows.length > 0 ? <ul>{rows.map((row) => <li key={row}>{row}</li>)}</ul> : null}
  </section>;
}`,
	})
	usage := map[string][]string{}
	for _, field := range surfaces["Probe"].Fields {
		usage[field.Path] = field.Usage
	}
	require.Equal(t, []string{PropUsageChild}, usage["label"])
	require.Equal(t, []string{PropUsageChild}, usage["caption"], "an alias carries the usage of the prop it was made from")
	require.Equal(t, []string{PropUsageAttribute}, usage["hover"], "title never reaches text, here or through the delegate")
	require.Equal(t, []string{PropUsageContentAttribute}, usage["placeholder"])
	require.Equal(t, []string{PropUsageChild}, usage["note"], "handed to a library component, followed to the child that renders it")
	require.Equal(t, []string{PropUsageAttribute}, usage["aria"])
	require.Empty(t, usage["unused"])
	require.ElementsMatch(t, []string{PropUsageChild, PropUsageLogic}, usage["rows"])

	reaches := map[string]bool{}
	for _, field := range surfaces["Probe"].Fields {
		reaches[field.Path] = field.ReachesText()
	}
	require.Equal(t, map[string]bool{"label": true, "caption": true, "hover": false, "placeholder": true, "rows": false, "note": true, "aria": false, "unused": false}, reaches)
	rows, _ := surfaces["Probe"].Field("rows")
	require.True(t, rows.RendersAsList())
}

func TestDeriveSurfacesRereadsADirectoryWhoseSourceChanged(t *testing.T) {
	root := t.TempDir()
	library := filepath.Join(root, "scenarios", "react-component-library", "library")
	dir := writeSurfaceAsset(t, library, "Edit", `export function Edit(props: { a: string }) { return <p>{props.a}</p>; }`)
	deriver, err := NewPropSurfaceDeriver(root, library)
	require.NoError(t, err)
	first, err := deriver.Derive(context.Background(), dir)
	require.NoError(t, err)
	require.Len(t, first[dir].Fields, 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Edit.tsx"), []byte(`export function Edit(props: { a: string; b: boolean }) { return <p>{props.a}</p>; }`), 0o600))
	second, err := deriver.Derive(context.Background(), dir)
	require.NoError(t, err)
	require.Len(t, second[dir].Fields, 2, "a changed source must not be served from the cache")
}

func TestDeriveSurfacesReadsEveryWayAComponentIsDeclared(t *testing.T) {
	surfaces := deriveSurfaces(t, map[string]string{
		"Memoed": `import * as React from "react";
type P = { tone?: "quiet" | "loud"; title: string };
export const Memoed = React.memo(function Memoed({ tone, title }: P) { return <b data-tone={tone}>{title}</b>; });`,
		"Forwarded": `import * as React from "react";
type P = React.ButtonHTMLAttributes<HTMLButtonElement> & { tone?: "quiet" | "loud" };
export const Forwarded = React.forwardRef<HTMLButtonElement, P>(({ tone, ...rest }, ref) => <button ref={ref} data-tone={tone} {...rest} />);`,
		"Functional": `import * as React from "react";
type P = { tone?: "quiet" | "loud"; title: string };
export const Functional: React.FC<P> = ({ tone, title }) => <b data-tone={tone}>{title}</b>;`,
		"DefaultArrow": `import * as React from "react";
type P = { tone?: "quiet" | "loud" };
const DefaultArrow = ({ tone }: P) => <b data-tone={tone} />;
export default DefaultArrow;`,
		"Polymorphic": `import * as React from "react";
type P<T extends React.ElementType> = { as?: T; tone?: "quiet" | "loud" } & Omit<React.ComponentPropsWithoutRef<T>, "as" | "tone">;
export function Polymorphic<T extends React.ElementType = "div">({ as, tone, ...rest }: P<T>) { const Tag: React.ElementType = as ?? "div"; return <Tag data-tone={tone} {...rest} />; }`,
		"Derived": `import * as React from "react";
import { Memoed } from "@vrooli/react-component-library/Memoed/1";
type P = React.ComponentProps<typeof Memoed> & { extra?: boolean };
export function Derived(props: P) { return <Memoed {...props} />; }`,
	})
	for _, name := range []string{"Memoed", "Forwarded", "Functional", "DefaultArrow", "Polymorphic", "Derived"} {
		require.Equal(t, PropSurfaceResolved, surfaces[name].Status, "%s: %s", name, surfaces[name].Reason)
		tone, found := surfaces[name].Field("tone")
		require.True(t, found, "%s must expose its tone prop (fields %v)", name, fieldKinds(surfaces[name]))
		require.Equal(t, StoryFieldEnum, tone.Kind, name)
	}
	require.True(t, surfaces["Forwarded"].InheritsDisabled(), "a button's attribute type brings disabled")
	require.False(t, surfaces["Memoed"].InheritsDisabled())
	require.False(t, surfaces["Polymorphic"].InheritsDisabled(), "a generic element's attributes are not known, so nothing is claimed")
}

func TestDeriveSurfacesReadsDestructuringDefaultsAndLeavesComputedOnesOut(t *testing.T) {
	surfaces := deriveSurfaces(t, map[string]string{
		"Defaults": `import * as React from "react";
const fallback = "calm";
type DefaultsProps = { tone?: "quiet" | "loud"; rows?: number; dense?: boolean; offset?: number; mood?: "calm" | "tense"; label?: string };
export function Defaults({ tone = "quiet", rows = 3, dense = false, offset = -2, mood = fallback, label }: DefaultsProps) { return <p>{tone}{rows}{String(dense)}{offset}{mood}{label}</p>; }`,
	})
	defaults := map[string]string{}
	for _, field := range surfaces["Defaults"].Fields {
		defaults[field.Path] = field.Default
	}
	require.Equal(t, map[string]string{"tone": "quiet", "rows": "3", "dense": "false", "offset": "-2", "mood": "", "label": ""}, defaults,
		"literal initializers are the prop's default; a computed one is unknown, never guessed")
}

func TestApplyDefaultsFillsOnlyAbsentArgsWithTypedValues(t *testing.T) {
	surface := PropSurface{Fields: []PropField{
		{Path: "tone", Kind: StoryFieldEnum, Default: "quiet"},
		{Path: "rows", Kind: StoryFieldNumber, Default: "3"},
		{Path: "dense", Kind: StoryFieldBoolean, Default: "false"},
		{Path: "label", Kind: StoryFieldText, Default: "hi"},
		{Path: "bad", Kind: StoryFieldNumber, Default: "x"},
	}}
	args := map[string]any{"label": "set"}
	surface.applyDefaults(args)
	require.Equal(t, map[string]any{"tone": "quiet", "rows": 3.0, "dense": false, "label": "set"}, args)
}

func TestDeriveSurfacesTreatsAnOpenRecordAsPartialNotAsNoProps(t *testing.T) {
	surfaces := deriveSurfaces(t, map[string]string{
		"Open":  `export function Open(props: Record<string, unknown>) { return <p>{String(props.label)}</p>; }`,
		"Bare":  `export function Bare() { return <p>none</p>; }`,
		"Named": `export function Named(props: { label?: string; [key: string]: unknown }) { return <p>{props.label}</p>; }`,
	})
	require.Equal(t, PropSurfacePartial, surfaces["Open"].Status, "an open record names no props: that is unread, not 'takes no props'")
	require.Len(t, surfaces["Open"].Underived, 1)
	require.Equal(t, PropSurfaceResolved, surfaces["Bare"].Status)
	require.Equal(t, PropSurfaceResolved, surfaces["Named"].Status, "a record with named props still has props to derive")
}

// A dependency's edit, or a publish that moves its manifest's latest pointer,
// changes the props a re-exported type resolves to; the cached surface must not outlive it.
func TestPropSurfaceCacheFollowsTheLibraryAssetsTheSurfaceResolvesThrough(t *testing.T) {
	root := t.TempDir()
	library := filepath.Join(root, "scenarios", "react-component-library", "library")
	base := writeSurfaceAsset(t, library, "Base", `export type BaseProps = { tone?: "quiet" | "loud" }; export function Base(props: BaseProps) { return <p>{props.tone}</p>; }`)
	dependent := writeSurfaceAsset(t, library, "Dependent", `import type { BaseProps } from "@vrooli/react-component-library/Base/1"; export function Dependent(props: BaseProps) { return <p>{props.tone}</p>; }`)
	deriver, err := NewPropSurfaceDeriver(root, library)
	require.NoError(t, err)
	derive := func() PropSurface {
		surfaces, err := deriver.Derive(context.Background(), dependent)
		require.NoError(t, err)
		abs, _ := filepath.Abs(dependent)
		return surfaces[abs]
	}
	first := derive()
	tone, ok := first.Field("tone")
	require.True(t, ok)
	require.Equal(t, []string{"quiet", "loud"}, tone.Options)
	require.NotEmpty(t, first.Dependencies, "the surface records the library files it resolved through")

	require.NoError(t, os.WriteFile(filepath.Join(base, "Base.tsx"), []byte(`export type BaseProps = { tone?: "quiet" | "loud" | "alert" }; export function Base(props: BaseProps) { return <p>{props.tone}</p>; }`), 0o600))
	tone, _ = derive().Field("tone")
	require.Equal(t, []string{"quiet", "loud", "alert"}, tone.Options, "editing the dependency invalidates the dependent's cached surface")
}

func TestPropSurfaceCacheFollowsDeriverChanges(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(t.TempDir(), "derive.mjs")
	d := &PropSurfaceDeriver{tool: tool, libraryRoot: dir}
	for _, status := range []string{"underived", "resolved"} {
		source := `console.log(JSON.stringify([{dir:process.argv.at(-1), status:"` + status + `"}]))`
		require.NoError(t, os.WriteFile(tool, []byte(source), 0o600))
		surfaces, err := d.Derive(context.Background(), dir)
		require.NoError(t, err)
		require.Equal(t, PropSurfaceStatus(status), surfaces[dir].Status)
	}
}
