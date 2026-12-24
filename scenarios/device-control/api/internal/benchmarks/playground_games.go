package benchmarks

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// This file holds the scripted baselines for the local playground games
// beyond the original four. They are harness baselines: they read the
// fixture's declared oracle state and exercise the browser action path with
// deterministic policies. They are not a vision model or a model-quality
// claim. A future controller can replace a policy without touching the
// fixture or the experiment engine.

func (r *playgroundRun) resultReady() bool {
	_, ok := r.oracle.Result(r.token)
	return ok
}

func (r *playgroundRun) nextState(after int) (PlaygroundState, error) {
	return r.waitForState(func(state PlaygroundState) bool {
		return state.Phase == "done" || state.Sequence > after
	})
}

func (r *playgroundRun) pressKey(key string) error {
	*r.actions++
	return r.session.Key(r.ctx, key)
}

func stateData(state PlaygroundState) map[string]any {
	if state.Data == nil {
		return map[string]any{}
	}
	return state.Data
}

func dataFloat(data map[string]any, key string) float64 {
	switch value := data[key].(type) {
	case float64:
		return value
	case int:
		return float64(value)
	case int64:
		return float64(value)
	default:
		return 0
	}
}

func dataBool(data map[string]any, key string) bool {
	value, _ := data[key].(bool)
	return value
}

func dataString(data map[string]any, key string) string {
	value, _ := data[key].(string)
	return strings.TrimSpace(value)
}

func dataPoint(data map[string]any, key string) (float64, float64, bool) {
	raw, ok := data[key].(map[string]any)
	if !ok {
		return 0, 0, false
	}
	return dataFloat(raw, "x"), dataFloat(raw, "y"), true
}

// ---- 2048 ----------------------------------------------------------------

type grid2048 [16]int

func parseGrid2048(raw any) (grid2048, bool) {
	var grid grid2048
	rows, ok := raw.([]any)
	if !ok || len(rows) != 4 {
		return grid, false
	}
	for y, rowValue := range rows {
		row, ok := rowValue.([]any)
		if !ok || len(row) != 4 {
			return grid, false
		}
		for x, cell := range row {
			number, ok := cell.(float64)
			if !ok {
				return grid, false
			}
			grid[y*4+x] = int(number)
		}
	}
	return grid, true
}

func slide2048Line(line [4]int) ([4]int, bool) {
	var compact [4]int
	length := 0
	for _, value := range line {
		if value != 0 {
			compact[length] = value
			length++
		}
	}
	var out [4]int
	write := 0
	changed := false
	for i := 0; i < length; i++ {
		if i+1 < length && compact[i] == compact[i+1] && compact[i] != 0 {
			out[write] = compact[i] * 2
			write++
			i++
			changed = true
		} else {
			out[write] = compact[i]
			write++
		}
	}
	for i := 0; i < 4; i++ {
		if out[i] != line[i] {
			changed = true
		}
	}
	return out, changed
}

func move2048(grid grid2048, direction string) (grid2048, bool) {
	next := grid
	moved := false
	switch direction {
	case "ArrowLeft", "ArrowRight":
		for y := 0; y < 4; y++ {
			var line [4]int
			for x := 0; x < 4; x++ {
				if direction == "ArrowLeft" {
					line[x] = grid[y*4+x]
				} else {
					line[x] = grid[y*4+3-x]
				}
			}
			slid, changed := slide2048Line(line)
			moved = moved || changed
			for x := 0; x < 4; x++ {
				if direction == "ArrowLeft" {
					next[y*4+x] = slid[x]
				} else {
					next[y*4+3-x] = slid[x]
				}
			}
		}
	case "ArrowUp", "ArrowDown":
		for x := 0; x < 4; x++ {
			var line [4]int
			for y := 0; y < 4; y++ {
				if direction == "ArrowUp" {
					line[y] = grid[y*4+x]
				} else {
					line[y] = grid[(3-y)*4+x]
				}
			}
			slid, changed := slide2048Line(line)
			moved = moved || changed
			for y := 0; y < 4; y++ {
				if direction == "ArrowUp" {
					next[y*4+x] = slid[y]
				} else {
					next[(3-y)*4+x] = slid[y]
				}
			}
		}
	}
	if !moved {
		return grid, false
	}
	return next, true
}

