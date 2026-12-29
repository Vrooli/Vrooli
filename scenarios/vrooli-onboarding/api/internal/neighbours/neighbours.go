// Package neighbours asks other apps on this computer what only they know: where
// copies go, when it is quiet, who does the work. A question never wakes an app;
// one that does not answer is simply not known. Only work a person asked for does.
package neighbours

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
)

// App is another app on this computer.
type App struct {
	ID string
	// Address returns where the app answers now.
	Address func(ctx context.Context, id string) (string, error)
	// Wake starts the app for work a person asked for. Rests says that it only
	// sleeps, so Wake would work. Both are left out where nothing may be woken.
	Wake   func(ctx context.Context, id string) error
	Rests  func(ctx context.Context, id string) bool
	Client *http.Client
}

// ErrSilent says that the app is not there or does not answer.
var ErrSilent = errors.New("the app does not answer")

// Resolve gives a local relay the address of this app only. A relay uses the
// same wake and address checks as direct calls.
func (a App) Resolve(ctx context.Context, id string) (string, error) {
	if id == "" || id != a.ID {
		return "", ErrSilent
	}
	return a.base(ctx)
}

func (a App) base(ctx context.Context) (string, error) {
	address, err := a.now(ctx)
	if err == nil || a.Wake == nil {
		return address, err
	}
	if err := a.Wake(ctx, a.ID); err != nil {
		return "", errors.Join(ErrSilent, err)
	}
	return a.now(ctx)
}

// resting says that the app sleeps and will wake when work comes.
func (a App) resting(ctx context.Context) bool {
	if a.Rests == nil {
		return false
	}
	_, err := a.now(ctx)
	return err != nil && a.Rests(ctx, a.ID)
}

func (a App) now(ctx context.Context) (string, error) {
	address, err := a.Address(ctx, a.ID)
	if err != nil {
		return "", errors.Join(ErrSilent, err)
	}
	if address = strings.TrimRight(strings.TrimSpace(address), "/"); address == "" {
		return "", ErrSilent
	}
	return address, nil
}

func (a App) client() *http.Client {
	if a.Client != nil {
		return a.Client
	}
	return &http.Client{Timeout: time.Minute}
}

type requestKey struct{}

// WithRequest keeps the request a person made, so that their proof can go along
// when something is asked in their name.
func WithRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, r)))
	})
}

// inTheNameOfThePerson returns a client that brings the proof of whoever asked.
func (a App) inTheNameOfThePerson(ctx context.Context, auth func() authn.Config, procedure, scope string) (*authn.LocalClient, error) {
	request, _ := ctx.Value(requestKey{}).(*http.Request)
	if request != nil {
		request = request.WithContext(ctx)
	}
	return auth().LocalClientFor(request, a.ID, procedure, scope, a.Address)
}
