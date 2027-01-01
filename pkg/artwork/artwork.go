// Package artwork finds the custom artwork file of a card face in the user's
// artwork folder. It has no dependencies besides the file system and naming.
package artwork

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"cardconjurer-automation/pkg/common"
)

// FindAll returns every file Find could pick for the face: the exact
// "<faceName>.png" (if it is a regular file) and every .png whose sanitized stem
// equals the sanitized face name, sorted by name, without duplicates. Unlike Find it
// does not fail on several matches. It is what clearing the custom artwork of a
// face removes.
func FindAll(folder, faceName string) ([]string, error) {
	if folder == "" {
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	exact := filepath.Join(folder, faceName+".png")
	info, err := os.Stat(exact)
	switch {
	case err == nil && info.Mode().IsRegular():
		add(exact)
	case err == nil, errors.Is(err, fs.ErrNotExist):
	default:
		return nil, fmt.Errorf("stat artwork %s: %w", exact, err)
	}
	want := common.SanitizeName(faceName)
	if want == "" {
		return out, nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return out, nil
		}
		return nil, fmt.Errorf("read artwork folder %s: %w", folder, err)
	}
	var matches []string
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		if !strings.EqualFold(ext, ".png") || common.SanitizeName(strings.TrimSuffix(name, ext)) != want {
			continue
		}
		if fi, err := os.Stat(filepath.Join(folder, name)); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		matches = append(matches, name)
	}
	sort.Strings(matches)
	for _, name := range matches {
		add(filepath.Join(folder, name))
	}
	return out, nil
}

// Find locates the artwork file of a face in the folder.
// "<faceName>.png" wins; otherwise the single .png file whose sanitized stem
// equals the sanitized face name is used. It returns "" (and no error) when
// there is no artwork, and an error when the sanitized match is ambiguous.
// matchedSanitized reports whether the path came from the sanitized match.
func Find(folder, faceName string) (path string, matchedSanitized bool, err error) {
	if folder == "" {
		return "", false, nil
	}
	exact := filepath.Join(folder, faceName+".png")
	info, err := os.Stat(exact)
	switch {
	case err == nil && info.Mode().IsRegular():
		return exact, false, nil
	case err == nil, errors.Is(err, fs.ErrNotExist):
		// A directory or a missing file: fall through to the sanitized match.
	default:
		return "", false, fmt.Errorf("stat artwork %s: %w", exact, err)
	}

	want := common.SanitizeName(faceName)
	if want == "" {
		return "", false, nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read artwork folder %s: %w", folder, err)
	}
	var matches []string
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		if !strings.EqualFold(ext, ".png") {
			continue
		}
		if common.SanitizeName(strings.TrimSuffix(name, ext)) != want {
			continue
		}
		// Only candidates are stat'ed; os.Stat follows symlinks and fails on broken ones.
		if fi, err := os.Stat(filepath.Join(folder, name)); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		matches = append(matches, name)
	}
	sort.Strings(matches)
	switch len(matches) {
	case 0:
		return "", false, nil
	case 1:
		return filepath.Join(folder, matches[0]), true, nil
	default:
		return "", false, fmt.Errorf("ambiguous artwork for %q in %s: %s", faceName, folder, strings.Join(matches, ", "))
	}
}
