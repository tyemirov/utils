package test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestIntegrationSuiteRunsInFullCIOnly(t *testing.T) {
	const integrationSuiteCommand = "go test ./test\n"
	for _, scenario := range []struct {
		target          string
		runsIntegration bool
	}{
		{target: "test", runsIntegration: false},
		{target: "test-integration", runsIntegration: true},
		{target: "ci", runsIntegration: true},
	} {
		t.Run(scenario.target, func(t *testing.T) {
			command := exec.Command("make", "--dry-run", scenario.target)
			command.Dir = ".."
			// Drop overrides inherited from a parent make so the Makefile defaults apply.
			command.Env = append(os.Environ(), "MAKEFLAGS=", "GO=go")
			output, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("make --dry-run %s: %v\n%s", scenario.target, err, output)
			}
			if runsIntegration := strings.Contains(string(output), integrationSuiteCommand); runsIntegration != scenario.runsIntegration {
				t.Fatalf("make %s runs the integration suite: %t, expected %t\n%s", scenario.target, runsIntegration, scenario.runsIntegration, output)
			}
		})
	}
}
