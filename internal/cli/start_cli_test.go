package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// `magpie agy run`, what the function agy in the user's shells runs
// (bestony on Discord): the agy on PATH, given magpie's gateway, key and
// --model while settings.json's model is magpie's, every argument agy's;
// as it is off magpie.
func TestAgyRun(t *testing.T) {
	home := helpHome(t)
	settings := filepath.Join(home, ".gemini", "antigravity-cli", "magpie-settings.json")
	os.MkdirAll(filepath.Dir(settings), 0o755)
	t.Setenv("GEMINI_API_KEY", "users-own")
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "")
	var bin, name string
	var args, env []string
	oldExec, oldLook := startExec, startLook
	t.Cleanup(func() { startExec, startLook = oldExec, oldLook })
	startExec = func(b, n string, a, e []string) error {
		bin, name, args, env = b, n, a, e
		return nil
	}
	real := filepath.Join(home, "bin", "agy")
	startLook = func(b string) (string, error) {
		if b != "agy" {
			return "", errors.New("looked for " + b)
		}
		return real, nil
	}
	envOf := func(k string) []string {
		var out []string
		for _, kv := range env {
			if strings.HasPrefix(kv, k+"=") {
				out = append(out, strings.TrimPrefix(kv, k+"="))
			}
		}
		return out
	}

	os.WriteFile(settings, []byte(`{"model": "magpie/deepseek/pro", "modelProvider": "gemini"}`), 0o644)
	for _, c := range []struct{ in, want []string }{
		{nil, []string{"--settings", settings, "--model", "magpie/deepseek/pro"}},
		{[]string{"--help"}, []string{"--settings", settings, "--model", "magpie/deepseek/pro", "--help"}},
		{[]string{"-p", "hi", "--model", "mine"}, []string{"--settings", settings, "-p", "hi", "--model", "mine"}},
		{[]string{"--model=mine"}, []string{"--settings", settings, "--model=mine"}},
		{[]string{"-model", "mine"}, []string{"--settings", settings, "-model", "mine"}},
	} {
		if _, err := runOut(t, append([]string{"agy", "run"}, c.in...)...); err != nil {
			t.Fatal(err)
		}
		if bin != real || name != "agy" || !slices.Equal(args, c.want) {
			t.Fatalf("agy run %v: %s %v, want %v", c.in, bin, args, c.want)
		}
		if k, u := envOf("GEMINI_API_KEY"), envOf("GOOGLE_GEMINI_BASE_URL"); !slices.Equal(k, []string{gateway.TokenFor("agy")}) || !slices.Equal(u, []string{gateway.URL()}) {
			t.Fatalf("env: key %v, url %v", k, u)
		}
	}
	out, err := runOut(t, "agy", "env")
	if want := "GEMINI_API_KEY=" + gateway.TokenFor("agy") + "\nGOOGLE_GEMINI_BASE_URL=" + gateway.URL() + "\nsettings=" + settings + "\nmodel=magpie/deepseek/pro\n"; err != nil || out != want {
		t.Fatalf("agy env: %q %v", out, err)
	}

	// remote control needs agy's Google sign-in: plain, with the user's own
	// environment, however magpie has agy wired (baysonfox on X)
	for _, in := range [][]string{{"remote-control", "start"}, {"--remote-control"}, {"-p", "hi", "--remote-control"}} {
		if _, err := runOut(t, append([]string{"agy", "run"}, in...)...); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(args, in) || !slices.Equal(envOf("GEMINI_API_KEY"), []string{"users-own"}) {
			t.Fatalf("agy run %v: %v, key %v", in, args, envOf("GEMINI_API_KEY"))
		}
	}

	// off magpie: as it is
	os.WriteFile(settings, []byte(`{"model": "mine"}`), 0o644)
	if _, err := runOut(t, "agy", "run", "-p", "hi"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(args, []string{"-p", "hi"}) || !slices.Equal(envOf("GEMINI_API_KEY"), []string{"users-own"}) {
		t.Fatalf("off magpie: %v %v", args, envOf("GEMINI_API_KEY"))
	}
	if out, err := runOut(t, "agy", "env"); err != nil || out != "" {
		t.Fatalf("agy env off magpie: %q %v", out, err)
	}

	// what --help and a stray value say
	if out, _ := runOut(t, "agy", "--help"); !strings.Contains(out, "magpie agy run [args…]") {
		t.Fatalf("agy --help:\n%s", out)
	}
	if _, err := runOut(t, "agy", "env", "x"); err == nil {
		t.Fatal("agy env x: no error")
	}
	startLook = func(string) (string, error) { return "", errors.New("not found") }
	if _, err := runOut(t, "agy", "run"); err == nil || !strings.Contains(err.Error(), "isn't installed") {
		t.Fatalf("no agy: %v", err)
	}
}

