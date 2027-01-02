# Shared

The shared package provides cross-cutting utilities used throughout the Test Genie API. The root package owns validation error handling; narrowly scoped subpackages own utilities shared across multiple API domains.

## Architecture

```mermaid
flowchart LR
    subgraph Producers["Error Producers"]
        workspace["workspace"]
        queue["queue"]
        scenarios["scenarios"]
    end

    subgraph Shared["shared package"]
        create["NewValidationError()"]
        check["IsValidationError()"]
        type["ValidationError"]
    end

    subgraph Consumers["Error Consumers"]
        handlers["HTTP handlers"]
        response["400 Bad Request"]
    end

    workspace --> create
    queue --> create
    scenarios --> create
    create --> type
    type --> handlers
    handlers --> check
    check --> response
```

## ValidationError

The `ValidationError` type distinguishes user-fixable input errors from internal system errors. HTTP handlers use this to determine appropriate response codes.

### Creating Validation Errors

```go
import "test-genie/internal/shared"

// In domain logic (workspace, queue, etc.)
if name == "" {
    return nil, shared.NewValidationError("scenarioName is required")
}

if !isValidFormat(input) {
    return nil, shared.NewValidationError("invalid format: expected X, got Y")
}
```

### Checking for Validation Errors

```go
// In HTTP handlers
result, err := service.DoSomething(input)
if err != nil {
    if shared.IsValidationError(err) {
        // User's fault — return 400
        http.Error(w, err.Error(), http.StatusBadRequest)
        return
    }
    // Our fault — return 500
    http.Error(w, "internal error", http.StatusInternalServerError)
    return
}
```

## API Reference

| Function | Purpose |
|----------|---------|
| `NewValidationError(message string) error` | Create a validation error with the given message |
| `IsValidationError(err error) bool` | Check if an error is a validation error (uses `errors.As`) |

## Usage Guidelines

### When to Use ValidationError

- Missing required fields
- Invalid field formats (bad regex, wrong type)
- Business rule violations (name too long, invalid characters)
- Resource not found due to user-provided identifier

### When NOT to Use ValidationError

- Database connection failures
- File system errors
- External service timeouts
- Internal programming errors

## Error Flow Example

```mermaid
sequenceDiagram
    participant C as Client
    participant H as HTTP Handler
    participant S as Service
    participant V as Validation

    S->>V: NewValidationError("scenarioName is required")
    V-->>S: ValidationError
    S-->>H: error
    H->>H: IsValidationError(err)? → true
    H-->>C: 400 Bad Request<br/>{"error": "scenarioName is required"}
```

## Directory Structure

```
shared/
├── validation.go       # ValidationError type and helpers
├── validation_test.go  # Unit tests
└── stringmaps/
    ├── clone.go        # Optional string-map copy contract
    └── clone_test.go   # Nil/empty and mutation-isolation checks
```

## Where to Look

| Task | Location |
|------|----------|
| Create a user-facing error | `validation.go` → `NewValidationError()` |
| Check error type in handler | `validation.go` → `IsValidationError()` |
| Copy an optional `map[string]string` across owners | `stringmaps.CloneNonEmpty()` (nil and empty become nil; non-empty maps are detached) |
| Add a shared utility | Use a narrowly scoped subpackage under `shared/` when the behavior has its own contract |

## Related Documentation

- [HTTP response helpers](../app/httpserver/response.go) — Error response handling
- [Workspace README](../orchestrator/workspace/README.md) — Example validation usage
- [Run lifecycle](../app/runs/lifecycle.go) — Queue capacity and run transitions
