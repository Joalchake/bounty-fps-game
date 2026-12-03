package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPort      = 27182
	clientVersion    = 7
	defaultPlayerURL = "https://joalchake.github.io/bounty-fps-game/"
)

type server struct {
	game         *match
	admin        string
	codes        []address
	origin       string
	playerOrigin string
}
type address struct {
	IP       string `json:"ip"`
	Code     string `json:"code"`
	Adapter  string `json:"adapter"`
	Link     string `json:"link,omitempty"`
	priority int
}
type request struct {
	Version int      `json:"version"`
	Name    string   `json:"name"`
	Admin   string   `json:"admin"`
	Code    string   `json:"code"`
	Profile string   `json:"profile"`
	Token   string   `json:"token"`
	Life    int      `json:"life"`
	Input   controls `json:"input"`
	Action  action   `json:"action"`
}
type response struct {
	Version int       `json:"version,omitempty"`
	State   *snapshot `json:"state,omitempty"`
	Error   string    `json:"error,omitempty"`
	Token   string    `json:"token,omitempty"`
	ID      int       `json:"id,omitempty"`
	Code    string    `json:"code,omitempty"`
	Profile string    `json:"profile,omitempty"`
	Codes   []address `json:"codes,omitempty"`
}

func randomToken() (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func localAddresses() []address {
	addresses := []address{}
	adapters, _ := net.Interfaces()
	for _, adapter := range adapters {
		if adapter.Flags&net.FlagUp == 0 || adapter.Flags&net.FlagLoopback != 0 {
			continue
		}
		bound, _ := adapter.Addrs()
		priority := 1
		name := strings.ToLower(adapter.Name)
		if strings.Contains(name, "wi-fi") || strings.Contains(name, "wireless") || strings.HasPrefix(name, "wlan") {
			priority = 0
		}
		for _, term := range []string{"virtual", "vethernet", "vpn", "tailscale", "docker", "wsl", "vmware", "hyper-v", "virtualbox", "zerotier", "tap", "tun"} {
			if strings.Contains(name, term) {
				priority = 3
				break
			}
		}
		for _, item := range bound {
			prefix, err := netip.ParsePrefix(item.String())
			if err != nil || !prefix.Addr().Is4() {
				continue
			}
			ip := prefix.Addr()
			if !lanIP(ip) || ip.IsLoopback() {
				continue
			}
			if ip.IsLinkLocalUnicast() {
				priority = 4
			}
			raw := ip.As4()
			addresses = append(addresses, address{IP: ip.String(), Code: strings.ToUpper(hex.EncodeToString(raw[:])), Adapter: adapter.Name, priority: priority})
		}
	}
	sort.SliceStable(addresses, func(i, j int) bool { return addresses[i].priority < addresses[j].priority })
	if len(addresses) == 0 {
		addresses = append(addresses, address{IP: "127.0.0.1", Code: "7F000001", Adapter: "This PC only"})
	}
	return addresses
}

func inviteLink(base url.URL, code string) string {
	query := base.Query()
	query.Del("join")
	query.Set("c", code)
	base.RawQuery, base.Fragment = query.Encode(), ""
	return base.String()
}

func lanIP(ip netip.Addr) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

func (s *server) approved(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.User != nil {
		return false
	}
	if origin == s.origin || origin == s.playerOrigin {
		return true
	}
	if u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".github.io") && u.Port() == "" {
		return true
	}
	if u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) {
		return false
	}
	hostIP, err := netip.ParseAddr(u.Hostname())
	return u.Hostname() == "localhost" || (err == nil && lanIP(hostIP.Unmap()))
}

