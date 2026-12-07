package main

import (
	"fmt"
	"strings"

	"claude-webext-patcher/utils"
)

// closeAllClaude ends every running Claude of this launcher's install (all instances,
// main included), with their helper processes. Only claude.exe from the launcher's own
// app folder is touched, so the official Claude install and other programs stay as they
// are. It's a forced close: nothing gets a chance to save.
func closeAllClaude() error {
	exe := strings.ReplaceAll(claudeExecutablePath(), "'", "''")
	script := "Get-CimInstance Win32_Process -Filter \"Name='claude.exe'\" | " +
		"Where-Object { $_.ExecutablePath -eq '" + exe + "' } | " +
		"ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }"
	out, err := utils.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("couldn't close Claude: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
