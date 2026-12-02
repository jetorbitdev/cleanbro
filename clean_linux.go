package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
)

func init() {
	register(&command{name: "clean", summary: "remove caches, old logs, package caches and other junk",
		summID: "hapus cache, log lama, cache paket, dan sampah lain", run: runClean})
}

type cleanItem struct {
	path string
	size int64
}

type cleanCtx struct {
	home        string
	uid         int // owner of home; files in /tmp are filtered by it when not root
	root        bool
	tmpDays     int
	journalKeep int64
}

type category struct {
	id      string
	en, idn string // description in English / Indonesian
	system  bool   // needs root
	scan    func(c *cleanCtx) []cleanItem
	// clean frees the scanned items and returns an error per failure.
	// nil means: remove each item's path.
	clean func(c *cleanCtx, items []cleanItem) []error
}

func runClean(args []string) int {
	fs := flag.NewFlagSet("clean", flag.ExitOnError)
	yes := fs.Bool("y", false, L("clean without asking", "bersihkan tanpa bertanya"))
	dry := fs.Bool("n", false, L("dry run: only show what would be removed", "uji coba: hanya tampilkan yang akan dihapus"))
	verbose := fs.Bool("v", false, L("list every item", "tampilkan setiap item"))
	tmpDays := fs.Int("tmp-days", 10, L("tmp: only files untouched for this many `days`", "tmp: hanya file yang tidak disentuh sekian `hari`"))
	keep := sizeFlag(100 << 20)
	fs.Var(&keep, "journal-keep", L("journal: `size` to keep", "journal: `ukuran` yang dipertahankan"))
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s cleanbro clean [%s] [category...]\n\n", L("Usage:", "Pemakaian:"), L("options", "opsi"))
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\n%s\n", L("Categories (default: all):", "Kategori (default: semua):"))
		for _, c := range allCategories() {
			tag := ""
			if c.system {
				tag = " [sudo]"
			}
			fmt.Fprintf(os.Stderr, "  %-9s %s%s\n", c.id, L(c.en, c.idn), tag)
		}
		fmt.Fprintf(os.Stderr, "\n%s\n  cleanbro clean -n\n  cleanbro clean cache trash\n  sudo cleanbro clean -y\n",
			L("Examples:", "Contoh:"))
	}
	pos := parseArgs(fs, args)

	ctx, err := newCleanCtx()
	if err != nil {
		return fatal(err)
	}
	ctx.tmpDays, ctx.journalKeep = *tmpDays, int64(keep)

	selected, err := selectCategories(pos)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		fs.Usage()
		return 2
	}

	who := ctx.home
	if ctx.root {
		who += ", root"
	}
	fmt.Printf("\n🧹 %s  (%s)\n\n", L("Cleanup", "Pembersihan"), who)

	type result struct {
		cat   *category
		items []cleanItem
		size  int64
	}
	var results []result
	var needRoot []string
	var total int64
	tty := isTTY(os.Stderr)
	for _, c := range selected {
		if c.system && !ctx.root {
			needRoot = append(needRoot, c.id)
			continue
		}
		if tty {
			fmt.Fprintf(os.Stderr, "\r\033[K%s %s…", L("scanning", "memindai"), c.id)
		}
		items := c.scan(ctx)
		if tty {
			fmt.Fprint(os.Stderr, "\r\033[K")
		}
		var size int64
		for _, it := range items {
			size += it.size
		}
		sort.Slice(items, func(i, j int) bool { return items[i].size > items[j].size })
		results = append(results, result{c, items, size})
		total += size
	}

	var empty []string
	for _, r := range results {
		if r.size == 0 && !*verbose {
			empty = append(empty, r.cat.id)
			continue
		}
		fmt.Printf("  %-9s %10s  %s\n", r.cat.id, human(r.size), L(r.cat.en, r.cat.idn))
		limit := 5
		if *verbose {
			limit = len(r.items)
		}
		for i, it := range r.items {
			if i == limit {
				fmt.Printf("  %-9s %10s    … %d %s\n", "", "", len(r.items)-limit, L("more", "lainnya"))
				break
			}
			if it.size > 0 || *verbose {
				fmt.Printf("  %-9s %10s    %s\n", "", human(it.size), it.path)
			}
		}
	}
	if len(empty) > 0 {
		fmt.Printf("  %-9s %10s  %s\n", "", "0 B", strings.Join(empty, ", "))
	}
	fmt.Printf("  %s\n  %-9s %10s\n", strings.Repeat("─", 22), "total", human(total))
	if len(needRoot) > 0 {
		fmt.Printf(L("\n🔑 Run with sudo to also clean: %s\n", "\n🔑 Jalankan dengan sudo untuk juga membersihkan: %s\n"),
			strings.Join(needRoot, ", "))
	}

	if total == 0 {
		fmt.Println(L("\n✨ Nothing to clean.", "\n✨ Tidak ada yang perlu dibersihkan."))
		return 0
	}
	if *dry {
		return 0
	}
	if !*yes {
		if !isTTY(os.Stdin) {
			fmt.Println(L("\nRun with -y to clean.", "\nJalankan dengan -y untuk membersihkan."))
			return 0
		}
		fmt.Printf(L("\nRemove %s permanently? [y/N] ", "\nHapus %s secara permanen? [y/N] "), human(total))
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" && a != "ya" {
			fmt.Println(L("Cancelled.", "Dibatalkan."))
			return 0
		}
	}

	fmt.Println()
	var freedTotal int64
	failed := 0
	for _, r := range results {
		if r.size == 0 {
			continue
		}
		before := r.size
		var errs []error
		if r.cat.clean != nil {
			errs = r.cat.clean(ctx, r.items)
		} else {
			for _, it := range r.items {
				if err := removeAll(it.path); err != nil {
					errs = append(errs, err)
				}
			}
		}
		// Measure what's left instead of trusting the estimate.
		var after int64
		for _, it := range r.cat.scan(ctx) {
			after += it.size
		}
		freed := max(before-after, 0)
		freedTotal += freed
		mark := "✅"
		if len(errs) > 0 {
			mark = "⚠️ "
			failed += len(errs)
		}
		fmt.Printf("  %s %-9s %10s %s\n", mark, r.cat.id, human(freed), L("freed", "dibebaskan"))
		for i, err := range errs {
			if i == 3 && !*verbose {
				fmt.Printf("       … %d %s\n", len(errs)-3, L("more errors (-v to show)", "error lainnya (-v untuk melihat)"))
				break
			}
			fmt.Printf("       %v\n", err)
		}
	}
	fmt.Printf(L("\n✨ Freed %s.\n", "\n✨ %s dibebaskan.\n"), human(freedTotal))
	if failed > 0 {
		return 1
	}
	return 0
}

