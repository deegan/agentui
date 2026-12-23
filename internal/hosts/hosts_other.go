//go:build !linux

package hosts

// Without Linux procfs, the registry can identify saved Claude sessions
// but cannot confirm that a PID still belongs to the same conversation.
func (h *hostIndex) scanProcesses(claudeRoot, _ string) {
	h.claudeRegistry(claudeRoot, "")
}
