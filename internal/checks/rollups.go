package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"homa/internal/db"
)

// Default retention windows and validation bounds for Check Results and hourly rollups (ADR 0004).
const (
	DefaultRawRetentionHours   = 48
	DefaultRollupRetentionDays = 90
	minRawRetentionHours       = 1
	maxRawRetentionHours       = 24 * 365 // 1 year
	minRollupRetentionDays     = 1
	maxRollupRetentionDays     = 3650 // 10 years

	retentionMetaKey = "checks.retention_settings"
)

// RetentionSettings controls how long raw Check Results and hourly rollups are retained.
type RetentionSettings struct {
	RawRetentionHours   int        `json:"raw_retention_hours"`
	RollupRetentionDays int        `json:"rollup_retention_days"`
	RollupsEnabled      bool       `json:"rollups_enabled"`
	UpdatedAt           *time.Time `json:"updated_at,omitempty"`
}

// UpdateRetentionSettingsInput applies partial updates to Check result retention settings.
type UpdateRetentionSettingsInput struct {
	RawRetentionHours   *int  `json:"raw_retention_hours,omitempty"`
	RollupRetentionDays *int  `json:"rollup_retention_days,omitempty"`
	RollupsEnabled      *bool `json:"rollups_enabled,omitempty"`
}

type storedRetentionSettings struct {
	RawRetentionHours   int  `json:"raw_retention_hours"`
	RollupRetentionDays int  `json:"rollup_retention_days"`
	RollupsEnabled      bool `json:"rollups_enabled"`
}

func defaultRetentionSettings() RetentionSettings {
	return RetentionSettings{
		RawRetentionHours:   DefaultRawRetentionHours,
		RollupRetentionDays: DefaultRollupRetentionDays,
		RollupsEnabled:      true,
	}
}

// GetRetentionSettings returns the active Check Result retention settings, falling back to defaults.
func (s *Service) GetRetentionSettings(ctx context.Context) (RetentionSettings, error) {
	settings := defaultRetentionSettings()
	if s.repo == nil {
		return settings, nil
	}

	raw, updatedAt, err := s.repo.GetMetaValue(ctx, retentionMetaKey)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return settings, nil
		}
		return RetentionSettings{}, fmt.Errorf("load check retention settings: %w", err)
	}

	var stored storedRetentionSettings
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return RetentionSettings{}, fmt.Errorf("decode check retention settings: %w", err)
	}
	if stored.RawRetentionHours >= minRawRetentionHours {
		settings.RawRetentionHours = stored.RawRetentionHours
	}
	if stored.RollupRetentionDays >= minRollupRetentionDays {
		settings.RollupRetentionDays = stored.RollupRetentionDays
	}
	settings.RollupsEnabled = stored.RollupsEnabled
	settings.UpdatedAt = updatedAt
	return settings, nil
}

// UpdateRetentionSettings validates and persists Check Result retention settings.
func (s *Service) UpdateRetentionSettings(ctx context.Context, in UpdateRetentionSettingsInput) (RetentionSettings, error) {
	if s.repo == nil {
		return RetentionSettings{}, errors.New("check repository is not configured")
	}

	current, err := s.GetRetentionSettings(ctx)
	if err != nil {
		return RetentionSettings{}, err
	}

	if in.RawRetentionHours != nil {
		if *in.RawRetentionHours < minRawRetentionHours || *in.RawRetentionHours > maxRawRetentionHours {
			return RetentionSettings{}, fmt.Errorf("%w: raw_retention_hours must be between %d and %d", ErrInvalidInput, minRawRetentionHours, maxRawRetentionHours)
		}
		current.RawRetentionHours = *in.RawRetentionHours
	}
	if in.RollupRetentionDays != nil {
		if *in.RollupRetentionDays < minRollupRetentionDays || *in.RollupRetentionDays > maxRollupRetentionDays {
			return RetentionSettings{}, fmt.Errorf("%w: rollup_retention_days must be between %d and %d", ErrInvalidInput, minRollupRetentionDays, maxRollupRetentionDays)
		}
		current.RollupRetentionDays = *in.RollupRetentionDays
	}
	if in.RollupsEnabled != nil {
		current.RollupsEnabled = *in.RollupsEnabled
	}

	payload, err := json.Marshal(storedRetentionSettings{
		RawRetentionHours:   current.RawRetentionHours,
		RollupRetentionDays: current.RollupRetentionDays,
		RollupsEnabled:      current.RollupsEnabled,
	})
	if err != nil {
		return RetentionSettings{}, fmt.Errorf("encode check retention settings: %w", err)
	}

	now := s.clock().UTC()
	if err := s.repo.UpsertMetaValue(ctx, retentionMetaKey, string(payload), now); err != nil {
		return RetentionSettings{}, fmt.Errorf("save check retention settings: %w", err)
	}
	current.UpdatedAt = &now
	return current, nil
}

