package main

import (
	"context"
	"testing"
)

func cardInput(fields map[string]string) createItemInput {
	if fields == nil {
		fields = map[string]string{"number": "4242424242424242", "expiry": "12/29", "cvc": "123", "cardholder": "Robin Harbor"}
	}
	return createItemInput{Type: "card", Name: "Visa", Fields: fields}
}

// [REQ:SEC-CARD-001]
func TestACardIsOwnerOnlyAndActsForYou(t *testing.T) {
	manager := newPasswordManager(nil)
	card, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "card-1", cardInput(nil))
	if err != nil {
		t.Fatal(err)
	}
	if card.Type != "card" || card.Who != "only_me" || !card.ActsForYou {
		t.Fatalf("card = %+v, want a card that is only_me and acts for you", card)
	}
	token, _, err := manager.issueAssurance(context.Background(), "local", "owner-a", "reveal:"+card.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	fields, err := manager.reveal(context.Background(), "local", "personal", card.ID, "owner-a", token, "", []string{"number"})
	if err != nil || fields["number"] != "4242424242424242" {
		t.Fatalf("card reveal = %+v, err=%v", fields, err)
	}
}

// [REQ:SEC-CARD-001]
func TestACardCannotBeCreatedForAnAgent(t *testing.T) {
	manager := newPasswordManager(nil)
	input := cardInput(nil)
	input.Who = "some_agents"
	if _, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "card-2", input); err == nil {
		t.Fatal("a card must not be created for agents")
	}
}

// [REQ:SEC-CARD-001]
func TestTheDialOnACardIsLockedToOnlyYou(t *testing.T) {
	manager := newPasswordManager(nil)
	card, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "card-3", cardInput(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.setItemWho(context.Background(), "local", "personal", "owner-a", card.ID, "some_agents"); err == nil {
		t.Fatal("the dial on a card must not move to some_agents")
	}
	unchanged, err := manager.metadata(context.Background(), "local", "personal", card.ID)
	if err != nil || unchanged.Who != "only_me" {
		t.Fatalf("card who = %q, err=%v", unchanged.Who, err)
	}
}

// [REQ:SEC-CARD-001]
func TestACardNeedsANumber(t *testing.T) {
	manager := newPasswordManager(nil)
	if _, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "card-4", cardInput(map[string]string{"expiry": "12/29"})); err == nil {
		t.Fatal("a card without a number must be refused")
	}
}

// [REQ:SEC-CARD-001]
func TestASharedLoginCannotBecomeACard(t *testing.T) {
	manager := newPasswordManager(nil)
	shared, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "login-1", createItemInput{Type: "login", Name: "GitHub", Who: "some_agents", Fields: map[string]string{"password": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.updateItem(context.Background(), "local", "personal", "owner-a", shared.ID, shared.Revision, cardInput(nil))
	if err == nil {
		t.Fatal("a login shared with agents must not become a card")
	}
}
