package account

import (
	"context"
	"errors"
	"strings"

	"github.com/vrooli/api-core/lpbsidentity"
)

// SupporterReceiptSource is an optional commerce capability. Hosted summaries
// expose only a boolean receipt fact, never checkout identifiers or amounts.
type SupporterReceiptSource interface {
	HasCompletedSupporterContribution(context.Context, string) (bool, error)
}

// HostedSummary uses one resolved membership for both reads. Never forward
// the full billing envelopes or infer a zero balance from an absent result.
func HostedSummary(ctx context.Context, service CommerceSource, email, accountID string) (*lpbsidentity.HostedSummary, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(email) == "" {
		return nil, errors.New("missing hosted account identity")
	}
	sub, err := service.GetSubscriptionForBusinessAccountContext(ctx, email, accountID)
	if err != nil {
		return nil, err
	}
	if sub == nil {
		return nil, errors.New("missing subscription")
	}
	credits, err := service.GetCreditsForBusinessAccountContext(ctx, email, accountID)
	if err != nil {
		return nil, err
	}
	if credits == nil || credits.Balance == nil {
		return nil, errors.New("missing account credits")
	}
	supporter := false
	if source, ok := service.(SupporterReceiptSource); ok {
		supporter, err = source.HasCompletedSupporterContribution(ctx, email)
		if err != nil {
			return nil, err
		}
	}
	return &lpbsidentity.HostedSummary{PlanTier: sub.GetPlanTier(), SubscriptionState: sub.GetState().String(), BalanceCredits: credits.Balance.BalanceCredits, DisplayCreditsMultiplier: credits.DisplayCreditsMultiplier, DisplayCreditsLabel: credits.DisplayCreditsLabel, Supporter: supporter}, nil
}
