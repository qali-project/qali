//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/qali-project/qali/internal/publisher"
)

func TestPublisher(t *testing.T) {
	dir := t.TempDir()
	shell, bin := "sh", filepath.Join(dir, "qali-ci")
	if runtime.GOOS == "windows" {
		shell = `C:\Program Files\Git\bin\bash.exe`
		bin += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", bin, "./cmd/qali-ci") //nolint:gosec // output under t.TempDir, fixed package
	build.Dir = "../.."
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	s := newAuthServer(t)
	f := s.adminFixture()
	root := f.workspaceP + "/projects/" + f.project("CLI", "public")
	token, cred := f.issueCI(root, map[string]any{"name": "publisher"})
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("report.xml", `<testsuite name="suite"><testcase name="login"><flakyError/><system-out>private-log</system-out></testcase></testsuite>`)
	run := func(t *testing.T, want int, program string, args ...string) publisher.Summary {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), program, args...) //nolint:gosec // only the built binary and checked-in example scripts
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "QALI_URL="+s.srv.URL, "QALI_TOKEN="+token, "GITHUB_RUN_ID=42", "GITHUB_RUN_ATTEMPT=2", "CI_PROJECT_ID=3", "CI_JOB_ID=8", "BUILD_TAG=job-9", "QALI_BUILD_ID=10")
		data, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("exit %v, want %d (%v)", cmd.ProcessState, want, err)
		}
		var summary publisher.Summary
		if json.Unmarshal(data, &summary) != nil || summary.Version != 1 || strings.Contains(string(data), token) || strings.Contains(string(data), "private-log") {
			t.Fatal("invalid or sensitive summary")
		}
		if summary.Uploaded && (!strings.HasPrefix(summary.RunURL, s.srv.URL+"/w/") || summary.Error != "" || summary.Accepted != summary.Total || summary.Unmatched != summary.Total || summary.Rejected != 0) {
			t.Fatalf("unexpected summary %+v", summary)
		}
		return summary
	}
	child := func(code int, uploaded bool) {
		t.Helper()
		got := run(t, code, bin, "-report", "report.xml", "-key", "child", "--", shell, "-c", `test -z "$QALI_TOKEN" || exit 99; echo child; exit "$1"`, "test", strconv.Itoa(code))
		if got.TestExit == nil || *got.TestExit != code || got.Uploaded != uploaded || got.Total != 2 || !uploaded && got.Error != "http_401" {
			t.Fatalf("child %+v", got)
		}
	}
	child(7, true)
	child(0, true)
	row := `{"name":"native","status":"passed","durationMs":1}`
	write("native.json", `{"results":[`+strings.Repeat(row+",", 100)+row+`]}`)
	got := run(t, 0, bin, "-report", "native.json", "-format", "json")
	if !got.Uploaded || got.Total != 101 || got.TestExit != nil {
		t.Fatalf("native %+v", got)
	}
	write("bad.xml", "<testsuite>")
	if bad := run(t, 1, bin, "-report", "bad.xml"); bad.Error != "invalid_report" || bad.RunURL != "" {
		t.Fatalf("bad %+v", bad)
	}
	for name, script := range publisherExamples(t) {
		t.Run(name, func(t *testing.T) {
			check := exec.CommandContext(t.Context(), shell, "-n", "-c", script) //nolint:gosec // syntax check of repository fixtures
			if err := check.Run(); err != nil {
				t.Fatal(err)
			}
			got := run(t, 0, shell, "-c", script)
			if !got.Uploaded || got.Total != 2 || got.TestExit != nil {
				t.Fatalf("example %+v", got)
			}
		})
	}
	list := f.owner.do(http.MethodGet, root+"/automation-runs", nil)
	expect(t, list, 200)
	if len(list.body["items"].([]any)) != 6 {
		t.Fatal("unexpected number of runs after replay")
	}
	expect(t, f.owner.do(http.MethodDelete, root+"/ci-credentials/"+cred, nil), 204)
	child(7, false)
	child(0, false)
	if got := run(t, 1, bin, "-report", "report.xml"); got.Error != "http_401" || got.Uploaded {
		t.Fatal("revoked credential accepted")
	}
}

func publisherExamples(t *testing.T) map[string]string {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join("../../examples/ci", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var gh struct {
		Name, If, Shell, Run string
		Env                  map[string]string
	}
	var gl struct {
		Publish struct {
			Stage, When string
			Script      []string
		}
	}
	decode := func(name string, v any) {
		dec := yaml.NewDecoder(strings.NewReader(string(read(name))))
		dec.KnownFields(true)
		if err := dec.Decode(v); err != nil {
			t.Fatal(err)
		}
	}
	decode("github-step.yml", &gh)
	decode("gitlab.yml", &gl)
	if gh.Shell != "sh" || gh.If != "${{ !cancelled() }}" || gh.Env["QALI_TOKEN"] != "${{ secrets.QALI_TOKEN }}" || gh.Env["QALI_URL"] != "${{ vars.QALI_URL }}" || gl.Publish.Stage != ".post" || gl.Publish.When != "always" || len(gl.Publish.Script) != 1 {
		t.Fatal("invalid publishing steps")
	}
	return map[string]string{"GitHub": gh.Run, "GitLab": gl.Publish.Script[0], "Jenkins": string(read("jenkins.sh")), "TeamCity": string(read("teamcity.sh"))}
}
