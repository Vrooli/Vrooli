package computers

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// waitsFor is how long a change waits for a computer that sleeps.
	waitsFor = 7 * 24 * time.Hour
	// toldFor is how long the message stays that a change was dropped.
	toldFor = 30 * 24 * time.Hour
	// tryAgain is the pause after a change could not be made.
	tryAgain = 15 * time.Minute
	// maxWaiting keeps one computer from collecting changes without end.
	maxWaiting = 100
	troubleOld = "The computer slept for 7 days, so this was not done."
	// troubleRevoked says that the computer left the list or its connection was
	// revoked, so queued work must not run if it ever comes back.
	troubleRevoked = "This computer is no longer connected, so this was not done."
)

// Changes are planned and made on another computer.
type Changes interface {
	Plan(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error)
	Apply(ctx context.Context, plan, digest, key string) (string, error)
	Change(ctx context.Context, id string) (*libraryv1.GetChangeResponse, error)
}

// waiting is one change for a computer that sleeps. It holds what the person
// wishes and no plan: that is made when the computer is awake and can say what
// the wish would do.
type waiting struct {
	ID       string            `json:"id"`
	Key      string            `json:"key"`
	Target   string            `json:"target"`
	Sentence string            `json:"sentence"`
	Wishes   []json.RawMessage `json:"wishes"`
	Queued   time.Time         `json:"queued"`
	Until    time.Time         `json:"until"`
	Trouble  string            `json:"trouble,omitempty"`
	Dropped  bool              `json:"dropped,omitempty"`
	// Again is when a change that could not be made is tried next.
	Again time.Time `json:"again,omitzero"`

	// The plan that was agreed to there, kept before it is sent. When the answer
	// is lost, the same plan is sent again, and is made only once.
	Plan    string `json:"plan,omitempty"`
	Digest  string `json:"digest,omitempty"`
	Attempt int    `json:"attempt,omitempty"`
	Change  string `json:"change,omitempty"`
}

// changeable is the current right to change a computer. A computer that still
// sleeps, lost its read grant, or had its level reduced cannot make queued work.
func changeable(computer Joined) error {
	if !computer.MayAsk || computer.Level != computersv1.Level_LEVEL_ANYTHING {
		return no(NotNow, computer.Name+" does not let you change anything from here.")
	}
	return nil
}

func (w waiting) wire() *computersv1.Waiting {
	return &computersv1.Waiting{Id: w.ID, Target: w.Target, Sentence: w.Sentence, QueuedAt: timestamppb.New(w.Queued), DroppedAt: timestamppb.New(w.Until), Trouble: w.Trouble, Dropped: w.Dropped}
}

