package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"sync"
	"syscall"
	"time"
)

type findOpts struct {
	fs      *flag.FlagSet
	min     sizeFlag
	limit   *int
	oneFS   *bool
	workers *int
	args    []string
}

func newFindFlags(name string, defMin int64, defLimit int, usage, example string) *findOpts {
	o := &findOpts{fs: flag.NewFlagSet(name, flag.ExitOnError), min: sizeFlag(defMin)}
	o.fs.Var(&o.min, "min", L("minimum file `size` (e.g. 500M, 1G)", "`ukuran` file minimum (mis. 500M, 1G)"))
	o.limit = o.fs.Int("n", defLimit, L("number of results (0 = all)", "jumlah hasil (0 = semua)"))
	o.oneFS = o.fs.Bool("x", false, L("don't cross into other filesystems", "jangan menyeberang ke filesystem lain"))
	o.workers = o.fs.Int("j", runtime.NumCPU()*4, L("parallel goroutines", "jumlah goroutine paralel"))
	o.fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s cleanbro %s [%s] [path]   (default path: ~)\n%s\n\n",
			L("Usage:", "Pemakaian:"), name, L("options", "opsi"), usage)
		o.fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\n%s\n  %s\n", L("Example:", "Contoh:"), example)
	}
	return o
}

func (o *findOpts) parse(args []string) { o.args = parseArgs(o.fs, args) }

func (o *findOpts) scan(onFile func(p string, st *syscall.Stat_t)) (*scanner, string, time.Duration, error) {
	root := rootArg(o.args)
	s, err := newScanner(root, *o.oneFS, *o.workers)
	if err != nil {
		return nil, root, 0, err
	}
	s.onFile = onFile
	start := time.Now()
	stop := s.progress()
	s.run(root, nil)
	stop()
	return s, root, time.Since(start), nil
}

func printFiles(list []fileEntry) {
	for _, f := range list {
		fmt.Printf("%10s  %s  %s\n", human(f.size), time.Unix(f.mtime, 0).Format("2006-01-02"), f.path)
	}
}

func runLarge(args []string) int {
	o := newFindFlags("large", 100<<20, 30,
		L("Lists the largest files.", "Menampilkan file terbesar."), "cleanbro large -min 1G /")
	o.parse(args)
	min := int64(o.min)
	top := &topN{n: *o.limit}
	if top.n <= 0 {
		top.n = int(^uint(0) >> 1)
	}
	s, root, el, err := o.scan(func(p string, st *syscall.Stat_t) {
		if sz := st.Blocks * 512; sz >= min {
			top.add(fileEntry{path: p, size: sz, mtime: mtimeOf(st)})
		}
	})
	if err != nil {
		return fatal(err)
	}
	list := top.sorted()
	fmt.Printf(L("\n📄 %d files ≥ %s in %s  (%.2fs)\n\n", "\n📄 %d file ≥ %s di %s  (%.2fs)\n\n"),
		len(list), human(min), root, el.Seconds())
	printFiles(list)
	s.warnErrors()
	return 0
}

func runStale(args []string) int {
	o := newFindFlags("stale", 10<<20, 30,
		L("Lists big files that haven't been modified in a long time.",
			"Menampilkan file besar yang sudah lama tidak diubah."), "cleanbro stale -days 730 -min 50M ~")
	days := o.fs.Int("days", 365, L("not modified for at least this many days", "tidak diubah minimal sekian hari"))
	o.parse(args)
	min := int64(o.min)
	cutoff := time.Now().AddDate(0, 0, -*days).Unix()
	top := &topN{n: *o.limit}
	if top.n <= 0 {
		top.n = int(^uint(0) >> 1)
	}
	var mu sync.Mutex
	var count, total int64
	s, root, el, err := o.scan(func(p string, st *syscall.Stat_t) {
		sz, mt := st.Blocks*512, mtimeOf(st)
		if sz >= min && mt < cutoff {
			top.add(fileEntry{path: p, size: sz, mtime: mt})
			mu.Lock()
			count++
			total += sz
			mu.Unlock()
		}
	})
	if err != nil {
		return fatal(err)
	}
	fmt.Printf(L("\n🕰  %d files ≥ %s not modified in %d days in %s, %s total  (%.2fs)\n\n",
		"\n🕰  %d file ≥ %s tidak diubah %d hari di %s, total %s  (%.2fs)\n\n"),
		count, human(min), *days, root, human(total), el.Seconds())
	printFiles(top.sorted())
	s.warnErrors()
	return 0
}

