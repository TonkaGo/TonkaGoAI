package tonkagoai

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

type assetSingleHost struct {
	singleCheckHost
	lookups []int64
}

func (h *assetSingleHost) DocumentEditables(_ context.Context, _ bundle.Access, id int64) ([]bundle.Editable, error) {
	fields := []bundle.Editable{
		{Name: "image", Type: "image", Data: map[string]any{"asset_id": float64(id), "alt": "Example"}},
		{Name: "reused", Type: "image", Data: map[string]any{"assetId": "3", "alt": "Example"}},
	}
	if id == 1 {
		fields = append(fields, bundle.Editable{Name: "denied", Type: "image", Data: map[string]any{"id": int64(2)}},
			bundle.Editable{Name: "other", Type: "image", Data: map[string]any{"id": int64(102), "alt": "Example"}},
			bundle.Editable{Name: "last", Type: "image", Data: map[string]any{"id": int64(103), "alt": "Example"}})
	}
	return fields, nil
}

func (h *assetSingleHost) GetAsset(_ context.Context, _ bundle.Access, id int64) (*bundle.Asset, error) {
	h.lookups = append(h.lookups, id)
	switch id {
	case 1:
		return nil, nil
	case 2:
		return nil, bundle.ErrForbidden
	}
	return &bundle.Asset{ID: id}, nil
}

type assetCheckHost struct {
	assetSingleHost
	checks []int64
	fail   bool
}

func (h *assetCheckHost) AssetAvailability(_ context.Context, _ bundle.Access, ids []int64) (map[int64]bool, error) {
	if len(ids) > bundle.AssetCheckBatchSize {
		panic("oversized batch")
	}
	h.checks = append(h.checks, ids...)
	if h.fail {
		return nil, errors.New("unavailable")
	}
	result := map[int64]bool{}
	for _, id := range ids {
		if id != 2 {
			result[id] = id != 1
		}
	}
	return result, nil
}

func TestAssetCheckPreservesFindings(t *testing.T) {
	run := func(host bundle.Host) *checkReport {
		b := &aiBundle{host: host}
		report, err := b.checkSite(t.Context(), bundle.Access{}, "a")
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	previous := &assetSingleHost{}
	want := run(previous)
	counts := map[string]int{}
	for _, finding := range want.Findings {
		counts[finding.Code]++
		if finding.Code == "broken_image" && finding.Field == "denied" {
			t.Fatal(finding)
		}
	}
	if counts["broken_image"] != 1 || counts["image_alt_missing"] != 1 || len(previous.lookups) != 103 {
		t.Fatal(counts, previous.lookups)
	}
	for _, fail := range []bool{false, true} {
		h := &assetCheckHost{fail: fail}
		got := run(h)
		if !slices.Equal(h.checks, previous.lookups) || !slices.Equal(got.Findings, want.Findings) || got.Scanned != want.Scanned {
			t.Fatal("report mismatch", fail, h.checks)
		}
		if !fail && len(h.lookups) != 0 || fail && !slices.Equal(h.lookups, previous.lookups) {
			t.Fatal("unexpected fallback", h.lookups)
		}
	}
}
