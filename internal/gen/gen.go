// Package gen expands filename patterns into backup/installation-file
// candidate wordlists, using components pulled from a target URL.
package gen

import (
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Default extension sets (from common backup/installation-file hunting).
var (
	BackupExts = []string{
		"back", "backup", "bak", "bck", "bkup", "bckp", "bk", "backupdb", "old",
		"swp", "tmp", "backup1", "bak2", "bak3", "bdb", "log", "save", "sav",
		"orig", "copy", "sh", "bash", "new",
	}
	CompressExts = []string{
		"zip", "rar", "tar.gz", "7z", "bz2", "tar", "gzip", "bzip", "bz", "tgz",
	}
	// DefaultPatterns and DefaultDatePatterns work with zero configuration.
	DefaultPatterns = []string{
		"$domain_name.$ext", "$full_domain.$ext", "$subdomain.$domain_name.$ext",
		"$full_domain$num.$ext", "$domain_name$num.$ext", "$subdomain.$ext",
		"$file_name.$ext", "$file_name~", "$full_path.$ext", ".$file_name",
		".$domain_name.$ext", ".$file_name.$ext", "$full_path~",
		"$path/.$file_name.$ext", "$word.$ext", "$path/$word.$ext", "$path/$word",
		"$file_base.$ext", "$path/$file_base.$ext",
		"$file_name.$num", "$word.$num",
	}
	DefaultDatePatterns = []string{
		"$domain_name.%y.$ext", "$domain_name.%y-%m-%d.$ext",
		"$full_domain.%y-%m-%d.$ext", "$full_domain.%y%m%d.$ext",
		"$path/%y-%m-%d.$ext",
	}
	DefaultWords = []string{
		"web", "fullbackup", "backup", "data", "site", "assets", "logs", "debug", "install",
	}
	// CMSWords are extra $word entries for known CMSs: their configuration
	// and log files, the ones left behind as wp-config.php.bak,
	// wp-config.php.1 or configuration.php.zip.
	CMSWords = map[string][]string{
		"wordpress": {"wp-config", "wp-config.php", "error_log", "error"},
		"joomla":    {"configuration", "configuration.php", "error_log", "error"},
		"drupal":    {"settings", "settings.php", "sites/default/settings.php", "error_log", "error"},
	}
)

// Ranges bounds the numeric and date expansions.
type Ranges struct {
	Num      [2]int // $num
	Years    [2]int // %y
	Months   [2]int // %m
	Days     [2]int // %d
	DateMode bool   // expand %y %m %d patterns
}

// Config controls generation.
type Config struct {
	Patterns     []string
	DatePatterns []string
	Words        []string
	BackupExts   []string
	CompressExts []string
	Ranges       Ranges
}

// Default returns a ready-to-use config.
func Default() Config {
	return Config{
		Patterns:     DefaultPatterns,
		DatePatterns: DefaultDatePatterns,
		Words:        DefaultWords,
		BackupExts:   BackupExts,
		CompressExts: CompressExts,
		Ranges: Ranges{
			Num:    [2]int{1, 5},
			Years:  [2]int{2022, 2026},
			Months: [2]int{1, 12},
			Days:   [2]int{1, 28},
		},
	}
}

// target holds the components extracted from one URL.
type target struct {
	fullDomain string   // sub.example.co.uk
	domainName string   // example
	tld        string   // co.uk (the public suffix)
	subdomains []string // api, v1, api-v1, admin, api-v1.admin ...
	fileName   string   // index.php
	fileBase   string   // index
	fileExt    string   // php
	dir        string   // /a/b
	fullPath   string   // /a/b/index.php (no leading slash in output use)
}

var reVar = regexp.MustCompile(`\$[a-z_]+|%[ymd]`)

// Generate expands cfg against rawURL and returns the sorted, unique candidate
// list. A URL that cannot be parsed yields nil.
func Generate(rawURL string, cfg Config) []string {
	t, ok := parseTarget(rawURL)
	if !ok {
		return nil
	}
	out := make(map[string]struct{})
	patterns := cfg.Patterns
	if cfg.Ranges.DateMode {
		patterns = append(append([]string(nil), cfg.Patterns...), cfg.DatePatterns...)
	}
	for _, p := range patterns {
		for _, s := range expand(p, t, cfg) {
			s = strings.Trim(s, "/")
			if s != "" && s != "." && s != ".." {
				out[s] = struct{}{}
			}
		}
	}
	list := make([]string, 0, len(out))
	for s := range out {
		list = append(list, s)
	}
	sort.Strings(list)
	return list
}

// expand substitutes every variable in pattern, taking the cartesian product
// over the distinct variables it uses. Each combination is built in one pass
// from the pattern's literal and variable segments, so a substituted value
// that happens to contain "$num" or "%d" is never expanded again. When a
// pattern uses both %m and %d, impossible dates (02-30, 04-31, 02-29 outside
// leap years) are skipped.
func expand(pattern string, t target, cfg Config) []string {
	locs := reVar.FindAllStringIndex(pattern, -1)
	if len(locs) == 0 {
		return []string{pattern}
	}
	type segment struct{ lit, v string }
	var segs []segment
	last := 0
	for _, l := range locs {
		if l[0] > last {
			segs = append(segs, segment{lit: pattern[last:l[0]]})
		}
		segs = append(segs, segment{v: pattern[l[0]:l[1]]})
		last = l[1]
	}
	if last < len(pattern) {
		segs = append(segs, segment{lit: pattern[last:]})
	}

	// A missing $path (a file or page at the web root) is an empty string
	// when every use of it is followed by "/": "$path/$word" then gives
	// "backup" at the root instead of nothing. Elsewhere ("$path.$ext") a
	// missing $path still drops the pattern.
	pathBeforeSlash := true
	for i, sg := range segs {
		if sg.v == "$path" && (i+1 >= len(segs) || segs[i+1].v != "" || !strings.HasPrefix(segs[i+1].lit, "/")) {
			pathBeforeSlash = false
		}
	}

	// Distinct variables, each mapped to its value list.
	valuesFor := map[string][]string{}
	pos := map[string]int{}
	var distinct []string
	for _, sg := range segs {
		if sg.v == "" {
			continue
		}
		if _, seen := valuesFor[sg.v]; seen {
			continue
		}
		vals := variableValues(sg.v, t, cfg)
		if len(vals) == 0 && sg.v == "$path" && pathBeforeSlash {
			vals = []string{""}
		}
		if len(vals) == 0 {
			return nil // a component this URL doesn't have
		}
		valuesFor[sg.v] = vals
		pos[sg.v] = len(distinct)
		distinct = append(distinct, sg.v)
	}
	_, hasM := pos["%m"]
	_, hasD := pos["%d"]
	_, hasY := pos["%y"]
	checkDate := hasM && hasD

	idx := make([]int, len(distinct))
	var out []string
	var b strings.Builder
	for {
		ok := true
		if checkDate {
			year := 2024 // any leap year: without %y, 02-29 can exist
			if hasY {
				year, _ = strconv.Atoi(valuesFor["%y"][idx[pos["%y"]]])
			}
			month, _ := strconv.Atoi(valuesFor["%m"][idx[pos["%m"]]])
			day, _ := strconv.Atoi(valuesFor["%d"][idx[pos["%d"]]])
			ok = day <= daysIn(year, month)
		}
		if ok {
			b.Reset()
			skipSlash := false // an empty $path takes its "/" with it
			for _, sg := range segs {
				if sg.v == "" {
					lit := sg.lit
					if skipSlash {
						lit = lit[1:]
					}
					b.WriteString(lit)
					skipSlash = false
				} else {
					v := valuesFor[sg.v][idx[pos[sg.v]]]
					b.WriteString(v)
					skipSlash = v == "" && sg.v == "$path"
				}
			}
			out = append(out, b.String())
		}
		// next combination (odometer over the distinct variables)
		i := len(idx) - 1
		for ; i >= 0; i-- {
			idx[i]++
			if idx[i] < len(valuesFor[distinct[i]]) {
				break
			}
			idx[i] = 0
		}
		if i < 0 {
			return out
		}
	}
}

func daysIn(year, month int) int {
	if month < 1 || month > 12 {
		return 31
	}
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func variableValues(v string, t target, cfg Config) []string {
	switch v {
	case "$ext":
		return append(append([]string(nil), cfg.BackupExts...), cfg.CompressExts...)
	case "$b_ext":
		return cfg.BackupExts
	case "$c_ext":
		return cfg.CompressExts
	case "$domain_name":
		return nonEmpty(t.domainName)
	case "$full_domain":
		return nonEmpty(t.fullDomain)
	case "$tld":
		return nonEmpty(t.tld)
	case "$subdomain":
		return t.subdomains
	case "$file_name":
		return nonEmpty(t.fileName)
	case "$file_base":
		return nonEmpty(t.fileBase)
	case "$file_ext":
		return nonEmpty(t.fileExt)
	case "$path":
		return nonEmpty(strings.TrimPrefix(t.dir, "/"))
	case "$full_path":
		return nonEmpty(strings.TrimPrefix(t.fullPath, "/"))
	case "$word":
		return cfg.Words
	case "$num":
		return intRange(cfg.Ranges.Num, "%d")
	case "%y":
		return intRange(cfg.Ranges.Years, "%d")
	case "%m":
		return intRange(cfg.Ranges.Months, "%02d")
	case "%d":
		return intRange(cfg.Ranges.Days, "%02d")
	default:
		return []string{v} // unknown token kept literal
	}
}

func parseTarget(rawURL string) (target, bool) {
	u, ok := parseURL(rawURL)
	if !ok {
		return target{}, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	t := target{fullDomain: host}

	switch {
	case net.ParseIP(host) != nil:
		// An IP has no domain name, TLD or subdomains; only $full_domain.
	case !strings.Contains(host, "."):
		t.domainName = host // localhost, intranet names
	default:
		// The registrable domain decides what the "domain name" is:
		// admin.example.co.uk -> example (TLD co.uk), not co (TLD uk).
		labels := strings.Split(host, ".")
		suffixLen := 1
		if etld1, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
			suffixLen = strings.Count(etld1, ".") // labels in the public suffix
		}
		if suffixLen >= len(labels) {
			suffixLen = len(labels) - 1
		}
		t.tld = strings.Join(labels[len(labels)-suffixLen:], ".")
		t.domainName = labels[len(labels)-suffixLen-1]
		t.subdomains = subdomainCombos(labels[:len(labels)-suffixLen-1])
	}

	cleanPath := u.EscapedPath()
	trailingSlash := strings.HasSuffix(cleanPath, "/")
	if cleanPath != "" {
		cleanPath = path.Clean(cleanPath) // /a/../b -> /b
	}
	if cleanPath != "" && cleanPath != "/" && !trailingSlash {
		t.fileName = path.Base(cleanPath)
		t.dir = path.Dir(cleanPath)
		t.fullPath = cleanPath
		if ext := path.Ext(t.fileName); ext != "" && ext != t.fileName {
			t.fileBase = strings.TrimSuffix(t.fileName, ext)
			t.fileExt = ext[1:]
		}
	} else {
		t.dir = strings.TrimRight(cleanPath, "/")
	}
	if t.dir == "/" || t.dir == "." {
		t.dir = ""
	}
	return t, true
}

// parseURL parses a target, adding https:// when the scheme is missing.
func parseURL(rawURL string) (*url.URL, bool) {
	raw := strings.TrimSpace(rawURL)
	if !strings.Contains(raw, "://") {
		raw = "https://" + strings.TrimPrefix(raw, "//")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, false
	}
	return u, true
}

// PathKey identifies the part of a URL that Generate uses (origin and
// cleaned path; not the query or fragment), so repeated inputs can be skipped.
func PathKey(rawURL string) (string, bool) {
	u, ok := parseURL(rawURL)
	if !ok {
		return "", false
	}
	p := u.EscapedPath()
	if p != "" {
		trailing := strings.HasSuffix(p, "/")
		p = path.Clean(p)
		if trailing && p != "/" {
			p += "/"
		}
	}
	return strings.ToLower(u.Scheme+"://"+strings.TrimSuffix(u.Host, ".")) + p, true
}

// Origin returns scheme://host[:port] of a target, lowercased, for turning
// generated paths into full URLs.
func Origin(rawURL string) (string, bool) {
	u, ok := parseURL(rawURL)
	if !ok {
		return "", false
	}
	return strings.ToLower(u.Scheme) + "://" + strings.TrimSuffix(strings.ToLower(u.Host), "."), true
}

// subdomainCombos turns [api-v1, admin] into api, v1, api-v1, admin,
// api-v1.admin and so on: each label, its hyphen and underscore parts, and
// cumulative joins.
func subdomainCombos(labels []string) []string {
	if len(labels) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, l := range labels {
		add(l)
		for _, part := range strings.FieldsFunc(l, func(r rune) bool { return r == '-' || r == '_' }) {
			add(part)
		}
	}
	for i := 1; i <= len(labels); i++ {
		add(strings.Join(labels[:i], "."))
	}
	return out
}

func intRange(r [2]int, format string) []string {
	lo, hi := r[0], r[1]
	if lo > hi {
		lo, hi = hi, lo
	}
	var out []string
	for i := lo; i <= hi; i++ {
		out = append(out, fmt.Sprintf(format, i))
	}
	return out
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}
