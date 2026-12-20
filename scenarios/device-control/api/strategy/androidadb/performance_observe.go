package androidadb

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ObservePerformance collects one bounded, point-in-time device performance
// snapshot over ADB. It is read-only: it reads /proc, runs one short `top`
// sample, and asks the thermal service. It never mutates state, never occupies
// an input lease and never starts a monitor. Every probe is independently
// bounded, so a missing metric is reported in Unavailable rather than failing
// the whole observation.
func (a *Adapter) ObservePerformance(ctx context.Context, query strategy.PerformanceQuery) (strategy.PerformanceSnapshot, error) {
	bounded, ok := a.runner.(boundedRunner)
	if !ok {
		return strategy.PerformanceSnapshot{}, fmt.Errorf("bounded performance diagnostics unavailable on this transport")
	}
	run := func(maxBytes int, args ...string) ([]byte, error) {
		return bounded.RunBounded(ctx, "adb", maxBytes, a.args(args...)...)
	}
	now := time.Now().UTC()
	snap := strategy.PerformanceSnapshot{ObservedAt: now, StrategyID: a.ID(), Unavailable: map[string]string{}}
	note := func(metric, reason string) { snap.Unavailable[metric] = reason }

	sampleSeconds := clampInt(roundSeconds(query.SampleMS), 1, 5)
	topN := clampInt(query.TopN, 1, 200)
	if topN == 0 {
		topN = 25
	}

	// Total CPU is derived from two /proc/stat reads that bracket the top
	// sample, so the busy percentage and the per-process shares describe the
	// same window instead of two different instants.
	before, beforeErr := run(64*1024, "shell", "cat", "/proc/stat")
	topOut, topErr := run(1024*1024, "shell", "top", "-b", "-n", "2", "-d", strconv.Itoa(sampleSeconds), "-m", "500", "-o", "PID,%CPU,RES,CMDLINE")
	after, afterErr := run(64*1024, "shell", "cat", "/proc/stat")

	cpu := &strategy.CPUPerformance{SampleMS: sampleSeconds * 1000}
	if cores := a.coreCount(ctx); cores > 0 {
		cpu.Cores = cores
	}
	if beforeErr == nil && afterErr == nil {
		if b, ok := parseCPUTimes(string(before)); ok {
			if aft, ok := parseCPUTimes(string(after)); ok {
				applyCPUPercentages(cpu, b, aft)
			}
		}
	}
	if cpu.BusyPercent == nil {
		note("cpu.usage", "kernel CPU counters are unavailable")
	}

	if loadOut, err := run(64*1024, "shell", "cat", "/proc/loadavg"); err == nil {
		applyLoadAverage(cpu, string(loadOut))
	} else {
		note("cpu.load", "load average is unavailable")
	}
	if psOut, err := run(64*1024, "shell", "ps", "-A", "-o", "STAT"); err == nil {
		if count, ok := countUninterruptible(string(psOut)); ok {
			cpu.UninterruptibleThreads = &count
		}
	}
	snap.CPU = cpu

	if memOut, err := run(256*1024, "shell", "cat", "/proc/meminfo"); err == nil {
		if mem, ok := parseMeminfo(string(memOut)); ok {
			snap.Memory = mem
		}
	}
	if snap.Memory == nil {
		note("memory", "kernel memory counters are unavailable")
	}

	if dfOut, err := run(64*1024, "shell", "df", "-k", "/data"); err == nil {
		if storage, ok := parseDataVolume(string(dfOut)); ok {
			snap.Storage = storage
		}
	}
	if snap.Storage == nil {
		note("storage", "the writable data volume is unavailable")
	}

	if thermalOut, err := run(128*1024, "shell", "dumpsys", "thermalservice"); err == nil {
		if level, ok := parseThermalStatus(string(thermalOut)); ok {
			snap.Thermal = &strategy.ThermalPerformance{StatusLevel: &level, Status: thermalStatusName(level)}
		}
	}
	if snap.Thermal == nil {
		note("thermal", "the thermal service is unavailable or restricted")
	}

	if topErr == nil {
		snap.Processes = rankProcesses(parseTopProcesses(string(topOut)), topN)
	}
	if len(snap.Processes) == 0 {
		note("processes", "a per-process sample is unavailable")
	}

	if uptimeOut, err := run(64*1024, "shell", "cat", "/proc/uptime"); err == nil {
		if up, ok := parseUptimeSeconds(string(uptimeOut)); ok {
			snap.UptimeSeconds = &up
		}
	}

	if activityOut, err := run(1536*1024, "shell", "dumpsys", "activity", "activities"); err == nil {
		// Prefer topResumedActivity; this vendor build omits it, so fall back to
		// the mResumedActivity/ResumedActivity line the same way foregroundState
		// does rather than reporting no foreground at all.
		component := activityComponent(string(activityOut),
			`(?m)\btopResumedActivity\s*[:=][^\n]*?\s([A-Za-z0-9_.$]+/[A-Za-z0-9_.$]+)`,
			`(?m)\b(?:mResumedActivity|ResumedActivity)\s*[:=][^\n]*?\s([A-Za-z0-9_.$]+/[A-Za-z0-9_.$]+)`)
		if pkg, _, ok := strings.Cut(component, "/"); ok && pkg != "" {
			snap.ForegroundPackage = pkg
		}
	}
	if snap.ForegroundPackage == "" {
		note("foreground_package", "the foreground activity is unavailable")
	}

	if pkg := strings.TrimSpace(query.Package); pkg != "" {
		if focused, err := a.performanceState(ctx, pkg); err == nil {
			snap.Focus = focused.Performance
		} else {
			note("focus", "frame performance for the requested package is unavailable")
		}
	}

	if ctx.Err() != nil {
		return strategy.PerformanceSnapshot{}, ctx.Err()
	}
	if len(snap.Unavailable) == 0 {
		snap.Unavailable = nil
	}
	return snap, nil
}

