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
cat wp.txt    | backupwords -cms wordpress -u | httpx -mc 200 -silent   # wp-config.php.bak, wp-config.php.1, ...

  -u          Print full URLs (each input's origin + path) instead of paths
  -l string   File of target URLs (default: stdin)
  -p string   JSON patterns file (patterns + date-formats); built-in defaults if omitted
  -w string   Wordlist file for the $word variable
  -cms string Add a CMS's config/log names to $word: wordpress, joomla, drupal (comma-separated)
  -dm         Also expand date-format patterns
  -dd         Same as -dm (BackupKiller's "use the default date formats" flag)
  -yr string  Year range for %y  (default 2022-2026)
  -mr string  Month range for %m (default 1-12, within 1-12)
  -dr string  Day range for %d   (default 1-28, within 1-31; impossible dates such as 02-30 are skipped)
  -num string Range for $num     (default 1-5; -nr is the same flag)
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
| `$path` / `$full_path` | `d1/d2` / `d1/d2/file.php` (for a page at the root, `$path/...` patterns give root-level names: `$path/$word` → `backup`) |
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

The defaults include numbered copies (`$file_name.$num`, `$word.$num`: `index.php.1`, `wp-config.php.2`). With `-cms`, these words join `$word` (on top of `-w` or the built-in list):

| CMS | Words |
|---|---|
| `wordpress` | `wp-config`, `wp-config.php`, `error_log`, `error` |
| `joomla` | `configuration`, `configuration.php`, `error_log`, `error` |
| `drupal` | `settings`, `settings.php`, `sites/default/settings.php`, `error_log`, `error` |

IP targets only fill `$full_domain` (`10.0.0.5.zip`); they have no domain name, TLD or subdomains.

**Size:** the defaults give roughly 800–1,600 candidates per URL. `-dm` adds about 220,000 per URL with the default ranges (four full-date patterns × 1,680 dates × 33 extensions), so on many hosts narrow `-yr`/`-mr`/`-dr` or pass fewer date patterns with `-p`.

## License

MIT, see [LICENSE](LICENSE). The default filename patterns and words come from [BackupKiller](https://github.com/Q0120S/BackupKiller), also MIT; its copyright notice is kept in the licence file.
