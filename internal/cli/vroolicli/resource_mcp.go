package vroolicli

import "fmt"

// HandleResourceMCP exposes the canonical MCP catalog below the resource
// command family without creating a second policy or configuration path.
func (ctx *AppContext) HandleResourceMCP(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "status", "list", "inventory", "show", "update-check", "probe", "enable", "disable", "add", "remove", "help", "-h", "--help":
		default:
			return fmt.Errorf("resource mcp does not support %q; use `vrooli mcp help` for supported commands", args[0])
		}
	}
	return ctx.app.runMCPCommand(ctx, args)
}
