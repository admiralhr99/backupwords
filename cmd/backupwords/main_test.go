package main

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"github.com/admiralhr99/backupwords/internal/gen"
)

func TestGenerateFullURLs(t *testing.T) {
	cfg := gen.Default()
	cfg.Patterns = []string{"$file_name.bak", "$domain_name.zip"}
	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)
	in := "https://a.example.com/x/index.php\nhttps://b.example.com/index.php\nnot a url\n"
	if err := generate(strings.NewReader(in), w, cfg, true); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	want := "https://a.example.com/example.zip\nhttps://a.example.com/index.php.bak\nhttps://b.example.com/example.zip\nhttps://b.example.com/index.php.bak\n"
	if got := buf.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// paths mode dedupes across targets
	buf.Reset()
	w = bufio.NewWriter(&buf)
	generate(strings.NewReader(in), w, cfg, false)
	w.Flush()
	if got := buf.String(); got != "example.zip\nindex.php.bak\n" {
		t.Errorf("paths mode got %q", got)
	}
}

func TestCheckRange(t *testing.T) {
	cases := []struct {
		r      [2]int
		lo, hi int
		ok     bool
	}{
		{[2]int{1, 12}, 1, 12, true}, {[2]int{0, 12}, 1, 12, false}, {[2]int{1, 13}, 1, 12, false},
		{[2]int{31, 1}, 1, 31, true}, {[2]int{1, 32}, 1, 31, false},
	}
	for _, c := range cases {
		if err := checkRange(c.r, c.lo, c.hi); (err == nil) != c.ok {
			t.Errorf("checkRange(%v, %d, %d) = %v", c.r, c.lo, c.hi, err)
		}
	}
}
