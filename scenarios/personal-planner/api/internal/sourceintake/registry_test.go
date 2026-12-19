package sourceintake

import "testing"

func TestEverySupportedObjectTypeHasADisplayLabel(t *testing.T) {
	for _, capability := range Capabilities() {
		if len(capability.ObjectTypeLabels) != len(capability.SupportedObjectTypes) {
			t.Errorf("%s labels %v, supports %v", capability.ID, capability.ObjectTypeLabels, capability.SupportedObjectTypes)
		}
		for _, objectType := range capability.SupportedObjectTypes {
			if label := ObjectTypeLabel(capability.ID, objectType); label == "" || label == objectType {
				t.Errorf("%s/%s has no display label", capability.ID, objectType)
			}
		}
	}
	if got := ObjectTypeLabel(NutritionPlannerSource, "meal_prep"); got != "Meal prep" {
		t.Fatalf("meal prep label = %q", got)
	}
	if got := ObjectTypeLabel("unregistered", "thing"); got != "thing" {
		t.Fatalf("an unregistered type reads as itself, got %q", got)
	}
}