// `magpie dim run`, what the function dima runs: the dima on PATH with
// the variables Dim documents for an OpenAI-compatible endpoint while
// magpie's dim.json names a magpie model, every argument dima's (a
// subcommand first, so no --model is put before it); as it is otherwise.
func TestDimRun(t *testing.T) {
	home := helpHome(t)
	t.Setenv("DIM_API_KEY", "users-own")
	t.Setenv("DIM_MODEL", "")
	var bin, name string
	var args, env []string
	oldExec, oldLook := startExec, startLook
	t.Cleanup(func() { startExec, startLook = oldExec, oldLook })
	startExec = func(b, n string, a, e []string) error {
		bin, name, args, env = b, n, a, e
		return nil
	}
	real := filepath.Join(home, "bin", "dima")
	startLook = func(b string) (string, error) {
		if b != "dima" {
			return "", errors.New("looked for " + b)
		}
		return real, nil
	}
	envOf := func(k string) []string {
		var out []string
		for _, kv := range env {
			if strings.HasPrefix(kv, k+"=") {
				out = append(out, strings.TrimPrefix(kv, k+"="))
			}
		}
		return out
	}
	file := filepath.Join(home, ".config", "magpie", "dim.json")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte(`{"model": "magpie/deepseek/pro"}`), 0o644)
	for _, in := range [][]string{nil, {"exec", "-p", "hi"}, {"--help"}} {
		if _, err := runOut(t, append([]string{"dim", "run"}, in...)...); err != nil {
			t.Fatal(err)
		}
		if bin != real || name != "dima" || !slices.Equal(args, in) {
			t.Fatalf("dim run %v: %s %s %v", in, bin, name, args)
		}
		for k, want := range map[string]string{
			"DIM_BASE_URL": gateway.URL() + "/v1", "DIM_API_FORMAT": "openai-compatible",
			"DIM_API_KEY": gateway.TokenFor("dim"), "DIM_MODEL": "deepseek/pro",
		} {
			if got := envOf(k); !slices.Equal(got, []string{want}) {
				t.Fatalf("%s = %v, want %s", k, got, want)
			}
		}
		if c, o := envOf("DIM_MAX_CONTEXT_TOKENS"), envOf("DIM_MAX_OUTPUT_TOKENS"); len(c) != 1 || len(o) != 1 || c[0] == "0" || o[0] == "0" {
			t.Fatalf("limits %v %v", c, o)
		}
	}
	out, err := runOut(t, "dim", "env")
	if err != nil || !strings.Contains(out, "DIM_API_FORMAT=openai-compatible\n") || !strings.HasSuffix(out, "model=magpie/deepseek/pro\n") {
		t.Fatalf("dim env: %q %v", out, err)
	}

	// off magpie: dima as it is, with the user's own environment
	os.Remove(file)
	if _, err := runOut(t, "dim", "run", "exec", "-p", "hi"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(args, []string{"exec", "-p", "hi"}) || !slices.Equal(envOf("DIM_API_KEY"), []string{"users-own"}) || len(envOf("DIM_API_FORMAT")) != 0 {
		t.Fatalf("off magpie: %v %v", args, envOf("DIM_API_KEY"))
	}
}

