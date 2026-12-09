package netproxy

import (
	"slices"
	"testing"
)

func TestMergeLoopbackNoProxy(t *testing.T) {
	const loop = "http://127.0.0.1:3425"
	for _, c := range []struct {
		name     string
		existing string
		rawURL   string
		want     string
	}{
		{"empty on loopback", "", loop, "127.0.0.1,localhost,::1,[::1]"},
		{"whitespace on loopback", " , ", loop, "127.0.0.1,localhost,::1,[::1]"},
		{"existing corp host preserved", "corp.internal", loop, "corp.internal,127.0.0.1,localhost,::1,[::1]"},
		{"dedup partial loopback", "corp.internal, 127.0.0.1, LOCALHOST", loop, "corp.internal,127.0.0.1,LOCALHOST,::1,[::1]"},
		{"already complete keeps formatting", "corp.internal, 127.0.0.1, localhost, ::1, [::1]", loop, "corp.internal, 127.0.0.1, localhost, ::1, [::1]"},
		{"wildcard left untouched", "*", loop, "*"},
		{"wildcard in list left untouched", "corp.internal,*", loop, "corp.internal,*"},
		{"localhost URL", "corp.internal", "http://localhost:3425", "corp.internal,127.0.0.1,localhost,::1,[::1]"},
		{"ipv6 loopback URL", "corp.internal", "http://[::1]:3425", "corp.internal,127.0.0.1,localhost,::1,[::1]"},
		{"other loopback IP included", "corp.internal", "http://127.0.0.2:3425", "corp.internal,127.0.0.1,localhost,::1,[::1],127.0.0.2"},
		{"https loopback URL", "", "https://127.0.0.1:3425", "127.0.0.1,localhost,::1,[::1]"},
		{"non-loopback LAN IP untouched", "corp.internal", "http://172.23.80.1:3425", "corp.internal"},
		{"non-loopback empty stays empty", "", "http://172.23.80.1:3425", ""},
		{"non-loopback hostname untouched", "corp.internal", "https://magpie.example.com", "corp.internal"},
		{"subdomain of localhost untouched", "corp.internal", "http://foo.localhost:3425", "corp.internal"},
		{"empty URL untouched", "corp.internal", "", "corp.internal"},
		{"non-http scheme untouched", "corp.internal", "file://localhost/tmp", "corp.internal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MergeLoopbackNoProxy(c.existing, c.rawURL); got != c.want {
				t.Errorf("MergeLoopbackNoProxy(%q, %q) = %q, want %q", c.existing, c.rawURL, got, c.want)
			}
		})
	}
}

func TestWithLoopbackNoProxyUnix(t *testing.T) {
	const loop = "http://127.0.0.1:3425"
	const remote = "http://172.23.80.1:3425"
	for _, c := range []struct {
		name   string
		env    []string
		rawURL string
		want   []string
	}{
		{
			name:   "empty NO_PROXY adds NO_PROXY only",
			env:    []string{"HTTP_PROXY=http://127.0.0.1:7890"},
			rawURL: loop,
			want:   []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name:   "blank NO_PROXY and no_proxy collapse to NO_PROXY",
			env:    []string{"NO_PROXY=", "no_proxy="},
			rawURL: loop,
			want:   []string{"NO_PROXY=127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name:   "existing NO_PROXY preserved without adding no_proxy",
			env:    []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=corp.internal"},
			rawURL: loop,
			want:   []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=corp.internal,127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name:   "lowercase no_proxy preserved without adding NO_PROXY",
			env:    []string{"http_proxy=http://127.0.0.1:7890", "no_proxy=corp.internal"},
			rawURL: loop,
			want:   []string{"http_proxy=http://127.0.0.1:7890", "no_proxy=corp.internal,127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name:   "both cases set merge independently",
			env:    []string{"NO_PROXY=a.internal", "no_proxy=b.internal"},
			rawURL: loop,
			want:   []string{"NO_PROXY=a.internal,127.0.0.1,localhost,::1,[::1]", "no_proxy=b.internal,127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name:   "empty no_proxy beside non-empty NO_PROXY is dropped",
			env:    []string{"NO_PROXY=corp.internal", "no_proxy="},
			rawURL: loop,
			want:   []string{"NO_PROXY=corp.internal,127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name:   "empty NO_PROXY beside non-empty no_proxy is dropped",
			env:    []string{"NO_PROXY=", "no_proxy=corp.internal"},
			rawURL: loop,
			want:   []string{"no_proxy=corp.internal,127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name:   "wildcard NO_PROXY left untouched",
			env:    []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=*"},
			rawURL: loop,
			want:   []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=*"},
		},
		{
			name:   "non-loopback leaves env untouched",
			env:    []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=corp.internal"},
			rawURL: remote,
			want:   []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=corp.internal"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			orig := slices.Clone(c.env)
			got := withLoopbackNoProxy(c.env, false, c.rawURL)
			if !slices.Equal(got, c.want) {
				t.Errorf("got  %v\nwant %v", got, c.want)
			}
			if !slices.Equal(c.env, orig) {
				t.Errorf("caller env slice mutated: %v", c.env)
			}
		})
	}
}

func TestWithLoopbackNoProxyWindows(t *testing.T) {
	const loop = "http://127.0.0.1:3425"
	for _, c := range []struct {
		name string
		env  []string
		want []string
	}{
		{
			name: "unset adds NO_PROXY",
			env:  []string{"HTTP_PROXY=http://127.0.0.1:7890"},
			want: []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name: "mixed case collapses to last entry",
			env:  []string{"NO_PROXY=old.internal", "no_proxy=corp.internal"},
			want: []string{"no_proxy=corp.internal,127.0.0.1,localhost,::1,[::1]"},
		},
		{
			name: "wildcard preserved",
			env:  []string{"NO_PROXY=*"},
			want: []string{"NO_PROXY=*"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := withLoopbackNoProxy(c.env, true, loop); !slices.Equal(got, c.want) {
				t.Errorf("got  %v\nwant %v", got, c.want)
			}
		})
	}
}

func TestWithLoopbackNoProxyFromEnv(t *testing.T) {
	base := []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=corp.internal"}
	got := WithLoopbackNoProxyFromEnv(base, []string{"GEMINI_API_KEY=k", "GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:3425"})
	want := []string{"HTTP_PROXY=http://127.0.0.1:7890", "NO_PROXY=corp.internal,127.0.0.1,localhost,::1,[::1]"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// Non-loopback added URL leaves base untouched.
	got = WithLoopbackNoProxyFromEnv(base, []string{"GEMINI_API_KEY=k", "GOOGLE_GEMINI_BASE_URL=http://172.23.80.1:3425"})
	if !slices.Equal(got, base) {
		t.Fatalf("remote URL changed env: %v", got)
	}
}
