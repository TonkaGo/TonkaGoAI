package tonkagoai

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"sync"

	"github.com/TonkaGo/TonkaGoAI/migrations"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tonkago/tonkago"
	"github.com/tonkago/tonkago/bundle"
)

// aiBundle implements the public TonkaGo bundle contract.
var (
	_ tonkago.Bundle              = (*aiBundle)(nil)
	_ bundle.HostAware            = (*aiBundle)(nil)
	_ bundle.MigrationProvider    = (*aiBundle)(nil)
	_ bundle.WorkerProvider       = (*aiBundle)(nil)
	_ bundle.PublicRouteProvider  = (*aiBundle)(nil)
	_ tonkago.IntegrationProvider = (*aiBundle)(nil)
)

type aiBundle struct {
	providersAPI *providersAPI
	generateAPI  *generateAPI

	mu       sync.Mutex
	pool     *pgxpool.Pool
	store    providerStore
	registry *provider.Registry
	host     bundle.Host
}

func (b *aiBundle) Manifest() tonkago.BundleManifest {
	return BundleManifest
}

func (b *aiBundle) AdminHandler() http.Handler {
	return http.HandlerFunc(b.serveAdmin)
}

// Migrations exposes the bundle migrations (goose format). The core
// applies them after its own set, sharing the version space.
func (b *aiBundle) Migrations() fs.FS {
	return migrations.FS
}

// BindHost receives the core host (optional extension point).
func (b *aiBundle) BindHost(h bundle.Host) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.host = h
}

// Workers returns the bundle background workers: the automation
// trigger poller (schedule / new object / published document).
func (b *aiBundle) Workers() []bundle.Worker {
	return []bundle.Worker{&automationWorker{bundle: b}}
}

// PublicRoutes exposes the automation webhook outside the admin
// session (mounted at /b/ai/... by the host). It is the ONLY public
// route of this bundle: POST only, and the token in the path must be
// at least 32 characters and match a flow's webhook_token — flows
// can never be triggered anonymously without that secret, and the
// bundle admin itself stays behind session + CSRF + ai.manage.
func (b *aiBundle) PublicRoutes() []bundle.PublicRoute {
	return []bundle.PublicRoute{
		{Method: http.MethodPost, Path: "/webhook/{token}", Handler: http.HandlerFunc(b.serveWebhook)},
	}
}

// Store lazily builds the pgx pool and provider store from the
// TONKAGO_DATABASE_URL environment variable. The pool is shared with
// the generate API and future automation workers.
func (b *aiBundle) Store() (providerStore, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ensureStoreLocked()
}

// ensureStoreLocked builds pool/store when b.mu is already held.
func (b *aiBundle) ensureStoreLocked() (providerStore, error) {
	if b.store != nil {
		return b.store, nil
	}
	url := os.Getenv("TONKAGO_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("ai bundle: TONKAGO_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, fmt.Errorf("ai bundle: connect database: %w", err)
	}
	b.pool = pool
	b.store = NewPGXProviderStore(pool)
	return b.store, nil
}

// Registry lazily builds the provider registry from the stored config.
func (b *aiBundle) Registry() (*provider.Registry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.registry != nil {
		return b.registry, nil
	}
	store, err := b.ensureStoreLocked()
	if err != nil {
		return nil, err
	}
	cfg, err := store.Load(context.Background())
	if err != nil {
		return nil, err
	}
	registry, err := provider.NewRegistry(cfg.Providers)
	if err != nil {
		return nil, fmt.Errorf("ai bundle: provider registry: %w", err)
	}
	b.registry = registry
	return registry, nil
}

// Bundle returns the TonkaGoAI bundle for registration with
// tonkago.WithBundle.
func Bundle() tonkago.Bundle {
	b := &aiBundle{}
	b.providersAPI = &providersAPI{bundle: b}
	b.generateAPI = &generateAPI{bundle: b}
	return b
}
