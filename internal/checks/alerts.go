package checks

import (
	"fmt"
	"strings"
	"time"

	"homa/internal/webhooks"
)

func checkPayloadMap(chk Check, health HealthState) map[string]any {
	return map[string]any{
		"id":                chk.ID,
		"name":              chk.Name,
		"type":              string(chk.Type),
		"target":            chk.Target,
		"health":            string(health),
		"failure_threshold": chk.FailureThreshold,
		"success_threshold": chk.SuccessThreshold,
	}
}

func buildUnhealthyWebhookEvent(
	chk Check,
	result CheckResult,
	isReminder bool,
	downtime time.Duration,
	occurredAt time.Time,
) webhooks.Event {
	failingConds := make([]map[string]any, 0, len(result.ConditionResults))
	failingParts := make([]string, 0, len(result.ConditionResults))
	for _, cr := range result.ConditionResults {
		if cr.Passed {
			continue
		}
		failingConds = append(failingConds, map[string]any{
			"field":    cr.Field,
			"operator": cr.Operator,
			"expected": cr.Expected,
			"observed": cr.Observed,
		})
		failingParts = append(failingParts, fmt.Sprintf("%s %s %s (observed: %s)", cr.Field, cr.Operator, cr.Expected, cr.Observed))
	}

	title := fmt.Sprintf("Check unhealthy: %s", chk.Name)
	if isReminder {
		title = fmt.Sprintf("Check still unhealthy (reminder): %s", chk.Name)
	}

	var msg strings.Builder
	if isReminder {
		fmt.Fprintf(&msg, "Check %q (%s %s) is still unhealthy", chk.Name, chk.Type, chk.Target)
		if downtime > 0 {
			fmt.Fprintf(&msg, " (down for %s)", formatDowntime(downtime))
		}
		msg.WriteString(".")
	} else {
		fmt.Fprintf(&msg, "Check %q (%s %s) became unhealthy after %d consecutive failures.", chk.Name, chk.Type, chk.Target, chk.ConsecutiveFailures)
	}
	if len(failingParts) > 0 {
		fmt.Fprintf(&msg, " Failing conditions: %s.", strings.Join(failingParts, "; "))
	}
	if strings.TrimSpace(result.ErrorMessage) != "" {
		fmt.Fprintf(&msg, " Error: %s.", strings.TrimSpace(result.ErrorMessage))
	}

	checkMap := checkPayloadMap(chk, HealthUnhealthy)
	checkMap["consecutive_failures"] = chk.ConsecutiveFailures

	data := map[string]any{
		"check":              checkMap,
		"failing_conditions": failingConds,
		"response_time_ms":   result.ResponseTimeMS,
		"is_reminder":        isReminder,
	}
	if strings.TrimSpace(result.ErrorMessage) != "" {
		data["error_message"] = strings.TrimSpace(result.ErrorMessage)
	}
	if isReminder && downtime > 0 {
		data["downtime_seconds"] = int64(downtime.Seconds())
		data["downtime"] = formatDowntime(downtime)
	}

	return webhooks.Event{
		Type:      webhooks.EventCheckUnhealthy,
		Title:     title,
		Message:   msg.String(),
		Severity:  webhooks.SeverityError,
		Timestamp: occurredAt.UTC(),
		Data:      data,
	}
}

func buildRecoveredWebhookEvent(
	chk Check,
	result CheckResult,
	unhealthySince *time.Time,
	recoveredAt time.Time,
) webhooks.Event {
	downtime := time.Duration(0)
	if unhealthySince != nil && recoveredAt.After(*unhealthySince) {
		downtime = recoveredAt.Sub(*unhealthySince).Truncate(time.Second)
	}
	downtimeStr := formatDowntime(downtime)

	msg := fmt.Sprintf(
		"Check %q (%s %s) recovered after %s of downtime (%d consecutive passing runs).",
		chk.Name, chk.Type, chk.Target, downtimeStr, chk.ConsecutiveSuccesses,
	)

	checkMap := checkPayloadMap(chk, HealthHealthy)
	checkMap["consecutive_successes"] = chk.ConsecutiveSuccesses

	data := map[string]any{
		"check":            checkMap,
		"downtime_seconds": int64(downtime.Seconds()),
		"downtime":         downtimeStr,
		"recovered_at":     recoveredAt.UTC().Format(time.RFC3339),
		"response_time_ms": result.ResponseTimeMS,
	}
	if unhealthySince != nil {
		data["unhealthy_since"] = unhealthySince.UTC().Format(time.RFC3339)
	}

	return webhooks.Event{
		Type:      webhooks.EventCheckRecovered,
		Title:     fmt.Sprintf("Check recovered: %s", chk.Name),
		Message:   msg,
		Severity:  webhooks.SeverityInfo,
		Timestamp: recoveredAt.UTC(),
		Data:      data,
	}
}

func formatDowntime(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	return d.Truncate(time.Second).String()
}
