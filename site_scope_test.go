package tonkagoai

import (
	"context"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"net/http"
	"net/http/httptest"
	"testing"
)

type siteTestHost struct {
	bundle.Host
	reads []int64
}

func (h *siteTestHost) AccessFromRequest(*http.Request) (bundle.Access, error) {
	return bundle.Access{}, nil
}
func (h *siteTestHost) ListDocuments(_ context.Context, _ bundle.Access, f bundle.DocumentFilter) (bundle.DocumentPage, error) {
	if !f.IncludeSite {
		return bundle.DocumentPage{}, nil
	}
	return bundle.DocumentPage{PerPage: 500, Total: 2, Items: []bundle.Document{
		{ID: 1, SiteKey: "first", Type: bundle.DocumentTypeDocument, Path: "/a", Published: true},
		{ID: 2, SiteKey: "second", Type: bundle.DocumentTypeDocument, Path: "/b", Published: true},
	}}, nil
}

func (h *siteTestHost) Languages(context.Context) ([]bundle.Language, error) { return nil, nil }
func (h *siteTestHost) DocumentEditables(_ context.Context, _ bundle.Access, id int64) ([]bundle.Editable, error) {
	h.reads = append(h.reads, id)
	return nil, nil
}
func TestSiteCheckLimitsEditableReads(t *testing.T) {
	h := &siteTestHost{}
	b := &aiBundle{host: h}
	for _, q := range []struct {
		query  string
		status int
	}{{"site=missing", 404}, {"site=first&site=second", 400}, {"site=second", 200}} {
		w := httptest.NewRecorder()
		b.serveChecks(w, httptest.NewRequest("POST", "/admin/plugins/ai/checks/run?"+q.query, nil))
		if w.Code != q.status {
			t.Fatal(q, w.Code)
		}
	}
	if len(h.reads) != 1 || h.reads[0] != 2 {
		t.Fatal(h.reads)
	}
}
