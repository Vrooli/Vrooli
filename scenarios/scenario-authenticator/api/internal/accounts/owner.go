package accounts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"scenario-authenticator/internal/realm"
)

// ownerRole is put on a token, never stored: it says its holder runs this
// installation and typed their password. Apps take it (api-core
// authn.ProvenOwner) and look nothing up.
const ownerRole = "owner"

// ErrNoOwnerAccount means there is no account to give a new password to.
var ErrNoOwnerAccount = errors.New("no account on this installation is the owner's")

// ErrFirstOwnerNeedsProof refuses the first account or the first link to a
// caller any program on this computer could be.
var ErrFirstOwnerNeedsProof = errors.New("make the first account in the desktop app or through your tunnel address, which prove it is you")

type ownerPresentKey struct{}

// WithOwnerPresent marks a request that carried proof a program here cannot
// make: the desktop app's session or a Cloudflare Access identity bound to the
// owner. Only the transport that verified the proof may set it.
func WithOwnerPresent(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownerPresentKey{}, true)
}

// OwnerPresent reports the mark WithOwnerPresent left.
func OwnerPresent(ctx context.Context) bool {
	present, _ := ctx.Value(ownerPresentKey{}).(bool)
	return present
}

// ownerTokenTTL bounds a token that says its holder is the owner. Apps verify
// it without asking here, so a sign-out or a new password reaches them only
// when it expires; the refresh token renews it without a new sign-in.
const ownerTokenTTL = 15 * time.Minute

func (s *Service) accessTTL(roles []string) time.Duration {
	if hasRole(roles, ownerRole) {
		return min(ownerTokenTTL, s.signer.Expiry())
	}
	return s.signer.Expiry()
}

// Host is this computer and the operating-system user the authenticator runs
// as, in the form a local exchange presents them.
type Host struct{ MachineID, LocalPrincipal string }

func thisHost() Host {
	name, err := os.Hostname()
	if err != nil || os.Getuid() < 0 {
		return Host{}
	}
	return Host{MachineID: name, LocalPrincipal: fmt.Sprintf("unix:%d", os.Getuid())}
}

func orThisHost(host Host) Host {
	if host == (Host{}) {
		return thisHost()
	}
	return host
}

// linked is the account this computer is linked to, when it is linked to one.
func (s *Service) linked(ctx context.Context) string {
	if s.machineBindings == nil {
		return ""
	}
	binding, err := s.machineBindings.ResolveDefaultMachineBinding(ctx, s.host.MachineID, s.host.LocalPrincipal)
	if err != nil || binding.RealmID != realm.DefaultID {
		return ""
	}
	return binding.AccountID
}

func (s *Service) tokenRoles(ctx context.Context, acc Account, methods []string) []string {
	roles := slices.DeleteFunc(slices.Clone(acc.Roles), func(role string) bool { return role == ownerRole })
	if acc.RealmID == realm.DefaultID && slices.Contains(methods, "pwd") && (hasRole(acc.Roles, "admin") || s.linked(ctx) == acc.ID) {
		roles = append(roles, ownerRole)
	}
	return roles
}

// mayBecomeDefault keeps a program from making itself the owner: it can
// register an account and sign it in, so linking must not be enough.
func (s *Service) mayBecomeDefault(ctx context.Context, binding MachineBinding, caller ValidatedToken) error {
	held, err := s.machineBindings.DefaultAccounts(ctx)
	if err != nil {
		return err
	}
	others := func(accounts []string) bool {
		return slices.ContainsFunc(accounts, func(id string) bool { return id != caller.UserID })
	}
	holder, holderErr := s.machineBindings.ResolveDefaultMachineBinding(ctx, binding.MachineID, binding.LocalPrincipal)
	if holderErr == nil && holder.AccountID != caller.UserID {
		return fmt.Errorf("%w: another account holds this link", ErrMachineExchangeRefused)
	}
	// A default link held anywhere keeps the owner's first link out, so one for
	// another computer, or one nobody here could check, is an administrator's.
	if binding.MachineID != s.host.MachineID || binding.LocalPrincipal != s.host.LocalPrincipal {
		if !administers(caller) {
			return ErrAdministrationRefused
		}
		return nil
	}
	if holderErr != nil && !OwnerPresent(ctx) && !administers(caller) {
		return ErrFirstOwnerNeedsProof
	}
	if others(held) {
		return fmt.Errorf("%w: another account holds this installation's link", ErrMachineExchangeRefused)
	}
	if store, ok := s.repo.(RoleStore); ok && !hasRole(caller.Roles, "admin") {
		admins, err := store.CountAdministrators(ctx, realm.DefaultID)
		if err != nil {
			return err
		}
		if admins > 0 {
			return fmt.Errorf("%w: an administrator owns this installation", ErrMachineExchangeRefused)
		}
	}
	return nil
}

// HasAccounts reports whether anyone has made an account yet.
func (s *Service) HasAccounts(ctx context.Context) (bool, error) {
	counter, ok := s.repo.(AccountCounter)
	if !ok {
		return false, errors.New("accounts cannot be counted")
	}
	count, err := counter.CountAccounts(ctx, realm.DefaultID)
	return count > 0, err
}

// ResetOwnerPassword gives the owner's account a new password. The caller has
// already proven the owner some other way than by the old one.
func (s *Service) ResetOwnerPassword(ctx context.Context, newPassword string, meta RequestMeta) (string, error) {
	if ok, msg := ValidatePassword(newPassword); !ok {
		return "", InvalidInputError{Msg: msg}
	}
	id := s.linked(ctx)
	if id == "" {
		admins, err := s.repo.(AdministratorLister).Administrators(ctx, realm.DefaultID)
		if err != nil {
			return "", err
		}
		if len(admins) != 1 {
			return "", ErrNoOwnerAccount
		}
		id = admins[0]
	}
	acc, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return "", ErrNoOwnerAccount
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return "", err
	}
	if err := s.repo.UpdatePasswordHash(ctx, acc.ID, hash); err != nil {
		return "", err
	}
	// Also lifts a lock that wrong guesses put on the account.
	if err := s.repo.SetLoginSuccess(ctx, acc.ID, s.clock.Now()); err != nil {
		return "", err
	}
	if _, err := s.sessions.RevokeAllSessions(ctx, acc.ID); err != nil {
		return "", err
	}
	s.logEvent(ctx, acc.ID, acc.RealmID, "user.password.reset_by_owner_proof", meta, true, nil)
	return strings.TrimSpace(acc.Email), nil
}
