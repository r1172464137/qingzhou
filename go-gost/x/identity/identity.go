// Package identity holds the agent's installation names.
package identity

import (
	"os"
	"path/filepath"
)

const AgentName = "qingzhou-agent"

func installation(executable string) (dir, binary, service string) {
	switch filepath.Base(executable) {
	case AgentName:
		return filepath.Dir(executable), executable, filepath.Base(executable)
	default:
		return "/etc/qingzhou-agent", "/etc/qingzhou-agent/qingzhou-agent", AgentName
	}
}

func DataDir() string {
	executable, _ := os.Executable()
	dir, _, _ := installation(executable)
	return dir
}

func BinaryPath() string {
	executable, _ := os.Executable()
	_, binary, _ := installation(executable)
	return binary
}