func newCleanCtx() (*cleanCtx, error) {
	c := &cleanCtx{root: os.Geteuid() == 0, uid: os.Getuid()}
	c.home, _ = os.UserHomeDir()
	// Under sudo, clean the invoking user's home, not /root.
	if c.root {
		if name := os.Getenv("SUDO_USER"); name != "" && name != "root" {
			if u, err := user.Lookup(name); err == nil {
				c.home = u.HomeDir
				fmt.Sscan(u.Uid, &c.uid)
			}
		}
	}
	if c.home == "" || c.home == "/" {
		return nil, errors.New(L("can't determine the home folder", "folder home tidak diketahui"))
	}
	return c, nil
}

func allCategories() []*category {
	return []*category{
		{id: "cache", en: "App caches (~/.cache)", idn: "Cache aplikasi (~/.cache)", scan: scanUserCache},
		{id: "trash", en: "Trash", idn: "Tempat Sampah", scan: scanTrash},
		{id: "dev", en: "Developer caches (npm, Gradle, Cargo, Yarn, Bun)", idn: "Cache developer (npm, Gradle, Cargo, Yarn, Bun)", scan: scanDev},
		{id: "tmp", en: "Old files in /tmp and /var/tmp", idn: "File lama di /tmp dan /var/tmp", scan: scanTmp},
		{id: "pkgcache", en: "Package manager cache (apt, dnf, yum, zypper)", idn: "Cache package manager (apt, dnf, yum, zypper)", system: true, scan: scanPkgCache, clean: cleanPkgCache},
		{id: "journal", en: "systemd journal above the size to keep", idn: "Journal systemd di atas ukuran yang dipertahankan", system: true, scan: scanJournal, clean: cleanJournal},
		{id: "logs", en: "Rotated and compressed logs in /var/log", idn: "Log rotasi dan terkompresi di /var/log", system: true, scan: scanLogs},
		{id: "crash", en: "Crash reports and core dumps", idn: "Laporan crash dan core dump", system: true, scan: scanCrash},
		{id: "snap", en: "Disabled old snap revisions", idn: "Revisi snap lama yang nonaktif", system: true, scan: scanSnap, clean: cleanSnap},
	}
}

