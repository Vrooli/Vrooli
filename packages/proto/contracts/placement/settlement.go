package placement

import "time"

// Adjustment amounts are unsigned except the inclusive processor fees, which
// may contain fee credits. Disputes are open withdrawals. Losses are final.
// Pending refunds have no balance effect yet.
type Adjustment struct {
	Refunded int64 `json:"refunded"`
	Pending  int64 `json:"pending"`
	Disputes int64 `json:"disputes"`
	Losses   int64 `json:"losses"`
	Fees     int64 `json:"fees"`
}

type Settlement struct {
	Through      time.Time  `json:"through"`
	Initial      Adjustment `json:"initial"`
	Renewals     Adjustment `json:"renewals"`
	RenewalGross int64      `json:"renewalGross"`
	Tax          *int64     `json:"tax"`
	NetSales     *int64     `json:"netSales"`
	InitialNet   *int64     `json:"initialNet"`
	ProcessorNet int64      `json:"processorNet"`
}

func (a Adjustment) valid(gross int64) bool {
	return gross >= 0 && gross <= MaxAmount && a.Refunded >= 0 && a.Refunded <= gross && a.Losses >= 0 && a.Losses <= gross-a.Refunded &&
		a.Pending >= 0 && a.Pending <= gross && a.Disputes >= 0 && a.Disputes <= gross && a.Fees >= -MaxAmount && a.Fees <= MaxAmount
}

func (a Adjustment) net(gross int64) int64 {
	return gross - a.Refunded - a.Losses - a.Disputes - a.Fees
}

func (s Settlement) Valid(gross int64) bool {
	if s.Through.IsZero() || !s.Initial.valid(gross) || !s.Renewals.valid(s.RenewalGross) ||
		s.ProcessorNet != s.Initial.net(gross)+s.Renewals.net(s.RenewalGross) ||
		s.ProcessorNet < -MaxAmount || s.ProcessorNet > MaxAmount {
		return false
	}
	afterReturns := gross - s.Initial.Refunded - s.Initial.Losses
	if s.Tax != nil && (*s.Tax < 0 || *s.Tax > afterReturns) {
		return false
	}
	if s.Tax == nil || s.Initial.Pending > 0 || s.Initial.Disputes > 0 {
		return s.NetSales == nil && s.InitialNet == nil
	}
	return s.NetSales != nil && *s.NetSales == afterReturns-*s.Tax && s.InitialNet != nil && *s.InitialNet == *s.NetSales-s.Initial.Fees &&
		*s.InitialNet >= -MaxAmount && *s.InitialNet <= MaxAmount
}

func (a Adjustment) plus(b Adjustment) Adjustment {
	return Adjustment{Refunded: a.Refunded + b.Refunded, Pending: a.Pending + b.Pending, Losses: a.Losses + b.Losses,
		Disputes: a.Disputes + b.Disputes, Fees: a.Fees + b.Fees}
}

func sum(a, b *int64) *int64 {
	if a == nil || b == nil {
		return nil
	}
	n := *a + *b
	return &n
}

// Combine only observations sharing a complete watermark. Aggregate values
// disappear as a group if a component lacks evidence. Gross survives.
func (s *Settlement) Plus(b *Settlement) *Settlement {
	if s == nil || b == nil || !s.Through.Equal(b.Through) {
		return nil
	}
	return &Settlement{Through: s.Through, Initial: s.Initial.plus(b.Initial), Renewals: s.Renewals.plus(b.Renewals),
		RenewalGross: s.RenewalGross + b.RenewalGross, Tax: sum(s.Tax, b.Tax), NetSales: sum(s.NetSales, b.NetSales),
		InitialNet: sum(s.InitialNet, b.InitialNet), ProcessorNet: s.ProcessorNet + b.ProcessorNet}
}
