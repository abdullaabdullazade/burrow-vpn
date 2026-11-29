// burrow-api: minimal Mullvad-compatible API for a self-hosted WireGuard server.
//
// Public listener (behind nginx) serves the subset of api.mullvad.net that the
// Mullvad daemon needs, plus the am.i.mullvad.net style /json conncheck.
// Admin listener (127.0.0.1 only) manages accounts.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Listen      string              `json:"listen"`
	AdminListen string              `json:"admin_listen"`
	StatePath   string              `json:"state_path"`
	Interface   string              `json:"interface"`
	PublicIP    string              `json:"public_ip"`
	APIAddrs    []string            `json:"api_addrs"`
	MaxDevices  int                 `json:"max_devices"`
	Relays      []Relay             `json:"relays"`
	Locations   map[string]Location `json:"locations"`
	PortRanges  [][2]int            `json:"port_ranges"`
	// Shadowsocks obfuscation ports (aes-256-gcm, password "mullvad").
	ShadowsocksPortRanges [][2]int `json:"shadowsocks_port_ranges"`
	IPv4Gateway           string   `json:"ipv4_gateway"`
	IPv6Gateway           string   `json:"ipv6_gateway"`
	IPv4Prefix            string   `json:"ipv4_prefix"` // e.g. "10.99." (/16)
	IPv6Prefix            string   `json:"ipv6_prefix"` // e.g. "fd99:99::"
}

