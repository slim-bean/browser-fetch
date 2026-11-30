package secrets

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	extism "github.com/extism/go-sdk"
)

type policyTransport func(*http.Request) (*http.Response, error)

func (f policyTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Exercise the actual Extism HTTP host policy used by the 1Password SDK,
// without credentials, upstream services, downloaded guests or network traffic.
func TestSDKHostPolicy(t *testing.T) {
	// Minimal synthetic guest, built from this equivalent WebAssembly:
	// (module
	//  (import "extism:host/env" "input_offset" (func $input (result i64)))
	//  (import "extism:host/env" "length" (func $length (param i64) (result i64)))
	//  (import "extism:host/env" "http_request" (func $http (param i64 i64) (result i64)))
	//  (import "extism:host/env" "output_set" (func $out (param i64 i64)))
	//  (func (export "run") (result i32) (local $ptr i64)
	//   call $input i64.const 0 call $http local.tee $ptr
	//   local.get $ptr call $length call $out i32.const 0))
	guest, err := hex.DecodeString("0061736d010000000119056000017e60017e017e60027e7e017e60027e7e006000017f0275040f65787469736d3a686f73742f656e760c696e7075745f6f666673657400000f65787469736d3a686f73742f656e76066c656e67746800010f65787469736d3a686f73742f656e760c687474705f7265717565737400020f65787469736d3a686f73742f656e760a6f75747075745f7365740003030201040707010372756e00040a16011401017e100042001002220020001001100341000b")
	if err != nil {
		t.Fatal(err)
	}
	prior := http.DefaultClient
	calls := 0
	http.DefaultClient = &http.Client{Transport: policyTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Path != "/fixture" {
			t.Fatalf("unexpected request: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("synthetic secret response")), Request: r}, nil
	})}
	t.Cleanup(func() { http.DefaultClient = prior })
	for _, tc := range []struct {
		name, pattern, host string
		allowed             bool
	}{
		{"subdomain", "*.example.test", "vault.example.test", true},
		{"apex denied", "*.example.test", "example.test", false},
		{"suffix attack", "*.example.test", "vault.example.test.evil", false},
		{"prefix attack", "*.example.test", "evil-example.test", false},
		{"alternatives", "{vault,api}.example.test", "api.example.test", true},
		{"alternative denied", "{vault,api}.example.test", "evil.example.test", false},
		{"negated class", "[!x]*.example.test", "vault.example.test", true},
		{"negated class denied", "[!x]*.example.test", "x.example.test", false},
		{"exact", "vault.example.test", "vault.example.test", true},
		{"default deny", "", "vault.example.test", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := extism.Manifest{Wasm: []extism.Wasm{extism.WasmData{Data: guest}}}
			if tc.pattern != "" {
				manifest.AllowedHosts = []string{tc.pattern}
			}
			ctx := context.Background()
			plugin, err := extism.NewPlugin(ctx, manifest, extism.PluginConfig{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := plugin.Close(ctx); err != nil {
					t.Error(err)
				}
			})
			input, err := json.Marshal(map[string]string{"url": "https://" + tc.host + "/fixture"})
			if err != nil {
				t.Fatal(err)
			}
			before := calls
			code, output, err := plugin.Call("run", input)
			if tc.allowed {
				if err != nil || code != 0 || string(output) != "synthetic secret response" || calls != before+1 {
					t.Fatalf("allowed call: code=%d output=%q err=%v requests=%d", code, output, err, calls-before)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "is not allowed") || calls != before {
					t.Fatalf("denied call reached transport or wrong failure: code=%d err=%v requests=%d", code, err, calls-before)
				}
			}
		})
	}
}