// coreCount reports the online processor count without a device round trip when
// the adapter already knows it. It is best-effort; an unknown count is omitted.
func (a *Adapter) coreCount(ctx context.Context) int {
	out, err := a.runner.Run(ctx, "adb", a.args("shell", "nproc")...)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || n <= 0 || n > 1024 {
		return 0
	}
	return n
}

type cpuTimes struct {
	user, nice, system, idle, iowait, irq, softirq, steal uint64
}

func (c cpuTimes) total() uint64 {
	return c.user + c.nice + c.system + c.idle + c.iowait + c.irq + c.softirq + c.steal
}

// parseCPUTimes reads the aggregate "cpu" line of /proc/stat. It tolerates the
// optional trailing guest fields a newer kernel adds.
func parseCPUTimes(data string) (cpuTimes, bool) {
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		values := make([]uint64, 0, 8)
		for _, field := range fields[1:] {
			value, err := strconv.ParseUint(field, 10, 64)
			if err != nil {
				break
			}
			values = append(values, value)
		}
		if len(values) < 4 {
			return cpuTimes{}, false
		}
		for len(values) < 8 {
			values = append(values, 0)
		}
		return cpuTimes{values[0], values[1], values[2], values[3], values[4], values[5], values[6], values[7]}, true
	}
	return cpuTimes{}, false
}

func applyCPUPercentages(cpu *strategy.CPUPerformance, before, after cpuTimes) {
	totalDelta := after.total() - before.total()
	if after.total() < before.total() || totalDelta == 0 {
		return
	}
	idleDelta := (after.idle + after.iowait) - (before.idle + before.iowait)
	percent := func(delta uint64) float64 { return float64(delta) * 100 / float64(totalDelta) }
	idle := percent(idleDelta)
	busy := 100 - idle
	user := percent((after.user + after.nice) - (before.user + before.nice))
	system := percent((after.system + after.irq + after.softirq) - (before.system + before.irq + before.softirq))
	io := percent(after.iowait - before.iowait)
	round := func(v float64) float64 { return float64(int(v*10+0.5)) / 10 }
	cpu.IdlePercent = ptrFloat(round(idle))
	cpu.BusyPercent = ptrFloat(round(busy))
	cpu.UserPercent = ptrFloat(round(user))
	cpu.SystemPercent = ptrFloat(round(system))
	cpu.IOPercent = ptrFloat(round(io))
}

