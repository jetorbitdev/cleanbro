package main

import (
	"container/heap"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type node struct {
	name     string
	size     int64 // allocated bytes (like du)
	files    int64
	children []*node
	mu       sync.Mutex
}

type fileEntry struct {
	path  string
	size  int64
	mtime int64
}

// min-heap for top-N largest files
type fileHeap []fileEntry

func (h fileHeap) Len() int            { return len(h) }
func (h fileHeap) Less(i, j int) bool  { return h[i].size < h[j].size }
func (h fileHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *fileHeap) Push(x interface{}) { *h = append(*h, x.(fileEntry)) }
func (h *fileHeap) Pop() interface{} {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// topN keeps the N largest entries seen so far.
type topN struct {
	n  int
	mu sync.Mutex
	h  fileHeap
}

func (t *topN) add(e fileEntry) {
	if t.n <= 0 {
		return
	}
	t.mu.Lock()
	if len(t.h) < t.n {
		heap.Push(&t.h, e)
	} else if e.size > t.h[0].size {
		t.h[0] = e
		heap.Fix(&t.h, 0)
	}
	t.mu.Unlock()
}

// sorted returns the entries, largest first.
func (t *topN) sorted() []fileEntry {
	out := append([]fileEntry(nil), t.h...)
	sort.Slice(out, func(i, j int) bool { return out[i].size > out[j].size })
	return out
}

// scanner walks a tree in parallel. Directories are reported through the
// optional tree (up to maxDepth); regular files through onFile.
type scanner struct {
	maxDepth  int
	oneFS     bool
	rootDev   uint64
	sem       chan struct{}
	skip      map[string]bool
	onFile    func(path string, st *syscall.Stat_t)
	errCount  atomic.Int64
	fileCount atomic.Int64
	dirCount  atomic.Int64
	inodes    sync.Map // hardlink dedupe
}

func newScanner(root string, oneFS bool, workers int) (*scanner, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(root, &st); err != nil {
		return nil, &os.PathError{Op: "stat", Path: root, Err: err}
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil, fmt.Errorf(L("%s is not a directory", "%s bukan folder"), root)
	}
	if workers < 1 {
		workers = 1
	}
	s := &scanner{
		oneFS:   oneFS,
		rootDev: uint64(st.Dev),
		sem:     make(chan struct{}, workers),
		skip:    map[string]bool{},
	}
	for _, p := range defaultSkips {
		s.skip[p] = true
	}
	delete(s.skip, root)
	return s, nil
}

// run scans root and returns its total allocated size and file count.
func (s *scanner) run(root string, keep *node) (int64, int64) {
	return s.scan(root, s.rootDev, 0, keep)
}

// scan returns total allocated size and file count of dir.
// If keep is non-nil, child nodes are recorded (up to maxDepth).
func (s *scanner) scan(dir string, dev uint64, depth int, keep *node) (int64, int64) {
	s.dirCount.Add(1)
	f, err := os.Open(dir)
	if err != nil {
		s.errCount.Add(1)
		return 0, 0
	}
	names, err := f.Readdirnames(-1)
	f.Close()
	if err != nil && len(names) == 0 {
		s.errCount.Add(1)
		return 0, 0
	}

	var total, files int64
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, name := range names {
		p := dir + "/" + name
		if dir == "/" {
			p = "/" + name
		}
		var st syscall.Stat_t
		if err := syscall.Lstat(p, &st); err != nil {
			s.errCount.Add(1)
			continue
		}
		sz := st.Blocks * 512

		if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
			childDev := uint64(st.Dev)
			if s.skip[p] {
				continue
			}
			if childDev != dev { // mount point
				if s.oneFS || isPseudoFS(p) {
					continue
				}
			}
			var child *node
			if keep != nil && depth < s.maxDepth {
				child = &node{name: name}
				keep.mu.Lock()
				keep.children = append(keep.children, child)
				keep.mu.Unlock()
			}
			work := func() {
				sub, subFiles := s.scan(p, childDev, depth+1, child)
				sub += sz
				if child != nil {
					child.size, child.files = sub, subFiles
				}
				mu.Lock()
				total += sub
				files += subFiles
				mu.Unlock()
			}
			select {
			case s.sem <- struct{}{}:
				wg.Add(1)
				go func() {
					defer wg.Done()
					work()
					<-s.sem
				}()
			default:
				work()
			}
			continue
		}

		// hardlink dedupe
		if st.Nlink > 1 && st.Mode&syscall.S_IFMT == syscall.S_IFREG {
			key := [2]uint64{uint64(st.Dev), uint64(st.Ino)}
			if _, dup := s.inodes.LoadOrStore(key, struct{}{}); dup {
				continue
			}
		}
		s.fileCount.Add(1)
		mu.Lock()
		total += sz
		files++
		mu.Unlock()
		if s.onFile != nil && st.Mode&syscall.S_IFMT == syscall.S_IFREG {
			s.onFile(p, &st)
		}
	}
	wg.Wait()
	return total, files
}

// progress prints a live counter on stderr until the returned func is called.
func (s *scanner) progress() (stop func()) {
	if !isTTY(os.Stderr) {
		return func() {}
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		t := time.NewTicker(200 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				fmt.Fprint(os.Stderr, "\r\033[K")
				return
			case <-t.C:
				fmt.Fprintf(os.Stderr, "\r\033[K%s %d folder, %d file", L("scanning…", "memindai…"),
					s.dirCount.Load(), s.fileCount.Load())
			}
		}
	}()
	return func() { close(done); <-finished }
}

