package tonkagoai

import (
	"net/http"

	"github.com/tonkago/tonkago"
)

// aiBundle implements the public TonkaGo bundle contract.
var _ tonkago.Bundle = (*aiBundle)(nil)

type aiBundle struct {
	providersAPI *providersAPI
}

func (b *aiBundle) Manifest() tonkago.BundleManifest {
	return BundleManifest
}

func (b *aiBundle) AdminHandler() http.Handler {
	return http.HandlerFunc(serveAdmin)
}

// Bundle returns the TonkaGoAI bundle for registration with
// tonkago.WithBundle.
func Bundle() tonkago.Bundle {
	return &aiBundle{}
}