// Command backupwords turns target URLs into candidate backup and
// installation-file wordlists, by expanding filename patterns with components
// taken from each URL (domain, subdomain, path, filename), extensions, numbers
// and dates.
//
//	cat katana.txt | backupwords -u | httpx -mc 200
//	cat katana.txt | backupwords > words.txt && ffuf -w words.txt -u https://target/FUZZ
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/maphash"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/admiralhr99/backupwords/internal/gen"
)

const version = "0.3.0"

// patternsFile is the JSON shape accepted by -p. Pointers tell a missing key
// (use the defaults) from an explicit empty list (use none).
type patternsFile struct {
	Patterns    *[]string `json:"patterns"`
	DateFormats *[]string `json:"date-formats"`
}

func main() { os.Exit(run()) }

func run() int {
	var (
		listFile   string
		patFile    string
		wordFile   string
		dateMode   bool
		dateDef    bool
		cms        string
		yr, mr, dr string
		numr       string
		showVer    bool
		fullURLs   bool
	)
	flag.StringVar(&listFile, "l", "", "File of target URLs (default: stdin)")
	flag.StringVar(&patFile, "p", "", "JSON patterns file (patterns + date-formats); defaults are used if omitted")
	flag.StringVar(&wordFile, "w", "", "Wordlist file for the $word variable")
	flag.BoolVar(&dateMode, "dm", false, "Also expand date-format patterns")
	flag.BoolVar(&dateDef, "dd", false, "Use the date-formats from -p or the defaults (BackupKiller's flag; implies -dm)")
	flag.StringVar(&cms, "cms", "", "Add CMS config/log names to $word: "+strings.Join(cmsNames(), ", ")+" (comma-separated)")
	flag.StringVar(&yr, "yr", "2022-2026", "Year range for %y (e.g. 2022-2026)")
	flag.StringVar(&mr, "mr", "1-12", "Month range for %m")
	flag.StringVar(&dr, "dr", "1-28", "Day range for %d")
	flag.StringVar(&numr, "num", "1-5", "Range for the $num variable")
	flag.StringVar(&numr, "nr", "1-5", "Same as -num (BackupKiller's name)")
	flag.BoolVar(&fullURLs, "u", false, "Print full URLs against each input's origin (for httpx) instead of paths (for ffuf)")
	flag.BoolVar(&showVer, "version", false, "Print version and exit")
	flag.Parse()

	if showVer {
		fmt.Println("backupwords", version)
		return 0
	}

	cfg := gen.Default()
	cfg.Ranges.DateMode = dateMode || dateDef
	cmsWords, err := parseCMS(cms)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: -cms: %v\n", err)
		return 2
	}
	if cfg.Ranges.Num, err = parseRange(numr); err != nil {
		return rangeErr("-num", err)
	}
	if cfg.Ranges.Years, err = parseRange(yr); err != nil {
		return rangeErr("-yr", err)
	}
	if cfg.Ranges.Months, err = parseRange(mr); err != nil {
		return rangeErr("-mr", err)
	}
	if cfg.Ranges.Days, err = parseRange(dr); err != nil {
		return rangeErr("-dr", err)
	}
	for _, c := range []struct {
		name   string
		r      [2]int
		lo, hi int
	}{
		{"-num", cfg.Ranges.Num, 0, 1_000_000},
		{"-yr", cfg.Ranges.Years, 1000, 9999},
		{"-mr", cfg.Ranges.Months, 1, 12},
		{"-dr", cfg.Ranges.Days, 1, 31},
	} {
		if err := checkRange(c.r, c.lo, c.hi); err != nil {
			return rangeErr(c.name, err)
		}
	}

	if patFile != "" {
		b, err := os.ReadFile(patFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading -p: %v\n", err)
			return 1
		}
		var pf patternsFile
		if err := json.Unmarshal(b, &pf); err != nil {
			fmt.Fprintf(os.Stderr, "error parsing -p JSON: %v\n", err)
			return 1
		}
		if pf.Patterns != nil {
			cfg.Patterns = *pf.Patterns
		}
		if pf.DateFormats != nil {
			cfg.DatePatterns = *pf.DateFormats
		}
	}
	if wordFile != "" {
		words, err := readLines(wordFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error reading -w: %v\n", err)
			return 1
		}
		if len(words) > 0 {
			cfg.Words = words
		}
	}
	cfg.Words = mergeWords(cfg.Words, cmsWords)

	in, closeFn, err := openInput(listFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	defer closeFn()

	out := bufio.NewWriter(os.Stdout)
	werr := generate(in, out, cfg, fullURLs)
	if err := out.Flush(); werr == nil {
		werr = err
	}
	switch {
	case werr == nil:
		return 0
	case errors.Is(werr, syscall.EPIPE):
		return 0 // reader went away (| head)
	default:
		fmt.Fprintf(os.Stderr, "error: %v\n", werr)
		return 1
	}
}

