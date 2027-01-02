package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"

	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

// =============================================================================
// Task Command Dispatcher
// =============================================================================

func (a *App) cmdTask(args []string) error {
	if len(args) == 0 {
		return nil
	}

	switch args[0] {
	case "list":
		return a.taskList(args[1:])
	case "update":
		return a.taskUpdate(args[1:])
	case "delete":
		return a.taskDelete(args[1:])
	case "cancel":
		return a.taskCancel(args[1:])
	case "planner-review":
		return a.taskPlannerReview(args[1:])
	case "help", "-h", "--help":
		return nil
	default:
		return fmt.Errorf("unknown task subcommand: %s\n\nRun 'agent-manager task help' for usage", args[0])
	}
}

// =============================================================================
// Task List
// =============================================================================

func (a *App) taskList(args []string) error {
	fs := flag.NewFlagSet("task list", flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	quiet := fs.Bool("quiet", false, "Output only IDs")
	limit := fs.Int("limit", 0, "Maximum number of tasks to return")
	offset := fs.Int("offset", 0, "Number of tasks to skip")
	status := fs.String("status", "", "Filter by status")

	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	body, tasks, err := a.services.Tasks.List(*limit, *offset, *status)
	if err != nil {
		return err
	}

	if *jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	if tasks == nil {
		cliutil.PrintJSON(body)
		return nil
	}

	if *quiet {
		for _, t := range tasks {
			fmt.Println(t.Id)
		}
		return nil
	}

	if len(tasks) == 0 {
		fmt.Println("No tasks found")
		return nil
	}

	fmt.Printf("%-36s  %-30s  %-12s  %-20s\n", "ID", "TITLE", "STATUS", "CREATED")
	fmt.Printf("%-36s  %-30s  %-12s  %-20s\n", strings.Repeat("-", 36), strings.Repeat("-", 30), strings.Repeat("-", 12), strings.Repeat("-", 20))
	for _, t := range tasks {
		title := t.Title
		if len(title) > 30 {
			title = title[:27] + "..."
		}
		created := formatTimestamp(t.CreatedAt)
		if len(created) > 20 {
			created = created[:19]
		}
		status := formatEnumValue(t.Status, "TASK_STATUS_", "_")
		fmt.Printf("%-36s  %-30s  %-12s  %-20s\n", t.Id, title, status, created)
	}

	return nil
}

// =============================================================================
// Task Get
// =============================================================================

func (a *App) taskGet(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	body, task, err := a.services.Tasks.Get(id)
	if err != nil {
		return err
	}

	if ctx.JSON() || task == nil {
		cliutil.PrintJSON(body)
		return nil
	}

	fmt.Printf("ID:          %s\n", task.Id)
	fmt.Printf("Title:       %s\n", task.Title)
	if task.Description != "" {
		fmt.Printf("Description: %s\n", task.Description)
	}
	fmt.Printf("Status:      %s\n", formatEnumValue(task.Status, "TASK_STATUS_", "_"))
	if task.ScopePath != "" {
		fmt.Printf("Scope Path:  %s\n", task.ScopePath)
	}
	if task.ProjectRoot != "" {
		fmt.Printf("Project Root: %s\n", task.ProjectRoot)
	}
	if len(task.ContextAttachments) > 0 {
		fmt.Println("Context Attachments:")
		for _, att := range task.ContextAttachments {
			if att == nil {
				continue
			}
			switch att.Type {
			case "file":
				fmt.Printf("  - [file] %s\n", att.Path)
			case "link":
				fmt.Printf("  - [link] %s\n", att.Url)
			case "note":
				fmt.Printf("  - [note] %s\n", truncate(att.Content, 50))
			}
		}
	}
	if task.CreatedBy != "" {
		fmt.Printf("Created By:  %s\n", task.CreatedBy)
	}
	if created := formatTimestamp(task.CreatedAt); created != "" {
		fmt.Printf("Created:     %s\n", created)
	}
	if updated := formatTimestamp(task.UpdatedAt); updated != "" {
		fmt.Printf("Updated:     %s\n", updated)
	}

	return nil
}

// =============================================================================
// Task Create
// =============================================================================

func (a *App) taskCreate(ctx cliapp.RunContext) error {
	title := ctx.Flag("title")
	if title == "" {
		return fmt.Errorf("--title is required")
	}

	req := &domainpb.Task{
		Title:       title,
		Description: ctx.Flag("description"),
		ScopePath:   ctx.Flag("scope-path"),
		ProjectRoot: ctx.Flag("project-root"),
		CreatedBy:   ctx.Flag("created-by"),
	}

	service := a.services.Tasks
	if ctx.BoolFlag("local-owner") {
		ownerAPI, err := localOwnerAPIForResource(service.api, standingGrantResource)
		if err != nil {
			return err
		}
		service = &TaskService{api: ownerAPI}
	}
	body, task, err := service.Create(req)
	if err != nil {
		return err
	}

	if ctx.JSON() || task == nil {
		cliutil.PrintJSON(body)
		return nil
	}

	fmt.Printf("Created task: %s (%s)\n", task.Title, task.Id)
	return nil
}

// =============================================================================
// Task Update
// =============================================================================

func (a *App) taskUpdate(args []string) error {
	fs := flag.NewFlagSet("task update", flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)
	title := fs.String("title", "", "Task title")
	description := fs.String("description", "", "Task description")
	scopePath := fs.String("scope-path", "", "Scope path for agent operations")
	projectRoot := fs.String("project-root", "", "Project root directory")

	// Parse with positional ID first
	var id string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id = args[0]
		args = args[1:]
	}

	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if id == "" {
		return fmt.Errorf("usage: agent-manager task update <id> [options]")
	}

	// First get the existing task
	_, existing, err := a.services.Tasks.Get(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return fmt.Errorf("task not found: %s", id)
	}

	// Build update request, preserving existing values
	req := &domainpb.Task{
		Id:          existing.Id,
		Title:       existing.Title,
		Description: existing.Description,
		ScopePath:   existing.ScopePath,
		ProjectRoot: existing.ProjectRoot,
		Status:      existing.Status,
		CreatedBy:   existing.CreatedBy,
	}

	// Apply updates only for provided flags
	if *title != "" {
		req.Title = *title
	}
	if *description != "" {
		req.Description = *description
	}
	if *scopePath != "" {
		req.ScopePath = *scopePath
	}
	if *projectRoot != "" {
		req.ProjectRoot = *projectRoot
	}

	body, task, err := a.services.Tasks.Update(id, req)
	if err != nil {
		return err
	}

	if *jsonOutput || task == nil {
		cliutil.PrintJSON(body)
		return nil
	}

	fmt.Printf("Updated task: %s (%s)\n", task.Title, task.Id)
	return nil
}

