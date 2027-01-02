package rental

import (
	"context"

	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Rental reads one rental.
func (e *Engine) Rental(ctx context.Context, actor Actor, id string) (*Rental, error) {
	r, err := e.load(ctx, e.DB, id)
	if err == nil && !actor.may(r.Owner) {
		return nil, ErrNotFound
	}
	return r, err
}

// Rentals lists what is not over, and with ended also what is, newest first.
func (e *Engine) Rentals(ctx context.Context, actor Actor, ended bool) ([]*Rental, error) {
	return e.rentals(ctx, e.DB, `WHERE (? OR owner=?) AND (? OR state NOT IN ('ended','never_started')) ORDER BY created_at DESC,id`, actor.Everything, actor.Owner, ended)
}

// Ended lists receipts, newest first.
func (e *Engine) Ended(ctx context.Context, actor Actor, most int) ([]*rentalv1.Receipt, error) {
	if most <= 0 || most > 500 {
		most = 100
	}
	list, err := e.rentals(ctx, e.DB, `WHERE (? OR owner=?) AND state='ended' ORDER BY julianday(ended_at) DESC,id LIMIT ?`, actor.Everything, actor.Owner, most)
	if err != nil {
		return nil, err
	}
	out := make([]*rentalv1.Receipt, 0, len(list))
	for _, r := range list {
		out = append(out, e.receipt(ctx, r))
	}
	return out, nil
}

// Receipt is the proof for one rental, also while it is still ending.
func (e *Engine) Receipt(ctx context.Context, actor Actor, id string) (*rentalv1.Receipt, error) {
	r, err := e.Rental(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	return e.receipt(ctx, r), nil
}

// broughtBack finds the computer that has these files now. One that never came
// on, ended before they arrived, or lost them again, leaves the kept copy as the
// one to bring back.
func (e *Engine) broughtBack(ctx context.Context, r *Rental) (*Rental, error) {
	since, err := e.rentals(ctx, e.DB, `WHERE json_extract(detail_json,'$.files_from')=? ORDER BY created_at DESC`, r.ID)
	if err != nil {
		return nil, err
	}
	for _, next := range since {
		if !next.State.Over() || next.State == Ended && next.Files.State == "copied" && !next.FilesBackAt.IsZero() {
			return next, nil
		}
	}
	return nil, nil
}

func (e *Engine) receipt(ctx context.Context, r *Rental) *rentalv1.Receipt {
	out := &rentalv1.Receipt{RentalId: r.ID, ComputerName: r.Name, ProviderName: r.Provider, Hardware: r.Hardware(), StartedAt: timestamppb.New(r.from()), Cost: r.Cost, AtMost: r.AtMost, Basis: r.Basis, TaskTitles: r.TaskTitles, EndedBy: r.EndedBy}
	if account, err := e.account(ctx, r.Provider); err == nil && account.Name != "" {
		out.ProviderName = account.Name
	}
	if !r.EndedAt.IsZero() {
		out.EndedAt = timestamppb.New(r.EndedAt)
	}
	out.ReallyGone = r.State == Ended && len(r.Resources) > 0
	for _, o := range r.Resources {
		fact := &rentalv1.GoneFact{Kind: string(o.Kind), ProviderResourceId: o.Resource.ID, ConfirmedBy: o.ConfirmedBy}
		if o.GoneAt.IsZero() {
			out.ReallyGone = false
		} else {
			fact.ConfirmedGoneAt = timestamppb.New(o.GoneAt)
		}
		out.Gone = append(out.Gone, fact)
	}
	// Files at the provider are still something of yours that is there.
	if r.Files.State == "waiting" {
		out.ReallyGone = false
	}
	out.Files = &rentalv1.FilesFact{State: r.Files.State, Place: r.Files.Place, Bytes: r.Files.Bytes}
	if r.Purpose == ForPerson && r.State != NeverStarted {
		out.Files.Folders, out.Files.LeftOut = r.folders(), notCopied
	}
	out.Files.Reason, out.Files.ReasonCode, out.Files.CauseCode = r.Files.Reason, r.Files.Code, r.Files.Cause
	if !r.Files.MadeAt.IsZero() {
		out.Files.MadeAt = timestamppb.New(r.Files.MadeAt)
	}
	for _, t := range r.Theirs {
		out.Files.Disks = append(out.Files.Disks, &rentalv1.DiskLeft{Kind: string(t.Kind), Id: t.ID, Name: t.Name, Bytes: t.Bytes, Monthly: t.Monthly})
	}
	if !r.Files.KeptUntil.IsZero() {
		out.Files.KeptUntil = timestamppb.New(r.Files.KeptUntil)
	}
	out.CanBringBack = r.State == Ended && r.Files.State == "copied" && r.Files.KeptUntil.After(e.now()) && e.Copier != nil && offered(e, r.Provider)
	if out.CanBringBack {
		back, err := e.broughtBack(ctx, r)
		out.CanBringBack = err == nil && back == nil
	}
	return out
}

func offered(e *Engine, providerID string) bool {
	from, err := e.provider(providerID)
	_, ok := from.(provider.OfferSource)
	return err == nil && ok
}
