package main

import "testing"

func TestPictureUsesOnlySuccessfulWorkspaceActivity(t *testing.T) {
	for _, p := range []*PasswordManager{newPasswordManager(nil), sqliteJobManager(t)} {
		ctx := t.Context()
		item, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "login", Name: "Example", Fields: map[string]string{"password": "invented"}})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range []auditEvent{
			{WorkspaceID: "local", Action: "item.reveal", Outcome: "success"},
			{WorkspaceID: "local", Action: "item.reveal", Outcome: "denied"},
			{WorkspaceID: "other", Action: "item.reveal", Outcome: "success"},
			{WorkspaceID: "local", Action: "native_host.fill", Outcome: "success"},
		} {
			event.ItemID = item.ID
			event.ActorID = "owner"
			p.recordAudit(ctx, event)
		}
		items, err := p.listItems(ctx, "local", "personal", "", false, 1, 100)
		if err != nil || len(items) != 1 || items[0].UseCount != 2 {
			t.Fatalf("counts %v: %v", items, err)
		}
	}
}