func (s *scanner) warnErrors() {
	if e := s.errCount.Load(); e > 0 {
		fmt.Printf(L("⚠️  %d items couldn't be read (permission denied). %s\n",
			"⚠️  %d item tidak bisa dibaca (izin ditolak). %s\n"), e, permHint())
	}
}

func bar(frac float64, width int) string {
	n := int(frac*float64(width) + 0.5)
	if n > width {
		n = width
	}
	return strings.Repeat("█", n) + strings.Repeat("░", width-n)
}

func printTree(n *node, parentSize int64, indent string, depth, maxDepth, limit int) {
	sort.Slice(n.children, func(i, j int) bool { return n.children[i].size > n.children[j].size })
	shown := n.children
	if limit > 0 && len(shown) > limit {
		shown = shown[:limit]
	}
	for _, c := range shown {
		frac := 0.0
		if parentSize > 0 {
			frac = float64(c.size) / float64(parentSize)
		}
		fmt.Printf("%10s  %s %5.1f%%  %s%s/\n", human(c.size), bar(frac, 20), frac*100, indent, c.name)
		if depth+1 < maxDepth {
			printTree(c, c.size, indent+"  ", depth+1, maxDepth, limit)
		}
	}
	if rest := len(n.children) - len(shown); rest > 0 {
		var restSize int64
		for _, c := range n.children[len(shown):] {
			restSize += c.size
		}
		fmt.Printf("%10s  %s         %s… %d %s\n", human(restSize), strings.Repeat(" ", 20), indent, rest,
			L("more folders", "folder lainnya"))
	}
}

// rootArg returns the absolute path from the first positional arg, or ~.
func rootArg(args []string) string {
	root := ""
	if len(args) > 0 {
		root = args[0]
	}
	if root == "" {
		root, _ = os.UserHomeDir()
	}
	if strings.HasPrefix(root, "~/") {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, root[2:])
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return root
	}
	return abs
}

func runDU(args []string) int {
	fs := flag.NewFlagSet("du", flag.ExitOnError)
	depth := fs.Int("d", 1, L("tree depth to display", "kedalaman tree yang ditampilkan"))
	limit := fs.Int("n", 20, L("top folders per level (0 = all)", "jumlah folder teratas per level (0 = semua)"))
	top := fs.Int("f", 15, L("show the N largest files (0 = off)", "tampilkan N file terbesar (0 = mati)"))
	oneFS := fs.Bool("x", false, L("don't cross into other filesystems", "jangan menyeberang ke filesystem/volume lain"))
	workers := fs.Int("j", runtime.NumCPU()*4, L("parallel goroutines", "jumlah goroutine paralel"))
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s cleanbro [du] [%s] [path]   (default path: ~)\n\n", L("Usage:", "Pemakaian:"), L("options", "opsi"))
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\n%s\n  cleanbro ~\n  cleanbro -d 2 -n 10 %s\n  sudo cleanbro -d 1 /\n", L("Examples:", "Contoh:"), exampleDir)
	}
	root := rootArg(parseArgs(fs, args))
	s, err := newScanner(root, *oneFS, *workers)
	if err != nil {
		return fatal(err)
	}
	s.maxDepth = *depth
	largest := &topN{n: *top}
	s.onFile = func(p string, st *syscall.Stat_t) {
		largest.add(fileEntry{path: p, size: st.Blocks * 512})
	}

	start := time.Now()
	stop := s.progress()
	rootNode := &node{name: root}
	total, files := s.run(root, rootNode)
	rootNode.size = total
	stop()
	elapsed := time.Since(start)

	fmt.Printf("\n📁 %s  —  total %s, %d file, %d folder  (%.2fs)\n\n",
		root, human(total), files, s.dirCount.Load(), elapsed.Seconds())
	printTree(rootNode, total, "", 0, *depth, *limit)

	if list := largest.sorted(); len(list) > 0 {
		fmt.Printf("\n📄 %s\n", fmt.Sprintf(L("%d largest files:", "%d file terbesar:"), len(list)))
		for _, f := range list {
			fmt.Printf("%10s  %s\n", human(f.size), f.path)
		}
	}

	if size, free, ok := diskSpace(root); ok {
		fmt.Printf(L("\n💾 Volume: %s used of %s, %s free\n", "\n💾 Volume: %s terpakai dari %s, sisa %s\n"),
			human(size-free), human(size), human(free))
	}
	s.warnErrors()
	return 0
}
