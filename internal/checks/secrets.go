package checks

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"homa/internal/db"
	"homa/internal/secrets"
)

const (
	secretKeyAuthHeader    = "authorization"
	secretKeyBasicAuthUser = "basic_auth_username"
	secretKeyBasicAuthPass = "basic_auth_password"
	secretKeyHeaderPrefix  = "header:"
)

func checkSecretAAD(checkID, secretKey string) string {
	return "check:" + checkID + ":" + secretKey
}

func vaultStatus(vault *secrets.Vault) (bool, string) {
	if err := requireVault(vault); err != nil {
		if vault != nil && vault.Err() != nil {
			return false, vault.Err().Error()
		}
		return false, secrets.ErrMasterKeyNotConfigured.Error()
	}
	return true, ""
}

func requireVault(vault *secrets.Vault) error {
	if vault != nil && vault.Configured() {
		return nil
	}
	if vault != nil && vault.Err() != nil {
		return fmt.Errorf("%w: %w", ErrVaultUnavailable, vault.Err())
	}
	return fmt.Errorf("%w: %w", ErrVaultUnavailable, secrets.ErrMasterKeyNotConfigured)
}

func buildHTTPAuthStatus(checkType CheckType, records []db.CheckSecretRecord) *HTTPAuthStatus {
	if checkType != CheckTypeHTTP {
		return nil
	}
	status := &HTTPAuthStatus{}
	var headers []HTTPHeaderMask
	for _, rec := range records {
		switch {
		case rec.SecretKey == secretKeyAuthHeader:
			status.AuthHeaderConfigured = true
			status.AuthHeaderMasked = maskedSecretValue
		case rec.SecretKey == secretKeyBasicAuthUser || rec.SecretKey == secretKeyBasicAuthPass:
			status.BasicAuthConfigured = true
			status.BasicAuthMasked = maskedSecretValue
		case strings.HasPrefix(rec.SecretKey, secretKeyHeaderPrefix):
			name := strings.TrimPrefix(rec.SecretKey, secretKeyHeaderPrefix)
			if name != "" {
				headers = append(headers, HTTPHeaderMask{
					Name:        name,
					ValueMasked: maskedSecretValue,
				})
			}
		}
	}
	sort.Slice(headers, func(i, j int) bool {
		return strings.ToLower(headers[i].Name) < strings.ToLower(headers[j].Name)
	})
	if len(headers) > 0 {
		status.Headers = headers
	}
	return status
}

