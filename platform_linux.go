package main

import "syscall"

// Virtual filesystems are skipped by detecting their type at mount points
// (see isPseudoFS), so no fixed skip list is needed on Linux.
var defaultSkips = []string{}

const exampleDir = "/var"

// Filesystem magic numbers (statfs f_type) that don't hold real disk data.
var pseudoFS = map[uint32]bool{
	0x9fa0:     true, // proc
	0x62656572: true, // sysfs
	0x1373:     true, // devfs
	0x01021994: true, // tmpfs (RAM, not disk)
	0x1cd1:     true, // devpts
	0x27e0eb:   true, // cgroup
	0x63677270: true, // cgroup2
	0x73636673: true, // securityfs
	0x64626720: true, // debugfs
	0x74726163: true, // tracefs
	0x6165676c: true, // pstore
	0xcafe4a11: true, // bpf
	0x62656570: true, // configfs
	0x65735543: true, // fusectl
	0x19800202: true, // mqueue
	0x958458f6: true, // hugetlbfs
	0x0187:     true, // autofs
	0x42494e4d: true, // binfmt_misc
	0x73717368: true, // squashfs (snaps: compressed images, counted under /var/lib/snapd)
	0x6e736673: true, // nsfs
	0x50495045: true, // pipefs
	0x534f434b: true, // sockfs
	0x794c7630: true, // overlayfs (container layers already counted under their storage dir)
}

func isPseudoFS(path string) bool {
	var fs syscall.Statfs_t
	if syscall.Statfs(path, &fs) != nil {
		return true
	}
	return pseudoFS[uint32(fs.Type)]
}

func diskSpace(path string) (size, free int64, ok bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(path, &fs) != nil {
		return 0, 0, false
	}
	bs := int64(fs.Frsize)
	if bs == 0 {
		bs = int64(fs.Bsize)
	}
	return int64(fs.Blocks) * bs, int64(fs.Bavail) * bs, true
}

func permHint() string {
	return L("Try running with sudo.", "Coba jalankan dengan sudo.")
}

func mtimeOf(st *syscall.Stat_t) int64 { return st.Mtim.Sec }
