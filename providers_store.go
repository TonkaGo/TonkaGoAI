package tonkagoai

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgxProviderStore persists the provider configuration in the bundle's
// own ai_providers table (single JSONB row under provider.StoreKey).
type pgxProviderStore struct {
	pool *pgxpool.Pool
}

// NewPGXProviderStore builds the store from an existing pool.
func NewPGXProviderStore(pool *pgxpool.Pool) providerStore {
	return &pgxProviderStore{pool: pool}
}

// secretKey builds the AES key from TONKAGO_AI_SECRET_KEY (nil when unset).
func secretKey() ([]byte, error) {
	return provider.SecretKey(os.Getenv(provider.SecretEnvVar()))
}

// Load returns the stored provider configuration (empty when unset);
// encrypted API keys are decrypted in memory.
func (s *pgxProviderStore) Load(ctx context.Context) (*provider.StoreConfig, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT config FROM ai_providers WHERE key = $1`, provider.StoreKey).Scan(&raw)
	if err != nil {
		if err == pgx.ErrNoRows {
			return &provider.StoreConfig{}, nil
		}
		return nil, fmt.Errorf("load ai provider config: %w", err)
	}
	cfg, err := provider.LoadStoreConfig(raw)
	if err != nil {
		return nil, err
	}
	key, err := secretKey()
	if err != nil {
		return nil, err
	}
	if len(key) == 0 {
		slog.Warn("ai bundle: provider API keys are stored in plaintext; set TONKAGO_AI_SECRET_KEY to encrypt them at rest")
	}
	if err := provider.DecryptStoreConfig(key, cfg); err != nil {
		return nil, fmt.Errorf("decrypt ai provider config: %w", err)
	}
	return cfg, nil
}

// Save replaces the stored provider configuration; API keys are
// encrypted at rest when TONKAGO_AI_SECRET_KEY is set.
func (s *pgxProviderStore) Save(ctx context.Context, cfg *provider.StoreConfig) error {
	key, err := secretKey()
	if err != nil {
		return err
	}
	// Work on a copy so callers keep their plaintext keys.
	toStore := *cfg
	toStore.Providers = append([]provider.Config(nil), cfg.Providers...)
	if err := provider.EncryptStoreConfig(key, &toStore); err != nil {
		return fmt.Errorf("encrypt ai provider config: %w", err)
	}
	raw, err := provider.SaveStoreConfig(&toStore)
	if err != nil {
		return fmt.Errorf("encode ai provider config: %w", err)
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO ai_providers (key, config, updated_at) VALUES ($1, $2, now())
		 ON CONFLICT (key) DO UPDATE SET config = EXCLUDED.config, updated_at = now()`,
		provider.StoreKey, raw)
	if err != nil {
		return fmt.Errorf("save ai provider config: %w", err)
	}
	return nil
}