func heuristic2048(grid grid2048) float64 {
	empty := 0
	maxTile := 0
	for _, value := range grid {
		if value == 0 {
			empty++
		}
		if value > maxTile {
			maxTile = value
		}
	}
	score := float64(empty)*2.7 + math.Log2(float64(maxTile)+1)
	smoothness := 0.0
	monotonicity := 0.0
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			value := grid[y*4+x]
			if value == 0 {
				continue
			}
			if x+1 < 4 {
				other := grid[y*4+x+1]
				if other != 0 {
					smoothness -= math.Abs(math.Log2(float64(value)) - math.Log2(float64(other)))
				}
			}
			if y+1 < 4 {
				other := grid[(y+1)*4+x]
				if other != 0 {
					smoothness -= math.Abs(math.Log2(float64(value)) - math.Log2(float64(other)))
				}
			}
		}
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			for dx := 0; dx < 2; dx++ {
				if x+1 >= 4 && dx == 1 {
					continue
				}
				if y+1 >= 4 && dx == 0 {
					continue
				}
				var a, b int
				if dx == 0 {
					a, b = grid[y*4+x], grid[(y+1)*4+x]
				} else {
					a, b = grid[y*4+x], grid[y*4+x+1]
				}
				if a > b {
					monotonicity -= float64(a - b)
				} else {
					monotonicity -= float64(b - a)
				}
			}
		}
	}
	return score + smoothness*0.05 + monotonicity*0.01
}

func empty2048(grid grid2048) []int {
	out := make([]int, 0, 16)
	for index, value := range grid {
		if value == 0 {
			out = append(out, index)
		}
	}
	return out
}

func playerNode2048(grid grid2048, depth int) float64 {
	best := math.Inf(-1)
	for _, direction := range []string{"ArrowLeft", "ArrowUp", "ArrowRight", "ArrowDown"} {
		next, ok := move2048(grid, direction)
		if !ok {
			continue
		}
		var value float64
		if depth <= 1 {
			value = heuristic2048(next)
		} else {
			value = chanceNode2048(next, depth-1)
		}
		if value > best {
			best = value
		}
	}
	if math.IsInf(best, -1) {
		return heuristic2048(grid)
	}
	return best
}

func chanceNode2048(grid grid2048, depth int) float64 {
	empties := empty2048(grid)
	if len(empties) == 0 {
		return heuristic2048(grid)
	}
	total := 0.0
	for _, index := range empties {
		withTwo := grid
		withTwo[index] = 2
		total += 0.9 * playerNode2048(withTwo, depth)
		withFour := grid
		withFour[index] = 4
		total += 0.1 * playerNode2048(withFour, depth)
	}
	return total / float64(len(empties))
}

func choose2048Move(grid grid2048) string {
	bestDirection := ""
	bestScore := math.Inf(-1)
	for _, direction := range []string{"ArrowLeft", "ArrowUp", "ArrowRight", "ArrowDown"} {
		next, ok := move2048(grid, direction)
		if !ok {
			continue
		}
		score := chanceNode2048(next, 2)
		if score > bestScore+1e-9 {
			bestScore = score
			bestDirection = direction
		}
	}
	return bestDirection
}

func (r *playgroundRun) game2048() error {
	lastMove := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && int(dataFloat(stateData(state), "moves")) != lastMove)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		data := stateData(state)
		lastMove = int(dataFloat(data, "moves"))
		grid, ok := parseGrid2048(data["grid"])
		if !ok {
			return fmt.Errorf("2048 fixture returned an invalid grid")
		}
		direction := choose2048Move(grid)
		if direction == "" {
			continue
		}
		if r.trace != nil {
			r.trace.addState(data, map[string]any{"action": strings.ToLower(strings.TrimPrefix(direction, "Arrow"))})
		}
		if err := r.pressKey(direction); err != nil {
			return fmt.Errorf("2048 key: %w", err)
		}
		time.Sleep(r.pollInterval())
	}
}

