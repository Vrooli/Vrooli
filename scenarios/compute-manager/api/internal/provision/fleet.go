package provision

import (
	"context"
	"encoding/json"
	"time"
)

// FleetTerms holds the original approved amount. Quote expiry applies to new
// admissions only. It is independent of the instance cleanup deadline.
type FleetTerms struct {
	Machine string
	Quote   StoredQuote
	Cleanup time.Time
}

// FleetRentals joins the instance and the admitted intent by both owner and
// target. Do not infer a price from a current catalogue or from a tenant label.
func (s *Service) FleetRentals(ctx context.Context, owner string) ([]FleetTerms, error) {
	rows, err := s.DB.QueryContext(ctx, `
 SELECT i.bridge_machine_id,i.expires_at,i.provider,i.spend_idempotency_key,
        q.quote_json,q.monthly_minor,q.currency,q.tax_basis,q.id,q.region,q.size,q.offer_id
 FROM instances i
 JOIN instance_intents t ON t.idempotency_key=i.spend_idempotency_key
   AND t.requested_by=i.tenant AND t.instance_id=i.id AND t.provider=i.provider AND t.state='fulfilled'
 JOIN spend_quotes q ON q.idempotency_key=t.idempotency_key AND q.provider=t.provider AND q.state='approved' AND q.term='monthly'
 JOIN spend_admissions a ON a.idempotency_key=t.idempotency_key AND a.quote_id=q.id AND a.decision='approved'
 LEFT JOIN adopted_vps_instances v ON v.instance_id=i.id
 LEFT JOIN adopted_vps_first_touch f ON f.instance_id=v.instance_id
 WHERE i.tenant=? AND i.state='INSTANCE_STATE_RUNNING' AND i.bridge_machine_id<>''
   AND ((i.provider<>'adopted-vps' AND i.region=q.region AND i.size=q.size) OR (v.adoption_state='ready'
         AND v.evidence_verified AND f.evidence_status='bridge_onboarding_succeeded'
         AND f.bridge_onboarding_op_id<>'' AND v.spend_idempotency_key=i.spend_idempotency_key))
   AND NOT EXISTS (SELECT 1 FROM instances x WHERE x.bridge_machine_id=i.bridge_machine_id
                     AND x.id<>i.id AND x.state<>'INSTANCE_STATE_DESTROYED')
 ORDER BY i.bridge_machine_id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []FleetTerms
	for rows.Next() {
		var m FleetTerms
		var expiry, provider, key, raw, currency, tax string
		var quoteID, region, size, offer string
		var minor int64
		if err := rows.Scan(&m.Machine, &expiry, &provider, &key, &raw, &minor, &currency, &tax, &quoteID, &region, &size, &offer); err != nil {
			return nil, err
		}
		q := &m.Quote
		if json.Unmarshal([]byte(raw), q) != nil ||
			q.State != "approved" || q.Term != "monthly" || q.ObservedAt.IsZero() ||
			q.ID != quoteID || q.IdempotencyKey != key || q.Provider != provider ||
			q.Region != region || q.Size != size || q.OfferID != offer ||
			q.Currency != currency || currency == "" || q.TaxBasis != tax || tax == "" ||
			q.MonthlyMinor != minor || minor <= 0 {
			continue
		}
		if provider != "adopted-vps" {
			if !DirectCloud(provider) {
				continue
			}
			m.Cleanup, err = time.Parse(time.RFC3339Nano, expiry)
			if err != nil || m.Cleanup.Unix() <= 0 {
				continue
			}
		}
		result = append(result, m)
	}
	return result, rows.Err()
}
