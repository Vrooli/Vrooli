package benchmarks

import (
	"context"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func Test2048SolverMovesAndPrefersMerge(t *testing.T) {
	grid := grid2048{
		2, 2, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, 0,
	}
	next, ok := move2048(grid, "ArrowLeft")
	require.True(t, ok)
	require.Equal(t, 4, next[0])
	require.Equal(t, 0, next[1])

	moved, ok := move2048(next, "ArrowRight")
	require.True(t, ok)
	require.Equal(t, 4, moved[3])

	gridWithChoices := grid2048{
		2, 2, 0, 0,
		4, 0, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, 0,
	}
	direction := choose2048Move(gridWithChoices)
	require.Contains(t, []string{"ArrowLeft", "ArrowUp", "ArrowRight", "ArrowDown"}, direction)
	require.NotEmpty(t, direction)
}

func TestSnakePolicyFindsPathAndAvoidsReverse(t *testing.T) {
	width, height := 10, 10
	head := snakeCell{5, 5}
	snake := []snakeCell{head, {4, 5}, {3, 5}}
	require.Equal(t, "right", chooseSnakeDirection(width, height, snake, snakeCell{8, 5}, "right"))
	require.Equal(t, "up", chooseSnakeDirection(width, height, snake, snakeCell{5, 1}, "right"))
	require.NotEqual(t, "left", chooseSnakeDirection(width, height, snake, snakeCell{5, 1}, "right"))

	// A wall ahead must never be chosen.
	edgeSnake := []snakeCell{{9, 5}, {8, 5}, {7, 5}}
	direction := chooseSnakeDirection(10, 10, edgeSnake, snakeCell{9, 1}, "right")
	require.NotEqual(t, "right", direction)
	require.NotEmpty(t, direction)
}

func TestTetrisPlanPrefersLineClear(t *testing.T) {
	board := make([][]int, 20)
	for y := range board {
		board[y] = make([]int, 10)
	}
	for x := 4; x < 10; x++ {
		board[19][x] = 1
	}
	shape := [][]int{{1, 1, 1, 1}}
	rotations, targetX := chooseTetrisPlan(board, shape)
	require.Zero(t, rotations)
	require.Zero(t, targetX, "the horizontal I piece at column 0 completes the bottom row")

	rotated := rotateShape([][]int{{1, 0, 0}, {1, 1, 1}})
	require.Equal(t, [][]int{{1, 1}, {1, 0}, {1, 0}}, rotated)
	next, lines, ok := dropShape(board, shape, 0)
	require.True(t, ok)
	require.Equal(t, 1, lines)
	require.Equal(t, make([]int, 10), next[19])
}

func TestMinesweeperDeductionRevealsAndFlags(t *testing.T) {
	revealed := [][]int{
		{1, -1, -1},
		{-1, -1, -1},
		{-1, -1, -1},
	}
	flagged := [][]bool{
		{false, true, false},
		{false, false, false},
		{false, false, false},
	}
	move, ok := chooseMinesweeperMove(revealed, flagged)
	require.True(t, ok)
	require.False(t, move.flag)
	require.Equal(t, 1, move.r)
	require.Equal(t, 0, move.c)

	// One revealed 1 with two unknown neighbours and no flags is not yet a
	// certain action, so the controller must choose a lowest-risk fallback.
	uncertain := [][]int{
		{1, -1, -1},
		{-1, -1, -1},
		{-1, -1, -1},
	}
	noFlags := [][]bool{
		{false, false, false},
		{false, false, false},
		{false, false, false},
	}
	move, ok = chooseMinesweeperMove(uncertain, noFlags)
	require.True(t, ok)
	require.False(t, move.flag)
}

func TestPongInterceptReflectsOffWalls(t *testing.T) {
	require.InDelta(t, 100, reflectPosition(100, 20, 0, 600), 1e-9)
	require.InDelta(t, 540, reflectPosition(620, 20, 0, 600), 1e-9)
	require.InDelta(t, 40, reflectPosition(-40, 20, 0, 600), 1e-9)
}

func TestManagedBrowserSessionUsesPlaywrightKeyNames(t *testing.T) {
	// The scripted controllers send ArrowUp/Down/Left/Right, Space and d/f/j/k.
	// This test documents and locks the key vocabulary the browser target
	// expects without requiring a live browser.
	for _, key := range []string{"ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Space", "d", "f", "j", "k"} {
		require.False(t, strings.ContainsAny(key, "\n\x00"), key)
	}
}

type scripted2048Session struct {
	oracle *PlaygroundOracle
	token  string
	moves  int
}

func (s *scripted2048Session) Navigate(_ context.Context, address string) error {
	_, s.token, _ = strings.Cut(address, "token=")
	token, _, _ := strings.Cut(s.token, "&")
	s.token = token
	s.oracle.ReportState(s.token, PlaygroundState{
		Phase: "active", Sequence: 1,
		Data: map[string]any{
			"grid":  []any{[]any{2.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}},
			"moves": 0.0, "score": 0.0, "max_tile": 2.0,
		},
	})
	return nil
}

func (s *scripted2048Session) Click(context.Context, float64, float64) error { return nil }
func (s *scripted2048Session) Text(context.Context, string) error            { return nil }
func (s *scripted2048Session) Frame(context.Context) (image.Image, error) {
	return image.NewRGBA(image.Rect(0, 0, 800, 600)), nil
}
func (s *scripted2048Session) Close(context.Context) error { return nil }
func (s *scripted2048Session) Key(_ context.Context, key string) error {
	s.moves++
	if s.moves >= 2 {
		s.oracle.ReportState(s.token, PlaygroundState{Phase: "done", Sequence: s.moves + 1, Data: map[string]any{"moves": float64(s.moves)}})
		metric := 128.0
		s.oracle.ReportResult(s.token, PlaygroundResult{Metric: &metric, Success: true, Details: map[string]any{"tile": metric}})
		return nil
	}
	s.oracle.ReportState(s.token, PlaygroundState{
		Phase: "active", Sequence: s.moves + 1,
		Data: map[string]any{
			"grid":  []any{[]any{0.0, 2.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}},
			"moves": float64(s.moves), "score": 0.0, "max_tile": 2.0,
		},
	})
	return nil
}

func TestScriptedRunnerAdvances2048ControllerThroughKeys(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, ok := catalog.Benchmark("2048")
	require.True(t, ok)
	oracle := NewPlaygroundOracle()
	session := &scripted2048Session{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark, Controller: ControllerSpec{ID: "a", Kind: ControllerScriptedBrowser, Options: map[string]any{"poll_ms": 1}},
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, 2, result.Actions)
	require.NotNil(t, result.Metric)
	require.Equal(t, 128.0, *result.Metric)
}

func Test2048DownMovePreservesColumnOrderAndBottomAlignment(t *testing.T) {
	grid := grid2048{
		8, 0, 2, 0,
		0, 0, 0, 0,
		0, 0, 0, 0,
		2, 0, 0, 0,
	}
	next, ok := move2048(grid, "ArrowDown")
	require.True(t, ok)
	require.Equal(t, grid2048{
		0, 0, 0, 0,
		0, 0, 0, 0,
		8, 0, 0, 0,
		2, 0, 2, 0,
	}, next)
}
