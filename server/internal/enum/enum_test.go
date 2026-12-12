package enum

import "testing"

// TestNodeStatusValid pins the closed set: every state the panel writes must be
// accepted, and a typo must not be silently treated as a valid state.
func TestNodeStatusValid(t *testing.T) {
	valid := []NodeStatus{NodeStatusUnknown, NodeStatusProvisioning, NodeStatusOnline, NodeStatusOffline}
	for _, s := range valid {
		if !s.Valid() {
			t.Errorf("NodeStatus(%q).Valid() = false; want true", s)
		}
	}
	for _, s := range []NodeStatus{"", "onlien", "ONLINE", "provisioning ", "active"} {
		if s.Valid() {
			t.Errorf("NodeStatus(%q).Valid() = true; want false", s)
		}
	}
}

func TestNodeRoleValidAndPredicates(t *testing.T) {
	cases := []struct {
		role        NodeRole
		valid       bool
		entry, land bool
	}{
		{NodeRoleEntry, true, true, false},
		{NodeRoleLanding, true, false, true},
		{NodeRoleBoth, true, true, true},
		{NodeRoleRelay, true, false, false},
		{"", false, false, false},
		{"entri", false, false, false},
		{"ENTRY", false, false, false},
	}
	for _, c := range cases {
		if got := c.role.Valid(); got != c.valid {
			t.Errorf("NodeRole(%q).Valid() = %v; want %v", c.role, got, c.valid)
		}
		if got := c.role.IsEntry(); got != c.entry {
			t.Errorf("NodeRole(%q).IsEntry() = %v; want %v", c.role, got, c.entry)
		}
		if got := c.role.IsLanding(); got != c.land {
			t.Errorf("NodeRole(%q).IsLanding() = %v; want %v", c.role, got, c.land)
		}
	}
}

func TestOrderStatusValidAndSettled(t *testing.T) {
	cases := []struct {
		status  OrderStatus
		valid   bool
		settled bool
	}{
		{OrderStatusPending, true, false},
		{OrderStatusPaid, true, true},
		{OrderStatusFailed, true, false},
		{OrderStatusExpired, true, false},
		{OrderStatusCancelled, true, false},
		{OrderStatusRefunded, true, true},
		{"", false, false},
		{"PENDING", false, false},
		{"refund", false, false},
	}
	for _, c := range cases {
		if got := c.status.Valid(); got != c.valid {
			t.Errorf("OrderStatus(%q).Valid() = %v; want %v", c.status, got, c.valid)
		}
		if got := c.status.Settled(); got != c.settled {
			t.Errorf("OrderStatus(%q).Settled() = %v; want %v", c.status, got, c.settled)
		}
	}
}

func TestPaymentProviderValid(t *testing.T) {
	for _, p := range []PaymentProvider{PaymentProviderCard, PaymentProviderEpusdt, PaymentProviderWechat, PaymentProviderAlipay} {
		if !p.Valid() {
			t.Errorf("PaymentProvider(%q).Valid() = false; want true", p)
		}
	}
	for _, p := range []PaymentProvider{"", "EPUSDT", "stripe", "card "} {
		if p.Valid() {
			t.Errorf("PaymentProvider(%q).Valid() = true; want false", p)
		}
	}
}

// TestProtocolCompatibility guards the hand-off to the registry: the constants
// here must be exactly the names the protocol plugins register under, otherwise
// a typed assignment compiles but the lookup misses.
func TestProtocolCompatibility(t *testing.T) {
	cases := map[Protocol]string{
		ProtoVless:       "vless",
		ProtoVmess:       "vmess",
		ProtoTrojan:      "trojan",
		ProtoShadowsocks: "shadowsocks",
		ProtoHysteria2:   "hysteria2",
	}
	for p, want := range cases {
		if string(p) != want {
			t.Errorf("Protocol(%q) wire value = %q; want %q", p, string(p), want)
		}
	}
}
