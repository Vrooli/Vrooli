package benchmarks

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// Deterministic Go models of the turn-based playground fixtures. Each model
// mirrors the browser fixture's rules and PRNG consumption order so a seeded
// closed-loop simulation can be reproduced without a browser. The models are
// intentionally independent of the DOM: policies see the same state maps the
// browser fixture publishes, and actions are canonical fixture actions.

type gameSimulator interface {
	Fixture() string
	Observe() map[string]any
	Step(action map[string]any) (changed bool, err error)
	Done() bool
	Success() bool
	Reason() string
	Metric() float64
	Details() map[string]any
}

func newGameSimulator(fixture string, seed int64, maxMoves, maxSteps int) (gameSimulator, error) {
	// maxSteps is enforced by the evaluation loop; models only accept fixture
	// budgets that exist in the browser (2048 and minesweeper move limits).
	switch fixture {
	case "2048":
		limit := 250
		if maxMoves > 0 && maxMoves < limit {
			limit = maxMoves
		}
		return newSim2048(seed, limit), nil
	case "minesweeper":
		limit := 0
		if maxMoves > 0 {
			limit = maxMoves
			if limit > 10000 {
				limit = 10000
			}
		}
		return newSimMinesweeper(seed, limit), nil
	case "snake":
		return newSimSnake(seed), nil
	case "chrome-dino":
		return newSimDino(seed), nil
	case "flappy-bird":
		return newSimFlappy(seed), nil
	case "pong":
		return newSimPong(seed), nil
	case "tetris":
		return newSimTetris(seed), nil
	case "rhythm":
		return newSimRhythm(seed), nil
	default:
		return nil, fmt.Errorf("no deterministic simulator is declared for fixture %q", fixture)
	}
}

func defaultSimMaxSteps(fixture string) int {
	switch fixture {
	case "2048":
		return 600
	case "minesweeper":
		return 800
	case "snake":
		return 3000
	case "chrome-dino":
		return 2000
	case "flappy-bird":
		return 2500
	case "pong":
		return 6000
	case "tetris":
		return 800
	case "rhythm":
		return 1200
	default:
		return 1000
	}
}

// simRand is the mulberry32 generator used by the playground page. Matching
// the JS integer wrapping lets a simulator seeded with the same trial seed
// reproduce the same initial fixture state.
type simRand struct{ state uint32 }

func newSimRand(seed int64) *simRand {
	return &simRand{state: uint32(seed)}
}

func (r *simRand) Float64() float64 {
	r.state += 0x6D2B79F5
	t := r.state
	t = (t ^ (t >> 15)) * (1 | t)
	t = (t + ((t ^ (t >> 7)) * (61 | t))) ^ t
	return float64(t^(t>>14)) / 4294967296.0
}

func (r *simRand) Between(low, high float64) float64 {
	return low + r.Float64()*(high-low)
}

func simRound(value float64) float64 {
	return math.Floor(value + 0.5)
}

func simRoundTo(value float64, places int) float64 {
	factor := math.Pow(10, float64(places))
	return math.Round(value*factor) / factor
}