func prepareCheckSecrets(
	vault *secrets.Vault,
	checkID string,
	checkType CheckType,
	input *HTTPAuthInput,
	existing []db.CheckSecretRecord,
	now time.Time,
) ([]db.CheckSecretRecord, bool, error) {
	if checkType != CheckTypeHTTP {
		if hasNonEmptyHTTPAuthInput(input) {
			return nil, false, fmt.Errorf("%w: http_auth is only valid for http checks", ErrInvalidInput)
		}
		if len(existing) > 0 {
			return nil, true, nil
		}
		return nil, false, nil
	}

	if input == nil {
		return existing, false, nil
	}

	nextMap := make(map[string]db.CheckSecretRecord, len(existing))
	existingHeadersByLower := make(map[string]db.CheckSecretRecord)
	for _, rec := range existing {
		nextMap[rec.SecretKey] = rec
		if strings.HasPrefix(rec.SecretKey, secretKeyHeaderPrefix) {
			name := strings.TrimPrefix(rec.SecretKey, secretKeyHeaderPrefix)
			existingHeadersByLower[strings.ToLower(name)] = rec
		}
	}

	encryptRecord := func(key, plaintext string) (db.CheckSecretRecord, error) {
		if err := requireVault(vault); err != nil {
			return db.CheckSecretRecord{}, err
		}
		ct, err := vault.Encrypt(plaintext, checkSecretAAD(checkID, key))
		if err != nil {
			return db.CheckSecretRecord{}, fmt.Errorf("%w: %w", ErrVaultUnavailable, err)
		}
		return db.CheckSecretRecord{
			CheckID:    checkID,
			SecretKey:  key,
			Ciphertext: ct,
			UpdatedAt:  now,
		}, nil
	}

	if input.ClearAuthHeader {
		delete(nextMap, secretKeyAuthHeader)
	} else if input.AuthHeader != nil && *input.AuthHeader != "" {
		rec, err := encryptRecord(secretKeyAuthHeader, *input.AuthHeader)
		if err != nil {
			return nil, false, err
		}
		nextMap[secretKeyAuthHeader] = rec
	}

	if input.ClearBasicAuth {
		delete(nextMap, secretKeyBasicAuthUser)
		delete(nextMap, secretKeyBasicAuthPass)
	} else if input.BasicAuth != nil {
		if input.BasicAuth.Username != "" || input.BasicAuth.Password != "" {
			_, hasStoredUser := nextMap[secretKeyBasicAuthUser]
			_, hasStoredPass := nextMap[secretKeyBasicAuthPass]
			if input.BasicAuth.Username != "" {
				if strings.TrimSpace(input.BasicAuth.Username) == "" {
					return nil, false, fmt.Errorf("%w: basic_auth username is required", ErrInvalidInput)
				}
				userRec, err := encryptRecord(secretKeyBasicAuthUser, input.BasicAuth.Username)
				if err != nil {
					return nil, false, err
				}
				nextMap[secretKeyBasicAuthUser] = userRec
			} else if !hasStoredUser {
				return nil, false, fmt.Errorf("%w: basic_auth username is required", ErrInvalidInput)
			}

			if input.BasicAuth.Password != "" || !hasStoredPass {
				passRec, err := encryptRecord(secretKeyBasicAuthPass, input.BasicAuth.Password)
				if err != nil {
					return nil, false, err
				}
				nextMap[secretKeyBasicAuthPass] = passRec
			}
		}
	}

	if input.Headers != nil {
		for k := range nextMap {
			if strings.HasPrefix(k, secretKeyHeaderPrefix) {
				delete(nextMap, k)
			}
		}
		seenLower := make(map[string]struct{}, len(*input.Headers))
		for _, h := range *input.Headers {
			name, err := validateHTTPHeaderName(h.Name)
			if err != nil {
				return nil, false, err
			}
			lower := strings.ToLower(name)
			if _, dup := seenLower[lower]; dup {
				return nil, false, fmt.Errorf("%w: duplicate custom header %q", ErrInvalidInput, name)
			}
			seenLower[lower] = struct{}{}

			if h.Value != "" {
				key := secretKeyHeaderPrefix + name
				rec, err := encryptRecord(key, h.Value)
				if err != nil {
					return nil, false, err
				}
				nextMap[key] = rec
			} else if prev, ok := existingHeadersByLower[lower]; ok {
				nextMap[prev.SecretKey] = prev
			} else {
				return nil, false, fmt.Errorf("%w: value is required for custom header %q", ErrInvalidInput, name)
			}
		}
	}

	out := make([]db.CheckSecretRecord, 0, len(nextMap))
	for _, rec := range nextMap {
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SecretKey < out[j].SecretKey
	})
	return out, true, nil
}

func hasNonEmptyHTTPAuthInput(input *HTTPAuthInput) bool {
	if input == nil {
		return false
	}
	if input.AuthHeader != nil && *input.AuthHeader != "" {
		return true
	}
	if input.BasicAuth != nil && (input.BasicAuth.Username != "" || input.BasicAuth.Password != "") {
		return true
	}
	if input.Headers != nil && len(*input.Headers) > 0 {
		return true
	}
	return false
}

func decryptCheckSecrets(vault *secrets.Vault, checkID string, records []db.CheckSecretRecord) (resolvedHTTPCredentials, error) {
	if len(records) == 0 {
		return resolvedHTTPCredentials{}, nil
	}
	if err := requireVault(vault); err != nil {
		return resolvedHTTPCredentials{}, err
	}

	var creds resolvedHTTPCredentials
	for _, rec := range records {
		plaintext, err := vault.Decrypt(rec.Ciphertext, checkSecretAAD(checkID, rec.SecretKey))
		if err != nil {
			return resolvedHTTPCredentials{}, fmt.Errorf("decrypt check credential %q: %w", rec.SecretKey, err)
		}
		switch {
		case rec.SecretKey == secretKeyAuthHeader:
			creds.AuthHeader = plaintext
		case rec.SecretKey == secretKeyBasicAuthUser:
			creds.BasicAuthSet = true
			creds.BasicAuthUsername = plaintext
		case rec.SecretKey == secretKeyBasicAuthPass:
			creds.BasicAuthSet = true
			creds.BasicAuthPassword = plaintext
		case strings.HasPrefix(rec.SecretKey, secretKeyHeaderPrefix):
			name := strings.TrimPrefix(rec.SecretKey, secretKeyHeaderPrefix)
			if name != "" {
				creds.Headers = append(creds.Headers, httpHeaderKV{
					Name:  name,
					Value: plaintext,
				})
			}
		}
	}
	sort.Slice(creds.Headers, func(i, j int) bool {
		return strings.ToLower(creds.Headers[i].Name) < strings.ToLower(creds.Headers[j].Name)
	})
	return creds, nil
}