// RetentionRunResult summarizes one execution of Check Result rollup and pruning maintenance.
type RetentionRunResult struct {
	RolledUpBuckets  int       `json:"rolled_up_buckets"`
	PrunedRawResults int64     `json:"pruned_raw_results"`
	PrunedRollups    int64     `json:"pruned_rollups"`
	RanAt            time.Time `json:"ran_at"`
}

type rollupBucketKey struct {
	checkID     string
	bucketStart time.Time
}

type rollupAccumulator struct {
	total  int64
	passed int64
	failed int64
	minMS  int64
	maxMS  int64
	sumMS  int64
}

func accumulateResults(rows []db.CheckResultRecord) rollupAccumulator {
	acc := rollupAccumulator{
		minMS: rows[0].ResponseTimeMS,
		maxMS: rows[0].ResponseTimeMS,
	}
	for _, r := range rows {
		acc.total++
		if r.Passed {
			acc.passed++
		} else {
			acc.failed++
		}
		if r.ResponseTimeMS < acc.minMS {
			acc.minMS = r.ResponseTimeMS
		}
		if r.ResponseTimeMS > acc.maxMS {
			acc.maxMS = r.ResponseTimeMS
		}
		acc.sumMS += r.ResponseTimeMS
	}
	return acc
}

// RunRetentionMaintenance rolls up completed hours of raw Check Results into hourly aggregates
// (when enabled) and prunes expired raw results and rollups. Health state and transitions are never pruned.
func (s *Service) RunRetentionMaintenance(ctx context.Context) (RetentionRunResult, error) {
	now := s.clock().UTC()
	out := RetentionRunResult{RanAt: now}
	if s.results == nil {
		return out, nil
	}

	settings, err := s.GetRetentionSettings(ctx)
	if err != nil {
		return RetentionRunResult{}, err
	}

	rawCutoff := now.Add(-time.Duration(settings.RawRetentionHours) * time.Hour)
	rollupCutoff := now.Add(-time.Duration(settings.RollupRetentionDays) * 24 * time.Hour).Truncate(time.Hour)
	completedHourCutoff := now.Truncate(time.Hour)

	if settings.RollupsEnabled {
		rawRows, err := s.results.ListCheckResultsBefore(ctx, completedHourCutoff)
		if err != nil {
			return RetentionRunResult{}, fmt.Errorf("list raw check results for rollup: %w", err)
		}

		// Load recorded gaps per Check so runs inside gap periods are excluded from rollups too.
		gapsByCheck := make(map[string][]timeInterval)
		buckets := make(map[rollupBucketKey][]db.CheckResultRecord)
		keys := make([]rollupBucketKey, 0)
		for _, rec := range rawRows {
			bucketStart := rec.CheckedAt.UTC().Truncate(time.Hour)
			if bucketStart.Before(rollupCutoff) {
				continue
			}
			gaps, loaded := gapsByCheck[rec.CheckID]
			if !loaded && s.repo != nil {
				if gapRows, gapErr := s.repo.ListCheckGapsSince(ctx, rec.CheckID, rollupCutoff); gapErr == nil {
					gaps = buildMergedGapIntervals(gapRows, db.CheckRecord{}, now)
				}
				gapsByCheck[rec.CheckID] = gaps
			}
			if timestampInGap(rec.CheckedAt.UTC(), gaps) {
				continue
			}
			key := rollupBucketKey{checkID: rec.CheckID, bucketStart: bucketStart}
			if _, exists := buckets[key]; !exists {
				keys = append(keys, key)
			}
			buckets[key] = append(buckets[key], rec)
		}

		for _, key := range keys {
			acc := accumulateResults(buckets[key])
			existing, getErr := s.results.GetCheckResultRollup(ctx, key.checkID, key.bucketStart)
			if getErr == nil && existing.TotalCount >= acc.total {
				continue
			}
			if getErr != nil && !errors.Is(getErr, db.ErrNotFound) {
				return RetentionRunResult{}, fmt.Errorf("check existing rollup: %w", getErr)
			}

			passRate := float64(acc.passed) / float64(acc.total)
			avgMS := float64(acc.sumMS) / float64(acc.total)
			if err := s.results.UpsertCheckResultRollup(ctx, db.CheckResultRollupRecord{
				CheckID:           key.checkID,
				BucketStart:       key.bucketStart,
				TotalCount:        acc.total,
				PassedCount:       acc.passed,
				FailedCount:       acc.failed,
				PassRate:          passRate,
				MinResponseTimeMS: acc.minMS,
				AvgResponseTimeMS: avgMS,
				MaxResponseTimeMS: acc.maxMS,
			}); err != nil {
				return RetentionRunResult{}, fmt.Errorf("upsert check result rollup: %w", err)
			}
			out.RolledUpBuckets++
		}
	}

	prunedRaw, err := s.results.DeleteCheckResultsBefore(ctx, rawCutoff)
	if err != nil {
		return RetentionRunResult{}, fmt.Errorf("prune raw check results: %w", err)
	}
	out.PrunedRawResults = prunedRaw

	prunedRollups, err := s.results.DeleteCheckResultRollupsBefore(ctx, rollupCutoff)
	if err != nil {
		return RetentionRunResult{}, fmt.Errorf("prune check result rollups: %w", err)
	}
	out.PrunedRollups = prunedRollups

	return out, nil
}

