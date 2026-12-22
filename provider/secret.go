package provider

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/TonkaGo/TonkaGoCore/bundle/secret"
)

const secretEnvVar = "TONKAGO_AI_SECRET_KEY"

// SecretKey derives the 32-byte AES key from the env secret.
func SecretKey(secret string) ([]byte, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(secret))
	return sum[:], nil
}

// EncryptAPIKey always seals non-empty input, including literal prefix text.
func EncryptAPIKey(key []byte, plain string) (string, error) {
	return secret.Seal(key, plain)
}

// DecryptAPIKey accepts legacy plaintext only for migration with a configured key.
func DecryptAPIKey(key []byte, stored string) (string, error) {
	if stored != "" && !strings.HasPrefix(stored, "enc:") {
		if len(key) != 32 {
			return "", secret.ErrKey
		}
		return stored, nil
	}
	return secret.Open(key, stored)
}

// EncryptStoreConfig encrypts every API key in place.
func EncryptStoreConfig(key []byte, cfg *StoreConfig) error {
	if cfg == nil {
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
