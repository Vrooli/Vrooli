// Responsibility: start a run on Vrooli credits when its person chose that.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"

	"github.com/vrooli/cli-core/cliutil"
)

// creditsRole is the way of working that is paid with Vrooli credits from the
// start. Only a person's explicit choice selects it.
const creditsRole = "code.default.credits"

var errCreditsNotAllowed = errors.New("Vrooli credits are not allowed for this work, or the permission has ended. Allow them again to start it.")

func startsOnCredits(config *domain.RunConfig) bool {
	return config != nil && config.PolicySnapshot != nil && config.PolicySnapshot.RoleRef == creditsRole
}

// withCredits gives each start of such a run, also a follow-up, its own short key
// under the limit that the person set, and takes the key back when the process
// ends. Without a valid permission nothing starts, so no other account pays.
func withCredits(run *domain.Run, read func(owner, harness string) (cliutil.CodingBackupRecord, error), next launchPreparer) launchPreparer {
	if read == nil {
		read = readCodingBackup
	}
	return func(ctx context.Context, req *runner.LaunchRequest) (func(), error) {
		if run == nil || req == nil || !startsOnCredits(run.ResolvedConfig) {
			return next(ctx, req)
		}
		harness := string(run.ResolvedConfig.RunnerType)
		record, err := allowedCredits(read, run.OwnerSubject, harness)
		if err != nil {
			return nil, err
		}
		session, err := cliutil.IssueCodingBackupSession(ctx, record, run.OwnerSubject, nil)
		if err != nil {
			return nil, fmt.Errorf("start on Vrooli credits: %w", err)
		}
		giveBack := func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			_ = session.Revoke(ctx) // It also ends by itself, within the hour.
		}
		if now, err := allowedCredits(read, run.OwnerSubject, harness); err != nil || now != record {
			giveBack()
			return nil, errors.Join(errCreditsNotAllowed, err)
		}
		env := append([]string(nil), req.Env...)
		env = append(env, session.Source.SecretEnv+"="+session.Environment[session.Source.SecretEnv])
		args, env, err := cliutil.ResolveModelSource(harness, session.Source, req.Args, env)
		if err != nil {
			giveBack()
			return nil, fmt.Errorf("start on Vrooli credits: %w", err)
		}
		req.Args, req.Env = args, env
		release, err := next(ctx, req)
		if err != nil {
			giveBack()
			return nil, err
		}
		return func() {
			if release != nil {
				release()
			}
			giveBack()
		}, nil
	}
}

// allowedCredits reads the person's permission. One that was given only for the
// moment a plan runs out does not count here.
func allowedCredits(read func(owner, harness string) (cliutil.CodingBackupRecord, error), owner, harness string) (cliutil.CodingBackupRecord, error) {
	if owner == "" {
		return cliutil.CodingBackupRecord{}, errCreditsNotAllowed
	}
	record, err := read(owner, harness)
	if err != nil {
		return record, errors.Join(errCreditsNotAllowed, err)
	}
	consent := record.Consent
	if record.RevocationPending || record.Owner != owner || consent.Harness != harness || !consent.FromStart || !consent.Valid(time.Now()) {
		return record, errCreditsNotAllowed
	}
	return record, nil
}
