package accounts

import (
	"context"
	"testing"

	"scenario-authenticator/internal/authorization"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An installation whose owner is linked to this computer, and the two ways in:
// the owner's password, and the local exchange any program here can ask for.
func administrationFixture(t *testing.T) (servicePrincipalFixture, Account, string, string) {
	t.Helper()
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	f.service.host = Host{MachineID: "review-host", LocalPrincipal: "unix:4242"}
	hash, err := HashPassword("Passw0rd")
	require.NoError(t, err)
	owner, err := f.service.repo.Create(ctx, CreateInput{RealmID: "default", Email: "o@example.test", PasswordHash: hash, Roles: []string{"admin"}})
	require.NoError(t, err)
	_, err = f.service.machineBindings.LinkMachineBinding(ctx, MachineBinding{MachineID: "review-host", LocalPrincipal: "unix:4242", AccountID: owner.ID, RealmID: "default", IsDefault: true})
	require.NoError(t, err)
	typed, err := f.service.Login(ctx, LoginParams{Email: "o@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	exchanged, err := f.service.ExchangeMachinePrincipal(ctx, "review-host", "unix:4242", "", RequestMeta{})
	require.NoError(t, err)
	return f, owner, typed.AccessToken, exchanged.AccessToken
}

func TestAProgramCannotMakeItselfOwner(t *testing.T) {
	f, owner, _, program := administrationFixture(t)
	ctx := context.Background()
	mine, err := f.service.Register(ctx, RegisterParams{Email: "program@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)

	for _, token := range []string{program, mine.AccessToken} {
		for _, target := range []string{"", owner.ID, mine.Account.ID} {
			_, err = f.service.GrantScope(ctx, token, target, "compute-manager:write", RequestMeta{})
			assert.Error(t, err, "a scope was granted")
			_, err = f.service.RevokeScope(ctx, token, target, "compute-manager:write", RequestMeta{})
			assert.Error(t, err, "a scope was revoked")
			_, err = f.service.SetRoles(ctx, token, target, []string{"admin"}, RequestMeta{})
			assert.Error(t, err, "a role was set")
		}
		_, _, err = f.service.IssueBreakGlass(ctx, token, nil, RequestMeta{})
		assert.Error(t, err, "break-glass was issued")
		_, err = f.service.IssueServicePrincipal(ctx, token, "offer-desk", RequestMeta{})
		assert.Error(t, err, "a service principal was issued")
	}
	// Nor does the exchange reach into another account.
	_, err = f.service.ListScopes(ctx, program, mine.Account.ID)
	assert.Error(t, err)
	_, err = f.service.RevokeMachineAccount(ctx, program, "review-host", "unix:4242", mine.Account.ID, RequestMeta{})
	assert.Error(t, err)

	in, err := f.service.Login(ctx, LoginParams{Email: "program@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	claims, err := f.signer.Validate(in.AccessToken, ownerSignInAudience)
	require.NoError(t, err)
	assert.NotContains(t, claims.Roles, ownerRole)
	assert.NotContains(t, claims.Roles, "admin")
}

func TestTheOwnerWithTheirPasswordStillAdministers(t *testing.T) {
	f, owner, typed, _ := administrationFixture(t)
	ctx := context.Background()
	mine, err := f.service.Register(ctx, RegisterParams{Email: "guest@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)

	_, err = f.service.GrantScope(ctx, typed, owner.ID, "treasury:write", RequestMeta{})
	require.NoError(t, err)
	_, err = f.service.GrantScope(ctx, typed, mine.Account.ID, "vrooli-mail:read", RequestMeta{})
	require.NoError(t, err)
	_, err = f.service.SetRoles(ctx, typed, mine.Account.ID, []string{"user", "support"}, RequestMeta{})
	require.NoError(t, err)
}

// With no account, or no link, registering first must not make a program the
// owner: it takes a proof only the person can present.
func TestTheFirstAccountAndTheFirstLinkNeedProofOfThePerson(t *testing.T) {
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	repo, _ := newRepo(t)
	f.service.repo, f.service.machineBindings = repo, repo.(MachineBindingStore)
	f.service.authorization = authorization.NewService(repo.(authorization.ScopeStore), nil)
	f.service.host = Host{MachineID: "review-host", LocalPrincipal: "unix:4242"}
	program := RegisterParams{Email: "program@example.test", Password: "Passw0rd"}

	_, err := f.service.Register(ctx, program, RequestMeta{})
	require.ErrorIs(t, err, ErrFirstOwnerNeedsProof)
	has, err := f.service.HasAccounts(ctx)
	require.NoError(t, err)
	assert.False(t, has)

	first, err := f.service.Register(WithOwnerPresent(ctx), RegisterParams{Email: "o@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	// Nobody is linked yet: a session without a password cannot take the link.
	_, err = f.service.LinkMachineAccount(ctx, first.AccessToken, "review-host", "unix:4242", "default", true, RequestMeta{})
	require.ErrorIs(t, err, ErrFirstOwnerNeedsProof)
	mine, err := f.service.Register(ctx, program, RequestMeta{})
	require.NoError(t, err)
	_, err = f.service.LinkMachineAccount(ctx, mine.AccessToken, "review-host", "unix:4242", "default", true, RequestMeta{})
	require.Error(t, err)

	typed, err := f.service.Login(ctx, LoginParams{Email: "o@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	_, err = f.service.LinkMachineAccount(ctx, typed.AccessToken, "review-host", "unix:4242", "default", true, RequestMeta{})
	require.NoError(t, err)
}

// Apps take an owner token without asking here, so it is short; renewing it
// takes the refresh token and no password.
func TestAnOwnerTokenIsShortAndRenewsWithoutSigningInAgain(t *testing.T) {
	f, _, _, _ := administrationFixture(t)
	ctx := context.Background()
	in, err := f.service.Login(ctx, LoginParams{Email: "o@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	renewed, err := f.service.Refresh(ctx, in.RefreshToken, RequestMeta{})
	require.NoError(t, err)
	for _, token := range []string{in.AccessToken, renewed.AccessToken} {
		claims, err := f.signer.Validate(token, ownerSignInAudience)
		require.NoError(t, err)
		assert.Contains(t, claims.Roles, ownerRole)
		assert.Equal(t, ownerTokenTTL, claims.ExpiresAt.Sub(claims.IssuedAt.Time))
	}
	assert.Equal(t, f.service.clock.Now().Add(ownerTokenTTL), renewed.AccessExpiresAt)

	member, err := f.service.Register(ctx, RegisterParams{Email: "guest@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	claims, err := f.signer.Validate(member.AccessToken, ownerSignInAudience)
	require.NoError(t, err)
	assert.Equal(t, f.signer.Expiry(), claims.ExpiresAt.Sub(claims.IssuedAt.Time))
}

// The local exchange hands any program here a session of the owner's account.
// Removing the owner's link with it would end the owner's sign-in, with no way
// to link again from a plain browser.
func TestAProgramCannotRemoveAnyDefaultLink(t *testing.T) {
	f, _, typed, program := administrationFixture(t)
	ctx := context.Background()
	_, err := f.service.LinkMachineAccount(ctx, typed, "other-computer", "unix:501", "default", true, RequestMeta{})
	require.NoError(t, err)

	for machine, principal := range map[string]string{"review-host": "unix:4242", "other-computer": "unix:501"} {
		count, err := f.service.RevokeMachineAccount(ctx, program, machine, principal, "", RequestMeta{})
		assert.Error(t, err, machine)
		assert.Zero(t, count, machine)
	}
	// Nor may an ordinary account drop a default link it was given.
	guest, err := f.service.Register(ctx, RegisterParams{Email: "guest@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	_, err = f.service.machineBindings.LinkMachineBinding(ctx, MachineBinding{MachineID: "third-computer", LocalPrincipal: "unix:7", AccountID: guest.Account.ID, RealmID: "default", IsDefault: true})
	require.NoError(t, err)
	signedIn, err := f.service.Login(ctx, LoginParams{Email: "guest@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	_, err = f.service.RevokeMachineAccount(ctx, signedIn.AccessToken, "third-computer", "unix:7", "", RequestMeta{})
	assert.ErrorIs(t, err, ErrAdministrationRefused)

	for machine, principal := range map[string]string{"review-host": "unix:4242", "other-computer": "unix:501"} {
		count, err := f.service.RevokeMachineAccount(ctx, typed, machine, principal, "", RequestMeta{})
		require.NoError(t, err, machine)
		assert.Equal(t, 1, count, machine)
	}
}

// On a new install a program could link its own account to a computer it
// invented, and the real owner's first link was then refused.
func TestADefaultLinkForAnotherComputerNeedsAnAdministeringSession(t *testing.T) {
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	repo, _ := newRepo(t)
	f.service.repo, f.service.machineBindings = repo, repo.(MachineBindingStore)
	f.service.authorization = authorization.NewService(repo.(authorization.ScopeStore), nil)
	f.service.host = Host{MachineID: "review-host", LocalPrincipal: "unix:4242"}
	// The person makes their account; the program registers one after it.
	person, err := f.service.Register(WithOwnerPresent(ctx), RegisterParams{Email: "o@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	mine, err := f.service.Register(ctx, RegisterParams{Email: "program@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)
	signedIn, err := f.service.Login(ctx, LoginParams{Email: "program@example.test", Password: "Passw0rd"}, RequestMeta{})
	require.NoError(t, err)

	for _, token := range []string{mine.AccessToken, signedIn.AccessToken, person.AccessToken} {
		_, err = f.service.LinkMachineAccount(ctx, token, "invented", "unix:1", "default", true, RequestMeta{})
		assert.ErrorIs(t, err, ErrAdministrationRefused)
	}
	_, err = f.service.LinkMachineAccount(WithOwnerPresent(ctx), person.AccessToken, "review-host", "unix:4242", "default", true, RequestMeta{})
	require.NoError(t, err, "the person's first link was taken from them")
}
