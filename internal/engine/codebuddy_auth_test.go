package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
	"agentflow/internal/runtime"
)

func TestResolveCodeBuddyAPIKeyFromUserOnly(t *testing.T) {
	t.Setenv(codeBuddyAPIKeyEnv, "ck_host")
	t.Setenv(codeBuddyInternetEnv, "ioa")
	t.Setenv(repo.CodeBuddySponsorLoginEnv, "")
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.PutUser(domain.User{ID: 21, LoginName: "owner", CodeBuddyAPIKey: "ck_user", CodeBuddyInternetEnvironment: "private-net"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutUser(domain.User{ID: 22, LoginName: "newcomer"}); err != nil {
		t.Fatal(err)
	}
	if got := resolveCodeBuddyCredential(s, 21); got.APIKey != "ck_user" || got.InternetEnvironment != "private-net" || got.Sponsored {
		t.Fatalf("typed user credential = %+v", got)
	}
	if got := resolveCodeBuddyCredential(s, 22); got.APIKey != "" || got.Sponsored {
		t.Fatalf("user without key and no sponsor must not use host env, got %+v", got)
	}
	if got := resolveCodeBuddyCredential(s, 999); got.APIKey != "" || got.InternetEnvironment != "" {
		t.Fatalf("missing user must not use host env, got %+v", got)
	}
	if got := resolveCodeBuddyCredential(nil, 21); got.APIKey != "" {
		t.Fatalf("nil store = %+v", got)
	}
}

// A user without a key of their own runs LOOPs on the sponsor's key, marked
// sponsored so the engine pins the sponsored model.
func TestResolveCodeBuddyCredentialFallsBackToSponsor(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, user := range []domain.User{
		{ID: 21, LoginName: "owner", CodeBuddyAPIKey: "ck_user"},
		{ID: 22, LoginName: "newcomer", CodeBuddyInternetEnvironment: "ioa"},
		{ID: 23, LoginName: "sponsor", CodeBuddyAPIKey: "ck_sponsor", CodeBuddyInternetEnvironment: "internal"},
	} {
		if err := s.PutUser(user); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(repo.CodeBuddySponsorLoginEnv, "sponsor")
	if got := resolveCodeBuddyCredential(s, 22); got.APIKey != "ck_sponsor" || got.InternetEnvironment != "internal" || !got.Sponsored {
		t.Fatalf("newcomer credential = %+v", got)
	}
	if got := resolveCodeBuddyCredential(s, 21); got.APIKey != "ck_user" || got.Sponsored {
		t.Fatalf("own key must win over sponsor, got %+v", got)
	}
	if got := resolveCodeBuddyCredential(s, 23); got.APIKey != "ck_sponsor" || got.Sponsored {
		t.Fatalf("sponsor runs on its own key, got %+v", got)
	}
	if got := resolveCodeBuddyCredential(s, 999); got.APIKey != "" {
		t.Fatalf("unknown user must not borrow the sponsor key, got %+v", got)
	}
	if got := resolveCodeBuddyCredential(s, 22); len(got.SponsoredModels) != 1 || got.SponsoredModels[0] != repo.SponsoredCodeBuddyModel {
		t.Fatalf("legacy sponsor models = %+v", got)
	}
	t.Setenv(repo.CodeBuddySponsorLoginEnv, "nobody")
	if got := resolveCodeBuddyCredential(s, 22); got.APIKey != "" || got.Sponsored {
		t.Fatalf("missing sponsor account = %+v", got)
	}
}

// The key configured under 平台管理 wins over the legacy sponsor account and
// carries the administrator's model list.
func TestResolveCodeBuddyCredentialUsesPlatformSharedKey(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, user := range []domain.User{
		{ID: 21, LoginName: "owner", CodeBuddyAPIKey: "ck_user"},
		{ID: 22, LoginName: "newcomer"},
		{ID: 23, LoginName: "sponsor", CodeBuddyAPIKey: "ck_sponsor"},
	} {
		if err := s.PutUser(user); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(repo.CodeBuddySponsorLoginEnv, "sponsor")
	if err := s.SetPlatformCodeBuddyKey(repo.PlatformCodeBuddyKeyUpdate{APIKey: "ck_platform", InternetEnvironment: "internal", Models: []string{"glm-5.1", "kimi-k2.6"}}, 21); err != nil {
		t.Fatal(err)
	}
	got := resolveCodeBuddyCredential(s, 22)
	if got.APIKey != "ck_platform" || got.InternetEnvironment != "internal" || !got.Sponsored || strings.Join(got.SponsoredModels, ",") != "glm-5.1,kimi-k2.6" {
		t.Fatalf("platform shared credential = %+v", got)
	}
	if got := resolveCodeBuddyCredential(s, 23); got.APIKey != "ck_sponsor" || got.Sponsored {
		t.Fatalf("a user with a key keeps it, got %+v", got)
	}
	if err := s.ClearPlatformCodeBuddyKey(); err != nil {
		t.Fatal(err)
	}
	if got := resolveCodeBuddyCredential(s, 22); got.APIKey != "ck_sponsor" || !got.Sponsored {
		t.Fatalf("clearing the platform key falls back to the legacy sponsor, got %+v", got)
	}
}

// A shared-key CodeBuddy node keeps the role's model when the administrator
// allowed it.
func TestSponsoredExecutorKeepsAllowedRoleModel(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := New(st, runtime.NewManager(t.TempDir()))
	var observed []domain.TelemetryEvent
	sink := func(event domain.TelemetryEvent) { observed = append(observed, event) }
	got := e.sponsoredExecutor("missing-run", domain.ExecutorDefinition{Kind: "codebuddy", Model: "kimi-k2.6"}, []string{"glm-5.1", "kimi-k2.6"}, sink)
	if got.Model != "kimi-k2.6" || len(observed) != 1 || strings.Contains(observed[0].Message, "不生效") {
		t.Fatalf("allowed role model = %+v, notice %+v", got, observed)
	}
	got = e.sponsoredExecutor("missing-run", domain.ExecutorDefinition{Kind: "codebuddy"}, []string{"glm-5.1", "kimi-k2.6"}, sink)
	if got.Model != "glm-5.1" {
		t.Fatalf("role without a model uses the shared default, got %+v", got)
	}
}

// A sponsored CodeBuddy node runs an allowed model whatever its role
// configures, says so on the node, and notes it once on the run.
func TestSponsoredExecutorPinsModelAndExplains(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	wf := domain.WorkflowDefinition{ID: "sponsored", Name: "Sponsored", SandboxProfileID: "test-native", Nodes: []domain.WorkflowNode{{ID: "gate", Name: "Gate", Type: "approval", MaxAttempts: 1}}}
	if err = st.PutWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	e := New(st, runtime.NewManager(t.TempDir()))
	run, err := e.Start(wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, st, run.ID, "waiting")
	defer func() { _ = e.Cancel(run.ID) }()
	var observed []domain.TelemetryEvent
	sink := func(event domain.TelemetryEvent) { observed = append(observed, event) }
	for range 2 {
		got := e.sponsoredExecutor(run.ID, domain.ExecutorDefinition{ID: "codebuddy", Kind: "codebuddy", Model: "claude-opus-5", Effort: "high"}, []string{repo.SponsoredCodeBuddyModel}, sink)
		if got.Model != repo.SponsoredCodeBuddyModel || got.Effort != "high" || got.Kind != "codebuddy" {
			t.Fatalf("executor = %+v", got)
		}
	}
	if len(observed) != 2 || observed[0].Model != repo.SponsoredCodeBuddyModel || !strings.Contains(observed[0].Message, "共享 Key") || !strings.Contains(observed[0].Message, "claude-opus-5") || !strings.Contains(observed[0].Message, "不生效") {
		t.Fatalf("node notice = %+v", observed)
	}
	current, _ := st.RunState(run.ID)
	notes := 0
	for _, event := range current.Events {
		if event.Type == sponsoredRunEvent {
			notes++
		}
	}
	if notes != 1 {
		t.Fatalf("run notes = %d, events %+v", notes, current.Events)
	}
}

// A deployment that points the shared key at its own service
// (AGENTFLOW_SHARED_CODEBUDDY_BASE_URL) reaches the engine credential used by
// local sandboxes and execution machines, and leaves personal credentials alone.
func TestResolveCodeBuddyCredentialCarriesSharedBaseURL(t *testing.T) {
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, user := range []domain.User{
		{ID: 21, LoginName: "owner", CodeBuddyAPIKey: "ck_user"},
		{ID: 22, LoginName: "newcomer"},
	} {
		if err := s.PutUser(user); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(repo.CodeBuddySponsorLoginEnv, "")
	t.Setenv(repo.SharedCodeBuddyBaseURLEnv, "")
	if err := s.SetPlatformCodeBuddyKey(repo.PlatformCodeBuddyKeyUpdate{
		APIKey: "ck_platform", InternetEnvironment: "internal", Models: []string{"glm-5.1", "kimi-k2.6"},
	}, 21); err != nil {
		t.Fatal(err)
	}
	if got := resolveCodeBuddyCredential(s, 22); !got.Sponsored || got.BaseURL != "" {
		t.Fatalf("unset variable must keep the official endpoint: %+v", got)
	}
	const baseURL = "https://gw.example/v1"
	t.Setenv(repo.SharedCodeBuddyBaseURLEnv, baseURL)
	got := resolveCodeBuddyCredential(s, 22)
	if !got.Sponsored || got.BaseURL != baseURL || got.APIKey != "ck_platform" || got.InternetEnvironment != "internal" ||
		strings.Join(got.SponsoredModels, ",") != "glm-5.1,kimi-k2.6" {
		t.Fatalf("shared credential = %+v", got)
	}
	if own := resolveCodeBuddyCredential(s, 21); own.Sponsored || own.BaseURL != "" || own.APIKey != "ck_user" {
		t.Fatalf("personal credential was changed: %+v", own)
	}
	credentials := New(s, nil).resolveRunCredentials(domain.Run{ExecutionContext: domain.TelemetryContext{ResponsibleUserID: 22}})
	if credentials.CodeBuddy.BaseURL != baseURL {
		t.Fatalf("run credentials = %+v", credentials.CodeBuddy)
	}
}

// Execution machines receive the shared key's service address, and machines
// that cannot use it are told to upgrade instead of talking to the official one.
func TestSharedCodeBuddyBaseURLDispatchRequiresUpgradedRunner(t *testing.T) {
	e, _ := cvEEngine(t)
	runner := cvERunner(t, e, "shared-base-url", domain.RunnerStatusOnline, "codebuddy")
	for i := range runner.Runtimes {
		runner.Runtimes[i].AuthMode = domain.RuntimeAuthPersonal
	}
	runner.RunnerVersion = "0.11.1"
	if err := e.repo.PutRunner(runner); err != nil {
		t.Fatal(err)
	}
	const baseURL = "https://gw.example/v1"
	run := cvERunnerRun("shared-base-url-run", runner.ID)
	node := domain.WorkflowNode{ID: "agent", Type: "agent"}
	sb := &runEnvironment{credentials: runtime.RunCredentials{
		CodeBuddy: runtime.CodeBuddyCredential{APIKey: "ck_platform", BaseURL: baseURL, InternetEnvironment: "internal", Sponsored: true},
	}}
	dispatch := func(ctx context.Context) error {
		_, err := e.dispatchRunnerTask(ctx, runner.ID, run, node, sb, "workspace",
			domain.ExecutorDefinition{ID: "codebuddy", Kind: "codebuddy"}, domain.AgentDefinition{ID: "a"},
			domain.AgentAssetBundle{}, "prompt", "inv", runtime.InvocationOptions{}, nil)
		return err
	}
	if err := dispatch(context.Background()); err == nil || !strings.Contains(err.Error(), domain.RunnerVersionCodeBuddyBaseURL) {
		t.Fatalf("an old runner accepted the shared base URL: %v", err)
	}
	if tasks := e.repo.RunnerTasks(); len(tasks) != 0 {
		t.Fatalf("a rejected dispatch queued %d tasks", len(tasks))
	}
	runner.RunnerVersion = domain.RunnerVersionCodeBuddyBaseURL
	if err := e.repo.PutRunner(runner); err != nil {
		t.Fatal(err)
	}
	// Read the queued payload as the runner receives it, before a terminal
	// task state scrubs credentials from the stored row.
	var queued *domain.RunnerInvocation
	e.SetRunnerDispatchNotify(func(string) {
		for _, task := range e.repo.RunnerTasks() {
			if task.Invocation != nil && task.RunID == run.ID {
				queued = task.Invocation
			}
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := dispatch(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("dispatch = %v", err)
	}
	if queued == nil || queued.CodeBuddyBaseURL != baseURL || queued.CodeBuddyAPIKey != "ck_platform" ||
		queued.CodeBuddyInternetEnvironment != "internal" {
		t.Fatalf("queued invocation = %+v", queued)
	}
}
