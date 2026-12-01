package planning

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"nutrition-planner/internal/profile"
)

// The scheduler packs eligible tasks against a single cook and concrete
// kitchen resources. Offsets start at zero for each independent prep session.
type minuteSpan struct{ from, to int }

func scheduleTasks(tasks []workTask, equipment map[string][]string) ([]PrepTask, int, int) {
	reserved := make(map[string][]minuteSpan)
	ends := make(map[int]int, len(tasks))
	out := make([]PrepTask, 0, len(tasks))
	active, elapsed := 0, 0
	for len(out) < len(tasks) {
		bestIndex, bestStart := -1, 0
		var bestResources []string
		for i, task := range tasks {
			if _, done := ends[i]; done {
				continue
			}
			earliest, ready := 0, true
			for _, dependency := range task.dependencies {
				end, done := ends[dependency]
				if !done {
					ready = false
					break
				}
				earliest = max(earliest, end)
			}
			if !ready {
				continue
			}
			start, resources := earliestTaskStart(task, earliest, equipment, reserved)
			if bestIndex < 0 || start < bestStart {
				bestIndex, bestStart, bestResources = i, start, resources
			}
		}
		if bestIndex < 0 {
			break
		}
		task := tasks[bestIndex]
		end := bestStart + task.active + task.passive
		for _, resource := range bestResources {
			if bestStart < end {
				reserved[resource] = append(reserved[resource], minuteSpan{bestStart, end})
			}
		}
		if task.active > 0 {
			reserved["cook"] = append(reserved["cook"], minuteSpan{bestStart, bestStart + task.active})
		}
		ends[bestIndex] = end
		active += task.active
		elapsed = max(elapsed, end)
		out = append(out, PrepTask{SlotName: task.slot, Label: task.label, StartMinute: bestStart, ActiveMinutes: task.active, PassiveMinutes: task.passive})
	}
	return out, active, elapsed
}

func earliestTaskStart(task workTask, start int, equipment map[string][]string, reserved map[string][]minuteSpan) (int, []string) {
	for {
		blocked := busyUntil(reserved["cook"], start, task.active)
		if blocked > start {
			start = blocked
			continue
		}
		var resources []string
		for _, required := range task.requires {
			key := equipmentKey(required)
			options := equipment[key]
			if len(options) == 0 {
				options = []string{"equipment:" + key}
			}
			best, availableAt := options[0], busyUntil(reserved[options[0]], start, task.active+task.passive)
			for _, option := range options[1:] {
				if available := busyUntil(reserved[option], start, task.active+task.passive); available < availableAt {
					best, availableAt = option, available
				}
			}
			blocked = max(blocked, availableAt)
			if !slices.Contains(resources, best) {
				resources = append(resources, best)
			}
		}
		if blocked == start {
			return start, resources
		}
		start = blocked
	}
}

func busyUntil(reserved []minuteSpan, start, duration int) int {
	end := start
	if duration == 0 {
		return end
	}
	for _, span := range reserved {
		if span.from < start+duration && start < span.to {
			end = max(end, span.to)
		}
	}
	return end
}

func equipmentKey(value string) string {
	parts := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	key := strings.Join(parts, "_")
	switch key {
	case "stove", "stovetop", "burner":
		return "cooktop"
	case "microwave":
		return "microwave_heat"
	case "instant_pot", "pressure_cooker":
		return "pressure_cook"
	}
	return key
}

func equipmentResources(devices []profile.KitchenDevice) map[string][]string {
	equipment := make(map[string][]string)
	for _, device := range devices {
		for unit := 0; unit < int(device.Count); unit++ {
			resource := fmt.Sprintf("device:%s:%d", device.ID, unit)
			keys := slices.Concat(device.Capabilities, []string{device.Type})
			for _, capability := range keys {
				key := equipmentKey(capability)
				// The oven and cooktop of a range can run independently.
				id := resource
				if device.Type == "range" {
					id += "/" + key
					if key == "cooktop" {
						var count int
						if _, err := fmt.Sscanf(device.Capacity, "%d burners", &count); err == nil && count > 0 && count <= 12 {
							for burner := 0; burner < count; burner++ {
								equipment[key] = append(equipment[key], fmt.Sprintf("%s/%d", id, burner))
							}
							continue
						}
					}
				}
				if !slices.Contains(equipment[key], id) {
					equipment[key] = append(equipment[key], id)
				}
			}
		}
	}
	return equipment
}
