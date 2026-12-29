package installation

import (
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
)

// JoinRelease returns the tag recorded by the installer for this source tree.
// A checkout, CLI-only install or receipt left by another release cannot
// select what a second computer downloads.
func JoinRelease() string {
	home, err := config.HomeDir()
	if err != nil {
		return ""
	}
	receipt, found, err := repocontract.ReadReleaseReceipt(home)
	if err != nil || !found || receipt.Channel != repocontract.ChannelRelease ||
		receipt.CLIOnly || receipt.Dirty || receipt.Revision == "" || receipt.SourceDigest == "" ||
		!nodejoin.FixedReleaseTag(receipt.Version) {
		return ""
	}
	root := filepath.Clean(Environment.Getenv("VROOLI_ROOT"))
	if !filepath.IsAbs(root) || root != filepath.Clean(receipt.SourceRoot) ||
		(receipt.RunsFrom != "" && root != filepath.Clean(receipt.RunsFrom)) {
		return ""
	}
	return receipt.Version
}