// =============================================================================
// Task Delete
// =============================================================================

func (a *App) taskDelete(args []string) error {
	fs := flag.NewFlagSet("task delete", flag.ContinueOnError)
	force := fs.Bool("force", false, "Skip confirmation")

	// Parse with positional ID first
	var id string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id = args[0]
		args = args[1:]
	}

	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if id == "" {
		return fmt.Errorf("usage: agent-manager task delete <id>")
	}

	if !*force {
		fmt.Printf("Delete task %s? [y/N]: ", id)
		var confirm string
		_, _ = fmt.Scanln(&confirm)
		if strings.ToLower(confirm) != "y" && strings.ToLower(confirm) != "yes" {
			fmt.Println("Cancelled")
			return nil
		}
	}

	if err := a.services.Tasks.Delete(id); err != nil {
		return err
	}

	fmt.Printf("Deleted task: %s\n", id)
	return nil
}

// =============================================================================
// Task Cancel
// =============================================================================

func (a *App) taskCancel(args []string) error {
	fs := flag.NewFlagSet("task cancel", flag.ContinueOnError)
	jsonOutput := cliutil.JSONFlag(fs)

	// Parse with positional ID first
	var id string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id = args[0]
		args = args[1:]
	}

	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	if id == "" {
		return fmt.Errorf("usage: agent-manager task cancel <id>")
	}

	body, err := a.services.Tasks.Cancel(id)
	if err != nil {
		return err
	}

	if *jsonOutput {
		cliutil.PrintJSON(body)
		return nil
	}

	fmt.Printf("Cancelled task: %s\n", id)
	return nil
}

// =============================================================================
// Helpers
// =============================================================================

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
