package repo

import (
	"errors"
	"strings"
	"testing"
)

// The shared CodeBuddy key carries an optional model service address: a row
// saved before the column existed reads as the official endpoint, and a saved
// address is returned by both the status and the lent key.
func TestPlatformSharedCodeBuddyKeyBaseURL(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if got := s.PlatformCodeBuddyKeyStatus(); got.BaseURL != "" {
		t.Fatalf("unconfigured base URL = %q", got.BaseURL)
	}
	if err := s.SetPlatformCodeBuddyKey(PlatformCodeBuddyKeyUpdate{APIKey: "ck_shared", InternetEnvironment: "internal", Models: []string{"glm-5.1"}}, 0); err != nil {
		t.Fatal(err)
	}
	if key, ok := s.SharedCodeBuddyKey(); !ok || key.BaseURL != "" {
		t.Fatalf("key without an address = %+v", key)
	}
	const address = "https://llm.example.com/v1"
	if err := s.SetPlatformCodeBuddyKey(PlatformCodeBuddyKeyUpdate{APIKey: "ck_shared", InternetEnvironment: "internal", BaseURL: " " + address + " ", Models: []string{"glm-5.1", "kimi-k2.6"}}, 0); err != nil {
		t.Fatal(err)
	}
	if key, ok := s.SharedCodeBuddyKey(); !ok || key.BaseURL != address || key.APIKey != "ck_shared" || strings.Join(key.Models, ",") != "glm-5.1,kimi-k2.6" {
		t.Fatalf("stored key = %+v", key)
	}
	if status := s.PlatformCodeBuddyKeyStatus(); !status.Configured || status.BaseURL != address || status.InternetEnvironment != "internal" {
		t.Fatalf("status = %+v", status)
	}

	// Updating the models keeps the stored key and address.
	if err := s.SetPlatformCodeBuddyKey(PlatformCodeBuddyKeyUpdate{InternetEnvironment: "internal", BaseURL: address, Models: []string{"kimi-k2.6"}}, 0); err != nil {
		t.Fatal(err)
	}
	if key, _ := s.SharedCodeBuddyKey(); key.APIKey != "ck_shared" || key.BaseURL != address || strings.Join(key.Models, ",") != "kimi-k2.6" {
		t.Fatalf("models-only update = %+v", key)
	}

	// Moving the stored key to another host (or clearing the address) needs the
	// key again, so it cannot be redirected silently.
	for _, next := range []string{"", "https://other.example.com/v1"} {
		if err := s.SetPlatformCodeBuddyKey(PlatformCodeBuddyKeyUpdate{InternetEnvironment: "internal", BaseURL: next, Models: []string{"kimi-k2.6"}}, 0); !errors.Is(err, ErrSharedCodeBuddyBaseURLKeyRequired) {
			t.Fatalf("address change to %q without a key: %v", next, err)
		}
		if key, _ := s.SharedCodeBuddyKey(); key.BaseURL != address || key.APIKey != "ck_shared" {
			t.Fatalf("rejected change altered the key: %+v", key)
		}
	}
	if err := s.SetPlatformCodeBuddyKey(PlatformCodeBuddyKeyUpdate{APIKey: "ck_rotated", InternetEnvironment: "internal", BaseURL: "https://other.example.com/v1", Models: []string{"kimi-k2.6"}}, 0); err != nil {
		t.Fatal(err)
	}
	if key, _ := s.SharedCodeBuddyKey(); key.APIKey != "ck_rotated" || key.BaseURL != "https://other.example.com/v1" {
		t.Fatalf("rotated key with a new address = %+v", key)
	}

	// Clearing the whole shared key removes the address with it.
	if err := s.ClearPlatformCodeBuddyKey(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.SharedCodeBuddyKey(); ok {
		t.Fatal("a cleared shared key must not be lent")
	}
	if status := s.PlatformCodeBuddyKeyStatus(); status.Configured || status.BaseURL != "" {
		t.Fatalf("status after clear = %+v", status)
	}
	if err := s.SetPlatformCodeBuddyKey(PlatformCodeBuddyKeyUpdate{InternetEnvironment: "", Models: []string{"glm-5.1"}}, 0); !errors.Is(err, ErrSharedCodeBuddyKeyRequired) {
		t.Fatalf("configuring without a key: %v", err)
	}
}
