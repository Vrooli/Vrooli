package config

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/vrooli/api-core/retention"
)

// Age and size are independent limits per archive. A zero field inherits
// its manifest value. It never turns that limit off.
type RetentionConfig struct {
	Enabled               bool
	Interval              time.Duration
	KeepLatest, BatchSize int
	DefaultAge            time.Duration
	Recordings, Captures  retention.Budget
}

func (v *values) retention() RetentionConfig {
	p := RetentionConfig{
		Enabled:    v.flag("OWNER_RETENTION_ENABLED", true),
		Interval:   15 * time.Minute,
		BatchSize:  int(v.number("EVIDENCE_RETENTION_BATCH_SIZE", 2000, 1, 100000)),
		KeepLatest: int(v.number("OWNER_RETENTION_KEEP_COUNT", 0, 0, math.MaxInt)),
	}
	if raw := v.text("OWNER_RETENTION_INTERVAL", ""); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			v.errors = append(v.errors, errors.New(prefix+"OWNER_RETENTION_INTERVAL must be a positive duration"))
		} else {
			p.Interval = d
		}
	}
	age := v.text("OWNER_RETENTION_MAX_AGE", "")
	if age != "" {
		d, err := retention.ParseAge(age)
		if err != nil || d <= 0 {
			v.errors = append(v.errors, errors.New(prefix+"OWNER_RETENTION_MAX_AGE requires positive hours or days"))
		} else {
			p.DefaultAge = d
		}
	}
	limits := func(folder string) retention.Budget {
		key := folder + "_RETENTION_"
		b, err := retention.ConfigureBudget(retention.Budget{MaxAge: p.DefaultAge}, v.text(key+"MAX_AGE", ""), v.text(key+"MAX_BYTES", ""))
		if err != nil {
			v.errors = append(v.errors, fmt.Errorf("%s%sMAX_AGE and MAX_BYTES require positive bounds", prefix, key))
		}
		return b
	}
	p.Recordings = limits("RECORDINGS")
	p.Captures = limits("CAPTURES")
	return p
}
