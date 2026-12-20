package plannerlink

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/timing"
)

// Kinds requested from the planner. They match the kinds registered for
// nutrition-planner in Personal Planner's app registry.
const (
	KindPrep = "prep"
	KindCook = "cook"
)

// HorizonDays is how far ahead the app asks for time.
const HorizonDays = 14

// The planner contract caps one block; longer estimates are not requested.
const maxBlockMinutes = 480

// Desired is one block the saved plan needs, with what the app shows next
// to it.
type Desired struct {
	Request
	Date       string
	SlotName   string
	RecipeName string
	Window     timing.Window
}

// Build derives the prep and cook blocks the saved plan needs on days
// [from, to]. A meal is requested when it has a pinned recipe, is cooked
// for itself (not served from an earlier batch), and has a known hands-on
// time. A batch that later meals reuse is prep; otherwise it is cooking.
// The block asks for the hands-on minutes; its preferred window starts
// early enough for the whole recipe, passive time included, to finish by
// the meal.
func Build(workspaceID string, workload planning.PrepWorkload, profile timing.Profile, from, to, baseURL string) []Desired {
	var result []Desired
	for _, day := range workload.Days {
		if day.Date < from || day.Date > to {
			continue
		}
		active := make(map[string]int)
		first, last := make(map[string]int), make(map[string]int)
		for _, task := range day.Tasks {
			active[task.SlotName] += task.ActiveMinutes
			end := task.StartMinute + task.ActiveMinutes + task.PassiveMinutes
			if current, ok := first[task.SlotName]; !ok || task.StartMinute < current {
				first[task.SlotName] = task.StartMinute
			}
			last[task.SlotName] = max(last[task.SlotName], end)
		}
		for _, meal := range day.Meals {
			minutes := active[meal.SlotName]
			if meal.Revision <= 0 || meal.LeftoverFrom != nil || meal.Unknown != "" || minutes < 1 || minutes > maxBlockMinutes {
				continue
			}
			kind, activity, verb := KindCook, timing.Cook, "Cook"
			if meal.BatchYield != "" {
				kind, activity, verb = KindPrep, timing.Prep, "Prep"
			}
			ready := max(minutes, last[meal.SlotName]-first[meal.SlotName])
			window := profile.Preferred(activity, meal.SlotName, day.Date, ready)
			group, _ := timing.GroupOf(day.Date)
			request := Request{
				ExternalID:   ExternalID(workspaceID, day.Date, meal.SlotName),
				Title:        verb + " " + strings.TrimSpace(meal.RecipeName),
				Note:         note(minutes, ready, meal.SlotName),
				OpenURL:      MealURL(baseURL, day.Date, meal.SlotName),
				Kind:         kind,
				Minutes:      minutes,
				EarliestDate: day.Date,
				DueDate:      day.Date,
				Preferred: []Preferred{{
					Weekdays: group.Weekdays(), StartMinute: window.Start, EndMinute: window.End, Strength: window.Strength,
				}},
				NeedsMe: true,
				Hint:    HintAuto,
			}
			request.SourceRevision = sourceRevision(request)
			result = append(result, Desired{Request: request, Date: day.Date, SlotName: meal.SlotName, RecipeName: meal.RecipeName, Window: window})
		}
	}
	return result
}

// ExternalID is stable for a workspace's meal slot, so a recipe or kind
// change updates the same block instead of adding another.
func ExternalID(workspaceID, date, slot string) string {
	key, _ := json.Marshal([3]string{workspaceID, date, slot})
	sum := sha256.Sum256(key)
	return "meal-" + hex.EncodeToString(sum[:12])
}

func note(active, ready int, slot string) string {
	if ready > active {
		return fmt.Sprintf("Hands-on %d min for %s; ready about %d min after you start.", active, slot, ready)
	}
	return fmt.Sprintf("Hands-on %d min for %s.", active, slot)
}

// MealURL links to the meal's time and cooking view in Nooch.
func MealURL(base, date, slot string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return ""
	}
	params := url.Values{"start": {date}, "date": {date}, "range": {"day"}, "view": {"time-cost"}}
	return base + "/week?" + params.Encode() + "#week-meal-" + date + "-" + url.PathEscape(slot)
}

// sourceRevision fingerprints what the planner places by, so an unchanged
// plan never re-sends and a changed one always does. The link back is left
// out: discovery may resolve it differently between passes.
func sourceRevision(request Request) string {
	request.SourceRevision, request.OpenURL = "", ""
	encoded, _ := json.Marshal(request)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:8])
}
