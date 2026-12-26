package instance

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

// profile is one kind of server a person approved for deployments.
type profile struct {
	Deployment      string   `json:"deployment"`
	Provider        string   `json:"provider"`
	Size            string   `json:"size"`
	Regions         []string `json:"regions"`
	Image           string   `json:"image"`
	SSHUser         string   `json:"ssh_user"`
	LifetimeSeconds int64    `json:"lifetime_seconds"`
}

//go:embed profiles.json
var approvedProfiles []byte

func readProfiles() (map[string]profile, error) {
	var out map[string]profile
	return out, json.Unmarshal(approvedProfiles, &out)
}

// order is the exact order for one approved profile. Its digest is part of the
// records other apps hold, so its fields keep their names and order.
func (s *service) order(m *instancev1.AcquireInstanceRequest, owner string) (rental.Order, error) {
	id, region := strings.TrimSpace(m.GetProfileId()), strings.ToLower(strings.TrimSpace(m.GetRegion()))
	p, ok := s.profiles[id]
	if !ok || !slices.Contains(p.Regions, region) {
		return rental.Order{}, refused(connect.CodeFailedPrecondition, "this profile and region are not approved for deployments")
	}
	seconds := m.GetLifetimeSeconds()
	if seconds <= 0 {
		seconds = p.LifetimeSeconds
	}
	return rental.Order{
		Digest: digest(struct {
			Profile, Region string
			LifetimeSeconds int64
		}{id, region, seconds}),
		Owner: owner, Provider: p.Provider, Purpose: rental.ForDeployment, Deployment: p.Deployment, Name: p.Deployment,
		Spec:     provider.Spec{Region: region, Size: p.Size, Image: p.Image, SSHUser: p.SSHUser},
		Lifetime: time.Duration(seconds) * time.Second,
	}, nil
}
