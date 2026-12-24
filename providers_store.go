package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/secret"
	"github.com/jackc/pgx/v5"
)

// pgxProviderStore persists the provider configuration in the bundle's
// own ai_providers table (single JSONB row under provider.StoreKey).
type pgxProviderStore struct {
	pool bundle.DB
}

// NewPGXProviderStore builds the store from an existing pool.
func NewPGXProviderStore(pool bundle.DB) providerStore {
	return &pgxProviderStore{pool: pool}
}

// secretKey builds the AES key from TONKAGO_AI_SECRET_KEY (nil when unset).
func secretKey() ([]byte, error) {
	return provider.SecretKey(os.Getenv(provider.SecretEnvVar()))
}

const previousSecretEnv = "TONKAGO_AI_PREVIOUS_SECRET_KEY"

// Load returns the stored provider configuration (empty when unset);
// encrypted API keys are decrypted in memory.
func (s *pgxProviderStore) Load(ctx context.Context) (*provider.StoreConfig, error) {
	var raw []byte
	var version string
	err := s.pool.QueryRow(ctx,
		`SELECT config,xmin::text FROM ai_providers WHERE key = $1`, provider.StoreKey).Scan(&raw, &version)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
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
	legacy := false
	for _, c := range cfg.Providers {
		if c.APIKey != "" && !secret.IsSealed(c.APIKey) {
			legacy = true
		}
	}
	// Try the active key first. An already rotated row needs no write.
	rotate := false
	if err := provider.DecryptStoreConfig(key, cfg); err != nil {
		if !errors.Is(err, secret.ErrOpen) {
			return nil, err
		}
		previous, keyErr := provider.SecretKey(os.Getenv(previousSecretEnv))
		if keyErr != nil || len(previous) == 0 {
			return nil, err
		}
		// DecryptStoreConfig works in place. Retry from the original snapshot,
		// never from a partially decrypted list.
		cfg, err = provider.LoadStoreConfig(raw)
		if err != nil {
			return nil, err
		}
		if err := provider.DecryptStoreConfig(previous, cfg); err != nil {
			return nil, err
		}
		rotate = true
	}
	if legacy || rotate {
		if err := s.rewrite(ctx, key, raw, version, cfg, rotate); err != nil {
			return nil, err
		}
		if rotate {
			slog.InfoContext(ctx, "AI provider credentials rotated")
		}
	}
	return cfg, nil
}

// Preserve unknown fields and update all credentials in one atomic statement.
// A concurrent Studio save wins over a migration of an older snapshot.
func (s *pgxProviderStore) rewrite(ctx context.Context, key, raw []byte, version string, cfg *provider.StoreConfig, rotate bool) error {
	var data struct {
		Providers []map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if len(data.Providers) != len(cfg.Providers) {
		return errors.New("provider configuration mismatch")
	}
	for i, row := range data.Providers {
		plain := cfg.Providers[i].APIKey
		if plain == "" {
			continue
		}
		var stored string
		if err := json.Unmarshal(row["api_key"], &stored); err != nil {
			return err
		}
		if !rotate && secret.IsSealed(stored) {
			continue
		}
		sealed, err := secret.Seal(key, plain)
		if err != nil {
			return err
		}
		if check, err := secret.Open(key, sealed); err != nil || check != plain {
			return errors.New("provider credential verification failed")
		}
		row["api_key"], err = json.Marshal(sealed)
		if err != nil {
			return err
		}
	}
	encoded, err := json.Marshal(data.Providers)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE ai_providers SET config=jsonb_set(config,'{providers}',$1::jsonb),updated_at=now()
 WHERE key=$2 AND xmin::text=$3`, encoded, provider.StoreKey, version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("provider settings changed during migration, reload before retrying")
	}
	return nil
}

// Save replaces the stored provider configuration; API keys are
// never written without encryption.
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Never overwrite credentials that this instance cannot read.
	var previous []byte
	err = tx.QueryRow(ctx, `SELECT config FROM ai_providers WHERE key=$1 FOR UPDATE`, provider.StoreKey).Scan(&previous)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil {
		prior, err := provider.LoadStoreConfig(previous)
		if err != nil {
			return err
		}
		if err := provider.DecryptStoreConfig(key, prior); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO ai_providers (key, config, updated_at) VALUES ($1, $2, now())
		 ON CONFLICT (key) DO UPDATE SET config = EXCLUDED.config, updated_at = now()`,
		provider.StoreKey, raw)
	if err != nil {
		return fmt.Errorf("save ai provider config: %w", err)
	}
	return tx.Commit(ctx)
}
