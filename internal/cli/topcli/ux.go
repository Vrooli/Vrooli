package topcli

import "strings"

type UXOwnerRoute struct {
	Verb    string
	Command string
	Owner   []string
	Purpose string
}

func UXOwnerRoutes() []UXOwnerRoute {
	return []UXOwnerRoute{
		{"capture", "react-component-library", []string{"page", "capture"}, "Capture admitted views as pixels and editable frozen pages"},
		{"render", "react-component-library", []string{"page", "render"}, "Render an edited frozen page for candidate review with active capture admission"},
		{"critique", "ui-health", []string{"visual", "analyze-artifacts"}, "Analyze captured artifacts for mechanical UI findings"},
		{"compare", "ui-health", []string{"visual", "compare-artifacts"}, "Compare two captured artifact sets"},
		{"propose", "react-component-library", []string{"sketch", "propose"}, "Generate catalog-aware alternatives with preserved routes and business behavior by default"},
		{"corrections", "ui-health", []string{"corrections", "list"}, "Inspect pending private corrections with the exact owner read capability"},
	}
}

const UXRegionsHelp = `Find reusable components before redesigning a TSX view.

  vrooli ux check regions <consumer.tsx> [--all] [--json]
  vrooli ux check regions <consumer.tsx> <Component> <preview.tsx> [--line=N] [requiredProp ...] [--json | --fixture=path]

Paths are relative to your working directory. The preview path sets the import
base. The command prints source without executing it or writing the preview.
The inventory lists relative imports. Add --all for package imports.
For repeated components, select a unique opening line with --line=N. Review
local and dynamic components separately. A bare prop checks presence. Use
readOnly=true to require a literal true value. Use prop=identifier to preserve
a named binding, including children=brief for a text fallback. This checks the
invocation only. Verify the callback and fallback in use. With --fixture=path, export
the listed inputs from that module. Save the printed TSX at the preview path,
mount it with the original providers and styles, then replay the journey.

Example from the repository root
  vrooli ux check regions scenarios/web-console/ui/src/components/ArchiveDrawer.tsx
  vrooli ux check regions scenarios/web-console/ui/src/components/ArchiveDrawer.tsx MessagesPane preview.tsx readOnly=true sessionId focusEventId focusSequence onSendToComposer --fixture=scenarios/web-console/ui/tests/e2e/archive-reader.sample.js

Requires Node.js and the installed dependencies in packages/ux-feature-audit-tools.
`

func UXCheckRoutes() []UXOwnerRoute {
	return []UXOwnerRoute{
		{"packet", "notification-hub", []string{"pages", "check"}, "Check a decision page and optional cover without sending or storing it"},
		{"regions", "node", []string{"packages/ux-feature-audit-tools/component-region.mjs"}, "Find imported TSX components and extract an existing invocation for a preview"},
		{"workspace", "react-component-library", []string{"workspaces", "get"}, "Read the exact saved workspace aggregate and revision"},
		{"asset", "react-component-library", []string{"asset", "check"}, "Inspect a shared asset's gates and retained evidence without refreshing them"},
		{"adoption", "react-component-library", []string{"adoptions", "preflight"}, "Inspect the tokens, styles, and dependencies a shared asset requires in a scenario"},
		{"adoption-evidence", "react-component-library", []string{"adoptions", "obligations"}, "Inspect recorded adoptions, integration wiring, and declared shell evidence"},
		{"contract", "experience-manager", []string{"spec", "list", "--check"}, "Validate source contract files without a live capture"},
		{"contract-evidence", "experience-manager", []string{"spec", "evidence"}, "Read retained contract reconciliation evidence for a page or component"},
		{"live-contract", "experience-manager", []string{"spec", "validate"}, "Reconcile live UI through BAS when available. Requires active capture admission"},
	}
}

func UXCheckHelpText() string {
	lines := []string{"Choose the artifact you need to check.", ""}
	for _, route := range UXCheckRoutes() {
		lines = append(lines, "  vrooli ux check "+route.Verb+"   "+route.Purpose+" ("+route.Command+" "+strings.Join(route.Owner, " ")+").")
	}
	lines = append(lines, "",
		"Run a route with --help for arguments. The saved workspace read confirms persisted fields. Verify their visibility in the served Studio separately.",
		"Packet checks evaluate decision readiness. Use critique or compare for captured UI evidence.",
		"List retained claim results with vrooli ux check contract-evidence <scenario> <page> --json. Add --id <evidence-id> to pin the receipt.",
		"Pin --version on asset and adoption checks to review the version the scenario will use. If the asset needs a repair, begin a draft through react-component-library components draft-begin <component-id>.",
		"vrooli ux check <page.html> remains shorthand for check packet.",
	)
	return strings.Join(lines, "\n")
}

func uxDescription() string {
	lines := []string{
		"Start with the operator’s task and the state that makes it hard. Choose a command below.",
		"",
		"vrooli ux report   Summarize opted-in local interaction evidence through the api-base producer.",
		"vrooli ux doctor   Check local capture setup and reported task timing and attribution coverage.",
		"vrooli ux trace    Read an individual browser operation by opaque selection ID.",
		"vrooli ux timeline Join Rigel’s browser attempts and durable queue receipts by selection ID.",
	}
	for _, route := range UXOwnerRoutes() {
		lines = append(lines, "vrooli ux "+route.Verb+"   "+route.Purpose+" ("+route.Command+" "+strings.Join(route.Owner, " ")+").")
	}
	lines = append(lines,
		"vrooli ux check regions <consumer.tsx>   Find reusable components and preview inputs offline before a redesign.",
		"vrooli ux check   Inspect a shared asset, preflight an adoption, or check a workspace, experience contract, or decision packet.",
		"",
		"Run a verb with --help for its arguments. A rendered alternative still needs a served-task comparison before acceptance.",
		"Capture bundles through vrooli ux capture with active capture admission. Read capture.json under --out for build, state steps, views, and failed evidence.",
		"For contract receipts, run vrooli ux check contract-evidence <scenario> <page> --json. Record missing views or receipts alongside the served-task observations.",
		"Build reversible layout, navigation, or interaction alternatives within the granted task. Compare the same user task and states, and record the evidence, preserved capabilities, and rollback in the existing design decision. Seek a decision for product direction or capability removal.",
		"For a private correction, run vrooli ux corrections --help to see the list, read, and acknowledgement sequence.",
		"Offline method reference: scenarios/prompt-manager/store/skills/packs/core/ux/SKILL.md.",
		"Use Test Genie for release evidence.",
	)
	return strings.Join(lines, "\n")
}
