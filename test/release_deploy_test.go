package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	deployFixtureModule   = "example.test/fixture"
	deployFixtureProxyLog = "proxy.log"
	deployFixtureCILog    = "ci.log"
	deployFixtureOutage   = "github-outage"
)

// deployFixtureTools replaces GitHub, the Go module proxy, and the uv launcher.
// Git, the local remote, and the release scripts run unchanged.
const deployFixtureTools = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func copyFile(source, target string) {
	content, err := os.ReadFile(source)
	check(err)
	check(os.WriteFile(target, content, 0o644))
}

func appendLine(path, line string) {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	check(err)
	_, err = fmt.Fprintln(file, line)
	check(err)
	check(file.Close())
}

func option(arguments []string, name string) string {
	for index, argument := range arguments {
		if argument == name {
			return arguments[index+1]
		}
	}
	return ""
}

func unexpected() {
	fmt.Fprintln(os.Stderr, "unexpected operation", os.Args)
	os.Exit(1)
}

func github(state string, arguments []string) {
	switch strings.Join(arguments[:2], " ") {
	case "repo view":
		fmt.Println("{\"defaultBranchRef\":{\"name\":\"master\"}}")
	case "run list":
		fmt.Println("[]")
	case "release view":
		content, err := os.ReadFile(filepath.Join(state, arguments[2]+".json"))
		check(err)
		fmt.Println(string(content))
	case "release create":
		if _, err := os.Stat(filepath.Join(state, "github-outage")); err == nil {
			fmt.Fprintln(os.Stderr, "GitHub is unavailable")
			os.Exit(1)
		}
		notes, err := os.ReadFile(option(arguments, "--notes-file"))
		check(err)
		release, err := json.Marshal(map[string]any{"tagName": arguments[2], "name": option(arguments, "--title"), "body": string(notes), "publishedAt": "2026-01-01T00:00:00Z", "isDraft": false})
		check(err)
		check(os.WriteFile(filepath.Join(state, arguments[2]+".json"), release, 0o644))
	case "release upload":
		for _, asset := range arguments[3:] {
			if !strings.HasPrefix(asset, "--") {
				copyFile(asset, filepath.Join(state, arguments[2]+"-"+filepath.Base(asset)))
			}
		}
	case "release download":
		for index, argument := range arguments {
			if argument == "--pattern" {
				name := arguments[index+1]
				copyFile(filepath.Join(state, arguments[2]+"-"+name), filepath.Join(option(arguments, "--dir"), name))
			}
		}
	default:
		unexpected()
	}
}

func goCommand(state string, arguments []string) {
	if arguments[0] == "list" {
		fmt.Println("example.test/fixture")
		return
	}
	if strings.Join(arguments[:3], " ") != "mod download -json" {
		unexpected()
	}
	module, version, _ := strings.Cut(arguments[3], "@")
	appendLine(filepath.Join(state, "proxy.log"), os.Getenv("GOPROXY")+" "+arguments[3])
	commit, err := exec.Command("git", "ls-remote", "origin", "refs/tags/"+version+"^{}").Output()
	check(err)
	goMod := filepath.Join(os.Getenv("GOMODCACHE"), "go.mod")
	copyFile("go.mod", goMod)
	check(json.NewEncoder(os.Stdout).Encode(map[string]any{"Path": module, "Version": version, "Sum": "h1:sum", "GoModSum": "h1:mod", "GoMod": goMod, "Origin": map[string]string{"VCS": "git", "Hash": strings.Fields(string(commit))[0]}}))
}

func main() {
	state := os.Getenv("FIXTURE_STATE")
	switch filepath.Base(os.Args[0]) {
	case "gh":
		github(state, os.Args[1:])
	case "fixture-go":
		goCommand(state, os.Args[1:])
	case "uv":
		command := exec.Command("python3", os.Args[3:]...)
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		if err := command.Run(); err != nil {
			os.Exit(1)
		}
	default:
		unexpected()
	}
}
`

const deployFixtureMakefile = `.PHONY: ci go-module-artifact
ci:
	@echo ran >> "$(FIXTURE_STATE)/ci.log"
