package gen

import (
	"strings"
	"testing"
)

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestParseTarget(t *testing.T) {
	tgt, ok := parseTarget("https://api-v1.admin.google.com/dir1/dir2/file.php")
	if !ok {
		t.Fatal("parse failed")
	}
	if tgt.domainName != "google" || tgt.tld != "com" || tgt.fullDomain != "api-v1.admin.google.com" {
		t.Fatalf("domain parts wrong: %+v", tgt)
	}
	if tgt.fileName != "file.php" || tgt.dir != "/dir1/dir2" || tgt.fullPath != "/dir1/dir2/file.php" {
		t.Fatalf("path parts wrong: %+v", tgt)
	}
	for _, want := range []string{"api", "v1", "api-v1", "admin", "api-v1.admin"} {
		if !contains(tgt.subdomains, want) {
			t.Errorf("subdomain %q missing from %v", want, tgt.subdomains)
		}
	}
}

func TestExpandSimple(t *testing.T) {
	cfg := Config{
		Patterns:     []string{"$domain_name.$ext"},
		BackupExts:   []string{"bak", "old"},
		CompressExts: []string{"zip"},
	}
	got := Generate("https://sub.example.com/", cfg)
	for _, want := range []string{"example.bak", "example.old", "example.zip"} {
		if !contains(got, want) {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Fatalf("got %d, want 3: %v", len(got), got)
	}
}

func TestFilePatternsSkippedWhenNoFile(t *testing.T) {
	cfg := Config{
		Patterns:   []string{"$file_name.$ext", "$domain_name.$ext"},
		BackupExts: []string{"bak"},
	}
	// Root URL => no file name; $file_name pattern yields nothing.
	got := Generate("https://example.com/", cfg)
	if contains(got, ".bak") {
		t.Error("empty file_name produced a bare .bak")
	}
	if !contains(got, "example.bak") {
		t.Error("domain pattern should still produce example.bak")
	}
	for _, g := range got {
		if strings.HasPrefix(g, ".bak") {
			t.Errorf("unexpected %q", g)
		}
	}
}

func TestWordAndPath(t *testing.T) {
	cfg := Config{
		Patterns:   []string{"$path/$word.$ext"},
		Words:      []string{"backup", "data"},
		BackupExts: []string{"zip"},
	}
	got := Generate("https://x.com/app/admin/index.php", cfg)
	for _, want := range []string{"app/admin/backup.zip", "app/admin/data.zip"} {
		if !contains(got, want) {
			t.Errorf("missing %q in %v", want, got)
		}
	}
}

func TestDateMode(t *testing.T) {
	cfg := Config{
		Patterns:     nil,
		DatePatterns: []string{"$domain_name.%y-%m-%d.$ext"},
		BackupExts:   []string{"zip"},
		Ranges: Ranges{
			DateMode: true,
			Years:    [2]int{2023, 2023},
			Months:   [2]int{1, 2},
			Days:     [2]int{5, 5},
		},
	}
	got := Generate("https://ex.com/", cfg)
	for _, want := range []string{"ex.2023-01-05.zip", "ex.2023-02-05.zip"} {
		if !contains(got, want) {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	if len(got) != 2 {
		t.Fatalf("got %d, want 2: %v", len(got), got)
	}
	// Without DateMode, date patterns are not expanded.
	cfg.Ranges.DateMode = false
	if n := len(Generate("https://ex.com/", cfg)); n != 0 {
		t.Fatalf("date patterns ran without DateMode: %d", n)
	}
}

func TestNumRange(t *testing.T) {
	cfg := Config{Patterns: []string{"$domain_name$num.$ext"}, BackupExts: []string{"bak"}, Ranges: Ranges{Num: [2]int{1, 3}}}
	got := Generate("https://ex.com/", cfg)
	for _, want := range []string{"ex1.bak", "ex2.bak", "ex3.bak"} {
		if !contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestDedupeAndSort(t *testing.T) {
	cfg := Config{Patterns: []string{"$domain_name.$ext", "$domain_name.$b_ext"}, BackupExts: []string{"bak"}, CompressExts: []string{"zip"}}
	got := Generate("https://ex.com/", cfg)
	// $ext = {bak,zip}, $b_ext = {bak}; union deduped => ex.bak, ex.zip
	if len(got) != 2 || got[0] != "ex.bak" || got[1] != "ex.zip" {
		t.Fatalf("dedupe/sort wrong: %v", got)
	}
}

func TestBadURL(t *testing.T) {
	if Generate("://nope", Default()) != nil {
		t.Error("bad URL should yield nil")
	}
}

func TestDefaultConfigRuns(t *testing.T) {
	got := Generate("https://shop.example.com/store/cart.php", Default())
	if len(got) == 0 {
		t.Fatal("default config produced nothing")
	}
	if !contains(got, "example.zip") || !contains(got, "cart.php.bak") {
		t.Errorf("expected common candidates missing (sample of %d)", len(got))
	}
}

func TestPublicSuffixAndIPs(t *testing.T) {
	cases := []struct {
		in                string
		domain, tld, full string
		subs              []string
	}{
		{"https://api-v1.admin.example.co.uk/x.php", "example", "co.uk", "api-v1.admin.example.co.uk", []string{"api", "v1", "admin", "api-v1.admin"}},
		{"shop.example.com.au", "example", "com.au", "shop.example.com.au", []string{"shop"}},
		{"HTTPS://WWW.Example.COM./", "example", "com", "www.example.com", []string{"www"}},
		{"https://myapp.github.io/", "myapp", "github.io", "myapp.github.io", nil},
		{"http://10.0.0.5:8080/admin/", "", "", "10.0.0.5", nil},
		{"http://[::1]:8443/", "", "", "::1", nil},
		{"http://localhost:3000/", "localhost", "", "localhost", nil},
	}
	for _, c := range cases {
		tgt, ok := parseTarget(c.in)
		if !ok {
			t.Fatalf("%s: parse failed", c.in)
		}
		if tgt.domainName != c.domain || tgt.tld != c.tld || tgt.fullDomain != c.full {
			t.Errorf("%s: domain=%q tld=%q full=%q", c.in, tgt.domainName, tgt.tld, tgt.fullDomain)
		}
		for _, s := range c.subs {
			if !contains(tgt.subdomains, s) {
				t.Errorf("%s: subdomain %q missing from %v", c.in, s, tgt.subdomains)
			}
		}
		if c.subs == nil && len(tgt.subdomains) != 0 {
			t.Errorf("%s: unexpected subdomains %v", c.in, tgt.subdomains)
		}
	}
	// IP targets: nothing like "0.zip" or "10.bak" from a bogus label split.
	got := Generate("http://10.0.0.5/", Default())
	if contains(got, "0.zip") || contains(got, "10.bak") || !contains(got, "10.0.0.5.zip") {
		t.Errorf("IP target words wrong: %v", got[:5])
	}
}

func TestNoTildeExtension(t *testing.T) {
	got := Generate("https://example.com/index.php", Default())
	if contains(got, "index.php.~") || !contains(got, "index.php~") {
		t.Error("want index.php~ but not index.php.~")
	}
}

func TestFileBaseAndExt(t *testing.T) {
	got := Generate("https://example.com/app/config.php", Default())
	for _, w := range []string{"config.bak", "config.zip", "app/config.old", "config.php.bak"} {
		if !contains(got, w) {
			t.Errorf("missing %q", w)
		}
	}
	cfg := Default()
	cfg.Patterns = []string{"$file_base-old.$file_ext"}
	if got := Generate("https://example.com/a/main.js", cfg); len(got) != 1 || got[0] != "main-old.js" {
		t.Errorf("got %v", got)
	}
	// .htaccess has no base name; it must not produce ".bak" alone
	cfg.Patterns = []string{"$file_base.$ext"}
	if got := Generate("https://example.com/.htaccess", cfg); len(got) != 0 {
		t.Errorf("dotfile produced %v", got)
	}
}

func TestSinglePassExpansion(t *testing.T) {
	cfg := Default()
	cfg.Patterns = []string{"$word.$num"}
	cfg.Words = []string{"a$num", "b%d"}
	cfg.Ranges.Num = [2]int{1, 2}
	got := Generate("https://example.com/", cfg)
	want := []string{"a$num.1", "a$num.2", "b%d.1", "b%d.2"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v, want %v (values must not be expanded again)", got, want)
	}
}

func TestImpossibleDatesSkipped(t *testing.T) {
	cfg := Default()
	cfg.Patterns = nil
	cfg.DatePatterns = []string{"%y-%m-%d"}
	cfg.Ranges = Ranges{Years: [2]int{2023, 2024}, Months: [2]int{1, 12}, Days: [2]int{1, 31}, DateMode: true}
	got := Generate("https://example.com/", cfg)
	for _, bad := range []string{"2023-02-29", "2024-02-30", "2023-04-31", "2024-06-31"} {
		if contains(got, bad) {
			t.Errorf("impossible date %s generated", bad)
		}
	}
	for _, ok := range []string{"2024-02-29", "2023-01-31", "2023-12-31"} {
		if !contains(got, ok) {
			t.Errorf("valid date %s missing", ok)
		}
	}
	if len(got) != 365+366 {
		t.Errorf("got %d dates, want %d", len(got), 365+366)
	}
	// Without %y, 02-29 is possible.
	cfg.DatePatterns = []string{"%m-%d"}
	if got := Generate("https://example.com/", cfg); !contains(got, "02-29") || contains(got, "02-30") || len(got) != 366 {
		t.Errorf("month-day only: %d dates", len(got))
	}
}

func TestDotSegmentsCleaned(t *testing.T) {
	got := Generate("https://example.com/a/b/../c/./x.php", Default())
	for _, w := range got {
		if strings.Contains(w, "..") || strings.Contains(w, "/./") {
			t.Fatalf("dot segment in %q", w)
		}
	}
	if !contains(got, "a/c/x.php.bak") {
		t.Error("cleaned path missing")
	}
}

func TestOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"https://Example.COM/a/b.php?x=1": "https://example.com",
		"example.com/x":                   "https://example.com",
		"http://10.0.0.5:8080/admin":      "http://10.0.0.5:8080",
		"//cdn.example.com/a.js":          "https://cdn.example.com",
	} {
		if got, ok := Origin(in); !ok || got != want {
			t.Errorf("Origin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPathKey(t *testing.T) {
	same := []string{"https://Example.com/a/x.php?id=1", "example.com/a/x.php?id=2#f", "https://example.com/a/b/../x.php"}
	k0, _ := PathKey(same[0])
	for _, u := range same[1:] {
		if k, _ := PathKey(u); k != k0 {
			t.Errorf("PathKey(%q) = %q, want %q", u, k, k0)
		}
	}
	for _, u := range []string{"https://example.com/a/x.php/", "http://example.com/a/x.php", "https://example.com:8443/a/x.php"} {
		if k, _ := PathKey(u); k == k0 {
			t.Errorf("PathKey(%q) should differ from %q", u, k0)
		}
	}
}

func TestEmptyPathBeforeSlashMeansRoot(t *testing.T) {
	cfg := Config{
		Patterns:     []string{"$path/$word", "$path/$word.$ext", "$path.$ext", "x/$path/y"},
		DatePatterns: []string{"$path/%y-%m-%d.$ext"},
		Words:        []string{"backup"},
		CompressExts: []string{"zip"},
		Ranges:       Ranges{Years: [2]int{2024, 2024}, Months: [2]int{1, 1}, Days: [2]int{1, 1}, DateMode: true},
	}
	for _, u := range []string{"https://t.com/", "https://t.com", "https://t.com/index.php"} {
		got := Generate(u, cfg)
		want := []string{"2024-01-01.zip", "backup", "backup.zip", "x/y"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: got %v, want %v", u, got, want)
		}
	}
	// With a directory, $path is that directory and nothing goes to the root.
	got := Generate("https://t.com/app/", cfg)
	want := []string{"app.zip", "app/2024-01-01.zip", "app/backup", "app/backup.zip", "x/app/y"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("/app/: got %v, want %v", got, want)
	}
}

func TestPathMustBeFollowedBySlashEverywhere(t *testing.T) {
	cfg := Config{Patterns: []string{"$path/$path.$ext"}, CompressExts: []string{"zip"}}
	if got := Generate("https://t.com/", cfg); len(got) != 0 {
		t.Errorf("got %v, want nothing (second $path has no / after it)", got)
	}
}

func TestNumberedCopies(t *testing.T) {
	cfg := Default()
	cfg.Words = []string{"wp-config.php"}
	cfg.Ranges.Num = [2]int{1, 2}
	got := Generate("https://t.com/index.php", cfg)
	for _, want := range []string{"index.php.1", "index.php.2", "wp-config.php.1", "wp-config.php.2"} {
		if !contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
}
