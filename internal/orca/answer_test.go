package orca

import "testing"

// Orca writes an address down in its own way. Only a link that leads
// somewhere else is worth a warning.
func TestSameAddress(t *testing.T) {
	const given = "wss://bridge.example/t/abc"
	for other, want := range map[string]bool{
		given:                             true,
		"WSS://Bridge.Example/t/abc":      true,
		"wss://bridge.example:443/t/abc":  true,
		"wss://bridge.example:80/t/abc":   false,
		"wss://bridge.example:8443/t/abc": false,
		"ws://bridge.example/t/abc":       false,
		"wss://bridge.example/t/ABC":      false,
		"wss://bridge.example":            false,
		"wss://elsewhere.example/t/abc":   false,
		"ws://192.168.1.20:6768":          false,
		"%":                               false,
	} {
		if sameAddress(other, given) != want || sameAddress(given, other) != want {
			t.Errorf("%q 和 %q 算不算同一个地址应当是 %v", other, given, want)
		}
	}
	if !sameAddress("ws://127.0.0.1:80/t/abc", "ws://127.0.0.1/t/abc") || sameAddress("ws://127.0.0.1:443/t/abc", "ws://127.0.0.1/t/abc") {
		t.Error("ws 的默认端口是 80")
	}
}
