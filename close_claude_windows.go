package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"claude-webext-patcher/patcher"

	"golang.org/x/sys/windows"
)

// closeAllClaude ends every running Claude of this launcher's install (all instances,
// main included), with their helper processes. Only claude.exe from the launcher's own
// install folder is touched, so the official Claude install and other programs stay as
// they are. It's a forced close: nothing gets a chance to save.
//
// It works through the process list directly (the same way the installer finds the
// processes of an old install folder) instead of through PowerShell: the old way
// matched WMI's ExecutablePath, which can come back empty for programs under
// WindowsApps, and swallowed every error, so nothing was closed and nothing was said.
func closeAllClaude() error {
	return killUntilGone(ourClaudeProcesses)
}

// closeInstanceClaude ends one instance: its main process (the one started with
// --instance=NAME) and everything it spawned. Other instances are left alone.
func closeInstanceClaude(instance string) error {
	return killUntilGone(func() []uint32 { return instanceProcesses(instance) })
}

// killUntilGone force-ends what find returns, again and again until it returns nothing:
// closing the main process can leave helpers behind for a moment.
func killUntilGone(find func() []uint32) error {
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		pids := find()
		if len(pids) == 0 {
			return nil
		}
		lastErr = nil
		for _, pid := range pids {
			if err := terminateProcess(pid); err != nil {
				lastErr = err
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	if left := find(); len(left) > 0 {
		if lastErr == nil {
			lastErr = errors.New("they didn't exit")
		}
		return fmt.Errorf("couldn't close %d Claude process(es): %v", len(left), lastErr)
	}
	return nil
}

type claudeProc struct{ pid, parent uint32 }

// instanceProcesses returns the processes of one instance: those started with
// --instance=NAME or with that instance's --user-data-dir (the helpers carry the
// latter), and every child of theirs.
func instanceProcesses(instance string) []uint32 {
	procs := ourClaudeProcs()
	userDir := claudeUserDataDir(instance)
	inSet := map[uint32]bool{}
	for _, p := range procs {
		for _, a := range processArgs(p.pid) {
			if v, ok := strings.CutPrefix(a, "--instance="); ok && strings.EqualFold(v, instance) {
				inSet[p.pid] = true
			} else if v, ok := strings.CutPrefix(a, "--user-data-dir="); ok && strings.EqualFold(strings.TrimRight(v, `\`), userDir) {
				inSet[p.pid] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, p := range procs {
			if !inSet[p.pid] && inSet[p.parent] {
				inSet[p.pid] = true
				changed = true
			}
		}
	}
	var pids []uint32
	for pid := range inSet {
		pids = append(pids, pid)
	}
	return pids
}

// processArgs is a process's command line split into arguments, or nil if it can't be
// read.
func processArgs(pid uint32) []string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	const processCommandLineInformation = 60
	size := uint32(32 * 1024) // Electron's helpers have long command lines
	for try := 0; try < 2; try++ {
		buf := make([]uint64, (size+7)/8) // 8-byte aligned, as the string header inside needs
		var needed uint32
		if err := windows.NtQueryInformationProcess(h, processCommandLineInformation, unsafe.Pointer(&buf[0]), size, &needed); err != nil {
			if needed > size {
				size = needed
				continue
			}
			return nil
		}
		args, _ := windows.DecomposeCommandLine((*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String())
		return args
	}
	return nil
}

// ourClaudeProcesses returns the ids of the claude.exe processes running from the
// launcher's install folder (any of its app-* folders).
func ourClaudeProcesses() []uint32 {
	var pids []uint32
	for _, p := range ourClaudeProcs() {
		pids = append(pids, p.pid)
	}
	return pids
}

// ourClaudeProcs is those processes with their parents.
func ourClaudeProcs() []claudeProc {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snapshot)
	base := strings.ToLower(filepath.Clean(patcher.InstallBaseDir())) + `\`
	var procs []claudeProc
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "claude.exe") {
			continue
		}
		if strings.HasPrefix(strings.ToLower(processImagePath(entry.ProcessID)), base) {
			procs = append(procs, claudeProc{entry.ProcessID, entry.ParentProcessID})
		}
	}
	return procs
}

// processImagePath is the full path of a process's executable, or "" if it can't be
// queried.
func processImagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// terminateProcess force-ends a process. One that is already gone isn't an error.
func terminateProcess(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) { // no such process any more
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}