// ---- Snake ---------------------------------------------------------------

type snakeCell struct{ X, Y int }

func parseSnakeCells(raw any) ([]snakeCell, bool) {
	values, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	cells := make([]snakeCell, 0, len(values))
	for _, value := range values {
		item, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		cells = append(cells, snakeCell{X: int(dataFloat(item, "x")), Y: int(dataFloat(item, "y"))})
	}
	return cells, true
}

func snakeKey(direction string) string {
	switch direction {
	case "up":
		return "ArrowUp"
	case "down":
		return "ArrowDown"
	case "left":
		return "ArrowLeft"
	case "right":
		return "ArrowRight"
	default:
		return ""
	}
}

func chooseSnakeDirection(width, height int, snake []snakeCell, food snakeCell, current string) string {
	if len(snake) == 0 {
		return ""
	}
	blocked := make(map[snakeCell]bool, len(snake))
	tail := snake[len(snake)-1]
	for _, cell := range snake {
		blocked[cell] = true
	}
	// The tail cell vacates this tick unless the head eats food this tick.
	if len(snake) > 1 && !(snake[0].X == food.X && snake[0].Y == food.Y) {
		delete(blocked, tail)
	}
	neighbors := func(cell snakeCell) []struct {
		cell snakeCell
		dir  string
	} {
		return []struct {
			cell snakeCell
			dir  string
		}{
			{snakeCell{cell.X, cell.Y - 1}, "up"},
			{snakeCell{cell.X + 1, cell.Y}, "right"},
			{snakeCell{cell.X, cell.Y + 1}, "down"},
			{snakeCell{cell.X - 1, cell.Y}, "left"},
		}
	}
	valid := func(cell snakeCell) bool {
		return cell.X >= 0 && cell.X < width && cell.Y >= 0 && cell.Y < height && !blocked[cell]
	}
	// BFS from head to food over free cells.
	head := snake[0]
	type node struct {
		cell snakeCell
		dir  string
	}
	queue := make([]node, 0, width*height)
	parent := make(map[snakeCell]snakeCell, width*height)
	firstDir := make(map[snakeCell]string, width*height)
	for _, neighbor := range neighbors(head) {
		if !valid(neighbor.cell) {
			continue
		}
		if neighbor.cell == food {
			return neighbor.dir
		}
		if _, seen := parent[neighbor.cell]; seen {
			continue
		}
		parent[neighbor.cell] = head
		firstDir[neighbor.cell] = neighbor.dir
		queue = append(queue, node{neighbor.cell, neighbor.dir})
	}
	for len(queue) > 0 {
		currentNode := queue[0]
		queue = queue[1:]
		for _, neighbor := range neighbors(currentNode.cell) {
			if !valid(neighbor.cell) {
				continue
			}
			if neighbor.cell == food {
				return firstDir[currentNode.cell]
			}
			if _, seen := parent[neighbor.cell]; seen {
				continue
			}
			parent[neighbor.cell] = currentNode.cell
			firstDir[neighbor.cell] = firstDir[currentNode.cell]
			queue = append(queue, node{neighbor.cell, firstDir[currentNode.cell]})
		}
	}
	// No path to food: pick the neighbour with the largest free region to
	// avoid an immediate dead end.
	bestDir := ""
	bestSpace := -1
	for _, neighbor := range neighbors(head) {
		if !valid(neighbor.cell) {
			continue
		}
		space := snakeFloodCount(width, height, blocked, neighbor.cell)
		if space > bestSpace {
			bestSpace = space
			bestDir = neighbor.dir
		}
	}
	return bestDir
}