func selectCategories(names []string) ([]*category, error) {
	all := allCategories()
	if len(names) == 0 {
		return all, nil
	}
	byID := map[string]*category{}
	for _, c := range all {
		byID[c.id] = c
	}
	var out []*category
	seen := map[string]bool{}
	for _, n := range names {
		c, ok := byID[n]
		if !ok {
			return nil, fmt.Errorf(L("unknown category %q", "kategori %q tidak dikenal"), n)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, c)
		}
	}
	return out, nil
}

// --- measuring and removing ---------------------------------------------------

// pathSize returns the allocated size of a file or directory tree
// (staying on its filesystem).
func pathSize(p string) int64 {
	var st syscall.Stat_t
	if syscall.Lstat(p, &st) != nil {
		return 0
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return st.Blocks * 512
	}
	s, err := newScanner(p, true, runtime.NumCPU()*2)
	if err != nil {
		return 0
	}
	total, _ := s.run(p, nil)
	return total + st.Blocks*512
}

// children lists dir's entries as items with their sizes.
func children(dir string) []cleanItem {
	names, err := readNames(dir)
	if err != nil {
		return nil
	}
	items := make([]cleanItem, 0, len(names))
	for _, n := range names {
		p := filepath.Join(dir, n)
		items = append(items, cleanItem{p, pathSize(p)})
	}
	return items
}

func readNames(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}

// removeAll deletes path like os.RemoveAll, but never follows symlinks,
// never descends into another filesystem (bind mounts, network shares),
// and makes read-only directories writable so their contents can go.
func removeAll(path string) error {
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil
		}
		return &os.PathError{Op: "lstat", Path: path, Err: err}
	}
	return removeOnDev(path, uint64(st.Dev), &st)
}

func removeOnDev(p string, dev uint64, st *syscall.Stat_t) error {
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return ignoreMissing(os.Remove(p))
	}
	if uint64(st.Dev) != dev {
		return fmt.Errorf(L("%s: another filesystem is mounted here, skipped", "%s: filesystem lain di-mount di sini, dilewati"), p)
	}
	if st.Mode&0o700 != 0o700 {
		_ = os.Chmod(p, os.FileMode(st.Mode&0o7777|0o700))
	}
	names, err := readNames(p)
	if err != nil && len(names) == 0 && !errors.Is(err, syscall.ENOENT) {
		return err
	}
	var first error
	for _, n := range names {
		c := p + "/" + n
		var cst syscall.Stat_t
		if err := syscall.Lstat(c, &cst); err != nil {
			continue
		}
		if err := removeOnDev(c, dev, &cst); err != nil && first == nil {
			first = err
		}
	}
	if first != nil {
		return first
	}
	return ignoreMissing(os.Remove(p))
}

func ignoreMissing(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}
		return fmt.Errorf("%s %s: %v %s", name, strings.Join(args, " "), err, msg)
	}
	return nil
}

// --- user categories ----------------------------------------------------------

