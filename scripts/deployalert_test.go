package scripts_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type workflow struct {
	Name string `yaml:"name"`
	On   struct {
		WorkflowRun struct {
			Workflows []string `yaml:"workflows"`
			Types     []string `yaml:"types"`
		} `yaml:"workflow_run"`
	} `yaml:"on"`
	Env  map[string]string `yaml:"env"`
	Jobs map[string]struct {
		RunsOn string `yaml:"runs-on"`
		Steps  []struct {
			Env map[string]string `yaml:"env"`
			Run string            `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func readWorkflow(t *testing.T, name string) workflow {
	t.Helper()
	b, err := os.ReadFile("../.github/workflows/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

const (
	alertToken = "123:invented-token"
	alertChat  = "-100555"
	alertRun   = "https://github.com/example/bookshelf/actions/runs/1"
)

// sendAlert runs the alert's step against api and returns its exit code and
// everything it printed, which on GitHub is public.
func sendAlert(t *testing.T, api string, env ...string) (int, string) {
	t.Helper()
	steps := readWorkflow(t, "deploy-alert.yml").Jobs["telegram"].Steps
	if len(steps) != 1 {
		t.Fatalf("%d steps, want 1", len(steps))
	}
	cmd := exec.Command("bash", "-e", "-c", steps[0].Run)
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"), "TELEGRAM_API=" + api,
		"TELEGRAM_BOT_TOKEN=" + alertToken, "TELEGRAM_CHAT_ID=" + alertChat, "RUN_URL=" + alertRun,
	}, env...)
	out, err := cmd.CombinedOutput()
	if _, ok := err.(*exec.ExitError); err != nil && !ok {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), string(out)
}

func telegram(t *testing.T, status int) (string, func() []url.Values) {
	t.Helper()
	var got []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+alertToken+"/sendMessage" {
			t.Errorf("path %q", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		got = append(got, r.PostForm)
		w.WriteHeader(status)
		// What Telegram answers holds the chat.
		_, _ = w.Write([]byte(`{"ok":true,"result":{"chat":{"id":` + alertChat + `,"first_name":"Invented"}}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []url.Values { return got }
}

func TestAFailedDeploySendsOneMessage(t *testing.T) {
	api, got := telegram(t, http.StatusOK)
	code, out := sendAlert(t, api)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if len(got()) != 1 {
		t.Fatalf("%d messages, want 1", len(got()))
	}
	want := "agregado: deploy failed\n<a href=\"" + alertRun + "\">Open the run on GitHub</a>"
	if text := got()[0].Get("text"); text != want {
		t.Errorf("text %q, want %q", text, want)
	}
	if chat := got()[0].Get("chat_id"); chat != alertChat {
		t.Errorf("chat %q", chat)
	}
}

func TestTheAlertsPublicLogHoldsNoSecret(t *testing.T) {
	for name, status := range map[string]int{"sent": http.StatusOK, "refused": http.StatusUnauthorized} {
		t.Run(name, func(t *testing.T) {
			api, _ := telegram(t, status)
			code, out := sendAlert(t, api)
			if (code == 0) != (status == http.StatusOK) {
				t.Errorf("exit %d for status %d", code, status)
			}
			for _, secret := range []string{alertToken, alertChat, "Invented"} {
				if strings.Contains(out, secret) {
					t.Errorf("the log holds %q: %s", secret, out)
				}
			}
		})
	}
}

func TestAnAlertWithoutItsSecretsFailsLoudly(t *testing.T) {
	for _, name := range []string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"} {
		api, got := telegram(t, http.StatusOK)
		code, out := sendAlert(t, api, name+"=")
		if code == 0 || !strings.Contains(out, "::error::") || !strings.Contains(out, name) || len(got()) != 0 {
			t.Errorf("%s blank: exit %d, %d messages, %s", name, code, len(got()), out)
		}
	}
}

// The alert follows the deploy by name, off the home server, and without the
// production secrets the deploy has.
func TestTheAlertFollowsTheDeployFromOutside(t *testing.T) {
	deploy, alert := readWorkflow(t, "deploy.yml"), readWorkflow(t, "deploy-alert.yml")
	if !slices.Equal(alert.On.WorkflowRun.Workflows, []string{deploy.Name}) {
		t.Errorf("follows %q, the deploy is %q", alert.On.WorkflowRun.Workflows, deploy.Name)
	}
	if !slices.Equal(alert.On.WorkflowRun.Types, []string{"completed"}) {
		t.Errorf("types %q", alert.On.WorkflowRun.Types)
	}
	if on := alert.Jobs["telegram"].RunsOn; on != "ubuntu-latest" {
		t.Errorf("runs on %q", on)
	}
	secrets := alert.Env
	for name := range alert.Jobs["telegram"].Steps[0].Env {
		if !slices.Contains([]string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID", "RUN_URL"}, name) {
			t.Errorf("the step gets %s", name)
		}
	}
	if len(secrets) != 0 {
		t.Errorf("workflow-wide env %v", secrets)
	}
}
