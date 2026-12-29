// Package agents provides CLI commands for agent management.
//
// DOC: docs/reference/cli-commands.md#agents
package agents

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"prompt-manager/cli/internal/appctx"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// Agent represents an agent from the API
type Agent struct {
	ID          string      `json:"id"`
	DisplayName string      `json:"displayName"`
	Description string      `json:"description,omitempty"`
	Status      string      `json:"status"`
	Appearance  *Appearance `json:"appearance,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
	CreatedAt   string      `json:"createdAt"`
	UpdatedAt   string      `json:"updatedAt"`
}

// Appearance represents agent visual appearance
type Appearance struct {
	Body   string `json:"body"`
	Head   string `json:"head"`
	Accent string `json:"accent"`
}

// CreateAgentRequest is the request body for creating an agent
type CreateAgentRequest struct {
	ID          string      `json:"id,omitempty"`
	DisplayName string      `json:"displayName"`
	Description string      `json:"description,omitempty"`
	Appearance  *Appearance `json:"appearance,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
}

// UpdateAgentRequest is the request body for updating an agent
type UpdateAgentRequest struct {
	DisplayName *string     `json:"displayName,omitempty"`
	Description *string     `json:"description,omitempty"`
	Status      *string     `json:"status,omitempty"`
	Appearance  *Appearance `json:"appearance,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
}

// SoulRequest is the request body for setting AGENT.md content
type SoulRequest struct {
	Content string `json:"content"`
}

// SoulResponse is the response for AGENT.md operations
type SoulResponse struct {
	AgentID string `json:"agentId"`
	Content string `json:"content"`
}

// Commands returns the agent command groups using noun-verb pattern.
func Commands(ctx appctx.Context) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "Agents",
		Commands: []cliapp.Command{
			{
				Name:        "agent",
				Usage:       "prompt-manager agent <subcommand> [args]",
				HelpText:    usageText(),
				Aliases:     []string{"agents", "a"},
				NeedsAPI:    true,
				Description: "Manage agents (list|show|create|update|delete|soul|preview-conversation|conversations|verify-conversation|run-task)",
				Run: func(args []string) error {
					return route(ctx, args)
				},
			},
			folderCommand(ctx),
		},
	}
}

// route dispatches to the appropriate subcommand.
func route(ctx appctx.Context, args []string) error {
	if len(args) == 0 {
		return printUsage()
	}

	subcommand := args[0]
	subArgs := args[1:]

	switch subcommand {
	case "list", "ls":
		return cmdList(ctx, subArgs)
	case "show", "get":
		return cmdShow(ctx, subArgs)
	case "create", "add":
		return cmdCreate(ctx, subArgs)
	case "update", "edit":
		return cmdUpdate(ctx, subArgs)
	case "delete", "rm":
		return cmdDelete(ctx, subArgs)
	case "run-task":
		return showRunTask(ctx, subArgs)
	case "preview-conversation":
		return conversationRead(ctx, subArgs, true)
	case "conversations":
		return conversationRead(ctx, subArgs, false)
	case "verify-conversation":
		return verifyConversation(ctx, subArgs)
	case "soul":
		return cmdSoul(ctx, subArgs)
	case "search", "find":
		return cmdSearch(ctx, subArgs)
	default:
		return fmt.Errorf("unknown subcommand: %s\n\n%s", subcommand, usageText())
	}
}

func printUsage() error {
	fmt.Println(usageText())
	return nil
}

func usageText() string {
	return `Usage: prompt-manager agent <subcommand> [args]

Subcommands:
  list, ls              List all agents
  show, get <id>        Show agent details
  create, add <name>    Create a new agent
  update, edit <id>     Update an agent
  delete, rm <id>       Delete an agent
  soul <id>             Get/set agent AGENT.md content
  run-task <run-id>... [--json]
                        Show Agent Manager tasks for one or more saved runs
  preview-conversation <id> [--team <team-id>] [--json]
                        Check the configured profile without a message or run
  conversations <id> [--team <team-id>] [--json]
                        List saved threads for one team or, without --team, independent threads
  verify-conversation <id> --run <run-id> --first-request <uuid> [--team <team-id>] [--json]
                        Check a saved destination without reading messages or dispatching work
  search, find <query>  Search agents (AI-powered, --text for text-only, --content for file content)`
}

func cmdList(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	var agents []Agent
	if err := ctx.Get("/agents", &agents); err != nil {
		return fmt.Errorf("failed to list agents: %w", err)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(agents)
	}

	if len(agents) == 0 {
		fmt.Println("No agents found")
		return nil
	}

	fmt.Println("Agents:")
	for _, a := range agents {
		fmt.Printf("  %s [%s] (%s)\n", a.DisplayName, a.ID, a.Status)
	}
	return nil
}

func cmdShow(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: agent show <id>")
	}
	agentID := fs.Arg(0)

	var agent Agent
	if err := ctx.Get(fmt.Sprintf("/agents/%s", agentID), &agent); err != nil {
		return fmt.Errorf("failed to get agent: %w", err)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(agent)
	}

	fmt.Printf("Name: %s\n", agent.DisplayName)
	fmt.Printf("ID: %s\n", agent.ID)
	fmt.Printf("Status: %s\n", agent.Status)
	if agent.Description != "" {
		fmt.Printf("Description: %s\n", agent.Description)
	}
	if agent.Appearance != nil {
		fmt.Printf("Appearance:\n")
		fmt.Printf("  Body: %s\n", agent.Appearance.Body)
		fmt.Printf("  Head: %s\n", agent.Appearance.Head)
		fmt.Printf("  Accent: %s\n", agent.Appearance.Accent)
	}
	if len(agent.Tags) > 0 {
		fmt.Printf("Tags: %s\n", strings.Join(agent.Tags, ", "))
	}
	fmt.Printf("Created: %s\n", agent.CreatedAt)
	fmt.Printf("Updated: %s\n", agent.UpdatedAt)
	return nil
}

func cmdCreate(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("create", flag.ContinueOnError)
	description := fs.String("description", "", "Agent description")
	bodyColor := fs.String("body-color", "#3B82F6", "Body color (hex)")
	headColor := fs.String("head-color", "#F59E0B", "Head color (hex)")
	accentColor := fs.String("accent-color", "#10B981", "Accent color (hex)")
	tags := fs.String("tags", "", "Comma-separated tags")
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: agent create <name> [--description=...] [--body-color=#RRGGBB] [--head-color=#RRGGBB] [--accent-color=#RRGGBB] [--tags=tag1,tag2]")
	}
	name := fs.Arg(0)

	var tagList []string
	if *tags != "" {
		tagList = strings.Split(*tags, ",")
		for i, t := range tagList {
			tagList[i] = strings.TrimSpace(t)
		}
	}

	req := CreateAgentRequest{
		DisplayName: name,
		Description: *description,
		Appearance: &Appearance{
			Body:   *bodyColor,
			Head:   *headColor,
			Accent: *accentColor,
		},
		Tags: tagList,
	}

	var agent Agent
	if err := ctx.Post("/agents", req, &agent); err != nil {
		return fmt.Errorf("failed to create agent: %w", err)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(agent)
	}

	fmt.Printf("Created agent: %s [%s]\n", agent.DisplayName, agent.ID)
	return nil
}

func cmdUpdate(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	name := fs.String("name", "", "New display name")
	description := fs.String("description", "", "New description")
	status := fs.String("status", "", "New status (active|inactive|suspended)")
	bodyColor := fs.String("body-color", "", "Body color (hex)")
	headColor := fs.String("head-color", "", "Head color (hex)")
	accentColor := fs.String("accent-color", "", "Accent color (hex)")
	tags := fs.String("tags", "", "Comma-separated tags (replaces existing)")
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: agent update <id> [--name=...] [--description=...] [--status=...] [--body-color=#RRGGBB] [--head-color=#RRGGBB] [--accent-color=#RRGGBB] [--tags=tag1,tag2]")
	}
	agentID := fs.Arg(0)

	req := UpdateAgentRequest{}
	if *name != "" {
		req.DisplayName = name
	}
	if *description != "" {
		req.Description = description
	}
	if *status != "" {
		req.Status = status
	}
	if *bodyColor != "" || *headColor != "" || *accentColor != "" {
		// Get current appearance first
		var agent Agent
		if err := ctx.Get(fmt.Sprintf("/agents/%s", agentID), &agent); err != nil {
			return fmt.Errorf("failed to get agent: %w", err)
		}
		app := &Appearance{}
		if agent.Appearance != nil {
			*app = *agent.Appearance
		}
		if *bodyColor != "" {
			app.Body = *bodyColor
		}
		if *headColor != "" {
			app.Head = *headColor
		}
		if *accentColor != "" {
			app.Accent = *accentColor
		}
		req.Appearance = app
	}
	if *tags != "" {
		tagList := strings.Split(*tags, ",")
		for i, t := range tagList {
			tagList[i] = strings.TrimSpace(t)
		}
		req.Tags = tagList
	}

	var agent Agent
	if err := ctx.Put(fmt.Sprintf("/agents/%s", agentID), req, &agent); err != nil {
		return fmt.Errorf("failed to update agent: %w", err)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(agent)
	}

	fmt.Printf("Updated agent: %s [%s]\n", agent.DisplayName, agent.ID)
	return nil
}

func cmdDelete(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	force := fs.Bool("force", false, "Skip confirmation prompt")
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: agent delete <id> [--force]")
	}
	agentID := fs.Arg(0)

	// Get agent info first for confirmation
	var agent Agent
	if err := ctx.Get(fmt.Sprintf("/agents/%s", agentID), &agent); err != nil {
		return fmt.Errorf("failed to get agent: %w", err)
	}

	if !*force {
		fmt.Printf("Delete agent %q (%s)? [y/N]: ", agent.DisplayName, agentID)
		reader := bufio.NewReader(os.Stdin)
		response, _ := reader.ReadString('\n')
		response = strings.TrimSpace(strings.ToLower(response))
		if response != "y" && response != "yes" {
			fmt.Println("Cancelled")
			return nil
		}
	}

	if err := ctx.Delete(fmt.Sprintf("/agents/%s", agentID)); err != nil {
		return fmt.Errorf("failed to delete agent: %w", err)
	}
	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"deleted": true, "id": agentID, "displayName": agent.DisplayName})
	}

	fmt.Printf("Deleted agent: %s\n", agent.DisplayName)
	return nil
}

func cmdSoul(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("soul", flag.ContinueOnError)
	setContent := fs.String("set", "", "Set AGENT.md content from string")
	setFile := fs.String("file", "", "Set AGENT.md content from file")
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: agent soul <id> [--set='content'] [--file=path]")
	}
	agentID := fs.Arg(0)

	// If setting content
	if *setContent != "" || *setFile != "" {
		var content string
		if *setFile != "" {
			data, err := os.ReadFile(*setFile)
			if err != nil {
				return fmt.Errorf("failed to read file: %w", err)
			}
			content = string(data)
		} else {
			content = *setContent
		}

		req := SoulRequest{Content: content}
		var resp SoulResponse
		if err := ctx.Put(fmt.Sprintf("/agents/%s/soul", agentID), req, &resp); err != nil {
			return fmt.Errorf("failed to set soul: %w", err)
		}

		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(resp)
		}

		fmt.Printf("Updated AGENT.md for agent %s (%d bytes)\n", agentID, len(content))
		return nil
	}

	// Get AGENT.md content
	var resp SoulResponse
	if err := ctx.Get(fmt.Sprintf("/agents/%s/soul", agentID), &resp); err != nil {
		return fmt.Errorf("failed to get soul: %w", err)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}

	if resp.Content == "" {
		fmt.Println("No AGENT.md content defined for this agent")
		return nil
	}

	fmt.Println(resp.Content)
	return nil
}

// --- Agent search types ---

// AgentSearchResult represents a text search result for agents.
type AgentSearchResult struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status"`
	Tags        []string `json:"tags,omitempty"`
	Score       float64  `json:"score,omitempty"`
	Highlight   string   `json:"highlight,omitempty"`
}

