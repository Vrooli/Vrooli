# Outreach sequences

Complete branching scripts, stored as data. Never sends; every node carries `send_guard: artifact_only; never enqueue or send` (or the SC2 equivalent).

- Authored v1 sequences (`aquila-*.json`, `o14-*.json`, `o2-*.json`) use `vrooli.outreach.sequence/v1` with outbound nodes, follow-ups, close and the full 22-class branch library in `nodes` plus the shared reference in `universal-branches.json`.
- `scryr/*.json` are the five SCRYR SC2-v6 strategies copied from `~/.vrooli/research/topics/scryr-campaigns/work/SC2/sequences/`. They retain their `scryr.sequence.v1` shape (4 outbound `nodes` + 24 `reply_branches`). The `claims_register` pointer inside those files is relative to the original SC2 work package; the claims register lives in the SCRYR research topic runs evidence and is referenced from the campaign evidence, not from this data copy. SHA-256 hashes of this durable copy are in `docs/marketing/evidence/outreach/2026-12-15/sequence-hashes.json`.
- `sequence-index.json` is the copied SC2 index (historical pointers only); use campaign `sequence_ids` for the durable mapping.

To add a sequence: follow `docs/marketing/playbooks/conversation-trees.md`, give every reply class an exit and suppression path, keep the personalization contract explicit, and run `python3 scenarios/content-desk/scripts/outreach.py validate`.

Operational routing: `python3 scenarios/content-desk/scripts/outreach.py reply route --campaign <id> --lead <id> --text "..."` classifies a reply into the 22 classes, selects the exact branch node (or the universal fallback), renders only verified/operator tokens, and stages a draft response in `outreach/responses/` and `outreach.db` for operator review. It never sends and never stores raw reply bodies in the repository.
