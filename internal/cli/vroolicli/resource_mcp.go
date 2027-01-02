package vroolicli

// HandleResourceMCP exposes the canonical MCP catalog below the resource
// command family without creating a second policy or configuration path.
func (ctx *AppContext) HandleResourceMCP(args []string) error {
	// Keep one source of truth for supported operations and their usage errors.
	return ctx.app.runMCPCommand(ctx, args)
}