func applyLoadAverage(cpu *strategy.CPUPerformance, data string) {
	fields := strings.Fields(strings.TrimSpace(data))
	if len(fields) < 4 {
		return
	}
	if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
		cpu.Load1 = ptrFloat(v)
	}
	if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
		cpu.Load5 = ptrFloat(v)
	}
	if v, err := strconv.ParseFloat(fields[2], 64); err == nil {
		cpu.Load15 = ptrFloat(v)
	}
	if running, total, ok := strings.Cut(fields[3], "/"); ok {
		if v, err := strconv.Atoi(running); err == nil {
			cpu.RunningThreads = ptrInt(v)
		}
		if v, err := strconv.Atoi(total); err == nil {
			cpu.TotalThreads = ptrInt(v)
		}
	}
}

// countUninterruptible counts threads in uninterruptible (D) sleep. On a TV or
// embedded SoC this is dominated by vendor driver threads and inflates the load
// average without consuming CPU, so the count is reported next to the load.
func countUninterruptible(data string) (int, bool) {
	count, seen := 0, false
	for _, line := range strings.Split(data, "\n") {
		field := strings.TrimSpace(line)
		if field == "" || strings.EqualFold(field, "STAT") {
			continue
		}
		seen = true
		if strings.HasPrefix(field, "D") {
			count++
		}
	}
	return count, seen
}

func parseMeminfo(data string) (*strategy.MemoryPerformance, bool) {
	values := map[string]int64{}
	for _, line := range strings.Split(data, "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		value, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		values[strings.TrimSpace(key)] = value
	}
	if len(values) == 0 {
		return nil, false
	}
	mem := &strategy.MemoryPerformance{}
	setKB := func(dst **int64, key string) {
		if v, ok := values[key]; ok {
			*dst = &v
		}
	}
	setKB(&mem.TotalKB, "MemTotal")
	setKB(&mem.AvailableKB, "MemAvailable")
	setKB(&mem.FreeKB, "MemFree")
	setKB(&mem.SwapTotalKB, "SwapTotal")
	setKB(&mem.SwapFreeKB, "SwapFree")
	setKB(&mem.BuffersKB, "Buffers")
	setKB(&mem.CachedKB, "Cached")
	if mem.TotalKB == nil {
		return nil, false
	}
	return mem, true
}

// parseDataVolume reads `df -k` output. It selects the row whose mount point is
// /data or the first row that is not a header.
func parseDataVolume(data string) (*strategy.StoragePerformance, bool) {
	var fallback *strategy.StoragePerformance
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || strings.EqualFold(fields[0], "Filesystem") {
			continue
		}
		total, errTotal := strconv.ParseInt(fields[1], 10, 64)
		used, errUsed := strconv.ParseInt(fields[2], 10, 64)
		free, errFree := strconv.ParseInt(fields[3], 10, 64)
		if errTotal != nil || errUsed != nil || errFree != nil || total <= 0 {
			continue
		}
		storage := &strategy.StoragePerformance{Mount: fields[len(fields)-1], TotalKB: &total, UsedKB: &used, FreeKB: &free}
		if total > 0 {
			usedPercent := float64(used) * 100 / float64(total)
			storage.UsedPercent = ptrFloat(float64(int(usedPercent*10+0.5)) / 10)
		}
		if storage.Mount == "/data" {
			return storage, true
		}
		if fallback == nil {
			fallback = storage
		}
	}
	if fallback != nil {
		return fallback, true
	}
	return nil, false
}

func parseThermalStatus(data string) (int, bool) {
	match := regexp.MustCompile(`(?m)^\s*Thermal Status:\s*([0-9]+)\s*$`).FindStringSubmatch(data)
	if len(match) != 2 {
		return 0, false
	}
	level, err := strconv.Atoi(match[1])
	if err != nil || level < 0 || level > 6 {
		return 0, false
	}
	return level, true
}

