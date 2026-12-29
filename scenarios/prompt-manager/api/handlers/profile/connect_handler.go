// Package profile partitions browser conversation state by installation and
// locally verified identity. The scope is not an access or billing grant.
package profile

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/profile"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/profile/profile_v1connect"
)

type handler struct {
	rpc.UnimplementedProfileServiceHandler
	key func() ([]byte, error)
}

func NewConnectMount(dataRoot string) (string, http.Handler) {
	return rpc.NewProfileServiceHandler(&handler{key: sync.OnceValues(func() ([]byte, error) { return installationKey(dataRoot) })})
}

// Publish only a complete key. A competing process uses the winner's key.
func installationKey(root string) ([]byte, error) {
	path := filepath.Join(root, "conversation-scope.key")
	read := func() ([]byte, error) {
		key, err := os.ReadFile(path)
		if err == nil && len(key) != 32 {
			return nil, errors.New("invalid conversation scope key")
		}
		return key, err
	}
	if key, err := read(); !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(root, ".scope-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	key := make([]byte, 32)
	if _, err = rand.Read(key); err == nil {
		_, err = tmp.Write(key)
	}
	closeErr := tmp.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err = os.Link(tmp.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return read()
}

func (h *handler) GetLocalProfile(ctx context.Context, _ *connect.Request[pb.GetLocalProfileRequest]) (*connect.Response[pb.GetLocalProfileResponse], error) {
	result, err := h.localProfile(ctx)
	if err != nil {
		return nil, err
	}
	response := connect.NewResponse(result)
	response.Header().Set("Cache-Control", "private, no-store")
	return response, nil
}

// OperatorScope shares the installation-bound partition with local browser state.
// Callers must separately authorize the operation.
func OperatorScope(ctx context.Context, dataRoot string) (string, error) {
	h := handler{key: func() ([]byte, error) { return installationKey(dataRoot) }}
	result, err := h.localProfile(ctx)
	if err != nil {
		return "", err
	}
	if result.Kind != pb.LocalProfileKind_LOCAL_PROFILE_KIND_OPERATOR {
		return "", errors.New("operator required")
	}
	return result.StorageScope, nil
}

func (h *handler) localProfile(ctx context.Context) (*pb.GetLocalProfileResponse, error) {
	status, _ := identity.StatusFromContext(ctx)
	if status.FailureClass == identity.FailureUnavailable {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("local identity service unavailable"))
	}
	p, verified := identity.PrincipalFromContext(ctx)
	missing := !verified && p.Subject == "" && (p.Kind == "" || p.Kind == identity.ActorUnknown) && !status.Authenticated &&
		(status.State == "" || status.State == identity.StateSignedOut) &&
		(status.FailureClass == "" || status.FailureClass == identity.FailureMissing)
	human := verified && p.IsHuman() && (status.State == "" || status.State == identity.StateVerified) &&
		status.FailureClass == "" && (p.ExpiresAt.IsZero() || time.Now().Before(p.ExpiresAt))
	if !missing && !human {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("local profile unavailable"))
	}
	result := &pb.GetLocalProfileResponse{Kind: pb.LocalProfileKind_LOCAL_PROFILE_KIND_DEVICE}
	binding := []string{"prompt-manager/device/v1"}
	if verified {
		result.Kind = pb.LocalProfileKind_LOCAL_PROFILE_KIND_OPERATOR
		binding = []string{"prompt-manager/operator/v1", string(p.Source), p.Issuer, p.Realm, p.Subject}
		if !p.ExpiresAt.IsZero() {
			result.ExpiresAtUnix = p.ExpiresAt.Unix()
		}
	}
	key, err := h.key()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("local profile storage unavailable"))
	}
	digest := hmac.New(sha256.New, key)
	_ = json.NewEncoder(digest).Encode(binding)
	result.StorageScope = hex.EncodeToString(digest.Sum(nil))
	return result, nil
}
