//go:build linux

package metrics

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/prometheus/procfs"
)

// The Prometheus dependency compiles against procfs on Linux. Exercise its
// parsing boundary only with disposable files, never the host's /proc or mounts.
func TestProcFSRejectsMalformedMeminfo(t *testing.T) {
	root := t.TempDir()
	fs, err := procfs.NewFS(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"MemTotal:\n", "MemTotal: 64 kB extra\n"} {
		if err := os.WriteFile(filepath.Join(root, "meminfo"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := fs.Meminfo(); !errors.Is(err, procfs.ErrFileParse) {
			t.Fatalf("malformed input %q: want parse error, got %v", text, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "meminfo"), []byte("MemTotal: 64 kB\n"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := fs.Meminfo()
	if err != nil || info.MemTotalBytes == nil || *info.MemTotalBytes != 65536 {
		t.Fatalf("valid input after errors: info=%+v err=%v", info, err)
	}
}

func TestProcFSMountOptionsPreserveEquals(t *testing.T) {
	root := t.TempDir()
	fs, err := procfs.NewFS(root)
	if err != nil {
		t.Fatal(err)
	}
	// Both mount options and super-options must retain embedded '='.
	text := "35 1 0:42 / /synthetic rw,key=a=b shared:7 - fuse synthetic rw,token=x=y\n"
	if err := os.Mkdir(filepath.Join(root, "self"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "self", "mountinfo"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	mounts, err := fs.GetMounts()
	if err != nil || len(mounts) != 1 {
		t.Fatalf("mounts=%v err=%v", mounts, err)
	}
	mount := mounts[0]
	if mount.Options["key"] != "a=b" || mount.OptionalFields["shared"] != "7" || mount.Source != "synthetic" || mount.SuperOptions["token"] != "x=y" {
		t.Fatalf("lost mount fields: %+v", mount)
	}
}
