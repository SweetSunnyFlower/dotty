package sandbox

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	MaxArchiveFiles = 2000
	MaxArchiveBytes = 200 << 20
)

var ignoredDirs = map[string]bool{
	".git":          true,
	".next":         true,
	".pytest_cache": true,
	".turbo":        true,
	".venv":         true,
	"__pycache__":   true,
	"coverage":      true,
	"node_modules":  true,
	"target":        true,
	"venv":          true,
}

// Directory resolves the host-side directory for a bot's persistent sandbox.
func Directory(configuredRoot, workspaceID, sessionID string) string {
	root := configuredRoot
	if root == "" {
		root = os.TempDir()
	}
	return filepath.Join(root, "dotty-sandboxes", workspaceID, sessionID)
}

// List returns regular files in the sandbox, skipping dependency and build caches.
func List(dir string) (files []string, truncated bool) {
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != dir && ignoredDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if len(files) >= 100 {
			truncated = true
			return filepath.SkipAll
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil || relative == "." {
			return nil
		}
		files = append(files, filepath.ToSlash(relative))
		return nil
	})
	return files, truncated
}

type ArchiveSummary struct {
	Files int
	Bytes int64
}

// InspectArchive returns the size of the regular files that would be packaged.
func InspectArchive(dir string) (ArchiveSummary, error) {
	var summary ArchiveSummary
	err := walkRegularFiles(dir, func(_ string, info os.FileInfo) error {
		summary.Files++
		summary.Bytes += info.Size()
		if summary.Files > MaxArchiveFiles {
			return fmt.Errorf("沙箱文件超过 %d 个，无法打包下载", MaxArchiveFiles)
		}
		if summary.Bytes > MaxArchiveBytes {
			return fmt.Errorf("沙箱文件总大小超过 %d MB，无法打包下载", MaxArchiveBytes>>20)
		}
		return nil
	})
	return summary, err
}

// WriteArchive streams a ZIP of the regular files in the sandbox to w.
func WriteArchive(w io.Writer, dir string) error {
	archive := zip.NewWriter(w)
	err := walkRegularFiles(dir, func(path string, info os.FileInfo) error {
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relative)
		header.Method = zip.Deflate
		target, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(target, source)
		closeErr := source.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	closeErr := archive.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func walkRegularFiles(dir string, visit func(path string, info os.FileInfo) error) error {
	return filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != dir && ignoredDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return visit(path, info)
	})
}
