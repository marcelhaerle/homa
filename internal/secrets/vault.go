package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// MasterKeyEnvVar is the environment variable supplying the 256-bit AES master key.
	MasterKeyEnvVar = "HOMA_MASTER_KEY"

	ciphertextVersionPrefix = "v1:"
	aes256KeyBytes          = 32
)

var (
	// ErrMasterKeyNotConfigured indicates HOMA_MASTER_KEY is unset or empty.
	ErrMasterKeyNotConfigured = errors.New(
		"secrets vault is not configured: set HOMA_MASTER_KEY to a 32-byte key encoded as 64 hex characters or base64 (for example: openssl rand -base64 32)",
	)
	// ErrMasterKeyInvalid indicates HOMA_MASTER_KEY is set but cannot be decoded to a 32-byte AES-256 key.
	ErrMasterKeyInvalid = errors.New(
		"HOMA_MASTER_KEY is invalid: supply exactly 32 bytes encoded as 64 hex characters or base64 (for example: openssl rand -base64 32)",
	)
	// ErrDecryptFailed indicates ciphertext could not be authenticated or decrypted with the active master key.
	ErrDecryptFailed = errors.New("failed to decrypt stored secret")
)

// Vault encrypts and decrypts sensitive provider credentials using AES-256-GCM.
type Vault struct {
	aead cipher.AEAD
	err  error
}

// NewVaultFromEnv initializes a Vault from the HOMA_MASTER_KEY environment variable.
func NewVaultFromEnv() *Vault {
	return NewVault(os.Getenv(MasterKeyEnvVar))
}

// NewVault initializes a Vault from a raw hex- or base64-encoded 32-byte master key.
// If rawKey is empty or invalid, Vault stays in an unconfigured/error state so non-secret
// operations can continue while secret storage/decryption fails with an actionable error.
func NewVault(rawKey string) *Vault {
	trimmed := strings.TrimSpace(rawKey)
	if trimmed == "" {
		return &Vault{err: ErrMasterKeyNotConfigured}
	}

	keyBytes, err := decodeMasterKey(trimmed)
	if err != nil {
		return &Vault{err: fmt.Errorf("%w: %w", ErrMasterKeyInvalid, err)}
	}

	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return &Vault{err: fmt.Errorf("%w: %w", ErrMasterKeyInvalid, err)}
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return &Vault{err: fmt.Errorf("%w: %w", ErrMasterKeyInvalid, err)}
	}

	return &Vault{aead: aead}
}

// Configured reports whether the vault has a valid AES-256 master key loaded.
func (v *Vault) Configured() bool {
	return v != nil && v.err == nil && v.aead != nil
}

// Err returns the configuration error when the vault is unavailable, or nil when ready.
func (v *Vault) Err() error {
	if v == nil {
		return ErrMasterKeyNotConfigured
	}
	return v.err
}

// Encrypt seals plaintext using AES-256-GCM with a random nonce and optional AAD context.
func (v *Vault) Encrypt(plaintext string, aad string) (string, error) {
	if !v.Configured() {
		return "", v.Err()
	}

	nonce := make([]byte, v.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate encryption nonce: %w", err)
	}

	var aadBytes []byte
	if aad != "" {
		aadBytes = []byte(aad)
	}

	sealed := v.aead.Seal(nonce, nonce, []byte(plaintext), aadBytes)
	return ciphertextVersionPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt authenticates and decrypts an AES-256-GCM ciphertext produced by Encrypt.
func (v *Vault) Decrypt(encoded string, aad string) (string, error) {
	if !v.Configured() {
		return "", v.Err()
	}

	if !strings.HasPrefix(encoded, ciphertextVersionPrefix) {
		return "", fmt.Errorf("%w: unsupported ciphertext format", ErrDecryptFailed)
	}

	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, ciphertextVersionPrefix))
	if err != nil {
		return "", fmt.Errorf("%w: invalid base64 payload", ErrDecryptFailed)
	}

	nonceSize := v.aead.NonceSize()
	if len(raw) < nonceSize+v.aead.Overhead() {
		return "", fmt.Errorf("%w: truncated ciphertext", ErrDecryptFailed)
	}

	var aadBytes []byte
	if aad != "" {
		aadBytes = []byte(aad)
	}

	plaintext, err := v.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], aadBytes)
	if err != nil {
		return "", fmt.Errorf("%w: authentication tag mismatch (verify HOMA_MASTER_KEY)", ErrDecryptFailed)
	}

	return string(plaintext), nil
}

func decodeMasterKey(raw string) ([]byte, error) {
	if len(raw) == aes256KeyBytes*2 {
		if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == aes256KeyBytes {
			return decoded, nil
		}
	}

	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		decoded, err := enc.DecodeString(raw)
		if err == nil && len(decoded) == aes256KeyBytes {
			return decoded, nil
		}
	}

	return nil, errors.New("key must decode to 32 bytes")
}
