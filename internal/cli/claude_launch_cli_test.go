package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// claude-magpie (baranwang on X): `magpie claude run` starts the user's
// claude with --settings and magpie's launch file, every argument
// claude's, --help too; the user's ~/.claude/settings.json is left as it
// was, a magpie model a session's /model saved there is taken back to the
// launch file, and claude's exit code is magpie's.
func TestClaudeRun(t *testing.T) {
	home := helpHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Anthropic: "https://example.test", Key: "k",
		Models: []string{"claude-opus-4-6", "claude-haiku-4-5", "glm-4.6"}}); err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(home, ".claude", "settings.json")
	own := `{"model": "opus"}`
	os.MkdirAll(filepath.Dir(user), 0o755)
	os.WriteFile(user, []byte(own), 0o644)

	var bin string
	var args []string
	pick := ""
	exit := error(nil)
	oldExec, oldFind, oldUp, oldStart, oldGo := claudeRunExec, claudeFind, claudeGatewayUp, startUp, claudeLetGo
	t.Cleanup(func() {
		claudeRunExec, claudeFind, claudeGatewayUp, startUp, claudeLetGo = oldExec, oldFind, oldUp, oldStart, oldGo
	})
	let := 0
	claudeLetGo = func() { let++ }
	real := filepath.Join(home, "bin", "claude")
	claudeFind = func() string { return real }
	claudeGatewayUp = func() bool { return true }
	started := 0
	startUp = func() { started++ }
	claudeRunExec = func(b string, a, _ []string) error {
		bin, args = b, a
		if pick != "" { // what /model leaves in the user's file
			edit.SetJSON(user, edit.KV{Path: "model", Value: pick})
		}
		return exit
	}

	launch := agent.ClaudeLaunchPath()
	for _, in := range [][]string{nil, {"--help"}, {"-p", "hi", "--model", "sonnet"}} {
		if _, err := runOut(t, append([]string{"claude", "run"}, in...)...); err != nil {
			t.Fatal(err)
		}
		want := append([]string{"--settings", launch}, in...)
		if bin != real || !slices.Equal(args, want) {
			t.Fatalf("claude run %v: %s %v, want %v", in, bin, args, want)
		}
	}
	if let == 0 {
		t.Fatal("magpie's probes and plugin hosts were left running beside claude")
	}
	if started == 0 {
		t.Fatal("claude run started before magpie's start-up")
	}
	if v, _ := edit.GetJSON(launch, "env.ANTHROPIC_BASE_URL"); v != gateway.URL() {
		t.Fatalf("launch file's base URL %q", v)
	}
	if b, _ := os.ReadFile(user); string(b) != own {
		t.Fatalf("the user's settings.json was written:\n%s", b)
	}

	pick = "relay/glm-4.6"
	if _, err := runOut(t, "cc", "run"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(user, "model"); v != "opus" {
		t.Fatalf("the user's model after a /model pick of magpie's: %q", v)
	}
	if v, _ := edit.GetJSON(launch, "model"); v != "relay/glm-4.6" {
		t.Fatalf("the launch file's model after the pick: %q", v)
	}

	pick = ""
	exit = exitError{code: 3}
	var ee exitError
	if _, err := runOut(t, "claude", "run"); !errors.As(err, &ee) || ee.code != 3 {
		t.Fatalf("claude's exit 3 is %v", err)
	}

	out, err := runOut(t, "claude", "--help")
	if err != nil || !strings.Contains(out, "magpie claude run [args…]") || !strings.Contains(out, "fields:") {
		t.Fatalf("magpie claude --help: %v\n%s", err, out)
	}

	claudeFind = func() string { return "" }
	if _, err := runOut(t, "claude", "run"); err == nil {
		t.Fatal("no error without Claude Code")
	}
}