type Location struct {
	City      string  `json:"city"`
	Country   string  `json:"country"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type Relay struct {
	Hostname  string `json:"hostname"`
	Location  string `json:"location"`
	IPv4      string `json:"ipv4_addr_in"`
	PublicKey string `json:"public_key"`
}

type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Pubkey    string    `json:"pubkey"`
	IPv4      string    `json:"ipv4_address"`
	IPv6      string    `json:"ipv6_address"`
	HijackDNS bool      `json:"hijack_dns"`
	Created   time.Time `json:"created"`
	Index     int       `json:"index"`
}

type Account struct {
	Number  string    `json:"number"`
	ID      string    `json:"id"`
	Expiry  time.Time `json:"expiry"`
	Created time.Time `json:"created"`
	Devices []*Device `json:"devices"`
}

type State struct {
	Accounts  map[string]*Account `json:"accounts"`
	NextIndex int                 `json:"next_index"`
}

type token struct {
	account string
	expiry  time.Time
}

type Server struct {
	cfg    Config
	mu     sync.Mutex
	state  State
	tokens map[string]token
}

func main() {
	cfgPath := "/etc/burrow/config.json"
	if v := os.Getenv("BURROW_CONFIG"); v != "" {
		cfgPath = v
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		log.Fatal(err)
	}
	// The daemon rejects null where it expects a list.
	if cfg.ShadowsocksPortRanges == nil {
		cfg.ShadowsocksPortRanges = [][2]int{}
	}
	s := &Server{cfg: cfg, tokens: map[string]token{}}
	if err := s.load(); err != nil {
		log.Fatal(err)
	}
	if err := s.syncPeers(); err != nil {
		log.Printf("peer sync: %v", err)
	}

	// Drop peers of accounts that expired since the last sync.
	go func() {
		for range time.Tick(10 * time.Minute) {
			s.mu.Lock()
			if err := s.syncPeers(); err != nil {
				log.Printf("peer sync: %v", err)
			}
			s.mu.Unlock()
		}
	}()

	admin := http.NewServeMux()
	admin.HandleFunc("POST /accounts", s.adminCreateAccount)
	admin.HandleFunc("GET /accounts", s.adminListAccounts)
	admin.HandleFunc("POST /accounts/{number}/extend", s.adminExtend)
	admin.HandleFunc("DELETE /accounts/{number}", s.adminDeleteAccount)
	go func() { log.Fatal(http.ListenAndServe(cfg.AdminListen, admin)) }()

	log.Printf("listening on %s (admin %s)", cfg.Listen, cfg.AdminListen)
	log.Fatal(http.ListenAndServe(cfg.Listen, logRequests(s.routes())))
}

// routes serves the subset of the Mullvad API the app uses.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/v1/token", s.createToken)
	mux.HandleFunc("GET /accounts/v1/accounts/me", s.auth(s.accountMe))
	mux.HandleFunc("POST /accounts/v1/accounts", s.createAccount)
	mux.HandleFunc("DELETE /accounts/v1/accounts/me", func(w http.ResponseWriter, r *http.Request) {
		apiErr(w, http.StatusForbidden, "NOT_ALLOWED")
	})
	mux.HandleFunc("GET /accounts/v1/devices", s.auth(s.listDevices))
	mux.HandleFunc("POST /accounts/v1/devices", s.auth(s.createDevice))
	mux.HandleFunc("GET /accounts/v1/devices/{id}", s.auth(s.getDevice))
	mux.HandleFunc("DELETE /accounts/v1/devices/{id}", s.auth(s.deleteDevice))
	mux.HandleFunc("PUT /accounts/v1/devices/{id}/pubkey", s.auth(s.rotateKey))
	mux.HandleFunc("GET /app/v1/api-addrs", s.apiAddrs)
	mux.HandleFunc("HEAD /app/v1/api-addrs", s.apiAddrs)
	mux.HandleFunc("POST /app/v1/problem-report", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /app/v1/submit-voucher", func(w http.ResponseWriter, r *http.Request) {
		apiErr(w, http.StatusBadRequest, "INVALID_VOUCHER")
	})
	mux.HandleFunc("POST /app/v1/www-auth-token", s.auth(func(w http.ResponseWriter, r *http.Request, a *Account) {
		writeJSON(w, http.StatusOK, map[string]string{"auth_token": randHex(16)})
	}))
	mux.HandleFunc("GET /trl/v1/timestamps/latest", s.relayTimestamp)
	mux.HandleFunc("GET /trl/v1/data/{digest}", s.relayData)
	mux.HandleFunc("GET /json", s.amI)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("unhandled %s %s host=%s", r.Method, r.URL.Path, r.Host)
		http.NotFound(w, r)
	})
	return mux
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s host=%s", r.Method, r.URL.Path, r.Host)
		h.ServeHTTP(w, r)
	})
}

// ---------- state ----------

func (s *Server) load() error {
	raw, err := os.ReadFile(s.cfg.StatePath)
	if errors.Is(err, os.ErrNotExist) {
		s.state = State{Accounts: map[string]*Account{}, NextIndex: 2}
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &s.state)
}

func (s *Server) save() error {
	raw, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.cfg.StatePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.cfg.StatePath)
}

// ---------- wireguard ----------

func (s *Server) wg(args ...string) error {
	out, err := exec.Command("wg", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("wg %v: %v: %s", args, err, out)
	}
	return nil
}

func (s *Server) addPeer(d *Device) error {
	return s.wg("set", s.cfg.Interface, "peer", d.Pubkey,
		"allowed-ips", strings.TrimSuffix(d.IPv4, "/32")+"/32,"+strings.TrimSuffix(d.IPv6, "/128")+"/128")
}

func (s *Server) removePeer(pubkey string) error {
	return s.wg("set", s.cfg.Interface, "peer", pubkey, "remove")
}

// syncPeers makes the interface peers match active devices of non-expired accounts.
func (s *Server) syncPeers() error {
	out, err := exec.Command("wg", "show", s.cfg.Interface, "peers").Output()
	if err != nil {
		return err
	}
	want := map[string]*Device{}
	now := time.Now()
	for _, a := range s.state.Accounts {
		if a.Expiry.Before(now) {
			continue
		}
		for _, d := range a.Devices {
			want[d.Pubkey] = d
		}
	}
	for _, p := range strings.Fields(string(out)) {
		if _, ok := want[p]; !ok {
			if err := s.removePeer(p); err != nil {
				log.Print(err)
			}
		}
	}
	for _, d := range want {
		if err := s.addPeer(d); err != nil {
			log.Print(err)
		}
	}
	return nil
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiErr(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"code": code, "error": code})
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func randAccountNumber() string {
	var sb strings.Builder
	for i := 0; i < 16; i++ {
		n, _ := rand.Int(rand.Reader, big.NewInt(10))
		sb.WriteString(n.String())
	}
	return sb.String()
}

var adjectives = []string{"brave", "calm", "eager", "fancy", "gentle", "happy", "jolly", "kind", "lively", "mighty", "nimble", "proud", "quick", "silly", "witty", "zesty"}
var animals = []string{"otter", "panda", "falcon", "lynx", "badger", "koala", "heron", "fox", "gecko", "bison", "moose", "seal", "tiger", "yak", "wolf", "crane"}

func randName() string {
	a, _ := rand.Int(rand.Reader, big.NewInt(int64(len(adjectives))))
	b, _ := rand.Int(rand.Reader, big.NewInt(int64(len(animals))))
	return adjectives[a.Int64()] + " " + animals[b.Int64()]
}

func validPubkey(k string) bool {
	b, err := base64.StdEncoding.DecodeString(k)
	return err == nil && len(b) == 32
}

func (s *Server) deviceJSON(d *Device) map[string]any {
	return map[string]any{
		"id": d.ID, "name": d.Name, "pubkey": d.Pubkey,
		"ipv4_address": d.IPv4, "ipv6_address": d.IPv6,
		"hijack_dns": d.HijackDNS, "created": d.Created.UTC().Format(time.RFC3339),
	}
}

// ---------- auth ----------

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountNumber string `json:"account_number"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiErr(w, http.StatusBadRequest, "INVALID_ACCOUNT")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.state.Accounts[req.AccountNumber]; !ok {
		time.Sleep(500 * time.Millisecond)
		apiErr(w, http.StatusBadRequest, "INVALID_ACCOUNT")
		return
	}
	t := randHex(24)
	exp := time.Now().Add(time.Hour)
	s.tokens[t] = token{account: req.AccountNumber, expiry: exp}
	writeJSON(w, http.StatusOK, map[string]string{
		"access_token": t, "expiry": exp.UTC().Format(time.RFC3339),
	})
}