func writeJSON(w http.ResponseWriter, status int, payload response) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *server) api(w http.ResponseWriter, r *http.Request) {
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip, err := netip.ParseAddr(remote)
	if err != nil || !lanIP(ip.Unmap()) || !s.approved(r) {
		writeJSON(w, http.StatusForbidden, response{Error: "This address or website cannot access the LAN host."})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if origin := r.Header.Get("Origin"); origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
		}
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path == "/_yard/health" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "Bounty Yard\n")
		return
	}
	if r.Method != http.MethodPost || (r.URL.Path != "/_yard/join" && r.URL.Path != "/_yard/poll") {
		writeJSON(w, http.StatusNotFound, response{Error: "That game endpoint does not exist."})
		return
	}
	in, ok := readGameRequest(w, r)
	if !ok {
		return
	}
	if r.URL.Path == "/_yard/join" && in.Version != clientVersion {
		writeJSON(w, http.StatusConflict, response{Error: "This is an older player page. Open the updated player page or the LAN address from the host."})
		return
	}
	now := time.Now()
	m := s.game
	m.Lock()
	var p *player
	var out response
	var status int
	if r.URL.Path == "/_yard/join" {
		admin := ""
		if ip.IsLoopback() && subtle.ConstantTimeCompare([]byte(in.Admin), []byte(s.admin)) == 1 {
			admin = s.admin
		}
		p, out, status = joinPlayer(m, in.Name, admin, s.admin, now)
	} else {
		p, out, status = pollPlayer(m, in, now)
	}
	if p != nil && p.Host {
		out.Codes = s.codes
	}
	body, err := encodeGameResponse(m, p, status, out, now)
	m.Unlock()
	writeGameResponse(w, body, status, err)
}

func readGameRequest(w http.ResponseWriter, r *http.Request) (request, bool) {
	var in request
	defer r.Body.Close()
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, response{Error: "Invalid game request."})
		return in, false
	}
	return in, true
}

func joinPlayer(m *match, name, admin, secret string, now time.Time) (*player, response, int) {
	p, err := m.join(name, admin, secret, now)
	if err != nil {
		return nil, response{Error: err.Error()}, http.StatusConflict
	}
	for token, connected := range m.players {
		if connected == p {
			return p, response{Token: token, ID: p.ID, Version: clientVersion}, http.StatusOK
		}
	}
	return nil, response{Error: "Could not assign a lobby seat."}, http.StatusInternalServerError
}

func pollPlayer(m *match, in request, now time.Time) (*player, response, int) {
	p := m.players[in.Token]
	if p == nil {
		return nil, response{Error: "Your seat expired. Join the lobby again."}, http.StatusUnauthorized
	}
	p.lastSeen = now
	if in.Action.Type == "leave" {
		m.disconnect(in.Token)
		return nil, response{}, http.StatusOK
	}
	if in.Life == p.Life && p.Alive && m.stage == "play" {
		m.equip(p, in.Input.Weapon, now)
		in.Input.Throw = p.Weapon == knifeWeapon && (in.Input.Throw || p.input.Throw)
		in.Input.Yaw = math.Remainder(in.Input.Yaw, 2*math.Pi)
		in.Input.Pitch = max(-1.46, min(1.46, in.Input.Pitch))
		in.Input.Forward = max(-1, min(1, in.Input.Forward))
		in.Input.Strafe = max(-1, min(1, in.Input.Strafe))
		p.input = in.Input
		if p.Active {
			at := now.UnixMilli()
			if in.Input.Jump && at-p.Jumped >= jumpDuration.Milliseconds() {
				p.Jumped = at
				p.Slide = nil
			} else if in.Input.Slide {
				p.startSlide(at)
			}
		}
	}
	out := response{ID: p.ID}
	if err := m.command(p, in.Action, now); err != nil {
		out.Error = err.Error()
	}
	return p, out, http.StatusOK
}

func encodeGameResponse(m *match, p *player, status int, out response, now time.Time) ([]byte, error) {
	if status == http.StatusOK && p != nil {
		state := m.snapshotFor(now, p)
		out.State = &state
	}
	return json.Marshal(out)
}

