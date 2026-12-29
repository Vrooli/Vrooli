# Film folder template

`tools/media-production/film.py init <dir> --film-id <id> --title "<title>"` creates a film project from this template's contract:

```
<film_id>/
  film.manifest.json          single source of truth for a render (vrooli.media.film/v1)
  checksums.sha256            sealed hashes for source/derived inputs
  .project/
    naming.json               naming patterns from templates/video/craft/film/folder.json
    lint.json                 rule ids and domains the folder is linted against
  00_brief/                   script, storyboard, shot list, style notes
  10_source/                  immutable originals (video, voice, music, sfx, art, fonts)
  20_audio/                   derived (voice, music, sfx, stems, mix)
  30_text/                    sidecar captions, overlays and translations
  40_timeline/                cut.otio, markers.json
  50_picture/                 silent picture masters (frames, video, reference)
  60_deliver/<destination>/   muxed deliveries plus _archive/
  70_qc/                      lint, loudness, sync and render records
  src/                        renderer project
```

The directory names, naming patterns and required stems come from `templates/video/craft/film/folder.json` and `templates/video/craft/film/stems.json`; they are data, not hardcoded in the CLI.
