package rental

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// changes builds what each command besides rent asks for. The commands only look: what they
// show is done by apply.
var changes = map[string]func(cliapp.OperationContext) (*rentalv1.Change, error){
	"change-end": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		at, err := moment(ctx, "until")
		end := &rentalv1.ChangeEnd{EndsAt: at}
		keep, drop := ctx.BoolFlag("copy-files"), ctx.BoolFlag("no-copy")
		if keep || drop {
			end.CopyFiles = &keep
		}
		switch {
		case err != nil:
		case keep && drop:
			err = errors.New("give --copy-files or --no-copy, not both")
		case at == nil && end.CopyFiles == nil:
			// An empty time must never read as "no end".
			err = errors.New("--until is the new end time, such as 2027-01-02T15:00:00Z")
		}
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_ChangeEnd{ChangeEnd: end}}), err
	},
	"keep": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_Keep{Keep: &rentalv1.Keep{}}}), nil
	},
	"end": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{CopyFiles: ctx.BoolFlag("copy-files")}}}), nil
	},
	"end-after-tasks": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_EndAfterTasks{EndAfterTasks: &rentalv1.EndAfterTasks{Park: ctx.BoolFlag("park"), CopyFiles: ctx.BoolFlag("copy-files")}}}), nil
	},
	"stay": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_Stay{Stay: &rentalv1.Stay{}}}), nil
	},
	"park": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}}), nil
	},
	"bring-back": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		back := &rentalv1.BringBack{Keep: ctx.BoolFlag("keep")}
		var err error
		if back.Duration, err = length(ctx, "for"); err == nil && back.Keep == (back.Duration != nil) {
			err = errors.New("give --for with how long, or --keep")
		}
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_BringBack{BringBack: back}}), err
	},
	"move": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		at, err := moment(ctx, "start")
		return on(ctx, &rentalv1.Change{Action: &rentalv1.Change_MoveToSmaller{MoveToSmaller: &rentalv1.MoveToSmaller{OfferId: ctx.Positional("offer"), StartAt: at}}}), err
	},
	"change-rounds": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		rounds := &rentalv1.ChangeRounds{ApprovalId: ctx.Positional("operation"), LeaveOutRest: ctx.BoolFlag("leave-out-rest")}
		var err error
		if rounds.Add, err = moments(ctx, "add"); err != nil {
			return nil, err
		}
		if rounds.LeaveOut, err = moments(ctx, "leave-out"); err != nil {
			return nil, err
		}
		if len(rounds.Add)+len(rounds.LeaveOut) == 0 && !rounds.LeaveOutRest {
			return nil, errors.New("give --add, --leave-out or --leave-out-rest")
		}
		return &rentalv1.Change{Action: &rentalv1.Change_ChangeRounds{ChangeRounds: rounds}}, nil
	},
	"delete-leftover": func(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
		return &rentalv1.Change{Action: &rentalv1.Change_DeleteLeftover{DeleteLeftover: &rentalv1.DeleteLeftover{LeftoverId: ctx.Positional("id")}}}, nil
	},
}

// on names the computer. A bare rental id is taken for what it is.
func on(ctx cliapp.OperationContext, change *rentalv1.Change) *rentalv1.Change {
	change.ComputerId = ctx.Positional("computer")
	if change.ComputerId != "" && !strings.Contains(change.ComputerId, ":") {
		change.ComputerId = "rental:" + change.ComputerId
	}
	return change
}

func rent(ctx cliapp.OperationContext) (*rentalv1.Change, error) {
	order := &rentalv1.Rent{OfferId: ctx.Positional("offer"), Name: ctx.Flag("name")}
	if ctx.BoolFlag("no-copy") {
		order.CopyFiles = new(bool)
	}
	duration, err := length(ctx, "for")
	if err != nil {
		return nil, err
	}
	expected, err := length(ctx, "expected")
	if err != nil {
		return nil, err
	}
	most, err := length(ctx, "at-most")
	if err != nil {
		return nil, err
	}
	tasks, terms := ctx.FlagValues("task"), 0
	if duration != nil {
		order.Term, terms = &rentalv1.Rent_Duration{Duration: duration}, terms+1
	}
	if ctx.BoolFlag("keep") {
		order.Term, terms = &rentalv1.Rent_Keep{Keep: true}, terms+1
	}
	if len(tasks) > 0 {
		order.Term, terms = &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: tasks, Expected: expected, AtMost: most}}, terms+1
	}
	if terms != 1 {
		return nil, errors.New("give exactly one of --for, --task or --keep")
	}
	if len(tasks) == 0 && (expected != nil || most != nil) {
		return nil, errors.New("--expected and --at-most go with --task")
	}
	if order.StartAt, err = moment(ctx, "start"); err != nil {
		return nil, err
	}
	if order.Rounds, err = moments(ctx, "round"); err != nil {
		return nil, err
	}
	if len(order.Rounds) > 0 {
		if len(tasks) == 0 {
			return nil, errors.New("--round goes with --task")
		}
		order.GetForTasks().Repeats = true
	}
	return &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: order}}, nil
}

// length reads a time span such as 90m, 2h or 3d. Nothing given is nil.
func length(ctx cliapp.OperationContext, flag string) (*durationpb.Duration, error) {
	raw := strings.TrimSpace(ctx.Flag(flag))
	if raw == "" {
		if ctx.FlagProvided(flag) {
			return nil, fmt.Errorf("--%s needs a time span, such as 2h", flag)
		}
		return nil, nil
	}
	unit := time.Duration(1)
	parse := raw
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		parse, unit = days+"h", 24
	}
	span, err := time.ParseDuration(parse)
	if err != nil || span <= 0 || span > 10*365*24*time.Hour/unit {
		return nil, fmt.Errorf("--%s is a time span such as 90m, 2h or 3d", flag)
	}
	return durationpb.New(span * unit), nil
}

// moment reads one exact time. Nothing given is nil.
func moment(ctx cliapp.OperationContext, flag string) (*timestamppb.Timestamp, error) {
	if raw := strings.TrimSpace(ctx.Flag(flag)); raw != "" {
		return exact(flag, raw)
	}
	return nil, nil
}

// moments reads a flag that is given once for each time.
func moments(ctx cliapp.OperationContext, flag string) ([]*timestamppb.Timestamp, error) {
	var out []*timestamppb.Timestamp
	for _, raw := range ctx.FlagValues(flag) {
		at, err := exact(flag, strings.TrimSpace(raw))
		if err != nil {
			return nil, err
		}
		out = append(out, at)
	}
	return out, nil
}

func exact(flag, raw string) (*timestamppb.Timestamp, error) {
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil || at.Unix() <= 0 {
		return nil, fmt.Errorf("--%s is a time with its zone, such as 2027-01-02T15:00:00Z", flag)
	}
	return timestamppb.New(at), nil
}

func number(ctx cliapp.OperationContext, flag string) (float64, error) {
	raw := strings.TrimSpace(ctx.Flag(flag))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(value >= 0 && value < 1e6) {
		return 0, fmt.Errorf("--%s is a number", flag)
	}
	return value, nil
}

func when(at *timestamppb.Timestamp) string {
	return at.AsTime().Local().Format("2 January 2006 15:04 MST")
}
