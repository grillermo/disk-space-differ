package scan

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	volumesDir   = "/Volumes"
	firmlinkFile = "/usr/share/firmlinks"
	dataVolume   = "/System/Volumes/Data"
)

// systemSkips returns the absolute paths a scan of root must leave out to
// measure only the startup disk, once:
//
//   - Volumes mounted in /Volumes (external drives, disk images, Recovery),
//     when root contains /Volumes rather than being in it. Scanning one of
//     them explicitly still works.
//   - On macOS, the Data volume's copy of every firmlinked directory: /Users,
//     /Applications and the rest also appear under /System/Volumes/Data, so a
//     scan of / would walk them twice and, since a hard-linked file is charged
//     to the smallest path, charge their bytes to /System/Volumes/Data.
func systemSkips(root string) []string {
	return skipsFor(root, volumesDir, firmlinkFile, dataVolume)
}

func skipsFor(root, volumes, firmlinks, data string) []string {
	var out []string
	if root != volumes && within(volumes, root) {
		out = append(out, mountsIn(volumes)...)
	}
	for _, src := range firmlinkSources(firmlinks) {
		if within(src, root) {
			out = append(out, filepath.Join(data, src))
		}
	}
	return out
}

// mountsIn lists the subdirectories of dir that are on another device than
// dir itself, which is what a mounted volume looks like. Symlinks are left
// alone: the walker never follows a link into a directory.
func mountsIn(dir string) []string {
	var parent syscall.Stat_t
	if err := syscall.Lstat(dir, &parent); err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		var st syscall.Stat_t
		if err := syscall.Lstat(path, &st); err != nil || st.Dev != parent.Dev {
			// A mount that cannot even be stat'ed (a hung network share)
			// is skipped too: walking into it would only block.
			out = append(out, path)
		}
	}
	return out
}

// firmlinkSources reads the firmlink table: each line maps a path on the
// system volume to its directory on the Data volume, tab separated.
func firmlinkSources(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		src, _, ok := strings.Cut(sc.Text(), "\t")
		if ok && strings.HasPrefix(src, "/") {
			out = append(out, filepath.Clean(src))
		}
	}
	return out
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	if dir == "/" {
		return strings.HasPrefix(path, "/")
	}
	return path == dir || strings.HasPrefix(path, dir+"/")
}