func thermalStatusName(level int) string {
	names := []string{"none", "light", "moderate", "severe", "critical", "emergency", "shutdown"}
	if level >= 0 && level < len(names) {
		return names[level]
	}
	return "unknown"
}

func parseUptimeSeconds(data string) (float64, bool) {
	fields := strings.Fields(strings.TrimSpace(data))
	if len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || value < 0 || value > 1e12 {
		return 0, false
	}
	return value, true
}

var topProcessLine = regexp.MustCompile(`^\s*(\d+)\s+([0-9.]+)\s+([0-9.]+)([KMG]?)\s+(.+?)\s*$`)

// parseTopProcesses reads the final iteration of a `top -b -n 2` sample. The
// per-process CPU share from the second iteration is a real rate over the
// refresh interval; the first iteration has no prior sample and is discarded.
func parseTopProcesses(data string) []strategy.ProcessPerformance {
	lines := strings.Split(data, "\n")
	start := -1
	for i, line := range lines {
		if strings.Contains(line, "%CPU") && strings.Contains(line, "CMDLINE") {
			start = i
		}
	}
	if start < 0 {
		return nil
	}
	var out []strategy.ProcessPerformance
	for _, line := range lines[start+1:] {
		match := topProcessLine.FindStringSubmatch(line)
		if len(match) != 6 {
			continue
		}
		pid, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		cpu, err := strconv.ParseFloat(match[2], 64)
		if err != nil {
			continue
		}
		rssKB, ok := parseTopResKB(match[3], match[4])
		if !ok {
			continue
		}
		command := strings.TrimSpace(match[5])
		out = append(out, strategy.ProcessPerformance{PID: pid, Command: command, Package: packageFromProcessName(command), CPUPercent: ptrFloat(cpu), RSSKB: &rssKB})
	}
	return out
}

func parseTopResKB(value, unit string) (int64, bool) {
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, false
	}
	switch unit {
	case "G":
		number *= 1024 * 1024
	case "M":
		number *= 1024
	case "K", "":
	}
	if number < 0 || number > 1<<40 {
		return 0, false
	}
	return int64(number), true
}

// packageFromProcessName resolves the owning application from a Linux process
// name. Android process names are the package, optionally with a :suffix for a
// secondary process; kernel and vendor threads have no package.
func packageFromProcessName(command string) string {
	base := command
	if idx := strings.IndexByte(base, ':'); idx >= 0 {
		base = base[:idx]
	}
	if !applicationIdentityPattern.MatchString(base) {
		return ""
	}
	return base
}

// rankProcesses keeps the top CPU consumers, then ensures the top memory
// consumers are present too, so a memory hog that is idle is not hidden.
func rankProcesses(processes []strategy.ProcessPerformance, topN int) []strategy.ProcessPerformance {
	if len(processes) == 0 {
		return nil
	}
	byCPU := append([]strategy.ProcessPerformance(nil), processes...)
	sort.SliceStable(byCPU, func(i, j int) bool { return floatOf(byCPU[i].CPUPercent) > floatOf(byCPU[j].CPUPercent) })
	byMem := append([]strategy.ProcessPerformance(nil), processes...)
	sort.SliceStable(byMem, func(i, j int) bool { return intOf(byMem[i].RSSKB) > intOf(byMem[j].RSSKB) })

	selected := make([]strategy.ProcessPerformance, 0, 2*topN)
	seen := map[int]bool{}
	add := func(list []strategy.ProcessPerformance) {
		for _, process := range list {
			if len(selected) >= 2*topN {
				return
			}
			if seen[process.PID] {
				continue
			}
			seen[process.PID] = true
			selected = append(selected, process)
		}
	}
	add(byCPU[:min(topN, len(byCPU))])
	add(byMem[:min(topN, len(byMem))])
	return selected
}

func roundSeconds(sampleMS int) int {
	if sampleMS <= 0 {
		return 2
	}
	return (sampleMS + 500) / 1000
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func ptrFloat(v float64) *float64 { return &v }
func ptrInt(v int) *int           { return &v }
func floatOf(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}
func intOf(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
