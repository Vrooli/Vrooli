package calendar

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var mealWorkspacePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
var mealRevisionPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
var uriComponentEscapes = strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*")

func positiveMealRevision(value string) bool {
	_, err := strconv.ParseUint(value, 10, 64)
	return err == nil && mealRevisionPattern.MatchString(value)
}

func validateMealOrigin(origin MealOrigin, commandKey string, allDay bool) error {
	if allDay || !mealWorkspacePattern.MatchString(origin.WorkspaceID) || !validCivilDate(origin.PlannedDate) ||
		strings.TrimSpace(origin.Slot) != origin.Slot || origin.Slot == "" || len(origin.Slot) > 160 ||
		(origin.Purpose != "prep" && origin.Purpose != "cook") ||
		!positiveMealRevision(origin.PlanRevision) || !positiveMealRevision(origin.RecipeRevision) ||
		strings.TrimSpace(origin.RecipeID) == "" || len(origin.RecipeID) > 240 || len(origin.MethodID) > 240 {
		return ErrInvalidAllocation{"meal_origin", "requires a pinned meal and a timed calendar block"}
	}
	if origin.Timezone == "" || origin.Timezone == "Local" {
		return ErrInvalidAllocation{"meal_origin.timezone", "must be an IANA timezone"}
	}
	if _, err := time.LoadLocation(origin.Timezone); err != nil {
		return ErrInvalidAllocation{"meal_origin.timezone", "must be an IANA timezone"}
	}
	// match encodeURIComponent for existing keys, including custom meal slots
	slot := uriComponentEscapes.Replace(url.QueryEscape(strings.ToLower(origin.Slot)))
	if commandKey != "nooch."+strings.Join([]string{origin.WorkspaceID, origin.PlannedDate, slot, origin.Purpose}, "~") {
		return ErrInvalidAllocation{"idempotency_key", "does not match the meal origin"}
	}
	return nil
}
