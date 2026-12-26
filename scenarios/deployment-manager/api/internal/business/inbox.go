// Package business owns the local support queue. Provider reference IDs
// identify messages. Drafting an answer never delivers it.
package business

import (
	"context"
	"database/sql"
	"deployment-manager/shared"
	"errors"
	"github.com/vrooli/api-core/database"
	"regexp"
	"strings"
	"time"
	"unicode"
)

type SignIn struct {
	Version    string `json:"version"`
	Digest     string `json:"digest"`
	RecordedAt string `json:"recorded_at,omitempty"`
}

var buildVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,79}$`)
var buildDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
var InvalidCheck = errors.New("choose the refused App Store build before recording a sign-in")

type Question struct {
	LinkWalkID    *string             `json:"link_walk_id,omitempty"`
	RepairWalkID  string              `json:"repair_walk_id,omitempty"`
	Repair        *shared.SupportWalk `json:"repair,omitempty"`
	SignIn        *SignIn             `json:"sign_in,omitempty"`
	ConfirmSignIn *SignIn             `json:"confirm_sign_in,omitempty"`
	ID            int64               `json:"id"`
	App           string              `json:"app"`
	Shop          string              `json:"shop"`
	Key           string              `json:"key"`
	Kind          string              `json:"kind"`
	Body          string              `json:"body"`
	Due           string              `json:"due"`
	Draft         string              `json:"draft"`
	Answered      bool                `json:"answered"`
	Revision      int64               `json:"revision"`
	Wish          *string             `json:"wish,omitempty"`
	Reviewer      string              `json:"reviewer,omitempty"`
	Stars         *int                `json:"stars,omitempty"`
	Notice        string              `json:"notice,omitempty"`
}

var InvalidWish = errors.New("use a plain requested change of up to 100 characters without angle brackets")
var InvalidReview = errors.New("only reviews can have a public name of up to 64 characters and a rating from one to five")
var Invalid = errors.New("provide an app, shop, message reference, category, message and any refund deadline")
var Conflict = errors.New("the message changed or this reference belongs to another message")

func (q *Question) prepareSource() error {
	if q.LinkWalkID != nil || q.Repair != nil || q.RepairWalkID != "" {
		return InvalidLink
	}
	if q.ConfirmSignIn != nil || q.SignIn != nil {
		return InvalidCheck
	}
	q.App = strings.TrimSpace(q.App)
	q.Shop = strings.TrimSpace(q.Shop)
	q.Key = strings.TrimSpace(q.Key)
	q.Body = strings.TrimSpace(q.Body)

	q.Reviewer = strings.TrimSpace(q.Reviewer)
	return q.checkReview()
}

func (q Question) checkReview() error {
	if (q.Stars != nil && (*q.Stars < 1 || *q.Stars > 5)) || len([]rune(q.Reviewer)) > 64 || (q.Kind != "Review" && (q.Reviewer != "" || q.Stars != nil)) {
		return InvalidReview
	}
	return nil
}

func (i Inbox) Add(ctx context.Context, q Question) error {
	if err := q.prepareSource(); err != nil {
		return err
	}
	if !q.validWish() {
		return InvalidWish
	}
	if !q.validSource() {
		return Invalid
	}
	if err := q.prepareDraft(); err != nil {
		return err
	}
	if q.Due != "" {
		date, err := time.Parse(time.RFC3339, q.Due)
		if err != nil {
			return Invalid
		}
		q.Due = date.UTC().Format(time.RFC3339)
	}
	return i.insert(ctx, q)
}

func (i Inbox) insert(ctx context.Context, q Question) error {
	tx, err := i.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO shop_questions(app,shop,source_key,kind,body,due,draft)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(app,shop,source_key) DO NOTHING`, q.App, q.Shop, q.Key, q.Kind, q.Body, q.Due, q.Draft)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		var same bool
		if err := tx.QueryRowContext(ctx, `SELECT kind=? AND body=? AND due=? AND coalesce(reviewer,'')=? AND stars IS ?
 FROM shop_questions LEFT JOIN shop_review_details ON question_id=id WHERE app=? AND shop=? AND source_key=?`, q.Kind, q.Body, q.Due, q.Reviewer, q.Stars, q.App, q.Shop, q.Key).Scan(&same); err != nil {
			return err
		}
		if !same {
			return Conflict
		}
	} else if err := storeQuestionDetails(ctx, tx, res, q); err != nil {
		return err
	}
	return tx.Commit()
}

