-- +goose Up
-- The private release gives each principal one owner workspace. A project
-- never grants membership through a hostname or a matching property URL.
CREATE TABLE seo_workspaces (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 owner_subject text NOT NULL UNIQUE CHECK (length(owner_subject) BETWEEN 1 AND 1024),
 settings jsonb CHECK (jsonb_typeof(settings)='object'),
 settings_revision bigint NOT NULL DEFAULT 0 CHECK (settings_revision>=0),
 settings_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE seo_projects (
 workspace_id uuid NOT NULL REFERENCES seo_workspaces(id),
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 200),
 goal text NOT NULL CHECK(length(goal)<=4096),
 scope_changed_at timestamptz NOT NULL DEFAULT now(),
 scenario text NOT NULL CHECK(length(scenario)<=128),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision>0),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 deleted_at timestamptz,
 PRIMARY KEY(workspace_id,id)
);
CREATE TABLE seo_properties (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 url text NOT NULL CHECK(length(url) BETWEEN 1 AND 4096),
 is_primary boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES seo_projects(workspace_id,id) ON DELETE CASCADE,
 UNIQUE(workspace_id,project_id,url)
);
CREATE UNIQUE INDEX seo_primary_property ON seo_properties(workspace_id,project_id) WHERE is_primary;
CREATE TABLE seo_records (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind ~ '^[a-zA-Z0-9_.-]{1,100}$'),
 key text NOT NULL CHECK(key ~ '^[a-zA-Z0-9_.-]{1,100}$'),
 revision bigint NOT NULL CHECK(revision>0),
 schema_version integer NOT NULL DEFAULT 1 CHECK(schema_version>0),
 data jsonb CHECK(jsonb_typeof(data)='object'),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,project_id,kind,key,revision),
 FOREIGN KEY(workspace_id,project_id) REFERENCES seo_projects(workspace_id,id) ON DELETE CASCADE
);
CREATE TABLE seo_activity (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 sequence bigint GENERATED ALWAYS AS IDENTITY,
 action text NOT NULL CHECK(action IN ('create','update','delete','restore','save','remove','export')),
 kind text NOT NULL,
 key text NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,project_id,sequence),
 FOREIGN KEY(workspace_id,project_id) REFERENCES seo_projects(workspace_id,id) ON DELETE CASCADE
);
ALTER TABLE seo_workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_workspaces FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_owner ON seo_workspaces USING(owner_subject=current_setting('opt.actor',true));
ALTER TABLE seo_projects ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_projects FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_member ON seo_projects USING(workspace_id::text=current_setting('opt.tenant',true)
 AND EXISTS(SELECT FROM seo_workspaces w WHERE w.id=workspace_id));
ALTER TABLE seo_properties ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_properties FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_scoped ON seo_properties USING(workspace_id::text=current_setting('opt.tenant',true)
 AND project_id::text=current_setting('opt.project',true)
 AND EXISTS(SELECT FROM seo_projects p WHERE p.workspace_id=seo_properties.workspace_id AND p.id=seo_properties.project_id));
ALTER TABLE seo_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_records FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_scoped ON seo_records USING(workspace_id::text=current_setting('opt.tenant',true)
 AND project_id::text=current_setting('opt.project',true)
 AND EXISTS(SELECT FROM seo_projects p WHERE p.workspace_id=seo_records.workspace_id AND p.id=seo_records.project_id));
ALTER TABLE seo_activity ENABLE ROW LEVEL SECURITY;
ALTER TABLE seo_activity FORCE ROW LEVEL SECURITY;
CREATE POLICY seo_scoped ON seo_activity USING(workspace_id::text=current_setting('opt.tenant',true)
 AND project_id::text=current_setting('opt.project',true)
 AND EXISTS(SELECT FROM seo_projects p WHERE p.workspace_id=seo_activity.workspace_id AND p.id=seo_activity.project_id));
