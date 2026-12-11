// Command backupwords turns target URLs into candidate backup and
// installation-file wordlists, by expanding filename patterns with components
// taken from each URL (domain, subdomain, path, filename), extensions, numbers
// and dates.
//
//	cat katana.txt | backupwords -dm -yr 2022-2026 | httpx -mc 200
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/admiralhr99/backupwords/internal/gen"
)

const version = "0.1.0"

// patternsFile is the JSON shape accepted by -p.
type patternsFile struct {
	Patterns    []string `json:"patterns"`
	DateFormats []string `json:"date-formats"`
}

func main() { os.Exit(run()) }

func run() int {
	var (
		listFile   string
		patFile    string
		wordFile   string
		dateMode   bool
		yr, mr, dr string
		numr       string
		showVer    bool
	)
	flag.StringVar(&listFile, "l", "", "File of target URLs (default: stdin)")
	flag.StringVar(&patFile, "p", "", "JSON patterns file (patterns + date-formats); defaults are used if omitted")
	flag.StringVar(&wordFile, "w", "", "Wordlist file for the $word variable")
	flag.BoolVar(&dateMode, "dm", false, "Also expand date-format patterns")
	flag.StringVar(&yr, "yr", "2022-2026", "Year range for %y (e.g. 2022-2026)")
	flag.StringVar(&mr, "mr", "1-12", "Month range for %m")
	flag.StringVar(&dr, "dr", "1-28", "Day range for %d")
	flag.StringVar(&numr, "num", "1-5", "Range for the $num variable")
	flag.BoolVar(&showVer, "version", false, "Print version and exit")
	flag.Parse()

	if showVer {
		fmt.Println("backupwords", version)
		return 0
	}

	cfg := gen.Default()
	cfg.Ranges.DateMode = dateMode
	var err error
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
		if len(pf.Patterns) > 0 {
			cfg.Patterns = pf.Patterns
		}
		if len(pf.DateFormats) > 0 {
			cfg.DatePatterns = pf.DateFormats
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

	in, closeFn, err := openInput(listFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	defer closeFn()

	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	// Deduplicate across all input URLs.
	seen := make(map[string]struct{})
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		for _, w := range gen.Generate(line, cfg) {
			if _, ok := seen[w]; ok {
				continue
			}
			seen[w] = struct{}{}
			fmt.Fprintln(out, w)
		}
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "error reading input: %v\n", err)
		return 1
	}
	return 0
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

func rangeErr(flagName string, err error) int {
	fmt.Fprintf(os.Stderr, "error: %s: %v\n", flagName, err)
	return 2
}

func openInput(path string) (*os.File, func(), error) {
	if path == "" {
		fi, _ := os.Stdin.Stat()
		if fi.Mode()&os.ModeCharDevice != 0 {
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
