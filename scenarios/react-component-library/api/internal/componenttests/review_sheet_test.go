package componenttests

import (
	"react-component-library/internal/components"
	"reflect"
	"testing"
)

func TestReviewSheetGroupsGiveFocusAssertionsTheirOwnDocument(t *testing.T) {
	stories := []components.StoryDefinition{{ID: "a"}, {ID: "input", Expect: []components.StoryExpectation{{Selector: "input:focus"}}}, {ID: "title", Expect: []components.StoryExpectation{{Selector: "h2:focus-visible"}}}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}, {ID: "f"}}
	want := [][]string{{"a"}, {"input"}, {"title"}, {"b", "c", "d", "e"}, {"f"}}
	if got := reviewSheetGroups(stories); !reflect.DeepEqual(got, want) {
		t.Fatalf("review sheets %v, want %v", got, want)
	}
}
