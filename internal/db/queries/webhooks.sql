-- name: CreateWebhook :one
INSERT INTO webhooks (
    id, name, url, payload_format, events_json,
    auth_header_name, secret_ciphertext, secret_updated_at,
    enabled, timeout_seconds, max_retries,
    last_delivery_status, last_delivery_at, last_error,
    created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, name, url, payload_format, events_json,
          auth_header_name, secret_ciphertext, secret_updated_at,
          enabled, timeout_seconds, max_retries,
          last_delivery_status, last_delivery_at, last_error,
          created_at, updated_at;

-- name: GetWebhookByID :one
SELECT id, name, url, payload_format, events_json,
       auth_header_name, secret_ciphertext, secret_updated_at,
       enabled, timeout_seconds, max_retries,
       last_delivery_status, last_delivery_at, last_error,
       created_at, updated_at
FROM webhooks
WHERE id = ?;

-- name: ListAllWebhooks :many
SELECT id, name, url, payload_format, events_json,
       auth_header_name, secret_ciphertext, secret_updated_at,
       enabled, timeout_seconds, max_retries,
       last_delivery_status, last_delivery_at, last_error,
       created_at, updated_at
FROM webhooks
ORDER BY LOWER(name) ASC, id ASC;

-- name: ListEnabledWebhooks :many
SELECT id, name, url, payload_format, events_json,
       auth_header_name, secret_ciphertext, secret_updated_at,
       enabled, timeout_seconds, max_retries,
       last_delivery_status, last_delivery_at, last_error,
       created_at, updated_at
FROM webhooks
WHERE enabled = 1
ORDER BY LOWER(name) ASC, id ASC;

-- name: UpdateWebhook :one
UPDATE webhooks
SET name = ?, url = ?, payload_format = ?, events_json = ?,
    auth_header_name = ?, secret_ciphertext = ?, secret_updated_at = ?,
    enabled = ?, timeout_seconds = ?, max_retries = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, name, url, payload_format, events_json,
          auth_header_name, secret_ciphertext, secret_updated_at,
          enabled, timeout_seconds, max_retries,
          last_delivery_status, last_delivery_at, last_error,
          created_at, updated_at;

-- name: UpdateWebhookDeliveryStatus :one
UPDATE webhooks
SET last_delivery_status = ?, last_delivery_at = ?, last_error = ?, updated_at = ?
WHERE id = ?
RETURNING id, name, url, payload_format, events_json,
          auth_header_name, secret_ciphertext, secret_updated_at,
          enabled, timeout_seconds, max_retries,
          last_delivery_status, last_delivery_at, last_error,
          created_at, updated_at;

-- name: DeleteWebhook :execrows
DELETE FROM webhooks
WHERE id = ?;

-- name: CreateWebhookDelivery :one
INSERT INTO webhook_deliveries (
    id, webhook_id, webhook_name, event_type, payload_format,
    status, attempts, http_status, request_body, response_body,
    error_message, duration_ms, is_test, triggered_at, completed_at, created_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, webhook_id, webhook_name, event_type, payload_format,
          status, attempts, http_status, request_body, response_body,
          error_message, duration_ms, is_test, triggered_at, completed_at, created_at;

-- name: UpdateWebhookDeliveryOutcome :one
UPDATE webhook_deliveries
SET status = ?, attempts = ?, http_status = ?, response_body = ?,
    error_message = ?, duration_ms = ?, completed_at = ?
WHERE id = ?
RETURNING id, webhook_id, webhook_name, event_type, payload_format,
          status, attempts, http_status, request_body, response_body,
          error_message, duration_ms, is_test, triggered_at, completed_at, created_at;

-- name: ListWebhookDeliveriesByWebhookID :many
SELECT id, webhook_id, webhook_name, event_type, payload_format,
       status, attempts, http_status, request_body, response_body,
       error_message, duration_ms, is_test, triggered_at, completed_at, created_at
FROM webhook_deliveries
WHERE webhook_id = ?
ORDER BY created_at DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountWebhookDeliveriesByWebhookID :one
SELECT COUNT(*)
FROM webhook_deliveries
WHERE webhook_id = ?;
