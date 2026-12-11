// Package gen expands filename patterns into backup/installation-file
// candidate wordlists, using components pulled from a target URL.
package gen

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Default extension sets (from common backup/installation-file hunting).
var (
	BackupExts = []string{
		"back", "backup", "bak", "bck", "bkup", "bckp", "bk", "backupdb", "old",
		"swp", "tmp", "backup1", "bak2", "bak3", "bdb", "~", "log", "save", "sav",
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
	}
	DefaultDatePatterns = []string{
		"$domain_name.%y.$ext", "$domain_name.%y-%m-%d.$ext",
		"$full_domain.%y-%m-%d.$ext", "$full_domain.%y%m%d.$ext",
		"$path/%y-%m-%d.$ext",
	}
	DefaultWords = []string{
		"web", "fullbackup", "backup", "data", "site", "assets", "logs", "debug", "install",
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
	fullDomain string   // sub.example.com
	domainName string   // example
	tld        string   // com
	subdomains []string // api, v1, api-v1, admin, api-v1.admin ...
	fileName   string   // index.php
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
// over the distinct variables it uses.
func expand(pattern string, t target, cfg Config) []string {
	vars := reVar.FindAllString(pattern, -1)
	if len(vars) == 0 {
		return []string{pattern}
	}
	// Distinct variables, each mapped to its value list.
	valuesFor := map[string][]string{}
	var distinct []string
	for _, v := range vars {
		if _, seen := valuesFor[v]; seen {
			continue
		}
		vals := variableValues(v, t, cfg)
		valuesFor[v] = vals
		distinct = append(distinct, v)
	}
	// If any used variable has no values, the pattern can't be satisfied.
	for _, v := range distinct {
		if len(valuesFor[v]) == 0 {
			return nil
		}
	}

	results := []string{pattern}
	for _, v := range distinct {
		vals := valuesFor[v]
		next := make([]string, 0, len(results)*len(vals))
		for _, r := range results {
			for _, val := range vals {
				next = append(next, strings.ReplaceAll(r, v, val))
			}
		}
		results = next
	}
	return results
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
	raw := strings.TrimSpace(rawURL)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return target{}, false
	}
	host := u.Hostname()
	t := target{fullDomain: host}

	labels := strings.Split(host, ".")
	if len(labels) >= 2 {
		t.tld = labels[len(labels)-1]
		t.domainName = labels[len(labels)-2]
		subLabels := labels[:len(labels)-2]
		t.subdomains = subdomainCombos(subLabels)
	} else {
		t.domainName = host
	}

	cleanPath := u.EscapedPath()
	if cleanPath != "" && !strings.HasSuffix(cleanPath, "/") {
		t.fileName = path.Base(cleanPath)
		t.dir = path.Dir(cleanPath)
		t.fullPath = cleanPath
	} else {
		t.dir = strings.TrimRight(cleanPath, "/")
	}
	if t.dir == "/" || t.dir == "." {
		t.dir = ""
	}
	return t, true
}

// subdomainCombos turns [api-v1, admin] into api, v1, api-v1, admin,
// api-v1.admin and so on: each label, its hyphen parts, and cumulative joins.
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
		for _, part := range strings.Split(l, "-") {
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
