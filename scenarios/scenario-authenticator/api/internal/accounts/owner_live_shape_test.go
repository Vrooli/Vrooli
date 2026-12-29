package accounts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// The installation as it is found: many ordinary accounts, no administrator,
// and this computer linked to one of them.
func liveShape(t *testing.T) (servicePrincipalFixture, Account) {
	t.Helper()
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	f.service.host = Host{MachineID: "disposable-host", LocalPrincipal: "unix:2000"}
	hash, err := HashPassword("Passw0rd")
	if err != nil {
		t.Fatal(err)
	}
	admins, err := f.service.repo.(AdministratorLister).Administrators(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range admins {
		if _, err := f.service.repo.(RoleStore).SetRoles(ctx, id, []string{"user"}); err != nil {
			t.Fatal(err)
		}
	}
	// The fixture's other links belong to other people; this shape has one.
	others, err := f.service.machineBindings.DefaultAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range others {
		for _, principal := range []string{"unix:1000", "unix:1001", "unix:1002"} {
			if _, err := f.service.machineBindings.RevokeMachineBinding(ctx, "disposable-host", principal, id); err != nil {
				t.Fatal(i, err)
			}
		}
	}
	var owner Account
	for i := range 5 {
		acc, err := f.service.repo.Create(ctx, CreateInput{RealmID: "default", Email: fmt.Sprintf("user%d@example.test", i), PasswordHash: hash, Roles: []string{"user"}})
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			owner = acc
		}
	}
	if _, err := f.service.machineBindings.LinkMachineBinding(ctx, MachineBinding{MachineID: "disposable-host", LocalPrincipal: "unix:2000", AccountID: owner.ID, RealmID: "default", IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	return f, owner
}

func signIn(t *testing.T, f servicePrincipalFixture, email, password string) (AuthResult, []string) {
	t.Helper()
	res, err := f.service.Login(context.Background(), LoginParams{Email: email, Password: password}, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := f.signer.Validate(res.AccessToken, ownerSignInAudience)
	if err != nil {
		t.Fatal(err)
	}
	return res, claims.Roles
}

func TestOwnerIsTheLinkedAccountWithATypedPassword(t *testing.T) {
	f, owner := liveShape(t)
	ctx := context.Background()
	in, roles := signIn(t, f, owner.Email, "Passw0rd")
	if !slices.Contains(roles, ownerRole) {
		t.Fatalf("the linked account signed in as %v", roles)
	}
	renewed, err := f.service.Refresh(ctx, in.RefreshToken, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if claims, err := f.signer.Validate(renewed.AccessToken, ownerSignInAudience); err != nil || !slices.Contains(claims.Roles, ownerRole) {
		t.Fatalf("renewal lost the owner: %v", err)
	}
	if _, roles := signIn(t, f, "user0@example.test", "Passw0rd"); slices.Contains(roles, ownerRole) {
		t.Fatal("another account passed as the owner")
	}
	exchanged, err := f.service.ExchangeMachinePrincipal(ctx, "disposable-host", "unix:2000", "", RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if claims, err := f.signer.Validate(exchanged.AccessToken, ownerSignInAudience); err != nil || slices.Contains(claims.Roles, ownerRole) {
		t.Fatalf("a token had without a password says owner: %v", err)
	}
}

func TestNoProgramCanTakeTheOwnersLink(t *testing.T) {
	f, owner := liveShape(t)
	ctx := context.Background()
	mine, _ := signIn(t, f, "user0@example.test", "Passw0rd")
	for _, principal := range []string{"unix:2000", "unix:2001"} {
		_, err := f.service.LinkMachineAccount(ctx, mine.AccessToken, "disposable-host", principal, "", principal == "unix:2000", RequestMeta{})
		if principal == "unix:2000" && !errors.Is(err, ErrMachineExchangeRefused) {
			t.Fatalf("linked over the owner: %v", err)
		}
	}
	// A token any program here can ask for must not free the link either.
	exchanged, err := f.service.ExchangeMachinePrincipal(ctx, "disposable-host", "unix:2000", "", RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.RevokeMachineAccount(ctx, exchanged.AccessToken, "disposable-host", "unix:2000", "", RequestMeta{}); !errors.Is(err, ErrAdministrationRefused) {
		t.Fatalf("freed the owner's link: %v", err)
	}
	if f.service.linked(ctx) != owner.ID {
		t.Fatal("the link moved")
	}
}

func TestANewOwnerPasswordEndsTheOldOne(t *testing.T) {
	f, owner := liveShape(t)
	ctx := context.Background()
	email, err := f.service.ResetOwnerPassword(ctx, "N3wPassword", RequestMeta{})
	if err != nil || email != owner.Email {
		t.Fatalf("%q %v", email, err)
	}
	if _, err := f.service.Login(ctx, LoginParams{Email: owner.Email, Password: "Passw0rd"}, RequestMeta{}); err == nil {
		t.Fatal("the old password still works")
	}
	if _, roles := signIn(t, f, owner.Email, "N3wPassword"); !slices.Contains(roles, ownerRole) {
		t.Fatal("not the owner after the reset")
	}
}