// Queue keeps a change until its computer is awake.
func (s *Service) Queue(ctx context.Context, target string, wishes []*libraryv1.Wish, key string) (*computersv1.Waiting, error) {
	if target == Here {
		return nil, no(NotNow, "This computer is awake. Change it right away.")
	}
	one, err := s.find(ctx, target)
	if err != nil {
		return nil, err
	}
	if err := changeable(one); err != nil {
		return nil, err
	}
	now := s.Now()
	added := waiting{ID: "waiting-" + rand.Text(), Key: key, Target: target, Queued: now, Until: now.Add(waitsFor)}
	for _, wish := range wishes {
		data, err := protojson.Marshal(wish)
		if err != nil {
			return nil, err
		}
		added.Wishes = append(added.Wishes, data)
	}
	added.Sentence = s.say(ctx, target, wishes)
	err = s.waiting.change(ctx, func(all *[]waiting) error {
		if at := slices.IndexFunc(*all, func(old waiting) bool { return old.Key == key }); at >= 0 {
			if old := (*all)[at]; old.Target != target || old.Sentence != added.Sentence {
				return no(Changed, "This was already used for another change. Ask again.")
			}
			added = (*all)[at]
			return nil
		}
		if len(*all) >= maxWaiting {
			return no(NotNow, "Too many changes are waiting already. Take some away first.")
		}
		*all = append(*all, added)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.wakeWork()
	return added.wire(), nil
}

// Waiting lists what waits, in the order it will be done, and what was dropped.
func (s *Service) Waiting(ctx context.Context, target string) ([]*computersv1.Waiting, error) {
	all, err := s.waiting.read(ctx)
	if err != nil {
		return nil, err
	}
	var answer []*computersv1.Waiting
	for _, one := range all {
		if target == "" || one.Target == target {
			answer = append(answer, one.wire())
		}
	}
	return answer, nil
}

// Cancel takes one change away. One that is being made cannot be stopped here.
func (s *Service) Cancel(ctx context.Context, id string) error {
	return s.waiting.change(ctx, func(all *[]waiting) error {
		at := slices.IndexFunc(*all, func(one waiting) bool { return one.ID == id })
		if at < 0 {
			return no(NotFound, "This change does not wait any more. It was done, or taken away.")
		}
		if (*all)[at].Plan != "" {
			return no(NotNow, "This change is being made right now.")
		}
		*all = slices.Delete(*all, at, at+1)
		return nil
	})
}

// drop ends the waiting of changes that are too old, with a message.
func (s *Service) drop(ctx context.Context) ([]waiting, error) {
	all, err := s.waiting.read(ctx)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	late := func(one waiting) bool { return !one.Dropped && one.Plan == "" && !now.Before(one.Until) }
	told := func(one waiting) bool { return one.Dropped && !now.Before(one.Until.Add(toldFor)) }
	if !slices.ContainsFunc(all, func(one waiting) bool { return late(one) || told(one) }) {
		return all, nil
	}
	err = s.waiting.change(ctx, func(doc *[]waiting) error {
		*doc = slices.DeleteFunc(*doc, told)
		for i := range *doc {
			if one := &(*doc)[i]; late(*one) {
				one.Dropped, one.Trouble = true, cmp.Or(one.Trouble, troubleOld)
			}
		}
		all = slices.Clone(*doc)
		return nil
	})
	return all, err
}

// dropRevoked denies queued work for a computer that is no longer joined. A
// revocation or removal must stop work before it starts and must not resume
// even if the same node id is seen again later.
func (s *Service) dropRevoked(ctx context.Context, joined []Joined) ([]waiting, error) {
	all, err := s.waiting.read(ctx)
	if err != nil {
		return nil, err
	}
	live := make(map[string]struct{}, len(joined))
	for _, one := range joined {
		live[one.ID] = struct{}{}
	}
	revoked := func(one waiting) bool {
		_, ok := live[one.Target]
		return !one.Dropped && !ok
	}
	if !slices.ContainsFunc(all, revoked) {
		return all, nil
	}
	err = s.waiting.change(ctx, func(doc *[]waiting) error {
		for i := range *doc {
			if one := &(*doc)[i]; revoked(*one) {
				one.Dropped, one.Trouble = true, cmp.Or(one.Trouble, troubleRevoked)
				one.Plan, one.Digest, one.Change = "", "", ""
			}
		}
		all = slices.Clone(*doc)
		return nil
	})
	return all, err
}

// deliver makes the changes of every computer that is awake, in order. One that
// cannot be made holds the ones behind it, because they may build on it.
func (s *Service) deliver(ctx context.Context) error {
	all, err := s.drop(ctx)
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(one waiting) bool { return one.Dropped })
	if len(all) == 0 {
		return nil
	}
	joined, err := s.Bridge.Joined(ctx)
	if err != nil {
		return err
	}
	if all, err = s.dropRevoked(ctx, joined); err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(one waiting) bool { return one.Dropped })
	for _, computer := range joined {
		if !computer.Online {
			continue
		}
		for _, one := range all {
			if one.Target != computer.ID {
				continue
			}
			if s.Now().Before(one.Again) {
				break
			}
			if err := changeable(computer); err != nil {
				if holdErr := s.hold(ctx, one, err); holdErr != nil {
					return holdErr
				}
				break
			}
			done, err := s.make(ctx, one, computer)
			if err != nil {
				return err
			}
			if !done {
				break
			}
		}
	}
	return nil
}

func (s *Service) edit(ctx context.Context, id string, edit func(*waiting)) error {
	return s.waiting.change(ctx, func(all *[]waiting) error {
		if at := slices.IndexFunc(*all, func(one waiting) bool { return one.ID == id }); at >= 0 {
			edit(&(*all)[at])
		}
		return nil
	})
}

// hold records why a queued change cannot be made and lets it be planned again
// later, with a new key.
func (s *Service) hold(ctx context.Context, one waiting, err error) error {
	slog.Info("a waiting change is held", "change", one.ID, "why", err)
	return s.edit(ctx, one.ID, func(w *waiting) {
		w.Trouble, w.Plan, w.Digest, w.Change = err.Error(), "", "", ""
		w.Attempt++
		w.Again = s.Now().Add(tryAgain)
	})
}

