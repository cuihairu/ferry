// Package enum names the closed value domains that used to be bare strings.
//
// Why named types: a field declared `Status string` accepts "onlien" exactly as
// happily as "online", and the typo only shows up much later — a status light
// that stays dark, a scheduler filter that silently matches nothing, or a
// `WHERE status = ?` that returns zero rows without an error. With a named type
// the compiler rejects the typo wherever a typed constant is expected, while the
// wire format is untouched: the underlying type stays string, so JSON encoding,
// GORM columns and existing SQL are all unchanged (no migration, no API change).
//
// This package is deliberately a leaf: no imports, no dependencies. internal/
// protocol already imports internal/storage, so putting these in internal/model
// (which protocol reaches) or in storage (which protocol imports) would create
// an import cycle the moment a model field uses them.
//
// Range: only value domains that are genuinely closed and shared across layers
// belong here. Vendor API responses, user-defined labels/metadata and the agent
// envelope payload stay dynamic on purpose (see sched/agentproto docs).
package enum

// NodeStatus is a node's agent-connectivity state (storage.Node.Status).
//
// It is one of four orthogonal node flags, not the whole state machine: the
// admin switch lives in Enabled, the planned window in Maintenance, and the
// probe verdict in PoolState (F-0206). This one only tracks whether the agent
// websocket is currently attached.
type NodeStatus string

const (
	NodeStatusUnknown      NodeStatus = "unknown"      // never connected yet, or no signal received
	NodeStatusProvisioning NodeStatus = "provisioning" // machine created, agent has not registered yet
	NodeStatusOnline       NodeStatus = "online"       // agent attached
	NodeStatusOffline      NodeStatus = "offline"      // agent gone
)

// Valid reports whether s is one of the defined states.
func (s NodeStatus) Valid() bool {
	switch s {
	case NodeStatusUnknown, NodeStatusProvisioning, NodeStatusOnline, NodeStatusOffline:
		return true
	}
	return false
}

// NodeRole is the node's cluster role (storage.Node.Role).
type NodeRole string

const (
	NodeRoleEntry   NodeRole = "entry"   // entry: accepts subscriber traffic
	NodeRoleLanding NodeRole = "landing" // landing: terminates proxied traffic
	NodeRoleBoth    NodeRole = "both"    // both roles on one machine
	NodeRoleRelay   NodeRole = "relay"   // relay data plane only, no subscriber traffic terminates
)

// Valid reports whether r is one of the defined roles.
func (r NodeRole) Valid() bool {
	switch r {
	case NodeRoleEntry, NodeRoleLanding, NodeRoleBoth, NodeRoleRelay:
		return true
	}
	return false
}

// IsEntry reports whether the node can accept subscriber traffic — the check
// every entry-side selection needs (`!= "entry" && != "both"` at the call sites).
func (r NodeRole) IsEntry() bool { return r == NodeRoleEntry || r == NodeRoleBoth }

// IsLanding reports whether the node can terminate proxied traffic.
func (r NodeRole) IsLanding() bool { return r == NodeRoleLanding || r == NodeRoleBoth }

// Protocol is a supported node protocol (storage.Node.Protocol).
//
// The constants here are the shipped set; the authoritative support surface is
// the internal/protocol registry (model.ValidProtocol consults it), which grows
// with plugin registration. This type carries the compile-time guarantee only —
// it deliberately has no Valid method, because a static list here would drift
// from the registry.
type Protocol string

const (
	ProtoVless       Protocol = "vless"
	ProtoVmess       Protocol = "vmess"
	ProtoTrojan      Protocol = "trojan"
	ProtoShadowsocks Protocol = "shadowsocks"
	ProtoHysteria2   Protocol = "hysteria2"
)

// OrderStatus is a payment order's lifecycle state (storage.PaymentOrder.Status).
type OrderStatus string

const (
	OrderStatusPending   OrderStatus = "pending"   // created, not settled yet
	OrderStatusPaid      OrderStatus = "paid"      // money in
	OrderStatusFailed    OrderStatus = "failed"    // channel refused / errored
	OrderStatusExpired   OrderStatus = "expired"   // timed out before payment
	OrderStatusCancelled OrderStatus = "cancelled" // cancelled before payment
	OrderStatusRefunded  OrderStatus = "refunded"  // paid, then given back
)

// Valid reports whether s is one of the defined states.
func (s OrderStatus) Valid() bool {
	switch s {
	case OrderStatusPending, OrderStatusPaid, OrderStatusFailed,
		OrderStatusExpired, OrderStatusCancelled, OrderStatusRefunded:
		return true
	}
	return false
}

// Settled reports whether the order no longer accepts payment attempts — the
// guard the settle path needs before it may flip a status.
func (s OrderStatus) Settled() bool {
	return s == OrderStatusPaid || s == OrderStatusRefunded
}

// PaymentProvider identifies the payment channel that owns an order
// (storage.PaymentOrder.Provider). The four shipped channels are registered by
// payments/*; a new channel must add its constant here so orders stay typo-proof.
type PaymentProvider string

const (
	PaymentProviderCard   PaymentProvider = "card"   // card-code redemption (no payment gateway)
	PaymentProviderEpusdt PaymentProvider = "epusdt" // USDT via epusdt
	PaymentProviderWechat PaymentProvider = "wechat" // WeChat Pay (placeholder until credentials)
	PaymentProviderAlipay PaymentProvider = "alipay" // Alipay (placeholder until credentials)
)

// Valid reports whether p is one of the shipped channels.
func (p PaymentProvider) Valid() bool {
	switch p {
	case PaymentProviderCard, PaymentProviderEpusdt, PaymentProviderWechat, PaymentProviderAlipay:
		return true
	}
	return false
}
