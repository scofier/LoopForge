package repo

import (
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestSharedCodeBuddyBaseURLFromEnvValidatesTheDeploymentAddress(t *testing.T) {
	for _, tc := range []struct {
		name     string
		value    string
		want     string
		wantFail bool
	}{
		{"unset", "", "", false},
		{"blank", " \t ", "", false},
		{"trimmed", "  https://gw.example/v1  ", "https://gw.example/v1", false},
		{"loopback", "http://127.0.0.1:8080/v1", "http://127.0.0.1:8080/v1", false},
		{"host", "https://gw.example", "https://gw.example", false},
		{"prefix", "https://gw.example/prefix/v1", "https://gw.example/prefix/v1", false},
		{"scheme", "ftp://gw.example", "", true},
		{"userinfo", "https://user:pass@gw.example/v1", "", true},
		{"query", "https://gw.example/v1?x=1", "", true},
		{"fragment", "https://gw.example/v1#f", "", true},
		{"no host", "https://", "", true},
		{"too long", "https://gw.example/" + strings.Repeat("a", 2048), "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(SharedCodeBuddyBaseURLEnv, tc.value)
			got, err := SharedCodeBuddyBaseURLFromEnv()
			if tc.wantFail {
				if err == nil || !strings.Contains(err.Error(), SharedCodeBuddyBaseURLEnv) || !strings.Contains(err.Error(), strings.TrimSpace(tc.value)) {
					t.Fatalf("value %q: err = %v", tc.value, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("value %q = %q, %v; want %q", tc.value, got, err, tc.want)
			}
		})
	}
}

func TestSharedCodeBuddyKeyCarriesTheDeploymentBaseURL(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.PutUser(domain.User{ID: 11, LoginName: "sponsor", CodeBuddyAPIKey: "ck_sponsor", CodeBuddyInternetEnvironment: "internal"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(CodeBuddySponsorLoginEnv, "sponsor")
	t.Setenv(SharedCodeBuddyBaseURLEnv, "")
	key, ok := s.SharedCodeBuddyKey()
	if !ok || key.SponsorID != 11 || key.BaseURL != "" {
		t.Fatalf("legacy sponsor without the variable = %+v, %v", key, ok)
	}
	t.Setenv(SharedCodeBuddyBaseURLEnv, " https://gw.example/v1 ")
	key, ok = s.SharedCodeBuddyKey()
	if !ok || key.SponsorID != 11 || key.BaseURL != "https://gw.example/v1" {
		t.Fatalf("legacy sponsor with the variable = %+v, %v", key, ok)
	}
	if err := s.SetPlatformCodeBuddyKey(PlatformCodeBuddyKeyUpdate{APIKey: "ck_platform", InternetEnvironment: "internal", Models: []string{"glm-5.1", "kimi-k2.6"}}, 0); err != nil {
		t.Fatal(err)
	}
	key, ok = s.SharedCodeBuddyKey()
	if !ok || key.SponsorID != 0 || key.APIKey != "ck_platform" || key.BaseURL != "https://gw.example/v1" ||
		strings.Join(key.Models, ",") != "glm-5.1,kimi-k2.6" {
		t.Fatalf("platform shared key with the variable = %+v, %v", key, ok)
	}
	t.Setenv(SharedCodeBuddyBaseURLEnv, "")
	if key, ok = s.SharedCodeBuddyKey(); !ok || key.BaseURL != "" {
		t.Fatalf("platform shared key without the variable = %+v, %v", key, ok)
	}
}
