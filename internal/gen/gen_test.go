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
