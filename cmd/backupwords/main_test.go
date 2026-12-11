package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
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

// TestMain lets the tests run the real command in a subprocess.
func TestMain(m *testing.M) {
	if os.Getenv("BACKUPWORDS_RUN_MAIN") == "1" {
		os.Exit(run())
	}
	os.Exit(m.Run())
}

func runCmd(t *testing.T, stdin string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "BACKUPWORDS_RUN_MAIN=1")
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), code
}

func TestBackupKillerFlags(t *testing.T) {
	dir := t.TempDir()
	pat := filepath.Join(dir, "p.json")
	os.WriteFile(pat, []byte(`{"patterns":["$domain_name.zip"],"date-formats":["$domain_name.%y-%m-%d.zip"]}`), 0o644)
	// The command from the backupKiller notes, -dd included.
	out, code := runCmd(t, "https://t.com/\n", "-p", pat, "-dm", "-yr", "2023", "-mr", "2", "-dr", "27-30", "-dd")
	if code != 0 || out != "t.2023-02-27.zip\nt.2023-02-28.zip\nt.zip\n" {
		t.Fatalf("-dm -dd: code %d, out %q", code, out)
	}
	// -dd alone turns the date patterns on.
	if out, _ := runCmd(t, "https://t.com/\n", "-p", pat, "-dd", "-yr", "2023", "-mr", "1", "-dr", "1"); !strings.Contains(out, "t.2023-01-01.zip") {
		t.Fatalf("-dd alone: %q", out)
	}
	// -nr is -num.
	os.WriteFile(pat, []byte(`{"patterns":["$domain_name$num.zip"]}`), 0o644)
	if out, _ := runCmd(t, "https://t.com/\n", "-p", pat, "-nr", "7-8"); out != "t7.zip\nt8.zip\n" {
		t.Fatalf("-nr: %q", out)
	}
}

func TestCMSWords(t *testing.T) {
	words, err := parseCMS(" WordPress , drupal")
	if err != nil {
		t.Fatal(err)
	}
	merged := mergeWords([]string{"backup", "error"}, words)
	want := "backup,error,wp-config,wp-config.php,error_log,settings,settings.php,sites/default/settings.php"
	if got := strings.Join(merged, ","); got != want {
		t.Errorf("merged = %s\nwant     %s", got, want)
	}
	if _, err := parseCMS("wp"); err == nil {
		t.Error("unknown CMS accepted")
	}
	out, code := runCmd(t, "https://t.com/\n", "-cms", "wordpress")
	if code != 0 || !strings.Contains(out, "wp-config.php.bak\n") || !strings.Contains(out, "wp-config.php.1\n") {
		t.Errorf("-cms wordpress: code %d, missing wp-config.php.bak/.1", code)
	}
	if _, code := runCmd(t, "https://t.com/\n", "-cms", "nope"); code != 2 {
		t.Errorf("-cms nope: exit %d, want 2", code)
	}
}
