package netproxy

import (
	"net"
	"net/url"
	"runtime"
	"strings"
)

// loopbackNoProxyDefaults are the loopback hosts merged into NO_PROXY /
// no_proxy when magpie launches an agent pointed at a loopback gateway. Both
// ::1 and [::1] are listed because Bun's ProxyConfig compares WHATWG URL
// hostnames literally without stripping IPv6 brackets, while Go, curl and
// node:http pass bare ::1.
var loopbackNoProxyDefaults = []string{"127.0.0.1", "localhost", "::1", "[::1]"}

// loopbackNoProxyHost returns the host of rawURL when rawURL is an http or
// https URL whose host is a loopback address (localhost or net.IP.IsLoopback).
// Non-loopback hosts, subdomains such as foo.localhost, and non-HTTP URLs
// return ("", false).
func loopbackNoProxyHost(rawURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return "", false
	}
	if strings.EqualFold(host, "localhost") {
		return "localhost", true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return host, true
	}
	return "", false
}

// loopbackNoProxyHosts returns the loopback entries required to bypass proxies
// for the loopback URLs in rawURLs, or nil when none of rawURLs is loopback.
func loopbackNoProxyHosts(rawURLs ...string) []string {
	var extra []string
	found := false
	for _, raw := range rawURLs {
		host, ok := loopbackNoProxyHost(raw)
		if !ok {
			continue
		}
		found = true
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			extra = append(extra, host)
			if strings.Contains(host, ":") {
				extra = append(extra, "["+host+"]")
			}
		}
	}
	if !found {
		return nil
	}
	out := make([]string, 0, len(loopbackNoProxyDefaults)+len(extra))
	out = append(out, loopbackNoProxyDefaults...)
	for _, h := range extra {
		out = append(out, h)
	}
	return out
}

// MergeLoopbackNoProxy merges loopback bypass hosts into existing when rawURL
// points at a loopback address. Existing user entries keep their order and
// spelling, duplicates are skipped, a wildcard "*" is left alone, and a
// non-loopback rawURL returns existing unchanged.
func MergeLoopbackNoProxy(existing, rawURL string) string {
	hosts := loopbackNoProxyHosts(rawURL)
	if len(hosts) == 0 {
		return existing
	}
	return mergeLoopbackNoProxyHosts(existing, hosts)
}

func mergeLoopbackNoProxyHosts(existing string, hosts []string) string {
	var entries []string
	have := make(map[string]bool, len(hosts)+4)
	for _, raw := range strings.Split(existing, ",") {
		e := strings.TrimSpace(raw)
		if e == "" {
			continue
		}
		if e == "*" {
			return existing
		}
		entries = append(entries, e)
		have[strings.ToLower(e)] = true
	}
	added := false
	for _, h := range hosts {
		low := strings.ToLower(h)
		if !have[low] {
			entries = append(entries, h)
			have[low] = true
			added = true
		}
	}
	if !added {
		return existing
	}
	return strings.Join(entries, ",")
}

// WithLoopbackNoProxy returns env with loopback bypass hosts merged into its
// NO_PROXY / no_proxy variables when any of rawURLs targets a loopback
// address. When none of rawURLs is loopback, env is returned unchanged.
func WithLoopbackNoProxy(env []string, rawURLs ...string) []string {
	return withLoopbackNoProxy(env, runtime.GOOS == "windows", rawURLs...)
}

// WithLoopbackNoProxyFromEnv is WithLoopbackNoProxy for the values of added
// NAME=value pairs (for example agent.Starting.Env).
func WithLoopbackNoProxyFromEnv(env, added []string) []string {
	if len(added) == 0 {
		return env
	}
	urls := make([]string, 0, len(added))
	for _, kv := range added {
		if _, v, ok := strings.Cut(kv, "="); ok && v != "" {
			urls = append(urls, v)
		}
	}
	return WithLoopbackNoProxy(env, urls...)
}

func withLoopbackNoProxy(env []string, caseInsensitive bool, rawURLs ...string) []string {
	hosts := loopbackNoProxyHosts(rawURLs...)
	if len(hosts) == 0 {
		return env
	}
	if caseInsensitive {
		lastIdx := -1
		lastKey, lastVal := "NO_PROXY", ""
		for i, kv := range env {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || !strings.EqualFold(k, "NO_PROXY") {
				continue
			}
			lastIdx, lastKey, lastVal = i, k, v
		}
		merged := mergeLoopbackNoProxyHosts(lastVal, hosts)
		out := make([]string, 0, len(env)+1)
		for i, kv := range env {
			k, _, ok := strings.Cut(kv, "=")
			if ok && strings.EqualFold(k, "NO_PROXY") {
				if i == lastIdx {
					out = append(out, lastKey+"="+merged)
				}
				continue
			}
			out = append(out, kv)
		}
		if lastIdx < 0 {
			out = append(out, "NO_PROXY="+merged)
		}
		return out
	}
	lastIdx := map[string]int{}
	lastVal := map[string]string{}
	for i, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !strings.EqualFold(k, "NO_PROXY") {
			continue
		}
		lastIdx[k] = i
		lastVal[k] = v
	}
	hasNonEmpty := false
	for _, v := range lastVal {
		if strings.TrimSpace(v) != "" {
			hasNonEmpty = true
			break
		}
	}
	out := make([]string, 0, len(env)+1)
	if hasNonEmpty {
		for i, kv := range env {
			k, _, ok := strings.Cut(kv, "=")
			if !ok || !strings.EqualFold(k, "NO_PROXY") {
				out = append(out, kv)
				continue
			}
			if i != lastIdx[k] {
				continue
			}
			// Drop empty opposite-case entries (e.g. no_proxy="" beside
			// NO_PROXY=corp.internal) so JS nullish-coalescing proxy parsers
			// do not shadow the non-empty sibling.
			if strings.TrimSpace(lastVal[k]) == "" {
				continue
			}
			out = append(out, k+"="+mergeLoopbackNoProxyHosts(lastVal[k], hosts))
		}
		return out
	}
	// Neither NO_PROXY nor no_proxy has a value: drop any empty ones and set
	// NO_PROXY alone so a synthetic no_proxy never shadows a settings-level
	// NO_PROXY (such as Claude Code's settings.json) in Bun/curl/Node.
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "NO_PROXY") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "NO_PROXY="+strings.Join(hosts, ","))
}
