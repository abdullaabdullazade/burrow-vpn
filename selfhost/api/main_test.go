package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeWG puts a `wg` stub first in PATH that logs its arguments.
func fakeWG(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "wg.log")
	script := "#!/bin/sh\necho \"$@\" >> " + logPath + "\n"
	if err := os.WriteFile(filepath.Join(dir, "wg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	cfg := Config{
		StatePath:   filepath.Join(t.TempDir(), "state.json"),
		Interface:   "wg-test",
		PublicIP:    "203.0.113.10",
		APIAddrs:    []string{"203.0.113.10:443"},
		MaxDevices:  2,
		Locations:   map[string]Location{"xx-srv": {City: "Test", Country: "Testland"}},
		Relays:      []Relay{{Hostname: "xx-srv-wg-001", Location: "xx-srv", IPv4: "203.0.113.10", PublicKey: key(9)}},
		PortRanges:  [][2]int{{51820, 51820}},
		IPv4Gateway: "10.99.0.1",
		IPv6Gateway: "fd99:99::1",
		IPv4Prefix:  "10.99.",
		IPv6Prefix:  "fd99:99::",

		ShadowsocksPortRanges: [][2]int{},
	}
	s := &Server{cfg: cfg, tokens: map[string]token{}}
	if err := s.load(); err != nil {
		t.Fatal(err)
	}
	return s, s.routes()
}

func key(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
}

func do(t *testing.T, h http.Handler, method, path, tok string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func addAccount(s *Server, days int) string {
	num := randAccountNumber()
	s.state.Accounts[num] = &Account{Number: num, ID: randUUID(), Expiry: time.Now().AddDate(0, 0, days)}
	return num
}

func login(t *testing.T, h http.Handler, num string) string {
	t.Helper()
	rec := do(t, h, "POST", "/auth/v1/token", "", map[string]string{"account_number": num})
	if rec.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.AccessToken
}

func TestUnknownAccountIsRejected(t *testing.T) {
	_, h := newTestServer(t)
	rec := do(t, h, "POST", "/auth/v1/token", "", map[string]string{"account_number": "0000000000000000"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "INVALID_ACCOUNT") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestAuthRequired(t *testing.T) {
	_, h := newTestServer(t)
	for _, path := range []string{"/accounts/v1/accounts/me", "/accounts/v1/devices"} {
		if rec := do(t, h, "GET", path, "bogus", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: got %d", path, rec.Code)
		}
	}
}

func TestPublicSignupDisabled(t *testing.T) {
	_, h := newTestServer(t)
	if rec := do(t, h, "POST", "/accounts/v1/accounts", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestDeviceLifecycle(t *testing.T) {
	wgLog := fakeWG(t)
	s, h := newTestServer(t)
	tok := login(t, h, addAccount(s, 30))

	rec := do(t, h, "POST", "/accounts/v1/devices", tok, map[string]any{"pubkey": key(1), "hijack_dns": false})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var dev map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &dev)
	if dev["ipv4_address"] != "10.99.0.2/32" || dev["ipv6_address"] != "fd99:99::2/128" {
		t.Fatalf("addresses: %v", dev)
	}
	id := dev["id"].(string)

	// The same key may not be registered twice.
	if rec := do(t, h, "POST", "/accounts/v1/devices", tok, map[string]any{"pubkey": key(1)}); !strings.Contains(rec.Body.String(), "PUBKEY_IN_USE") {
		t.Fatalf("duplicate key: %d %s", rec.Code, rec.Body)
	}
	do(t, h, "POST", "/accounts/v1/devices", tok, map[string]any{"pubkey": key(2)})
	if rec := do(t, h, "POST", "/accounts/v1/devices", tok, map[string]any{"pubkey": key(3)}); !strings.Contains(rec.Body.String(), "MAX_DEVICES_REACHED") {
		t.Fatalf("max devices: %d %s", rec.Code, rec.Body)
	}

	if rec := do(t, h, "PUT", "/accounts/v1/devices/"+id+"/pubkey", tok, map[string]any{"pubkey": key(4)}); rec.Code != http.StatusOK {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, "DELETE", "/accounts/v1/devices/"+id, tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/accounts/v1/devices/"+id, tok, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted: %d", rec.Code)
	}

	raw, _ := os.ReadFile(wgLog)
	got := string(raw)
	for _, want := range []string{
		"set wg-test peer " + key(1) + " allowed-ips 10.99.0.2/32,fd99:99::2/128",
		"set wg-test peer " + key(1) + " remove",
		"set wg-test peer " + key(4) + " allowed-ips 10.99.0.2/32,fd99:99::2/128",
		"set wg-test peer " + key(4) + " remove",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("wg calls missing %q in:\n%s", want, got)
		}
	}

	// State survives a restart.
	s2 := &Server{cfg: s.cfg, tokens: map[string]token{}}
	if err := s2.load(); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, a := range s2.state.Accounts {
		total += len(a.Devices)
	}
	if total != 1 {
		t.Fatalf("devices after reload: %d", total)
	}
}

func TestRelayListDigest(t *testing.T) {
	_, h := newTestServer(t)
	rec := do(t, h, "GET", "/trl/v1/timestamps/latest", "", nil)
	payload, sig, ok := strings.Cut(rec.Body.String(), "\n\n")
	if !ok || sig == "" {
		t.Fatalf("envelope format: %q", rec.Body)
	}
	var p struct {
		Digest    string    `json:"digest"`
		Timestamp time.Time `json:"timestamp"`
	}
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		t.Fatal(err)
	}
	if time.Since(p.Timestamp) > time.Minute {
		t.Fatalf("stale timestamp %v", p.Timestamp)
	}

	data := do(t, h, "GET", "/trl/v1/data/"+p.Digest, "", nil)
	sum := sha256.Sum256(data.Body.Bytes())
	if data.Code != http.StatusOK || hex.EncodeToString(sum[:]) != p.Digest {
		t.Fatalf("digest mismatch: %d", data.Code)
	}
	// The daemon rejects null where it expects a list.
	for _, field := range []string{"port_ranges", "shadowsocks_port_ranges", "relays", "shadowsocks"} {
		if strings.Contains(data.Body.String(), `"`+field+`":null`) {
			t.Fatalf("%s is null: %s", field, data.Body)
		}
	}
	if rec := do(t, h, "GET", "/trl/v1/data/deadbeef", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown digest: %d", rec.Code)
	}
}

func TestConncheck(t *testing.T) {
	_, h := newTestServer(t)
	for ip, exit := range map[string]bool{"203.0.113.10": true, "198.51.100.7": false} {
		req := httptest.NewRequest("GET", "/json", nil)
		req.Header.Set("X-Real-IP", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out["mullvad_exit_ip"] != exit || out["ip"] != ip {
			t.Errorf("%s: %v", ip, out)
		}
	}
}