func (s *Server) auth(h func(http.ResponseWriter, *http.Request, *Account)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		tok, ok := s.tokens[t]
		var acc *Account
		if ok && tok.expiry.After(time.Now()) {
			acc = s.state.Accounts[tok.account]
		}
		s.mu.Unlock()
		if acc == nil {
			apiErr(w, http.StatusUnauthorized, "INVALID_ACCESS_TOKEN")
			return
		}
		h(w, r, acc)
	}
}

// ---------- account ----------

func (s *Server) accountMe(w http.ResponseWriter, r *http.Request, a *Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"id": a.ID, "expiry": a.Expiry.UTC().Format(time.RFC3339),
		"max_devices": s.cfg.MaxDevices, "can_add_devices": len(a.Devices) < s.cfg.MaxDevices,
	})
}

// Public account creation is disabled: accounts are issued by the admin.
func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	apiErr(w, http.StatusForbidden, "ACCOUNT_CREATION_DISABLED")
}

// ---------- devices ----------

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request, a *Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, d := range a.Devices {
		out = append(out, s.deviceJSON(d))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) findDevice(a *Account, id string) (int, *Device) {
	for i, d := range a.Devices {
		if d.ID == id {
			return i, d
		}
	}
	return -1, nil
}

func (s *Server) pubkeyInUse(k string) bool {
	for _, a := range s.state.Accounts {
		for _, d := range a.Devices {
			if d.Pubkey == k {
				return true
			}
		}
	}
	return false
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request, a *Account) {
	var req struct {
		Pubkey    string `json:"pubkey"`
		HijackDNS bool   `json:"hijack_dns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !validPubkey(req.Pubkey) {
		apiErr(w, http.StatusBadRequest, "INVALID_PUBKEY")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(a.Devices) >= s.cfg.MaxDevices {
		apiErr(w, http.StatusBadRequest, "MAX_DEVICES_REACHED")
		return
	}
	if s.pubkeyInUse(req.Pubkey) {
		apiErr(w, http.StatusBadRequest, "PUBKEY_IN_USE")
		return
	}
	idx := s.state.NextIndex
	if idx > 65533 {
		apiErr(w, http.StatusServiceUnavailable, "NO_ADDRESSES")
		return
	}
	s.state.NextIndex++
	d := &Device{
		ID: randUUID(), Name: randName(), Pubkey: req.Pubkey,
		IPv4:      fmt.Sprintf("%s%d.%d/32", s.cfg.IPv4Prefix, idx/256, idx%256),
		IPv6:      fmt.Sprintf("%s%x/128", s.cfg.IPv6Prefix, idx),
		HijackDNS: req.HijackDNS, Created: time.Now(), Index: idx,
	}
	if err := s.addPeer(d); err != nil {
		log.Print(err)
		apiErr(w, http.StatusInternalServerError, "INTERNAL_ERROR")
		return
	}
	a.Devices = append(a.Devices, d)
	if err := s.save(); err != nil {
		log.Print(err)
	}
	writeJSON(w, http.StatusCreated, s.deviceJSON(d))
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request, a *Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, d := s.findDevice(a, r.PathValue("id"))
	if d == nil {
		apiErr(w, http.StatusNotFound, "DEVICE_NOT_FOUND")
		return
	}
	writeJSON(w, http.StatusOK, s.deviceJSON(d))
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request, a *Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, d := s.findDevice(a, r.PathValue("id"))
	if d == nil {
		apiErr(w, http.StatusNotFound, "DEVICE_NOT_FOUND")
		return
	}
	if err := s.removePeer(d.Pubkey); err != nil {
		log.Print(err)
	}
	a.Devices = append(a.Devices[:i], a.Devices[i+1:]...)
	if err := s.save(); err != nil {
		log.Print(err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) rotateKey(w http.ResponseWriter, r *http.Request, a *Account) {
	var req struct {
		Pubkey string `json:"pubkey"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !validPubkey(req.Pubkey) {
		apiErr(w, http.StatusBadRequest, "INVALID_PUBKEY")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, d := s.findDevice(a, r.PathValue("id"))
	if d == nil {
		apiErr(w, http.StatusNotFound, "DEVICE_NOT_FOUND")
		return
	}
	if req.Pubkey != d.Pubkey && s.pubkeyInUse(req.Pubkey) {
		apiErr(w, http.StatusBadRequest, "PUBKEY_IN_USE")
		return
	}
	if err := s.removePeer(d.Pubkey); err != nil {
		log.Print(err)
	}
	d.Pubkey = req.Pubkey
	if err := s.addPeer(d); err != nil {
		log.Print(err)
	}
	if err := s.save(); err != nil {
		log.Print(err)
	}
	writeJSON(w, http.StatusOK, s.deviceJSON(d))
}

// ---------- app ----------

func (s *Server) apiAddrs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.APIAddrs)
}

