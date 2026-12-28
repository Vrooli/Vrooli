// Package access keeps questions for more rights on this computer until a person
// here answers, and brings the answer back. It never answers itself.
package access

import (
	"context"
	"log"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/platform-go/nodestate"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	lookEvery = 3 * time.Second
	// restAfter is how long the control plane is left alone when it did not take
	// an answer.
	restAfter   = 30 * time.Second
	callTimeout = 10 * time.Second
	// Longer words than these are cut: they are shown to a person.
	mostWords = 280
	mostName  = 120
)

// Reporter is the part of the control plane that takes answers.
type Reporter interface {
	ReportAnswer(context.Context, *connect.Request[accessv1.ReportAnswerRequest]) (*connect.Response[accessv1.ReportAnswerResponse], error)
}

type Config struct {
	NodeID   string
	StateDir string
	Reporter Reporter
	// Headers prove which node calls.
	Headers func() http.Header
	Logger  *log.Logger
	Now     func() time.Time
}

type Keeper struct {
	cfg Config
	// notBefore and said belong to look.
	notBefore time.Time
	said      string
}

func New(cfg Config) *Keeper {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Keeper{cfg: cfg}
}

// Handle keeps a question from the control plane, or forgets one that is over.
func (k *Keeper) Handle(ctx context.Context, ask *channelv1.AccessAsk) {
	if ask.GetWithdrawn() {
		k.say("forget", ask.GetAskId(), nodestate.ForgetAccessAsk(k.cfg.StateDir, ask.GetAskId()))
		return
	}
	err := nodestate.KeepAccessAsk(k.cfg.StateDir, nodestate.AccessAsk{
		ID: ask.GetAskId(), Level: ask.GetLevel(), Reason: plain(ask.GetReason(), mostWords), AskedBy: plain(ask.GetAskedBy(), mostName),
		AskedAt: ask.GetAskedAt().AsTime(), ExpiresAt: ask.GetExpiresAt().AsTime(),
	})
	if err == nil {
		err = k.report(ctx, &accessv1.ReportAnswerRequest{AskId: ask.GetAskId(), NodeId: k.cfg.NodeID})
	}
	k.say("keep", ask.GetAskId(), err)
}

// Run brings every answer back, as often as it takes, and forgets what is over.
func (k *Keeper) Run(ctx context.Context) {
	if k.cfg.StateDir == "" {
		return
	}
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		k.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (k *Keeper) look(ctx context.Context) {
	entries, err := nodestate.AccessAsks(k.cfg.StateDir)
	if err != nil {
		k.say("list", "", err)
		return
	}
	now := k.cfg.Now()
	for _, entry := range entries {
		switch {
		case entry.Answer != nil:
			if now.Before(k.notBefore) {
				continue
			}
			err = k.report(ctx, &accessv1.ReportAnswerRequest{
				AskId: entry.ID, NodeId: k.cfg.NodeID, Allowed: entry.Answer.Allowed,
				AnsweredBy: entry.Answer.AnsweredBy, AnsweredAt: timestamppb.New(entry.Answer.AnsweredAt),
			})
			// Not found: the control plane no longer knows the question.
			if err == nil || connect.CodeOf(err) == connect.CodeNotFound {
				err = nodestate.ForgetAccessAsk(k.cfg.StateDir, entry.ID)
			}
			if err != nil {
				k.notBefore = now.Add(restAfter)
				if err.Error() == k.said {
					continue
				}
				k.said = err.Error()
			}
		case !now.Before(entry.ExpiresAt):
			err = nodestate.ForgetAccessAsk(k.cfg.StateDir, entry.ID)
		default:
			continue
		}
		k.say("answer", entry.ID, err)
	}
}

func (k *Keeper) report(ctx context.Context, answer *accessv1.ReportAnswerRequest) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	request := connect.NewRequest(answer)
	for name, values := range k.cfg.Headers() {
		for _, value := range values {
			request.Header().Add(name, value)
		}
	}
	_, err := k.cfg.Reporter.ReportAnswer(ctx, request)
	return err
}

func (k *Keeper) say(what, id string, err error) {
	if err != nil && k.cfg.Logger != nil {
		k.cfg.Logger.Printf("access: %s ask %q: %v", what, id, err)
	}
}

// plain keeps words on one line and to a length.
func plain(text string, most int) string {
	var kept []rune
	for _, r := range text {
		if len(kept) == most {
			break
		}
		if r < ' ' || r == 0x7f || r == '\u2028' || r == '\u2029' || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') {
			r = ' '
		}
		kept = append(kept, r)
	}
	return string(kept)
}
