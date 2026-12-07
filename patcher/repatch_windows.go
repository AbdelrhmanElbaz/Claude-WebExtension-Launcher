//go:build windows

package patcher

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Re-patching: applying the launcher's current patches (wrapper.js, content patches,
// version.dll, icons) to the Claude that's already installed, without downloading or
// updating anything. It works because every patch keeps Claude's original app.asar
// next to the patched one, as app.asar.backup (see applyPatches).
//
// Like a normal install it builds into a folder of its own and only then makes it the
// install (commitAppFolder), so the running install is never touched, and a failure
// leaves it as it was.

const asarBackupSuffix = ".backup"

// RepatchAvailable reports whether the installed Claude can be re-patched: its
// original app.asar is still there.
func RepatchAvailable() bool {
	_, err := os.Stat(filepath.Join(CurrentAppFolder(), "resources", "app.asar"+asarBackupSuffix))
	return err == nil
}

// Repatch patches the installed Claude version again. Runs in the worker (elevated).
func Repatch() error {
	version := InstalledVersion()
	if version == "" {
		return fmt.Errorf("Claude isn't installed")
	}
	previous := AppFolder
	if !RepatchAvailable() {
		return fmt.Errorf("the original app.asar of %s wasn't kept, so it can't be patched again without downloading it (run with --force-update)", version)
	}
	if err := prepareInstallDir(); err != nil {
		return fmt.Errorf("setting up install directory: %v", err)
	}

	folder := newAppFolder(version)
	fmt.Printf("Patching Claude %s again: %s -> %s\n", version, previous, folder)

	err := copyTree(previous, folder)
	if err == nil {
		setAppPaths(folder)
		err = restoreOriginalAsar()
	}
	if err == nil {
		err = applyPatches(version)
	}
	installed := previous
	if err == nil {
		installed, err = commitAppFolder(folder, previous)
	}
	if err != nil {
		os.RemoveAll(folder)
	}
	setAppPaths(installed)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(installBaseDir, "patch-version.txt"), []byte(PatchVersion), 0644)
}

// restoreOriginalAsar puts the unpatched app.asar back in place of the patched one, in
// the app folder AppFolder points at.
func restoreOriginalAsar() error {
	asarPath := filepath.Join(appResourcesDir, "app.asar")
	if err := os.Remove(asarPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing the patched app.asar: %v", err)
	}
	if err := os.Rename(asarPath+asarBackupSuffix, asarPath); err != nil {
		return fmt.Errorf("restoring the original app.asar: %v", err)
	}
	return nil
}

// copyTree copies the folder src to dst (which must not exist yet), files and
// folders only.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFileContents(path, target)
	})
}

func copyFileContents(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