const (
	metricsWindow24h   = "24h"
	metricsWindow7d    = "7d"
	metricsWindow30d   = "30d"
	maxSparklinePoints = 24
	maxRawChartPoints  = 60
)

type timeInterval struct {
	start time.Time
	end   time.Time
}

// GetCheckMetrics computes 24h, 7d, and 30d uptime windows (combining raw results and hourly rollups,
// excluding gap periods) and a chronological response-time series for the requested window.
func (s *Service) GetCheckMetrics(ctx context.Context, checkID, window string) (CheckMetrics, error) {
	rec, err := s.repo.GetCheckByID(ctx, strings.TrimSpace(checkID))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return CheckMetrics{}, ErrNotFound
		}
		return CheckMetrics{}, err
	}

	window = normalizeMetricsWindow(window)
	now := s.clock().UTC()
	rec, err = s.reconcileExpiredSnooze(ctx, rec, now)
	if err != nil {
		return CheckMetrics{}, err
	}

	return s.computeCheckMetrics(ctx, rec, window, now)
}

func normalizeMetricsWindow(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case metricsWindow7d:
		return metricsWindow7d
	case metricsWindow30d:
		return metricsWindow30d
	default:
		return metricsWindow24h
	}
}

func (s *Service) attachCheckMetricsSummary(ctx context.Context, chk *Check, rec db.CheckRecord, now time.Time) {
	if s.results == nil || s.repo == nil {
		return
	}
	metrics, err := s.computeCheckMetrics(ctx, rec, metricsWindow24h, now)
	if err != nil {
		return
	}
	chk.Uptime = &CheckUptimeSummary{
		Uptime24h: metrics.Uptime24h.UptimePercent,
		Uptime7d:  metrics.Uptime7d.UptimePercent,
		Uptime30d: metrics.Uptime30d.UptimePercent,
	}

	points := metrics.LatencyPoints
	if len(points) == 0 && (metrics.Uptime30d.TotalCount > 0) {
		if m30, err := s.computeCheckMetrics(ctx, rec, metricsWindow30d, now); err == nil {
			points = m30.LatencyPoints
		}
	}
	if len(points) > maxSparklinePoints {
		points = points[len(points)-maxSparklinePoints:]
	}
	if len(points) > 0 {
		spark := make([]CheckSparklinePoint, 0, len(points))
		for _, pt := range points {
			spark = append(spark, CheckSparklinePoint{
				Timestamp:      pt.Timestamp,
				ResponseTimeMS: pt.AvgResponseTimeMS,
				Passed:         pt.PassRate >= 0.5,
			})
		}
		chk.Sparkline = spark
	}
}

