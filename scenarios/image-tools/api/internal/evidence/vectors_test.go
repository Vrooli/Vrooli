package evidence

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestMakerVectors(t *testing.T) {
	raw, err := os.ReadFile("../../../core/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Makers []struct {
			Name string
			Ask  struct {
				Brings           []int
				Private, Allowed bool
				Limit            int
			}
			Makers []struct {
				ID, Cents, Wins, Tries int
				Can                    []int
				Here, Room, Online     bool
			}
			Why    []string
			Chosen *int
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Makers) == 0 {
		t.Fatalf("maker vectors: %v", err)
	}
	for _, tc := range v.Makers {
		t.Run(tc.Name, func(t *testing.T) {
			var best Candidate
			var id int
			for i, m := range tc.Makers {
				item := Candidate{
					History: History{Wins: m.Wins, Picks: m.Tries}, Here: m.Here, Room: m.Room, Online: m.Online,
					Private: tc.Ask.Private, Allowed: tc.Ask.Allowed, OverBudget: m.Cents > tc.Ask.Limit,
					Clash: slices.ContainsFunc(tc.Ask.Brings, func(k int) bool { return !slices.Contains(m.Can, k) }),
				}
				if why := item.Why(); why != tc.Why[i] {
					t.Errorf("model %d: %s want %s", m.ID, why, tc.Why[i])
				}
				if item.Better(best) {
					best, id = item, m.ID
				}
			}
			var want int
			if tc.Chosen != nil {
				want = *tc.Chosen
			}
			if id != want {
				t.Errorf("selected %d, want %d", id, want)
			}
		})
	}
}
