package security

import "testing"

func TestZJUAllowlist(t *testing.T) {
	al := NewZJUAllowlist(nil, false)

	allowed := []string{
		"210.32.142.88",
		"210.32.10.5",
		"222.205.6.12",
		"58.196.200.1",
		"2001:da8:e000:88::11",
		"10.196.189.105",
		"39.174.132.73",
	}
	for _, ip := range allowed {
		if !al.Allows(ip) {
			t.Errorf("expected %s to be allowed", ip)
		}
	}

	denied := []string{
		"127.0.0.1",
		"::1",
		"20.89.41.52",
		"36.158.253.2",
		"114.114.114.114",
		"2408:8642:891:13a0::1",
		"222.205.200.1",
		"invalid-ip",
	}
	for _, ip := range denied {
		if al.Allows(ip) {
			t.Errorf("expected %s to be denied", ip)
		}
	}

	devAL := NewZJUAllowlist([]string{"39.174.132.73"}, true)
	if !devAL.Allows("127.0.0.1") || !devAL.Allows("::1") || !devAL.Allows("39.174.132.73") {
		t.Errorf("expected loopback and extra CIDR to be allowed in dev mode")
	}
}
