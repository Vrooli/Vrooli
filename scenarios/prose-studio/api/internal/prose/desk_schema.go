package prose

// This installation owns one private SQLite store. Never select an owner
// from request headers, query strings or imported data.
const deskOwner = "local"

const deskSchema = `
CREATE TABLE IF NOT EXISTS desk_projects(
 owner TEXT NOT NULL,id TEXT NOT NULL,title TEXT NOT NULL,artwork TEXT NOT NULL,format TEXT NOT NULL,
 pinned INTEGER NOT NULL DEFAULT 0, archived INTEGER NOT NULL DEFAULT 0, unfiled INTEGER NOT NULL DEFAULT 0,
 generation INTEGER NOT NULL DEFAULT 1,updated_at TEXT NOT NULL,PRIMARY KEY(owner,id));
CREATE TABLE IF NOT EXISTS desk_pieces(
 owner TEXT NOT NULL,id TEXT NOT NULL,project_id TEXT NOT NULL,position INTEGER NOT NULL,cut INTEGER NOT NULL DEFAULT 0,
 generation INTEGER NOT NULL,head_id TEXT NOT NULL,title TEXT NOT NULL,format TEXT NOT NULL,text TEXT NOT NULL,
 words INTEGER NOT NULL,run_id TEXT NOT NULL,version INTEGER NOT NULL,updated_at TEXT NOT NULL,
 brief TEXT NOT NULL DEFAULT '',voice TEXT NOT NULL DEFAULT '',situation TEXT NOT NULL DEFAULT '',source TEXT NOT NULL DEFAULT '',
 session TEXT NOT NULL DEFAULT '',reviewed_id TEXT NOT NULL DEFAULT '',reviewed_generation INTEGER NOT NULL DEFAULT 0,
 review_note TEXT NOT NULL DEFAULT '',PRIMARY KEY(owner,id));
CREATE INDEX IF NOT EXISTS desk_outline ON desk_pieces(owner,project_id,position);
CREATE INDEX IF NOT EXISTS desk_run ON desk_pieces(owner,run_id);
CREATE TABLE IF NOT EXISTS desk_versions(
 owner TEXT NOT NULL,id TEXT NOT NULL,piece_id TEXT NOT NULL,title TEXT NOT NULL,format TEXT NOT NULL,text TEXT NOT NULL,
 label TEXT NOT NULL,actor TEXT NOT NULL,created_at TEXT NOT NULL,parent_id TEXT NOT NULL,restore_id TEXT NOT NULL,
 run_id TEXT NOT NULL,version INTEGER NOT NULL,brief TEXT NOT NULL DEFAULT '',voice TEXT NOT NULL DEFAULT '',
 situation TEXT NOT NULL DEFAULT '',source TEXT NOT NULL DEFAULT '',PRIMARY KEY(owner,id));
CREATE INDEX IF NOT EXISTS desk_history ON desk_versions(owner,piece_id);
CREATE TABLE IF NOT EXISTS desk_notes(
 owner TEXT NOT NULL,id TEXT NOT NULL,piece_id TEXT NOT NULL,revision_id TEXT NOT NULL,text TEXT NOT NULL,quote TEXT NOT NULL,
 created_at TEXT NOT NULL,resolved INTEGER NOT NULL DEFAULT 0,peer_id TEXT NOT NULL DEFAULT '',reason TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(owner,id));
CREATE INDEX IF NOT EXISTS desk_margin ON desk_notes(owner,piece_id,resolved);
CREATE INDEX IF NOT EXISTS desk_peer ON desk_notes(owner,peer_id,resolved);
CREATE TABLE IF NOT EXISTS desk_origins(
 owner TEXT NOT NULL,kind TEXT NOT NULL,source_id TEXT NOT NULL,part TEXT NOT NULL,piece_id TEXT NOT NULL,
 PRIMARY KEY(owner,kind,source_id,part));
CREATE TABLE IF NOT EXISTS desk_operations(
 seq INTEGER PRIMARY KEY AUTOINCREMENT,owner TEXT NOT NULL,key TEXT NOT NULL,digest TEXT NOT NULL,
 result TEXT NOT NULL,created_at TEXT NOT NULL,UNIQUE(owner,key));
CREATE TABLE IF NOT EXISTS desk_intake(owner TEXT PRIMARY KEY,generation INTEGER NOT NULL,draft TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS desk_projected(owner TEXT NOT NULL,run_id TEXT NOT NULL,PRIMARY KEY(owner,run_id));
CREATE TABLE IF NOT EXISTS desk_projection_issues(owner TEXT NOT NULL,run_id TEXT NOT NULL,reason TEXT NOT NULL,PRIMARY KEY(owner,run_id));
CREATE TABLE IF NOT EXISTS desk_schema(version INTEGER PRIMARY KEY);
INSERT OR IGNORE INTO desk_schema VALUES(1);
CREATE TABLE IF NOT EXISTS desk_destinations(
 owner TEXT NOT NULL,piece_id TEXT NOT NULL,kind TEXT NOT NULL,source_id TEXT NOT NULL,
 document_id TEXT NOT NULL,base_id TEXT NOT NULL,digest TEXT NOT NULL,
 PRIMARY KEY(owner,piece_id));
CREATE TABLE IF NOT EXISTS desk_returns(
 owner TEXT NOT NULL,operation_key TEXT NOT NULL,piece_id TEXT NOT NULL,revision_id TEXT NOT NULL,
 base_id TEXT NOT NULL,result_id TEXT NOT NULL DEFAULT '',PRIMARY KEY(owner,operation_key));
INSERT OR IGNORE INTO desk_schema VALUES(2);
`
