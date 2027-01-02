package schedule

import (
	"context"
	"errors"
	"strings"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// Lease is a capacity reservation that must be released when the work ends.
type Lease interface {
	Release(context.Context) error
}

// StartRequest is the start question for one batch: who it is, what it needs
// and for how long, and when it may and must run.
type StartRequest struct {
	// JobIDs name the batch; they make the claims attributable.
	JobIDs []string
	Kind   string
	Owner  string
	Tier   Tier
	Demand capacity.Demand
	// Run is the batch's expected run time: measured when completed runs
	// exist, otherwise the submitted estimate.
	Run       time.Duration
	NotBefore time.Time
	Deadline  *time.Time
	NoReclaim bool
	// SelfAdmits asks for the decision alone: the work takes its own claims
	// once it runs, so the queue holds none.
	SelfAdmits bool
	// Prompt says a person chose the moment: no wait for a quiet spell.
	Prompt bool
	// ByAgent says an agent asked. The host refuses it where its person has
	// not allowed agents.
	ByAgent bool
	// Behind are the jobs this batch would start in front of.
	Behind []capacity.Waiting
}

// Admission answers "may this batch start now". The production implementation
// is BrokerAdmission over capacity.Broker.Start, the capacity model's start
// rule; tests provide a fake. A start that is not Run is a hold, never an
// error: the batch waits and is asked again on a later tick. When the work
// does not admit itself, a start that is Run returns the lease holding its
// claims.
type Admission interface {
	Start(ctx context.Context, req StartRequest) (Lease, capacity.Start, error)
}

// AdmissionFunc adapts a function to Admission.
type AdmissionFunc func(ctx context.Context, req StartRequest) (Lease, capacity.Start, error)

// Start implements Admission.
func (f AdmissionFunc) Start(ctx context.Context, req StartRequest) (Lease, capacity.Start, error) {
	return f(ctx, req)
}

// StartBroker is the slice of capacity.Broker the adapter uses.
type StartBroker interface {
	Start(ctx context.Context, work capacity.Deferred, admit bool) (capacity.RenewableLease, capacity.Start, error)
}

// BrokerAdmission adapts capacity.Broker.Start to Admission.
type BrokerAdmission struct {
	broker StartBroker
	prefix string
}

// DefaultOwnerPrefix begins the ledger owner of every claim the queue takes.
const DefaultOwnerPrefix = "deferred"

// NewBrokerAdmission wraps a capacity broker. A nil broker is an error:
// silently starting work would defeat the point of the adapter. Claims are
// owned "<prefix>:<job owner>:<job ids>"; an empty prefix is "deferred".
func NewBrokerAdmission(broker StartBroker, prefix string) (*BrokerAdmission, error) {
	if broker == nil {
		return nil, errors.New("schedule: broker admission requires a capacity broker")
	}
	prefix = strings.Trim(strings.TrimSpace(prefix), ":")
	if prefix == "" {
		prefix = DefaultOwnerPrefix
	}
	return &BrokerAdmission{broker: broker, prefix: prefix}, nil
}

// Start asks the capacity model whether the batch may start. Unless the work
// admits itself, a start records its claims under one owner and returns them.
func (a *BrokerAdmission) Start(ctx context.Context, req StartRequest) (Lease, capacity.Start, error) {
	work := capacity.Deferred{
		Work: capacity.Work{
			OwnerID:   a.prefix + ":" + req.Owner + ":" + strings.Join(req.JobIDs, ","),
			Tier:      string(req.Tier),
			Demand:    req.Demand,
			NoReclaim: req.NoReclaim,
		},
		Run:       req.Run,
		NotBefore: req.NotBefore,
		Prompt:    req.Prompt,
		ByAgent:   req.ByAgent,
		Behind:    req.Behind,
	}
	if req.Deadline != nil {
		work.Deadline = *req.Deadline
	}
	lease, start, err := a.broker.Start(ctx, work, !req.SelfAdmits)
	if err != nil || !start.Run || lease == nil {
		return nil, start, err
	}
	return lease, start, nil
}

type releasedLease struct{}

func (releasedLease) Release(context.Context) error { return nil }
