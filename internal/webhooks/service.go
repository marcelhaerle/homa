package webhooks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
	"homa/internal/secrets"
)

type dispatchTask struct {
	event Event
}

type deliverTask struct {
	hook  db.WebhookRecord
	event Event
}

// Service manages outgoing webhook subscriptions, AES-256-GCM secret storage,
// asynchronous bounded-retry HTTP delivery, and persistent delivery history.
type Service struct {
	repo                   db.WebhookRepository
	vault                  *secrets.Vault
	httpClient             *http.Client
	workerCount            int
	retryBaseDelay         time.Duration
	requestTimeoutOverride time.Duration
	nowFunc                func() time.Time

	eventQueue   chan dispatchTask
	deliverQueue chan deliverTask

	lifecycleMu sync.Mutex
	started     bool
	runCtx      context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
}

// NewService constructs a webhooks Service backed by a WebhookRepository and secrets Vault.
func NewService(repo db.WebhookRepository, vault *secrets.Vault, opts Options) *Service {
	workers := opts.WorkerCount
	if workers < 1 {
		workers = defaultWorkerCount
	}
	queueSize := opts.QueueSize
	if queueSize < 1 {
		queueSize = defaultQueueSize
	}
	retryBase := opts.RetryBaseDelay
	if retryBase <= 0 {
		retryBase = defaultRetryBaseDelay
	}
	nowFn := opts.NowFunc
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	return &Service{
		repo:                   repo,
		vault:                  vault,
		httpClient:             client,
		workerCount:            workers,
		retryBaseDelay:         retryBase,
		requestTimeoutOverride: opts.RequestTimeoutOverride,
		nowFunc:                nowFn,
		eventQueue:             make(chan dispatchTask, queueSize),
		deliverQueue:           make(chan deliverTask, queueSize),
	}
}

// Start launches the asynchronous webhook dispatcher and worker pool.
func (s *Service) Start(ctx context.Context) {
	s.lifecycleMu.Lock()
	if s.started {
		s.lifecycleMu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.runCtx = runCtx
	s.cancel = cancel
	s.started = true
	s.wg.Add(1 + s.workerCount)
	s.lifecycleMu.Unlock()

	go s.dispatchLoop(runCtx)
	for range s.workerCount {
		go s.workerLoop(runCtx)
	}
}

// Stop signals all asynchronous webhook workers to terminate and waits for them to exit.
func (s *Service) Stop() {
	s.lifecycleMu.Lock()
	if !s.started {
		s.lifecycleMu.Unlock()
		return
	}
	cancel := s.cancel
	s.started = false
	s.lifecycleMu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

// Emit queues an event for asynchronous webhook delivery without ever blocking the caller.
func (s *Service) Emit(event Event) {
	if s == nil || s.repo == nil {
		return
	}
	if strings.TrimSpace(event.Type) == "" {
		return
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = s.nowFunc()
	}

	s.lifecycleMu.Lock()
	started := s.started
	s.lifecycleMu.Unlock()
	if !started {
		return
	}

	select {
	case s.eventQueue <- dispatchTask{event: event}:
	default:
		slog.Warn("webhook event queue full; dropping event", "event_type", event.Type)
	}
}

// List returns all configured outgoing webhooks along with secrets vault readiness.
func (s *Service) List(ctx context.Context) (WebhookListResponse, error) {
	vaultConfigured := s.vault != nil && s.vault.Configured()
	vaultErr := ""
	if !vaultConfigured {
		if s.vault != nil && s.vault.Err() != nil {
			vaultErr = s.vault.Err().Error()
		} else {
			vaultErr = secrets.ErrMasterKeyNotConfigured.Error()
		}
	}

	rows, err := s.repo.ListAllWebhooks(ctx)
	if err != nil {
		return WebhookListResponse{}, err
	}
	items := make([]Webhook, 0, len(rows))
	for _, row := range rows {
		items = append(items, toWebhook(row))
	}
	return WebhookListResponse{
		VaultConfigured: vaultConfigured,
		VaultError:      vaultErr,
		Webhooks:        items,
	}, nil
}

// Get retrieves a single outgoing webhook subscription by ID.
func (s *Service) Get(ctx context.Context, id string) (Webhook, error) {
	rec, err := s.repo.GetWebhookByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Webhook{}, ErrNotFound
		}
		return Webhook{}, err
	}
	return toWebhook(rec), nil
}

