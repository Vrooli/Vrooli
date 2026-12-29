package administration

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	owner "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
)

// The remote administrator must already have an active session. Keep the
// generic proxy closed to branding, which also includes SMTP configuration.
func (s *RemoteProfileService) SetRemoteWaitlist(ctx context.Context, domain string, enabled bool) error {
	profiles, err := s.List(ctx)
	if err != nil {
		return err
	}
	var id int64
	for _, p := range profiles {
		if !matchesWaitlistDomain(p.APIBase, domain) || normalizedRemoteProfileAuthMode(p.AuthMode) != remoteProfileAuthModeSession {
			continue
		}
		if id != 0 {
			return errors.New("multiple matching remote sessions")
		}
		id = p.ID
	}
	if id == 0 {
		return ErrRemoteProfileSessionMissing
	}
	rec, err := s.getRecordByID(ctx, id)
	if err != nil {
		return err
	}
	if !matchesWaitlistDomain(rec.APIBase, domain) || normalizedRemoteProfileAuthMode(rec.AuthMode) != remoteProfileAuthModeSession || !rec.EncryptedSession.Valid {
		return ErrRemoteProfileSessionMissing
	}
	session, err := s.decrypt(rec.EncryptedSession.String)
	if err != nil || session == "" {
		return ErrRemoteProfileSessionMissing
	}
	return updateWaitlist(ctx, s.HTTPClient, "https://"+domain, session, enabled)
}

func matchesWaitlistDomain(base, domain string) bool {
	u, err := url.Parse(base)
	if err != nil || domain == "" || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() || !strings.EqualFold(u.Host, domain) || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return strings.TrimSuffix(u.Path, "/") == "" || strings.TrimSuffix(u.Path, "/") == "/api/v1"
}

func updateWaitlist(ctx context.Context, client HTTPDoer, origin, session string, enabled bool) error {
	request := connect.NewRequest(&lpbs.UpdateBrandingRequest{ComingSoonEnabled: &enabled})
	cookie := remoteProfileSessionCookie(session)
	request.Header().Set("Cookie", cookie.Name+"="+cookie.Value)
	request.Header().Set("Origin", origin)
	branding := owner.NewBrandingServiceClient(client, origin, connect.WithProtoJSON(), connect.WithReadMaxBytes(1<<20))
	reply, err := branding.UpdateBranding(ctx, request)
	if err != nil {
		return err
	}
	if reply.Msg.GetBranding().GetComingSoonEnabled() != enabled || reply.Msg.GetBranding() == nil || reply.Msg.Branding.ComingSoonEnabled == nil {
		return errors.New("unexpected waitlist reply")
	}
	return nil
}
