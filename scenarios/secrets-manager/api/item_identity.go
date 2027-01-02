package main

import (
	"context"
	"strings"
)

// A display name is never enough to identify a web login. Keep usernames
// case-sensitive because sites may treat them as different accounts.
type itemIdentity struct {
	kind, address, username, name string
}

func identityFor(item VaultItem) itemIdentity {
	key := itemIdentity{kind: item.Type, address: item.URI, username: item.Username, name: strings.TrimSpace(item.Name)}
	switch item.Type {
	case "login", "bank", "main_email":
		if origin, err := browserTargetOrigin(item.URI); err == nil && item.Username != "" {
			key.address, key.name = origin, ""
		}
	}
	return key
}

func (p *PasswordManager) importIndex(ctx context.Context, workspace, vaultID string) (map[itemIdentity][]VaultItem, error) {
	index := make(map[itemIdentity][]VaultItem)
	for page := 1; ; page++ {
		items, err := p.listItems(ctx, workspace, vaultID, "", false, page, 100)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			key := identityFor(item)
			index[key] = append(index[key], item)
		}
		if len(items) < 100 {
			return index, nil
		}
	}
}
