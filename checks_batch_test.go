package tonkagoai

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

type singleCheckHost struct {
	siteTestHost
}

func (h *singleCheckHost) ListDocuments(context.Context, bundle.Access, bundle.DocumentFilter) (bundle.DocumentPage, error) {
	docs := []bundle.Document{
		{ID: 301, SiteKey: "other", Published: true, Path: "/other", Type: bundle.DocumentTypeDocument},
		{ID: 302, SiteKey: "a", Type: bundle.DocumentTypeFolder},
		{ID: 303, SiteKey: "a", Type: bundle.DocumentTypeLink, LinkTarget: "/other"},
	}
	for i := 1; i <= 101; i++ {
		docs = append(docs, bundle.Document{ID: int64(i), SiteKey: "a", Type: bundle.DocumentTypeDocument, Published: true, SeoTitle: "Title", SeoDescription: "Body"})
	}
	return bundle.DocumentPage{Items: docs, Total: int64(len(docs))}, nil
}
func checkFixtureFields(id int64) []bundle.Editable {
	if id == 5 {
		return nil
	}
	return []bundle.Editable{{Name: "body", Type: "input", Data: map[string]any{"text": ""}}}
}
func (h *singleCheckHost) DocumentEditables(_ context.Context, _ bundle.Access, id int64) ([]bundle.Editable, error) {
	h.reads = append(h.reads, id)
	if id == 5 {
		return nil, bundle.ErrForbidden
	}
	return checkFixtureFields(id), nil
}

type bulkCheckHost struct {
	singleCheckHost
	batches [][]int64
	fail    bool
}

func (h *bulkCheckHost) DocumentEditablesBatch(_ context.Context, _ bundle.Access, ids []int64) (map[int64][]bundle.Editable, error) {
	h.batches = append(h.batches, slices.Clone(ids))
	if h.fail {
		return nil, errors.New("read failed")
	}
	out := map[int64][]bundle.Editable{}
	for _, id := range ids {
		if id != 5 {
			out[id] = checkFixtureFields(id)
		}
	}
	return out, nil
}
func TestCheckBatchMatchesSingleReads(t *testing.T) {
	check := func(h bundle.Host) *checkReport {
		b := &aiBundle{host: h}
		report, err := b.checkSite(t.Context(), bundle.Access{}, "a")
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	single := &singleCheckHost{}
	want := check(single)
	if want.Scanned != 102 || len(single.reads) != 101 || len(want.Findings) < 100 {
		t.Fatal(want.Scanned, len(single.reads), len(want.Findings))
	}
	for _, fail := range []bool{false, true} {
		h := &bulkCheckHost{fail: fail}
		got := check(h)
		if got.Scanned != want.Scanned || !slices.Equal(got.Findings, want.Findings) {
			t.Fatal("changed findings", fail)
		}
		if len(h.batches) != 2 || !slices.Equal(slices.Concat(h.batches...), single.reads) {
			t.Fatal(h.batches)
		}
		if (fail && !slices.Equal(h.reads, single.reads)) || (!fail && len(h.reads) > 0) {
			t.Fatal("unexpected retries", h.reads)
		}
	}
}
