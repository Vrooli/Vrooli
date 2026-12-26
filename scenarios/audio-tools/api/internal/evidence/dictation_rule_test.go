package evidence

import (
	"encoding/json"
	"testing"
)

func TestDictationRuleRequiresBothQualityDirections(t *testing.T) {
	for _, i := range []int{0, 1} {
		for _, remove := range []bool{true, false} {
			r := DefaultRule()
			c := r.Ranking[string(JobDictate)]
			if remove {
				c = append(c[:i], c[i+1:]...)
			} else if c[i].Direction == "asc" {
				c[i].Direction = "desc"
			} else {
				c[i].Direction = "asc"
			}
			r.Ranking[string(JobDictate)] = c
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if VerifyRuleBytes(raw) == nil {
				t.Fatalf("accepted mutated quality criterion %d remove=%v", i, remove)
			}
		}
	}
}
