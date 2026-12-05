package checks

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxHTTPBodyReadBytes = 1 << 20 // 1 MiB

type httpHeaderKV struct {
	Name  string
	Value string
}

type resolvedHTTPCredentials struct {
	AuthHeader        string
	BasicAuthSet      bool
	BasicAuthUsername string
	BasicAuthPassword string
	Headers           []httpHeaderKV
}

type probeOutcome struct {
	Connected      bool
	StatusCode     *int
	Body           string
	ResponseTimeMS int64
	ErrorMessage   string
}

func executeProbe(ctx context.Context, client *http.Client, check Check, creds resolvedHTTPCredentials) probeOutcome {
	switch check.Type {
	case CheckTypeHTTP:
		return executeHTTPProbe(ctx, client, check, creds)
	case CheckTypeTCP:
		return executeTCPProbe(ctx, check)
	default:
		return probeOutcome{
			ErrorMessage: fmt.Sprintf("unsupported check type %q", check.Type),
		}
	}
}

func executeHTTPProbe(ctx context.Context, client *http.Client, check Check, creds resolvedHTTPCredentials) probeOutcome {
	method := check.HTTPMethod
	if method == "" {
		method = http.MethodGet
	}

	req, err := http.NewRequestWithContext(ctx, method, check.Target, nil)
	if err != nil {
		return probeOutcome{ErrorMessage: fmt.Sprintf("build request: %v", err)}
	}
	req.Header.Set("User-Agent", "Homa-Check/1.0")
	for _, h := range creds.Headers {
		req.Header.Set(h.Name, h.Value)
	}
	if creds.BasicAuthSet {
		req.SetBasicAuth(creds.BasicAuthUsername, creds.BasicAuthPassword)
	}
	if creds.AuthHeader != "" {
		req.Header.Set("Authorization", creds.AuthHeader)
	}

	start := time.Now()
	resp, err := client.Do(req)
	elapsedMS := time.Since(start).Milliseconds()
	if err != nil {
		return probeOutcome{
			ResponseTimeMS: elapsedMS,
			ErrorMessage:   err.Error(),
		}
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyReadBytes))
	elapsedMS = time.Since(start).Milliseconds()
	if readErr != nil {
		code := resp.StatusCode
		return probeOutcome{
			Connected:      true,
			StatusCode:     &code,
			ResponseTimeMS: elapsedMS,
			ErrorMessage:   fmt.Sprintf("read response body: %v", readErr),
		}
	}

	code := resp.StatusCode
	return probeOutcome{
		Connected:      true,
		StatusCode:     &code,
		Body:           string(bodyBytes),
		ResponseTimeMS: elapsedMS,
	}
}

func executeTCPProbe(ctx context.Context, check Check) probeOutcome {
	var dialer net.Dialer
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", check.Target)
	elapsedMS := time.Since(start).Milliseconds()
	if err != nil {
		return probeOutcome{
			Connected:      false,
			ResponseTimeMS: elapsedMS,
			ErrorMessage:   err.Error(),
		}
	}
	_ = conn.Close()
	return probeOutcome{
		Connected:      true,
		ResponseTimeMS: elapsedMS,
	}
}

func evaluateConditions(checkType CheckType, conditions []Condition, outcome probeOutcome) (bool, []ConditionResult) {
	results := make([]ConditionResult, 0, len(conditions))
	allPassed := outcome.ErrorMessage == ""

	for _, cond := range conditions {
		res := evaluateSingleCondition(checkType, cond, outcome)
		if !res.Passed {
			allPassed = false
		}
		results = append(results, res)
	}
	return allPassed, results
}

func evaluateSingleCondition(checkType CheckType, cond Condition, outcome probeOutcome) ConditionResult {
	res := ConditionResult{
		Field:    cond.Field,
		Operator: cond.Operator,
		Expected: cond.Value,
	}

	if outcome.ErrorMessage != "" {
		res.Observed = "error"
		res.Passed = false
		return res
	}

	switch checkType {
	case CheckTypeHTTP:
		switch cond.Field {
		case "status":
			if outcome.StatusCode == nil {
				res.Observed = ""
				res.Passed = false
				return res
			}
			code := *outcome.StatusCode
			res.Observed = strconv.Itoa(code)
			res.Passed = matchStatus(code, cond.Operator, cond.Value)
			return res
		case "response_time_ms":
			res.Observed = strconv.FormatInt(outcome.ResponseTimeMS, 10)
			res.Passed = matchInt64(outcome.ResponseTimeMS, cond.Operator, cond.Value)
			return res
		case "body":
			contains := strings.Contains(outcome.Body, cond.Value)
			switch cond.Operator {
			case "contains":
				res.Passed = contains
				if contains {
					res.Observed = "matched"
				} else {
					res.Observed = "not found"
				}
			case "not_contains":
				res.Passed = !contains
				if !contains {
					res.Observed = "not found"
				} else {
					res.Observed = "matched"
				}
			}
			return res
		}
	case CheckTypeTCP:
		switch cond.Field {
		case "connected":
			res.Observed = strconv.FormatBool(outcome.Connected)
			res.Passed = outcome.Connected && strings.ToLower(cond.Value) == "true"
			return res
		case "response_time_ms":
			res.Observed = strconv.FormatInt(outcome.ResponseTimeMS, 10)
			res.Passed = matchInt64(outcome.ResponseTimeMS, cond.Operator, cond.Value)
			return res
		}
	}

	res.Observed = "unsupported"
	res.Passed = false
	return res
}

func matchStatus(code int, op, expected string) bool {
	if isStatusClass(expected) {
		classDigit := int(expected[0] - '0')
		inClass := code/100 == classDigit
		switch op {
		case "eq":
			return inClass
		case "ne":
			return !inClass
		default:
			return false
		}
	}
	target, err := strconv.Atoi(expected)
	if err != nil {
		return false
	}
	switch op {
	case "eq":
		return code == target
	case "ne":
		return code != target
	case "lt":
		return code < target
	case "lte":
		return code <= target
	case "gt":
		return code > target
	case "gte":
		return code >= target
	default:
		return false
	}
}

func matchInt64(observed int64, op, expected string) bool {
	target, err := strconv.ParseInt(expected, 10, 64)
	if err != nil {
		return false
	}
	switch op {
	case "lt":
		return observed < target
	case "lte":
		return observed <= target
	case "gt":
		return observed > target
	case "gte":
		return observed >= target
	default:
		return false
	}
}
