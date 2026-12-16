package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

// A platform administrator can point the shared CodeBuddy key at a
// self-hosted model service. Every path that borrows the shared key must hand
// the service address down together with the key and its environment, while a
// member who has a key of their own keeps their own endpoint.
func TestSharedServiceAddressReachesEveryBorrowedUser(t *testing.T) {
	st, member := sponsorFixture(t)
	stubCLIModelDiscovery(t)
	const address = "https://llm.example.com/v1"
	if err := st.SetPlatformCodeBuddyKey(repo.PlatformCodeBuddyKeyUpdate{
		APIKey: "platform-secret", InternetEnvironment: "internal", BaseURL: address,
		Models: []string{"glm-5.1", "kimi-k2.6"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	stored, _ := st.User(member.ID)
	h := &assistantHandlers{deps: &deps{repo: st}}

	chatUser, shared, ok := h.assistantChatUser(stored)
	if !ok || !slices.Equal(shared, []string{"glm-5.1", "kimi-k2.6"}) {
		t.Fatalf("shared chat user: ok=%v shared=%v", ok, shared)
	}
	if chatUser.CodeBuddyBaseURL != address || chatUser.CodeBuddyAPIKey != "platform-secret" || chatUser.CodeBuddyInternetEnvironment != "internal" {
		t.Fatalf("a chat turn on the shared key must carry the shared service address: %+v", chatUser)
	}
	if len(chatUser.CodeBuddyModels) != 0 {
		t.Fatal("a chat turn on the shared key must clear the personal model catalog")
	}

	scheduled, models, ok := scheduleCredentialUser(st, stored, "", assistantEngineCodeBuddy)
	if !ok || len(models) != 2 || scheduled.CodeBuddyBaseURL != address || scheduled.CodeBuddyAPIKey != "platform-secret" {
		t.Fatalf("a scheduled run on the shared key must carry the shared service address: ok=%v models=%v user=%+v", ok, models, scheduled)
	}

	// A member with their own key keeps their own key and endpoint.
	personal := "https://personal.example/v1"
	if _, err := st.UpdateUserCredentials(member.ID, repo.UserCredentialUpdate{CodeBuddyAPIKey: "own-secret", CodeBuddyBaseURL: &personal}); err != nil {
		t.Fatal(err)
	}
	own, _ := st.User(member.ID)
	if got, shared, ok := h.assistantChatUser(own); !ok || len(shared) != 0 || got.CodeBuddyBaseURL != personal || got.CodeBuddyAPIKey != "own-secret" {
		t.Fatalf("a personal key must not be replaced by the shared service: ok=%v user=%+v", ok, got)
	}
	if got, _, ok := scheduleCredentialUser(st, own, "", assistantEngineCodeBuddy); !ok || got.CodeBuddyBaseURL != personal || got.CodeBuddyAPIKey != "own-secret" {
		t.Fatalf("a personal key must stay on its own endpoint for scheduled runs: ok=%v user=%+v", ok, got)
	}
}

// A custom service address owns its model names, so the member model list must
// not run the official CLI discovery for it. The official endpoint keeps
// discovering exactly as before, and the list stays the allowed models only.
func TestSharedServiceAddressSkipsOfficialCLIDiscovery(t *testing.T) {
	st, member := sponsorFixture(t)
	stubCLIModelDiscovery(t)
	discoveries := 0
	discoverCLIModels = func(context.Context, string, string) []string {
		discoveries++
		return []string{"claude-opus-5"}
	}
	if err := st.SetPlatformCodeBuddyKey(repo.PlatformCodeBuddyKeyUpdate{
		APIKey: "platform-secret", InternetEnvironment: "internal",
		BaseURL: "https://llm.example.com/v1", Models: []string{"glm-5.1", "kimi-k2.6"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	h := &assistantHandlers{deps: &deps{repo: st}}
	c, rec := workbenchContext(member, http.MethodGet, "/api/assistant/models", &bytes.Buffer{})
	h.models(c)
	var catalog assistantModelCatalog
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &catalog) != nil {
		t.Fatalf("shared catalog: %d %s", rec.Code, rec.Body)
	}
	if discoveries != 0 {
		t.Fatalf("a custom service address must not run the official CLI discovery, got %d runs", discoveries)
	}
	if catalog.Default != "glm-5.1" || len(catalog.Models) != 2 {
		t.Fatalf("the shared catalog must be the allowed list with its first model as the default: %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "platform-secret") || strings.Contains(rec.Body.String(), "llm.example.com") {
		t.Fatalf("the member catalog must not reveal the shared key or its service address: %s", rec.Body)
	}

	// Back on the official endpoint the CLI discovery runs as it always did.
	if err := st.SetPlatformCodeBuddyKey(repo.PlatformCodeBuddyKeyUpdate{
		APIKey: "platform-secret", InternetEnvironment: "internal", BaseURL: "", Models: []string{"glm-5.1"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	c, rec = workbenchContext(member, http.MethodGet, "/api/assistant/models", &bytes.Buffer{})
	h.models(c)
	if rec.Code != http.StatusOK || discoveries != 1 {
		t.Fatalf("the official endpoint must still discover through the CLI: %d %s (%d runs)", rec.Code, rec.Body, discoveries)
	}
}

// The SOP helper that picks a sandbox or a work branch borrows the shared key
// too, so it must carry the shared service address; an out-of-list model and a
// responsible user with their own key keep their existing behaviour.
func TestSOPHelperBorrowsSharedServiceAddress(t *testing.T) {
	st, member := sponsorFixture(t)
	const address = "https://llm.example.com/v1"
	if err := st.SetPlatformCodeBuddyKey(repo.PlatformCodeBuddyKeyUpdate{
		APIKey: "platform-secret", InternetEnvironment: "internal", BaseURL: address,
		Models: []string{"glm-5.1"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	h := &assistantHandlers{deps: &deps{repo: st}}
	execution := domain.TelemetryContext{ProjectID: "platform", ResponsibleUserID: member.ID}
	defaults := domain.AssistantDefaults{Executor: assistantEngineCodeBuddy, Model: "glm-5.1"}
	// The prompt callback is where the borrowed identity first shows up;
	// returning an empty prompt stops before any CLI runs.
	var borrowed domain.User
	if _, err := h.runSOPHelper(context.Background(), execution, defaults, "policy", func(u domain.User) string {
		borrowed = u
		return ""
	}); err == nil {
		t.Fatal("an empty prompt must fail before any model call")
	}
	if borrowed.CodeBuddyBaseURL != address || borrowed.CodeBuddyAPIKey != "platform-secret" || borrowed.CodeBuddyInternetEnvironment != "internal" {
		t.Fatalf("the SOP helper must run on the shared service address: %+v", borrowed)
	}
	if _, err := h.runSOPHelper(context.Background(), execution, domain.AssistantDefaults{Executor: assistantEngineCodeBuddy, Model: "claude-opus-5"}, "policy", func(domain.User) string {
		return "prompt"
	}); err == nil || !strings.Contains(err.Error(), "未在平台共享 CodeBuddy Key 中启用") {
		t.Fatalf("a model outside the allow list must stay refused: %v", err)
	}

	personal := "https://personal.example/v1"
	if _, err := st.UpdateUserCredentials(member.ID, repo.UserCredentialUpdate{CodeBuddyAPIKey: "own-secret", CodeBuddyBaseURL: &personal}); err != nil {
		t.Fatal(err)
	}
	borrowed = domain.User{}
	if _, err := h.runSOPHelper(context.Background(), execution, defaults, "policy", func(u domain.User) string {
		borrowed = u
		return ""
	}); err == nil {
		t.Fatal("an empty prompt must fail before any model call")
	}
	if borrowed.CodeBuddyBaseURL != personal || borrowed.CodeBuddyAPIKey != "own-secret" {
		t.Fatalf("a personal key must keep its own endpoint: %+v", borrowed)
	}
}

// The automatic SOP optimization borrows the shared key only when the project
// explicitly opted in; when it does, the shared service address travels with
// the key and the allow-list rules stay unchanged.
func TestEvolutionSOPBorrowedActorCarriesSharedServiceAddress(t *testing.T) {
	st, member := sponsorFixture(t)
	const address = "https://llm.example.com/v1"
	if err := st.SetPlatformCodeBuddyKey(repo.PlatformCodeBuddyKeyUpdate{
		APIKey: "platform-secret", InternetEnvironment: "internal", BaseURL: address,
		Models: []string{"glm-5.1"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	h := &evolutionHandlers{deps: &deps{repo: st}}
	user, _ := st.User(member.ID)
	actor, model, err := h.sopModelCredentialsFor(user, "codebuddy:glm-5.1", true)
	if err != nil || model != "glm-5.1" || actor.CodeBuddyBaseURL != address || actor.CodeBuddyAPIKey != "platform-secret" || actor.CodeBuddyInternetEnvironment != "internal" {
		t.Fatalf("the SOP optimization must carry the shared service address: err=%v model=%q actor=%+v", err, model, actor)
	}
	if _, _, err := h.sopModelCredentialsFor(user, "codebuddy:glm-5.1", false); err == nil {
		t.Fatal("the shared key must never be borrowed without the explicit opt-in")
	}
	if _, _, err := h.sopModelCredentialsFor(user, "codebuddy:claude-opus-5", true); err == nil || !strings.Contains(err.Error(), "平台共享 CodeBuddy 支持以下模型") {
		t.Fatalf("a model outside the allow list must stay refused: %v", err)
	}

	personal := "https://personal.example/v1"
	if _, err := st.UpdateUserCredentials(member.ID, repo.UserCredentialUpdate{CodeBuddyAPIKey: "own-secret", CodeBuddyBaseURL: &personal}); err != nil {
		t.Fatal(err)
	}
	own, _ := st.User(member.ID)
	actor, _, err = h.sopModelCredentialsFor(own, "codebuddy:glm-5.1", true)
	if err != nil || actor.CodeBuddyBaseURL != personal || actor.CodeBuddyAPIKey != "own-secret" {
		t.Fatalf("a personal key must keep its own endpoint: err=%v actor=%+v", err, actor)
	}
}