// AgentSearchResponse wraps agent text search results.
type AgentSearchResponse struct {
	Results []AgentSearchResult `json:"results"`
	Total   int                 `json:"total"`
	Query   string              `json:"query"`
}

// AIAgentSearchResult represents an AI search result for agents.
type AIAgentSearchResult struct {
	ID           string   `json:"id"`
	DisplayName  string   `json:"displayName"`
	Description  string   `json:"description,omitempty"`
	Status       string   `json:"status"`
	Tags         []string `json:"tags,omitempty"`
	Score        float64  `json:"score"`
	ScorePercent int      `json:"scorePercent"`
}

// AIAgentSearchResponse wraps agent AI search results.
type AIAgentSearchResponse struct {
	Results []AIAgentSearchResult `json:"results,omitempty"`
	Total   int                   `json:"total"`
	Query   string                `json:"query"`
	Method  string                `json:"method"`
}

// AIAgentSearchRequest is the request body for agent AI search.
type AIAgentSearchRequest struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

// AgentContentSearchMatch represents a content search match in agent files.
type AgentContentSearchMatch struct {
	AgentID    string `json:"agentId"`
	AgentName  string `json:"agentName"`
	File       string `json:"file"`
	LineNumber int    `json:"lineNumber"`
	Line       string `json:"line"`
}