func scanUserCache(c *cleanCtx) []cleanItem {
	return children(filepath.Join(c.home, ".cache"))
}

func scanTrash(c *cleanCtx) []cleanItem {
	var items []cleanItem
	for _, sub := range []string{"files", "info", "expunged"} {
		items = append(items, children(filepath.Join(c.home, ".local/share/Trash", sub))...)
	}
	return items
}

var devCaches = []string{
	".npm/_cacache",
	".gradle/caches",
	".cargo/registry/cache",
	".yarn/berry/cache",
	".bun/install/cache",
}

func scanDev(c *cleanCtx) []cleanItem {
	var items []cleanItem
	for _, rel := range devCaches {
		p := filepath.Join(c.home, rel)
		if exists(p) {
			items = append(items, cleanItem{p, pathSize(p)})
		}
	}
	return items
}

// Entries in /tmp that belong to running sessions and services.
var tmpKeep = regexp.MustCompile(`^(\..*|systemd-private-.*|snap-private-tmp|tmux-.*|ssh-.*|krb5cc.*|pulse-.*|vscode-.*)$`)

func scanTmp(c *cleanCtx) []cleanItem {
	cutoff := time.Now().AddDate(0, 0, -c.tmpDays).Unix()
	var items []cleanItem
	for _, dir := range []string{"/tmp", "/var/tmp"} {
		var rootSt syscall.Stat_t
		if syscall.Stat(dir, &rootSt) != nil {
			continue
		}
		names, _ := readNames(dir)
		for _, n := range names {
			if tmpKeep.MatchString(n) {
				continue
			}
			walkOld(dir+"/"+n, uint64(rootSt.Dev), cutoff, c, &items)
		}
	}
	return items
}

// walkOld collects regular files under p that weren't modified or read since cutoff.
func walkOld(p string, dev uint64, cutoff int64, c *cleanCtx, items *[]cleanItem) {
	var st syscall.Stat_t
	if syscall.Lstat(p, &st) != nil || uint64(st.Dev) != dev {
		return
	}
	switch st.Mode & syscall.S_IFMT {
	case syscall.S_IFDIR:
		names, _ := readNames(p)
		for _, n := range names {
			walkOld(p+"/"+n, dev, cutoff, c, items)
		}
	case syscall.S_IFREG:
		if !c.root && int(st.Uid) != c.uid {
			return
		}
		if st.Mtim.Sec < cutoff && st.Atim.Sec < cutoff && st.Ctim.Sec < cutoff {
			*items = append(*items, cleanItem{p, st.Blocks * 512})
		}
	}
}

// --- system categories --------------------------------------------------------

type pkgManager struct {
	name  string
	cache []string // globs measured as the cache
	clean [][]string
}

func detectPkgManagers() []pkgManager {
	var pms []pkgManager
	if have("apt-get") {
		pms = append(pms, pkgManager{"apt",
			[]string{"/var/cache/apt/archives/*.deb", "/var/cache/apt/archives/partial/*", "/var/cache/apt/*.bin"},
			[][]string{{"apt-get", "clean"}}})
	}
	switch {
	case have("dnf"):
		pms = append(pms, pkgManager{"dnf", []string{"/var/cache/dnf/*", "/var/cache/libdnf5/*"},
			[][]string{{"dnf", "clean", "all"}}})
	case have("yum"):
		pms = append(pms, pkgManager{"yum", []string{"/var/cache/yum/*"}, [][]string{{"yum", "clean", "all"}}})
	}
	if have("zypper") {
		pms = append(pms, pkgManager{"zypper", []string{"/var/cache/zypp/packages/*", "/var/cache/zypp/raw/*", "/var/cache/zypp/solv/*"},
			[][]string{{"zypper", "--non-interactive", "clean", "--all"}}})
	}
	return pms
}

func have(cmd string) bool {
	_, err := exec.LookPath(cmd)
	return err == nil
}