// Sibling launchers (`magpie agy run`, `magpie dim run`, and plugin launch
// agents routed through startRun) merge loopback hosts into NO_PROXY /
// no_proxy when the gateway is loopback, keep plain/off-magpie runs and
// non-loopback gateways untouched.
func TestStartRunLoopbackNoProxy(t *testing.T) {
	home := helpHome(t)
	settings := filepath.Join(home, ".gemini", "antigravity-cli", "magpie-settings.json")
	os.MkdirAll(filepath.Dir(settings), 0o755)
	os.WriteFile(settings, []byte(`{"model": "magpie/deepseek/pro", "modelProvider": "gemini"}`), 0o644)

	var env []string
	oldExec, oldLook := startExec, startLook
	t.Cleanup(func() { startExec, startLook = oldExec, oldLook })
	startExec = func(_, _ string, _, e []string) error {
		env = e
		return nil
	}
	startLook = func(b string) (string, error) { return filepath.Join(home, "bin", b), nil }
	envVals := func(k string) []string {
		var out []string
		for _, kv := range env {
			if key, val, ok := strings.Cut(kv, "="); ok && key == k {
				out = append(out, val)
			}
		}
		return out
	}
	const wantLoop = "127.0.0.1,localhost,::1,[::1]"

	t.Run("agy empty NO_PROXY", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "agy", "run", "-p", "hi"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{wantLoop}) {
			t.Fatalf("NO_PROXY = %v, want [%s]", got, wantLoop)
		}
	})

	t.Run("agy existing NO_PROXY", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
		t.Setenv("NO_PROXY", "corp.internal")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "agy", "run"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"corp.internal," + wantLoop}) {
			t.Fatalf("NO_PROXY = %v, want [corp.internal,%s]", got, wantLoop)
		}
	})

	t.Run("agy wildcard NO_PROXY", func(t *testing.T) {
		t.Setenv("NO_PROXY", "*")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "agy", "run"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"*"}) {
			t.Fatalf("NO_PROXY = %v, want [*]", got)
		}
	})

	t.Run("agy lowercase no_proxy", func(t *testing.T) {
		t.Setenv("NO_PROXY", "")
		t.Setenv("no_proxy", "corp.internal")
		if _, err := runOut(t, "agy", "run"); err != nil {
			t.Fatal(err)
		}
		got := envVals("no_proxy")
		if len(got) == 0 {
			got = envVals("NO_PROXY")
		}
		if !slices.Equal(got, []string{"corp.internal," + wantLoop}) {
			t.Fatalf("no_proxy = %v, want [corp.internal,%s]", got, wantLoop)
		}
	})

	t.Run("agy plain remote-control untouched", func(t *testing.T) {
		t.Setenv("NO_PROXY", "corp.internal")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "agy", "run", "remote-control"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"corp.internal"}) {
			t.Fatalf("plain run changed NO_PROXY = %v, want [corp.internal]", got)
		}
	})

	t.Run("agy non-loopback gateway untouched", func(t *testing.T) {
		t.Setenv("MAGPIE_ADDR", "172.23.80.1:3425")
		t.Setenv("NO_PROXY", "corp.internal")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "agy", "run"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"corp.internal"}) {
			t.Fatalf("non-loopback agy changed NO_PROXY = %v, want [corp.internal]", got)
		}
	})

	t.Run("dim run merges loopback NO_PROXY", func(t *testing.T) {
		file := filepath.Join(home, ".config", "magpie", "dim.json")
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte(`{"model": "magpie/deepseek/pro"}`), 0o644)
		t.Setenv("NO_PROXY", "corp.internal")
		t.Setenv("no_proxy", "")
		if _, err := runOut(t, "dim", "run"); err != nil {
			t.Fatal(err)
		}
		if got := envVals("NO_PROXY"); !slices.Equal(got, []string{"corp.internal," + wantLoop}) {
			t.Fatalf("dim run NO_PROXY = %v, want [corp.internal,%s]", got, wantLoop)
		}
	})
}
