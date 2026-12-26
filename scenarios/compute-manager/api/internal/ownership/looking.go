package ownership

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/api-core/provenance"
)

// place is where a request was made, as far as the request itself can tell.
type place int

const (
	elsewhere place = iota
	atHomeOnly
	thisComputer
)

type placeKey struct{}

func placeOf(ctx context.Context) place {
	at, _ := ctx.Value(placeKey{}).(place)
	return at
}

// AtHome marks requests that may look without a sign-in: those made on this
// computer itself and those of a device in the home network. One that came
// through a tunnel or from any other address is not marked.
//
// Where a request comes from is only as good as the page servers in front. One
// that passes a call on without saying where it came from, also another app's
// that embeds this one, makes a caller elsewhere look like a program on this
// computer, and nothing in the request that arrives here proves otherwise. Every
// page server must name its caller (packages/api-base, client-address.ts). Money
// never rests on this mark: it needs the verified owner.
func AtHome(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := elsewhere
		switch {
		case fromHere(r):
			at = thisComputer
		case fromHome(r):
			at = atHomeOnly
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), placeKey{}, at)))
	})
}

// fromHere leaves out a call that Bridge brought from another computer. It
// arrives from this one's own address.
func fromHere(r *http.Request) bool { return authn.FromThisComputer(r) && !nodecaller.Carried(r) }

// OurPages refuses a call that a web page of somebody else makes. A browser adds
// the cookie, the tunnel's proof and this computer's address by itself, and it
// says which page asks. A proof in a header of its own is only there when the
// caller put it there, so that one passes.
func OurPages(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		given := r.Header.Get("Authorization") != "" || r.Header.Get("X-Vrooli-Local-Session") != ""
		if !given && len(r.Header.Values("Origin")) != 0 && !apihttp.MatchesWebSocketOrigin(r) {
			_ = connect.NewErrorWriter().Write(w, r, connect.NewError(connect.CodePermissionDenied, errors.New("this page may not ask that")))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ChangesHere says whether a request without proof may change something free as
// the person at this computer. A device at home may only look.
func ChangesHere(r *http.Request) error {
	if fromHere(r) {
		return nil
	}
	return authn.ErrHumanRequired
}

// LooksHere says whether a request may see what another app shows the person at
// this computer. That app sees every call come from here, so an account that may
// read this app is not enough from elsewhere. The owner is, also through their
// own tunnel, whose proof is good for this app only. A device at home is not:
// that app shows it less than the person here.
func LooksHere(r *http.Request) error {
	if Owns(r.Context()) {
		return nil
	}
	return ChangesHere(r)
}

// Looking opens these procedures to a request AtHome marked, to the
// owner and to people the operator's own tunnel lets in. They cover the
// whole provider account, so another tenant's grant does not reach them.
// Everything else needs the verified owner.
func Looking(procedures ...string) connect.HandlerOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if !slices.Contains(procedures, req.Spec().Procedure) {
				if err := RequireProviderOperator(ctx, req.Header()); err != nil {
					return nil, err
				}
			} else if placeOf(ctx) == elsewhere {
				if err := admitted(ctx); err != nil {
					return nil, err
				}
			}
			return next(ctx, req)
		}
	}))
}

// Here guards a look that does more than read, such as asking a provider with
// the stored key. It is free at this computer. Everybody else must be the owner.
func Here(ctx context.Context, header http.Header) error {
	if placeOf(ctx) == thisComputer {
		return nil
	}
	return RequireProviderOperator(ctx, header)
}

// SeesCommands says whether a caller may read what somebody typed for a task. A
// command can hold a password, so a device at home does not see it, and neither
// does an account that may only read this app.
func SeesCommands(ctx context.Context) bool {
	return placeOf(ctx) == thisComputer || Owns(ctx) || provenance.FromContext(ctx).IsVerifiedAgent()
}

func admitted(ctx context.Context) error {
	if _, err := Human(ctx); err != nil {
		return err
	}
	if p, err := authn.RequireHuman(ctx); err != nil || p.Source != identity.SourceCloudflareAccess && !Owns(ctx) {
		return connect.NewError(connect.CodePermissionDenied, errors.New("only the person who runs this installation may see its provider accounts"))
	}
	return nil
}
