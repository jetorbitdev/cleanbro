package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotatedLog(t *testing.T) {
	yes := []string{"syslog.1", "syslog.2.gz", "messages-20261101", "secure-20261101.gz",
		"Xorg.0.log.old", "dnf.log.1", "kern.log.3.xz", "boot.log-20261101", "dmesg.0"}
	no := []string{"syslog", "messages", "Xorg.0.log", "auth.log", "lastlog", "wtmp", "php8.2-fpm.log", "README"}
	for _, n := range yes {
		if !rotatedLog.MatchString(n) {
			t.Errorf("%s should be treated as rotated", n)
		}
	}
	for _, n := range no {
		if rotatedLog.MatchString(n) {
			t.Errorf("%s should be kept", n)
		}
	}
}

func TestRemoveAllKeepsSymlinkTargets(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "keep")
	os.MkdirAll(keep, 0o755)
	os.WriteFile(filepath.Join(keep, "important"), []byte("x"), 0o644)

	junk := filepath.Join(dir, "junk")
	os.MkdirAll(filepath.Join(junk, "ro/inner"), 0o755)
	os.WriteFile(filepath.Join(junk, "ro/inner/f"), []byte("x"), 0o444)
	os.Chmod(filepath.Join(junk, "ro/inner"), 0o555) // read-only dir, like Go/Bazel caches
	os.Symlink(keep, filepath.Join(junk, "link"))

	if err := removeAll(junk); err != nil {
		t.Fatal(err)
	}
	if exists(junk) {
		t.Fatal("junk still exists")
	}
	if !exists(filepath.Join(keep, "important")) {
		t.Fatal("symlink target was removed")
	}
}

func TestTmpKeepsSessionEntries(t *testing.T) {
	for _, n := range []string{".X11-unix", ".X0-lock", "systemd-private-abc", "tmux-1000", "ssh-XYZ", "snap-private-tmp"} {
		if !tmpKeep.MatchString(n) {
			t.Errorf("%s should be kept", n)
		}
	}
	if tmpKeep.MatchString("build-123.tar") {
		t.Error("regular tmp file should be eligible")
	}
}
