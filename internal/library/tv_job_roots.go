package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var errTVJobRoot = errors.New("TV job source root is unavailable or outside its trusted anchor")

type tvJobRootAnchor struct {
	configured string
	canonical  string
	identity   os.FileInfo
}

// Resolve only startup allowlist aliases (including /tmp and /var on macOS).
// Source paths are never EvalSymlinks'ed into a new write authorization.
func tvJobRootAnchors(roots []string) []tvJobRootAnchor {
	anchors := make([]tvJobRootAnchor, 0, len(roots))
	for _, path := range roots {
		configured, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		canonical, err := filepath.EvalSymlinks(configured)
		if err != nil {
			continue
		}
		info, err := os.Stat(canonical)
		if err != nil || !info.IsDir() {
			continue
		}
		anchors = append(anchors, tvJobRootAnchor{configured: configured, canonical: canonical, identity: info})
	}
	return anchors
}

// OpenTVJobRoot acquires a source through a startup-trusted anchor, never by
// reopening its original absolute path after a lexical/resolved-path check.
// Every component is opened relative to a pinned directory and checked again;
// source-relative symlinks are rejected, even when they point back inside.
func (s *Service) OpenTVJobRoot(path string) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errTVJobRoot
	}
	for _, anchor := range s.tvJobRoots {
		for _, prefix := range []string{anchor.configured, anchor.canonical} {
			relative, err := filepath.Rel(prefix, path)
			if err != nil || !filepath.IsLocal(relative) {
				continue
			}
			volume := filepath.VolumeName(anchor.canonical) + string(filepath.Separator)
			base, err := os.OpenRoot(volume)
			if err != nil {
				return nil, errTVJobRoot
			}
			trusted, err := openTVJobDirectory(base, strings.TrimPrefix(anchor.canonical, volume))
			base.Close()
			if err != nil {
				return nil, errTVJobRoot
			}
			info, err := trusted.Stat(".")
			if err != nil || !os.SameFile(anchor.identity, info) {
				trusted.Close()
				return nil, errTVJobRoot
			}
			source, err := openTVJobDirectory(trusted, relative)
			trusted.Close()
			if err != nil {
				return nil, errTVJobRoot
			}
			return source, nil
		}
	}
	return nil, errTVJobRoot
}

func openTVJobDirectory(root *os.Root, relative string) (*os.Root, error) {
	if relative == "" {
		relative = "."
	}
	if !filepath.IsLocal(relative) {
		return nil, errTVJobRoot
	}
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, errTVJobRoot
	}
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		if part == "." {
			continue
		}
		before, err := current.Lstat(part)
		if err != nil || !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
			current.Close()
			return nil, errTVJobRoot
		}
		child, err := current.OpenRoot(part)
		if err != nil {
			current.Close()
			return nil, errTVJobRoot
		}
		opened, openErr := child.Stat(".")
		after, afterErr := current.Lstat(part)
		if openErr != nil || afterErr != nil || after.Mode()&os.ModeSymlink != 0 || !os.SameFile(before, opened) || !os.SameFile(before, after) {
			child.Close()
			current.Close()
			return nil, errTVJobRoot
		}
		current.Close()
		current = child
	}
	return current, nil
}
