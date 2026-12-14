package googleauth

import (
	"errors"
	"strings"

	"golang.org/x/oauth2"
)

// #nosec G101 -- OAuth endpoint URLs and public scope identifiers, not credentials.
const (
	googleAuthorizationEndpoint = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenEndpoint         = "https://oauth2.googleapis.com/token"
	gmailReadScope              = "https://www.googleapis.com/auth/gmail.readonly"
	gmailModifyScope            = "https://www.googleapis.com/auth/gmail.modify"
	gmailSendScope              = "https://www.googleapis.com/auth/gmail.send"
)

// AuthorizationURL produces the initial read-only Gmail consent URL. The
// caller must generate and protect state, nonce, and verifier, bind them to an
// owner and one-use attempt, and validate the callback before exchanging code.
// This function does not persist those values or authorize an account.
func AuthorizationURL(profile Profile, state, nonce, verifier string) (string, error) {
	return authorizationURL(profile, state, nonce, verifier, consentIntent{})
}

// AuthorizationURLWithSend is selected only by an explicit owner request.
func AuthorizationURLWithSend(profile Profile, state, nonce, verifier string) (string, error) {
	return authorizationURL(profile, state, nonce, verifier, consentIntent{send: true})
}

type consentIntent struct {
	send, modify, reauthorize bool
}

func authorizationURL(profile Profile, state, nonce, verifier string, intent consentIntent) (string, error) {
	if err := profile.Validate(); err != nil {
		return "", err
	}
	if !validToken(state, 32, 256) || !validToken(nonce, 32, 256) || !validToken(verifier, 43, 128) {
		return "", errors.New("invalid authorization attempt material")
	}
	cfg := oauth2.Config{
		ClientID:    profile.ClientID,
		RedirectURL: profile.RedirectURI,
		Scopes:      []string{"openid", "email", gmailReadScope},
		Endpoint:    oauth2.Endpoint{AuthURL: googleAuthorizationEndpoint, TokenURL: googleTokenEndpoint},
	}
	if intent.send {
		cfg.Scopes = append(cfg.Scopes, gmailSendScope)
	}
	if intent.modify {
		cfg.Scopes = append(cfg.Scopes, gmailModifyScope)
	}
	options := []oauth2.AuthCodeOption{oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("nonce", nonce)}
	if intent.reauthorize {
		options = append(options, oauth2.SetAuthURLParam("prompt", "consent"))
	}
	return cfg.AuthCodeURL(state, options...), nil
}

func validToken(s string, min, max int) bool {
	if len(s) < min || len(s) > max || strings.TrimSpace(s) != s {
		return false
	}
	for _, c := range s {
		if !validTokenCharacter(c) {
			return false
		}
	}
	return true
}

func validTokenCharacter(c rune) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~'
}
