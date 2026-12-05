package rolecontext

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/assets"
)

func TestUpfrontPromptContract(t *testing.T) {
	ctxPrompt, err := assets.Files.ReadFile(PromptFile)
	if err != nil {
		t.Fatalf("read %s: %v", PromptFile, err)
	}
	ctxText := string(ctxPrompt)
	for _, want := range []string{
		"once the person confirms",
		"state transitions",
		"existing-repo",
		"never silently rename",
		"stage select",
	} {
		if !strings.Contains(strings.ToLower(ctxText), want) {
			t.Errorf("%s missing upfront contract phrase %q", PromptFile, want)
		}
	}

	judgePrompt, err := assets.Files.ReadFile(JudgePromptFile)
	if err != nil {
		t.Fatalf("read %s: %v", JudgePromptFile, err)
	}
	judgeText := string(judgePrompt)
	for _, want := range []string{
		"escalate mid-run",
		"open product decision",
	} {
		if !strings.Contains(strings.ToLower(judgeText), want) {
			t.Errorf("%s missing spec-judge contract phrase %q", JudgePromptFile, want)
		}
	}
}
