package model

import (
	"testing"

	"github.com/cuihairu/ferry/server/internal/enum"
)

func TestValidProtocol(t *testing.T) {
	valid := []enum.Protocol{ProtoVless, ProtoVmess, ProtoTrojan, ProtoShadowsocks, ProtoHysteria2}
	for _, p := range valid {
		if !ValidProtocol(string(p)) {
			t.Errorf("ValidProtocol(%q) = false; want true", p)
		}
	}
	invalid := []string{"", "ss", "vmess ", "VLESS", "HY2", "anytls", "reality"}
	for _, p := range invalid {
		if ValidProtocol(p) {
			t.Errorf("ValidProtocol(%q) = true; want false", p)
		}
	}
}
