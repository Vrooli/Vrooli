package readings

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// gpuTimeout bounds the driver query. A wedged driver costs a reading its
// graphics figures, nothing else.
const gpuTimeout = 3 * time.Second

// wslNvidiaSMI is where Windows exposes the driver tool inside WSL, which a
// service's PATH usually misses.
const wslNvidiaSMI = "/usr/lib/wsl/lib/nvidia-smi"

// GPU asks nvidia-smi. Graphics that share main memory, as on Apple silicon,
// have no memory of their own and are reported as absent.
func (hostSource) GPU(ctx context.Context) (GPU, bool) {
	tool, err := exec.LookPath("nvidia-smi")
	if err != nil {
		if _, statErr := os.Stat(wslNvidiaSMI); statErr != nil {
			return GPU{}, false
		}
		tool = wslNvidiaSMI
	}
	ctx, cancel := context.WithTimeout(ctx, gpuTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, "--query-gpu=name,memory.used,memory.total", "--format=csv,noheader,nounits") // #nosec G204 -- fixed tool and arguments.
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return GPU{}, false
	}
	return parseNvidiaSMI(string(out))
}

// parseNvidiaSMI sums the memory of every card. A card whose use cannot be read
// leaves the summed use unknown rather than short.
func parseNvidiaSMI(out string) (GPU, bool) {
	const mib = 1 << 20
	var names []string
	var used, total int64
	usedKnown, totalKnown := true, true
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) != 3 {
			continue
		}
		names = append(names, strings.TrimSpace(fields[0]))
		if n, err := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64); err == nil {
			used += n * mib
		} else {
			usedKnown = false
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 64); err == nil {
			total += n * mib
		} else {
			totalKnown = false
		}
	}
	if len(names) == 0 {
		return GPU{}, false
	}
	gpu := GPU{Name: cardNames(names)}
	if totalKnown {
		gpu.Total = total
		if usedKnown {
			gpu.Used = &used
		}
	}
	return gpu, true
}

// cardNames reads "2 × NAME" for identical cards and lists different ones.
func cardNames(names []string) string {
	var order []string
	count := map[string]int{}
	for _, name := range names {
		if count[name] == 0 {
			order = append(order, name)
		}
		count[name]++
	}
	for i, name := range order {
		if n := count[name]; n > 1 {
			order[i] = strconv.Itoa(n) + " × " + name
		}
	}
	return strings.Join(order, ", ")
}