// make carries out one change. It answers false when the change has to wait on:
// the computer went silent, or something there is in the way.
func (s *Service) make(ctx context.Context, one waiting, computer Joined) (bool, error) {
	there := s.Changes(one.Target)
	held := func(err error) (bool, error) {
		if IsKind(err, Silent) || ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, s.hold(ctx, one, err)
	}
	if err := changeable(computer); err != nil {
		return held(err)
	}
	if one.Plan == "" {
		var wishes []*libraryv1.Wish
		for _, data := range one.Wishes {
			wish := &libraryv1.Wish{}
			if err := protojson.Unmarshal(data, wish); err != nil {
				return held(no(NotNow, "We cannot read this change any more. Take it away and ask again."))
			}
			wishes = append(wishes, wish)
		}
		plan, err := there.Plan(ctx, wishes)
		switch {
		case err != nil:
			return held(err)
		case len(plan.GetBlockers()) > 0:
			return held(no(NotNow, strings.Join(plan.GetBlockers(), " ")))
		case len(plan.GetWarnings()) > 0:
			// Nobody has read this yet, so nobody said yes to it.
			return held(no(NotNow, "Look at this one yourself first. "+strings.Join(plan.GetWarnings(), " ")))
		case len(plan.GetChanges()) == 0:
			return true, s.finish(ctx, one.ID)
		}
		one.Plan, one.Digest = plan.GetPlanId(), plan.GetPlanDigest()
		gone := true
		if err := s.edit(ctx, one.ID, func(w *waiting) { w.Plan, w.Digest, gone = one.Plan, one.Digest, false }); err != nil || gone {
			return false, err // The person took it away meanwhile.
		}
	}
	if one.Change == "" {
		// Rights can shrink between planning and applying; ask again only after
		// a fresh plan against what is allowed now.
		if err := changeable(computer); err != nil {
			return held(err)
		}
		change, err := there.Apply(ctx, one.Plan, one.Digest, fmt.Sprintf("%s-%d", one.ID, one.Attempt))
		if err != nil {
			return held(err)
		}
		one.Change = change
		if err := s.edit(ctx, one.ID, func(w *waiting) { w.Change = change }); err != nil {
			return false, err
		}
	}
	err := follow(ctx, there, one.Change, s.Every, s.Patience)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil {
		return held(err)
	}
	return true, s.finish(ctx, one.ID)
}

func (s *Service) finish(ctx context.Context, id string) error {
	return s.waiting.change(ctx, func(all *[]waiting) error {
		*all = slices.DeleteFunc(*all, func(one waiting) bool { return one.ID == id })
		return nil
	})
}

var modeWords = map[libraryv1.Mode]string{
	libraryv1.Mode_MODE_ALWAYS_ON: "%s stays on", libraryv1.Mode_MODE_WHEN_NEEDED: "%s runs when needed", libraryv1.Mode_MODE_PUT_AWAY: "%s is put away",
}

// say puts wishes into one sentence, without asking the computer that sleeps.
func (s *Service) say(ctx context.Context, target string, wishes []*libraryv1.Wish) string {
	name := func(id string) string { return s.NameOf(ctx, target, id) }
	var words []string
	for _, wish := range wishes {
		switch one := wish.GetWish().(type) {
		case *libraryv1.Wish_SetMode:
			words = append(words, fmt.Sprintf(cmp.Or(modeWords[one.SetMode.GetMode()], "%s changes"), name(one.SetMode.GetAppId())))
		case *libraryv1.Wish_AddApp:
			words = append(words, name(one.AddApp.GetAppId())+" is added")
		case *libraryv1.Wish_RemoveApp:
			if one.RemoveApp.GetDeleteData() {
				words = append(words, name(one.RemoveApp.GetAppId())+" is removed, with everything it keeps")
			} else {
				words = append(words, name(one.RemoveApp.GetAppId())+" is removed. What it keeps stays")
			}
		case *libraryv1.Wish_UpdateApp:
			words = append(words, name(one.UpdateApp.GetAppId())+" is updated")
		case *libraryv1.Wish_GoBack:
			words = append(words, name(one.GoBack.GetAppId())+" goes back to the version before")
		case *libraryv1.Wish_RestartApp:
			words = append(words, name(one.RestartApp.GetAppId())+" starts again")
		case *libraryv1.Wish_SetPart:
			words = append(words, name(one.SetPart.GetPartId())+" is turned "+map[bool]string{true: "on", false: "off"}[one.SetPart.GetOn()])
		case *libraryv1.Wish_SetRule:
			words = append(words, "A house rule changes")
		default:
			words = append(words, "The house changes")
		}
	}
	const named = 2
	if more := len(words) - named; more > 0 {
		words = append(words[:named], fmt.Sprintf("And %d more", more))
	}
	return strings.Join(words, ". ") + "."
}
