CREATE TABLE IF NOT EXISTS campaigns (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  status TEXT NOT NULL,
  scenario_names TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS campaign_evidence_refs (
  campaign_id TEXT NOT NULL REFERENCES campaigns(id),
  ref TEXT NOT NULL,
  PRIMARY KEY (campaign_id, ref)
);

CREATE TABLE IF NOT EXISTS campaign_slots (
  campaign_id TEXT NOT NULL REFERENCES campaigns(id),
  channel TEXT NOT NULL,
  format TEXT NOT NULL,
  capacity INTEGER NOT NULL CHECK (capacity >= 0),
  reserved INTEGER NOT NULL DEFAULT 0 CHECK (reserved >= 0),
  PRIMARY KEY (campaign_id, channel, format),
  CHECK (reserved <= capacity)
);

-- Rehearsal and evaluation work may retain claim history, but must never
-- enter the production queue. An ordinary campaign title is not provenance.
CREATE VIEW IF NOT EXISTS campaign_work_scopes AS
SELECT c.id AS campaign_id,
 CASE
  WHEN EXISTS (SELECT 1 FROM campaign_slots s WHERE s.campaign_id=c.id AND s.channel='eval') THEN 'evaluation'
  WHEN EXISTS (SELECT 1 FROM campaign_slots s WHERE s.campaign_id=c.id AND s.channel='fixture') THEN 'fixture'
  -- The original custody check predated the fixture channel. Match the
  -- audited campaign AND its originating execution, never a title prefix.
  WHEN c.id='f6ad7dda-57f1-4057-bac6-2c65c26e58a4' AND EXISTS
       (SELECT 1 FROM campaign_evidence_refs e WHERE e.campaign_id=c.id
        AND e.ref='plan-manager:execution:e85d5f2d-486b-47e1-a765-bb78d6f624d5') THEN 'fixture'
  ELSE 'production'
 END AS work_scope
FROM campaigns c;