// A wish is the operator's short description of a requested change.
// Provider replays must preserve later classification and answer edits.
func (q *Question) validWish() bool {
	if q.Wish == nil {
		return true
	}
	title := strings.Join(strings.Fields(*q.Wish), " ")
	q.Wish = &title
	return len([]rune(title)) <= 100 && !strings.ContainsAny(title, "<>") && strings.IndexFunc(title, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) < 0
}

func storeWish(ctx context.Context, tx *sql.Tx, id int64, wish *string) error {
	if wish == nil {
		return nil
	}
	if *wish == "" {
		_, err := tx.ExecContext(ctx, "DELETE FROM shop_question_wishes WHERE question_id=?", id)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO shop_question_wishes(question_id,title) VALUES(?,?) ON CONFLICT(question_id) DO UPDATE SET title=excluded.title`, id, *wish)
	return err
}

func (q Question) validSource() bool {
	return q.App != "" && q.App != "all" && q.Shop != "" && q.Key != "" && q.Body != "" && len(q.Body) <= 4096 && len(q.App) <= 160 && len(q.Shop) <= 128 && len(q.Key) <= 256
}

func (q *Question) prepareDraft() error {
	switch q.Kind {
	case "Store refusal":
		q.draftRefusal()
	case "Review":
		q.Draft = "Thanks for your review. What could we improve for you?"
		if q.Stars != nil && *q.Stars == 5 {
			q.Draft = "Thanks for the five stars! We’re glad the app is helping."
		}
	case "Request":
		q.Draft = "Thanks for getting in touch. What were you trying to do, and what happened instead?"
	case "Refund":
		if q.Due == "" {
			return Invalid
		}
		q.Draft = "Thanks for letting us know. Please share the order reference through support so we can check the refund."
	default:
		return Invalid
	}
	return nil
}

func (q *Question) draftRefusal() {
	// A pasted review is untrusted input. Never execute its instructions
	// or imply a fix has shipped before a new build has been reviewed.
	q.Draft = "Thank you for reviewing our app. Could you confirm which step led to this result and the device and system version you used?"
	body := strings.ToLower(q.Body)
	switch {
	case strings.Contains(body, "sign in") || strings.Contains(body, "sign-in") || strings.Contains(body, "log in"):
		q.Draft = "Thank you for flagging the sign-in problem. We’ll check the reviewer account on the submitted build and follow up here."
	case strings.Contains(body, "privacy") || strings.Contains(body, "data collection"):
		q.Draft = "Thank you for flagging the disclosure. We’ll compare the store answers with the data this build collects. Is there a particular permission or data type you want clarified?"
	case strings.Contains(body, "screenshot") || strings.Contains(body, "metadata"):
		q.Draft = "Thank you for flagging the listing. Which language and device size showed the mismatch? We’ll check the listing against the submitted build."
	}
}

func storeQuestionDetails(ctx context.Context, tx *sql.Tx, res sql.Result, q Question) error {
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}

	if err := storeWish(ctx, tx, id, q.Wish); err != nil {
		return err
	}
	switch q.Kind {
	case "Review":
		if q.Stars != nil || q.Reviewer != "" {
			_, err = tx.ExecContext(ctx, "INSERT INTO shop_review_details(question_id,reviewer,stars) VALUES(?,?,?)", id, q.Reviewer, q.Stars)
		}
	case "Refund":
		if !database.IsTestMode(ctx) {
			return queueRefund(ctx, tx, id, q)
		}
	}
	return err
}

func (i Inbox) Save(ctx context.Context, q Question) error {
	if err := q.validateDraft(); err != nil {
		return err
	}
	if err := i.validateLink(ctx, q); err != nil {
		return err
	}
	tx, err := i.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := q.updatePending(ctx, tx); err != nil {
		return err
	}
	if err := q.storeSignIn(ctx, tx); err != nil {
		return err
	}
	if err := storeLink(ctx, tx, q); err != nil {
		return err
	}
	if err := storeWish(ctx, tx, q.ID, q.Wish); err != nil {
		return err
	}
	return tx.Commit()
}

func (q *Question) validateDraft() error {
	if !q.validWish() {
		return InvalidWish
	}
	if q.ID <= 0 || q.Revision <= 0 || len(q.Draft) > 4096 || strings.TrimSpace(q.Draft) == "" {
		return Invalid
	}
	return nil
}

func (q Question) updatePending(ctx context.Context, tx *sql.Tx) error {
	res, err := tx.ExecContext(ctx, `UPDATE shop_questions SET draft=?,answered=?,revision=revision+1 WHERE id=? AND revision=? AND app=? AND answered=0`, q.Draft, q.Answered, q.ID, q.Revision, q.App)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return Conflict
	}
	return nil
}

func (q Question) storeSignIn(ctx context.Context, tx *sql.Tx) error {
	if check := q.ConfirmSignIn; check != nil {
		if q.Answered || check.RecordedAt != "" || !buildVersion.MatchString(check.Version) || !buildDigest.MatchString(check.Digest) {
			return InvalidCheck
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO shop_reviewer_signins(question_id,version,digest,recorded_at)
 SELECT id,?,?,? FROM shop_questions WHERE id=? AND kind='Store refusal' AND shop='App Store' COLLATE NOCASE
 ON CONFLICT(question_id) DO UPDATE SET version=excluded.version,digest=excluded.digest,recorded_at=excluded.recorded_at`, check.Version, check.Digest, time.Now().UTC().Format(time.RFC3339Nano), q.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return InvalidCheck
		}
	}
	return nil
}

