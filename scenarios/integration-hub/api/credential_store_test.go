package main

import (
	"context"
	"errors"
)

type testCredentialStore struct {
	values                map[string]string
	provisions, deletes   int
	checks                int
	unavailable           bool
	loseProvisionResponse bool
}

func credentialStoreKey(identity, field string) string { return identity + ":" + field }

func (c *testCredentialStore) Provision(_ context.Context, req CredentialProvisionRequest) error {
	if c.unavailable {
		return errors.New("unavailable")
	}
	if c.values == nil {
		c.values = map[string]string{}
	}
	c.values[credentialStoreKey(req.Identity, req.Field)] = req.Value
	c.provisions++
	if c.loseProvisionResponse {
		return errors.New("response lost")
	}
	return nil
}

func (c *testCredentialStore) Status(_ context.Context, identity, field string) (CredentialStatus, error) {
	c.checks++
	if c.unavailable {
		return CredentialStatus{ProviderState: "unavailable"}, nil
	}
	_, configured := c.values[credentialStoreKey(identity, field)]
	status := CredentialStatus{Configured: configured, ProviderState: "available"}
	if configured {
		status.Version = "version-1"
	}
	return status, nil
}

func (c *testCredentialStore) Delete(_ context.Context, identity, field string) error {
	if c.unavailable {
		return errors.New("unavailable")
	}
	delete(c.values, credentialStoreKey(identity, field))
	c.deletes++
	return nil
}
