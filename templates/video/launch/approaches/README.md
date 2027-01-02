# Extension approaches

This folder holds optional extra launch approaches added with:

```bash
python3 tools/media-production/launch_director.py new-approach <id> --name "<Name>"
```

Each `<id>.json` record is discovered beside the base registry in
`templates/video/launch/approaches.json`. Add an approach record when a
materially different launch direction recurs; do not fork the base registry for
a one-off. After adding an approach, run `launch_director.py validate`,
`video_registry.py sync-skills` and re-sync Video Studio registries.
