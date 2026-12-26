package cleanup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/vrooli/api-core/retention"
)

func TestSweepVectors(t *testing.T) {
	data, err := os.ReadFile("../../../core/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Sweeps []struct {
			Need    int
			Results []struct {
				ID, Size     int
				Picked, Kept bool
			}
			Left []int
		}
	}
	if err = json.Unmarshal(data, &vectors); err != nil || len(vectors.Sweeps) < 4 {
		t.Fatal("missing sweep vectors", err)
	}
	for _, tc := range vectors.Sweeps {
		t.Run(fmt.Sprint(tc.Need), func(t *testing.T) {
			store, root := newOutputStore(t)
			index := fakeOutputIndex{}
			for _, r := range tc.Results {
				ref := fmt.Sprintf("out/%d", r.ID)
				if err := store.Put(t.Context(), ref, bytes.NewReader(make([]byte, r.Size)), ""); err != nil {
					t.Fatal(err)
				}
				meta := map[string]string{}
				if r.Picked {
					meta["retention_pinned"] = "true"
				}
				if r.Kept {
					meta["pinned"] = "true"
				}
				index.outputs = append(index.outputs, succeeded(fmt.Sprint(r.ID), ref, retentionNow.Add(time.Duration(r.ID-100)*time.Hour), meta))
			}
			files, err := measureOutputs(root + "/out")
			if err != nil {
				t.Fatal(err)
			}
			var total int64
			for _, f := range files {
				total += f.bytes
			}
			pruner := OutputRetention{Jobs: index, Store: store, Now: func() time.Time { return retentionNow }}
			if _, err = pruner.Prune(t.Context(), retention.Budget{MaxBytes: max(1, total-int64(tc.Need))}); err != nil {
				t.Fatal(err)
			}
			var left []int
			for _, r := range tc.Results {
				if exists(t, root, fmt.Sprintf("out/%d", r.ID)) {
					left = append(left, r.ID)
				}
			}
			if !reflect.DeepEqual(left, tc.Left) {
				t.Fatalf("left %v, want %v", left, tc.Left)
			}
		})
	}
}
