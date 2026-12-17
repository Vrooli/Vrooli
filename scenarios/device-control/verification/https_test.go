package verification

import (
	"errors"
	"net/netip"
	"testing"
)

func TestNoMixedDNSOrLocalDestinations(t *testing.T) {
	public := netip.MustParseAddr("93.184.216.34")
	networks := []netip.Prefix{netip.MustParsePrefix("8.8.4.0/24")}
	for _, host := range []string{
		"127.0.0.1", "0.0.0.1", "10.9.0.1", "192.168.0.1", "172.31.0.1",
		"169.254.169.254", "100.100.100.200", "198.18.1.1", "8.8.4.4",
		"224.0.0.1", "240.0.0.1", "::1", "fc00::1", "fe80::1", "::ffff:127.0.0.1",
		"64:ff9b::a00:1", "2002:a00:1::1", "2001:db8::1", "2001::1", "3fff::1",
	} {
		bad := netip.MustParseAddr(host)
		if _, err := approvedAddress([]netip.Addr{public, bad}, networks); !errors.Is(err, ErrPrivate) {
			t.Errorf("allowed %s", host)
		}
	}
	if _, err := approvedAddress(nil, nil); err == nil {
		t.Fatal("empty DNS was accepted")
	}
	if ip, err := approvedAddress([]netip.Addr{public}, networks); err != nil || ip != public {
		t.Fatal("public address rejected")
	}
}
