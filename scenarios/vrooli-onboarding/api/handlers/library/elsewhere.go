package library

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/proto"
)

// remember keeps the Home of every other computer, and answers with it when that
// computer does not answer. It stands around the interceptor that calls it.
func remember(memory *library.Remembered) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			asked, ok := request.Any().(*libraryv1.GetOverviewRequest)
			if !ok || request.Spec().Procedure != libraryconnect.LibraryServiceGetOverviewProcedure || isHere(asked.GetTarget()) {
				return next(ctx, request)
			}
			response, err := next(ctx, request)
			if err == nil {
				if keepErr := keep(ctx, memory, asked.GetTarget(), response.Any()); keepErr != nil {
					slog.Warn("a computer is not remembered", "computer", asked.GetTarget(), "error", keepErr)
				}
				return response, nil
			}
			silent := connect.CodeOf(err) == connect.CodeUnavailable || connect.CodeOf(err) == connect.CodeDeadlineExceeded
			// The other computer did not check who asks, so this one does.
			if principal, known := identity.PrincipalFromContext(ctx); !silent || !known || !principal.IsHuman() || !principal.IsVerified() {
				return nil, err
			}
			last, lastErr := memory.Last(ctx, asked.GetTarget())
			if lastErr != nil {
				if !errors.Is(lastErr, os.ErrNotExist) {
					slog.Warn("the memory of a computer cannot be read", "computer", asked.GetTarget(), "error", lastErr)
				}
				return nil, err
			}
			return connect.NewResponse(last), nil
		}
	})
}

// keep stores an answer.
func keep(ctx context.Context, memory *library.Remembered, target string, answer any) error {
	overview := &libraryv1.GetOverviewResponse{}
	if err := readAs(answer, overview); err != nil {
		return err
	}
	return memory.Keep(ctx, target, overview)
}

// readAs reads an answer of another computer as the message it is. The call there
// knows it only by its description.
func readAs(answer any, into proto.Message) error {
	message, ok := answer.(proto.Message)
	if !ok {
		return errors.New("the answer is not a message")
	}
	data, err := proto.Marshal(message)
	if err != nil {
		return err
	}
	return proto.Unmarshal(data, into)
}

func isHere(target string) bool { return target == "" || target == "local" }
