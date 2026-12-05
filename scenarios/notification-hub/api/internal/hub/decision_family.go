package hub

import (
	"context"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/operatordecision"
)

type DecisionFamilyMember struct {
	AskID     string `json:"ask_id"`
	Revision  int    `json:"revision"`
	Readiness string `json:"readiness"`
}

type DecisionFamilyMembers struct {
	Decisions []DecisionFamilyMember `json:"decisions"`
	Truncated bool                   `json:"truncated"`
}

// ReadDecisionFamily lists open members of one exact family in the configured inbox.
func (s *Service) ReadDecisionFamily(ctx context.Context, family string) (DecisionFamilyMembers, error) {
	family = strings.TrimSpace(family)
	if !operatordecision.SubjectKeyRule.MatchString(family) {
		return DecisionFamilyMembers{}, fmt.Errorf("%w: decision family is invalid", ErrInvalidArgument)
	}
	recipient := s.ResolveRecipient(ctx)
	if recipient == "" {
		return DecisionFamilyMembers{}, ErrNotFound
	}
	const limit = 100
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.revision_count,a.quality_grade
		FROM asks a JOIN notifications n ON n.id=a.notification_id
		WHERE n.requested_by=? AND a.decision_family=? AND a.kind <> 'status' AND a.state IN ('pending','escalated')
		ORDER BY a.created_at DESC,a.id DESC LIMIT ?`, recipient, family, limit+1)
	if err != nil {
		return DecisionFamilyMembers{}, err
	}
	defer rows.Close()
	result := DecisionFamilyMembers{Decisions: []DecisionFamilyMember{}}
	for rows.Next() {
		var member DecisionFamilyMember
		if err := rows.Scan(&member.AskID, &member.Revision, &member.Readiness); err != nil {
			return DecisionFamilyMembers{}, err
		}
		if len(result.Decisions) == limit {
			result.Truncated = true
			break
		}
		result.Decisions = append(result.Decisions, member)
	}
	return result, rows.Err()
}
