// Package profiles locates the profiles shared by the GUI and CLI.
package profiles

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func Dir() (string, error) {
	if runtime.GOOS == "windows" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		return filepath.Dir(exe), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".config", "drunkdeer")
	return dir, os.MkdirAll(dir, 0755)
}

func Names(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		ext := filepath.Ext(name)
		if ext == ".json" || (runtime.GOOS == "windows" && strings.EqualFold(ext, ".json")) {
			names = append(names, strings.TrimSuffix(name, ext))
		}
	}
	sort.Strings(names)
	return names, nil
}