// claude-magpie (`magpie claude run`) merges loopback hosts into the child's
// NO_PROXY / no_proxy when the gateway is on loopback, preserving existing
// user entries and wildcard "*", handling user settings.json env.NO_PROXY,
// and leaving non-loopback gateway addresses untouched.
func TestClaudeRunLoopbackNoProxy(t *testing.T) {
	home := helpHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Anthropic: "https://example.test", Key: "k",
		Models: []string{"claude-opus-4-6", "claude-haiku-4-5"}}); err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(user), 0o755)
	os.WriteFile(user, []byte(`{"model": "opus"}`), 0o644)

	var gotEnv []string
	oldExec, oldFind, oldUp, oldStart, oldGo := claudeRunExec, claudeFind, claudeGatewayUp, startUp, claudeLetGo
	t.Cleanup(func() {
		claudeRunExec, claudeFind, claudeGatewayUp, startUp, claudeLetGo = oldExec, oldFind, oldUp, oldStart, oldGo
	})
	claudeLetGo = func() {}
	claudeFind = func() string { return filepath.Join(home, "bin", "claude") }
	claudeGatewayUp = func() bool { return true }
	startUp = func() {}
	claudeRunExec = func(_ string, _, env []string) error {
		gotEnv = env
		return nil
	}
	envVals := func(k string) []string {
		var out []string
		for _, kv := range gotEnv {
			if key, val, ok := strings.Cut(kv, "="); ok && key == k {
				out = append(out, val)
			}
		}
		return out
	}
	const wantLoop = "127.0.0.1,localhost,::1,[::1]"

	// 1. Empty NO_PROXY with HTTP_PROXY set.
	t.Run("empty NO_PROXY", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "claude", "run", "-p", "hi"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{wantLoop}) {
			t.Fatalf("NO_PROXY = %v, want [%s]", got, wantLoop)
		}
	})

	// 2. Existing user NO_PROXY="corp.internal".
	t.Run("existing NO_PROXY", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "corp.internal")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "claude", "run"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"corp.internal," + wantLoop}) {
			t.Fatalf("NO_PROXY = %v, want [corp.internal,%s]", got, wantLoop)
		}
		if got := envVals("no_proxy"); len(got) != 0 {
			t.Fatalf("unexpected no_proxy = %v beside NO_PROXY", got)
		}
	})

	// 3. Wildcard NO_PROXY="*" left untouched.
	t.Run("wildcard NO_PROXY", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "*")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "claude", "run"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"*"}) {
			t.Fatalf("NO_PROXY = %v, want [*]", got)
		}
	})

	// 4. Lowercase no_proxy="corp.internal".
	t.Run("lowercase no_proxy", func(t *testing.T) {
		t.Setenv("http_proxy", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "")
		t.Setenv("no_proxy", "corp.internal")
		if _, err := runOut(t, "claude", "run"); err != nil {
			t.Fatal(err)
		}
		got := envVals("no_proxy")
		if len(got) == 0 {
			// On Windows env keys are case-insensitive; NO_PROXY holds the merged value.
			got = envVals("NO_PROXY")
		}
		if !slices.Equal(got, []string{"corp.internal," + wantLoop}) {
			t.Fatalf("lowercase no_proxy merged = %v, want [corp.internal,%s]", got, wantLoop)
		}
	})

	// 5. User settings.json env.NO_PROXY="settings.internal" merged in launch settings.json.
	t.Run("user settings env.NO_PROXY", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "")
		t.Setenv("no_proxy", "")
		os.WriteFile(user, []byte(`{"model": "opus", "env": {"NO_PROXY": "settings.internal"}}`), 0o644)
		t.Cleanup(func() { os.WriteFile(user, []byte(`{"model": "opus"}`), 0o644) })
		if _, err := runOut(t, "claude", "run"); err != nil {
			t.Fatal(err)
		}
		launch := agent.ClaudeLaunchPath()
		if v, _ := edit.GetJSON(launch, "env.NO_PROXY"); v != "settings.internal,"+wantLoop {
			t.Fatalf("launch env.NO_PROXY = %q, want %q", v, "settings.internal,"+wantLoop)
		}
		// Child process must not set lowercase no_proxy that would shadow settings.json's NO_PROXY in Bun.
		if got := envVals("no_proxy"); len(got) != 0 {
			t.Fatalf("child env set no_proxy=%v which shadows launch env.NO_PROXY in Bun", got)
		}
	})

	// 6. Non-loopback gateway address leaves NO_PROXY untouched.
	t.Run("non-loopback gateway untouched", func(t *testing.T) {
		t.Setenv("MAGPIE_ADDR", "172.23.80.1:3425")
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "corp.internal")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "claude", "run"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"corp.internal"}) {
			t.Fatalf("non-loopback gateway modified NO_PROXY = %v, want [corp.internal]", got)
		}
		if v, has := edit.GetJSON(agent.ClaudeLaunchPath(), "env.NO_PROXY"); has {
			t.Fatalf("non-loopback gateway set launch env.NO_PROXY = %q", v)
		}
	})
}
