// cleanbro — fast parallel disk usage scanner and cleaner for macOS and Linux.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// version is set at build time: -ldflags "-X main.version=1.2.0".
var version = "dev"

type command struct {
	name    string
	summary string // English summary, Indonesian added via L()
	summID  string
	run     func(args []string) int
}

var commands = map[string]*command{}

func register(c *command) { commands[c.name] = c }

func init() {
	register(&command{name: "du", summary: "folder size tree (default)", summID: "tree ukuran folder (default)", run: runDU})
	register(&command{name: "large", summary: "list the largest files", summID: "daftar file terbesar", run: runLarge})
	register(&command{name: "stale", summary: "list big files not modified in a long time", summID: "file besar yang lama tidak diubah", run: runStale})
	register(&command{name: "dupes", summary: "find duplicate files (SHA-256)", summID: "cari file duplikat (SHA-256)", run: runDupes})
	register(&command{name: "version", summary: "print the version", summID: "tampilkan versi", run: func([]string) int {
		fmt.Println("cleanbro", version)
		return 0
	}})
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "help", "-h", "-help", "--help":
			usage()
			return
		case "--version", "-version", "-V":
			fmt.Println("cleanbro", version)
			return
		}
		if c, ok := commands[args[0]]; ok {
			os.Exit(c.run(args[1:]))
		}
	}
	// No subcommand: behave like the original `cleanbro [options] [path]`.
	os.Exit(runDU(args))
}

func usage() {
	w := os.Stderr
	fmt.Fprintf(w, "cleanbro %s\n\n", version)
	fmt.Fprintln(w, L("Usage:", "Pemakaian:"))
	fmt.Fprintln(w, "  cleanbro [du] [options] [path]")
	fmt.Fprintln(w, "  cleanbro <command> [options] [args]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, L("Commands:", "Perintah:"))
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c := commands[n]
		fmt.Fprintf(w, "  %-8s %s\n", n, L(c.summary, c.summID))
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, L("Run `cleanbro <command> -h` for the options of a command.",
		"Jalankan `cleanbro <perintah> -h` untuk opsi tiap perintah."))
}

// indonesian is true when the locale asks for Bahasa Indonesia.
var indonesian = func() bool {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return strings.HasPrefix(v, "id")
		}
	}
	return false
}()

// L picks the English or Indonesian string.
func L(en, id string) string {
	if indonesian {
		return id
	}
	return en
}

func human(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

// parseSize parses sizes like "100M", "1.5G", "512k", "4096" (binary units).
func parseSize(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "B"), "I")
	mult := int64(1)
	if n := len(s); n > 0 {
		if i := strings.IndexByte("KMGTP", s[n-1]); i >= 0 {
			mult = int64(1) << (10 * (i + 1))
			s = s[:n-1]
		}
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf(L("invalid size %q", "ukuran tidak valid %q"), s)
	}
	return int64(f * float64(mult)), nil
}

// sizeFlag is a flag.Value that accepts human sizes.
type sizeFlag int64

func (s *sizeFlag) String() string { return human(int64(*s)) }
func (s *sizeFlag) Set(v string) error {
	n, err := parseSize(v)
	*s = sizeFlag(n)
	return err
}

// parseArgs parses flags that may appear before or after positional
// arguments (`cleanbro large / -min 1G`) and returns the positionals.
func parseArgs(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		fs.Parse(args)
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func fatal(err error) int {
	fmt.Fprintln(os.Stderr, "error:", err)
	return 1
}
