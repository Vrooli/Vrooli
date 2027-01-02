# Acquisition routes

Take the first route that works. When one fails, log `Route failure · <UTC> · <route> · <first error line>` in the corpus `CHANGELOG.md` and take the next route. Put each download in its own folder under the corpus `sources/<source>/`, and record what you ran in `sources/<source>/_pipeline/README.md`.

`uvx` runs the newest release of a Python tool without installing it. Prefer it over a pinned install, because sites change faster than pins.

## Video, audio and social accounts

This covers YouTube, TikTok, Instagram, X, Vimeo, Twitch, Bilibili, SoundCloud, podcasts and about 1,800 other sites.

```bash
Y='uvx --from yt-dlp[default,curl-cffi]@latest yt-dlp --js-runtimes node'
$Y --flat-playlist -J <account-or-playlist-url> > list.json            # every item, no download
$Y --skip-download --write-info-json --write-subs --write-auto-subs \
   --sub-langs "en.*,eng.*" -o "vid/%(id)s.%(ext)s" -a urls.txt          # tier 1: metadata + captions
python3 -I <skill>/scripts/media_digest.py . --text-only                   # text/<id>.json for triage
$Y -S "res:1080" --write-info-json --write-subs --write-auto-subs --sub-langs "en.*,eng.*" \
   --download-archive done.txt --sleep-requests 1 -o "vid/%(id)s.%(ext)s" -a keep.txt   # media for kept items
python3 -I <skill>/scripts/media_digest.py . --ocr --width 720             # sheets + on-screen text
```

- Choose resolution with `-S "res:1080"`, never with `-f <format id>`. TikTok format ids carry suffixes (`bytevc1_1080p_213272-1`), so an exact id silently falls back to 576p.
- Re-run the same command to fill gaps: `--download-archive` skips finished items. TikTok sometimes answers HTTP 499, and a re-run fixes it.
- Audio only: add `-x --audio-format m4a`. No captions: transcribe with `resource-whisper` or `audio-tools`.
- Image posts and carousels (Instagram, Pinterest, X, Behance, DeviantArt, Tumblr and others): `uvx gallery-dl@latest <url>`.

## Web pages, docs and whole sites

| Need | Route |
|---|---|
| Find sources, read pages with citations | `web-search research answer "<question>" --effort l2`; `web-search search` |
| One page's text | the harness fetch tool, or `curl -sL <url>` |
| A page that renders with JavaScript | `playwright` or `google-chrome --headless --dump-dom <url>`; Claude in Chrome or `browser-automation-studio` for pages that need clicks or scrolling |
| A visual reference of a page | `google-chrome --headless=new --hide-scrollbars --window-size=1440,2400 --screenshot=out.png <url>`; `playwright screenshot --full-page` works only after `playwright install chromium` |
| A whole docs site or guide | `wget --mirror --convert-links --page-requisites --no-parent --wait=1 <url>` |
| Gone, changed or blocked | `https://web.archive.org/web/2026*/<url>`; then a search-engine cache or a mirror |

## Books, PDFs and print

| Need | Route |
|---|---|
| A PDF | `curl -L -o x.pdf <url>`. Per-page text and contact sheets for a folder of PDFs or page-image folders: `uv run --no-project --with opencv-python-headless python -I <skill>/scripts/page_digest.py <src> <out> --spreads --ocr` |
| Modern commercial interiors | read-aloud and flip-through videos through the video route; their frames show every spread |
| Book interiors (workbooks, picture books, comics) | Internet Archive (`uvx --from internetarchive ia download <id>`; full-text search at archive.org), Open Library, publishers' sample pages and "look inside" previews captured in a browser, and creators' process posts through the video route |
| Long-form fiction text | Project Gutenberg, Standard Ebooks, and Internet Archive lending previews (captured in a browser) |
| Papers | `web-search scholarly`, the arXiv API, Semantic Scholar, Unpaywall |

## Code, skills and products

| Need | Route |
|---|---|
| A repository | `git clone --depth 1 <url>`, or the tarball: `curl -L https://codeload.github.com/<o>/<r>/tar.gz/HEAD` |
| GitHub metadata without `gh` | `curl -s https://api.github.com/repos/<o>/<r>` |
| A package's source | `npm pack <pkg>`, `uvx pip download --no-deps <pkg>` |
| App Store screenshots and metadata | `curl 'https://itunes.apple.com/lookup?id=<id>&entity=software'` |
| Product screens and flows | a browser capture of the live product |

## When a route fails

| Symptom | Next route |
|---|---|
| The extractor breaks after a site change | try the nightly build, which PyPI publishes as a pre-release: `uvx --prerelease allow --from "yt-dlp[default,curl-cffi]" yt-dlp`. Then use the browser route |
| HTTP 403, 429 or a bot wall | slow down (`--sleep-requests 3 --sleep-interval 5`), keep impersonation on, then use the browser route |
| YouTube warns about the JS runtime or the n challenge | keep `--js-runtimes node`, or add deno. Missing high formats only matter for small on-screen values |
| `curl: (77) error adding trust anchors` partway through a batch | another `uvx` run replaced the cached package and its CA bundle. For batches longer than a few minutes, run `uv tool install --upgrade "yt-dlp[default,curl-cffi]"` first and call `~/.local/bin/yt-dlp` |
| YouTube says "Sign in to confirm you're not a bot" | this IP made too many requests. Pause 10–30 minutes, run one process at a time, try `--extractor-args youtube:player_client=mweb`, then use the browser route |
| The content needs a login | read it in an already signed-in browser and capture screenshots or text. Exporting cookies (`--cookies-from-browser`) needs the operator, because cookies are credentials |
| Paywalled or paid only | record it as unacquired and say what it would cost. Buying needs the operator |
| Every route fails | record the item as unacquired with each route tried, and move on |

Do not wait on a background process with `pgrep -f "<pattern>"` inside the same shell command. The pattern matches the waiting shell's own command line, so the loop never ends.
