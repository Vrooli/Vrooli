package modules_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// An owner declaration is valid only while the generated API has that exact
// message and a different domain actually uses it. A new shared message still
// needs Proto Health's independent placement review.
func TestPublishedDomainReferences(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/proto-health-exceptions.json")
	if err != nil {
		t.Fatal(err)
	}
	var declarations struct {
		Exceptions []struct {
			Owner    string   `json:"owner_domain"`
			Messages []string `json:"message_full_names"`
		} `json:"exceptions"`
	}
	if err := json.Unmarshal(raw, &declarations); err != nil {
		t.Fatal(err)
	}
	used := make(map[string]string)
	for _, entry := range modules.AllProtoFiles() {
		note := func(message protoreflect.MessageDescriptor) {
			if message == nil || message.ParentFile().Package() == entry.File.Package() {
				return
			}
			used[string(message.FullName())] = string(message.ParentFile().Package().Name())
		}
		messages := entry.File.Messages()
		for i := 0; i < messages.Len(); i++ {
			fields := messages.Get(i).Fields()
			for j := 0; j < fields.Len(); j++ {
				note(fields.Get(j).Message())
			}
		}
		services := entry.File.Services()
		for i := 0; i < services.Len(); i++ {
			methods := services.Get(i).Methods()
			for j := 0; j < methods.Len(); j++ {
				note(methods.Get(j).Input())
				note(methods.Get(j).Output())
			}
		}
	}
	for _, claim := range declarations.Exceptions {
		for _, name := range claim.Messages {
			if owner := used[name]; owner == "" || owner != claim.Owner {
				t.Errorf("declared %s in %q, deployed cross-domain owner is %q", name, claim.Owner, owner)
			}
		}
	}
}