go-module-artifact:
	@"$(FIXTURE_SCRIPTS)/prepare_go_module_artifact.sh"
`

type deployFixture struct {
	test       *testing.T
	repository string
	state      string
	scripts    string
	tools      string
}

func newDeployFixture(t *testing.T) deployFixture {
	t.Helper()
	scripts, err := filepath.Abs("../scripts/release")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	fixture := deployFixture{
		test:       t,
		repository: filepath.Join(root, "repository"),
		state:      filepath.Join(root, "state"),
		scripts:    scripts,
		tools:      filepath.Join(root, "tools"),
	}
	for _, directory := range []string{fixture.repository, fixture.state, fixture.tools} {
		if err := os.Mkdir(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(root, "tools.go")
	fixture.write(source, deployFixtureTools)
	for _, tool := range []string{"gh", "fixture-go", "uv"} {
		fixture.command(root, "go", "build", "-o", filepath.Join(fixture.tools, tool), source)
	}

	remote := filepath.Join(root, "remote.git")
	fixture.command(root, "git", "init", "--bare", "--initial-branch=master", remote)
	fixture.git("init", "--initial-branch=master")
	for _, setting := range [][2]string{{"user.name", "Release fixture"}, {"user.email", "release@example.test"}, {"commit.gpgsign", "false"}, {"tag.gpgsign", "false"}, {"core.hooksPath", "/dev/null"}} {
		fixture.git("config", setting[0], setting[1])
	}
	fixture.git("remote", "add", "origin", remote)
	fixture.write(filepath.Join(fixture.repository, "go.mod"), "module "+deployFixtureModule+"\n")
	fixture.write(filepath.Join(fixture.repository, "Makefile"), deployFixtureMakefile)
	fixture.write(filepath.Join(fixture.repository, "CHANGELOG.md"), "# Changelog\n")
	fixture.git("add", ".")
	fixture.git("commit", "-m", "initial")
	fixture.git("tag", "-a", "v0.1.0", "-m", "initial")
	fixture.git("commit", "--allow-empty", "-m", "feat: add behavior")
	fixture.git("push", "origin", "master", "v0.1.0")
	fixture.git("remote", "set-head", "origin", "master")
	return fixture
}

func (fixture deployFixture) write(path, content string) {
	fixture.test.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		fixture.test.Fatal(err)
	}
}

func (fixture deployFixture) command(directory, name string, arguments ...string) string {
	fixture.test.Helper()
	command := exec.Command(name, arguments...)
	command.Dir = directory
	output, err := command.CombinedOutput()
	if err != nil {
		fixture.test.Fatalf("%s %v: %v\n%s", name, arguments, err, output)
	}
	return strings.TrimSpace(string(output))
}

func (fixture deployFixture) git(arguments ...string) string {
	fixture.test.Helper()
	return fixture.command(fixture.repository, "git", arguments...)
}

func (fixture deployFixture) deploy(arguments ...string) (string, error) {
	command := exec.Command("bash", append([]string{filepath.Join(fixture.scripts, "deploy_release.sh"), "--proxy", "https://proxy.example.test"}, arguments...)...)
	command.Dir = fixture.repository
	command.Env = append(os.Environ(),
		"PATH="+fixture.tools+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FIXTURE_STATE="+fixture.state,
		"FIXTURE_SCRIPTS="+fixture.scripts,
		"GO_COMMAND=fixture-go",
		"RELEASE_ARTIFACT_TARGETS=go-module-artifact",
		"RELEASE_HELPER="+filepath.Join(fixture.scripts, "release_helper.py"),
	)
	output, err := command.CombinedOutput()
	return string(output), err
}

func (fixture deployFixture) mustDeploy(arguments ...string) string {
	fixture.test.Helper()
	output, err := fixture.deploy(arguments...)
	if err != nil {
		fixture.test.Fatalf("deploy %v: %v\n%s", arguments, err, output)
	}
	return output
}

func (fixture deployFixture) mustReject(want string, arguments ...string) {
	fixture.test.Helper()
	output, err := fixture.deploy(arguments...)
	if err == nil || !strings.Contains(output, want) {
		fixture.test.Fatalf("deploy %v: expected %q, got %v\n%s", arguments, want, err, output)
	}
}

func (fixture deployFixture) logLines(name string) []string {
	fixture.test.Helper()
	content, err := os.ReadFile(filepath.Join(fixture.state, name))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		fixture.test.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(content)), "\n")
}

func (fixture deployFixture) requireDeployed(version string) {
	fixture.test.Helper()
	head := fixture.git("rev-parse", "HEAD")
	if branch := strings.Fields(fixture.git("ls-remote", "origin", "refs/heads/master"))[0]; branch != head {
		fixture.test.Fatalf("remote master is %s, expected %s", branch, head)
	}
	tag := strings.Fields(fixture.git("ls-remote", "origin", "refs/tags/"+version+"^{}"))
	if len(tag) == 0 || tag[0] != head {
		fixture.test.Fatalf("remote tag %s is %v, expected %s", version, tag, head)
	}
	if _, err := os.Stat(filepath.Join(fixture.state, version+".json")); err != nil {
		fixture.test.Fatalf("GitHub release %s: %v", version, err)
	}
	want := "https://proxy.example.test " + deployFixtureModule + "@" + version
	if requests := fixture.logLines(deployFixtureProxyLog); len(requests) == 0 || requests[len(requests)-1] != want {
		fixture.test.Fatalf("proxy requests are %v, expected %q last", requests, want)
	}
}

func (fixture deployFixture) requireNoRelease() {
	fixture.test.Helper()
	if tags := fixture.git("tag"); tags != "v0.1.0" {
		fixture.test.Fatalf("unexpected tags: %s", tags)
	}
	if runs := fixture.logLines(deployFixtureCILog); runs != nil {
		fixture.test.Fatalf("CI ran %d times before rejection", len(runs))
	}
}

func TestDeployReleasesPublishesAndActivatesModule(t *testing.T) {
	fixture := newDeployFixture(t)
	fixture.mustDeploy("--bump", "minor")
	fixture.requireDeployed("v0.2.0")
	if runs := fixture.logLines(deployFixtureCILog); len(runs) != 1 {
		t.Fatalf("CI ran %d times, expected once", len(runs))
	}
}

func TestDeployContinuesPreparedReleaseAfterPublicationFailure(t *testing.T) {
	fixture := newDeployFixture(t)
	outage := filepath.Join(fixture.state, deployFixtureOutage)
	fixture.write(outage, "")
	fixture.mustReject("GitHub is unavailable", "--bump", "minor")
	if requests := fixture.logLines(deployFixtureProxyLog); requests != nil {
		t.Fatalf("proxy received requests before publication: %v", requests)
	}
	if err := os.Remove(outage); err != nil {
		t.Fatal(err)
	}

	fixture.mustReject("prepared release is v0.2.0", "--version", "v0.9.0")
	fixture.mustDeploy("--bump", "minor")
	fixture.requireDeployed("v0.2.0")
	if tags := fixture.git("tag"); tags != "v0.1.0\nv0.2.0" {
		t.Fatalf("continuation created another release: %s", tags)
	}
	if runs := fixture.logLines(deployFixtureCILog); len(runs) != 1 {
		t.Fatalf("CI ran %d times, expected once", len(runs))
	}
}

func TestDeployDryRunChangesNothing(t *testing.T) {
	fixture := newDeployFixture(t)
	output := fixture.mustDeploy("--bump", "minor", "--dry-run")
	if !strings.Contains(output, "next_version=v0.2.0") {
		t.Fatalf("dry run does not report the next version:\n%s", output)
	}
	fixture.requireNoRelease()
}

func TestDeployRejectsSourceThatIsNotTheRemoteDefaultBranch(t *testing.T) {
	fixture := newDeployFixture(t)
	fixture.git("commit", "--allow-empty", "-m", "feat: unmerged behavior")
	fixture.mustReject("HEAD must match origin/master")
	fixture.requireNoRelease()
}

func TestDeployRejectsReleasedSourceWithoutPreparedArtifact(t *testing.T) {
	fixture := newDeployFixture(t)
	fixture.git("checkout", "--detach", "v0.1.0")
	fixture.mustReject("HEAD is already released as v0.1.0")
	fixture.requireNoRelease()
}
