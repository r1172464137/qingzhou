package identity

import "testing"

func TestInstallationFollowsRunningBinary(t *testing.T) {
	for _, tc := range []struct{ executable, dir, binary, service string }{
		{"/etc/qingzhou-agent/qingzhou-agent", "/etc/qingzhou-agent", "/etc/qingzhou-agent/qingzhou-agent", "qingzhou-agent"},
		{"/tmp/test-agent", "/etc/qingzhou-agent", "/etc/qingzhou-agent/qingzhou-agent", "qingzhou-agent"},
	} {
		t.Run(tc.executable, func(t *testing.T) {
			dir, binary, service := installation(tc.executable)
			if dir != tc.dir || binary != tc.binary || service != tc.service {
				t.Fatalf("installation = %q %q %q", dir, binary, service)
			}
		})
	}
}