type dupFile struct {
	path  string
	size  int64 // logical size
	mtime int64
}

func runDupes(args []string) int {
	o := newFindFlags("dupes", 1<<20, 20,
		L("Finds duplicate files: same size, then same SHA-256. Hard links aren't duplicates.",
			"Mencari file duplikat: ukuran sama, lalu SHA-256 sama. Hard link tidak dihitung duplikat."),
		"cleanbro dupes -min 10M ~/Downloads")
	o.parse(args)
	min := int64(o.min)

	var mu sync.Mutex
	bySize := map[int64][]dupFile{}
	s, root, el, err := o.scan(func(p string, st *syscall.Stat_t) {
		if st.Size >= min && st.Size > 0 {
			mu.Lock()
			bySize[st.Size] = append(bySize[st.Size], dupFile{p, st.Size, mtimeOf(st)})
			mu.Unlock()
		}
	})
	if err != nil {
		return fatal(err)
	}

	var candidates [][]dupFile
	for _, g := range bySize {
		if len(g) > 1 {
			candidates = append(candidates, g)
		}
	}
	// Pass 2: first 64 KiB, pass 3: full SHA-256 (only where pass 2 still matches).
	groups := refine(candidates, 64<<10, *o.workers)
	groups = refine(groups, -1, *o.workers)

	sort.Slice(groups, func(i, j int) bool { return wasted(groups[i]) > wasted(groups[j]) })
	var totalWaste int64
	for _, g := range groups {
		totalWaste += wasted(g)
	}
	fmt.Printf(L("\n👯 %d duplicate groups ≥ %s in %s, %s reclaimable  (%.2fs)\n",
		"\n👯 %d grup duplikat ≥ %s di %s, %s bisa dihemat  (%.2fs)\n"),
		len(groups), human(min), root, human(totalWaste), el.Seconds())
	shown := groups
	if *o.limit > 0 && len(shown) > *o.limit {
		shown = shown[:*o.limit]
	}
	for _, g := range shown {
		sort.Slice(g, func(i, j int) bool { return g[i].mtime < g[j].mtime })
		fmt.Printf(L("\n%s × %d  (%s reclaimable)\n", "\n%s × %d  (%s bisa dihemat)\n"),
			human(g[0].size), len(g), human(wasted(g)))
		for _, f := range g {
			fmt.Printf("  %s  %s\n", time.Unix(f.mtime, 0).Format("2006-01-02"), f.path)
		}
	}
	if rest := len(groups) - len(shown); rest > 0 {
		fmt.Printf(L("\n… %d more groups (use -n 0 to show all)\n", "\n… %d grup lainnya (pakai -n 0 untuk semua)\n"), rest)
	}
	s.warnErrors()
	return 0
}

func wasted(g []dupFile) int64 { return g[0].size * int64(len(g)-1) }

// refine splits each group by a hash of the first n bytes (n < 0: whole file)
// and keeps only sub-groups that still have more than one file.
func refine(groups [][]dupFile, n int64, workers int) [][]dupFile {
	type job struct{ g, i int }
	sums := make([][][]byte, len(groups))
	jobs := make(chan job)
	var wg sync.WaitGroup
	if workers > 16 {
		workers = 16 // disk-bound: more readers just thrash
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				sums[j.g][j.i] = hashFile(groups[j.g][j.i].path, n)
			}
		}()
	}
	for gi, g := range groups {
		sums[gi] = make([][]byte, len(g))
		for i := range g {
			jobs <- job{gi, i}
		}
	}
	close(jobs)
	wg.Wait()

	var out [][]dupFile
	for gi, g := range groups {
		byHash := map[string][]dupFile{}
		var order []string
		for i, f := range g {
			if sums[gi][i] == nil {
				continue // unreadable
			}
			k := string(sums[gi][i])
			if _, ok := byHash[k]; !ok {
				order = append(order, k)
			}
			byHash[k] = append(byHash[k], f)
		}
		for _, k := range order {
			if len(byHash[k]) > 1 {
				out = append(out, byHash[k])
			}
		}
	}
	return out
}

func hashFile(path string, n int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	h := sha256.New()
	var r io.Reader = f
	if n >= 0 {
		r = io.LimitReader(f, n)
	}
	if _, err := io.Copy(h, r); err != nil {
		return nil
	}
	return h.Sum(nil)
}
