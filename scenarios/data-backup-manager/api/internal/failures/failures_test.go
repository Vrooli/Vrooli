package failures_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"data-backup-manager/internal/failures"

	"github.com/stretchr/testify/require"
)

func TestClassify_UsesStableRedactedVocabulary(t *testing.T) {
	cause := failures.Classify(errors.New("credential is not configured: secret=do-not-leak"))

	require.Equal(t, failures.CredentialMissing, cause.Code)
	require.Equal(t, failures.CategoryCredential, cause.Category)
	require.Equal(t, failures.ScopeDestination, cause.Scope)
	require.NotContains(t, cause.Message, "do-not-leak")
	require.NotContains(t, cause.NextAction, "do-not-leak")
}

func TestClassify_ContextCancellationIsInterruptible(t *testing.T) {
	cause := failures.Classify(context.Canceled)

	require.Equal(t, failures.ProcessInterrupted, cause.Code)
	require.Equal(t, failures.CategoryExecution, cause.Category)
	require.Contains(t, cause.Message, "interrupted")
}

func TestClassifyCapture_KeepsARealCauseInsteadOfGenericFailure(t *testing.T) {
	cause := failures.ClassifyCapture(errors.New("open /etc/sudoers.d/vrooli-autoheal: permission denied"))

	require.Equal(t, failures.SourceUnreadable, cause.Code)
	require.Equal(t, failures.CategorySource, cause.Category)
	require.Equal(t, failures.ScopeTarget, cause.Scope)
	require.Contains(t, cause.Message, "permission denied")

	unknown := failures.ClassifyCapture(errors.New("copy: unexpected end of tar stream"))
	require.Equal(t, failures.SourceCaptureFailed, unknown.Code)
	require.Contains(t, unknown.Message, "unexpected end of tar stream")
	require.NotEqual(t, failures.Unknown, unknown.Code)
}

func TestBoundedDetail_TruncatesAndCollapsesWhitespace(t *testing.T) {
	detailed := failures.BoundedDetail(errors.New("a\n\tb  c"))
	require.Equal(t, "a b c", detailed)

	long := failures.BoundedDetail(errors.New(strings.Repeat("x", 500)))
	require.Less(t, len(long), 500)
	require.True(t, strings.HasSuffix(long, "…"))
}

func TestClassify_ReadOnlySecretNamedSourceIsDestinationFailure(t *testing.T) {
	cause := failures.Classify(errors.New("unable to write /tmp/secrets.enc.json: read-only file system"))

	require.Equal(t, failures.DestinationReadOnly, cause.Code)
	require.Equal(t, failures.CategoryDestination, cause.Category)
	require.NotEqual(t, failures.CredentialUnreadable, cause.Code)
}

func TestClassify_TellsSlowAndStoppedApartFromBroken(t *testing.T) {
	for text, want := range map[string]failures.Code{
		"repo status elements: resource-kopia [repo status]: signal: killed (context deadline exceeded)":                                                                 failures.DestinationBusy,
		"acquire host volume operation lease: context deadline exceeded":                                                                                                 failures.DestinationBusy,
		"snapshot create: resource-kopia [snapshot create]: signal: killed (context canceled)":                                                                           failures.ProcessInterrupted,
		"snapshot create: resource-kopia [snapshot create]: signal: killed":                                                                                              failures.ProcessInterrupted,
		"dump database: context deadline exceeded":                                                                                                                       failures.ProcessInterrupted,
		"read repository passphrase: context deadline exceeded":                                                                                                          failures.CredentialUnreadable,
		"repo status elements: resource-kopia [repo status]: exit status 1: invalid repository format":                                                                   failures.RepositoryInvalid,
		"repo rebind: exit status 1: CLI build admission deny (memory is under pressure; capacity guard)\nError: kopia CLI refresh was not admitted or did not complete": failures.EngineUnavailable,
		"resource-kopia [snapshot list --newer]: exit status 1: flag provided but not defined: -newer":                                                                   failures.EngineUnavailable,
		"resource-kopia [repo new]: exit status 1: Unknown command: repo new":                                                                                            failures.EngineUnavailable,
		"resource-kopia [snapshot list]: exit status 1: error: This version of Kopia does not support feature 'index-v3'":                                                failures.EngineUnavailable,
		"repo list: exec: \"resource-kopia\": executable file not found in $PATH":                                                                                        failures.EngineUnavailable,
	} {
		require.Equal(t, want, failures.Classify(errors.New(text)).Code, text)
	}
}