// Create validates and persists a new outgoing webhook subscription, encrypting any secret with AES-256-GCM.
func (s *Service) Create(ctx context.Context, in CreateWebhookInput) (Webhook, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Webhook{}, fmt.Errorf("%w: webhook name is required", ErrValidation)
	}
	if len(name) > 120 {
		return Webhook{}, fmt.Errorf("%w: webhook name must be 120 characters or fewer", ErrValidation)
	}

	endpointURL, err := validateWebhookURL(in.URL)
	if err != nil {
		return Webhook{}, err
	}

	format, err := validatePayloadFormat(in.PayloadFormat)
	if err != nil {
		return Webhook{}, err
	}

	events, err := validateEvents(in.Events)
	if err != nil {
		return Webhook{}, err
	}

	authHeaderName, err := validateAuthHeaderName(in.AuthHeaderName)
	if err != nil {
		return Webhook{}, err
	}

	timeoutSec := defaultTimeoutSeconds
	if in.TimeoutSeconds != nil {
		timeoutSec = *in.TimeoutSeconds
	}
	if timeoutSec < minTimeoutSeconds || timeoutSec > maxTimeoutSeconds {
		return Webhook{}, fmt.Errorf("%w: timeout_seconds must be between %d and %d", ErrValidation, minTimeoutSeconds, maxTimeoutSeconds)
	}

	maxRetries := defaultMaxRetries
	if in.MaxRetries != nil {
		maxRetries = *in.MaxRetries
	}
	if maxRetries < minMaxRetries || maxRetries > maxMaxRetries {
		return Webhook{}, fmt.Errorf("%w: max_retries must be between %d and %d", ErrValidation, minMaxRetries, maxMaxRetries)
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	id := uuid.NewString()
	now := s.nowFunc()

	var (
		ciphertext      string
		secretUpdatedAt *time.Time
	)
	if in.Secret != "" {
		if err := s.requireVault(); err != nil {
			return Webhook{}, err
		}
		sealed, encErr := s.vault.Encrypt(in.Secret, webhookSecretAAD(id))
		if encErr != nil {
			return Webhook{}, fmt.Errorf("%w: %w", ErrVaultUnavailable, encErr)
		}
		ciphertext = sealed
		t := now
		secretUpdatedAt = &t
	}

	eventsBytes, err := json.Marshal(events)
	if err != nil {
		return Webhook{}, fmt.Errorf("marshal webhook events: %w", err)
	}

	created, err := s.repo.CreateWebhook(ctx, db.WebhookRecord{
		ID:                 id,
		Name:               name,
		URL:                endpointURL,
		PayloadFormat:      format,
		EventsJSON:         string(eventsBytes),
		AuthHeaderName:     authHeaderName,
		SecretCiphertext:   ciphertext,
		SecretUpdatedAt:    secretUpdatedAt,
		Enabled:            enabled,
		TimeoutSeconds:     timeoutSec,
		MaxRetries:         maxRetries,
		LastDeliveryStatus: DeliveryStatusNever,
		CreatedAt:          now,
		UpdatedAt:          now,
	})
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return Webhook{}, fmt.Errorf("%w: webhook named %q already exists", ErrConflict, name)
		}
		return Webhook{}, err
	}
	return toWebhook(created), nil
}

