// Package reminders sends Nutrition Planner's own reminders through
// Notification Hub, only for what Personal Planner is not reminding about.
//
// Personal Planner owns reminders for blocks it placed and said it will
// remind about (the request view's planner_reminds bit). Everything else —
// the planner is unreachable, has not placed the block, or placed it without
// reminding — is reminded here at the placed time, or at the learned time
// when nothing is placed. Reminders are `*.notification.v1` domain events
// whose categories are declared in .vrooli/notifications.json.
package reminders

import (
	"fmt"
	"strings"
	"time"

	"nutrition-planner/internal/plannerlink"
	"nutrition-planner/internal/timing"
)

// Source is the scenario the events come from.
const Source = "nutrition-planner"

// Category is one kind of reminder. Keys match .vrooli/notifications.json.
type Category struct {
	Key            string
	EventType      string
	BlockKind      string
	DefaultEnabled bool
	DefaultLead    int
}

// Categories is the single table of reminder kinds, in display order.
var Categories = []Category{
	{Key: "meal-prep", EventType: "nutrition_planner.meal_prep.notification.v1", BlockKind: plannerlink.KindPrep, DefaultEnabled: true, DefaultLead: 10},
	{Key: "cooking", EventType: "nutrition_planner.cooking.notification.v1", BlockKind: plannerlink.KindCook, DefaultEnabled: true, DefaultLead: 10},
	// Meals are opt-in: the person asked for prep and cooking nudges first.
	{Key: "meals", EventType: "nutrition_planner.meal.notification.v1", DefaultEnabled: false, DefaultLead: 0},
}

// MaxLeadMinutes bounds how early a reminder may come.
const MaxLeadMinutes = 240

// CategoryByKey finds a category.
func CategoryByKey(key string) (Category, bool) {
	for _, category := range Categories {
		if category.Key == key {
			return category, true
		}
	}
	return Category{}, false
}

func categoryForKind(kind string) (Category, bool) {
	for _, category := range Categories {
		if category.BlockKind != "" && category.BlockKind == kind {
			return category, true
		}
	}
	return Category{}, false
}

// Preference is the person's choice for one category.
type Preference struct {
	Key         string
	Enabled     bool
	LeadMinutes int
}

// Defaults returns every category's default preference.
func Defaults() map[string]Preference {
	result := make(map[string]Preference, len(Categories))
	for _, category := range Categories {
		result[category.Key] = Preference{Key: category.Key, Enabled: category.DefaultEnabled, LeadMinutes: category.DefaultLead}
	}
	return result
}

// Owner says who reminds about a block.
type Owner string

const (
	OwnerPlanner   Owner = "planner"
	OwnerNutrition Owner = "nutrition"
	OwnerNone      Owner = "none"
)

// BlockOwner decides who reminds about a block and, when this app does,
// the local start it reminds for.
func BlockOwner(block plannerlink.Block, prefs map[string]Preference) (Owner, string, int) {
	if !block.Wanted {
		return OwnerNone, "", 0
	}
	switch block.State {
	case plannerlink.StateWithdrawn, plannerlink.StateDone, plannerlink.StateDeclined:
		return OwnerNone, "", 0
	}
	if block.State == plannerlink.StatePlaced && block.PlannerReminds {
		return OwnerPlanner, "", 0
	}
	category, ok := categoryForKind(block.Kind)
	if !ok || !prefs[category.Key].Enabled {
		return OwnerNone, "", 0
	}
	if block.Placement != nil {
		return OwnerNutrition, block.Placement.Date, block.Placement.StartMinute
	}
	return OwnerNutrition, block.Date, block.Window.Start
}

// Meal is a planned meal the person may want a nudge for.
type Meal struct {
	Date       string
	SlotName   string
	RecipeName string
	Logged     bool
	Window     timing.Window
	OpenURL    string
}

// Due is one reminder with its send time.
type Due struct {
	Category Category
	Subject  string
	At       time.Time
	Title    string
	Body     string
	URL      string
	Ref      map[string]any
}

// Plan lists the reminders this app owns, each at its local start minus the
// category's lead. It is pure: the sender decides what is due now.
func Plan(blocks []plannerlink.Block, meals []Meal, prefs map[string]Preference, loc *time.Location, openURL func(date, slot string) string) []Due {
	var result []Due
	for _, block := range blocks {
		owner, date, minute := BlockOwner(block, prefs)
		if owner != OwnerNutrition {
			continue
		}
		category, _ := categoryForKind(block.Kind)
		start, ok := localTime(date, minute, loc)
		if !ok {
			continue
		}
		at := start.Add(-time.Duration(prefs[category.Key].LeadMinutes) * time.Minute)
		verb := "cook"
		if block.Kind == plannerlink.KindPrep {
			verb = "prep"
		}
		body := fmt.Sprintf("For %s · %d min hands-on", block.SlotName, block.Minutes)
		if block.State == plannerlink.StatePlannerUnreachable || block.Placement == nil {
			body += "\nNot in your planner, so Nooch is reminding you."
		}
		result = append(result, Due{
			Category: category,
			Subject:  fmt.Sprintf("%s:%s:%s", category.Key, block.ExternalID, at.UTC().Format(time.RFC3339)),
			At:       at,
			Title:    fmt.Sprintf("Time to %s: %s", verb, strings.TrimSpace(block.RecipeName)),
			Body:     body,
			URL:      openURL(block.Date, block.SlotName),
			Ref:      map[string]any{"date": block.Date, "slot": block.SlotName, "kind": block.Kind},
		})
	}
	mealCategory, _ := CategoryByKey("meals")
	if pref := prefs[mealCategory.Key]; pref.Enabled {
		for _, meal := range meals {
			if meal.Logged || strings.TrimSpace(meal.RecipeName) == "" {
				continue
			}
			start, ok := localTime(meal.Date, meal.Window.Start, loc)
			if !ok {
				continue
			}
			at := start.Add(-time.Duration(pref.LeadMinutes) * time.Minute)
			slot := capitalize(meal.SlotName)
			result = append(result, Due{
				Category: mealCategory,
				Subject:  fmt.Sprintf("%s:%s:%s:%s", mealCategory.Key, meal.Date, meal.SlotName, at.UTC().Format(time.RFC3339)),
				At:       at,
				Title:    fmt.Sprintf("%s: %s", slot, strings.TrimSpace(meal.RecipeName)),
				Body:     fmt.Sprintf("Usually around %s.\nLog it in Nooch once you've eaten.", timing.Clock(meal.Window.Start)),
				URL:      meal.OpenURL,
				Ref:      map[string]any{"date": meal.Date, "slot": meal.SlotName},
			})
		}
	}
	return result
}

func localTime(date string, minute int, loc *time.Location) (time.Time, bool) {
	day, err := time.ParseInLocation(time.DateOnly, date, loc)
	if err != nil || !timing.ValidMinute(minute) {
		return time.Time{}, false
	}
	return time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, loc), true
}

func capitalize(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "Meal"
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
