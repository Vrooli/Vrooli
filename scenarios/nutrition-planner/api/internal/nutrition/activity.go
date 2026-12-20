package nutrition

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Activity is a movement journal entry. Energy is entered by the user and
// never contributes to intake totals or changes a nutrition target.
type Activity struct {
	ID          string  `json:"id"`
	Date        string  `json:"date"`
	Description string  `json:"description"`
	EnergyKcal  *string `json:"energyKcal,omitempty"`
}

var activityEnergy = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,3})?$`)
var activityID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)
var ErrInvalidActivity = errors.New("activity requires an id, a valid date, a description of 1 to 500 characters and optional nonnegative decimal kcal")

func (a Activity) Validate() error {
	_, err := time.Parse(time.DateOnly, a.Date)
	if err != nil || !activityID.MatchString(a.ID) || strings.TrimSpace(a.Description) == "" || utf8.RuneCountInString(a.Description) > 500 || (a.EnergyKcal != nil && !activityEnergy.MatchString(*a.EnergyKcal)) {
		return ErrInvalidActivity
	}
	return nil
}

type ActivityStore struct{ db intakeSQLExecutor }

func NewActivityStore(db intakeSQLExecutor) *ActivityStore { return &ActivityStore{db} }

func (s *ActivityStore) Record(ctx context.Context, ws string, a Activity) (Activity, error) {
	a.Description = strings.TrimSpace(a.Description)
	if err := a.Validate(); err != nil {
		return Activity{}, err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO nutrition_activities(workspace_id,id,event_date,description,energy_kcal) VALUES(?,?,?,?,?)
 ON CONFLICT(workspace_id,id) DO UPDATE SET event_date=excluded.event_date, description=excluded.description, energy_kcal=excluded.energy_kcal`, ws, a.ID, a.Date, a.Description, a.EnergyKcal)
	return a, err
}

func (s *ActivityStore) Delete(ctx context.Context, ws, id string) (Activity, error) {
	if !activityID.MatchString(id) {
		return Activity{}, ErrInvalidActivity
	}
	var a Activity
	err := s.db.QueryRowContext(ctx, `DELETE FROM nutrition_activities WHERE workspace_id=? AND id=? RETURNING id,event_date,description,energy_kcal`, ws, id).Scan(&a.ID, &a.Date, &a.Description, &a.EnergyKcal)
	return a, err
}

func (s *ActivityStore) List(ctx context.Context, ws, date string) ([]Activity, error) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return nil, ErrInvalidActivity
	}
	return s.list(ctx, ws, date)
}

func (s *ActivityStore) All(ctx context.Context, ws string) ([]Activity, error) {
	return s.list(ctx, ws, "")
}

func (s *ActivityStore) list(ctx context.Context, ws, date string) ([]Activity, error) {
	q := `SELECT id,event_date,description,energy_kcal FROM nutrition_activities WHERE workspace_id=?`
	args := []any{ws}
	if date != "" {
		q += " AND event_date=?"
		args = append(args, date)
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY event_date,rowid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Activity{}
	for rows.Next() {
		var a Activity
		if err := rows.Scan(&a.ID, &a.Date, &a.Description, &a.EnergyKcal); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}
