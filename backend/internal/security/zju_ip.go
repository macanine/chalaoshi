package security

import (
	"net/netip"
	"strings"
)

// DefaultZJUCIDRs contains verified Zhejiang University CERNET IPv4/IPv6 allocations
// plus ZJU campus internal 10.0.0.0/8 LAN (for intranet/reverse-proxy deployments).
var DefaultZJUCIDRs = []string{
	// ZJU CERNET IPv4 blocks
	"210.32.0.0/20",
	"210.32.128.0/19",
	"210.32.160.0/21",
	"210.32.176.0/20",
	"222.205.0.0/17",
	"58.196.192.0/19",
	"58.196.224.0/20",
	"202.107.198.0/24",
	// ZJU CERNET2 IPv6 core allocation (route6: 2001:da8:e000::/40)
	"2001:da8:e000::/40",
	// ZJU campus Wi-Fi (WPA2-Enterprise, 10.196.0.0/16) China Mobile NAT egress
	"39.174.132.0/24",
	// ZJU campus internal LAN (e.g. ZJUWLAN / wired 10.x.x.x when deployed inside campus)
	"10.0.0.0/8",
}

// IPAllowlist matches client IPs against configured CIDR blocks.
type IPAllowlist struct {
	prefixes      []netip.Prefix
	allowLoopback bool
}

func NewZJUAllowlist(extraCIDRs []string, allowLoopback bool) *IPAllowlist {
	raw := make([]string, 0, len(DefaultZJUCIDRs)+len(extraCIDRs))
	raw = append(raw, DefaultZJUCIDRs...)
	raw = append(raw, extraCIDRs...)

	prefixes := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			prefixes = append(prefixes, p)
		} else if addr, aErr := netip.ParseAddr(s); aErr == nil {
			bits := 32
			if addr.Is6() {
				bits = 128
			}
			prefixes = append(prefixes, netip.PrefixFrom(addr.Unmap(), bits))
		}
	}
	return &IPAllowlist{
		prefixes:      prefixes,
		allowLoopback: allowLoopback,
	}
}

// Allows checks whether ipStr is a valid ZJU CERNET / campus IP (or loopback when enabled).
func (a *IPAllowlist) Allows(ipStr string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return a.allowLoopback
	}
	for _, p := range a.prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// CIDRs returns the active allowlist as strings for diagnostics/config inspection.
func (a *IPAllowlist) CIDRs() []string {
	out := make([]string, 0, len(a.prefixes))
	for _, p := range a.prefixes {
		out = append(out, p.String())
	}
	return out
}