// AgentContentSearchResponse wraps agent content search results.
type AgentContentSearchResponse struct {
	Matches []AgentContentSearchMatch `json:"matches"`
	Total   int                       `json:"total"`
	Query   string                    `json:"query"`
}

func cmdSearch(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("agent search", flag.ContinueOnError)
	textOnly := fs.Bool("text", false, "Force text-only search (skip AI)")
	contentOnly := fs.Bool("content", false, "Search within agent file contents")
	caseSensitive := fs.Bool("case-sensitive", false, "Case-sensitive content search")
	wholeWord := fs.Bool("whole-word", false, "Whole word matching for content search")
	regex := fs.Bool("regex", false, "Treat query as regex for content search")
	limit := fs.Int("limit", 5, "Maximum number of results")
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if fs.NArg() < 1 {
		return fmt.Errorf("usage: agent search <query> [--text] [--content] [--case-sensitive] [--whole-word] [--regex] [--limit=N] [--json]")
	}

	query := strings.Join(fs.Args(), " ")

	if *contentOnly {
		return agentContentSearch(ctx, query, *limit, *caseSensitive, *wholeWord, *regex, *jsonOut)
	}

	if *textOnly {
		return agentTextSearch(ctx, query, *jsonOut)
	}

	return agentAISearch(ctx, query, *limit, *jsonOut)
}

