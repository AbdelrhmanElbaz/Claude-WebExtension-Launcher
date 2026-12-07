package extensions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"claude-webext-patcher/utils"
)

// BundledFS holds the extensions that ship inside the launcher itself (set by main).
// Unlike the ones in `extensions`, they need no GitHub release: they're written to
// web-extensions from the launcher's own files.
var BundledFS fs.FS

type bundledExtension struct {
	Folder string // folder name inside web-extensions
	Source string // directory inside BundledFS
}

var bundledExtensions = []bundledExtension{
	{Folder: "launcher-usage-bridge", Source: "resources/bundled_extensions/usage-bridge"},
	{Folder: "claude-search", Source: "resources/bundled_extensions/claude-search"},
}

// bundledMarker records, inside a deployed folder, which build of the files it holds.
const bundledMarker = ".bundled-hash"

// CheckBundled reports whether every bundled extension is really embedded (used by a test).
func CheckBundled() error {
	for _, b := range bundledExtensions {
		if _, err := bundledName(b); err != nil {
			return fmt.Errorf("%s: %v", b.Folder, err)
		}
	}
	return nil
}

// manifestName is the "name" field of a manifest.json's contents.
func manifestName(data []byte) string {
	var m struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(data, &m) != nil {
		return ""
	}
	return m.Name
}

func bundledName(b bundledExtension) (string, error) {
	if BundledFS == nil {
		return "", fmt.Errorf("no bundled files")
	}
	data, err := fs.ReadFile(BundledFS, b.Source+"/manifest.json")
	if err != nil {
		return "", err
	}
	name := manifestName(data)
	if name == "" {
		return "", fmt.Errorf("manifest.json has no name")
	}
	return name, nil
}

// bundledHash identifies the exact files of a bundled extension.
func bundledHash(b bundledExtension) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(BundledFS, b.Source, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(BundledFS, p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", strings.TrimPrefix(p, b.Source+"/"), len(data))
		h.Write(data)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// duplicates lists other folders in web-extensions that hold the same extension (same
// manifest name), e.g. one copied there by hand earlier. Loading both would run it twice.
func duplicates(root string, b bundledExtension) []string {
	name, err := bundledName(b)
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var found []string
	for _, e := range entries {
		if !e.IsDir() || e.Name() == b.Folder {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, e.Name(), "manifest.json"))
		if err == nil && manifestName(data) == name {
			found = append(found, filepath.Join(root, e.Name()))
		}
	}
	return found
}

func bundledUpToDate(root string, b bundledExtension, want string) bool {
	got, err := os.ReadFile(filepath.Join(root, b.Folder, bundledMarker))
	return err == nil && strings.TrimSpace(string(got)) == want && len(duplicates(root, b)) == 0
}

// bundledNeedsDeploy reports whether any bundled extension is missing, outdated or
// duplicated in web-extensions.
func bundledNeedsDeploy() bool {
	if BundledFS == nil {
		return false
	}
	root := utils.ResolveInstallPath("web-extensions")
	for _, b := range bundledExtensions {
		if isLinked(Extension{Folder: b.Folder}) {
			continue
		}
		want, err := bundledHash(b)
		if err != nil {
			continue
		}
		if !bundledUpToDate(root, b, want) {
			return true
		}
	}
	return false
}

// DeployBundled writes the bundled extensions into web-extensions when they're missing
// or differ from this launcher's copy, and removes older hand-copied duplicates of them.
func DeployBundled() error {
	if BundledFS == nil {
		return nil
	}
	root := utils.ResolveInstallPath("web-extensions")
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	var failed []string
	for _, b := range bundledExtensions {
		if isLinked(Extension{Folder: b.Folder}) {
			fmt.Printf("  %s: linked folder, not deploying\n", b.Folder)
			continue
		}
		if err := deployBundled(root, b); err != nil {
			fmt.Printf("  %s: error deploying: %v\n", b.Folder, err)
			failed = append(failed, b.Folder)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("couldn't deploy %s (see the log)", strings.Join(failed, ", "))
	}
	return nil
}

func deployBundled(root string, b bundledExtension) error {
	want, err := bundledHash(b)
	if err != nil {
		return err
	}
	if bundledUpToDate(root, b, want) {
		fmt.Printf("  %s: up to date\n", b.Folder)
		return nil
	}
	for _, dup := range duplicates(root, b) {
		fmt.Printf("  %s: removing the duplicate %s\n", b.Folder, filepath.Base(dup))
		if err := os.RemoveAll(dup); err != nil {
			return err
		}
	}

	dest := filepath.Join(root, b.Folder)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	err = fs.WalkDir(BundledFS, b.Source, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dest, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(p, b.Source), "/")))
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := fs.ReadFile(BundledFS, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0644)
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dest, bundledMarker), []byte(want), 0644); err != nil {
		return err
	}
	fmt.Printf("  %s: deployed\n", b.Folder)
	return nil
}
