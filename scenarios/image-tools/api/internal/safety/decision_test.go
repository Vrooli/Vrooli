package safety

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecideSharedCorpus(t *testing.T) {
	type example struct {
		Name          string
		Facts, Only   Facts
		Verdict       string
		Because, Must []string
	}
	var corpus struct {
		Ordinary Facts
		Cases    []example
		Derived  []struct {
			Name, Stage string
			Parts       []Part
			Want        Facts
			Then        *example
		}
	}
	raw, err := os.ReadFile("../../../core/rules-cases.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &corpus))
	compare := func(t *testing.T, f Facts, x example) {
		t.Helper()
		maps.Copy(f, x.Facts)
		d := Decide(f)
		require.Equal(t, x.Verdict, d.Verdict)
		require.ElementsMatch(t, x.Must, d.Must)
		if x.Because != nil {
			var got []string
			for _, reason := range d.Because {
				got = append(got, reason.ID)
			}
			require.ElementsMatch(t, x.Because, got)
		}
	}
	// Strip only the fields supplied by the parts, leaving caller facts intact.
	actor := maps.Clone(corpus.Ordinary)
	for _, keys := range policyRows.Parts {
		for _, k := range keys {
			delete(actor, k)
		}
	}
	for _, x := range corpus.Cases {
		t.Run(x.Name, func(t *testing.T) {
			f := maps.Clone(corpus.Ordinary)
			if x.Only != nil {
				f = x.Only
			}
			compare(t, f, x)
		})
	}
	for _, x := range corpus.Derived {
		t.Run(x.Name, func(t *testing.T) {
			f := Derive(x.Stage, x.Parts...)
			for k, v := range x.Want {
				require.Equal(t, v, f[k], k)
			}
			if x.Then != nil {
				base := maps.Clone(actor)
				maps.Copy(base, f)
				compare(t, base, *x.Then)
			}
		})
	}
}

func TestFrozenAnswersMatchTheBrowser(t *testing.T) {
	out, err := exec.Command("node", "../../../core/frozen-check.mjs", "--cases").Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Log(string(exit.Stderr))
		}
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(out))
	var x struct {
		Facts   Facts
		Verdict string
		Must    []string
	}
	count := 0
	for decoder.More() {
		x.Facts = nil
		if err := decoder.Decode(&x); err != nil {
			t.Fatal(err)
		}
		d := Decide(x.Facts)
		if d.Verdict != x.Verdict || !slices.Equal(d.Must, x.Must) {
			t.Fatalf("case %d: Go %+v, browser %+v", count, d, x)
		}
		count++
	}
	if count < 11640 {
		t.Fatalf("lost frozen answers, only %d remain", count)
	}
}

func TestMissingSourceRightsStayUnknownRegardlessOfParentOrder(t *testing.T) {
	tool := Part{"tool", Facts{"picture.made": "joined", "step.likeness": "no"}}
	source := Part{"picture", taken()}
	incomplete := Part{"picture", taken()}
	delete(incomplete.Facts, "source.sell")
	for _, parts := range [][]Part{{tool, source, incomplete}, {tool, incomplete, source}} {
		f := Derive("before", parts...)
		require.NotContains(t, f, "source.sell")
		require.Equal(t, "joined", f["picture.made"])
	}
	require.Empty(t, Derive("unknown", source))
	require.Empty(t, Derive("before", tool, Part{Kind: "unknown"}))
}

func TestIndependentDutiesAndSpendingBoundaries(t *testing.T) {
	require.Equal(t, []string{"classifier", "model"}, CoverReasons(true, true))
	require.Empty(t, CoverReasons(false, false))
	require.False(t, OverBudget(false))
	require.True(t, OverBudget(true))
	before := RulesJSON()
	before[0] = '?'
	require.True(t, json.Valid(RulesJSON()), "a client mutated the embedded rules")
}
