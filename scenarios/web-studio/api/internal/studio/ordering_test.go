package studio

import (
	"reflect"
	"testing"
)

func TestNewestVersionFirstSemanticOrder(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	cases := []struct {
		name   string
		labels []string
		want   []string
	}{
		{
			name:   "point releases beat their base and older majors",
			labels: []string{"v1", "v1.1", "v2", "v2.1", "v3"},
			want:   []string{"v3", "v2.1", "v2", "v1.1", "v1"},
		},
		{
			name:   "major.minor across majors",
			labels: []string{"v3", "v3.1", "v4", "v4.1"},
			want:   []string{"v4.1", "v4", "v3.1", "v3"},
		},
		{
			name:   "plain label is primary over a named variant of the same number",
			labels: []string{"v4-static", "v4", "v4-hero", "v4.1"},
			want:   []string{"v4.1", "v4", "v4-hero", "v4-static"},
		},
		{
			name:   "non-numeric labels sort last",
			labels: []string{"draft", "v1", "hero"},
			want:   []string{"v1", "hero", "draft"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			versions := make([]Version, len(tc.labels))
			for i, l := range tc.labels {
				versions[i] = Version{Label: l}
			}
			newestVersionFirst(versions)
			got := make([]string, len(versions))
			for i, v := range versions {
				got[i] = v.Label
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("order = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRecentWorksUseUpdateTime(t *testing.T) {
	t.Log("[REQ:WS-P1-009]")
	s, ctx := newTestStudio(t)
	for _, name := range []string{"first", "second", "third"} {
		if _, err := s.CreateWork(ctx, CreateWorkInput{Title: name, ProjectID: "general"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE works SET updated_at=CASE id WHEN 'second' THEN '2026-11-01T12:00:00Z' ELSE '2026-09-01T12:00:00Z' END`); err != nil {
		t.Fatal(err)
	}
	ids, _, err := s.loadWorks(ctx)
	if err != nil || len(ids) != 3 || ids[0] != "second" || ids[1] != "third" {
		t.Fatal(ids, err)
	}
}