func scanPkgCache(*cleanCtx) []cleanItem {
	var items []cleanItem
	for _, pm := range detectPkgManagers() {
		for _, g := range pm.cache {
			matches, _ := filepath.Glob(g)
			for _, m := range matches {
				if base := filepath.Base(m); base == "lock" || base == "partial" {
					continue
				}
				items = append(items, cleanItem{m, pathSize(m)})
			}
		}
	}
	return items
}

func cleanPkgCache(*cleanCtx, []cleanItem) []error {
	var errs []error
	for _, pm := range detectPkgManagers() {
		for _, args := range pm.clean {
			if err := run(args[0], args[1:]...); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errs
}

var journalDirs = []string{"/var/log/journal", "/run/log/journal"}

func scanJournal(c *cleanCtx) []cleanItem {
	if !have("journalctl") {
		return nil
	}
	var used int64
	var where []string
	for _, d := range journalDirs {
		if exists(d) {
			used += pathSize(d)
			where = append(where, d)
		}
	}
	if used <= c.journalKeep {
		return nil
	}
	label := fmt.Sprintf("%s (%s %s, %s %s)", strings.Join(where, ", "),
		human(used), L("used", "terpakai"), L("keeping", "menyisakan"), human(c.journalKeep))
	return []cleanItem{{label, used - c.journalKeep}}
}

func cleanJournal(c *cleanCtx, _ []cleanItem) []error {
	if err := run("journalctl", fmt.Sprintf("--vacuum-size=%dK", c.journalKeep>>10)); err != nil {
		return []error{err}
	}
	return nil
}

// Rotated logs: syslog.1, syslog.2.gz, messages-20261101, secure-20261101.gz, Xorg.0.log.old
var rotatedLog = regexp.MustCompile(`(\.[0-9]+|-[0-9]{8}(-[0-9]{2,10})?)(\.(gz|xz|bz2|zst|lz4))?$|\.(gz|xz|bz2|zst|lz4|old)$`)

func scanLogs(*cleanCtx) []cleanItem {
	var items []cleanItem
	var walk func(dir string)
	walk = func(dir string) {
		names, _ := readNames(dir)
		for _, n := range names {
			p := dir + "/" + n
			var st syscall.Stat_t
			if syscall.Lstat(p, &st) != nil {
				continue
			}
			switch st.Mode & syscall.S_IFMT {
			case syscall.S_IFDIR:
				if p != "/var/log/journal" {
					walk(p)
				}
			case syscall.S_IFREG:
				if rotatedLog.MatchString(n) {
					items = append(items, cleanItem{p, st.Blocks * 512})
				}
			}
		}
	}
	walk("/var/log")
	return items
}

func scanCrash(*cleanCtx) []cleanItem {
	var items []cleanItem
	items = append(items, children("/var/crash")...)
	items = append(items, children("/var/lib/systemd/coredump")...)
	// ABRT (RHEL/Fedora) keeps one directory per problem.
	for _, it := range children("/var/spool/abrt") {
		if fi, err := os.Lstat(it.path); err == nil && fi.IsDir() {
			items = append(items, it)
		}
	}
	return items
}

type snapRev struct{ name, rev string }

func disabledSnaps() []snapRev {
	if !have("snap") {
		return nil
	}
	out, err := exec.Command("snap", "list", "--all").Output()
	if err != nil {
		return nil
	}
	var revs []snapRev
	for i, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 4 {
			continue
		}
		if strings.Contains(f[len(f)-1], "disabled") {
			revs = append(revs, snapRev{f[0], f[2]})
		}
	}
	return revs
}

func scanSnap(*cleanCtx) []cleanItem {
	var items []cleanItem
	for _, r := range disabledSnaps() {
		p := fmt.Sprintf("/var/lib/snapd/snaps/%s_%s.snap", r.name, r.rev)
		items = append(items, cleanItem{p, pathSize(p)})
	}
	return items
}

func cleanSnap(*cleanCtx, []cleanItem) []error {
	var errs []error
	for _, r := range disabledSnaps() {
		if err := run("snap", "remove", r.name, "--revision="+r.rev); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}
