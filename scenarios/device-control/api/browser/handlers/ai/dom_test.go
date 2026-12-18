package ai

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	autoexecutor "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
)

func TestDOMDataAttributes(t *testing.T) {
	cmd := exec.Command("node", "../capture/testdata/dom_data.cjs")
	cmd.Stdin = strings.NewReader(domExtractionExpression)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
}

// =============================================================================
// Mock Automation Runner
// =============================================================================

type mockAutomationRunner struct {
	runFunc func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error)
}

func (m *mockAutomationRunner) Run(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
	if m.runFunc != nil {
		return m.runFunc(ctx, width, height, instructions)
	}
	return nil, nil, nil
}

// =============================================================================
// NewDOMHandler Tests
// =============================================================================

func TestNewDOMHandler(t *testing.T) {
	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] creates handler with logger", func(t *testing.T) {
		log := logrus.New()
		log.SetOutput(os.Stderr)

		handler := NewDOMHandler(log)

		require.NotNil(t, handler, "handler should not be nil")
		assert.Equal(t, log, handler.log, "handler should store the logger")
	})

	t.Run("creates handler with nil logger", func(t *testing.T) {
		handler := NewDOMHandler(nil)

		require.NotNil(t, handler, "handler should not be nil even with nil logger")
	})

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] accepts custom runner option", func(t *testing.T) {
		log := logrus.New()
		log.SetOutput(os.Stderr)

		mockRunner := &mockAutomationRunner{}
		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))

		require.NotNil(t, handler)
		assert.Equal(t, mockRunner, handler.runner, "handler should use provided runner")
	})
}

// =============================================================================
// ExtractDOMTree URL Normalization Tests
// =============================================================================

func TestExtractDOMTree_URLNormalization(t *testing.T) {
	log := logrus.New()
	log.SetOutput(os.Stderr)

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] adds https:// to bare domain", func(t *testing.T) {
		var capturedInstructions []autocontracts.CompiledInstruction

		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				capturedInstructions = instructions
				return []autocontracts.StepOutcome{
					{
						NodeID:        "dom.extract",
						Success:       true,
						ExtractedData: map[string]any{"result": map[string]any{"tagName": "BODY"}},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "example.com")

		require.NoError(t, err)
		require.NotEmpty(t, capturedInstructions)

		// Verify URL was normalized through the typed action contract.
		assert.Equal(t, "https://example.com", capturedInstructions[0].Action.GetNavigate().GetUrl())
	})

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] preserves http:// URLs", func(t *testing.T) {
		var capturedInstructions []autocontracts.CompiledInstruction

		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				capturedInstructions = instructions
				return []autocontracts.StepOutcome{
					{
						NodeID:        "dom.extract",
						Success:       true,
						ExtractedData: map[string]any{"result": map[string]any{"tagName": "BODY"}},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "http://example.com")

		require.NoError(t, err)
		require.NotEmpty(t, capturedInstructions)

		assert.Equal(t, "http://example.com", capturedInstructions[0].Action.GetNavigate().GetUrl())
	})

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] preserves https:// URLs", func(t *testing.T) {
		var capturedInstructions []autocontracts.CompiledInstruction

		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				capturedInstructions = instructions
				return []autocontracts.StepOutcome{
					{
						NodeID:        "dom.extract",
						Success:       true,
						ExtractedData: map[string]any{"result": map[string]any{"tagName": "BODY"}},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		require.NoError(t, err)
		require.NotEmpty(t, capturedInstructions)

		assert.Equal(t, "https://example.com", capturedInstructions[0].Action.GetNavigate().GetUrl())
	})
}

// =============================================================================
// ExtractDOMTree Error Handling Tests
// =============================================================================

func TestExtractDOMTree_ErrorHandling(t *testing.T) {
	log := logrus.New()
	log.SetOutput(os.Stderr)

	t.Run("[REQ:BAS-AI-GENERATION-VALIDATION] handles context cancellation", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return nil, nil, ctx.Err()
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))

		ctx, cancel := context.WithCancel(context.Background())
		cancel() // Cancel immediately

		_, err := handler.ExtractDOMTree(ctx, "https://example.com")

		assert.Error(t, err)
	})

	t.Run("[REQ:BAS-AI-GENERATION-VALIDATION] handles runner error", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return nil, nil, errors.New("runner failed")
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "automation run failed")
	})

	t.Run("[REQ:BAS-AI-GENERATION-VALIDATION] handles extraction failure", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return []autocontracts.StepOutcome{
					{
						NodeID:  "dom.extract",
						Success: false,
						Failure: &autocontracts.StepFailure{Message: "extraction failed"},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "dom extraction failed")
	})

	t.Run("[REQ:BAS-AI-GENERATION-VALIDATION] handles nil extracted data", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return []autocontracts.StepOutcome{
					{
						NodeID:        "dom.extract",
						Success:       true,
						ExtractedData: nil,
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "returned no data")
	})

	t.Run("[REQ:BAS-AI-GENERATION-VALIDATION] handles missing result payload", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return []autocontracts.StepOutcome{
					{
						NodeID:        "dom.extract",
						Success:       true,
						ExtractedData: map[string]any{"other": "data"},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "missing result payload")
	})

	t.Run("[REQ:BAS-AI-GENERATION-VALIDATION] handles no matching outcome", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return []autocontracts.StepOutcome{
					{
						NodeID:  "other.node",
						Success: true,
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "no dom extraction outcome")
	})

	t.Run("[REQ:BAS-AI-GENERATION-VALIDATION] handles nil runner", func(t *testing.T) {
		handler := &DOMHandler{log: log, runner: nil}
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "not configured")
	})
}

