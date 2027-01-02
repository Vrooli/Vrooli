// Package state provides namespace-aware variable management for workflow execution.
//
// The ExecutionState type separates runtime state into three namespaces with
// different mutability semantics:
//   - @store/ - Mutable runtime state, writable via setVariable/storeResult
//   - @params/ - Read-only input parameters from execution request or subflow call
//   - @env/ - Read-only environment configuration from project settings
//
// This package was extracted from automation/executor/flow_utils.go to provide
// clear responsibility boundaries and enable reuse across the automation stack.
package state

import (
	"maps"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

// ExecutionState provides namespace-aware variable management for workflow execution.
// It separates runtime state (@store/), input parameters (@params/), and environment
// configuration (@env/) into distinct namespaces with different mutability semantics.
//
// Thread Safety: ExecutionState uses a mutex to protect concurrent access to state.
// All public methods are safe to call from multiple goroutines.
type ExecutionState struct {
	mu     sync.RWMutex
	store  map[string]any // @store/ - mutable runtime state
	params map[string]any // @params/ - read-only input parameters
	env    map[string]any // @env/ - read-only environment configuration

	// Execution tracking
	nextIndex    *atomic.Int64
	entryChecked bool
}

// New creates a new ExecutionState with the given initial values.
// All parameters can be nil; empty maps will be created.
func New(initialStore, initialParams, env map[string]any) *ExecutionState {
	return &ExecutionState{
		store:     copyMap(initialStore),
		params:    copyMap(initialParams),
		env:       copyMap(env),
		nextIndex: new(atomic.Int64),
	}
}

// Subflow creates invocation-local bindings and shares one evidence sequence
// across all descendants. Explicit arguments replace inherited parameters.
func (s *ExecutionState) Subflow(params map[string]any) *ExecutionState {
	if s == nil {
		return New(nil, nil, nil)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(params) == 0 {
		params = s.params
	}
	return &ExecutionState{
		store:     copyMap(s.store),
		params:    copyMap(params),
		env:       copyMap(s.env),
		nextIndex: s.nextIndex,
	}
}

// NewFromStore creates an execution with only store values.
func NewFromStore(seed map[string]any) *ExecutionState {
	return New(seed, nil, nil)
}

// Namespace constants for reference resolution.
const (
	NamespaceStore  = "store"
	NamespaceParams = "params"
	NamespaceEnv    = "env"
)

// GetNamespace returns a copy of the specified namespace map.
// Returns nil if the namespace is not recognized.
func (s *ExecutionState) GetNamespace(namespace string) map[string]any {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	switch namespace {
	case NamespaceStore:
		return copyMap(s.store)
	case NamespaceParams:
		return copyMap(s.params)
	case NamespaceEnv:
		return copyMap(s.env)
	default:
		return nil
	}
}

// Get retrieves a value from the store namespace using the given key.
// Returns (value, true) if found, (nil, false) otherwise.
func (s *ExecutionState) Get(key string) (any, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.store[key]
	return v, ok
}

// Resolve looks up a store key or dot/index path (e.g. user.name, items.0).
func (s *ExecutionState) Resolve(path string) (any, bool) {
	return s.ResolveNamespaced(NamespaceStore, path)
}

// ResolveNamespaced looks up a value in the specified namespace using dot notation.
// Returns (value, true) if found, (nil, false) otherwise.
func (s *ExecutionState) ResolveNamespaced(namespace, path string) (any, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	var ns map[string]any
	switch namespace {
	case NamespaceStore:
		ns = s.store
	case NamespaceParams:
		ns = s.params
	case NamespaceEnv:
		ns = s.env
	default:
		return nil, false
	}

	return resolvePath(ns, path)
}

// Set stores a value in the @store/ namespace (the only mutable namespace).
func (s *ExecutionState) Set(key string, value any) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		s.store = make(map[string]any)
	}
	s.store[key] = value
}

// MergeSubflowStore returns only the completed child's store to its parent.
func (s *ExecutionState) MergeSubflowStore(child *ExecutionState) {
	if s == nil || child == nil {
		return
	}
	values := child.GetNamespace(NamespaceStore)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		s.store = values
		return
	}
	maps.Copy(s.store, values)
}

// HasInterpolatableValues returns true if any namespace (store, params, or env)
// contains values that could be used for interpolation.
func (s *ExecutionState) HasInterpolatableValues() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.store) > 0 || len(s.params) > 0 || len(s.env) > 0
}

// MarkEntryChecked marks that the entry selector check has been performed.
func (s *ExecutionState) MarkEntryChecked() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entryChecked = true
}

// HasCheckedEntry returns true if the entry selector check has been performed.
func (s *ExecutionState) HasCheckedEntry() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.entryChecked
}

// ReservePlan reserves root indices, including sparse inputs. Loop body
// visits allocate their own evidence indices when they are actually taken.
func (s *ExecutionState) ReservePlan(plan contracts.ExecutionPlan) int {
	last := -1
	if plan.Graph != nil {
		for i := range plan.Graph.Steps {
			last = max(last, plan.Graph.Steps[i].Index)
		}
	}
	for i := range plan.Instructions {
		last = max(last, plan.Instructions[i].Index)
	}
	width := int64(last + 1)
	return int(s.nextIndex.Add(width) - width)
}

// NextVisit reserves one index across every loop and subflow in an execution.
func (s *ExecutionState) NextVisit() int { return int(s.nextIndex.Add(1) - 1) }

func resolvePath(m map[string]any, path string) (any, bool) {
	if m == nil || path == "" {
		return nil, false
	}

	// Try direct lookup first
	if v, ok := m[path]; ok {
		return v, true
	}

	// Loop bindings (loop.item, loop.index) are stored as dotted keys.
	// A direct key wins, followed by the first matching root.
	root, rest, more := strings.Cut(path, ".")
	current, ok := m[root]
	for !ok && more {
		_, rest, more = strings.Cut(rest, ".")
		if more {
			current, ok = m[path[:len(path)-len(rest)-1]]
		}
	}
	if !ok {
		return nil, false
	}
	for part := range strings.SplitSeq(rest, ".") {
		switch val := current.(type) {
		case map[string]any:
			current, ok = val[part]
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(val) {
				return nil, false
			}
			current = val[idx]
			ok = true
		default:
			return nil, false
		}
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func copyMap(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	return maps.Clone(src)
}
