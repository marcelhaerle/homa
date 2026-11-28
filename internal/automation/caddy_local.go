package automation

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func buildCaddyFileRemoteState(deliveryMode, pathKey, filePath string, data []byte, exists bool, extraMeta map[string]any) RemoteState {
	now := time.Now().UTC()
	meta := map[string]any{
		"delivery_mode": deliveryMode,
		pathKey:         filePath,
		"exists":        exists,
	}
	for k, v := range extraMeta {
		meta[k] = v
	}

	if !exists {
		return RemoteState{
			Format:    "caddyfile",
			Document:  "",
			Checksum:  computeCanonicalChecksum(map[string]any{"exists": false, "content": ""}),
			FetchedAt: now,
			Metadata:  meta,
		}
	}

	fullContent := normalizeLineEndings(string(data))
	_, managed, _, hasUserDirectives := extractCaddyManagedSection(fullContent)
	doc := fullContent
	if hasUserDirectives {
		doc = managed
	}
	meta["has_user_directives"] = hasUserDirectives

	return RemoteState{
		Format:    "caddyfile",
		Document:  doc,
		Checksum:  computeCanonicalChecksum(map[string]any{"exists": true, "content": fullContent}),
		FetchedAt: now,
		Metadata:  meta,
	}
}

func (p *CaddyProvider) inspectLocalFile(target TargetRuntime) (RemoteState, error) {
	filePath, err := requiredStringConfig(target.Config, "file_path")
	if err != nil {
		return RemoteState{}, err
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return buildCaddyFileRemoteState(CaddyDeliveryLocalFile, "file_path", filePath, nil, false, nil), nil
		}
		return RemoteState{}, fmt.Errorf("read local Caddyfile %q: %w", filePath, err)
	}
	return buildCaddyFileRemoteState(CaddyDeliveryLocalFile, "file_path", filePath, data, true, nil), nil
}

func (p *CaddyProvider) applyLocalFile(ctx context.Context, target TargetRuntime, plan PlanResult, emit func(ProgressEvent)) (ApplyResult, error) {
	filePath, err := requiredStringConfig(target.Config, "file_path")
	if err != nil {
		return ApplyResult{}, err
	}
	reloadCmd, _ := optionalStringConfig(target.Config, "reload_command")
	reloadURL, _ := optionalStringConfig(target.Config, "reload_url")
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")

	actionable := actionablePlanChanges(plan.Changes)
	result := ApplyResult{Changes: make([]ResourceChange, 0, len(actionable))}

	totalSteps := 1
	if reloadCmd != "" {
		totalSteps++
	}
	if reloadURL != "" {
		totalSteps++
	}

	// Snapshot previous file content and permissions so we can roll back atomically on reload failure.
	var (
		prevContent []byte
		prevExisted bool
		fileMode    os.FileMode = 0o644
	)
	if info, statErr := os.Stat(filePath); statErr == nil {
		if info.IsDir() {
			result.Failed = 1
			return result, fmt.Errorf("configured file_path %q is a directory", filePath)
		}
		fileMode = info.Mode().Perm()
		prevBytes, readErr := os.ReadFile(filePath)
		if readErr != nil {
			result.Failed = 1
			return result, fmt.Errorf("read existing local Caddyfile %q before update: %w", filePath, readErr)
		}
		prevContent = prevBytes
		prevExisted = true
	} else if !os.IsNotExist(statErr) {
		result.Failed = 1
		return result, fmt.Errorf("inspect local Caddyfile %q: %w", filePath, statErr)
	}

	finalContent := spliceCaddyManagedSection(string(prevContent), plan.RenderedDocument)

	emitProgress(emit, "info", filePath, fmt.Sprintf("Writing rendered Caddyfile atomically to %s (%d bytes)...", filePath, len(finalContent)), 0, totalSteps)
	if err := writeFileAtomically(filePath, []byte(finalContent), fileMode); err != nil {
		result.Failed = 1
		emitProgress(emit, "error", filePath, fmt.Sprintf("Atomic write to %s failed: %v", filePath, err), 0, totalSteps)
		return result, err
	}
	step := 1
	emitProgress(emit, "info", filePath, fmt.Sprintf("Atomically wrote %s.", filePath), step, totalSteps)

	rollback := func() error {
		if prevExisted {
			return writeFileAtomically(filePath, prevContent, fileMode)
		}
		if rmErr := os.Remove(filePath); rmErr != nil && !os.IsNotExist(rmErr) {
			return rmErr
		}
		return nil
	}

	if reloadCmd != "" {
		emitProgress(emit, "info", filePath, "Executing configured local reload command...", step, totalSteps)
		cmdCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
		cmd := exec.CommandContext(cmdCtx, "sh", "-c", reloadCmd) // #nosec G204 -- operator-configured reload command
		out, cmdErr := cmd.CombinedOutput()
		cancel()
		if cmdErr != nil {
			result.Failed = 1
			rbErr := rollback()
			outputDetail := strings.TrimSpace(string(out))
			msg := fmt.Sprintf("Local reload command failed: %v", cmdErr)
			if outputDetail != "" {
				msg = fmt.Sprintf("%s (%s)", msg, outputDetail)
			}
			if rbErr != nil {
				msg = fmt.Sprintf("%s; rollback also failed: %v", msg, rbErr)
			} else {
				msg = fmt.Sprintf("%s; rolled back %s to previous content", msg, filePath)
			}
			emitProgress(emit, "error", filePath, msg, step, totalSteps)
			return result, fmt.Errorf("%s", msg)
		}
		step++
		emitProgress(emit, "info", filePath, "Local reload command completed cleanly.", step, totalSteps)
	}

	if reloadURL != "" {
		emitProgress(emit, "info", filePath, fmt.Sprintf("Triggering local reload endpoint %s...", reloadURL), step, totalSteps)
		if err := p.triggerLocalReloadEndpoint(ctx, reloadURL, time.Duration(timeoutSec)*time.Second); err != nil {
			result.Failed = 1
			rbErr := rollback()
			msg := fmt.Sprintf("Local reload endpoint failed: %v", err)
			if rbErr != nil {
				msg = fmt.Sprintf("%s; rollback also failed: %v", msg, rbErr)
			} else {
				msg = fmt.Sprintf("%s; rolled back %s to previous content", msg, filePath)
			}
			emitProgress(emit, "error", filePath, msg, step, totalSteps)
			return result, fmt.Errorf("%s", msg)
		}
		step++
		emitProgress(emit, "info", filePath, "Local reload endpoint succeeded.", step, totalSteps)
	}

	result.Applied = max(1, len(actionable))
	result.Changes = actionable
	return result, nil
}

func (p *CaddyProvider) triggerLocalReloadEndpoint(ctx context.Context, reloadURL string, timeout time.Duration) error {
	client := buildHTTPClient(p.baseClient, timeout, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reloadURL, nil)
	if err != nil {
		return fmt.Errorf("build reload request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxTestResponseBytes))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		detail := extractCaddyAPIError(respBody)
		if detail != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func writeFileAtomically(filePath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(filePath)
	tmpFile, err := os.CreateTemp(dir, ".homa-caddy-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, filePath); err != nil {
		return fmt.Errorf("atomic rename to %q: %w", filePath, err)
	}
	cleanup = false
	return nil
}