func (s *Service) computeCheckMetrics(ctx context.Context, rec db.CheckRecord, window string, now time.Time) (CheckMetrics, error) {
	since30d := now.Add(-30 * 24 * time.Hour)
	since7d := now.Add(-7 * 24 * time.Hour)
	since24h := now.Add(-24 * time.Hour)

	var rawRows []db.CheckResultRecord
	var rollupRows []db.CheckResultRollupRecord
	var err error
	if s.results != nil {
		rawRows, err = s.results.ListCheckResultsSince(ctx, rec.ID, since30d)
		if err != nil {
			return CheckMetrics{}, fmt.Errorf("list check results for metrics: %w", err)
		}
		rollupRows, err = s.results.ListCheckResultRollupsSince(ctx, rec.ID, since30d.Truncate(time.Hour))
		if err != nil {
			return CheckMetrics{}, fmt.Errorf("list check rollups for metrics: %w", err)
		}
	}

	var gapRows []db.CheckGapRecord
	if s.repo != nil {
		gapRows, err = s.repo.ListCheckGapsSince(ctx, rec.ID, since30d)
		if err != nil {
			return CheckMetrics{}, fmt.Errorf("list check gaps for metrics: %w", err)
		}
	}

	gaps := buildMergedGapIntervals(gapRows, rec, now)
	settings, _ := s.GetRetentionSettings(ctx)
	rawCutoff := now.Add(-time.Duration(settings.RawRetentionHours) * time.Hour)

	u24, pts24 := computeWindowStats(metricsWindow24h, since24h, now, rawCutoff, rawRows, rollupRows, gaps, true)
	u7, pts7 := computeWindowStats(metricsWindow7d, since7d, now, rawCutoff, rawRows, rollupRows, gaps, false)
	u30, pts30 := computeWindowStats(metricsWindow30d, since30d, now, rawCutoff, rawRows, rollupRows, gaps, false)

	selectedPoints := pts24
	switch window {
	case metricsWindow7d:
		selectedPoints = pts7
	case metricsWindow30d:
		selectedPoints = pts30
	}
	if selectedPoints == nil {
		selectedPoints = []CheckLatencyPoint{}
	}

	out := CheckMetrics{
		CheckID:       rec.ID,
		Window:        window,
		Uptime24h:     u24,
		Uptime7d:      u7,
		Uptime30d:     u30,
		LatencyPoints: selectedPoints,
	}

	if len(selectedPoints) > 0 {
		minMS := selectedPoints[0].MinResponseTimeMS
		maxMS := selectedPoints[0].MaxResponseTimeMS
		var weightedSum float64
		var totalCount int64
		for _, pt := range selectedPoints {
			if pt.MinResponseTimeMS < minMS {
				minMS = pt.MinResponseTimeMS
			}
			if pt.MaxResponseTimeMS > maxMS {
				maxMS = pt.MaxResponseTimeMS
			}
			weightedSum += pt.AvgResponseTimeMS * float64(pt.TotalCount)
			totalCount += pt.TotalCount
		}
		out.MinResponseTimeMS = &minMS
		out.MaxResponseTimeMS = &maxMS
		if totalCount > 0 {
			avg := roundToTwoDecimals(weightedSum / float64(totalCount))
			out.AvgResponseTimeMS = &avg
		}
	}

	return out, nil
}

