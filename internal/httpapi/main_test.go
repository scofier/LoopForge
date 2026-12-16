package httpapi

import (
	"os"
	"testing"

	"agentflow/internal/repo"
)

// Tests isolate assistant state by pointing AGENTFLOW_ASSISTANT_SESSION_DIR at
// a temporary directory. Conversation roots follow it only while
// AGENTFLOW_CONVERSATION_DIR is unset, so a value from the shell would send
// them to a real directory shared by every test.
func TestMain(m *testing.M) {
	os.Unsetenv("AGENTFLOW_CONVERSATION_DIR")
	// The shared CodeBuddy key uses the official endpoint unless a test says
	// otherwise (AGENTFLOW_SHARED_CODEBUDDY_BASE_URL), so a value exported in
	// the shell must not change what these tests borrow.
	os.Unsetenv(repo.SharedCodeBuddyBaseURLEnv)
	cleanup := repo.UseSandboxVisibleTempDir()
	code := m.Run()
	cleanup()
	os.Exit(code)
}
