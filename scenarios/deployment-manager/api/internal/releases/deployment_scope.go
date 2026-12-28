package releases

// DeploymentScopes groups revisions by the server they name. A failed update
// can precede the owner receipt, while a first order only acquires a durable
// deployment ID after that receipt. Never infer a server from a region alone.
// Non-cloud and pre-identity records keep their original profile/channel scope.
const DeploymentScopes = `
 destination_scopes AS (
  SELECT destination_revision_id,
    CASE json_extract(canonical_json,'$.kind')
      WHEN 'cloud' THEN 'cloud:' || nullif(json_extract(canonical_json,'$.destination_id'),'')
      WHEN 'cloud-provision' THEN 'order:' || destination_revision_id
      ELSE '' END AS scope
  FROM release_destination_revisions
 ), release_scopes AS (
  SELECT r.id, COALESCE('cloud:' || nullif(r.deployment_id,''), d.scope,
                       'revision:' || nullif(r.destination_revision_id,''), '') AS scope
  FROM releases r LEFT JOIN destination_scopes d ON d.destination_revision_id=r.destination_revision_id
 )`

// ReviewScopes also resolves a first order once its own release acquired a
// server. A missing binding must never borrow another review's deployment.
const ReviewScopes = DeploymentScopes + `,
 assigned AS (
  SELECT readiness_review_key, profile_id, channel, destination_revision_id,
         'cloud:' || min(deployment_id) AS scope
    FROM releases WHERE readiness_review_key IS NOT NULL AND nullif(deployment_id,'') IS NOT NULL
   GROUP BY readiness_review_key, profile_id, channel, destination_revision_id
  HAVING count(DISTINCT deployment_id)=1
 ), review_scopes AS (
  SELECT v.review_key, v.scenario, v.profile_id, v.channel, v.targets_json,
         COALESCE(a.scope, d.scope, 'revision:' || b.destination_revision_id, '') AS scope
    FROM readiness_reviews v
    LEFT JOIN readiness_review_release_bindings b ON b.review_key=v.review_key
    LEFT JOIN destination_scopes d ON d.destination_revision_id=b.destination_revision_id
    LEFT JOIN assigned a ON a.readiness_review_key=v.review_key AND a.profile_id=v.profile_id
         AND a.channel=v.channel AND a.destination_revision_id=b.destination_revision_id
 )`
