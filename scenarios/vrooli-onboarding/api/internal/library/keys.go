package library

import (
	"context"
	"slices"
	"strings"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

const (
	fromPerson = "operator"
	// onlyField is the field of a key that has just one.
	onlyField = "value"
)

// KeyAsk is one key that an app or a part asks for in its own file.
type KeyAsk struct {
	LogicalID, Field string
	Name, Line       string
	ObtainURL        string
	Required         bool
	// Own: Vrooli makes this one itself, so nobody has to bring it.
	Own bool
	// described is false when the file only says that it uses the key.
	described bool
}

// KeyUse is one key with the apps that want it.
type KeyUse struct {
	KeyAsk
	WantedBy []*libraryv1.Link
}

// keyDeclaration is what a file says about keys: the ones it describes, and the
// ones of others that it uses.
type keyDeclaration struct {
	Descriptors []struct {
		LogicalID    string `json:"logical_id"`
		Field        string `json:"field"`
		Label        string `json:"label"`
		Description  string `json:"description"`
		ObtainURL    string `json:"obtain_url"`
		Provisioning string `json:"provisioning"`
		Required     bool   `json:"required"`
	} `json:"descriptors"`
	Consumers []struct {
		LogicalID string `json:"logical_id"`
		Field     string `json:"field"`
		Required  bool   `json:"required"`
	} `json:"consumers"`
}

func (said keyDeclaration) asks() []KeyAsk {
	var asks []KeyAsk
	for _, key := range said.Descriptors {
		asks = append(asks, KeyAsk{
			LogicalID: key.LogicalID, Field: fieldOf(key.Field), Name: key.Label, Line: firstLine(key.Description), ObtainURL: key.ObtainURL,
			Required: key.Required, Own: key.Provisioning != "" && key.Provisioning != fromPerson, described: true,
		})
	}
	for _, use := range said.Consumers {
		// Some name a whole family of keys. Those are made for each thing they
		// protect, and no person brings them.
		if use.LogicalID != "" {
			asks = append(asks, KeyAsk{LogicalID: use.LogicalID, Field: fieldOf(use.Field), Required: use.Required})
		}
	}
	return asks
}

func fieldOf(field string) string {
	if field = strings.TrimSpace(field); field == "" {
		return onlyField
	}
	return field
}

// namesOfKeys lists what a person has to bring for one app.
func namesOfKeys(asks []KeyAsk) []string {
	var names []string
	for _, ask := range asks {
		if ask.described && !ask.Own {
			names = append(names, ask.name())
		}
	}
	return names
}

// name falls back on the address, which is all there is without a label.
func (ask KeyAsk) name() string {
	if ask.Name != "" {
		return ask.Name
	}
	words := ask.LogicalID[strings.LastIndex(ask.LogicalID, "/")+1:]
	if ask.Field != onlyField {
		words += " " + ask.Field
	}
	return capital(strings.ReplaceAll(words, "-", " "))
}

// Keys lists every key that a file on this computer asks for, once, with the set-up
// apps that want it. An app wants what it asks for itself, and what the parts and
// accounts it uses ask for.
func (l *Library) Keys(ctx context.Context) ([]KeyUse, error) {
	now, err := l.look(ctx)
	if err != nil {
		return nil, err
	}
	found := map[string]*KeyUse{}
	note := func(ask KeyAsk, app *libraryv1.App, required bool) {
		address := ask.LogicalID + ":" + ask.Field
		use := found[address]
		if use == nil {
			use = &KeyUse{KeyAsk: ask}
			found[address] = use
		}
		use.describe(ask)
		if app == nil {
			return
		}
		for _, link := range use.WantedBy {
			if link.Id == app.Id {
				link.Required = link.Required || required
				return
			}
		}
		use.WantedBy = append(use.WantedBy, linkTo(app, required))
	}
	for _, id := range sortedKeys(now.files.asks) {
		for _, ask := range now.files.asks[id] {
			note(ask, nil, false)
		}
	}
	for _, app := range now.apps {
		record, user := now.files.apps[app.Id], app
		if !now.inUse(app) {
			user = nil
		}
		for _, ask := range record.asks {
			note(ask, user, ask.Required)
		}
		for _, part := range record.engines {
			for _, ask := range now.files.asks[part.id] {
				note(ask, user, part.required && ask.Required)
			}
		}
	}
	uses := make([]KeyUse, 0, len(found))
	for _, address := range sortedKeys(found) {
		use := *found[address]
		use.Name = use.name()
		uses = append(uses, use)
	}
	return uses, nil
}

// describe fills in what is not known yet. A key is only Vrooli's own when nobody
// asks a person for it.
func (use *KeyUse) describe(ask KeyAsk) {
	if !ask.described {
		return
	}
	if !use.described {
		use.Own, use.described = ask.Own, true
	}
	use.Own = use.Own && ask.Own
	for _, pair := range []struct {
		to   *string
		from string
	}{{&use.Name, ask.Name}, {&use.Line, ask.Line}, {&use.ObtainURL, ask.ObtainURL}} {
		if *pair.to == "" {
			*pair.to = pair.from
		}
	}
}

func sortedKeys[T any](from map[string]T) []string {
	keys := make([]string, 0, len(from))
	for key := range from {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