// =============================================================================
// ExtractDOMTree Success Tests
// =============================================================================

func TestExtractDOMTree_Success(t *testing.T) {
	log := logrus.New()
	log.SetOutput(os.Stderr)

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] returns JSON encoded DOM tree", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return []autocontracts.StepOutcome{
					{
						NodeID:  "dom.extract",
						Success: true,
						ExtractedData: map[string]any{
							"result": map[string]any{
								"tagName":  "BODY",
								"id":       "main",
								"children": []any{},
							},
						},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		result, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		require.NoError(t, err)
		assert.Contains(t, result, "tagName")
		assert.Contains(t, result, "BODY")
		assert.Contains(t, result, "main")

		// Verify it's valid JSON
		var parsed map[string]any
		err = json.Unmarshal([]byte(result), &parsed)
		require.NoError(t, err)
		assert.Equal(t, "BODY", parsed["tagName"])
	})

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] passes correct viewport dimensions", func(t *testing.T) {
		var capturedWidth, capturedHeight int

		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				capturedWidth = width
				capturedHeight = height
				return []autocontracts.StepOutcome{
					{
						NodeID:        "dom.extract",
						Success:       true,
						ExtractedData: map[string]any{"result": map[string]any{}},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		require.NoError(t, err)
		// Should use preview default viewport
		assert.Equal(t, previewDefaultViewportWidth, capturedWidth)
		assert.Equal(t, previewDefaultViewportHeight, capturedHeight)
	})

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] generates correct instruction sequence", func(t *testing.T) {
		var capturedInstructions []autocontracts.CompiledInstruction

		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				capturedInstructions = instructions
				return []autocontracts.StepOutcome{
					{
						NodeID:        "dom.extract",
						Success:       true,
						ExtractedData: map[string]any{"result": map[string]any{}},
					},
				}, nil, nil
			},
		}

		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTree(context.Background(), "https://example.com")

		require.NoError(t, err)
		require.Len(t, capturedInstructions, 2)

		// Verify instruction sequence (use helpers for typed Action field)
		assert.Equal(t, "navigate", autoexecutor.InstructionStepType(capturedInstructions[0]))
		assert.Equal(t, "dom.navigate", capturedInstructions[0].NodeID)

		assert.Equal(t, "evaluate", autoexecutor.InstructionStepType(capturedInstructions[1]))
		assert.Equal(t, "dom.extract", capturedInstructions[1].NodeID)
	})

	t.Run("readiness options run before extraction", func(t *testing.T) {
		var capturedInstructions []autocontracts.CompiledInstruction
		mockRunner := &mockAutomationRunner{runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
			capturedInstructions = instructions
			return []autocontracts.StepOutcome{{NodeID: "dom.extract", Success: true, ExtractedData: map[string]any{"result": map[string]any{}}}}, nil, nil
		}}
		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.ExtractDOMTreeWithOptions(context.Background(), "https://example.com", "load", "#ready", 500)
		require.NoError(t, err)
		require.Len(t, capturedInstructions, 4)
		assert.Equal(t, "dom.navigate", capturedInstructions[0].NodeID)
		assert.Equal(t, "dom.wait-selector", capturedInstructions[1].NodeID)
		assert.Equal(t, "dom.settle", capturedInstructions[2].NodeID)
		assert.Equal(t, "dom.extract", capturedInstructions[3].NodeID)
	})
}

// =============================================================================
// GetDOMTreeJSON tests (transport-agnostic core)
// =============================================================================

