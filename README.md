# backupwords

Generate **target-specific backup and installation-file wordlists** by expanding filename patterns with components taken from each target URL — domain, subdomain, path, filename — combined with backup/compression extensions, numbers and dates.

Generic backup wordlists miss files named after the target (`example.com.zip`, `admin.example.bak`, `index.php~`). backupwords builds those from the URLs you already have.

## Install

```bash
go install github.com/admiralhr99/backupwords/cmd/backupwords@latest
```

Requires Go 1.27.5+ (fetched automatically with the default `GOTOOLCHAIN=auto`).

## Usage

```
cat katana.txt | backupwords -u | httpx -mc 200 -silent        # full URLs, probe directly
cat katana.txt | backupwords > words.txt                        # paths, as a wordlist
ffuf -w words.txt -u https://target.com/FUZZ -mc 200
cat urls.txt  | backupwords -dm -yr 2022-2026 -mr 1-12 -dr 1-28 -w words.txt

  -u          Print full URLs (each input's origin + path) instead of paths
  -l string   File of target URLs (default: stdin)
  -p string   JSON patterns file (patterns + date-formats); built-in defaults if omitted
  -w string   Wordlist file for the $word variable
  -dm         Also expand date-format patterns
  -yr string  Year range for %y  (default 2022-2026)
  -mr string  Month range for %m (default 1-12, within 1-12)
  -dr string  Day range for %d   (default 1-28, within 1-31; impossible dates such as 02-30 are skipped)
  -num string Range for $num     (default 1-5)
  -version    Print version and exit
```

## Pattern variables

| Variable | Meaning (for `https://api-v1.admin.google.com/d1/d2/file.php`) |
|---|---|
| `$ext` | all backup + compression extensions |
| `$b_ext` / `$c_ext` | backup-only / compression-only extensions |
| `$file_name` | `file.php` |
| `$file_base` / `$file_ext` | `file` / `php` |
| `$domain_name` | `google` (the registrable name: `example` for `shop.example.co.uk`) |
| `$full_domain` | `api-v1.admin.google.com` |
| `$tld` | `com` (the public suffix: `co.uk` for `shop.example.co.uk`) |
| `$subdomain` | `api`, `v1`, `api-v1`, `admin`, `api-v1.admin` |
| `$path` / `$full_path` | `d1/d2` / `d1/d2/file.php` |
| `$num` | numbers from `-num` |
| `$word` | each line of `-w` |
| `%y` `%m` `%d` | dates from `-yr` / `-mr` / `-dr` (with `-dm`) |

## Custom patterns

Pass your own with `-p patterns.json`:

```json
{
  "patterns": ["$domain_name.$ext", "$path/$word.$ext", "$file_name~"],
  "date-formats": ["$full_domain.%y-%m-%d.$ext"]
}
```

Each pattern expands over the cartesian product of its variables; output is deduplicated across all input URLs (inputs that differ only in their query string are expanded once). Patterns that need a component a URL doesn't have (e.g. `$file_name` on a root URL) are skipped for that URL. An explicit empty list (`"patterns": []`) uses no patterns of that kind instead of the defaults.

IP targets only fill `$full_domain` (`10.0.0.5.zip`); they have no domain name, TLD or subdomains.

**Size:** the defaults give a few hundred candidates per URL. `-dm` adds about 285,000 per host (5 date patterns × 1,680 dates × 34 extensions with the default ranges), so on many hosts narrow `-yr`/`-mr`/`-dr` or pass fewer date patterns with `-p`.
