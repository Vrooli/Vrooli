// Package limit holds the computer that this one joined to the limit that a
// person here set. Without a limit it may do everything, and nothing is read.
package limit

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/platform-go/nodestate"
)

const (
	// lookEvery is how soon a limit that is set stops what is running.
	lookEvery = 2 * time.Second
	// catalogFor is how long the apps' manifests are not read again.
	catalogFor = 10 * time.Minute
)

// Need is the lowest level that something takes. It is asked only when there is
// a limit.
type Need func() string

// Always is a need that does not depend on the apps here.
func Always(level string) Need { return func() string { return level } }

// Guard decides at every step, so a limit counts at once and without a restart.
// Without a folder there is no limit.
type Guard struct {
	// ManagedConnection is a fixed ceiling for the installed inventory
	// connection, including while local access settings are being changed.
	ManagedConnection bool

	// StateDir is the agent's folder, where the limit is kept.
	StateDir string
	// Root is the Vrooli of this computer. Its apps say what their calls do.
	Root   string
	Logger *log.Logger
	// Changed is called by Run after the level became another one. It is
	// optional, and set before Run.
	Changed func()

	mu      sync.Mutex
	held    map[int]*hold
	next    int
	catalog scopecatalog.Catalog
	readAt  time.Time
	said    string
	seen    string // The level enforce found last.
}

type hold struct {
	need Need
	stop func(error)
}

// Refusal is the sentence for whoever asked, on the other computer.
type Refusal struct{ Level string }

func (r Refusal) Error() string {
	return nodestate.LimitedHere + `it allows "` + r.Level + `". Somebody there can allow more`
}

// Level is what counts now.
func (g *Guard) Level() string {
	if g.ManagedConnection {
		return nodestate.LevelLook
	}

	level, err := nodestate.AllowedLevel(g.StateDir)
	g.mu.Lock()
	defer g.mu.Unlock()
	said := ""
	if err != nil {
		said = err.Error()
	}
	if said != g.said && said != "" && g.Logger != nil {
		g.Logger.Printf("limit: %s", said)
	}
	g.said = said
	return level
}

// Allows answers nil, or a Refusal.
func (g *Guard) Allows(need Need) error { return allows(g.Level(), need) }

func allows(level string, need Need) error {
	if level == nodestate.LevelFull || slices.Index(nodestate.Levels(), need()) <= slices.Index(nodestate.Levels(), level) {
		return nil
	}
	return Refusal{Level: level}
}

// Hold is Allows for something that goes on: a limit set later calls stop. The
// caller releases it at its end.
func (g *Guard) Hold(need Need, stop func(error)) (release func(), err error) {
	g.mu.Lock()
	if g.held == nil {
		g.held = map[int]*hold{}
	}
	g.next++
	id := g.next
	g.held[id] = &hold{need: need, stop: stop}
	g.mu.Unlock()
	release = func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.held, id)
	}
	// Held first and asked then, so nothing slips in between.
	if err := g.Allows(need); err != nil {
		release()
		return func() {}, err
	}
	return release, nil
}

// Run stops what a new limit no longer allows, until the context ends.
func (g *Guard) Run(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		g.enforce()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (g *Guard) enforce() {
	level := g.Level()
	g.mu.Lock()
	changed := g.seen != "" && g.seen != level
	g.seen = level
	g.mu.Unlock()
	if changed && g.Changed != nil {
		g.Changed()
	}
	if level == nodestate.LevelFull {
		return
	}
	g.mu.Lock()
	held := make([]*hold, 0, len(g.held))
	for _, one := range g.held {
		held = append(held, one)
	}
	g.mu.Unlock()
	for _, one := range held {
		if err := allows(level, one.need); err != nil {
			one.stop(err)
		}
	}
}

// levels say what an effect takes. Any other effect takes full control.
var levels = map[scopecatalog.Effect]string{scopecatalog.EffectRead: nodestate.LevelLook, scopecatalog.EffectWrite: nodestate.LevelOperate}

// Command is what a command takes, by the manifest of its app on this computer.
// The arguments count too, because they can name a command inside a group.
func (g *Guard) Command(scenario, command string, args []string) Need {
	return func() string {
		catalog := g.manifests()
		words := strings.Join(append(strings.Fields(command), args...), " ")
		var names []string
		for _, name := range []string{words, scenario + " " + words} {
			if name == words || scenario != "" {
				names = append(names, name)
			}
		}
		longest := ""
		for _, scope := range catalog.Scopes {
			for _, name := range names {
				if verb := scope.Verb(); len(verb) > len(longest) && begins(name, verb) {
					longest = verb
				}
			}
		}
		if longest == "" {
			return nodestate.LevelFull
		}
		// Whatever follows a group may be any command in it, also behind a flag.
		more := !slices.Contains(names, longest)
		var effects []scopecatalog.Effect
		for _, scope := range catalog.Scopes {
			if verb := scope.Verb(); verb == longest || more && begins(verb, longest) {
				effects = append(effects, scope.Effect)
			}
		}
		return highest(effects)
	}
}

// begins says whether a line of words starts with these whole words.
func begins(line, words string) bool {
	return line == words || strings.HasPrefix(line, words+" ")
}

// Call is what a request to an app takes, by the manifest of that app here. The
// path decides, because it is what the app gets to see.
func (g *Guard) Call(scenario, path, verb string) Need {
	return func() string {
		if verb = strings.ToUpper(strings.TrimSpace(verb)); verb == http.MethodGet || verb == http.MethodHead {
			return nodestate.LevelLook
		}
		service, method, _ := strings.Cut(strings.Trim(path, "/"), "/")
		service = service[strings.LastIndex(service, ".")+1:]
		catalog := g.manifests()
		var effects []scopecatalog.Effect
		for _, scope := range catalog.Scopes {
			if scope.Scenario == scenario && scope.Service == service && scope.Method == method && service != "" {
				effects = append(effects, scope.Effect)
			}
		}
		for _, omitted := range catalog.OmittedResolutions {
			if omitted.Scenario == scenario && omitted.Service == service && omitted.Method == method {
				effects = append(effects, omitted.Effect)
			}
		}
		return highest(effects)
	}
}

// highest is the level for all of these. Nothing known may be anything.
func highest(effects []scopecatalog.Effect) string {
	need := -1
	for _, effect := range effects {
		level, declared := levels[effect]
		if !declared {
			return nodestate.LevelFull
		}
		need = max(need, slices.Index(nodestate.Levels(), level))
	}
	if need < 0 {
		return nodestate.LevelFull
	}
	return nodestate.Levels()[need]
}

// manifests is what the apps here declare, and nothing when it cannot be read.
func (g *Guard) manifests() scopecatalog.Catalog {
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.readAt) < catalogFor {
		return g.catalog
	}
	catalog, err := scopecatalog.BuildResilient(g.Root)
	if err != nil {
		if g.Logger != nil {
			g.Logger.Printf("limit: what the apps here do is not known, so it takes full control: %v", err)
		}
		return scopecatalog.Catalog{}
	}
	g.catalog, g.readAt = catalog, time.Now()
	return catalog
}
