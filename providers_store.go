package tonkagoai

import (
	"context"
	"fmt"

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

// Load returns the stored provider configuration (empty when unset).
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
	return provider.LoadStoreConfig(raw)
}

// Save replaces the stored provider configuration.
func (s *pgxProviderStore) Save(ctx context.Context, cfg *provider.StoreConfig) error {
	raw, err := provider.SaveStoreConfig(cfg)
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