func simClamp(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// simStateMap converts a model state struct into the JSON-shaped map the
// declared policies and recorded traces use (numbers as float64).
func simStateMap(value any) map[string]any {
	raw, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func simStateKey(model gameSimulator) string {
	raw, _ := json.Marshal(model.Observe())
	return string(raw)
}

func simActionName(action map[string]any) string {
	name, _ := action["action"].(string)
	return strings.ToLower(strings.TrimSpace(name))
}

// ---- 2048 -----------------------------------------------------------------

type sim2048 struct {
	rng      *simRand
	grid     grid2048
	score    int
	moves    int
	maxMoves int
	done     bool
	success  bool
	reason   string
}

func newSim2048(seed int64, maxMoves int) *sim2048 {
	model := &sim2048{rng: newSimRand(seed), maxMoves: maxMoves}
	model.addTile()
	model.addTile()
	return model
}

func (m *sim2048) Fixture() string { return "2048" }

func (m *sim2048) Observe() map[string]any {
	rows := make([][]int, 4)
	for y := 0; y < 4; y++ {
		rows[y] = make([]int, 4)
		for x := 0; x < 4; x++ {
			rows[y][x] = m.grid[y*4+x]
		}
	}
	return simStateMap(struct {
		Grid    [][]int `json:"grid"`
		Score   int     `json:"score"`
		Moves   int     `json:"moves"`
		MaxTile int     `json:"max_tile"`
	}{Grid: rows, Score: m.score, Moves: m.moves, MaxTile: m.maxTile()})
}

func (m *sim2048) maxTile() int {
	maxTile := 0
	for _, value := range m.grid {
		if value > maxTile {
			maxTile = value
		}
	}
	return maxTile
}

func (m *sim2048) addTile() {
	empty := empty2048(m.grid)
	if len(empty) == 0 {
		return
	}
	index := empty[int(m.rng.Float64()*float64(len(empty)))]
	if m.rng.Float64() < 0.9 {
		m.grid[index] = 2
	} else {
		m.grid[index] = 4
	}
}

func (m *sim2048) slideLine(line [4]int) ([4]int, int, bool) {
	var compact [4]int
	length := 0
	for _, value := range line {
		if value != 0 {
			compact[length] = value
			length++
		}
	}
	var out [4]int
	write, gained := 0, 0
	for i := 0; i < length; i++ {
		if i+1 < length && compact[i] == compact[i+1] && compact[i] != 0 {
			out[write] = compact[i] * 2
			gained += out[write]
			write++
			i++
		} else {
			out[write] = compact[i]
			write++
		}
	}
	moved := false
	for i := 0; i < 4; i++ {
		if out[i] != line[i] {
			moved = true
		}
	}
	return out, gained, moved
}

func (m *sim2048) move(direction string) (grid2048, int, bool) {
	next := m.grid
	moved, gained := false, 0
	switch direction {
	case "left", "right":
		for y := 0; y < 4; y++ {
			var line [4]int
			for x := 0; x < 4; x++ {
				if direction == "left" {
					line[x] = m.grid[y*4+x]
				} else {
					line[x] = m.grid[y*4+3-x]
				}
			}
			slid, lineGain, changed := m.slideLine(line)
			moved = moved || changed
			gained += lineGain
			for x := 0; x < 4; x++ {
				if direction == "left" {
					next[y*4+x] = slid[x]
				} else {
					next[y*4+3-x] = slid[x]
				}
			}
		}
	case "up", "down":
		for x := 0; x < 4; x++ {
			var line [4]int
			for y := 0; y < 4; y++ {
				if direction == "up" {
					line[y] = m.grid[y*4+x]
				} else {
					line[y] = m.grid[(3-y)*4+x]
				}
			}
			slid, lineGain, changed := m.slideLine(line)
			moved = moved || changed
			gained += lineGain
			for y := 0; y < 4; y++ {
				if direction == "up" {
					next[y*4+x] = slid[y]
				} else {
					next[(3-y)*4+x] = slid[y]
				}
			}
		}
	}
	if !moved {
		return m.grid, 0, false
	}
	return next, gained, true
}

func (m *sim2048) anyMove() bool {
	for _, direction := range []string{"left", "right", "up", "down"} {
		if _, _, moved := m.move(direction); moved {
			return true
		}
	}
	return false
}

func (m *sim2048) finish(reason string) {
	if m.done {
		return
	}
	m.done = true
	m.reason = reason
	m.success = m.maxTile() >= 128
}

func (m *sim2048) Step(action map[string]any) (bool, error) {
	if m.done {
		return false, nil
	}
	direction := simActionName(action)
	switch direction {
	case "arrowleft":
		direction = "left"
	case "arrowright":
		direction = "right"
	case "arrowup":
		direction = "up"
	case "arrowdown":
		direction = "down"
	}
	switch direction {
	case "left", "right", "up", "down":
	default:
		return false, fmt.Errorf("2048 action %q is not a direction", direction)
	}
	next, gained, moved := m.move(direction)
	if !moved {
		return false, nil
	}
	m.grid = next
	m.moves++
	m.score += gained
	m.addTile()
	switch {
	case m.maxTile() >= 512:
		m.finish("reached_512")
	case m.moves >= m.maxMoves:
		m.finish("turn_budget")
	case !m.anyMove():
		m.finish("no_moves")
	}
	return true, nil
}

func (m *sim2048) Done() bool     { return m.done }
func (m *sim2048) Success() bool  { return m.success }
func (m *sim2048) Reason() string { return m.reason }
func (m *sim2048) Metric() float64 {
	return float64(m.maxTile())
}
func (m *sim2048) Details() map[string]any {
	return map[string]any{"score": m.score, "moves": m.moves, "max_tile": m.maxTile()}
}

// ---- Minesweeper ----------------------------------------------------------

const (
	simMineRows  = 8
	simMineCols  = 8
	simMineCount = 10
)

type simMinesweeper struct {
	rng          *simRand
	mines        [][]bool
	revealed     [][]int
	flagged      [][]bool
	firstClick   bool
	done         bool
	success      bool
	status       string
	reason       string
	interactions int
	moveLimit    int
}

func newSimMinesweeper(seed int64, moveLimit int) *simMinesweeper {
	model := &simMinesweeper{rng: newSimRand(seed), moveLimit: moveLimit, firstClick: true, status: "active"}
	model.mines = make([][]bool, simMineRows)
	model.revealed = make([][]int, simMineRows)
	model.flagged = make([][]bool, simMineRows)
	for r := 0; r < simMineRows; r++ {
		model.mines[r] = make([]bool, simMineCols)
		model.revealed[r] = make([]int, simMineCols)
		model.flagged[r] = make([]bool, simMineCols)
		for c := 0; c < simMineCols; c++ {
			model.revealed[r][c] = -1
		}
	}
	positions := make([]mineCell, 0, simMineRows*simMineCols)
	for r := 0; r < simMineRows; r++ {
		for c := 0; c < simMineCols; c++ {
			positions = append(positions, mineCell{r, c})
		}
	}
	for i := 0; i < simMineCount; i++ {
		pick := int(model.rng.Float64() * float64(len(positions)))
		cell := positions[pick]
		positions = append(positions[:pick], positions[pick+1:]...)
		model.mines[cell.R][cell.C] = true
	}
	return model
}

func (m *simMinesweeper) Fixture() string { return "minesweeper" }

func (m *simMinesweeper) safeTotal() int {
	total := 0
	for r := 0; r < simMineRows; r++ {
		for c := 0; c < simMineCols; c++ {
			if !m.mines[r][c] {
				total++
			}
		}
	}
	return total
}

func (m *simMinesweeper) safeRevealed() int {
	total := 0
	for r := 0; r < simMineRows; r++ {
		for c := 0; c < simMineCols; c++ {
			if !m.mines[r][c] && m.revealed[r][c] >= 0 {
				total++
			}
		}
	}
	return total
}

func (m *simMinesweeper) Observe() map[string]any {
	return simStateMap(struct {
		Rows         int      `json:"rows"`
		Cols         int      `json:"cols"`
		CellSize     int      `json:"cell_size"`
		OriginX      int      `json:"origin_x"`
		OriginY      int      `json:"origin_y"`
		Revealed     [][]int  `json:"revealed"`
		Flagged      [][]bool `json:"flagged"`
		FlagMode     bool     `json:"flag_mode"`
		Status       string   `json:"status"`
		SafeTotal    int      `json:"safe_total"`
		SafeRevealed int      `json:"safe_revealed"`
	}{
		Rows: simMineRows, Cols: simMineCols, CellSize: 56, OriginX: 176, OriginY: 60,
		Revealed: m.revealed, Flagged: m.flagged, Status: m.status,
		SafeTotal: m.safeTotal(), SafeRevealed: m.safeRevealed(),
	})
}

func (m *simMinesweeper) countAt(r, c int) int {
	count := 0
	for _, neighbor := range mineNeighbors(simMineRows, simMineCols, r, c) {
		if m.mines[neighbor.R][neighbor.C] {
			count++
		}
	}
	return count
}

func (m *simMinesweeper) ensureFirstClickSafe(r, c int) {
	if !m.mines[r][c] {
		return
	}
	for rr := 0; rr < simMineRows; rr++ {
		for cc := 0; cc < simMineCols; cc++ {
			if !m.mines[rr][cc] && !(rr == r && cc == c) {
				m.mines[rr][cc] = true
				m.mines[r][c] = false
				return
			}
		}
	}
}

func (m *simMinesweeper) end(won bool, reason string) {
	if m.done {
		return
	}
	m.done = true
	m.success = won
	m.reason = reason
	if won {
		m.status = "won"
	} else {
		m.status = "lost"
	}
}

func (m *simMinesweeper) reveal(r, c int) {
	if m.revealed[r][c] != -1 || m.flagged[r][c] {
		return
	}
	if m.mines[r][c] {
		m.revealed[r][c] = 9
		m.end(false, "mine")
		return
	}
	queue := []mineCell{{r, c}}
	for len(queue) > 0 {
		cell := queue[0]
		queue = queue[1:]
		if m.revealed[cell.R][cell.C] != -1 || m.flagged[cell.R][cell.C] {
			continue
		}
		m.revealed[cell.R][cell.C] = m.countAt(cell.R, cell.C)
		if m.revealed[cell.R][cell.C] == 0 {
			for _, neighbor := range mineNeighbors(simMineRows, simMineCols, cell.R, cell.C) {
				if m.revealed[neighbor.R][neighbor.C] == -1 {
					queue = append(queue, neighbor)
				}
			}
		}
	}
	if m.safeRevealed() >= m.safeTotal() {
		m.end(true, "won")
	}
}

func (m *simMinesweeper) Step(action map[string]any) (bool, error) {
	if m.done {
		return false, nil
	}
	name := simActionName(action)
	r, okRow := actionInteger(action["row"])
	c, okCol := actionInteger(action["col"])
	if !okRow || !okCol || r < 0 || r >= simMineRows || c < 0 || c >= simMineCols {
		return false, fmt.Errorf("minesweeper action %q requires in-bounds row and col", name)
	}
	switch name {
	case "flag":
		if m.revealed[r][c] == -1 {
			m.flagged[r][c] = !m.flagged[r][c]
		}
		m.interactions++
		if !m.done && m.moveLimit > 0 && m.interactions >= m.moveLimit {
			m.end(false, "turn_budget")
		}
		return true, nil
	case "reveal":
		if m.revealed[r][c] != -1 || m.flagged[r][c] {
			return false, nil
		}
		if m.firstClick {
			m.ensureFirstClickSafe(r, c)
			m.firstClick = false
		}
		m.reveal(r, c)
		if m.done {
			return true, nil
		}
		m.interactions++
		if m.moveLimit > 0 && m.interactions >= m.moveLimit {
			m.end(false, "turn_budget")
		}
		return true, nil
	default:
		return false, fmt.Errorf("minesweeper action %q must be reveal or flag", name)
	}
}

func (m *simMinesweeper) Done() bool    { return m.done }
func (m *simMinesweeper) Success() bool { return m.success }
func (m *simMinesweeper) Reason() string {
	return m.reason
}
func (m *simMinesweeper) Metric() float64 {
	total := m.safeTotal()
	if total == 0 {
		return 0
	}
	return simRoundTo(float64(m.safeRevealed())/float64(total), 4)
}
func (m *simMinesweeper) Details() map[string]any {
	flags := 0
	for r := range m.flagged {
		for _, value := range m.flagged[r] {
			if value {
				flags++
			}
		}
	}
	return map[string]any{
		"safe_revealed": m.safeRevealed(), "safe_total": m.safeTotal(),
		"interactions": m.interactions, "flags": flags,
	}
}

// ---- Snake ----------------------------------------------------------------

type simSnake struct {
	rng       *simRand
	width     int
	height    int
	snake     []snakeCell
	direction string
	pending   string
	food      snakeCell
	ticks     int
	done      bool
	success   bool
	reason    string
}

func newSimSnake(seed int64) *simSnake {
	model := &simSnake{
		rng: newSimRand(seed), width: 20, height: 15,
		snake:     []snakeCell{{5, 7}, {4, 7}, {3, 7}},
		direction: "right", pending: "right", food: snakeCell{12, 7},
	}
	model.placeFood()
	return model
}

func (m *simSnake) Fixture() string { return "snake" }

func (m *simSnake) placeFood() {
	free := make([]snakeCell, 0, m.width*m.height-len(m.snake))
	for y := 0; y < m.height; y++ {
		for x := 0; x < m.width; x++ {
			occupied := false
			for _, cell := range m.snake {
				if cell.X == x && cell.Y == y {
					occupied = true
					break
				}
			}
			if !occupied {
				free = append(free, snakeCell{x, y})
			}
		}
	}
	if len(free) > 0 {
		m.food = free[int(m.rng.Float64()*float64(len(free)))]
	}
}

func (m *simSnake) Observe() map[string]any {
	body := make([]map[string]int, 0, len(m.snake))
	for _, cell := range m.snake {
		body = append(body, map[string]int{"x": cell.X, "y": cell.Y})
	}
	return simStateMap(map[string]any{
		"grid_w": m.width, "grid_h": m.height, "snake": body,
		"food":      map[string]int{"x": m.food.X, "y": m.food.Y},
		"direction": m.direction, "length": len(m.snake), "ticks": m.ticks,
	})
}

func (m *simSnake) end(success bool, reason string) {
	if m.done {
		return
	}
	m.done = true
	m.success = success
	m.reason = reason
}

func (m *simSnake) Step(action map[string]any) (bool, error) {
	if m.done {
		return false, nil
	}
	name := simActionName(action)
	switch name {
	case "", "wait":
	case "up", "down", "left", "right":
		opposite := map[string]string{"up": "down", "down": "up", "left": "right", "right": "left"}
		if name != opposite[m.direction] {
			m.pending = name
		}
	default:
		return false, fmt.Errorf("snake action %q is not a direction or wait", name)
	}
	m.direction = m.pending
	head := m.snake[0]
	next := snakeCell{head.X, head.Y}
	switch m.direction {
	case "right":
		next.X++
	case "left":
		next.X--
	case "down":
		next.Y++
	case "up":
		next.Y--
	}
	if next.X < 0 || next.X >= m.width || next.Y < 0 || next.Y >= m.height {
		m.end(false, "collision")
		return true, nil
	}
	willEat := next.X == m.food.X && next.Y == m.food.Y
	bodyLimit := len(m.snake) - 1
	if willEat {
		bodyLimit = len(m.snake)
	}
	for i := 0; i < bodyLimit; i++ {
		if m.snake[i] == next {
			m.end(false, "collision")
			return true, nil
		}
	}
	m.snake = append([]snakeCell{next}, m.snake...)
	if willEat {
		if len(m.snake) >= 20 {
			m.placeFood()
			m.end(true, "goal")
			return true, nil
		}
		m.placeFood()
	} else {
		m.snake = m.snake[:len(m.snake)-1]
	}
	m.ticks++
	return true, nil
}

func (m *simSnake) Done() bool    { return m.done }
func (m *simSnake) Success() bool { return m.success }
func (m *simSnake) Reason() string {
	return m.reason
}
func (m *simSnake) Metric() float64 { return float64(len(m.snake)) }
func (m *simSnake) Details() map[string]any {
	return map[string]any{"length": len(m.snake), "ticks": m.ticks}
}

// ---- Dino runner ----------------------------------------------------------

type simObstacle struct {
	x, w, h float64
	passed  bool
}

type simDino struct {
	rng       *simRand
	jumpY     float64
	vy        float64
	onGround  bool
	distance  float64
	obstacles []simObstacle
	passed    int
	total     int
	done      bool
	success   bool
	reason    string
}

func newSimDino(seed int64) *simDino {
	model := &simDino{rng: newSimRand(seed), onGround: true, total: 6}
	x := 640.0
	for i := 0; i < model.total; i++ {
		h := simRound(model.rng.Between(36, 56))
		model.obstacles = append(model.obstacles, simObstacle{x: x, w: 22, h: h})
		x += model.rng.Between(205, 250)
	}
	return model
}

func (m *simDino) Fixture() string { return "chrome-dino" }

func (m *simDino) Observe() map[string]any {
	obstacles := make([]map[string]any, 0, len(m.obstacles))
	for _, obstacle := range m.obstacles {
		obstacles = append(obstacles, map[string]any{"x": obstacle.x, "w": obstacle.w, "h": obstacle.h})
	}
	return simStateMap(map[string]any{
		"dino_y": m.jumpY, "dino_vy": m.vy, "on_ground": m.onGround,
		"speed": 300.0, "obstacles": obstacles,
		"distance": simRound(m.distance), "passed": m.passed,
	})
}

func (m *simDino) end(success bool, reason string) {
	if m.done {
		return
	}
	m.done = true
	m.success = success
	m.reason = reason
}

func (m *simDino) Step(action map[string]any) (bool, error) {
	if m.done {
		return false, nil
	}
	name := simActionName(action)
	switch name {
	case "", "wait":
	case "space", "up", "arrowup", " ":
		if m.onGround {
			m.vy = 700
			m.onGround = false
		}
	default:
		return false, fmt.Errorf("chrome-dino action %q is not space or wait", name)
	}
	const dt = 0.025
	const speed = 300.0
	const gravity = 2200.0
	const dinoX, dinoW = 80.0, 40.0
	if !m.onGround {
		m.jumpY += m.vy * dt
		m.vy -= gravity * dt
		if m.jumpY <= 0 {
			m.jumpY = 0
			m.vy = 0
			m.onGround = true
		}
	}
	m.distance += speed * dt
	for i := range m.obstacles {
		obstacle := &m.obstacles[i]
		obstacle.x -= speed * dt
		if !obstacle.passed && obstacle.x+obstacle.w < dinoX {
			obstacle.passed = true
			m.passed++
		}
		overlapX := obstacle.x < dinoX+dinoW && obstacle.x+obstacle.w > dinoX
		if overlapX && m.jumpY < obstacle.h {
			m.end(false, "collision")
			return true, nil
		}
	}
	if m.passed >= m.total {
		m.end(true, "completed")
	}
	return true, nil
}

func (m *simDino) Done() bool    { return m.done }
func (m *simDino) Success() bool { return m.success }
func (m *simDino) Reason() string {
	return m.reason
}
func (m *simDino) Metric() float64 {
	return float64(m.passed*100 + int(math.Floor(m.distance/10)))
}
func (m *simDino) Details() map[string]any {
	return map[string]any{"passed": m.passed, "distance": simRound(m.distance)}
}

// ---- Flappy-style game ----------------------------------------------------

type simPipe struct {
	x, gapY float64
	passed  bool
}

type simFlappy struct {
	rng     *simRand
	birdY   float64
	vy      float64
	pipes   []simPipe
	passed  int
	total   int
	done    bool
	success bool
	reason  string
}

func newSimFlappy(seed int64) *simFlappy {
	model := &simFlappy{rng: newSimRand(seed), birdY: 270, total: 6}
	x := 560.0
	for i := 0; i < model.total; i++ {
		gapY := simRound(model.rng.Between(70, 390))
		model.pipes = append(model.pipes, simPipe{x: x, gapY: gapY})
		x += model.rng.Between(210, 260)
	}
	return model
}

func (m *simFlappy) Fixture() string { return "flappy-bird" }

func (m *simFlappy) Observe() map[string]any {
	pipes := make([]map[string]any, 0, len(m.pipes))
	for _, pipe := range m.pipes {
		pipes = append(pipes, map[string]any{"x": pipe.x, "w": 60.0, "gap_y": pipe.gapY, "gap_h": 140.0})
	}
	return simStateMap(map[string]any{
		"bird_y": m.birdY, "bird_vy": m.vy, "pipes": pipes, "passed": m.passed,
	})
}

func (m *simFlappy) end(success bool, reason string) {
	if m.done {
		return
	}
	m.done = true
	m.success = success
	m.reason = reason
}

func (m *simFlappy) Step(action map[string]any) (bool, error) {
	if m.done {
		return false, nil
	}
	name := simActionName(action)
	switch name {
	case "", "wait":
	case "space", "up", "arrowup", " ":
		m.vy = -330
	default:
		return false, fmt.Errorf("flappy-bird action %q is not space or wait", name)
	}
	const dt = 0.025
	const speed = 160.0
	const gravity = 900.0
	const birdX, birdSize, pipeW, gapH = 160.0, 26.0, 60.0, 140.0
	m.vy += gravity * dt
	m.birdY += m.vy * dt
	for i := range m.pipes {
		pipe := &m.pipes[i]
		pipe.x -= speed * dt
		if !pipe.passed && pipe.x+pipeW < birdX {
			pipe.passed = true
			m.passed++
		}
		overlapX := pipe.x < birdX+birdSize && pipe.x+pipeW > birdX
		if overlapX && (m.birdY < pipe.gapY || m.birdY+birdSize > pipe.gapY+gapH) {
			m.end(false, "collision")
			return true, nil
		}
	}
	if m.birdY <= 0 || m.birdY+birdSize >= 600 {
		m.end(false, "collision")
		return true, nil
	}
	if m.passed >= m.total {
		m.end(true, "completed")
	}
	return true, nil
}

func (m *simFlappy) Done() bool    { return m.done }
func (m *simFlappy) Success() bool { return m.success }
func (m *simFlappy) Reason() string {
	return m.reason
}
func (m *simFlappy) Metric() float64 { return float64(m.passed) }
func (m *simFlappy) Details() map[string]any {
	return map[string]any{"passed": m.passed}
}

// ---- Pong -----------------------------------------------------------------

type simBall struct {
	x, y, vx, vy float64
}

type simPong struct {
	rng        *simRand
	paddleY    float64
	ball       *simBall
	returns    int
	misses     int
	total      int
	serveDelay int
	done       bool
	success    bool
	reason     string
	percent    float64
}

func newSimPong(seed int64) *simPong {
	// 300 ms initial serve delay at the fixture's 25 ms tick.
	return &simPong{rng: newSimRand(seed), paddleY: 250, total: 10, serveDelay: 12}
}

func (m *simPong) Fixture() string { return "pong" }

func (m *simPong) Observe() map[string]any {
	data := map[string]any{
		"paddle_x": 40.0, "paddle_w": 16.0, "paddle_h": 100.0, "paddle_y": m.paddleY,
		"ball_size": 20.0, "returns": m.returns, "misses": m.misses,
	}
	if m.ball != nil {
		data["ball"] = map[string]any{"x": m.ball.x, "y": m.ball.y, "vx": m.ball.vx, "vy": m.ball.vy}
	}
	return simStateMap(data)
}

func (m *simPong) serve() {
	// Keep the browser fixture's random draw order: vy first, then y.
	vy := m.rng.Between(-200, 200)
	y := simRound(m.rng.Between(40, 540))
	m.ball = &simBall{x: 560, y: y, vx: -280, vy: vy}
}

func (m *simPong) end() {
	if m.done {
		return
	}
	m.done = true
	served := m.returns + m.misses
	if served > 0 {
		m.percent = simRoundTo(float64(m.returns)/float64(served)*100, 2)
	}
	m.success = m.percent >= 80
	m.reason = "completed"
}

func (m *simPong) Step(action map[string]any) (bool, error) {
	if m.done {
		return false, nil
	}
	name := simActionName(action)
	switch name {
	case "", "wait":
	case "up", "arrowup":
		m.paddleY = simClamp(m.paddleY-32, 0, 500)
	case "down", "arrowdown":
		m.paddleY = simClamp(m.paddleY+32, 0, 500)
	default:
		return false, fmt.Errorf("pong action %q is not up, down or wait", name)
	}
	const dt = 0.025
	const paddleX, paddleW, paddleH, paddleStep, ballSize = 40.0, 16.0, 100.0, 32.0, 20.0
	_ = paddleStep
	if m.ball == nil {
		if m.serveDelay > 0 {
			m.serveDelay--
			if m.serveDelay == 0 {
				if m.returns+m.misses >= m.total {
					m.end()
				} else {
					m.serve()
				}
			}
		}
		return true, nil
	}
	ball := m.ball
	ball.x += ball.vx * dt
	ball.y += ball.vy * dt
	if ball.y < 0 {
		ball.y = 0
		ball.vy = math.Abs(ball.vy)
	}
	if ball.y+ballSize > 600 {
		ball.y = 600 - ballSize
		ball.vy = -math.Abs(ball.vy)
	}
	if ball.vx < 0 && ball.x <= paddleX+paddleW && ball.x+ballSize >= paddleX &&
		ball.y+ballSize >= m.paddleY && ball.y <= m.paddleY+paddleH {
		m.returns++
		m.ball = nil
		if m.returns+m.misses >= m.total {
			m.end()
			return true, nil
		}
		m.serveDelay = 4
		return true, nil
	}
	if ball.x+ballSize < 0 {
		m.misses++
		m.ball = nil
		if m.returns+m.misses >= m.total {
			m.end()
			return true, nil
		}
		m.serveDelay = 4
		return true, nil
	}
	return true, nil
}

func (m *simPong) Done() bool    { return m.done }
func (m *simPong) Success() bool { return m.success }
func (m *simPong) Reason() string {
	return m.reason
}
func (m *simPong) Metric() float64 { return m.percent }
func (m *simPong) Details() map[string]any {
	return map[string]any{"returns": m.returns, "misses": m.misses, "served": m.returns + m.misses}
}

// ---- Tetris ---------------------------------------------------------------

var simTetrisPieces = []struct {
	kind  string
	shape [][]int
}{
	{"I", [][]int{{1, 1, 1, 1}}},
	{"O", [][]int{{1, 1}, {1, 1}}},
	{"T", [][]int{{0, 1, 0}, {1, 1, 1}}},
	{"S", [][]int{{0, 1, 1}, {1, 1, 0}}},
	{"Z", [][]int{{1, 1, 0}, {0, 1, 1}}},
	{"J", [][]int{{1, 0, 0}, {1, 1, 1}}},
	{"L", [][]int{{0, 0, 1}, {1, 1, 1}}},
}

type simPiece struct {
	kind  string
	shape [][]int
	x, y  int
	rot   int
}

type simTetris struct {
	rng       *simRand
	board     [][]int
	active    *simPiece
	lines     int
	score     int
	pieces    int
	actionSeq int
	done      bool
	success   bool
	reason    string
}

func newSimTetris(seed int64) *simTetris {
	model := &simTetris{rng: newSimRand(seed)}
	model.board = make([][]int, 20)
	for row := range model.board {
		model.board[row] = make([]int, 10)
	}
	model.spawn()
	return model
}

func (m *simTetris) Fixture() string { return "tetris" }

func (m *simTetris) spawn() bool {
	index := int(m.rng.Float64() * float64(len(simTetrisPieces)))
	piece := simTetrisPieces[index]
	shape := make([][]int, len(piece.shape))
	for i := range piece.shape {
		shape[i] = append([]int(nil), piece.shape[i]...)
	}
	active := &simPiece{
		kind: piece.kind, shape: shape,
		x: (10 - len(shape[0])) / 2,
	}
	if !fitsShape(m.board, active.shape, active.x, active.y) {
		m.active = nil
		m.endGame("game_over")
		return false
	}
	m.active = active
	return true
}

func (m *simTetris) clearLines() {
	kept := make([][]int, 0, len(m.board))
	for _, row := range m.board {
		full := true
		for _, value := range row {
			if value == 0 {
				full = false
				break
			}
		}
		if !full {
			kept = append(kept, row)
		}
	}
	cleared := len(m.board) - len(kept)
	for len(kept) < len(m.board) {
		kept = append([][]int{make([]int, len(m.board[0]))}, kept...)
	}
	m.board = kept
	if cleared > 0 {
		m.lines += cleared
		m.score += cleared * cleared * 100
	}
}

func (m *simTetris) lock() {
	if m.active == nil {
		return
	}
	for y, row := range m.active.shape {
		for x, value := range row {
			if value == 0 {
				continue
			}
			by := m.active.y + y
			if by >= 0 && by < len(m.board) {
				m.board[by][m.active.x+x] = 1
			}
		}
	}
	m.clearLines()
	m.pieces++
	m.active = nil
	if m.pieces >= 12 {
		m.endGame("piece_limit")
		return
	}
	m.spawn()
}

func (m *simTetris) endGame(reason string) {
	if m.done {
		return
	}
	m.done = true
	m.active = nil
	m.reason = reason
	m.success = m.lines >= 3
}

func (m *simTetris) Observe() map[string]any {
	board := make([][]int, len(m.board))
	for row := range m.board {
		board[row] = append([]int(nil), m.board[row]...)
	}
	var active any
	if m.active != nil {
		shape := make([][]int, len(m.active.shape))
		for row := range m.active.shape {
			shape[row] = append([]int(nil), m.active.shape[row]...)
		}
		active = map[string]any{
			"type": m.active.kind, "shape": shape,
			"x": m.active.x, "y": m.active.y, "rot": m.active.rot,
		}
	}
	return simStateMap(map[string]any{
		"board": board, "active": active, "lines": m.lines,
		"score": m.score, "pieces": m.pieces, "action_seq": m.actionSeq,
	})
}

func (m *simTetris) Step(action map[string]any) (bool, error) {
	if m.done || m.active == nil {
		return false, nil
	}
	name := simActionName(action)
	switch name {
	case "arrowleft":
		name = "left"
	case "arrowright":
		name = "right"
	case "arrowup":
		name = "up"
	case "arrowdown":
		name = "down"
	case " ":
		name = "space"
	}
	switch name {
	case "left", "right", "up", "down", "space":
	default:
		return false, fmt.Errorf("tetris action %q is not left, right, up, down or space", name)
	}
	before := simStateKey(m)
	m.actionSeq++
	switch name {
	case "left":
		if fitsShape(m.board, m.active.shape, m.active.x-1, m.active.y) {
			m.active.x--
		}
	case "right":
		if fitsShape(m.board, m.active.shape, m.active.x+1, m.active.y) {
			m.active.x++
		}
	case "up":
		rotated := rotateShape(m.active.shape)
		for _, offset := range []int{0, -1, 1, -2, 2} {
			if fitsShape(m.board, rotated, m.active.x+offset, m.active.y) {
				m.active.shape = rotated
				m.active.x += offset
				m.active.rot = (m.active.rot + 1) % 4
				break
			}
		}
	case "down":
		if fitsShape(m.board, m.active.shape, m.active.x, m.active.y+1) {
			m.active.y++
		} else {
			m.lock()
		}
	case "space":
		for m.active != nil && fitsShape(m.board, m.active.shape, m.active.x, m.active.y+1) {
			m.active.y++
		}
		m.lock()
	}
	return before != simStateKey(m), nil
}

func (m *simTetris) Done() bool    { return m.done }
func (m *simTetris) Success() bool { return m.success }
func (m *simTetris) Reason() string {
	return m.reason
}
func (m *simTetris) Metric() float64 { return float64(m.lines) }
func (m *simTetris) Details() map[string]any {
	return map[string]any{"lines": m.lines, "score": m.score, "pieces": m.pieces}
}

// ---- Rhythm ---------------------------------------------------------------

type simNote struct {
	lane   int
	time   float64
	hit    bool
	missed bool
	err    float64
}

type simRhythm struct {
	rng     *simRand
	notes   []simNote
	nowMS   float64
	tickMS  float64
	hits    int
	misses  int
	total   int
	done    bool
	success bool
	reason  string
}

func newSimRhythm(seed int64) *simRhythm {
	model := &simRhythm{rng: newSimRand(seed), tickMS: 20, total: 8}
	started := 900.0
	offset := 0.0
	for i := 0; i < model.total; i++ {
		lane := int(model.rng.Float64() * 4)
		model.notes = append(model.notes, simNote{lane: lane, time: started + offset})
		offset += simRound(model.rng.Between(750, 950))
	}
	return model
}

func (m *simRhythm) Fixture() string { return "rhythm" }

func (m *simRhythm) nextNote() (int, *simNote) {
	for i := range m.notes {
		if !m.notes[i].hit && !m.notes[i].missed {
			return i, &m.notes[i]
		}
	}
	return -1, nil
}

func (m *simRhythm) timingError() float64 {
	if len(m.notes) == 0 {
		return 0
	}
	total := 0.0
	for _, note := range m.notes {
		if note.hit {
			total += note.err
		} else {
			total += 250
		}
	}
	return simRoundTo(total/float64(len(m.notes)), 2)
}

func (m *simRhythm) Observe() map[string]any {
	var next any
	if index, note := m.nextNote(); note != nil {
		next = map[string]any{
			"index": index, "lane": note.lane,
			"due_in_ms": simRound((note.time-m.nowMS)*10) / 10,
		}
	}
	return simStateMap(map[string]any{
		"next": next, "hits": m.hits, "misses": m.misses,
		"total": m.total, "timing_error_ms": m.timingError(),
	})
}

func (m *simRhythm) maybeEnd() {
	if m.done {
		return
	}
	if _, note := m.nextNote(); note != nil {
		return
	}
	m.done = true
	m.reason = "completed"
	metric := m.timingError()
	m.success = m.hits >= 6 && metric <= 120
}

func (m *simRhythm) Step(action map[string]any) (bool, error) {
	if m.done {
		return false, nil
	}
	name := simActionName(action)
	if name != "" && name != "wait" {
		lane := -1
		for i, key := range rhythmLaneKeys {
			if name == key {
				lane = i
				break
			}
		}
		if lane < 0 {
			return false, fmt.Errorf("rhythm action %q is not a lane key or wait", name)
		}
		if _, note := m.nextNote(); note != nil {
			if note.lane == lane && m.nowMS >= note.time-250 && m.nowMS <= note.time+250 {
				note.hit = true
				note.err = math.Abs(m.nowMS - note.time)
				m.hits++
			}
		}
		m.maybeEnd()
		if m.done {
			return true, nil
		}
	}
	m.nowMS += m.tickMS
	for i := range m.notes {
		note := &m.notes[i]
		if !note.hit && !note.missed && m.nowMS > note.time+250 {
			note.missed = true
			m.misses++
		}
	}
	m.maybeEnd()
	return true, nil
}

func (m *simRhythm) Done() bool    { return m.done }
func (m *simRhythm) Success() bool { return m.success }
func (m *simRhythm) Reason() string {
	return m.reason
}
func (m *simRhythm) Metric() float64 { return m.timingError() }
func (m *simRhythm) Details() map[string]any {
	return map[string]any{"hits": m.hits, "misses": m.misses, "total": m.total}
}
