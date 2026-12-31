package channelmanager

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/provenance"
)

// Only net transitions in a successful commit produce notices. Never put
// workspace text, handles, customer messages or campaign links on the bus.
func workspaceEvents(before, after workspaceDocument, revision int64) []eventbus.DomainEvent {
	if before.Prefs == nil || after.Prefs == nil || !before.Prefs.DeliverAlerts || !after.Prefs.DeliverAlerts {
		return nil
	}
	var events []eventbus.DomainEvent
	seen := map[string]bool{}
	add := func(category, urgency, title, body string) {
		if seen[category] {
			return
		}
		seen[category] = true
		events = append(events, eventbus.DomainEvent{Source: "channel-manager", EventType: "channel_manager.workspace.notification.v1",
			Payload: map[string]any{"category": category, "urgency": urgency, "title": title, "body": body, "sensitivity": "private", "dedupe_key": "channel-manager/" + category + "/" + strconv.FormatInt(revision, 10)}})
	}
	postAlerts(before.S.Posts, after.S.Posts, add)
	accountAlerts(before.S.Accounts, after.S.Accounts, add)
	replyAlerts(before.S.Msgs, after.S.Msgs, add)
	return events
}

type addAlert func(category, urgency, title, body string)

func postAlerts(before, after []workspacePost, add addAlert) {
	old := map[int64]string{}
	for _, post := range before {
		old[post.ID] = post.St
	}
	for _, post := range after {
		if old[post.ID] == post.St {
			continue
		}
		switch post.St {
		case "Review":
			add("review", "normal", "Ready for review", "Review your latest draft before scheduling.")
		case "Held", "Uncertain":
			add("publishing", "high", "Check a post", "Check the public account before you try publishing again.")
		}
	}
}

func accountAlerts(before, after []workspaceAccount, add addAlert) {
	for i, a := range after {
		if a.Mode == "Flagged" && (i >= len(before) || before[i].Mode != "Flagged") {
			add("account", "high", "Posting paused", "Review account access in Channel Manager.")
		}
	}
}

func replyAlerts(before, after []workspaceMessage, add addAlert) {
	previous := map[int64]bool{}
	for _, m := range before {
		previous[m.ID] = true
	}
	for _, m := range after {
		if !previous[m.ID] {
			add("replies", "normal", "New conversation", "Open Channel Manager to read and reply.")
			break
		}
	}
}

func notifyWorkspace(ctx context.Context, before, after workspaceDocument, revision int64) {
	if database.IsTestMode(ctx) {
		return
	}
	events := workspaceEvents(before, after, revision)
	if len(events) == 0 {
		return
	}
	// The workspace is already committed. Keep request tracing after the
	// response closes, but publish as the scenario with its own short deadline.
	delivery, cancel := notificationContext(ctx)
	go func(ctx context.Context) {
		defer cancel()
		client := eventbus.NewDiscoveredClient(ctx)
		for _, event := range events {
			if err := client.PublishDomainEvent(ctx, event); err != nil {
				log.Printf("Channel Manager alert delivery failed for %s at revision %d", event.Payload["category"], revision)
			}
		}
	}(delivery)
}

func notificationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(provenance.WithoutCallerIdentity(context.WithoutCancel(ctx)), 5*time.Second)
}