// Update modifies an existing outgoing webhook subscription while preserving an existing encrypted secret unless replaced or cleared.
func (s *Service) Update(ctx context.Context, id string, in UpdateWebhookInput) (Webhook, error) {
	existing, err := s.repo.GetWebhookByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Webhook{}, ErrNotFound
		}
		return Webhook{}, err
	}

	name := existing.Name
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return Webhook{}, fmt.Errorf("%w: webhook name cannot be empty", ErrValidation)
		}
		if len(trimmed) > 120 {
			return Webhook{}, fmt.Errorf("%w: webhook name must be 120 characters or fewer", ErrValidation)
		}
		name = trimmed
	}

	endpointURL := existing.URL
	if in.URL != nil {
		validated, urlErr := validateWebhookURL(*in.URL)
		if urlErr != nil {
			return Webhook{}, urlErr
		}
		endpointURL = validated
	}

	format := existing.PayloadFormat
	if in.PayloadFormat != nil {
		validated, fmtErr := validatePayloadFormat(*in.PayloadFormat)
		if fmtErr != nil {
			return Webhook{}, fmtErr
		}
		format = validated
	}

	eventsJSON := existing.EventsJSON
	if in.SetEvents {
		events, evErr := validateEvents(in.Events)
		if evErr != nil {
			return Webhook{}, evErr
		}
		b, mErr := json.Marshal(events)
		if mErr != nil {
			return Webhook{}, fmt.Errorf("marshal webhook events: %w", mErr)
		}
		eventsJSON = string(b)
	}

	authHeaderName := existing.AuthHeaderName
	if in.AuthHeaderName != nil {
		validated, hErr := validateAuthHeaderName(*in.AuthHeaderName)
		if hErr != nil {
			return Webhook{}, hErr
		}
		authHeaderName = validated
	}

	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	timeoutSec := existing.TimeoutSeconds
	if in.TimeoutSeconds != nil {
		if *in.TimeoutSeconds < minTimeoutSeconds || *in.TimeoutSeconds > maxTimeoutSeconds {
			return Webhook{}, fmt.Errorf("%w: timeout_seconds must be between %d and %d", ErrValidation, minTimeoutSeconds, maxTimeoutSeconds)
		}
		timeoutSec = *in.TimeoutSeconds
	}

	maxRetries := existing.MaxRetries
	if in.MaxRetries != nil {
		if *in.MaxRetries < minMaxRetries || *in.MaxRetries > maxMaxRetries {
			return Webhook{}, fmt.Errorf("%w: max_retries must be between %d and %d", ErrValidation, minMaxRetries, maxMaxRetries)
		}
		maxRetries = *in.MaxRetries
	}

	now := s.nowFunc()
	ciphertext := existing.SecretCiphertext
	secretUpdatedAt := existing.SecretUpdatedAt
	if in.ClearSecret {
		ciphertext = ""
		secretUpdatedAt = nil
	} else if in.Secret != nil && *in.Secret != "" {
		if err := s.requireVault(); err != nil {
			return Webhook{}, err
		}
		sealed, encErr := s.vault.Encrypt(*in.Secret, webhookSecretAAD(existing.ID))
		if encErr != nil {
			return Webhook{}, fmt.Errorf("%w: %w", ErrVaultUnavailable, encErr)
		}
		ciphertext = sealed
		t := now
		secretUpdatedAt = &t
	}

	updated, err := s.repo.UpdateWebhook(ctx, db.WebhookRecord{
		ID:                 existing.ID,
		Name:               name,
		URL:                endpointURL,
		PayloadFormat:      format,
		EventsJSON:         eventsJSON,
		AuthHeaderName:     authHeaderName,
		SecretCiphertext:   ciphertext,
		SecretUpdatedAt:    secretUpdatedAt,
		Enabled:            enabled,
		TimeoutSeconds:     timeoutSec,
		MaxRetries:         maxRetries,
		LastDeliveryStatus: existing.LastDeliveryStatus,
		LastDeliveryAt:     existing.LastDeliveryAt,
		LastError:          existing.LastError,
		CreatedAt:          existing.CreatedAt,
		UpdatedAt:          now,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Webhook{}, ErrNotFound
		}
		if errors.Is(err, db.ErrConflict) {
			return Webhook{}, fmt.Errorf("%w: webhook named %q already exists", ErrConflict, name)
		}
		return Webhook{}, err
	}
	return toWebhook(updated), nil
}

// Delete permanently removes a webhook subscription and its delivery history.
func (s *Service) Delete(ctx context.Context, id string) error {
	deleted, err := s.repo.DeleteWebhook(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	return nil
}

// TestFire sends a single bounded-timeout test event to the specified webhook, records the outcome
// in webhook_deliveries, updates the webhook's last delivery status, and returns the delivery record.
func (s *Service) TestFire(ctx context.Context, id string) (WebhookDelivery, error) {
	rec, err := s.repo.GetWebhookByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WebhookDelivery{}, ErrNotFound
		}
		return WebhookDelivery{}, err
	}

	event := Event{
		Type:      EventWebhookTest,
		Title:     fmt.Sprintf("Homa test notification (%s)", rec.Name),
		Message:   fmt.Sprintf("Test webhook delivery from Homa to %q using %s format.", rec.Name, rec.PayloadFormat),
		Severity:  SeverityInfo,
		Timestamp: s.nowFunc(),
		Data: map[string]any{
			"webhook_id":   rec.ID,
			"webhook_name": rec.Name,
			"test":         true,
		},
	}

	delivery, deliverErr := s.deliverToWebhook(ctx, rec, event, true, 0)
	if deliverErr != nil {
		return WebhookDelivery{}, deliverErr
	}
	return delivery, nil
}

