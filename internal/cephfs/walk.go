package cephfs

import (
	"fmt"
	"path"
	"path/filepath"

	"github.com/emilioveronesi/its-cephfs-smartdiff/internal/model"
)

// WalkTree traverses a filesystem tree and emits directory and file states.
func WalkTree(rootPath string, provider MetadataProvider, visit func(model.DirectoryState) error) error {
	if err := walkDir(rootPath, "/", provider, visit); err != nil {
		return err
	}
	return nil
}

func walkDir(absPath string, relPath string, provider MetadataProvider, visit func(model.DirectoryState) error) error {
	recursive, err := provider.StatRecursive(absPath)
	if err != nil {
		return fmt.Errorf("recursive stat %s: %w", absPath, err)
	}

	dirState := model.DirectoryState{
		Path:      relPath,
		Parent:    parentPath(relPath),
		IsDir:     true,
		Recursive: recursive,
	}
	if err := visit(dirState); err != nil {
		return err
	}

	entries, err := provider.ListDir(absPath)
	if err != nil {
		return fmt.Errorf("list %s: %w", absPath, err)
	}

	for _, entry := range entries {
		childRel := normalizeRel(path.Join(relPath, entry.Name))
		state := model.DirectoryState{
			Path:    childRel,
			Parent:  relPath,
			IsDir:   entry.IsDir,
			Size:    entry.Size,
			Mode:    entry.Mode,
			ModTime: entry.ModTime,
		}

		if entry.IsDir {
			if err := walkDir(filepath.Join(absPath, entry.Name), childRel, provider, visit); err != nil {
				return err
			}
			continue
		}

		if err := visit(state); err != nil {
			return err
		}
	}

	return nil
}

func normalizeRel(rel string) string {
	if rel == "" {
		return "/"
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "/"
	}
	if clean == "/" {
		return "/"
	}
	if clean[0] != '/' {
		return "/" + clean
	}
	return clean
}

func parentPath(rel string) string {
	rel = normalizeRel(rel)
	if rel == "/" {
		return ""
	}
	p := path.Dir(rel)
	if p == "." || p == "/" {
		return "/"
	}
	return p
}

