package util

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// LocalPath accepts only project-relative paths. Uploaded archives cannot provide symlinks.
func LocalPath(root, name string) (string, error) {
	if strings.ContainsAny(name, "\\\x00") || strings.Contains(name, ":") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("不允许的资源路径：%s", name)
	}
	clean := path.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("资源路径越出项目目录：%s", name)
	}
	return filepath.Join(root, filepath.FromSlash(clean)), nil
}

func ExtractZIP(archive, target string, maxBytes int64, maxFiles int) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("ZIP 文件无效：%w", err)
	}
	defer z.Close()
	if len(z.File) > maxFiles {
		return fmt.Errorf("ZIP 条目数量超过 %d", maxFiles)
	}
	seen := map[string]bool{}
	var total int64
	for _, entry := range z.File {
		name := entry.Name
		if !utf8.ValidString(name) || entry.NonUTF8 {
			return fmt.Errorf("ZIP 文件名必须使用 UTF-8 编码，请重新压缩")
		}
		p, e := LocalPath(target, name)
		if e != nil {
			return e
		}
		if entry.Mode()&os.ModeSymlink != 0 || (!entry.FileInfo().IsDir() && !entry.Mode().IsRegular()) {
			return fmt.Errorf("ZIP 不允许符号链接或特殊文件")
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		key := strings.ToLower(filepath.Clean(p))
		if seen[key] {
			return fmt.Errorf("ZIP 中存在重名路径：%s", name)
		}
		seen[key] = true
		if strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(path.Base(name), ".") {
			continue
		}
		if entry.UncompressedSize64 > uint64(maxBytes-total) {
			return fmt.Errorf("ZIP 解压体积超过限制")
		}
		if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return e
		}
		r, e := entry.Open()
		if e != nil {
			return e
		}
		w, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			r.Close()
			return e
		}
		n, copyErr := io.Copy(w, io.LimitReader(r, maxBytes-total+1))
		closeErr := w.Close()
		r.Close()
		total += n
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if total > maxBytes {
			return fmt.Errorf("ZIP 解压体积超过限制")
		}
	}
	return nil
}