func snakeFloodCount(width, height int, blocked map[snakeCell]bool, start snakeCell) int {
	seen := map[snakeCell]bool{start: true}
	queue := []snakeCell{start}
	count := 0
	for len(queue) > 0 {
		cell := queue[0]
		queue = queue[1:]
		count++
		for _, next := range []snakeCell{{cell.X + 1, cell.Y}, {cell.X - 1, cell.Y}, {cell.X, cell.Y + 1}, {cell.X, cell.Y - 1}} {
			if next.X < 0 || next.X >= width || next.Y < 0 || next.Y >= height || blocked[next] || seen[next] {
				continue
			}
			seen[next] = true
			queue = append(queue, next)
		}
	}
	return count
}

func (r *playgroundRun) snake() error {
	lastSequence := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		snake, ok := parseSnakeCells(data["snake"])
		if !ok || len(snake) == 0 {
			continue
		}
		foodX, foodY, _ := dataPoint(data, "food")
		food := snakeCell{X: int(foodX), Y: int(foodY)}
		current := dataString(data, "direction")
		desired := chooseSnakeDirection(int(dataFloat(data, "grid_w")), int(dataFloat(data, "grid_h")), snake, food, current)
		if desired == "" || desired == current {
			time.Sleep(r.pollInterval())
			continue
		}
		if key := snakeKey(desired); key != "" {
			if r.trace != nil {
				r.trace.addState(data, map[string]any{"action": desired})
			}
			if err := r.pressKey(key); err != nil {
				return fmt.Errorf("snake key: %w", err)
			}
		}
	}
}

// ---- Dino runner ----------------------------------------------------------

func (r *playgroundRun) chromeDino() error {
	lastSequence := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		if !dataBool(data, "on_ground") {
			continue
		}
		obstacles, _ := data["obstacles"].([]any)
		gap := math.Inf(1)
		for _, raw := range obstacles {
			obstacle, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			x := dataFloat(obstacle, "x")
			width := dataFloat(obstacle, "w")
			distance := x - 120
			if x+width >= 120 && distance >= 0 && distance < gap {
				gap = distance
			}
		}
		action := "wait"
		if gap <= 92 {
			action = "space"
		}
		if r.trace != nil {
			r.trace.addState(data, map[string]any{"action": action})
		}
		if action == "space" {
			if err := r.pressKey("Space"); err != nil {
				return fmt.Errorf("dino jump: %w", err)
			}
		}
	}
}

// ---- Flappy-style game ----------------------------------------------------

func (r *playgroundRun) flappyBird() error {
	lastSequence := -1
	var lastFlap time.Time
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		birdY := dataFloat(data, "bird_y")
		target := 300.0
		if pipes, ok := data["pipes"].([]any); ok {
			bestX := math.Inf(1)
			for _, raw := range pipes {
				pipe, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				x := dataFloat(pipe, "x")
				if x+dataFloat(pipe, "w") < 150 {
					continue
				}
				if x < bestX {
					bestX = x
					target = dataFloat(pipe, "gap_y") + dataFloat(pipe, "gap_h")/2
				}
			}
		}
		if birdY > target+16 && time.Since(lastFlap) >= 45*time.Millisecond {
			if r.trace != nil {
				r.trace.addState(data, map[string]any{"action": "space"})
			}
			if err := r.pressKey("Space"); err != nil {
				return fmt.Errorf("flappy flap: %w", err)
			}
			lastFlap = time.Now()
		}
	}
}

// ---- Pong -----------------------------------------------------------------

func reflectPosition(value, size, low, high float64) float64 {
	span := high - low - size
	if span <= 0 {
		return low
	}
	period := 2 * span
	offset := math.Mod(value-low, period)
	if offset < 0 {
		offset += period
	}
	if offset > span {
		offset = period - offset
	}
	return low + offset
}