// ListDeliveries returns paginated delivery history for a specific webhook.
func (s *Service) ListDeliveries(ctx context.Context, webhookID string, page, pageSize int) (WebhookDeliveryListResult, error) {
	if _, err := s.repo.GetWebhookByID(ctx, webhookID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WebhookDeliveryListResult{}, ErrNotFound
		}
		return WebhookDeliveryListResult{}, err
	}

	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	offset := (page - 1) * pageSize

	rows, total, err := s.repo.ListDeliveriesByWebhookID(ctx, webhookID, pageSize, offset)
	if err != nil {
		return WebhookDeliveryListResult{}, err
	}

	items := make([]WebhookDelivery, 0, len(rows))
	for _, row := range rows {
		items = append(items, toWebhookDelivery(row))
	}

	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	return WebhookDeliveryListResult{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

func (s *Service) dispatchLoop(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-s.eventQueue:
			s.fanOutEvent(ctx, task.event)
		}
	}
}

func (s *Service) workerLoop(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-s.deliverQueue:
			if _, deliverErr := s.deliverToWebhook(ctx, task.hook, task.event, false, task.hook.MaxRetries); deliverErr != nil {
				slog.Warn("webhook delivery persistence failed", "webhook_id", task.hook.ID, "event_type", task.event.Type, "error", deliverErr)
			}
		}
	}
}

func (s *Service) fanOutEvent(ctx context.Context, event Event) {
	hooks, err := s.repo.ListEnabledWebhooks(ctx)
	if err != nil {
		slog.Warn("failed to load enabled webhooks for event dispatch", "event_type", event.Type, "error", err)
		return
	}

	for _, hook := range hooks {
		events := decodeEventsJSON(hook.EventsJSON)
		if !slices.Contains(events, event.Type) {
			continue
		}
		select {
		case s.deliverQueue <- deliverTask{hook: hook, event: event}:
		case <-ctx.Done():
			return
		default:
			slog.Warn("webhook delivery queue full; dropping delivery", "webhook_id", hook.ID, "event_type", event.Type)
		}
	}
}

