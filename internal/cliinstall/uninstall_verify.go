package cliinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// accountUninstallService builds a read-only uninstall owner view from the
// account runtime-home state without requiring the installed repository root
// to still exist. It carries no remover and never plans or deletes anything.
func accountUninstallService(home string) (*uninstallService, error) {
	home = strings.TrimSpace(home)
	if home == "" || !filepath.IsAbs(home) {
		return nil, &SafetyError{Code: "home_required", Detail: "an absolute account home is required"}
	}
	recordPath, err := InstallRecordPath(filepath.Clean(home))
	if err != nil {
		return nil, fmt.Errorf("resolve uninstall state: %w", err)
	}
	return &uninstallService{
		home:     filepath.Clean(home),
		planDir:  filepath.Join(filepath.Dir(recordPath), "uninstall-plans"),
		hostname: os.Hostname,
		now:      time.Now,
	}, nil
}

// LoadManagedUninstallPlan authenticates one frozen managed uninstall plan
// from account runtime-home state. It checks the plan id, version, live
// target, frozen hash, scope and review version; it removes nothing and does
// not need the installed repository root. Callers that own a specific
// installation or operation must validate the returned plan before acting.
func LoadManagedUninstallPlan(home string, request UninstallRequest) (UninstallPlan, error) {
	service, err := accountUninstallService(home)
	if err != nil {
		return UninstallPlan{}, err
	}
	return service.loadVerificationPlan(request)
}

// VerifyManagedUninstallPlan observes one authenticated frozen managed
// uninstall plan through the existing cliinstall owner without requiring the
// installed repository root. It performs the same read-only checks as
// ManagedUninstaller.Verify and is suitable after an installation was removed.
func VerifyManagedUninstallPlan(home string, request UninstallRequest) (UninstallVerification, error) {
	service, err := accountUninstallService(home)
	if err != nil {
		return UninstallVerification{}, err
	}
	return service.Verify(request)
}
