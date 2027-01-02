package channels

import "testing"

func TestDefaultRegistryNamesEmailFirstAndPhoneSecond(t *testing.T) {
	r := Default()
	kinds := r.Kinds()
	if len(kinds) != 2 || kinds[0] != KindEmail || kinds[1] != KindPhone {
		t.Fatalf("channel order changed: %v", kinds)
	}
	if !r.Supports(KindEmail, CapCode) || !r.Supports(KindEmail, CapSend) {
		t.Fatal("email must keep its code and send capabilities")
	}
	if !r.Supports(KindPhone, CapIngest) || !r.Supports(KindPhone, CapCode) {
		t.Fatal("phone must advertise ingest and code capabilities")
	}
	if r.Supports(KindPhone, CapSend) {
		t.Fatal("phone send is not shipped yet; it must not advertise send")
	}
}

func TestRegistryGetAndPlatforms(t *testing.T) {
	r := Default()
	phone, ok := r.Get(KindPhone)
	if !ok {
		t.Fatal("phone descriptor missing")
	}
	if len(phone.Platforms) != 2 {
		t.Fatalf("phone platforms: %v", phone.Platforms)
	}
	if _, ok := r.Get(Kind("carrier-pigeon")); ok {
		t.Fatal("unknown channel must not resolve")
	}
}