func writeGameResponse(w http.ResponseWriter, body []byte, status int, err error) {
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, response{Error: "Failed to read match state."})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func launch(address string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	case "darwin":
		command = exec.Command("open", address)
	default:
		command = exec.Command("xdg-open", address)
	}
	if err := command.Start(); err != nil {
		log.Printf("Could not open your browser automatically: %v", err)
	}
}

func websiteHandler(s *browserHost) (http.Handler, error) {
	client, err := fs.Sub(content, "web")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/_yard/", s.api)
	mux.Handle("/", http.FileServer(http.FS(client)))
	return mux, nil
}

var browserMain func()

func main() {
	if browserMain != nil {
		browserMain()
		return
	}
	log.SetFlags(0)
	httpPort := defaultPort
	if value := os.Getenv("PORT"); value != "" {
		var err error
		httpPort, err = strconv.Atoi(value)
		if err != nil || httpPort < 1 || httpPort > 65535 {
			log.Fatal("PORT must be a number from 1 to 65535")
		}
	}
	bind := flag.String("bind", "127.0.0.1", "HTTP bind address")
	port := flag.Int("port", httpPort, "HTTP port")
	noOpen := flag.Bool("no-open", false, "start the server without opening a browser")
	dataDir := flag.String("data-dir", os.Getenv("YARD_DATA_DIR"), "directory for persistent player stashes")
	signalOrigin := flag.String("signal-origin", os.Getenv("YARD_SIGNAL_ORIGIN"), "HTTPS origin allowed to use the LAN signaling relay")
	signalProxy := flag.String("signal-trusted-proxy", os.Getenv("YARD_SIGNAL_TRUSTED_PROXY"), "proxy CIDR trusted to set X-Real-IP")
	signalOnly := flag.Bool("signal-only", false, "serve the LAN signaling relay without the game website")
	flag.Parse()
	var proxy netip.Prefix
	if *signalProxy != "" {
		var err error
		proxy, err = netip.ParsePrefix(*signalProxy)
		if err != nil {
			log.Fatal("-signal-trusted-proxy must be a CIDR prefix")
		}
	}
	mux := http.NewServeMux()
	if *signalOnly || *signalOrigin != "" {
		mux.Handle("/_signal/", newSignalRelay(*signalOrigin, proxy))
	}
	if !*signalOnly {
		worlds, err := loadArenas()
		if err != nil {
			log.Fatal(err)
		}
		profiles, err := openProfileStore(*dataDir)
		if err != nil {
			log.Fatalf("Could not open player stash storage: %v", err)
		}
		s, err := newBrowserHost(worlds, profiles, os.Getenv("YARD_JOIN_CODE_KEY"))
		if err != nil {
			log.Fatal(err)
		}
		handler, err := websiteHandler(s)
		if err != nil {
			log.Fatal(err)
		}
		mux.Handle("/", handler)
		go func() {
			ticker := time.NewTicker(time.Second / 60)
			defer ticker.Stop()
			for now := range ticker.C {
				s.tick(now)
			}
		}()
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(*bind, strconv.Itoa(*port)))
	if err != nil {
		log.Fatalf("Could not start Bounty Yard: %v", err)
	}
	address := *listener.Addr().(*net.TCPAddr)
	if address.IP.IsUnspecified() {
		for _, local := range localAddresses() {
			if local.IP != "127.0.0.1" {
				log.Printf("LAN link (%s)  http://%s/", local.Adapter, net.JoinHostPort(local.IP, strconv.Itoa(address.Port)))
			}
		}
		address.IP = net.IPv4(127, 0, 0, 1)
	}
	hostURL := "http://" + address.String() + "/"
	if *signalOnly {
		log.Printf("Bounty Yard signaling relay is listening at %s_signal/", hostURL)
	} else {
		log.Printf("Bounty Yard is serving the game at %s", hostURL)
	}
	if !*noOpen && !*signalOnly {
		launch(hostURL)
	}
	web := http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 35 * time.Second, MaxHeaderBytes: 8192}
	if err = web.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
