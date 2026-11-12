package scan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSkipsForDropsFirmlinkDuplicatesOnlyWhenTheSourceIsScanned(t *testing.T) {
	dir := t.TempDir()
	links := filepath.Join(dir, "firmlinks")
	data := "/System/Volumes/Data"
	if err := os.WriteFile(links, []byte("/Users\tUsers\n/System/Library/Caches\tSystem/Library/Caches\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	none := filepath.Join(dir, "no-volumes")

	cases := []struct {
		root string
		want []string
	}{
		{"/", []string{data + "/Users", data + "/System/Library/Caches"}},
		{"/System", []string{data + "/System/Library/Caches"}},
		{"/Users/someone", nil},
		{data, nil},
	}
	for _, c := range cases {
		got := skipsFor(c.root, none, links, data)
		if !slices.Equal(got, c.want) {
			t.Errorf("skipsFor(%q) = %v, want %v", c.root, got, c.want)
		}
	}
}

func TestSkipsForLeavesVolumesAloneWhenScanningThem(t *testing.T) {
	vols := t.TempDir()
	// A plain subdirectory is on the same device, so it is not a mount.
	if err := os.Mkdir(filepath.Join(vols, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := skipsFor("/", vols, "/nonexistent", "/data"); len(got) != 0 {
		t.Errorf("same-device directory treated as a mount: %v", got)
	}
	if got := skipsFor(vols, vols, "/nonexistent", "/data"); len(got) != 0 {
		t.Errorf("scanning the volumes directory itself should skip nothing: %v", got)
	}
}

func TestSystemSkipsExcludesExternalVolumesFromRoot(t *testing.T) {
	mounts := mountsIn(volumesDir)
	if len(mounts) == 0 {
		t.Skip("nothing mounted in /Volumes")
	}
	got := systemSkips("/")
	for _, m := range mounts {
		if !slices.Contains(got, m) {
			t.Errorf("%s is mounted but not skipped from /", m)
		}
	}
}
