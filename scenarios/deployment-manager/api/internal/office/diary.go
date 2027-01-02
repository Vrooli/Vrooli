package office

import (
	"context"
	"time"
)

type Entry struct {
	Audience string `json:"audience,omitempty"`
	Category string `json:"category,omitempty"`
	At       string `json:"at"`
	Actor    string `json:"actor"`
	Event    string `json:"event"`
	Source   string `json:"source"`
	App      string `json:"app,omitempty"`
	Shop     string `json:"shop,omitempty"`
	Profile  string `json:"profile,omitempty"`
	Action   string `json:"action,omitempty"`
	Outcome  string `json:"outcome,omitempty"`
	Version  string `json:"version,omitempty"`
	Mine     bool   `json:"mine,omitempty"`
}

// The diary and reminders are two views of the same receipts. Weekly
// reminders must survive a burst of unrelated activity. Keep one recent
// occurrence per subject and outcome, without copying device evidence,
// checkout details, notes or operator credentials into the response.
const activityQuery = `
WITH activity(at,actor,event,seq,source,app,shop,profile,action,outcome,version,audience) AS (
 SELECT at,actor,event,seq,'office','','','','','','','' FROM office_diary
 UNION ALL
 SELECT json_extract(receipt,'$.at'),'','',seq,'shop',app,shop,
 coalesce(json_extract(request,'$.profile'),''),
 coalesce(json_extract(request,'$.action'),''),
 coalesce(json_extract(receipt,'$.state'),'unknown'),
 coalesce(json_extract(request,'$.version'),''),coalesce(json_extract(request,'$.audience'),'') FROM shop_calls
 UNION ALL
 SELECT json_extract(result,'$.created_at'),'A shopper','',seq,'shopper',app,shop,'','check',
 coalesce(json_extract(result,'$.disposition'),'unknown'),coalesce(version,''),'' FROM shopper_walks
), ordered AS (
 SELECT *,row_number() OVER (ORDER BY julianday(at) DESC,seq DESC,source) AS position,
 CASE
 WHEN source='shopper' AND outcome IN ('failed','degraded') THEN 'shopper'
 WHEN source='shop' AND outcome='refused' THEN 'refusal'
 WHEN source='shop' AND outcome IN ('withdrawn','closed','halted','not_sure') THEN 'shop'
 ELSE '' END AS category
 FROM activity WHERE julianday(at) IS NOT NULL
), recent AS (
 SELECT min(position) AS position FROM ordered
 WHERE category<>'' AND julianday(at) BETWEEN julianday(?)-7 AND julianday(?)
 GROUP BY app,shop,profile,action,outcome,version,audience
)
SELECT at,actor,event,source,app,shop,profile,action,outcome,version,audience,category,
 position<=100, recent.position IS NOT NULL
 FROM ordered LEFT JOIN recent USING(position)
 WHERE position<=100 OR recent.position IS NOT NULL ORDER BY position`

func (s *Service) readActivity(ctx context.Context, v *View) error {
	now := s.now().UTC().Format(time.RFC3339Nano)
	rows, err := s.db.QueryContext(ctx, activityQuery, now, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	names := map[string]string{}
	for _, shop := range s.catalog {
		names[shop.ID] = shop.Name
	}
	for rows.Next() {
		var e Entry
		var diary, remind bool
		if err := rows.Scan(&e.At, &e.Actor, &e.Event, &e.Source, &e.App, &e.Shop, &e.Profile, &e.Action, &e.Outcome, &e.Version, &e.Audience, &e.Category, &diary, &remind); err != nil {
			return err
		}
		if e.Source != "office" {
			name := names[e.Shop]
			if name == "" {
				name = e.Shop
			}
			if e.Source == "shopper" {
				e.Event = walkDescription[e.Outcome]
				if e.Event == "" {
					e.Event = "Check incomplete"
				}
				e.Event += " at " + name
			} else {
				e.Actor = name
				e.Event = shopDescription[e.Outcome]
				if e.Audience == "first_ten" && e.Outcome == "halted" {
					e.Event = "Trial stopped"
				}
				if e.Event == "" {
					e.Event = "Check the receipt"
				}
			}
		}
		if diary {
			v.Diary = append(v.Diary, e)
		}
		if remind {
			v.Reminders = append(v.Reminders, e)
		}
	}
	return rows.Err()
}

var walkDescription = map[string]string{
	"pass": "Finished the customer check", "failed": "Turned back", "degraded": "Found a problem",
	"unavailable": "Could not start the check", "unsupported": "Could not test this device", "not_run": "Did not run the check",
}
var shopDescription = map[string]string{
	"working": "Work started", "ready": "Ready for review", "ready_to_send": "Ready to send",
	"small_test": "Trial accepted", "waiting": "Waiting for confirmation", "in_review": "Under review",
	"refused": "Sent the change back", "listed": "Listed for download", "partly_open": "Limited rollout",
	"open": "Available for download", "halted": "Delivery paused", "withdrawn": "Download withdrawn",
	"closed": "Download closed", "stuck": "Work stopped", "needs_you": "Needs your attention", "not_sure": "Could not confirm the change",
}
