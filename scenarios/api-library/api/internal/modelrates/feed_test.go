package modelrates

import (
	"testing"
)

func TestPublishedRates(t *testing.T) {
	rates, err := decode([]byte(`{"data":[{"id":"~org/model-1:free","pricing":{"prompt":"0","completion":"0.000000000000000001","overrides":[{}]}},{"id":"org/dynamic","pricing":{"prompt":"-1","completion":"-1"}}]}`))
	if err != nil || rates["~org/model-1:free"] != (Rate{"0", "0.000000000001", true}) || rates["org/dynamic"] != (Rate{}) {
		t.Fatal(rates, err)
	}
	for _, raw := range []string{"", "+1", "-2", "NaN", "1e10", "1/2", "1.1.1", "1.00000000000000000001"} {
		if _, err := perMillion(raw); err == nil {
			t.Fatal("accepted invalid rate", raw)
		}
	}
	for _, raw := range []string{`{"data":[]}`, `{"data":[{"id":"a/b","pricing":{"prompt":"0"}}]}`, `{"data":[{"id":"invalid id","pricing":{"prompt":"0","completion":"0"}}]}`, `{"data":[{"id":"a/b","pricing":{"prompt":"0","completion":"0"}},{"id":"a/b","pricing":{"prompt":"1","completion":"0"}}]}`} {
		if _, err := decode([]byte(raw)); err == nil {
			t.Fatal("malformed feed accepted")
		}
	}
}

func TestRateChanges(t *testing.T) {
	before := Rates{"org/a": {Input: "1"}, "org/b": {}, "org/c": {}}
	after := Rates{"org/a": {Input: "2"}, "org/c": {}, "org/d": {}}
	if len(compare(after, nil, "", true)) != 0 {
		t.Fatal("first fetch flagged changes")
	}
	rows := compare(after, before, "ORG", true)
	if len(rows) != 3 || rows[0].Change != "changed" || rows[0].Previous.Input != "1" || rows[0].Current.Input != "2" || rows[1].Change != "removed" || rows[1].Current != nil || rows[2].Change != "added" {
		t.Fatal(rows)
	}
}
