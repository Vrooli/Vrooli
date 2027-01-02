-- +goose Up
CREATE TABLE seo_reviews (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 actor text NOT NULL,
 id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 expires_at timestamptz NOT NULL,
 brief jsonb NOT NULL,
 PRIMARY KEY(workspace_id,project_id,actor,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES seo_projects(workspace_id,id) ON DELETE CASCADE
);
CREATE TABLE seo_batches (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 actor text NOT NULL,
 id uuid NOT NULL,
 review_id uuid NOT NULL,
 request_key text NOT NULL,
 request_digest text NOT NULL,
 state text NOT NULL CHECK(state IN ('queued','running','stopping','reconciling','completed','stopped','partial','failed')),
 attempt bigint NOT NULL DEFAULT 0,
 leased_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 receipt jsonb NOT NULL,
 PRIMARY KEY(workspace_id,project_id,actor,id),
 UNIQUE(workspace_id,project_id,actor,request_key),
 UNIQUE(workspace_id,project_id,actor,review_id),
 FOREIGN KEY(workspace_id,project_id,actor,review_id) REFERENCES seo_reviews(workspace_id,project_id,actor,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX seo_project_run ON seo_batches(workspace_id,project_id)
 WHERE state IN ('queued','running','stopping','reconciling');
CREATE TABLE seo_batch_events (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 actor text NOT NULL,
 batch_id uuid NOT NULL,
 sequence bigint NOT NULL CHECK(sequence>0),
 state text NOT NULL,
 item_id text NOT NULL,
 message text NOT NULL,
 observed_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,project_id,actor,batch_id,sequence),
 FOREIGN KEY(workspace_id,project_id,actor,batch_id) REFERENCES seo_batches(workspace_id,project_id,actor,id) ON DELETE CASCADE
);
ALTER TABLE seo_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_reviews FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_scoped ON seo_reviews USING(workspace_id::text=current_setting('opt.tenant',true)
 AND project_id::text=current_setting('opt.project',true) AND actor=current_setting('opt.actor',true)
 AND EXISTS(SELECT FROM seo_projects p WHERE p.workspace_id=seo_reviews.workspace_id AND p.id=seo_reviews.project_id));
ALTER TABLE seo_batches ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_batches FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_scoped ON seo_batches USING(workspace_id::text=current_setting('opt.tenant',true)
 AND project_id::text=current_setting('opt.project',true) AND actor=current_setting('opt.actor',true)
 AND EXISTS(SELECT FROM seo_projects p WHERE p.workspace_id=seo_batches.workspace_id AND p.id=seo_batches.project_id));
ALTER TABLE seo_batch_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_batch_events FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_scoped ON seo_batch_events USING(workspace_id::text=current_setting('opt.tenant',true)
 AND project_id::text=current_setting('opt.project',true) AND actor=current_setting('opt.actor',true)
 AND EXISTS(SELECT FROM seo_projects p WHERE p.workspace_id=seo_batch_events.workspace_id AND p.id=seo_batch_events.project_id));
