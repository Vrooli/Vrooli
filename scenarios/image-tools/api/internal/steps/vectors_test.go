package steps

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

type vectorStep struct {
	Tool  int
	Conf  int
	Maker int
	Uses  [][]any
	Off   bool
	Slow  bool
}

func vector(s vectorStep, id string, ids []string) Step {
	seed := int64(0)
	tool := "adjust"
	if s.Slow {
		tool = "upscale"
	}
	step := Step{ID: id, Tool: tool, Seed: &seed, Off: s.Off, Model: fmt.Sprint(s.Maker),
		Params: map[string]any{"tool": s.Tool, "conf": s.Conf}}
	for _, u := range s.Uses {
		if u[0] == "blob" {
			step.ReferenceRef = fmt.Sprint(u[1])
		} else {
			step.ReferenceStep = ids[int(u[1].(float64))]
		}
	}
	return step
}

func TestChangeVectors(t *testing.T) {
	raw, err := os.ReadFile("../../../core/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Changes []struct {
			Name   string
			Before []vectorStep
			After  []struct {
				Step vectorStep
				From *int
			}
			States []string
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Changes) < 14 {
		t.Fatalf("read vectors: %v", err)
	}
	for _, c := range v.Changes {
		t.Run(c.Name, func(t *testing.T) {
			e := Engine{}
			hashes := map[string]string{"photo": "1"}
			var before, after Input
			before.InputRef, after.InputRef = "photo", "photo"
			var oldIDs, newIDs []string
			for i, x := range c.Before {
				id := fmt.Sprint(i)
				s := vector(x, id, oldIDs)
				oldIDs = append(oldIDs, id)
				hashes[s.ReferenceRef] = s.ReferenceRef
				before.Steps = append(before.Steps, s)
			}
			done, err := e.plan(t.Context(), before, hashes, Picture{})
			if err != nil {
				t.Fatal(err)
			}
			for i := range done {
				if done[i].Slow {
					done[i].ResultRef = "out/old"
					done[i].State = "good"
				}
			}
			for i, x := range c.After {
				id := "new" + fmt.Sprint(i)
				if x.From != nil {
					id = oldIDs[*x.From]
				}
				s := vector(x.Step, id, newIDs)
				newIDs = append(newIDs, id)
				hashes[s.ReferenceRef] = s.ReferenceRef
				after.Steps = append(after.Steps, s)
			}
			current, err := e.plan(t.Context(), after, hashes, Picture{Steps: done})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range current {
				got = append(got, s.State)
			}
			if !reflect.DeepEqual(got, c.States) {
				t.Fatalf("got %v, want %v", got, c.States)
			}
		})
	}
}