func (r *playgroundRun) pong() error {
	lastSequence := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		ball, ok := data["ball"].(map[string]any)
		if !ok {
			continue
		}
		ballX := dataFloat(ball, "x")
		ballY := dataFloat(ball, "y")
		vx := dataFloat(ball, "vx")
		vy := dataFloat(ball, "vy")
		ballSize := dataFloat(data, "ball_size")
		if ballSize <= 0 {
			ballSize = 20
		}
		paddleX := dataFloat(data, "paddle_x")
		paddleW := dataFloat(data, "paddle_w")
		paddleH := dataFloat(data, "paddle_h")
		paddleY := dataFloat(data, "paddle_y")
		targetY := ballY + ballSize/2
		if vx < -0.01 {
			t := (ballX - (paddleX + paddleW)) / -vx
			if t < 0 {
				t = 0
			}
			targetY = reflectPosition(ballY+vy*t, ballSize, 0, 600) + ballSize/2
		}
		center := paddleY + paddleH/2
		diff := targetY - center
		key := ""
		if diff > 14 {
			key = "ArrowDown"
		} else if diff < -14 {
			key = "ArrowUp"
		}
		action := "wait"
		switch key {
		case "ArrowDown":
			action = "down"
		case "ArrowUp":
			action = "up"
		}
		if r.trace != nil {
			r.trace.addState(data, map[string]any{"action": action})
		}
		if key != "" {
			if err := r.pressKey(key); err != nil {
				return fmt.Errorf("pong key: %w", err)
			}
		}
	}
}

// ---- Tetris ---------------------------------------------------------------

func rotateShape(shape [][]int) [][]int {
	if len(shape) == 0 {
		return shape
	}
	rows, cols := len(shape), len(shape[0])
	out := make([][]int, cols)
	for y := 0; y < cols; y++ {
		out[y] = make([]int, rows)
		for x := 0; x < rows; x++ {
			out[y][x] = shape[rows-1-x][y]
		}
	}
	return out
}

func fitsShape(board [][]int, shape [][]int, x, y int) bool {
	for sy, row := range shape {
		for sx, value := range row {
			if value == 0 {
				continue
			}
			by, bx := y+sy, x+sx
			if bx < 0 || bx >= len(board[0]) || by < 0 || by >= len(board) || board[by][bx] != 0 {
				return false
			}
		}
	}
	return true
}

func dropShape(board [][]int, shape [][]int, x int) ([][]int, int, bool) {
	y := 0
	if !fitsShape(board, shape, x, 0) {
		return nil, 0, false
	}
	for fitsShape(board, shape, x, y+1) {
		y++
	}
	next := make([][]int, len(board))
	for i := range board {
		next[i] = append([]int(nil), board[i]...)
	}
	for sy, row := range shape {
		for sx, value := range row {
			if value != 0 {
				next[y+sy][x+sx] = value
			}
		}
	}
	lines := 0
	out := make([][]int, 0, len(board))
	for _, row := range next {
		full := true
		for _, value := range row {
			if value == 0 {
				full = false
				break
			}
		}
		if full {
			lines++
		} else {
			out = append(out, row)
		}
	}
	for len(out) < len(board) {
		out = append([][]int{make([]int, len(board[0]))}, out...)
	}
	return out, lines, true
}

func scoreTetrisBoard(board [][]int, lines int) float64 {
	heights := make([]int, len(board[0]))
	holes := 0
	for x := range heights {
		seenBlock := false
		for y := 0; y < len(board); y++ {
			if board[y][x] != 0 {
				if !seenBlock {
					heights[x] = len(board) - y
					seenBlock = true
				}
			} else if seenBlock {
				holes++
			}
		}
	}
	aggregateHeight := 0
	for _, h := range heights {
		aggregateHeight += h
	}
	bumpiness := 0
	for x := 0; x+1 < len(heights); x++ {
		diff := heights[x] - heights[x+1]
		if diff < 0 {
			diff = -diff
		}
		bumpiness += diff
	}
	return float64(lines)*120 - float64(aggregateHeight)*2 - float64(holes)*18 - float64(bumpiness)*3
}

