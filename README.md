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
cat katana.txt | backupwords | httpx -mc 200
cat urls.txt  | backupwords -dm -yr 2022-2026 -mr 1-12 -dr 1-28 -w words.txt

  -l string   File of target URLs (default: stdin)
  -p string   JSON patterns file (patterns + date-formats); built-in defaults if omitted
  -w string   Wordlist file for the $word variable
  -dm         Also expand date-format patterns
  -yr string  Year range for %y  (default 2022-2026)
  -mr string  Month range for %m (default 1-12)
  -dr string  Day range for %d   (default 1-28)
  -num string Range for $num     (default 1-5)
  -version    Print version and exit
```

## Pattern variables

| Variable | Meaning (for `https://api-v1.admin.google.com/d1/d2/file.php`) |
|---|---|
| `$ext` | all backup + compression extensions |
| `$b_ext` / `$c_ext` | backup-only / compression-only extensions |
| `$file_name` | `file.php` |
| `$domain_name` | `google` |
| `$full_domain` | `api-v1.admin.google.com` |
| `$tld` | `com` |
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

Each pattern expands over the cartesian product of its variables; output is deduplicated across all input URLs. Patterns that need a component a URL doesn't have (e.g. `$file_name` on a root URL) are skipped for that URL.
