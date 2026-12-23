package nftables

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRulesIsolatedFromOtherTables(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	nft := filepath.Join(dir, "nft")
	fake := `#!/bin/sh
echo "$*" >> "$QINGZHOU_TEST_LOG"
if [ "$1 $2" = 'list table' ]; then [ "$4" = unrelated ] || [ "$4" = unrelated_quota ]; exit $?; fi
exit 0
`
	if err := os.WriteFile(nft, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QINGZHOU_TEST_LOG", log)
	script := RenderTable(NodePlan{Rules: []Rule{{ForwardID: 1, InPort: 1234, TargetHost: "127.0.0.1", TargetPort: 5678}}})
	for _, command := range []string{
		buildApplyCommand(nft, script),
		buildSetBlockedCommand(nft, 443, true),
		buildSetBlockedCommand(nft, 443, false),
	} {
		if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	data, _ := os.ReadFile(log)
	if strings.Contains(string(data), "unrelated") {
		t.Fatalf("touched another panel's table: %s", data)
	}
	if !strings.Contains(string(data), "add element inet qingzhou_quota blocked_ports") {
		t.Fatalf("quota not applied to the QINGZHOU table: %s", data)
	}
}