func chooseTetrisPlan(board [][]int, shape [][]int) (rotations, targetX int) {
	bestScore := math.Inf(-1)
	bestRot, bestX := 0, 0
	current := make([][]int, len(shape))
	for i := range shape {
		current[i] = append([]int(nil), shape[i]...)
	}
	for rotation := 0; rotation < 4; rotation++ {
		width := len(current[0])
		for x := 0; x+width <= len(board[0]); x++ {
			next, lines, ok := dropShape(board, current, x)
			if !ok {
				continue
			}
			score := scoreTetrisBoard(next, lines)
			if score > bestScore+1e-9 || (math.Abs(score-bestScore) <= 1e-9 && rotation < bestRot) {
				bestScore, bestRot, bestX = score, rotation, x
			}
		}
		current = rotateShape(current)
	}
	return bestRot, bestX
}

func parseBoard(raw any) ([][]int, bool) {
	rows, ok := raw.([]any)
	if !ok || len(rows) == 0 {
		return nil, false
	}
	board := make([][]int, len(rows))
	for y, rowValue := range rows {
		row, ok := rowValue.([]any)
		if !ok {
			return nil, false
		}
		board[y] = make([]int, len(row))
		for x, cell := range row {
			number, ok := cell.(float64)
			if !ok {
				return nil, false
			}
			board[y][x] = int(number)
		}
	}
	return board, true
}

func parseShape(raw any) ([][]int, bool) {
	return parseBoard(raw)
}

func parseActivePiece(raw any) (shape [][]int, x, y, rot int, ok bool) {
	active, ok := raw.(map[string]any)
	if !ok {
		return nil, 0, 0, 0, false
	}
	shape, ok = parseShape(active["shape"])
	if !ok {
		return nil, 0, 0, 0, false
	}
	return shape, int(dataFloat(active, "x")), int(dataFloat(active, "y")), int(dataFloat(active, "rot")), true
}

func (r *playgroundRun) tetris() error {
	lastSequence := -1
	keysThisPiece := 0
	lastPieces := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		pieces := int(dataFloat(data, "pieces"))
		if pieces != lastPieces {
			lastPieces = pieces
			keysThisPiece = 0
		}
		board, ok := parseBoard(data["board"])
		if !ok {
			continue
		}
		shape, activeX, _, activeRot, ok := parseActivePiece(data["active"])
		if !ok {
			continue
		}
		rotations, targetX := chooseTetrisPlan(board, shape)
		if rotations < 0 || rotations > 3 {
			rotations = 0
		}
		key := ""
		if rotations > 0 && keysThisPiece < 40 {
			key = "ArrowUp"
		} else if targetX < activeX && keysThisPiece < 50 {
			key = "ArrowLeft"
		} else if targetX > activeX && keysThisPiece < 50 {
			key = "ArrowRight"
		} else {
			key = "Space"
		}
		action := strings.ToLower(key)
		switch key {
		case "ArrowUp":
			action = "up"
		case "ArrowLeft":
			action = "left"
		case "ArrowRight":
			action = "right"
		}
		if r.trace != nil {
			r.trace.addState(data, map[string]any{"action": action})
		}
		_ = activeRot
		if key == "Space" {
			keysThisPiece = 100
		} else {
			keysThisPiece++
		}
		if err := r.pressKey(key); err != nil {
			return fmt.Errorf("tetris key: %w", err)
		}
	}
}

// ---- Rhythm ---------------------------------------------------------------

var rhythmLaneKeys = [4]string{"d", "f", "j", "k"}

func (r *playgroundRun) rhythm() error {
	lastSequence := -1
	lastNote := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		next, ok := data["next"].(map[string]any)
		if !ok || next == nil {
			continue
		}
		index := int(dataFloat(next, "index"))
		if index == lastNote {
			continue
		}
		due := dataFloat(next, "due_in_ms")
		if due > 25 {
			continue
		}
		if due < -250 {
			continue
		}
		lane := int(dataFloat(next, "lane"))
		if lane < 0 || lane >= len(rhythmLaneKeys) {
			continue
		}
		if r.trace != nil {
			r.trace.addState(data, map[string]any{"action": rhythmLaneKeys[lane]})
		}
		if err := r.pressKey(rhythmLaneKeys[lane]); err != nil {
			return fmt.Errorf("rhythm key: %w", err)
		}
		lastNote = index
	}
}