func buildMergedGapIntervals(rows []db.CheckGapRecord, rec db.CheckRecord, now time.Time) []timeInterval {
	intervals := make([]timeInterval, 0, len(rows)+1)
	for _, g := range rows {
		start := g.StartedAt.UTC()
		end := g.EndedAt.UTC()
		if end.After(start) {
			intervals = append(intervals, timeInterval{start: start, end: end})
		}
	}
	if rec.PausedSince != nil && isPausedAt(rec.Enabled, rec.SnoozeUntil, now) {
		start := rec.PausedSince.UTC()
		if now.After(start) {
			intervals = append(intervals, timeInterval{start: start, end: now})
		}
	}
	if len(intervals) <= 1 {
		return intervals
	}
	sort.Slice(intervals, func(i, j int) bool {
		return intervals[i].start.Before(intervals[j].start)
	})
	merged := []timeInterval{intervals[0]}
	for _, iv := range intervals[1:] {
		last := &merged[len(merged)-1]
		if !iv.start.After(last.end) {
			if iv.end.After(last.end) {
				last.end = iv.end
			}
		} else {
			merged = append(merged, iv)
		}
	}
	return merged
}

func computeGapSeconds(gaps []timeInterval, windowStart, now time.Time) int64 {
	var total time.Duration
	for _, g := range gaps {
		start := g.start
		if start.Before(windowStart) {
			start = windowStart
		}
		end := g.end
		if end.After(now) {
			end = now
		}
		if end.After(start) {
			total += end.Sub(start)
		}
	}
	return int64(total.Seconds())
}

func timestampInGap(ts time.Time, gaps []timeInterval) bool {
	for _, g := range gaps {
		if ts.After(g.start) && ts.Before(g.end) {
			return true
		}
	}
	return false
}

func bucketCoveredByGap(bucketStart time.Time, gaps []timeInterval) bool {
	bucketEnd := bucketStart.Add(time.Hour)
	for _, g := range gaps {
		if !g.start.After(bucketStart) && !g.end.Before(bucketEnd) {
			return true
		}
	}
	return false
}

