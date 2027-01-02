# automation/state

Package `state` provides namespace-aware variable management for workflow execution.

## Overview

The executor binds each instruction immediately before its visit. Child workflows inherit a copy of the store and the environment. They share a visit counter with their parent so repeated and nested outcomes remain distinct.

## Key Types

### ExecutionState

The primary type for managing workflow execution state. It separates runtime state into three namespaces:

- `@store/` - Mutable runtime state, writable via setVariable/storeResult
- `@params/` - Read-only input parameters from execution request or subflow call
- `@env/` - Read-only environment configuration from project settings

```go
// Create new state
state := state.New(initialStore, initialParams, env)

// Get/set values
state.Set("key", value)
val, ok := state.Get("key")

// Resolve dot notation paths
val, ok := state.Resolve("user.profile.name")

// Namespace-aware resolution
val, ok := state.ResolveNamespaced("params", "userId")
```

### Interpolator

Handles variable substitution in workflow instructions using `${var}` and `{{var}}` syntax.

```go
interp := state.NewInterpolator(execState)

// Interpolate strings
result := interp.InterpolateString("Hello ${@store/name}!")

// Interpolate instructions
resolved, err := interp.ResolveInstruction(instr)

// Evaluate expressions
result, ok := interp.EvaluateExpression("${count} > 5")
```

### Binding values

Each invocation receives a private copy of its action. Text fields stay strings.
An argument that consists of a single template token can carry a typed JSON
value, including a boolean, a number, a list or an object. Substituted values
are not evaluated as new templates.

A foreach loop resolves its array once on entry. Its default item and index keys are `loop.item` and `loop.index`. A while loop evaluates its condition against the current store before each iteration. See [loop execution](../executor/loop.go) for time and iteration limits.