// ---- Minesweeper ----------------------------------------------------------

type mineCell struct{ R, C int }

func parseMineGrid(raw any) ([][]int, bool) {
	rows, ok := raw.([]any)
	if !ok || len(rows) == 0 {
		return nil, false
	}
	grid := make([][]int, len(rows))
	for r, rowValue := range rows {
		row, ok := rowValue.([]any)
		if !ok {
			return nil, false
		}
		grid[r] = make([]int, len(row))
		for c, cell := range row {
			number, ok := cell.(float64)
			if !ok {
				return nil, false
			}
			grid[r][c] = int(number)
		}
	}
	return grid, true
}

func parseBoolGrid(raw any, rows, cols int) ([][]bool, bool) {
	rowsRaw, ok := raw.([]any)
	if !ok || len(rowsRaw) != rows {
		return nil, false
	}
	grid := make([][]bool, rows)
	for r, rowValue := range rowsRaw {
		row, ok := rowValue.([]any)
		if !ok || len(row) != cols {
			return nil, false
		}
		grid[r] = make([]bool, cols)
		for c, cell := range row {
			grid[r][c], _ = cell.(bool)
		}
	}
	return grid, true
}

func mineNeighbors(rows, cols, r, c int) []mineCell {
	out := make([]mineCell, 0, 8)
	for dr := -1; dr <= 1; dr++ {
		for dc := -1; dc <= 1; dc++ {
			if dr == 0 && dc == 0 {
				continue
			}
			nr, nc := r+dr, c+dc
			if nr >= 0 && nr < rows && nc >= 0 && nc < cols {
				out = append(out, mineCell{nr, nc})
			}
		}
	}
	return out
}

type mineMove struct {
	flag   bool
	r, c   int
	reveal bool
}

func chooseMinesweeperMove(revealed [][]int, flagged [][]bool) (mineMove, bool) {
	move, _, ok := chooseMinesweeperMoveWithConfidence(revealed, flagged)
	return move, ok
}

// chooseMinesweeperMoveWithConfidence reports whether the move follows from a
// certain constraint deduction rather than a lowest-risk guess. A hybrid graph
// can route uncertain turns to a model without changing the scripted baseline.
func chooseMinesweeperMoveWithConfidence(revealed [][]int, flagged [][]bool) (mineMove, bool, bool) {
	rows, cols := len(revealed), len(revealed[0])
	type constraint struct {
		count   int
		flags   int
		unknown []mineCell
	}
	constraints := make([]constraint, 0)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			if revealed[r][c] < 0 {
				continue
			}
			item := constraint{count: revealed[r][c]}
			for _, neighbor := range mineNeighbors(rows, cols, r, c) {
				if revealed[neighbor.R][neighbor.C] != -1 {
					continue
				}
				if flagged[neighbor.R][neighbor.C] {
					item.flags++
				} else {
					item.unknown = append(item.unknown, neighbor)
				}
			}
			constraints = append(constraints, item)
		}
	}
	for _, item := range constraints {
		if len(item.unknown) == 0 {
			continue
		}
		if item.count-item.flags == 0 {
			return mineMove{flag: false, r: item.unknown[0].R, c: item.unknown[0].C, reveal: true}, true, true
		}
	}
	for _, item := range constraints {
		if len(item.unknown) == 0 {
			continue
		}
		if item.count-item.flags == len(item.unknown) {
			return mineMove{flag: true, r: item.unknown[0].R, c: item.unknown[0].C}, true, true
		}
	}
	// No certain deduction: pick the hidden unflagged cell with the lowest
	// local mine probability estimated from revealed neighbours.
	bestRisk := math.Inf(1)
	best := mineCell{-1, -1}
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			if revealed[r][c] != -1 || flagged[r][c] {
				continue
			}
			risk := 0.0
			clues := 0
			for _, neighbor := range mineNeighbors(rows, cols, r, c) {
				if revealed[neighbor.R][neighbor.C] <= 0 {
					continue
				}
				unknown, flags := 0, 0
				for _, second := range mineNeighbors(rows, cols, neighbor.R, neighbor.C) {
					if revealed[second.R][second.C] != -1 {
						continue
					}
					if flagged[second.R][second.C] {
						flags++
					} else {
						unknown++
					}
				}
				if unknown > 0 {
					estimate := float64(revealed[neighbor.R][neighbor.C]-flags) / float64(unknown)
					risk += math.Max(0, math.Min(1, estimate))
					clues++
				}
			}
			if clues > 0 {
				risk /= float64(clues)
			} else {
				risk = 0.5
			}
			if risk < bestRisk-1e-9 {
				bestRisk = risk
				best = mineCell{r, c}
			}
		}
	}
	if best.R < 0 {
		return mineMove{}, false, false
	}
	return mineMove{flag: false, r: best.R, c: best.C, reveal: true}, false, true
}

