package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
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
	"strings"
	"time"
)

//go:embed web
var content embed.FS

const defaultPort = 27182

type server struct {
	game   *match
	admin  string
	codes  []address
	origin string
}
type address struct {
	IP       string `json:"ip"`
	Code     string `json:"code"`
	Adapter  string `json:"adapter"`
	priority int
}
type request struct {
	Name   string   `json:"name"`
	Admin  string   `json:"admin"`
	Token  string   `json:"token"`
	Life   int      `json:"life"`
	Input  controls `json:"input"`
	Action action   `json:"action"`
}
type response struct {
	State *snapshot `json:"state,omitempty"`
	Error string    `json:"error,omitempty"`
	Token string    `json:"token,omitempty"`
	ID    int       `json:"id,omitempty"`
	Codes []address `json:"codes,omitempty"`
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
			addresses = append(addresses, address{ip.String(), strings.ToUpper(hex.EncodeToString(raw[:])), adapter.Name, priority})
		}
	}
	sort.SliceStable(addresses, func(i, j int) bool { return addresses[i].priority < addresses[j].priority })
	if len(addresses) == 0 {
		addresses = append(addresses, address{"127.0.0.1", "7F000001", "This PC only", 0})
	}
	return addresses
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
	if s.origin != "" && origin == s.origin {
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
	var in request
	defer r.Body.Close()
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, response{Error: "Invalid game request."})
		return
	}
	now := time.Now()
	m := s.game
	m.Lock()
	var out response
	status := http.StatusOK
	if r.URL.Path == "/_yard/join" {
		admin := ""
		if ip.IsLoopback() && subtle.ConstantTimeCompare([]byte(in.Admin), []byte(s.admin)) == 1 {
			admin = s.admin
		}
		p, err := m.join(in.Name, admin, s.admin, now)
		if err != nil {
			out.Error, status = err.Error(), http.StatusConflict
		} else {
			for token, connected := range m.players {
				if connected == p {
					out.Token = token
					break
				}
			}
			out.ID = p.ID
			if p.Host {
				out.Codes = s.codes
			}
		}
	} else if p := m.players[in.Token]; p != nil {
		p.lastSeen = now
		if in.Action.Type == "leave" {
			delete(m.players, in.Token)
		} else {
			if in.Life == p.Life && p.Alive {
				in.Input.Yaw = math.Remainder(in.Input.Yaw, 2*math.Pi)
				in.Input.Pitch = max(-1.46, min(1.46, in.Input.Pitch))
				in.Input.Forward = max(-1, min(1, in.Input.Forward))
				in.Input.Strafe = max(-1, min(1, in.Input.Strafe))
				p.input = in.Input
			}
			if err := m.command(p, in.Action, now); err != nil {
				out.Error = err.Error()
			}
			out.ID = p.ID
			if p.Host {
				out.Codes = s.codes
			}
		}
	} else {
		status, out.Error = http.StatusUnauthorized, "Your seat expired. Join the lobby again."
	}
	if status == http.StatusOK && in.Action.Type != "leave" {
		state := m.snapshot(now)
		out.State = &state
	}
	body, err := json.Marshal(out)
	m.Unlock()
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

func main() {
	bind := flag.String("bind", "0.0.0.0", "IPv4 bind address")
	port := flag.Int("port", defaultPort, "HTTP port (the GitHub Pages client uses 27182)")
	noOpen := flag.Bool("no-open", false, "print the host URL without opening a browser")
	origin := flag.String("origin", "", "optional additional HTTPS client origin")
	flag.Parse()
	log.SetFlags(0)
	raw, err := content.ReadFile("web/arena.json")
	if err != nil {
		log.Fatal(err)
	}
	var world arena
	if err = json.Unmarshal(raw, &world); err != nil {
		log.Fatal(err)
	}
	admin, err := randomToken()
	if err != nil {
		log.Fatal(err)
	}
	client, err := fs.Sub(content, "web")
	if err != nil {
		log.Fatal(err)
	}
	s := server{newMatch(world), admin, localAddresses(), *origin}
	mux := http.NewServeMux()
	mux.HandleFunc("/_yard/", s.api)
	mux.Handle("/", http.FileServer(http.FS(client)))
	listener, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", *bind, *port))
	if err != nil {
		log.Printf("Could not start Bounty Yard: %v", err)
		if !*noOpen && runtime.GOOS == "windows" {
			fmt.Print("Press Enter to close. ")
			_, _ = fmt.Fscanln(os.Stdin)
		}
		return
	}
	fmt.Println("BOUNTY YARD  /  LAN HOST")
	hostURL := fmt.Sprintf("http://127.0.0.1:%d/#host=%s", *port, admin)
	fmt.Println("\nJoin code   Network adapter       LAN address")
	for _, a := range s.codes {
		fmt.Printf("%-11s %-21s http://%s:%d/\n", a.Code, a.Adapter, a.IP, *port)
	}
	fmt.Printf("\nHost browser: %s\nKeep this window open while you play.\n", hostURL)
	go func() {
		ticker := time.NewTicker(time.Second / 60)
		defer ticker.Stop()
		for now := range ticker.C {
			s.game.tick(now)
		}
	}()
	if !*noOpen {
		launch(hostURL)
	}
	web := http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 35 * time.Second, MaxHeaderBytes: 8192}
	if err = web.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
