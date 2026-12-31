package accountsecurity

import "strings"

// Provider is one external identity provider, declared as data. Adding a
// provider must not add a code path: the authorize, callback, link and sign-in
// flow reads every provider-specific value from this record. The only thing an
// operator supplies is the client id and secret, resolved by field name.
type Provider struct {
	Key         string
	DisplayName string
	// Issuer is the identity namespace a linked subject belongs to. It is the
	// value stored with the link and matched on sign-in, never derived from a
	// callback.
	Issuer       string
	AuthorizeURL string
	TokenURL     string
	// JWKSURL is set for OpenID Connect providers that return a signed ID
	// token. When empty, the subject is read from UserInfoURL instead.
	JWKSURL string
	// UserInfoURL is the authenticated profile endpoint used when the provider
	// does not return an ID token. UserInfoSubject is the JSON path to the
	// stable subject inside that document.
	UserInfoURL     string
	UserInfoSubject []string
	Scopes          []string
	// TokenAuthBasic selects HTTP Basic client authentication at the token
	// endpoint. It is false for providers that accept the client secret in the
	// request body.
	TokenAuthBasic    bool
	ClientIDField     string
	ClientSecretField string
}

// defaultProviders is the declared provider catalog. Endpoints, scopes and
// subject locations are the providers' published values; none of them is read
// from configuration or a callback.
var defaultProviders = []Provider{
	{
		Key:               "google",
		DisplayName:       "Google",
		Issuer:            "https://accounts.google.com",
		AuthorizeURL:      "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:          "https://oauth2.googleapis.com/token",
		JWKSURL:           "https://www.googleapis.com/oauth2/v3/certs",
		Scopes:            []string{"openid", "email", "profile"},
		ClientIDField:     "google-client-id",
		ClientSecretField: "google-client-secret",
	},
	{
		Key:               "github",
		DisplayName:       "GitHub",
		Issuer:            "https://github.com",
		AuthorizeURL:      "https://github.com/login/oauth/authorize",
		TokenURL:          "https://github.com/login/oauth/access_token",
		UserInfoURL:       "https://api.github.com/user",
		UserInfoSubject:   []string{"id"},
		Scopes:            []string{"read:user"},
		ClientIDField:     "github-client-id",
		ClientSecretField: "github-client-secret",
	},
	{
		Key:               "x",
		DisplayName:       "X",
		Issuer:            "https://x.com",
		AuthorizeURL:      "https://x.com/i/oauth2/authorize",
		TokenURL:          "https://api.x.com/2/oauth2/token",
		UserInfoURL:       "https://api.x.com/2/users/me",
		UserInfoSubject:   []string{"data", "id"},
		Scopes:            []string{"users.read"},
		TokenAuthBasic:    true,
		ClientIDField:     "x-client-id",
		ClientSecretField: "x-client-secret",
	},
}

// DefaultProviders returns a copy of the declared provider catalog.
func DefaultProviders() []Provider { return append([]Provider(nil), defaultProviders...) }

// providerByKey finds a provider in a catalog by its stable key.
func providerByKey(providers []Provider, key string) (Provider, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	for _, provider := range providers {
		if provider.Key == key {
			return provider, true
		}
	}
	return Provider{}, false
}

// redirectURI is the single callback address registered with every provider.
func (p Provider) redirectURI(baseURL string) string {
	return strings.TrimRight(baseURL, "/") + "/api/v1/auth/social/" + p.Key + "/callback"
}