func (r *playgroundRun) minesweeper() error {
	lastSequence := -1
	var next *PlaygroundState
	for {
		if r.resultReady() {
			return nil
		}
		var state PlaygroundState
		if next != nil {
			state = *next
			next = nil
		} else {
			var err error
			state, err = r.waitForState(func(state PlaygroundState) bool {
				return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
			})
			if err != nil {
				return err
			}
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		revealed, ok := parseMineGrid(data["revealed"])
		if !ok {
			continue
		}
		rows, cols := len(revealed), len(revealed[0])
		flagged, ok := parseBoolGrid(data["flagged"], rows, cols)
		if !ok {
			flagged = make([][]bool, rows)
			for i := range flagged {
				flagged[i] = make([]bool, cols)
			}
		}
		move, ok := chooseMinesweeperMove(revealed, flagged)
		if !ok {
			return fmt.Errorf("minesweeper controller has no legal move in an active game")
		}
		if r.trace != nil {
			name := "reveal"
			if move.flag {
				name = "flag"
			}
			r.trace.addState(data, map[string]any{"action": name, "row": move.r, "col": move.c})
		}
		flagMode := dataBool(data, "flag_mode")
		if move.flag != flagMode {
			if err := r.pressKey("f"); err != nil {
				return fmt.Errorf("minesweeper flag toggle: %w", err)
			}
			time.Sleep(r.pollInterval())
			toggled, err := r.nextState(state.Sequence)
			if err != nil {
				return err
			}
			lastSequence = toggled.Sequence
			if toggled.Phase == "done" {
				return nil
			}
		}
		cellSize := dataFloat(data, "cell_size")
		originX := dataFloat(data, "origin_x")
		originY := dataFloat(data, "origin_y")
		x := originX + (float64(move.c)+0.5)*cellSize
		y := originY + (float64(move.r)+0.5)*cellSize
		if err := r.click(x, y); err != nil {
			return fmt.Errorf("minesweeper click: %w", err)
		}
		clicked, err := r.nextState(lastSequence)
		if err != nil {
			if r.ctx.Err() != nil {
				return r.ctx.Err()
			}
			return err
		}
		lastSequence = clicked.Sequence
		if clicked.Phase == "done" {
			return nil
		}
		next = &clicked
	}
}

// sortedMineMoves is a small test seam used by unit tests to make ordering
// explicit. Production callers use chooseMinesweeperMove.
func sortedMineMoves(moves []mineMove) []mineMove {
	out := append([]mineMove(nil), moves...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].r != out[j].r {
			return out[i].r < out[j].r
		}
		return out[i].c < out[j].c
	})
	return out
}