func (s *Service) deliverToWebhook(
	ctx context.Context,
	hook db.WebhookRecord,
	event Event,
	isTest bool,
	maxRetries int,
) (WebhookDelivery, error) {
	deliveryID := uuid.NewString()
	triggeredAt := s.nowFunc()

	decryptedSecret := ""
	if hook.SecretCiphertext != "" {
		if err := s.requireVault(); err != nil {
			return s.recordImmediateFailure(ctx, deliveryID, hook, event, isTest, triggeredAt, err.Error())
		}
		plain, decErr := s.vault.Decrypt(hook.SecretCiphertext, webhookSecretAAD(hook.ID))
		if decErr != nil {
			return s.recordImmediateFailure(ctx, deliveryID, hook, event, isTest, triggeredAt, decErr.Error())
		}
		decryptedSecret = plain
	}

	formatted, err := formatPayload(hook.PayloadFormat, deliveryID, event, hook.AuthHeaderName, decryptedSecret)
	if err != nil {
		return s.recordImmediateFailure(ctx, deliveryID, hook, event, isTest, triggeredAt, err.Error())
	}

	reqPreview := truncateString(string(formatted.Body), maxRequestBodyBytes)
	created, err := s.repo.CreateDelivery(ctx, db.WebhookDeliveryRecord{
		ID:            deliveryID,
		WebhookID:     hook.ID,
		WebhookName:   hook.Name,
		EventType:     event.Type,
		PayloadFormat: hook.PayloadFormat,
		Status:        DeliveryStatusPending,
		Attempts:      0,
		RequestBody:   reqPreview,
		IsTest:        isTest,
		TriggeredAt:   triggeredAt,
		CreatedAt:     triggeredAt,
	})
	if err != nil {
		return WebhookDelivery{}, err
	}

	timeout := time.Duration(hook.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds * time.Second
	}
	if s.requestTimeoutOverride > 0 {
		timeout = s.requestTimeoutOverride
	}

	maxAttempts := 1 + max(0, maxRetries)
	startWall := time.Now()
	var (
		attempts     int
		finalStatus  = DeliveryStatusFailed
		lastHTTPCode *int
		lastRespBody string
		lastErrMsg   string
	)

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		attempts = attempt
		statusCode, respBody, attemptErr, retryable := s.sendOnce(ctx, hook.URL, formatted, timeout)
		if statusCode > 0 {
			code := statusCode
			lastHTTPCode = &code
		}
		lastRespBody = respBody

		if attemptErr == nil {
			finalStatus = DeliveryStatusSucceeded
			lastErrMsg = ""
			break
		}
		lastErrMsg = attemptErr.Error()

		if !retryable || attempt == maxAttempts {
			break
		}

		backoff := s.retryBaseDelay * time.Duration(1<<(attempt-1))
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			lastErrMsg = "delivery canceled: " + ctx.Err().Error()
			attempt = maxAttempts
		case <-timer.C:
		}
	}

	completedAt := s.nowFunc()
	durationMs := time.Since(startWall).Milliseconds()
	if durationMs < 0 {
		durationMs = 0
	}

	// Use a detached short-timeout context so shutdown cancellation never leaves deliveries stuck in pending.
	persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer persistCancel()

	updated, err := s.repo.UpdateDeliveryOutcome(persistCtx, created.ID, db.WebhookDeliveryOutcome{
		Status:       finalStatus,
		Attempts:     attempts,
		HTTPStatus:   lastHTTPCode,
		ResponseBody: lastRespBody,
		ErrorMessage: lastErrMsg,
		DurationMs:   durationMs,
		CompletedAt:  &completedAt,
	})
	if err != nil {
		return WebhookDelivery{}, err
	}

	_, _ = s.repo.UpdateWebhookDeliveryStatus(persistCtx, hook.ID, finalStatus, &completedAt, lastErrMsg, completedAt)
	return toWebhookDelivery(updated), nil
}

func (s *Service) recordImmediateFailure(
	ctx context.Context,
	deliveryID string,
	hook db.WebhookRecord,
	event Event,
	isTest bool,
	triggeredAt time.Time,
	errMsg string,
) (WebhookDelivery, error) {
	completedAt := s.nowFunc()
	rec, err := s.repo.CreateDelivery(ctx, db.WebhookDeliveryRecord{
		ID:            deliveryID,
		WebhookID:     hook.ID,
		WebhookName:   hook.Name,
		EventType:     event.Type,
		PayloadFormat: hook.PayloadFormat,
		Status:        DeliveryStatusFailed,
		Attempts:      0,
		ErrorMessage:  errMsg,
		IsTest:        isTest,
		TriggeredAt:   triggeredAt,
		CompletedAt:   &completedAt,
		CreatedAt:     triggeredAt,
	})
	if err != nil {
		return WebhookDelivery{}, err
	}
	_, _ = s.repo.UpdateWebhookDeliveryStatus(ctx, hook.ID, DeliveryStatusFailed, &completedAt, errMsg, completedAt)
	return toWebhookDelivery(rec), nil
}

func (s *Service) sendOnce(
	parentCtx context.Context,
	endpointURL string,
	formatted formattedPayload,
	timeout time.Duration,
) (int, string, error, bool) {
	reqCtx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpointURL, bytes.NewReader(formatted.Body))
	if err != nil {
		return 0, "", fmt.Errorf("build webhook request: %w", err), false
	}
	for k, vals := range formatted.Headers {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		// Retry transient network errors and per-attempt timeouts (unless parent context was canceled).
		retryable := parentCtx.Err() == nil
		return 0, "", fmt.Errorf("http request failed: %w", err), retryable
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	limited := io.LimitReader(resp.Body, maxResponseBodyBytes+1)
	rawBody, _ := io.ReadAll(limited)
	respBody := truncateString(strings.TrimSpace(string(rawBody)), maxResponseBodyBytes)

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, respBody, nil, false
	}

	retryable := resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode == http.StatusRequestTimeout ||
		resp.StatusCode >= 500
	errMsg := fmt.Sprintf("endpoint returned HTTP %d", resp.StatusCode)
	if respBody != "" {
		errMsg = fmt.Sprintf("%s: %s", errMsg, truncateString(respBody, 200))
	}
	return resp.StatusCode, respBody, errors.New(errMsg), retryable
}