func computeWindowStats(
	windowName string,
	windowStart, now, rawCutoff time.Time,
	rawRows []db.CheckResultRecord,
	rollupRows []db.CheckResultRollupRecord,
	gaps []timeInterval,
	allowPerResultPoints bool,
) (CheckUptimeWindow, []CheckLatencyPoint) {
	rawByBucket := make(map[time.Time][]db.CheckResultRecord)
	totalRawInWindow := 0
	for _, r := range rawRows {
		ts := r.CheckedAt.UTC()
		if ts.Before(windowStart) || ts.After(now) {
			continue
		}
		if timestampInGap(ts, gaps) {
			continue
		}
		b := ts.Truncate(time.Hour)
		rawByBucket[b] = append(rawByBucket[b], r)
		totalRawInWindow++
	}

	windowStartBucket := windowStart.Truncate(time.Hour)
	rollupByBucket := make(map[time.Time]db.CheckResultRollupRecord)
	for _, rl := range rollupRows {
		b := rl.BucketStart.UTC().Truncate(time.Hour)
		if b.Before(windowStartBucket) || b.After(now) {
			continue
		}
		if !b.Add(time.Hour).After(windowStart) {
			continue
		}
		if bucketCoveredByGap(b, gaps) {
			continue
		}
		rollupByBucket[b] = rl
	}

	bucketSet := make(map[time.Time]struct{}, len(rawByBucket)+len(rollupByBucket))
	for b := range rawByBucket {
		bucketSet[b] = struct{}{}
	}
	for b := range rollupByBucket {
		bucketSet[b] = struct{}{}
	}
	buckets := make([]time.Time, 0, len(bucketSet))
	for b := range bucketSet {
		buckets = append(buckets, b)
	}
	sort.Slice(buckets, func(i, j int) bool {
		return buckets[i].Before(buckets[j])
	})

	useIndividualRaw := allowPerResultPoints && totalRawInWindow <= maxRawChartPoints

	var totalCount, passedCount, failedCount int64
	points := make([]CheckLatencyPoint, 0, len(buckets))

	for _, b := range buckets {
		raws := rawByBucket[b]
		rl, hasRollup := rollupByBucket[b]

		// Use rollup when raw rows were pruned (none left, or bucket straddles rawCutoff and was partially pruned).
		// Never override exact in-window raw rows on the partial boundary hour with a full-hour rollup.
		isPartialBoundaryHour := b.Equal(windowStartBucket) && windowStart.After(windowStartBucket)
		useRollup := hasRollup && (len(raws) == 0 || (!isPartialBoundaryHour && b.Before(rawCutoff) && rl.TotalCount > int64(len(raws))))
		if useRollup {
			totalCount += rl.TotalCount
			passedCount += rl.PassedCount
			failedCount += rl.FailedCount
			points = append(points, CheckLatencyPoint{
				Timestamp:         rl.BucketStart.UTC(),
				MinResponseTimeMS: rl.MinResponseTimeMS,
				AvgResponseTimeMS: roundToTwoDecimals(rl.AvgResponseTimeMS),
				MaxResponseTimeMS: rl.MaxResponseTimeMS,
				TotalCount:        rl.TotalCount,
				PassedCount:       rl.PassedCount,
				PassRate:          rl.PassRate,
				Source:            "rollup",
			})
			continue
		}

		if len(raws) == 0 {
			continue
		}

		acc := accumulateResults(raws)
		totalCount += acc.total
		passedCount += acc.passed
		failedCount += acc.failed

		if useIndividualRaw {
			for _, r := range raws {
				pr := 0.0
				pCount := int64(0)
				if r.Passed {
					pr = 1.0
					pCount = 1
				}
				points = append(points, CheckLatencyPoint{
					Timestamp:         r.CheckedAt.UTC(),
					MinResponseTimeMS: r.ResponseTimeMS,
					AvgResponseTimeMS: float64(r.ResponseTimeMS),
					MaxResponseTimeMS: r.ResponseTimeMS,
					TotalCount:        1,
					PassedCount:       pCount,
					PassRate:          pr,
					Source:            "raw",
				})
			}
		} else {
			points = append(points, CheckLatencyPoint{
				Timestamp:         b,
				MinResponseTimeMS: acc.minMS,
				AvgResponseTimeMS: roundToTwoDecimals(float64(acc.sumMS) / float64(acc.total)),
				MaxResponseTimeMS: acc.maxMS,
				TotalCount:        acc.total,
				PassedCount:       acc.passed,
				PassRate:          float64(acc.passed) / float64(acc.total),
				Source:            "raw",
			})
		}
	}

	win := CheckUptimeWindow{
		Window:      windowName,
		TotalCount:  totalCount,
		PassedCount: passedCount,
		FailedCount: failedCount,
		GapSeconds:  computeGapSeconds(gaps, windowStart, now),
	}
	if totalCount > 0 {
		pct := roundToTwoDecimals((float64(passedCount) / float64(totalCount)) * 100.0)
		win.UptimePercent = &pct
	}
	return win, points
}

func roundToTwoDecimals(v float64) float64 {
	return math.Round(v*100) / 100
}
