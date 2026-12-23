package tonkagoai

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/migrations"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// aiBundle implements the public TonkaGo bundle contract.
var (
	_ tonkago.Bundle              = (*aiBundle)(nil)
	_ bundle.HostAware            = (*aiBundle)(nil)
	_ bundle.MigrationProvider    = (*aiBundle)(nil)
	_ bundle.WorkerProvider       = (*aiBundle)(nil)
	_ bundle.PublicRouteProvider  = (*aiBundle)(nil)
	_ tonkago.IntegrationProvider = (*aiBundle)(nil)
	_ tonkago.EventSubscriber     = (*aiBundle)(nil)
)

type aiBundle struct {
	providersAPI *providersAPI
	generateAPI  *generateAPI

	mu       sync.Mutex
	db       bundle.DB
	store    providerStore
	registry *provider.Registry
	// registryFile is the version of the providers file in registry.
	registryFile string
	host         bundle.Host
	// media remembers results and limits of the image libraries.
	media mediaSearch

	// triggers caches which element events enabled flows listen to
	// (flow_events.go).
	triggers triggerIndex

	// webhooks limits the calls per webhook flow.
	webhooks webhookLimit

	// permit replaces the rights check in package tests (which have no
	// host to issue an access). Never set in production code.
	permit func(permission string) bool
}

func (b *aiBundle) Manifest() tonkago.BundleManifest {
	return BundleManifest
}

func (b *aiBundle) AdminHandler() http.Handler {
	return http.HandlerFunc(b.serveAdmin)
}

// Migrations exposes the bundle migrations (goose format). The core
// applies them after its own set with the bundle's own version table
// (goose_bundle_ai).
func (b *aiBundle) Migrations() fs.FS {
	return migrations.FS
}

// BindHost receives the core host (optional extension point).
func (b *aiBundle) BindHost(h bundle.Host) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.host = h
	// Usage and history are available before the first provider call.
	b.db = h.DB()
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

// Store lazily builds the provider store on the database handle the
// host hands out for the bundle's own tables (ai_*). Core data
// (documents, objects, languages, assets) is never read from the
// database directly: it goes through bundle.Host, rights-scoped.
func (b *aiBundle) Store() (providerStore, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ensureStoreLocked()
}

// ensureStoreLocked builds the store when b.mu is already held.
func (b *aiBundle) ensureStoreLocked() (providerStore, error) {
	if b.store != nil {
		return b.store, nil
	}
	if b.host == nil {
		return nil, errNoHost
	}
	db := b.host.DB()
	if db == nil {
		return nil, fmt.Errorf("ai bundle: database not available")
	}
	if b.db == nil {
		b.db = db
	}
	b.store = NewPGXProviderStore(db)
	return b.store, nil
}

// errNoHost is returned before the core bound its host.
const errNoHost textutil.MessageError = "Core host not available."

// requestAccess is the access of the studio user of an admin request:
// every user-triggered action runs with exactly the rights the studio
// grants that user (path workspaces, class whitelist).
func (b *aiBundle) requestAccess(r *http.Request) (bundle.Access, error) {
	if b.host == nil {
		return bundle.Access{}, errNoHost
	}
	access, err := b.host.AccessFromRequest(r)
	if permission := permissions.Required(r.URL.Path, r.Method); permission != "" {
		access = access.ForSitePermission(permission, permissions.Manage)
	}
	return access, err
}

// Registry lazily builds the provider registry from the providers file
// of the project and the stored config.
func (b *aiBundle) Registry() (*provider.Registry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	path := providersFilePath()
	version := providersFileVersion(path)
	if b.registry != nil && b.registryFile == version {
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
	fromFile, err := loadProvidersFile(path)
	if err != nil {
		slog.Error("ai bundle: providers file ignored", "error", err)
	}
	registry, err := provider.NewRegistry(mergeProviders(fromFile, cfg.Providers))
	if err != nil {
		return nil, fmt.Errorf("ai bundle: provider registry: %w", err)
	}
	b.registry, b.registryFile = registry, version
	return registry, nil
}

// resetRegistry drops the cached provider registry so the next call
// reads the saved configuration (after the provider page saved).
func (b *aiBundle) resetRegistry() {
	b.mu.Lock()
	b.registry = nil
	b.mu.Unlock()
}

// Bundle returns the TonkaGoAI bundle for registration with
// tonkago.WithBundle.
func Bundle() tonkago.Bundle {
	b := &aiBundle{}
	b.triggers.wake = make(chan struct{}, 1)
	b.providersAPI = &providersAPI{bundle: b}
	b.generateAPI = &generateAPI{bundle: b}
	return b
}
