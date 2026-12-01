package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

func init() {
	register(&command{name: "pkgs", summary: "largest installed packages and removable leftovers",
		summID: "paket terpasang terbesar dan sisa yang bisa dihapus", run: runPkgs})
}

type pkg struct {
	name, version string
	size          int64
}

func runPkgs(args []string) int {
	fs := flag.NewFlagSet("pkgs", flag.ExitOnError)
	limit := fs.Int("n", 30, L("number of packages to show (0 = all)", "jumlah paket yang ditampilkan (0 = semua)"))
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s cleanbro pkgs [%s]\n%s\n\n", L("Usage:", "Pemakaian:"), L("options", "opsi"),
			L("Lists installed deb/rpm packages by size, plus leftovers worth removing.",
				"Menampilkan paket deb/rpm terpasang menurut ukuran, plus sisa yang layak dihapus."))
		fs.PrintDefaults()
	}
	parseArgs(fs, args)

	var pkgs []pkg
	var err error
	var debian bool
	switch {
	case have("dpkg-query"):
		debian = true
		pkgs, err = dpkgPackages()
	case have("rpm"):
		pkgs, err = rpmPackages()
	default:
		return fatal(errors.New(L("neither dpkg nor rpm was found", "dpkg maupun rpm tidak ditemukan")))
	}
	if err != nil {
		return fatal(err)
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].size > pkgs[j].size })
	var total int64
	for _, p := range pkgs {
		total += p.size
	}
	fmt.Printf(L("\n📦 %d packages installed, %s total\n\n", "\n📦 %d paket terpasang, total %s\n\n"), len(pkgs), human(total))
	shown := pkgs
	if *limit > 0 && len(shown) > *limit {
		shown = shown[:*limit]
	}
	for _, p := range shown {
		fmt.Printf("%10s  %-40s %s\n", human(p.size), p.name, p.version)
	}
	if rest := len(pkgs) - len(shown); rest > 0 {
		fmt.Printf(L("%10s  … %d more (use -n 0 to show all)\n", "%10s  … %d lainnya (pakai -n 0 untuk semua)\n"), "", rest)
	}

	fmt.Println()
	if debian {
		debianHints(pkgs)
	} else {
		rpmHints(pkgs)
	}
	return 0
}

func dpkgPackages() ([]pkg, error) {
	out, err := exec.Command("dpkg-query", "-W", "-f=${db:Status-Abbrev}\t${Installed-Size}\t${Package}:${Architecture}\t${Version}\n").Output()
	if err != nil {
		return nil, fmt.Errorf("dpkg-query: %w", err)
	}
	var pkgs []pkg
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 || !strings.HasPrefix(f[0], "ii") {
			continue
		}
		kb, _ := strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64)
		name := strings.TrimSuffix(strings.TrimSuffix(f[2], ":all"), ":"+debArch())
		pkgs = append(pkgs, pkg{name, f[3], kb << 10})
	}
	return pkgs, nil
}

func rpmPackages() ([]pkg, error) {
	out, err := exec.Command("rpm", "-qa", "--qf", "%{SIZE}\t%{NAME}\t%{VERSION}-%{RELEASE}.%{ARCH}\n").Output()
	if err != nil {
		return nil, fmt.Errorf("rpm: %w", err)
	}
	var pkgs []pkg
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 3 || f[1] == "gpg-pubkey" {
			continue
		}
		b, _ := strconv.ParseInt(f[0], 10, 64)
		pkgs = append(pkgs, pkg{f[1], f[2], b})
	}
	return pkgs, nil
}

func debArch() string {
	out, err := exec.Command("dpkg", "--print-architecture").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runningKernel() string {
	var u syscall.Utsname
	if syscall.Uname(&u) != nil {
		return ""
	}
	b := make([]byte, 0, len(u.Release))
	for _, c := range u.Release {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}

func debianHints(pkgs []pkg) {
	// Removed packages whose config files are still around (dpkg state "rc").
	out, _ := exec.Command("dpkg-query", "-W", "-f=${db:Status-Abbrev} ${Package}\n").Output()
	var rc []string
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "rc" {
			rc = append(rc, f[1])
		}
	}
	if len(rc) > 0 {
		fmt.Printf(L("🗂  %d removed packages still have config files:\n", "🗂  %d paket yang sudah dihapus masih menyisakan file konfigurasi:\n"), len(rc))
		fmt.Printf("     sudo apt purge %s\n", strings.Join(rc, " "))
	}

	// What `apt autoremove` would remove (simulation works without root).
	out, _ = exec.Command("apt-get", "-s", "autoremove").Output()
	var auto []string
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "Remv" {
			auto = append(auto, f[1])
		}
	}
	if len(auto) > 0 {
		sizes := map[string]int64{}
		for _, p := range pkgs {
			sizes[p.name] = p.size
		}
		var sum int64
		for _, n := range auto {
			sum += sizes[n]
		}
		fmt.Printf(L("🧺 %d packages are no longer needed (%s):\n", "🧺 %d paket tidak lagi dibutuhkan (%s):\n"), len(auto), human(sum))
		fmt.Printf("     sudo apt autoremove --purge\n")
	}

	var kernels []string
	for _, p := range pkgs {
		if strings.HasPrefix(p.name, "linux-image-") && len(p.name) > 12 && p.name[12] >= '0' && p.name[12] <= '9' {
			kernels = append(kernels, p.name)
		}
	}
	kernelHint(kernels, "sudo apt autoremove --purge")
	if len(rc) == 0 && len(auto) == 0 && len(kernels) <= 2 {
		fmt.Println(L("✨ No leftover packages.", "✨ Tidak ada paket sisa."))
	}
}

func rpmHints(pkgs []pkg) {
	var kernels []string
	for _, p := range pkgs {
		if p.name == "kernel-core" || (p.name == "kernel" && !hasPkg(pkgs, "kernel-core")) {
			kernels = append(kernels, p.name+"-"+p.version)
		}
	}
	pm := "dnf"
	if !have("dnf") {
		pm = "yum"
		if have("zypper") {
			pm = "zypper"
		}
	}
	if pm == "zypper" {
		fmt.Println(L("🧺 Unneeded packages: sudo zypper packages --unneeded", "🧺 Paket yang tidak dibutuhkan: sudo zypper packages --unneeded"))
		kernelHint(kernels, "sudo zypper purge-kernels")
		return
	}
	fmt.Printf(L("🧺 Remove packages that are no longer needed: sudo %s autoremove\n",
		"🧺 Hapus paket yang tidak lagi dibutuhkan: sudo %s autoremove\n"), pm)
	kernelHint(kernels, "sudo "+pm+" remove --oldinstallonly")
}

func hasPkg(pkgs []pkg, name string) bool {
	for _, p := range pkgs {
		if p.name == name {
			return true
		}
	}
	return false
}

func kernelHint(kernels []string, cmd string) {
	if len(kernels) <= 2 {
		return
	}
	fmt.Printf(L("🐧 %d kernels installed (running %s). Keep two, remove the rest:\n",
		"🐧 %d kernel terpasang (yang berjalan %s). Simpan dua, hapus sisanya:\n"), len(kernels), runningKernel())
	fmt.Printf("     %s\n", cmd)
}
