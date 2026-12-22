package tonkagoai

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/migrations"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
	"github.com/TonkaGo/TonkaGoCore/bundle/secret"
)

func TestProviderStorageProtection(t *testing.T) {
	ctx := t.Context()
	db := bundletest.DB(t, "ai", migrations.FS)
	store := &pgxProviderStore{pool: db}
	t.Setenv(previousSecretEnv, "")
	t.Setenv(provider.SecretEnvVar(), "")
	cfg := &provider.StoreConfig{Providers: []provider.Config{{Name: "fixture", APIKey: "private-token"}}}
	if err := store.Save(ctx, cfg); !errors.Is(err, secret.ErrKey) {
		t.Fatal("unprotected write", err)
	}
	if err := store.Save(ctx, &provider.StoreConfig{}); err != nil {
		t.Fatal(err)
	}
	key, _ := provider.SecretKey("fixture-server-secret")
	old, err := secret.Seal(key, "second-private")
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf(`{"future":1,"providers":[{"name":"a","api_key":"private-token","future":"kept"},{"name":"b","api_key":%q}]}`, old)
	write := func(value string) {
		t.Helper()
		if _, err := db.Exec(ctx, `UPDATE ai_providers SET config=$1::jsonb WHERE key=$2`, value, provider.StoreKey); err != nil {
			t.Fatal(err)
		}
	}
	read := func() (string, string) {
		t.Helper()
		var data, version string
		if err := db.QueryRow(ctx, `SELECT config::text,xmin::text FROM ai_providers WHERE key=$1`, provider.StoreKey).Scan(&data, &version); err != nil {
			t.Fatal(err)
		}
		return data, version
	}
	write(raw)
	before, v := read()
	for _, bad := range []string{"", "other-server-key"} {
		t.Setenv(provider.SecretEnvVar(), bad)
		if _, err := store.Load(ctx); err == nil {
			t.Fatal("expected load failure")
		}
		if err := store.Save(ctx, &provider.StoreConfig{}); err == nil {
			t.Fatal("overwrote unreadable configuration")
		}
		if data, _ := read(); data != before {
			t.Fatal("changed provider row")
		}
	}
	t.Setenv(provider.SecretEnvVar(), "fixture-server-secret")
	loaded, err := store.Load(ctx)
	if err != nil || loaded.Providers[0].APIKey != "private-token" || loaded.Providers[1].APIKey != "second-private" {
		t.Fatal("migration failed", err)
	}
	data, version := read()
	if strings.Contains(data, "private-token") || !strings.Contains(data, old) || strings.Count(data, "enc:v1:") != 2 || !strings.Contains(data, "kept") || strings.Count(data, "future") != 2 {
		t.Fatal("unexpected migration result")
	}
	if _, err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if _, again := read(); again != version {
		t.Fatal("read rewrote encrypted row")
	}
	if err := store.Save(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Providers[0].APIKey != "private-token" {
		t.Fatal("modified caller")
	}
	if err := store.rewrite(ctx, key, []byte(before), v, loaded, false); err == nil {
		t.Fatal("accepted stale migration")
	}
	if data, _ := read(); strings.Contains(data, "private-token") || strings.Contains(data, old) {
		t.Fatal("invalid stored result")
	}
	a := providersAPI{bundle: &aiBundle{store: store}}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/admin/plugins/ai/providers/api", nil))
	text := w.Body.String()
	if w.Code != 200 || !strings.Contains(text, `"has_api_key":true`) || strings.Contains(text, "private-token") || strings.Contains(text, "enc:v1:") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("provider response")
	}
	t.Setenv(previousSecretEnv, "")
	t.Setenv(provider.SecretEnvVar(), "")
	w = httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/admin/plugins/ai/providers/api", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "TONKAGO_AI_SECRET_KEY") {
		t.Fatal("missing configuration hint", w.Code)
	}
}

func TestProviderRotation(t *testing.T) {
	ctx := t.Context()
	db := bundletest.DB(t, "ai", migrations.FS)
	store := &pgxProviderStore{pool: db}
	const original = "old-test-secret"
	const replacement = "new-test-secret"
	t.Setenv(previousSecretEnv, "")
	t.Setenv(provider.SecretEnvVar(), original)
	config := &provider.StoreConfig{Providers: []provider.Config{{Name: "first", APIKey: "test-one"}, {Name: "second", APIKey: "test-two"}, {Name: "local"}}}
	if err := store.Save(ctx, config); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		t.Helper()
		var raw string
		if err := db.QueryRow(ctx, `SELECT config::text FROM ai_providers WHERE key=$1`, provider.StoreKey).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	write := func(raw string) {
		t.Helper()
		if _, err := db.Exec(ctx, `UPDATE ai_providers SET config=$1::jsonb WHERE key=$2`, raw, provider.StoreKey); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := read()
	t.Setenv(provider.SecretEnvVar(), replacement)
	t.Setenv(previousSecretEnv, "wrong")
	reject := func() {
		t.Helper()
		before := read()
		if _, err := store.Load(ctx); err == nil || read() != before {
			t.Fatal("rotation must fail without modifying credentials")
		}
	}
	reject()
	t.Setenv(previousSecretEnv, original)
	t.Setenv(provider.SecretEnvVar(), "")
	reject()
	t.Setenv(provider.SecretEnvVar(), replacement)
	old, err := provider.LoadStoreConfig([]byte(snapshot))
	if err != nil {
		t.Fatal(err)
	}
	newKey, _ := provider.SecretKey(replacement)
	first, err := secret.Seal(newKey, "test-one")
	if err != nil {
		t.Fatal(err)
	}
	// Mixed keys must not pass because the first attempt partially succeeded.
	write(strings.Replace(snapshot, old.Providers[0].APIKey, first, 1))
	reject()
	write(strings.Replace(snapshot, old.Providers[1].APIKey, "enc:v1:!", 1))
	reject()
	write(snapshot)
	// A database failure after verification must leave the original row intact.
	if _, err := db.Exec(ctx, `ALTER TABLE ai_providers ADD CONSTRAINT block_rotation CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	reject()
	if _, err := db.Exec(ctx, `ALTER TABLE ai_providers DROP CONSTRAINT block_rotation`); err != nil {
		t.Fatal(err)
	}
	verify := func() {
		t.Helper()
		got, err := store.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range config.Providers {
			if got.Providers[i].APIKey != c.APIKey {
				t.Fatal("credential changed")
			}
		}
	}
	verify()
	rotated := read()
	if rotated == snapshot || strings.Contains(rotated, "test-one") || strings.Contains(rotated, "test-two") || strings.Count(rotated, "enc:v1:") != 2 {
		t.Fatal("unexpected rotated row")
	}
	verify()
	t.Setenv(previousSecretEnv, "")
	verify()
	if read() != rotated {
		t.Fatal("repeat load rewrote row")
	}
	t.Setenv(provider.SecretEnvVar(), original)
	reject()
}
