package installation

import (
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
)

// SuggestedReleaseTag returns the exact release tag recorded by the installer
// for this computer's Vrooli release. It is recommendation metadata only: the
// managed owner resolves and verifies the exact signed release again when the
// person reviews and confirms it. Unlike JoinRelease it does not require a
// source tree or VROOLI_ROOT, because desktop bundles do not receive one.
func SuggestedReleaseTag() string {
	home, err := config.HomeDir()
	if err != nil {
		return ""
	}
	receipt, found, err := repocontract.ReadReleaseReceipt(home)
	if err != nil || !found || receipt.Channel != repocontract.ChannelRelease ||
		receipt.CLIOnly || receipt.Dirty || receipt.Revision == "" ||
		!nodejoin.FixedReleaseTag(receipt.Version) {
		return ""
	}
	return receipt.Version
}
