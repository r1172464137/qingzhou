package kernel

import "testing"

// A port that Linux gives to outgoing connections is taken every now and then
// when the kernel starts again.
func TestInnerPortStaysClearOfOutgoingConnections(t *testing.T) {
	for range 500 {
		in := Inbound{ID: 1, Protocol: ProtocolSnell, Port: 443, Security: Security{Type: SecurityShadowTLS, SNI: "www.example.com"}}
		if err := Normalize(TypeSnell, &in); err != nil {
			t.Fatal(err)
		}
		if p := in.Settings.BackendPort; p < 20000 || p > 32767 {
			t.Fatalf("port %d", p)
		}
	}
}