func TestGetDOMTreeJSON(t *testing.T) {
	log := logrus.New()
	log.SetOutput(os.Stderr)

	t.Run("rejects empty URL", func(t *testing.T) {
		handler := NewDOMHandler(log)
		_, err := handler.GetDOMTreeJSON(context.Background(), "")
		require.Error(t, err)
		assert.ErrorIs(t, err, ErrMissingURL)
	})

	t.Run("errors when runner missing", func(t *testing.T) {
		handler := &DOMHandler{log: log}
		_, err := handler.GetDOMTreeJSON(context.Background(), "https://example.com")
		require.Error(t, err)
		assert.ErrorIs(t, err, ErrAutomationRunnerNotReady)
	})

	t.Run("returns DOM tree on success", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return []autocontracts.StepOutcome{
					{
						NodeID:  "dom.extract",
						Success: true,
						ExtractedData: map[string]any{
							"result": map[string]any{
								"tagName": "BODY",
								"id":      "root",
							},
						},
					},
				}, nil, nil
			},
		}
		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		raw, err := handler.GetDOMTreeJSON(context.Background(), "https://example.com")
		require.NoError(t, err)
		assert.Contains(t, raw, `"tagName":"BODY"`)
	})

	t.Run("returns error on extraction failure", func(t *testing.T) {
		mockRunner := &mockAutomationRunner{
			runFunc: func(ctx context.Context, width, height int, instructions []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
				return nil, nil, errors.New("driver not available")
			},
		}
		handler := NewDOMHandler(log, WithDOMRunner(mockRunner))
		_, err := handler.GetDOMTreeJSON(context.Background(), "https://example.com")
		require.Error(t, err)
	})
}

// =============================================================================
// failureMessage Helper Tests
// =============================================================================

func TestFailureMessage(t *testing.T) {
	t.Run("returns message when present", func(t *testing.T) {
		failure := &autocontracts.StepFailure{Message: "specific error message"}
		result := failureMessage(failure)
		assert.Equal(t, "specific error message", result)
	})

	t.Run("trims whitespace from message", func(t *testing.T) {
		failure := &autocontracts.StepFailure{Message: "  error with whitespace  "}
		result := failureMessage(failure)
		assert.Equal(t, "error with whitespace", result)
	})

	t.Run("returns kind when message is empty", func(t *testing.T) {
		failure := &autocontracts.StepFailure{Kind: autocontracts.FailureKindTimeout}
		result := failureMessage(failure)
		assert.Equal(t, string(autocontracts.FailureKindTimeout), result)
	})

	t.Run("returns kind when message is whitespace-only", func(t *testing.T) {
		failure := &autocontracts.StepFailure{Message: "   ", Kind: autocontracts.FailureKindEngine}
		result := failureMessage(failure)
		assert.Equal(t, string(autocontracts.FailureKindEngine), result)
	})

	t.Run("returns unknown for nil failure", func(t *testing.T) {
		result := failureMessage(nil)
		assert.Equal(t, "unknown failure", result)
	})

	t.Run("returns unknown when both message and kind are empty", func(t *testing.T) {
		failure := &autocontracts.StepFailure{}
		result := failureMessage(failure)
		assert.Equal(t, "unknown failure", result)
	})
}

// =============================================================================
// DOM Extraction Expression Validation Tests
// =============================================================================

func TestDOMExtractionExpression(t *testing.T) {
	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] expression contains MAX_DEPTH limit", func(t *testing.T) {
		assert.Contains(t, domExtractionExpression, "MAX_DEPTH = 20")
	})

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] expression contains MAX_TOTAL_NODES limit", func(t *testing.T) {
		assert.Contains(t, domExtractionExpression, "MAX_TOTAL_NODES = 4000")
	})

	t.Run("capture options bound node budget and computed metadata", func(t *testing.T) {
		expression := domExtractionExpressionForOptions(false, 123)
		assert.Contains(t, expression, "MAX_TOTAL_NODES = 123")
		assert.Contains(t, expression, "INCLUDE_COMPUTED = false")
	})

	t.Run("[REQ:BAS-AI-GENERATION-SMOKE] expression contains TEXT_LIMIT", func(t *testing.T) {
		assert.Contains(t, domExtractionExpression, "TEXT_LIMIT = 120")
	})

	t.Run("expression skips unwanted tags", func(t *testing.T) {
		assert.Contains(t, domExtractionExpression, "'script'")
		assert.Contains(t, domExtractionExpression, "'style'")
		assert.Contains(t, domExtractionExpression, "'noscript'")
	})

	t.Run("expression is a valid IIFE", func(t *testing.T) {
		assert.True(t, len(domExtractionExpression) > 0)
		assert.Contains(t, domExtractionExpression, "(function()")
		assert.Contains(t, domExtractionExpression, ")()")
	})
}

// =============================================================================
// Constants Tests
// =============================================================================

func TestDOMHandlerConstants(t *testing.T) {
	t.Run("domExtractionNodeID is set", func(t *testing.T) {
		assert.Equal(t, "dom.extract", domExtractionNodeID)
	})

	t.Run("defaultDomExtractionWaitMs is reasonable", func(t *testing.T) {
		assert.Equal(t, 750, defaultDomExtractionWaitMs)
		assert.Greater(t, defaultDomExtractionWaitMs, 0)
		assert.Less(t, defaultDomExtractionWaitMs, 10000)
	})
}