func agentAISearch(ctx appctx.Context, query string, limit int, jsonOut bool) error {
	req := AIAgentSearchRequest{
		Query: query,
		Limit: limit,
	}

	var resp AIAgentSearchResponse
	if err := ctx.Post("/search/agents/ai", req, &resp); err != nil {
		fmt.Fprintln(os.Stderr, "(AI search unavailable, using text search)")
		return agentTextSearch(ctx, query, jsonOut)
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}

	methodLabel := "AI"
	if resp.Method == "text" {
		methodLabel = "text (AI unavailable)"
	}

	if resp.Total == 0 {
		fmt.Printf("No agents found matching: %s (%s search)\n", query, methodLabel)
		return nil
	}

	fmt.Printf("Agent Search Results (%d found, %s search):\n", resp.Total, methodLabel)
	for _, r := range resp.Results {
		tags := ""
		if len(r.Tags) > 0 {
			tags = " [" + strings.Join(r.Tags, ", ") + "]"
		}
		score := fmt.Sprintf(" (%d%%)", r.ScorePercent)
		fmt.Printf("  %s%s%s (%s) [%s]\n", r.DisplayName, score, tags, r.Status, r.ID)
		if r.Description != "" {
			desc := r.Description
			if len(desc) > 80 {
				desc = desc[:77] + "..."
			}
			fmt.Printf("    → %s\n", desc)
		}
	}
	return nil
}

