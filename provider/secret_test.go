package provider

import "testing"

func TestSecretRoundTrip(t *testing.T) {
	key, err := SecretKey("test-secret")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := EncryptAPIKey(key, "sk-123")
	if err != nil {
		t.Fatal(err)
	}
	if enc == "sk-123" || len(enc) < 20 {
		t.Fatalf("expected encrypted value, got %q", enc)
	}
	dec, err := DecryptAPIKey(key, enc)
	if err != nil {
		t.Fatal(err)
	}
	if dec != "sk-123" {
		t.Fatalf("decrypted = %q", dec)
	}
}

func TestSecretPlaintextPassthrough(t *testing.T) {
	key, _ := SecretKey("")
	out, err := DecryptAPIKey(key, "plain")
	if err != nil || out != "plain" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	out, err = EncryptAPIKey(key, "plain")
	if err != nil || out != "plain" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestStoreConfigEncryptDecrypt(t *testing.T) {
	key, _ := SecretKey("s3cret")
	cfg := &StoreConfig{Providers: []Config{{Name: "a", Kind: "openai", APIKey: "sk-9"}}}
	if err := EncryptStoreConfig(key, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Providers[0].APIKey == "sk-9" {
		t.Fatal("api key not encrypted")
	}
	if err := DecryptStoreConfig(key, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Providers[0].APIKey != "sk-9" {
		t.Fatalf("got %q", cfg.Providers[0].APIKey)
	}
}
