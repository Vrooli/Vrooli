package session

import (
	"context"
	"maps"
)

// PreSpawnFunc runs with a freshly assigned session id at the single moment
// after the id is known but BEFORE the session's PTY environment is built. It
// exists so a caller that needs a per-session side effect reflected in the
// spawned process environment (e.g. minting and stashing a human-owner
// delegation that the env builder then reads back by session id) can run it at
// exactly the right point in the create flow. It must be synchronous and
// best-effort: it is invoked inline and its result is never inspected, so it
// can never fail or block a session launch.
type PreSpawnFunc func(sessionID string)

type preSpawnHookKey struct{}

// WithPreSpawnHook returns a context carrying a hook the manager invokes with
// the new session id immediately before building the PTY environment. A nil fn
// is a no-op. It is deliberately context-scoped (not manager state) so the hook
// is bound to exactly one create request and cannot leak across concurrent
// creates.
func WithPreSpawnHook(ctx context.Context, fn PreSpawnFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, preSpawnHookKey{}, fn)
}

// ChainPreSpawnHook appends a create-scoped action while preserving any hook
// installed by the caller. Hooks run in insertion order before the PTY
// environment is assembled.
func ChainPreSpawnHook(ctx context.Context, fn PreSpawnFunc) context.Context {
	if fn == nil {
		return ctx
	}
	previous, _ := preSpawnHookFromContext(ctx)
	return context.WithValue(ctx, preSpawnHookKey{}, PreSpawnFunc(func(sessionID string) {
		if previous != nil {
			previous(sessionID)
		}
		fn(sessionID)
	}))
}

// preSpawnHookFromContext returns the create-scoped pre-spawn hook when one is
// present.
func preSpawnHookFromContext(ctx context.Context) (PreSpawnFunc, bool) {
	fn, ok := ctx.Value(preSpawnHookKey{}).(PreSpawnFunc)
	return fn, ok && fn != nil
}

// LocalLaunchEnvironment supplies per-create settings once the manager has
// assigned a pane ID. Unlike the manager-wide defaults, it cannot affect a
// concurrent shell or be passed to a remote backend.
type LocalLaunchEnvironment func(sessionID string) map[string]string
type localLaunchEnvironmentKey struct{}

func WithLocalLaunchEnvironment(ctx context.Context, build LocalLaunchEnvironment) context.Context {
	if previous, _ := ctx.Value(localLaunchEnvironmentKey{}).(LocalLaunchEnvironment); previous != nil && build != nil {
		next := build
		build = func(id string) map[string]string {
			env := make(map[string]string)
			maps.Copy(env, previous(id))
			maps.Copy(env, next(id))
			return env
		}
	}
	return context.WithValue(ctx, localLaunchEnvironmentKey{}, build)
}
