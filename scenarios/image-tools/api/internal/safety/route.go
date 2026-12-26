package safety

import (
	"cmp"
	"context"
	"strings"
)

type Locality string

const (
	LocalityLocal     Locality = "local"
	LocalityRemote    Locality = "remote"
	ConsentBasisTier           = "tier"
	ConsentBasisRoute          = "route"
)

// Only known on-device routes keep a picture here. Unknowns must ask.
func LocalityOfTier(tier string) Locality {
	switch strings.TrimSpace(tier) {
	case "local-gpu", "local-cpu", "gateway-local":
		return LocalityLocal
	default:
		return LocalityRemote
	}
}

// ConsentRequirement is shared by planning, routing and submission.
// FaceGated stays conservative until WithFaces settles the source check.
type ConsentRequirement struct {
	Required      bool
	Basis, Reason string
	Weight        Weight
	Locality      Locality
	FaceGated     bool
	Detail        string // consent_basis on the job
}

// A shared install asks for high-impact edits locally too. Low-impact
// edits need confirmation only for pictures of people leaving this device.
func (p Policy) Requirement(w Weight, op, tier string) ConsentRequirement {
	out := ConsentRequirement{Weight: w, Locality: LocalityOfTier(tier)}
	label := cmp.Or(strings.TrimSpace(tier), "unresolved route")
	switch {
	case w == WeightNone:
	case w != WeightLow && p.Tier == TierPublic:
		out.Basis = ConsentBasisTier
		out.Reason = "this deployment requires a consent affirmation for identity-altering edits (" + op + ")"
	case out.Locality == LocalityLocal:
		out.Detail = ConsentDetailLocal
	case w == WeightLow:
		out.Basis, out.FaceGated = ConsentBasisRoute, true
		out.Reason = "this request would send the image to a provider outside this machine (" + label + "), so a consent affirmation is needed for " + op + " when the image shows people: confirm you have the right to send the people in this image"
	default:
		out.Basis = ConsentBasisRoute
		out.Reason = "this request would run on a provider outside this machine (" + label + "), and identity-altering edits (" + op + ") need a consent affirmation there: confirm you have the right to edit the people in this image"
	}
	out.Required = out.Basis != ""
	return out
}

// Preview projects the confirmation fact through the same row used at
// admission. A caller can preview a yes only when authorized to supply it.
func (need ConsentRequirement) Preview(ctx context.Context, affirmed bool) Decision {
	u := Use{}
	if affirmed {
		u.OK = []string{"likeness"}
	}
	f := Settings{Away: "ask"}.preview(ctx, u)
	f["step.confirm"] = yes(need.Required)
	d := Decision{Allowed: Decide(f).Verdict == "allow", Weight: need.Weight, ConsentBasis: cmp.Or(need.Detail, need.Basis)}
	if !d.Allowed {
		d.ReasonCode = ReasonConsentRequired
		d.Reason = need.Reason
		d.RecoveryHint = "Ask the owner to confirm the right to edit or send this picture (consent_affirmed=true, CLI --consent). A local route can keep the picture here."
	}
	return d
}