func (s *Server) relayListBytes() []byte {
	relays := []map[string]any{}
	for _, rl := range s.cfg.Relays {
		relays = append(relays, map[string]any{
			"hostname": rl.Hostname, "active": true, "owned": true,
			"location": rl.Location, "provider": "self", "ipv4_addr_in": rl.IPv4,
			"ipv6_addr_in": nil, "weight": 100, "include_in_country": true,
			"public_key": rl.PublicKey, "daita": false,
		})
	}
	list := map[string]any{
		"locations": s.cfg.Locations,
		"wireguard": map[string]any{
			"port_ranges":             s.cfg.PortRanges,
			"ipv4_gateway":            s.cfg.IPv4Gateway,
			"ipv6_gateway":            s.cfg.IPv6Gateway,
			"shadowsocks_port_ranges": s.cfg.ShadowsocksPortRanges,
			"relays":                  relays,
		},
		"bridge": map[string]any{"shadowsocks": []any{}, "relays": []any{}},
	}
	raw, _ := json.Marshal(list)
	return raw
}

// The daemon logs a failed Sigsum verification and falls back to the
// unverified payload, so a placeholder signature is enough.
func (s *Server) relayTimestamp(w http.ResponseWriter, r *http.Request) {
	sum := sha256.Sum256(s.relayListBytes())
	payload, _ := json.Marshal(map[string]string{
		"digest":    hex.EncodeToString(sum[:]),
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintf(w, "%s\n\nversion=2\nunsigned=self-hosted\n", payload)
}

func (s *Server) relayData(w http.ResponseWriter, r *http.Request) {
	raw := s.relayListBytes()
	sum := sha256.Sum256(raw)
	if r.PathValue("digest") != hex.EncodeToString(sum[:]) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (s *Server) amI(w http.ResponseWriter, r *http.Request) {
	ip := r.Header.Get("X-Real-IP")
	if ip == "" {
		ip, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	exit := ip == s.cfg.PublicIP
	resp := map[string]any{
		"ip": ip, "country": "Unknown", "city": nil,
		"latitude": 0.0, "longitude": 0.0, "mullvad_exit_ip": exit,
	}
	if exit && len(s.cfg.Relays) > 0 {
		if loc, ok := s.cfg.Locations[s.cfg.Relays[0].Location]; ok {
			resp["country"], resp["city"] = loc.Country, loc.City
			resp["latitude"], resp["longitude"] = loc.Latitude, loc.Longitude
			resp["mullvad_exit_ip_hostname"] = s.cfg.Relays[0].Hostname
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---------- admin ----------

func (s *Server) adminCreateAccount(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days <= 0 {
		days = 30
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var num string
	for {
		num = randAccountNumber()
		if _, ok := s.state.Accounts[num]; !ok {
			break
		}
	}
	a := &Account{Number: num, ID: randUUID(), Created: time.Now(),
		Expiry: time.Now().AddDate(0, 0, days)}
	s.state.Accounts[num] = a
	if err := s.save(); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) adminListAccounts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.state.Accounts)
}

func (s *Server) adminExtend(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil {
		http.Error(w, "days required", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.state.Accounts[r.PathValue("number")]
	if a == nil {
		http.NotFound(w, r)
		return
	}
	base := a.Expiry
	if base.Before(time.Now()) {
		base = time.Now()
	}
	a.Expiry = base.AddDate(0, 0, days)
	_ = s.save()
	_ = s.syncPeers()
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) adminDeleteAccount(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state.Accounts, r.PathValue("number"))
	_ = s.save()
	_ = s.syncPeers()
	w.WriteHeader(http.StatusNoContent)
}
