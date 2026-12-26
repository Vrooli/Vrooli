package measures

import (
	"context"
	"time"

	"audio-tools/internal/logx"
	"audio-tools/internal/store"

	"audio-tools/internal/byokstore"
)

type BYOKCounter interface {
	CountCreatedBetween(context.Context, time.Time, time.Time) (int64, error)
}

type SpeakerCounter interface {
	CountCreatedBetween(context.Context, time.Time, time.Time) (int64, error)
}

type WakewordCounter interface {
	CountCreatedBetween(context.Context, time.Time, time.Time) (int64, error)
}

type Logger interface {
	Printf(string, ...any)
}

var (
	_ BYOKCounter             = (*byokstore.Store)(nil)
	_ SpeakerCounter          = (*store.SpeakerStore)(nil)
	_ WakewordCounter         = (*store.WakeWordStore)(nil)
	_ Logger                  = (logx.Logger)(nil)
)
