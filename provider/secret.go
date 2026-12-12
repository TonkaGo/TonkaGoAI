package provider

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

// Secret encryption at rest (roadmap: Secret-Management). When the
// environment variable TONKAGO_AI_SECRET_KEY is set, API keys are
// stored AES-GCM-encrypted (prefix "enc:v1:"); without it they stay
// in plaintext (legacy behaviour, logged by the caller). Loading
// accepts both forms so existing rows keep working after enabling
// the key, and re-saving upgrades them.
const (
	secretEnvVar  = "TONKAGO_AI_SECRET_KEY"
	secretPrefix  = "enc:v1:"
	secretKeySize = 32
)

// SecretKey derives the 32-byte AES key from the env secret.
func SecretKey(secret string) ([]byte, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:], nil
}

// EncryptAPIKey encrypts one API key; empty keys stay empty.
func EncryptAPIKey(key []byte, plain string) (string, error) {
	if plain == "" || len(key) == 0 {
		return plain, nil
	}
	if strings.HasPrefix(plain, secretPrefix) {
		return plain, nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("provider secret: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("provider secret: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("provider secret: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return secretPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptAPIKey reverses EncryptAPIKey; plaintext values pass through.
func DecryptAPIKey(key []byte, stored string) (string, error) {
	if stored == "" || !strings.HasPrefix(stored, secretPrefix) {
		return stored, nil
	}
	if len(key) == 0 {
		return "", fmt.Errorf("provider secret: encrypted api key but %s is not set", secretEnvVar)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, secretPrefix))
	if err != nil {
		return "", fmt.Errorf("provider secret: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("provider secret: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("provider secret: %w", err)
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("provider secret: corrupted ciphertext")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("provider secret: %w", err)
	}
	return string(plain), nil
}

// EncryptStoreConfig encrypts every API key in place.
func EncryptStoreConfig(key []byte, cfg *StoreConfig) error {
	if len(key) == 0 || cfg == nil {
		return nil
	}
	for i := range cfg.Providers {
		enc, err := EncryptAPIKey(key, cfg.Providers[i].APIKey)
		if err != nil {
			return err
		}
		cfg.Providers[i].APIKey = enc
	}
	return nil
}

// DecryptStoreConfig decrypts every API key in place.
func DecryptStoreConfig(key []byte, cfg *StoreConfig) error {
	if cfg == nil {
		return nil
	}
	for i := range cfg.Providers {
		dec, err := DecryptAPIKey(key, cfg.Providers[i].APIKey)
		if err != nil {
			return fmt.Errorf("provider %q: %w", cfg.Providers[i].Name, err)
		}
		cfg.Providers[i].APIKey = dec
	}
	return nil
}

// SecretEnvVar names the env var holding the encryption secret.
func SecretEnvVar() string { return secretEnvVar }
