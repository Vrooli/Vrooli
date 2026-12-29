package artifactcustody

import (
	"errors"
	"strings"
)

// BindQualification records the final DM candidate and manifest identities
// after the prebuild has an immutable object ID. The DM principal authenticates
// those two IDs. Every other dimension must agree with the original intent.
func (s *Store) BindQualification(intentID, objectID string, q QualificationIdentity) (ArtifactRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref, ok := s.idx.Artifacts[objectID]
	p := ref.Prebuild
	if !ok || q.Package != nil || p == nil || !ref.SignatureMatches() || p.CandidateIntentID != intentID || s.idx.ByIntentTarget[targetKey(intentID, q.Target)] != objectID ||
		q.Target != ref.Target || q.Scenario != p.Scenario || q.ProfileID != p.ProfileID || q.CandidateCommit != p.CandidateCommit ||
		q.Channel != p.Channel || q.PolicyVersion != p.PolicyVersion || q.DestinationRevisionID != p.DestinationRevisionID || q.AuthorizationEpoch != p.AuthorizationEpoch ||
		!strings.HasPrefix(q.CandidateID, "candidate-") || !validReleaseDigest(strings.TrimPrefix(q.CandidateID, "candidate-")) ||
		!strings.HasPrefix(q.ArtifactManifestDigest, "artifact-manifest-") || !validReleaseDigest(strings.TrimPrefix(q.ArtifactManifestDigest, "artifact-manifest-")) {
		return ArtifactRef{}, errors.New("qualification does not match the retained candidate intent and target")
	}
	key := targetKey(q.CandidateID, q.Target)
	if ref.Qualification != (QualificationIdentity{}) || s.idx.ByCandidateTarget[key] != "" {
		if ref.Qualification == q && s.idx.ByCandidateTarget[key] == objectID {
			return ref.clone(), nil
		}
		return ArtifactRef{}, errors.New("the candidate or object already has a different qualification")
	}
	before := ref
	ref.Qualification = q
	s.idx.Artifacts[objectID] = ref
	s.idx.ByCandidateTarget[key] = objectID
	if err := s.persist(); err != nil {
		s.idx.Artifacts[objectID] = before
		delete(s.idx.ByCandidateTarget, key)
		return ArtifactRef{}, err
	}
	return ref.clone(), nil
}
