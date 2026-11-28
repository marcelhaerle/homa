package jobs

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CronSchedule represents a parsed standard 5-field cron expression (minute hour dom month dow).
type CronSchedule struct {
	minute [60]bool
	hour   [24]bool
	dom    [32]bool // 1..31
	month  [13]bool // 1..12
	dow    [7]bool  // 0..6 (Sunday=0)
	domAny bool
	dowAny bool
}

// ParseCron parses a standard 5-field cron expression (minute hour day-of-month month day-of-week).
// Supports *, */step, ranges (a-b), stepped ranges (a-b/step), comma lists, and Sunday as 0 or 7.
func ParseCron(expr string) (CronSchedule, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return CronSchedule{}, fmt.Errorf("%w: cron expression must have exactly 5 fields (minute hour day-of-month month day-of-week)", ErrValidation)
	}

	var sched CronSchedule
	if err := parseCronField(fields[0], 0, 59, false, sched.minute[:]); err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid minute field %q: %w", ErrValidation, fields[0], err)
	}
	if err := parseCronField(fields[1], 0, 23, false, sched.hour[:]); err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid hour field %q: %w", ErrValidation, fields[1], err)
	}
	if err := parseCronField(fields[2], 1, 31, false, sched.dom[:]); err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid day-of-month field %q: %w", ErrValidation, fields[2], err)
	}
	if err := parseCronField(fields[3], 1, 12, false, sched.month[:]); err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid month field %q: %w", ErrValidation, fields[3], err)
	}
	if err := parseCronField(fields[4], 0, 6, true, sched.dow[:]); err != nil {
		return CronSchedule{}, fmt.Errorf("%w: invalid day-of-week field %q: %w", ErrValidation, fields[4], err)
	}

	sched.domAny = fields[2] == "*"
	sched.dowAny = fields[4] == "*"
	return sched, nil
}

// Next returns the earliest UTC time strictly after after that matches the schedule.
func (c CronSchedule) Next(after time.Time) (time.Time, error) {
	candidate := after.UTC().Truncate(time.Minute).Add(time.Minute)
	// Search up to 4 years forward (handles leap years like Feb 29).
	limit := candidate.AddDate(4, 0, 0)

	for candidate.Before(limit) {
		if !c.month[int(candidate.Month())] {
			candidate = time.Date(candidate.Year(), candidate.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.dayMatches(candidate) {
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day()+1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !c.hour[candidate.Hour()] {
			candidate = candidate.Add(time.Hour).Truncate(time.Hour)
			continue
		}
		if !c.minute[candidate.Minute()] {
			candidate = candidate.Add(time.Minute)
			continue
		}
		return candidate, nil
	}
	return time.Time{}, fmt.Errorf("%w: cron expression has no matching time within 4 years", ErrValidation)
}

func (c CronSchedule) dayMatches(t time.Time) bool {
	domMatch := c.dom[t.Day()]
	dowMatch := c.dow[int(t.Weekday())]
	if c.domAny && c.dowAny {
		return true
	}
	if c.domAny {
		return dowMatch
	}
	if c.dowAny {
		return domMatch
	}
	return domMatch || dowMatch
}

func parseCronField(field string, minVal, maxVal int, allowSevenAsZero bool, dst []bool) error {
	parts := strings.Split(field, ",")
	for _, part := range parts {
		if part == "" {
			return fmt.Errorf("empty list element")
		}
		rangePart, stepPart, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			parsedStep, err := strconv.Atoi(stepPart)
			if err != nil || parsedStep < 1 {
				return fmt.Errorf("invalid step %q", stepPart)
			}
			step = parsedStep
		}

		var start, end int
		switch {
		case rangePart == "*":
			start = minVal
			end = maxVal
		case strings.Contains(rangePart, "-"):
			loStr, hiStr, ok := strings.Cut(rangePart, "-")
			if !ok {
				return fmt.Errorf("invalid range %q", rangePart)
			}
			lo, err := parseCronBound(loStr, minVal, maxVal, allowSevenAsZero)
			if err != nil {
				return err
			}
			hi, err := parseCronBound(hiStr, minVal, maxVal, allowSevenAsZero)
			if err != nil {
				return err
			}
			if lo > hi {
				return fmt.Errorf("range start %d exceeds end %d", lo, hi)
			}
			start, end = lo, hi
		default:
			val, err := parseCronBound(rangePart, minVal, maxVal, allowSevenAsZero)
			if err != nil {
				return err
			}
			start = val
			if hasStep {
				end = maxVal
			} else {
				end = val
			}
		}

		for v := start; v <= end; v += step {
			idx := v
			if allowSevenAsZero && idx == 7 {
				idx = 0
			}
			dst[idx] = true
		}
	}
	return nil
}

func parseCronBound(raw string, minVal, maxVal int, allowSevenAsZero bool) (int, error) {
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid number %q", raw)
	}
	if allowSevenAsZero && v == 7 {
		return 7, nil
	}
	if v < minVal || v > maxVal {
		return 0, fmt.Errorf("value %d out of range [%d..%d]", v, minVal, maxVal)
	}
	return v, nil
}
