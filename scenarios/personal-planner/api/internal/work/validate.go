package work

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxTitleRunes       = 300
	maxDescriptionRunes = 20000
	maxReasonRunes      = 200
	maxSteps            = 100
	maxStepRunes        = 300
)

func normalizeTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", ErrInvalidWorkItem{"title", "required"}
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return "", ErrInvalidWorkItem{"title", "must be 300 characters or fewer"}
	}
	return title, nil
}

func validateDescription(description string) error {
	if utf8.RuneCountInString(description) > maxDescriptionRunes {
		return ErrInvalidWorkItem{"description", "must be 20000 characters or fewer"}
	}
	return nil
}

func validateEffortMinutes(minutes int) error {
	if minutes < 0 {
		return ErrInvalidWorkItem{"remaining_minutes", "must be non-negative"}
	}
	if minutes > math.MaxInt32 {
		return ErrInvalidWorkItem{"remaining_minutes", "exceeds the supported effort range"}
	}
	return nil
}

func validateKind(kind Kind) error {
	if !kind.Valid() {
		return ErrInvalidWorkItem{"kind", "choose deep, admin, errand or other"}
	}
	return nil
}

// validateOptionalDate accepts "" or a civil YYYY-MM-DD date.
func validateOptionalDate(field, value string) error {
	if value == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, value); err != nil {
		return ErrInvalidWorkItem{field, "must be YYYY-MM-DD"}
	}
	return nil
}

func normalizeReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxReasonRunes {
		return "", ErrInvalidWorkItem{"reason", "must be 200 characters or fewer"}
	}
	return reason, nil
}

func validateIdempotencyKey(key string, required bool) error {
	if required && key == "" {
		return ErrInvalidWorkItem{"idempotency_key", "required"}
	}
	if len(key) > 128 || strings.TrimSpace(key) != key {
		return ErrInvalidWorkItem{"idempotency_key", "must be at most 128 bytes without surrounding whitespace"}
	}
	return nil
}

func validatePlacement(p *Placement, remaining int) error {
	if p == nil {
		return nil
	}
	if p.LocalDate == "" {
		return ErrInvalidWorkItem{"placement.local_date", "required"}
	}
	if err := validateOptionalDate("placement.local_date", p.LocalDate); err != nil {
		return err
	}
	if p.StartMinutes != nil && (*p.StartMinutes < 0 || *p.StartMinutes >= 1440) {
		return ErrInvalidWorkItem{"placement.start_minutes", "must be within the day"}
	}
	if remaining < 1 {
		return ErrInvalidWorkItem{"remaining_minutes", "give an estimate to reserve a day"}
	}
	if p.StartMinutes != nil && *p.StartMinutes+remaining > 1440 {
		return ErrInvalidWorkItem{"placement.start_minutes", "the work must end within the day"}
	}
	return nil
}

func normalizeSteps(steps []Step) ([]Step, error) {
	if len(steps) > maxSteps {
		return nil, ErrInvalidWorkItem{"steps", "keep at most 100 steps"}
	}
	seen := map[string]bool{}
	out := make([]Step, 0, len(steps))
	for _, step := range steps {
		step.Title = strings.TrimSpace(step.Title)
		if step.Title == "" || utf8.RuneCountInString(step.Title) > maxStepRunes {
			return nil, ErrInvalidWorkItem{"steps", "each step needs a title of at most 300 characters"}
		}
		if step.ID != "" {
			if seen[step.ID] {
				return nil, ErrInvalidWorkItem{"steps", "step ids must be unique"}
			}
			seen[step.ID] = true
		}
		out = append(out, step)
	}
	return out, nil
}
