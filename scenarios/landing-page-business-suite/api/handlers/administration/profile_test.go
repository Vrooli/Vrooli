package administration

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/sessions"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"golang.org/x/crypto/bcrypt"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/adminsecurity"
)

func TestValidateProfilePasswordRejectsConfiguredDefault(t *testing.T) {
	currentHash, err := bcrypt.GenerateFromPassword([]byte("current-password-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateProfilePassword("default-password-123", string(currentHash), "default-password-123"); err == nil {
		t.Fatal("expected configured default password to be rejected")
	}
}

func TestProfileConnectReturnsDisplaySafeProfile(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("not-the-default-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	manager := &fakeSessions{session: sessions.NewSession(nil, sessionName)}
	manager.session.Values = map[any]any{"email": "admin@example.test"}
	handler := NewProfileConnectHandler(profileDependencies(&fakeProfileService{profile: administration.AdminProfile{ID: 7, Email: "admin@example.test", PasswordHash: string(hash)}}, manager))

	response, err := handler.GetAdminProfile(context.Background(), connect.NewRequest(&lpbsv1.GetAdminProfileRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Msg.GetProfile(); got.GetEmail() != "admin@example.test" || got.GetIsDefaultEmail() || got.GetIsDefaultPassword() {
		t.Fatalf("profile = %+v", got)
	}
}

func TestProfileConnectUpdateRequiresCurrentPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("current-password-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	manager := &fakeSessions{session: sessions.NewSession(nil, sessionName)}
	manager.session.Values = map[any]any{"email": "admin@example.test"}
	handler := NewProfileConnectHandler(profileDependencies(&fakeProfileService{profile: administration.AdminProfile{ID: 7, Email: "admin@example.test", PasswordHash: string(hash)}}, manager))

	_, err = handler.UpdateAdminProfile(context.Background(), connect.NewRequest(&lpbsv1.UpdateAdminProfileRequest{NewEmail: "changed@example.test"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("UpdateAdminProfile() error code = %v, want invalid argument", connect.CodeOf(err))
	}
}

type fakeProfileService struct{ profile administration.AdminProfile }

func (f *fakeProfileService) Profile(context.Context, string) (administration.AdminProfile, error) {
	return f.profile, nil
}

func (*fakeProfileService) EmailInUse(context.Context, string, int64) (bool, error) {
	return false, nil
}
func (*fakeProfileService) UpdateProfile(context.Context, int64, string, string) error { return nil }
func (*fakeProfileService) RevokeOtherSessions(context.Context, string, string) (int64, error) {
	return 0, nil
}

func profileDependencies(service ProfileService, manager SessionManager) ProfileDependencies {
	return ProfileDependencies{
		Auth: service, Sessions: manager,
		DefaultEmail:    func() string { return "default@example.test" },
		DefaultPassword: func() string { return "" },
		ValidateEmail:   func(string) error { return nil },
		Log:             func(string, map[string]any) {}, LogError: func(string, map[string]any) {},
	}
}

type rotationFailure struct{ *fakeProfileService }

func (rotationFailure) RotateSession(context.Context, string, string, string) (string, error) {
	return "", errors.New("fixture rotation failure")
}

func TestProfileChangeAlertsBothAddressesDespiteRotationFailure(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("old-secret-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	manager := &fakeSessions{session: sessions.NewSession(nil, sessionName)}
	manager.session.Values = map[any]any{"email": "admin@example.test", "session_id": "session"}
	service := rotationFailure{&fakeProfileService{profile: administration.AdminProfile{ID: 7, Email: "admin@example.test", PasswordHash: string(hash)}}}
	deps := profileDependencies(service, manager)
	capture := &credentialResetCapture{}
	deps.Notifier = fakeSecurityNotifier{capture}
	handler := NewProfileConnectHandler(deps)
	_, err = handler.UpdateAdminProfile(t.Context(), connect.NewRequest(&lpbsv1.UpdateAdminProfileRequest{
		CurrentPassword: "old-secret-123", NewEmail: "new@example.test", NewPassword: "Sup3rSecurePass!",
	}))
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("rotation failure = %v", err)
	}
	if len(capture.notices) != 2 || capture.recipients[0] != "admin@example.test" || capture.recipients[1] != "new@example.test" || capture.notices[0] != capture.notices[1] || capture.notices[0].Kind() != adminsecurity.EmailAndPasswordChanged {
		t.Fatal("committed profile change did not alert both addresses about both changes")
	}
}