// seenSet remembers lines by a 128-bit hash (two independently seeded
// 64-bit hashes) instead of their text: date mode on a few thousand URLs
// yields tens of millions of distinct lines, which as strings took several
// GB. A false "seen" needs a 128-bit collision.
type seenSet struct {
	s1, s2 maphash.Seed
	m      map[[2]uint64]struct{}
}

func newSeenSet() *seenSet {
	return &seenSet{s1: maphash.MakeSeed(), s2: maphash.MakeSeed(), m: make(map[[2]uint64]struct{})}
}

// add reports whether s was new.
func (st *seenSet) add(s string) bool {
	k := [2]uint64{maphash.String(st.s1, s), maphash.String(st.s2, s)}
	if _, ok := st.m[k]; ok {
		return false
	}
	st.m[k] = struct{}{}
	return true
}

// generate writes the candidates for every URL read from in, deduplicated
// across all of them: paths, or with fullURLs, origin + "/" + path.
func generate(in io.Reader, out *bufio.Writer, cfg gen.Config, fullURLs bool) error {
	seen := newSeenSet()
	done := newSeenSet() // origin+path already expanded (crawler output repeats paths with new queries)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if key, ok := gen.PathKey(line); !ok || !done.add(key) {
			continue // unparsable, or same origin and path as an earlier line
		}
		prefix := ""
		if fullURLs {
			origin, ok := gen.Origin(line)
			if !ok {
				continue
			}
			prefix = origin + "/"
		}
		for _, w := range gen.Generate(line, cfg) {
			w = prefix + w
			if !seen.add(w) {
				continue
			}
			if _, err := out.WriteString(w + "\n"); err != nil {
				return fmt.Errorf("writing output: %w", err)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("reading input: %w", err)
	}
	return nil
}

func cmsNames() []string {
	names := make([]string, 0, len(gen.CMSWords))
	for n := range gen.CMSWords {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// parseCMS turns "wordpress,drupal" into the words of those CMSs.
func parseCMS(s string) ([]string, error) {
	var words []string
	for _, name := range strings.Split(s, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		w, ok := gen.CMSWords[name]
		if !ok {
			return nil, fmt.Errorf("unknown CMS %q (known: %s)", name, strings.Join(cmsNames(), ", "))
		}
		words = append(words, w...)
	}
	return words, nil
}

// mergeWords appends extra to words, skipping duplicates.
func mergeWords(words, extra []string) []string {
	if len(extra) == 0 {
		return words
	}
	out := append([]string(nil), words...)
	seen := make(map[string]bool, len(out))
	for _, w := range out {
		seen[w] = true
	}
	for _, w := range extra {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func parseRange(s string) ([2]int, error) {
	lo, hi, ok := strings.Cut(s, "-")
	if !ok {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			return [2]int{}, fmt.Errorf("want N or N-M, got %q", s)
		}
		return [2]int{n, n}, nil
	}
	a, err := strconv.Atoi(strings.TrimSpace(lo))
	if err != nil {
		return [2]int{}, err
	}
	b, err := strconv.Atoi(strings.TrimSpace(hi))
	if err != nil {
		return [2]int{}, err
	}
	return [2]int{a, b}, nil
}

// checkRange rejects ranges outside [lo, hi] (months 1-12, days 1-31...).
func checkRange(r [2]int, lo, hi int) error {
	a, b := r[0], r[1]
	if a > b {
		a, b = b, a
	}
	if a < lo || b > hi {
		return fmt.Errorf("must be within %d-%d", lo, hi)
	}
	return nil
}

func rangeErr(flagName string, err error) int {
	fmt.Fprintf(os.Stderr, "error: %s: %v\n", flagName, err)
	return 2
}

func openInput(path string) (*os.File, func(), error) {
	if path == "" {
		fi, err := os.Stdin.Stat()
		if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
			return nil, func() {}, fmt.Errorf("no input: use -l or pipe URLs on stdin")
		}
		return os.Stdin, func() {}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, func() {}, err
	}
	return f, func() { f.Close() }, nil
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			lines = append(lines, l)
		}
	}
	return lines, sc.Err()
}