func agentTextSearch(ctx appctx.Context, query string, jsonOut bool) error {
	params := url.Values{}
	if query != "" {
		params.Set("q", query)
	}

	var resp AgentSearchResponse
	if err := ctx.GetWithQuery("/search/agents", params, &resp); err != nil {
		return fmt.Errorf("agent search failed: %w", err)
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}

	if resp.Total == 0 {
		fmt.Printf("No agents found matching: %s\n", query)
		return nil
	}

	fmt.Printf("Agent Search Results (%d found, text search):\n", resp.Total)
	for _, r := range resp.Results {
		tags := ""
		if len(r.Tags) > 0 {
			tags = " [" + strings.Join(r.Tags, ", ") + "]"
		}
		score := ""
		if r.Score > 0 {
			score = fmt.Sprintf(" (%.1f)", r.Score)
		}
		fmt.Printf("  %s%s%s (%s) [%s]\n", r.DisplayName, score, tags, r.Status, r.ID)
		if r.Highlight != "" {
			highlight := r.Highlight
			if len(highlight) > 80 {
				highlight = highlight[:77] + "..."
			}
			fmt.Printf("    → %s\n", highlight)
		}
	}
	return nil
}

func agentContentSearch(ctx appctx.Context, query string, limit int, caseSensitive, wholeWord, regex, jsonOut bool) error {
	params := url.Values{}
	params.Set("q", query)
	if limit > 0 {
		params.Set("limit", fmt.Sprintf("%d", limit))
	}
	if caseSensitive {
		params.Set("caseSensitive", "true")
	}
	if wholeWord {
		params.Set("wholeWord", "true")
	}
	if regex {
		params.Set("regex", "true")
	}

	var resp AgentContentSearchResponse
	if err := ctx.GetWithQuery("/search/agents/content", params, &resp); err != nil {
		return fmt.Errorf("agent content search failed: %w", err)
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}

	if resp.Total == 0 {
		fmt.Printf("No content matches found for: %s\n", query)
		return nil
	}

	fmt.Printf("Agent Content Matches (%d found):\n", resp.Total)
	for _, m := range resp.Matches {
		line := m.Line
		if len(line) > 120 {
			line = line[:117] + "..."
		}
		fmt.Printf("  %s/%s:%d: %s\n", m.AgentName, m.File, m.LineNumber, line)
	}
	return nil
}

type conversationTarget struct {
	AgentID        string `json:"agent_id"`
	TeamID         string `json:"team_id"`
	FirstRequestID string `json:"first_request_id"`
}

