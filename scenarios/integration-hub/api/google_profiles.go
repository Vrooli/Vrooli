package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

var errGoogleProfile = errors.New("Google client profile unavailable")

type googleProfileRecord struct {
	ID          string                `json:"id"`
	Owner       string                `json:"owner"`
	Kind        googleauth.ClientKind `json:"kind"`
	ClientID    string                `json:"client_id"`
	RedirectURI string                `json:"redirect_uri"`
}
type googleProfiles struct {
	store       *Store
	credentials CredentialStore
}

func googleProfileKey(owner, id string) string { return scopedDigest(owner + "\x00" + id) }
func googleProfileSecret(owner, id string) string {
	return "vrooli/integration-hub/owners/" + scopedDigest(owner) + "/google-clients/" + scopedDigest(id)
}

func validProfileID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !validProfileIDCharacter(c) {
			return false
		}
	}
	return true
}

func validProfileIDCharacter(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// Put stores only profile metadata. Client secrets are provisioned separately
// into the owner-scoped credential authority address returned by the API.
func (p googleProfiles) Put(ctx context.Context, owner, id string, kind googleauth.ClientKind, clientID, redirect string) error {
	if !validGoogleProfileInput(p.store, owner, id, clientID, redirect) {
		return errGoogleProfile
	}
	profile := googleClientProfile(owner, id, kind, clientID, redirect)
	if profile.Validate() != nil {
		return errGoogleProfile
	}
	record := googleProfileRecord{ID: id, Owner: owner, Kind: kind, ClientID: clientID, RedirectURI: redirect}
	return p.persistProfile(ctx, googleProfileKey(owner, id), record)
}

func validGoogleProfileInput(store *Store, owner, id, clientID, redirect string) bool {
	return store != nil && strings.TrimSpace(owner) != "" && len(owner) <= 512 && validProfileID(id) && len(clientID) <= 512 && len(redirect) <= 2048
}

func googleClientProfile(owner, id string, kind googleauth.ClientKind, clientID, redirect string) googleauth.Profile {
	profile := googleauth.Profile{Kind: kind, ClientID: clientID, RedirectURI: redirect}
	if kind == googleauth.WebClient {
		profile.ClientSecretRef = googleProfileSecret(owner, id)
		profile.ClientSecretVersion = "pending"
	}
	return profile
}

func (p googleProfiles) persistProfile(ctx context.Context, key string, record googleProfileRecord) error {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if p.store.data.GoogleProfiles == nil {
		p.store.data.GoogleProfiles = map[string]googleProfileRecord{}
	}
	old, existed := p.store.data.GoogleProfiles[key]
	p.store.data.GoogleProfiles[key] = record
	if err := p.store.saveLocked(ctx); err != nil {
		if existed {
			p.store.data.GoogleProfiles[key] = old
		} else {
			delete(p.store.data.GoogleProfiles, key)
		}
		return errGoogleProfile
	}
	return nil
}

func (p googleProfiles) Get(owner, id string) (googleProfileRecord, error) {
	if p.store == nil || strings.TrimSpace(owner) == "" || !validProfileID(id) {
		return googleProfileRecord{}, errGoogleProfile
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	record, ok := p.store.data.GoogleProfiles[googleProfileKey(owner, id)]
	if !ok || record.Owner != owner || record.ID != id {
		return googleProfileRecord{}, errGoogleProfile
	}
	return record, nil
}

// ResolveProfile reads the current authority version at action time. A
// changed profile or rotated secret invalidates the pending attempt digest.
func (p googleProfiles) ResolveProfile(ctx context.Context, owner, id string) (googleauth.Profile, error) {
	record, err := p.Get(owner, id)
	if err != nil {
		return googleauth.Profile{}, errGoogleProfile
	}
	profile := googleauth.Profile{Kind: record.Kind, ClientID: record.ClientID, RedirectURI: record.RedirectURI}
	if record.Kind == googleauth.WebClient {
		if p.credentials == nil {
			return googleauth.Profile{}, errGoogleProfile
		}
		profile.ClientSecretRef = googleProfileSecret(owner, id)
		status, e := p.credentials.Status(ctx, profile.ClientSecretRef, googleClientSecretField)
		if e != nil || !status.Configured || status.ProviderState != "available" || len(status.Version) != 32 {
			return googleauth.Profile{}, errGoogleProfile
		}
		if _, e = hex.DecodeString(status.Version); e != nil {
			return googleauth.Profile{}, errGoogleProfile
		}
		profile.ClientSecretVersion = status.Version
	}
	if profile.Validate() != nil {
		return googleauth.Profile{}, errGoogleProfile
	}
	return profile, nil
}

func googleProfileOwner(ctx context.Context) (string, error) {
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !principal.IsHuman() || principal.Source == "" || principal.Source == identity.SourceUnknown || principal.Source == identity.SourceUIFailOpen || (!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) {
		return "", errGoogleProfile
	}
	if principal.CanonicalSubject != "" {
		return principal.CanonicalSubject, nil
	}
	return principal.Subject, nil
}

type googleProfileRequest struct {
	ID          string                `json:"id"`
	Kind        googleauth.ClientKind `json:"kind"`
	ClientID    string                `json:"client_id"`
	RedirectURI string                `json:"redirect_uri"`
}
type googleProfileResponse struct {
	ID               string                `json:"id"`
	Kind             googleauth.ClientKind `json:"kind"`
	ClientID         string                `json:"client_id"`
	RedirectURI      string                `json:"redirect_uri"`
	CredentialRef    string                `json:"credential_ref,omitempty"`
	CredentialField  string                `json:"credential_field,omitempty"`
	SecretConfigured bool                  `json:"secret_configured"`
}

func (p googleProfiles) secretConfigured(ctx context.Context, owner, id string) bool {
	if p.credentials == nil {
		return false
	}
	status, err := p.credentials.Status(ctx, googleProfileSecret(owner, id), googleClientSecretField)
	return err == nil && status.Configured && status.ProviderState == "available"
}

func googleProfileHandler(profiles googleProfiles) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPut {
			w.Header().Set("Allow", "GET, PUT")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		owner, err := googleProfileOwner(r.Context())
		if err != nil {
			http.Error(w, "verified owner required", http.StatusForbidden)
			return
		}
		id := r.URL.Query().Get("id")
		if r.Method == http.MethodPut {
			var request googleProfileRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || profiles.Put(r.Context(), owner, request.ID, request.Kind, request.ClientID, request.RedirectURI) != nil {
				http.Error(w, "invalid profile", http.StatusBadRequest)
				return
			}
			id = request.ID
		}
		record, err := profiles.Get(owner, id)
		if err != nil {
			http.Error(w, "profile unavailable", http.StatusNotFound)
			return
		}
		response := googleProfileResponse{ID: record.ID, Kind: record.Kind, ClientID: record.ClientID, RedirectURI: record.RedirectURI}
		if record.Kind == googleauth.WebClient {
			response.CredentialRef = googleProfileSecret(owner, id)
			response.CredentialField = googleClientSecretField
			response.SecretConfigured = profiles.secretConfigured(r.Context(), owner, id)
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
}
