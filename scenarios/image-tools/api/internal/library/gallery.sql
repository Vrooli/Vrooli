
-- A gallery page is an indexed seek over media. Paths, albums and subjects
-- describe a picture. Losing a path can never remove it from this timeline.
CREATE INDEX IF NOT EXISTS photo_by_capture ON photo_asset(
  library_id,lifecycle_state,private,
  COALESCE(NULLIF(json_extract(metadata_json,'$.capture_time_utc'),''),imported_at),id
);
CREATE INDEX IF NOT EXISTS photo_by_import ON photo_asset(library_id,lifecycle_state,private,imported_at,id);
CREATE INDEX IF NOT EXISTS photo_by_size ON photo_asset(library_id,lifecycle_state,private,size_bytes,id);
-- Summary reads visible videos and favorites separately from the byte total.
-- Both sets are sparse. Neither needs an extra entry per ordinary photograph.
CREATE INDEX IF NOT EXISTS photo_visible_videos ON photo_asset(library_id,lifecycle_state,private,media_kind)
  WHERE media_kind='video' AND lifecycle_state='active' AND private=0;
CREATE INDEX IF NOT EXISTS photo_favorites ON photo_asset_review(library_id,favorite,asset_id) WHERE favorite=1;
CREATE INDEX IF NOT EXISTS photo_by_digest ON photo_asset(sha256);

CREATE VIRTUAL TABLE IF NOT EXISTS photo_search USING fts5(body, tokenize='unicode61 remove_diacritics 2');
CREATE VIEW IF NOT EXISTS photo_search_document AS
SELECT a.id,a.seq,
  a.original_path || ' ' || a.metadata_json || ' ' || a.words || ' ' || a.things_json || ' ' ||
  COALESCE((SELECT group_concat(relative_path,' ') FROM photo_asset_location WHERE library_id=a.library_id AND asset_id=a.id),'') || ' ' ||
  COALESCE((SELECT note FROM photo_asset_review WHERE library_id=a.library_id AND asset_id=a.id),'') || ' ' ||
  COALESCE((SELECT group_concat(s.label,' ') FROM photo_asset_subject x JOIN photo_subject s ON s.id=x.subject_id WHERE x.asset_id=a.id),'') || ' ' ||
  COALESCE((SELECT group_concat(s.label,' ') FROM photo_album_asset x JOIN photo_album s ON s.id=x.album_id WHERE x.library_id=a.library_id AND x.asset_id=a.id),'') || ' ' ||
  COALESCE((SELECT group_concat(t.label,' ') FROM photo_asset_tag x JOIN photo_tag t ON t.id=x.tag_id WHERE x.asset_id=a.id AND x.removed_at IS NULL AND x.review_state<>'rejected'),'') || ' ' ||
  COALESCE((SELECT categories_json FROM photo_asset_category_override WHERE asset_id=a.id AND library_id=a.library_id),
           (SELECT group_concat(category,' ') FROM photo_category_suggestion WHERE asset_id=a.id AND library_id=a.library_id AND review_state<>'rejected'),'') AS body
FROM photo_asset a;
CREATE TRIGGER IF NOT EXISTS search_asset_delete AFTER DELETE ON photo_asset BEGIN
  DELETE FROM photo_search WHERE rowid=OLD.seq;
END;

-- Backfill on the first start only. New writes are maintained by triggers.
CREATE TABLE IF NOT EXISTS photo_index_version(version INTEGER PRIMARY KEY);
INSERT OR REPLACE INTO photo_search(rowid,body)
  SELECT seq,body FROM photo_search_document WHERE NOT EXISTS(SELECT 1 FROM photo_index_version WHERE version=1);
INSERT OR IGNORE INTO photo_index_version(version) VALUES(1);

-- A committed deletion is retried after a crash or an unavailable disk.
CREATE TABLE IF NOT EXISTS photo_erasure (
  owner_key TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  blob_ref TEXT NOT NULL,
  PRIMARY KEY(owner_key,blob_ref)
);

CREATE TABLE IF NOT EXISTS photo_analysis (
  asset_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  looker TEXT NOT NULL,
  version TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('pending','running','failed','done','off')),
  priority INTEGER NOT NULL,
  captured TEXT NOT NULL,
  failure TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(asset_id,looker),
  FOREIGN KEY(asset_id,library_id) REFERENCES photo_asset(id,library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS photo_analysis_scan ON photo_analysis(state,captured DESC,priority,asset_id);
CREATE INDEX IF NOT EXISTS photo_analysis_state ON photo_analysis(library_id,state,looker,version);
CREATE TABLE IF NOT EXISTS photo_analysis_pause (
  library_id TEXT PRIMARY KEY REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS photo_analysis_versions (
  looker TEXT PRIMARY KEY,
  version TEXT NOT NULL
);

CREATE TRIGGER IF NOT EXISTS photo_faces_enabled AFTER INSERT ON photo_library_face_policy WHEN NEW.enabled=1 BEGIN
  UPDATE photo_analysis SET state='pending' WHERE library_id=NEW.library_id AND looker='faces' AND state='off' AND failure<>'forgotten';
END;
CREATE TRIGGER IF NOT EXISTS photo_faces_changed AFTER UPDATE OF enabled ON photo_library_face_policy WHEN NEW.enabled<>OLD.enabled BEGIN
  UPDATE photo_analysis SET state=CASE WHEN NEW.enabled=1 THEN 'pending' ELSE 'off' END WHERE library_id=NEW.library_id AND looker='faces' AND failure<>'forgotten';
END;
-- Labels may predate the decision to keep animal regions. A new opt-in
-- must revisit those images even if ordinary object indexing has finished.
CREATE TRIGGER IF NOT EXISTS photo_pets_enabled AFTER INSERT ON photo_library_pet_policy WHEN NEW.enabled=1 BEGIN
  UPDATE photo_analysis SET state='pending',failure='' WHERE library_id=NEW.library_id AND looker='things' AND failure<>'forgotten';
END;
CREATE TRIGGER IF NOT EXISTS photo_pets_changed AFTER UPDATE OF enabled ON photo_library_pet_policy WHEN NEW.enabled=1 AND OLD.enabled=0 BEGIN
  UPDATE photo_analysis SET state='pending',failure='' WHERE library_id=NEW.library_id AND looker='things' AND failure<>'forgotten';
END;
CREATE INDEX IF NOT EXISTS photo_tidy_similar ON photo_asset(library_id,visual_hash,id)
  WHERE visual_hash<>'' AND lifecycle_state='active' AND private=0;
CREATE INDEX IF NOT EXISTS photo_tidy_blurry ON photo_asset(library_id,id)
  WHERE sharpness<100 AND lifecycle_state='active' AND private=0;

CREATE TABLE IF NOT EXISTS photo_pair (
  digest TEXT PRIMARY KEY,
  library_id TEXT NOT NULL REFERENCES photo_library(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS photo_linked_source ON photo_asset(blob_ref) WHERE blob_ref GLOB 'linked/*';

-- One optional owner-chosen portrait per person or pet. Unassigning a photo
-- or forgetting a person automatically erases their crop.
CREATE TABLE IF NOT EXISTS photo_subject_cover (
  subject_id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  region TEXT CHECK(region IS NULL OR json_valid(region)),
  FOREIGN KEY(asset_id,subject_id) REFERENCES photo_asset_subject(asset_id,subject_id) ON DELETE CASCADE,
  FOREIGN KEY(subject_id,library_id) REFERENCES photo_subject(id,library_id) ON DELETE CASCADE
);