func (s *Service) requireVault() error {
	if s.vault == nil || !s.vault.Configured() {
		if s.vault != nil && s.vault.Err() != nil {
			return fmt.Errorf("%w: %w", ErrVaultUnavailable, s.vault.Err())
		}
		return fmt.Errorf("%w: %w", ErrVaultUnavailable, secrets.ErrMasterKeyNotConfigured)
	}
	return nil
}

func webhookSecretAAD(webhookID string) string {
	return "webhook:" + webhookID + ":secret"
}

func validateWebhookURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: webhook url is required", ErrValidation)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("%w: webhook url must be a valid http:// or https:// URL", ErrValidation)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("%w: webhook url scheme must be http or https", ErrValidation)
	}
	return trimmed, nil
}

func validatePayloadFormat(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return FormatGenericJSON, nil
	}
	if !slices.Contains(SupportedFormats, trimmed) {
		return "", fmt.Errorf("%w: unsupported payload_format %q", ErrValidation, trimmed)
	}
	return trimmed, nil
}

func validateEvents(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: select at least one event type", ErrValidation)
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, ev := range raw {
		trimmed := strings.TrimSpace(ev)
		if !slices.Contains(SupportedEvents, trimmed) {
			return nil, fmt.Errorf("%w: unsupported event type %q", ErrValidation, trimmed)
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: select at least one event type", ErrValidation)
	}
	return out, nil
}

func validateAuthHeaderName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 80 {
		return "", fmt.Errorf("%w: auth_header_name must be 80 characters or fewer", ErrValidation)
	}
	if strings.ContainsAny(trimmed, " \t\r\n:") {
		return "", fmt.Errorf("%w: auth_header_name must be a valid HTTP header token", ErrValidation)
	}
	return trimmed, nil
}

func decodeEventsJSON(raw string) []string {
	var events []string
	if err := json.Unmarshal([]byte(raw), &events); err != nil || events == nil {
		return []string{}
	}
	return events
}

func toWebhook(rec db.WebhookRecord) Webhook {
	configured := rec.SecretCiphertext != ""
	masked := ""
	if configured {
		masked = maskedSecretValue
	}
	return Webhook{
		ID:                 rec.ID,
		Name:               rec.Name,
		URL:                rec.URL,
		PayloadFormat:      rec.PayloadFormat,
		Events:             decodeEventsJSON(rec.EventsJSON),
		AuthHeaderName:     rec.AuthHeaderName,
		SecretConfigured:   configured,
		SecretMasked:       masked,
		SecretUpdatedAt:    rec.SecretUpdatedAt,
		Enabled:            rec.Enabled,
		TimeoutSeconds:     rec.TimeoutSeconds,
		MaxRetries:         rec.MaxRetries,
		LastDeliveryStatus: rec.LastDeliveryStatus,
		LastDeliveryAt:     rec.LastDeliveryAt,
		LastError:          rec.LastError,
		CreatedAt:          rec.CreatedAt,
		UpdatedAt:          rec.UpdatedAt,
	}
}

func toWebhookDelivery(rec db.WebhookDeliveryRecord) WebhookDelivery {
	return WebhookDelivery{
		ID:            rec.ID,
		WebhookID:     rec.WebhookID,
		WebhookName:   rec.WebhookName,
		EventType:     rec.EventType,
		PayloadFormat: rec.PayloadFormat,
		Status:        rec.Status,
		Attempts:      rec.Attempts,
		HTTPStatus:    rec.HTTPStatus,
		ResponseBody:  rec.ResponseBody,
		ErrorMessage:  rec.ErrorMessage,
		DurationMs:    rec.DurationMs,
		IsTest:        rec.IsTest,
		TriggeredAt:   rec.TriggeredAt,
		CompletedAt:   rec.CompletedAt,
		CreatedAt:     rec.CreatedAt,
	}
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}