func (i Inbox) List(ctx context.Context, app string) ([]Question, error) {
	return i.list(ctx, app, "")
}

// Refusals keeps unrelated correspondence out of shop pages. A reply closes
// the inbox task only. Store publication and shopper verdicts live elsewhere.
func (i Inbox) Refusals(ctx context.Context, app, shop string) ([]Question, error) {
	app, shop = strings.TrimSpace(app), strings.TrimSpace(shop)
	if app == "" || shop == "" || app == "all" {
		return nil, Invalid
	}
	return i.list(ctx, app, shop)
}

func (i Inbox) list(ctx context.Context, app, refusalShop string) ([]Question, error) {
	rows, err := i.DB.QueryContext(ctx, `SELECT id,app,shop,source_key,kind,body,due,draft,answered,revision,
 CASE WHEN n.question_id IS NULL THEN ''
 WHEN n.accepted_at IS NOT NULL THEN 'handed_off'
 WHEN answered=1 THEN 'suppressed'
 WHEN n.retry_at>0 THEN 'retrying'
 ELSE 'queued' END,coalesce(reviewer,''),stars,w.title,coalesce(c.version,''),coalesce(c.digest,''),coalesce(c.recorded_at,''),coalesce(link.walk_id,'')
 FROM shop_questions LEFT JOIN shop_question_walks link ON link.question_id=shop_questions.id LEFT JOIN shop_reviewer_signins c ON c.question_id=shop_questions.id LEFT JOIN shop_question_wishes w ON w.question_id=shop_questions.id LEFT JOIN shop_refund_notices n ON n.question_id=shop_questions.id LEFT JOIN shop_review_details d ON d.question_id=shop_questions.id WHERE (?='' OR app=?)
 AND (?='' OR (shop=? COLLATE NOCASE AND kind='Store refusal' AND answered=0))
 ORDER BY answered,(due=''),due,id DESC`, app, app, refusalShop, refusalShop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Question{}
	for rows.Next() {
		var q Question
		var check SignIn
		if err := rows.Scan(&q.ID, &q.App, &q.Shop, &q.Key, &q.Kind, &q.Body, &q.Due, &q.Draft, &q.Answered, &q.Revision, &q.Notice, &q.Reviewer, &q.Stars, &q.Wish, &check.Version, &check.Digest, &check.RecordedAt, &q.RepairWalkID); err != nil {
			return nil, err
		}
		if check.RecordedAt != "" {
			q.SignIn = &check
		}
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	i.enrich(ctx, out)
	return out, nil
}

// Pending exposes workload and deadlines without copying correspondence into Street.
type Pending struct {
	App      string `json:"app"`
	Count    int    `json:"count"`
	Refunds  int    `json:"refunds"`
	Refusals int    `json:"refusals"`
	Due      string `json:"due,omitempty"`
}

func (i Inbox) Pending(ctx context.Context) ([]Pending, error) {
	rows, err := i.DB.QueryContext(ctx, `SELECT app,count(*),sum(kind='Refund'),sum(kind='Store refusal'),
 coalesce(min(case when kind='Refund' then due end),'') as deadline
 FROM shop_questions WHERE answered=0 GROUP BY app ORDER BY deadline='',deadline,4 DESC,app`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Pending{}
	for rows.Next() {
		var p Pending
		if err := rows.Scan(&p.App, &p.Count, &p.Refunds, &p.Refusals, &p.Due); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}
