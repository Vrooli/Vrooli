package deliveryramp

import (
	"testing"
	"testing/fstest"
	"time"
)

func TestShopDiscoveryAndExpiry(t *testing.T) {
	data := fstest.MapFS{"shops/tenth.json": {Data: []byte(`{"id":"tenth","name":"Tenth","building":"gable","accepts":["linux"],"checked_on":"2026-01-01"}`)}}
	shops, err := ReadShops(data)
	if err != nil || len(shops) != 1 || shops[0].ID != "tenth" {
		t.Fatal(shops, err)
	}
	checked, _ := time.Parse(time.DateOnly, shops[0].CheckedOn)
	if shops[0].CheckAgain(checked.AddDate(0, 0, 30)) || !shops[0].CheckAgain(checked.AddDate(0, 0, 31)) {
		t.Fatal("wrong expiry")
	}
	data["shops/bad.json"] = data["shops/tenth.json"]
	if _, err := ReadShops(data); err == nil {
		t.Fatal("duplicate shop accepted")
	}
	if _, err := Shops(); err != nil {
		t.Fatal(err)
	}
}
