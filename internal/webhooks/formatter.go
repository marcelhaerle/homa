package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

type formattedPayload struct {
	ContentType string
	Headers     http.Header
	Body        []byte
}

func formatPayload(
	format string,
	deliveryID string,
	event Event,
	authHeaderName string,
	decryptedSecret string,
) (formattedPayload, error) {
	ts := event.Timestamp.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	severity := strings.TrimSpace(event.Severity)
	if severity == "" {
		severity = SeverityInfo
	}

	headers := make(http.Header)
	headers.Set("User-Agent", "Homa-Webhook/1.0")
	headers.Set("X-Homa-Event", event.Type)
	headers.Set("X-Homa-Delivery", deliveryID)

	var (
		contentType string
		body        []byte
		err         error
	)

	switch format {
	case FormatGenericJSON:
		contentType = "application/json"
		envelope := map[string]any{
			"id":        deliveryID,
			"event":     event.Type,
			"title":     event.Title,
			"message":   event.Message,
			"severity":  severity,
			"timestamp": ts.Format(time.RFC3339),
			"source":    "homa",
			"data":      nonNilMap(event.Data),
		}
		body, err = json.Marshal(envelope)
		if err != nil {
			return formattedPayload{}, fmt.Errorf("marshal generic_json payload: %w", err)
		}

	case FormatNtfy:
		contentType = "text/plain; charset=utf-8"
		body = []byte(event.Message)
		headers.Set("Title", sanitizeHeaderValue(event.Title))
		headers.Set("Priority", ntfyPriority(severity))
		headers.Set("Tags", ntfyTags(event.Type, severity))

	case FormatDiscord:
		contentType = "application/json"
		embed := map[string]any{
			"title":       event.Title,
			"description": event.Message,
			"color":       discordColor(severity),
			"timestamp":   ts.Format(time.RFC3339),
			"footer": map[string]any{
				"text": "Homa • " + event.Type,
			},
		}
		if fields := discordFields(event.Data); len(fields) > 0 {
			embed["fields"] = fields
		}
		payload := map[string]any{
			"username": "Homa",
			"content":  fmt.Sprintf("**%s**\n%s", event.Title, event.Message),
			"embeds":   []map[string]any{embed},
		}
		body, err = json.Marshal(payload)
		if err != nil {
			return formattedPayload{}, fmt.Errorf("marshal discord payload: %w", err)
		}

	case FormatGotify:
		contentType = "application/json"
		payload := map[string]any{
			"title":    event.Title,
			"message":  event.Message,
			"priority": gotifyPriority(severity),
			"extras": map[string]any{
				"homa": map[string]any{
					"event":       event.Type,
					"delivery_id": deliveryID,
					"severity":    severity,
					"timestamp":   ts.Format(time.RFC3339),
					"data":        nonNilMap(event.Data),
				},
			},
		}
		body, err = json.Marshal(payload)
		if err != nil {
			return formattedPayload{}, fmt.Errorf("marshal gotify payload: %w", err)
		}

	default:
		return formattedPayload{}, fmt.Errorf("%w: unsupported payload_format %q", ErrValidation, format)
	}

	headers.Set("Content-Type", contentType)
	applyAuthHeaders(headers, format, authHeaderName, decryptedSecret, body)

	return formattedPayload{
		ContentType: contentType,
		Headers:     headers,
		Body:        body,
	}, nil
}

func applyAuthHeaders(headers http.Header, format, authHeaderName, secret string, body []byte) {
	if secret == "" {
		return
	}
	trimmedHeader := strings.TrimSpace(authHeaderName)
	if trimmedHeader != "" {
		headers.Set(trimmedHeader, secret)
		if format == FormatGenericJSON {
			headers.Set("X-Homa-Signature-256", computeHMACSHA256(secret, body))
		}
		return
	}

	switch format {
	case FormatNtfy:
		lower := strings.ToLower(secret)
		if strings.HasPrefix(lower, "bearer ") || strings.HasPrefix(lower, "basic ") {
			headers.Set("Authorization", secret)
		} else {
			headers.Set("Authorization", "Bearer "+secret)
		}
	case FormatGotify:
		headers.Set("X-Gotify-Key", secret)
	default:
		headers.Set("X-Homa-Signature-256", computeHMACSHA256(secret, body))
	}
}

func computeHMACSHA256(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func ntfyPriority(severity string) string {
	switch severity {
	case SeverityError:
		return "4"
	case SeverityWarning:
		return "4"
	default:
		return "3"
	}
}

func ntfyTags(eventType, severity string) string {
	switch eventType {
	case EventDiscoveryNewItems:
		return "homa,mag,radar"
	case EventAutomationDriftDetected:
		return "homa,warning,drift"
	case EventAutomationApplySucceeded:
		return "homa,white_check_mark,automation"
	case EventAutomationApplyFailed:
		return "homa,rotating_light,automation"
	case EventCheckUnhealthy:
		return "homa,rotating_light,check"
	case EventCheckRecovered:
		return "homa,white_check_mark,check"
	case EventWebhookTest:
		return "homa,test_tube"
	default:
		if severity == SeverityError {
			return "homa,x"
		}
		return "homa"
	}
}

func discordColor(severity string) int {
	switch severity {
	case SeverityError:
		return 15158332 // muted coral-red (#E74C3C)
	case SeverityWarning:
		return 15105570 // amber (#E67E22)
	default:
		return 3066993 // green (#2ECC71)
	}
}

func gotifyPriority(severity string) int {
	switch severity {
	case SeverityError:
		return 8
	case SeverityWarning:
		return 7
	default:
		return 5
	}
}

func discordFields(data map[string]any) []map[string]any {
	if len(data) == 0 {
		return nil
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	fields := make([]map[string]any, 0, min(len(keys), 8))
	for _, k := range keys {
		if len(fields) >= 8 {
			break
		}
		val := formatDiscordFieldValue(data[k])
		if strings.TrimSpace(val) == "" {
			continue
		}
		if len(val) > 256 {
			val = val[:253] + "..."
		}
		fields = append(fields, map[string]any{
			"name":   k,
			"value":  val,
			"inline": len(val) <= 40,
		})
	}
	return fields
}

func formatDiscordFieldValue(v any) string {
	switch v.(type) {
	case map[string]any, []map[string]any, []any:
		if raw, err := json.Marshal(v); err == nil {
			return string(raw)
		}
	}
	return fmt.Sprint(v)
}

func sanitizeHeaderValue(raw string) string {
	clean := strings.ReplaceAll(raw, "\r", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	return strings.TrimSpace(clean)
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
