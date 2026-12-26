package main

import (
	"net/url"
	"os"
	"regexp"
	"strings"
)

// The operator binds an adapter to one workspace, item, account and HTTPS
// origin. Calls select only an approved operation. Destinations, selectors
// and the proof of success come from the service configuration.
type accountAdapter struct {
	Workspace    string                 `json:"workspace"`
	Vault        string                 `json:"vault"`
	ItemID       string                 `json:"item_id"`
	Username     string                 `json:"username"`
	Origin       string                 `json:"origin"`
	RequiresCode bool                   `json:"requires_code"`
	Forms        map[string]accountForm `json:"forms"`
}
type accountForm struct {
	Path        string `json:"path"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	NewPassword string `json:"new_password,omitempty"`
	Code        string `json:"code,omitempty"`
	Submit      string `json:"submit"`
	Success     string `json:"success"`
}

var (
	formID   = regexp.MustCompile(`^#[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	formPath = regexp.MustCompile(`^/[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*/?$`)
)

func (f accountForm) valid(name string) bool {
	if !formPath.MatchString(f.Path) {
		return false
	}
	ids := []string{f.Username, f.Password, f.Submit, f.Success}
	if name == "rotate_password" {
		ids = append(ids, f.NewPassword)
	} else if f.NewPassword != "" {
		return false
	}
	if f.Code != "" || name == "enable_totp" {
		ids = append(ids, f.Code)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !formID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (a accountAdapter) supports(operation string) bool {
	if a.Origin == "" || !accountOperation(operation) {
		return false
	}
	if _, ok := a.Forms[operation]; !ok {
		return false
	}
	if operation == "close_account" {
		return true
	}
	login, ok := a.Forms["login"]
	return ok && (!(operation == "enable_totp" || a.RequiresCode) || (login.Code != "" && a.Forms[operation].Code != ""))
}

func adapterFor(workspace string, item VaultItem) accountAdapter {
	if item.Trashed || item.Type != "login" || item.Username == "" {
		return accountAdapter{}
	}
	origin, err := browserTargetOrigin(item.URI)
	if err != nil {
		return accountAdapter{}
	}
	if isFixtureOrigin(origin) {
		return fixtureAccountAdapter(origin)
	}
	if !strings.HasPrefix(origin, "https://") {
		return accountAdapter{}
	}
	return configuredAdapter(workspace, item, origin)
}

func fixtureAccountAdapter(origin string) accountAdapter {
	form := func(path, marker string) accountForm {
		return accountForm{Path: path, Username: "#username", Password: "#password", Code: "#code", Submit: "#submit", Success: marker}
	}
	change := form("/change-password", "#changed")
	change.NewPassword = "#new-password"
	return accountAdapter{
		Origin: origin, RequiresCode: os.Getenv("SECRETS_MANAGER_ROTATION_FIXTURE_CODE") == "required",
		Forms: map[string]accountForm{
			"rotate_password": change,
			"login":           form("/login", "#signed-in"),
			"enable_totp":     form("/enable-two-step", "#two-step-enabled"),
			"close_account":   form("/close-account", "#account-closed"),
		},
	}
}

func isFixtureOrigin(origin string) bool {
	if origin == os.Getenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN") {
		u, err := url.Parse(origin)
		if err == nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".test")) {
			return true
		}
	}
	return false
}

func configuredAdapter(workspace string, item VaultItem, origin string) accountAdapter {
	profile, ok := selectAdapter(os.Getenv("SECRETS_MANAGER_ACCOUNT_ADAPTER"), func(a accountAdapter) bool {
		return a.Workspace == workspace && a.Vault == item.VaultID && a.ItemID == item.ID
	})
	if !ok || item.ID == "" || profile.Username != item.Username || profile.Origin != origin {
		return accountAdapter{}
	}
	if !profile.validForms() {
		return accountAdapter{}
	}
	return profile
}

func (profile accountAdapter) validForms() bool {
	for action, form := range profile.Forms {
		if action != "login" && !accountOperation(action) || !form.valid(action) {
			return false
		}
	}
	return true
}