func verifyConversation(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("verify-conversation", flag.ContinueOnError)
	team := fs.String("team", "", "Team membership, omitted for an independent agent")
	run := fs.String("run", "", "Saved run ID")
	first := fs.String("first-request", "", "Original conversation request UUID")
	jsonOut := fs.Bool("json", false, "Output the verified destination as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" || strings.TrimSpace(*first) == "" || strings.TrimSpace(*run) == "" || *run == "." || *run == ".." || strings.ContainsAny(*run, "/\\?#%") {
		return fmt.Errorf("usage: agent verify-conversation <agent-id> --run <run-id> --first-request <uuid> [--team <team-id>] [--json]")
	}
	target := conversationTarget{AgentID: fs.Arg(0), TeamID: *team, FirstRequestID: *first}
	q := url.Values{"agent_id": {target.AgentID}, "team_id": {target.TeamID}, "first_request_id": {target.FirstRequestID}, "verify_only": {"true"}}
	var result struct {
		RunID  string             `json:"run_id"`
		Target conversationTarget `json:"verified_conversation"`
	}
	if err := ctx.GetWithQuery("/runs/"+url.PathEscape(*run)+"/events", q, &result); err != nil {
		return fmt.Errorf("verify conversation: %w", err)
	}
	if result.RunID != *run || result.Target != target {
		return fmt.Errorf("server did not confirm the exact conversation destination")
	}
	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	fmt.Printf("Verified run %s for agent %s", result.RunID, target.AgentID)
	if target.TeamID != "" {
		fmt.Printf(" on team %s", target.TeamID)
	}
	fmt.Println()
	return nil
}

type conversationThread struct {
	FirstRequestID string `json:"firstRequestId"`
	RunID          string `json:"runId"`
	AgentID        string `json:"agentId"`
	TeamID         string `json:"teamId"`
	CreatedAt      string `json:"createdAt"`
}

func conversationRead(ctx appctx.Context, args []string, preview bool) error {
	command := "conversations"
	if preview {
		command = "preview-conversation"
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	team := fs.String("team", "", "Team membership, omitted for an independent agent")
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" || (*team != "" && strings.TrimSpace(*team) == "") {
		return fmt.Errorf("usage: agent %s <agent-id> [--team <team-id>] [--json]", command)
	}
	q := url.Values{"agent_id": {fs.Arg(0)}, "team_id": {*team}}
	if preview {
		var result struct {
			AgentID    string `json:"agentId"`
			TeamID     string `json:"teamId"`
			ProfileKey string `json:"profileKey"`
			RoleRef    string `json:"roleRef"`
			MaxTurns   int32  `json:"maxTurns"`
		}
		if err := ctx.GetWithQuery("/conversation-preview", q, &result); err != nil {
			return fmt.Errorf("preview conversation: %w", err)
		}
		if result.AgentID != fs.Arg(0) || result.TeamID != *team || strings.TrimSpace(result.ProfileKey) == "" || result.MaxTurns < 0 {
			return fmt.Errorf("server returned an incomplete or mismatched execution profile")
		}
		if *jsonOut {
			return json.NewEncoder(os.Stdout).Encode(result)
		}
		fmt.Printf("Profile %q\n", result.ProfileKey)
		if result.RoleRef != "" {
			fmt.Printf("Role %q\n", result.RoleRef)
		}
		if result.MaxTurns == 0 {
			fmt.Println("No profile turn limit")
		} else {
			fmt.Printf("Turn limit %d\n", result.MaxTurns)
		}
		fmt.Println("Model and cost unknown. Provider charges may apply. No message sent.")
		return nil
	}
	var threads []conversationThread
	if err := ctx.GetWithQuery("/conversation-threads", q, &threads); err != nil {
		return fmt.Errorf("list conversations: %w", err)
	}
	for _, thread := range threads {
		if thread.AgentID != fs.Arg(0) || thread.TeamID != *team || thread.FirstRequestID == "" {
			return fmt.Errorf("server returned an incomplete or mismatched conversation destination")
		}
	}
	if *jsonOut {
		return json.NewEncoder(os.Stdout).Encode(threads)
	}
	if len(threads) == 0 {
		fmt.Println("No conversations found")
		return nil
	}
	for _, thread := range threads {
		run := thread.RunID
		if run == "" {
			run = "(pending)"
		}
		fmt.Printf("%s  run %s  first request %s\n", thread.CreatedAt, run, thread.FirstRequestID)
	}
	return nil
}

var uuidPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func canonicalUUID(id string) bool {
	return id != "00000000-0000-0000-0000-000000000000" && uuidPattern.MatchString(id)
}

func showRunTask(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("run-task", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: agent run-task <run-id>... [--json] (expected one or more canonical UUIDs)")
	}
	type runTask struct {
		RunID        string `json:"runId"`
		TaskID       string `json:"taskId"`
		Title        string `json:"title"`
		Status       string `json:"status"`
		CurrentRunID string `json:"currentRunId,omitempty"`
	}
	runIDs := fs.Args()
	seen := make(map[string]bool, len(runIDs))
	for _, runID := range runIDs {
		if !canonicalUUID(runID) || seen[runID] {
			return fmt.Errorf("usage: agent run-task <run-id>... [--json] (expected unique canonical UUIDs)")
		}
		seen[runID] = true
	}
	tasks := make([]runTask, 0, len(runIDs))
	for _, runID := range runIDs {
		var task runTask
		if err := ctx.Get("/runs/"+runID+"/task", &task); err != nil {
			return fmt.Errorf("get run task %s: %w", runID, err)
		}
		if task.RunID != runID || !canonicalUUID(task.TaskID) || (task.CurrentRunID != "" && !canonicalUUID(task.CurrentRunID)) {
			return fmt.Errorf("server returned an invalid or mismatched run task for %s", runID)
		}
		tasks = append(tasks, task)
	}
	if *jsonOut {
		if len(tasks) == 1 {
			return json.NewEncoder(os.Stdout).Encode(tasks[0])
		}
		return json.NewEncoder(os.Stdout).Encode(tasks)
	}
	for _, task := range tasks {
		fmt.Printf("Task %s  %s  %s\nRun %s\n", task.TaskID, task.Status, task.Title, task.RunID)
		if task.CurrentRunID != "" && task.CurrentRunID != task.RunID {
			fmt.Println("Current run", task.CurrentRunID)
		}
	}
	return nil
}
