package main

import (
	"fmt"
	"os"
	"syscall"
)

// Avoid double counting: other volumes and the APFS data volume (reachable via firmlinks).
var defaultSkips = []string{"/Volumes", "/System/Volumes", "/dev"}

const exampleDir = "~/Library"

func isPseudoFS(string) bool { return false }

func diskSpace(path string) (size, free int64, ok bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(path, &fs) != nil {
		return 0, 0, false
	}
	bs := int64(fs.Bsize)
	return int64(fs.Blocks) * bs, int64(fs.Bavail) * bs, true
}

func permHint() string {
	return L("Try running with sudo, or grant Full Disk Access to Terminal.",
		"Coba jalankan dengan sudo, atau beri Full Disk Access ke Terminal.")
}

func init() {
	macOnly := func([]string) int {
		fmt.Fprintln(os.Stderr, L("This command is Linux-only. On macOS, use the CleanBro app.",
			"Perintah ini hanya untuk Linux. Di macOS, gunakan aplikasi CleanBro."))
		return 2
	}
	register(&command{name: "clean", summary: "(Linux only) remove caches, logs and other junk", summID: "(khusus Linux) hapus cache, log, dan sampah lain", run: macOnly})
	register(&command{name: "pkgs", summary: "(Linux only) largest installed packages", summID: "(khusus Linux) paket terpasang terbesar", run: macOnly})
}

func mtimeOf(st *syscall.Stat_t) int64 { return st.Mtimespec.Sec }
