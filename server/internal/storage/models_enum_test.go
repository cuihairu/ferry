package storage

import (
	"encoding/json"
	"testing"

	"github.com/cuihairu/ferry/server/internal/enum"
)

// TestEnumFieldsWireFormat pins the compatibility promise of the named enum
// types: the database column and the JSON body must stay exactly what they were
// when these fields were plain strings. If this ever breaks, every dash/panel
// client breaks with it, which is why it is asserted rather than assumed.
func TestEnumFieldsWireFormat(t *testing.T) {
	n := Node{
		Name:     "hk1",
		Protocol: enum.ProtoVless,
		Status:   enum.NodeStatusOnline,
		Role:     enum.NodeRoleEntry,
	}
	raw, err := json.Marshal(&n)
	if err != nil {
		t.Fatalf("marshal node: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal node: %v", err)
	}
	want := map[string]string{
		"protocol": "vless",
		"status":   "online",
		"role":     "entry",
	}
	for key, expect := range want {
		if got[key] != expect {
			t.Errorf("json[%q] = %#v; want %q (raw: %s)", key, got[key], expect, raw)
		}
	}

	// The same holds for an order: provider and status stay plain strings on the wire.
	o := PaymentOrder{OrderNo: "o1", Provider: enum.PaymentProviderEpusdt, Status: enum.OrderStatusPaid}
	raw, err = json.Marshal(&o)
	if err != nil {
		t.Fatalf("marshal order: %v", err)
	}
	var ogot map[string]any
	if err := json.Unmarshal(raw, &ogot); err != nil {
		t.Fatalf("unmarshal order: %v", err)
	}
	if ogot["provider"] != "epusdt" || ogot["status"] != "paid" {
		t.Errorf("order json = %s; want provider=epusdt status=paid", raw)
	}
}

// TestEnumFieldsJSONDecode covers the inbound direction: a client sending the
// plain string must populate the typed field, so the named type cannot be a
// strict wrapper that rejects ordinary JSON.
func TestEnumFieldsJSONDecode(t *testing.T) {
	var n Node
	if err := json.Unmarshal([]byte(`{"name":"hk1","protocol":"hysteria2","status":"offline","role":"both"}`), &n); err != nil {
		t.Fatalf("unmarshal node: %v", err)
	}
	if n.Protocol != enum.ProtoHysteria2 {
		t.Errorf("Protocol = %q; want %q", n.Protocol, enum.ProtoHysteria2)
	}
	if n.Status != enum.NodeStatusOffline {
		t.Errorf("Status = %q; want %q", n.Status, enum.NodeStatusOffline)
	}
	if !n.Role.IsLanding() || !n.Role.IsEntry() {
		t.Errorf("Role = %q; want both roles", n.Role)
	}
}

// TestEnumFieldsDBRoundTrip proves the migration promise: GORM maps the named
// string type to the same TEXT column, so rows written before the type existed
// read back into the typed field and new rows read back equal.
func TestEnumFieldsDBRoundTrip(t *testing.T) {
	db := openTest(t)
	// Close the pool before the test's temp dir is cleaned up: on Windows the
	// SQLite file stays locked while a connection is open and TempDir removal
	// then fails (the rest of this package carries that flake; this test does not).
	if sqlDB, err := db.DB(); err == nil {
		defer sqlDB.Close()
	}

	in := Node{
		Name: "n-enum", Address: "a.example.com", Port: 443, Token: "tok-enum",
		Protocol: enum.ProtoTrojan, Status: enum.NodeStatusProvisioning, Role: enum.NodeRoleLanding,
	}
	if err := db.Create(&in).Error; err != nil {
		t.Fatalf("create: %v", err)
	}

	var out Node
	if err := db.First(&out, in.ID).Error; err != nil {
		t.Fatalf("read: %v", err)
	}
	if out.Protocol != enum.ProtoTrojan {
		t.Errorf("Protocol = %q; want %q", out.Protocol, enum.ProtoTrojan)
	}
	if out.Status != enum.NodeStatusProvisioning {
		t.Errorf("Status = %q; want %q", out.Status, enum.NodeStatusProvisioning)
	}
	if out.Role != enum.NodeRoleLanding {
		t.Errorf("Role = %q; want %q", out.Role, enum.NodeRoleLanding)
	}

	// A row written by the old code path (raw SQL, plain string) must still load.
	if err := db.Exec(`INSERT INTO nodes (name,address,port,protocol,token,status,role) VALUES (?,?,?,?,?,?,?)`,
		"legacy", "b.example.com", 443, "vless", "tok-legacy", "online", "both").Error; err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	var legacy Node
	if err := db.Where("name = ?", "legacy").First(&legacy).Error; err != nil {
		t.Fatalf("read legacy: %v", err)
	}
	if legacy.Status != enum.NodeStatusOnline || legacy.Protocol != enum.ProtoVless || legacy.Role != enum.NodeRoleBoth {
		t.Errorf("legacy row decoded as %q/%q/%q", legacy.Protocol, legacy.Status, legacy.Role)
	}
}
