package servers

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"plumelauncher/internal/security"
	"plumelauncher/internal/storage"

	"github.com/google/uuid"
)

// Manager manages persisted local Minecraft server records under <dataRoot>/servers/.
type Manager struct {
	mu       sync.RWMutex
	dataRoot string
}

// NewManager creates a server Manager rooted at dataRoot.
func NewManager(dataRoot string) *Manager {
	return &Manager{dataRoot: dataRoot}
}

// ServersDir returns <dataRoot>/servers.
func (m *Manager) ServersDir() string {
	return filepath.Join(m.dataRoot, "servers")
}

// Dir returns the absolute directory for a server ID.
func (m *Manager) Dir(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, `/\`) {
		return "", fmt.Errorf("invalid server id %q", id)
	}
	rel := filepath.ToSlash(filepath.Join("servers", id))
	return security.ResolveUnderRoot(m.dataRoot, rel)
}

// Create creates and persists a new local server configuration.
func (m *Manager) Create(name string, engine ServerEngine, mcVersion, engineVersion string, cfg ServerConfig) (*Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("server name is required")
	}
	if mcVersion == "" {
		return nil, fmt.Errorf("minecraft version is required")
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		cfg.Port = 25565
	}
	if cfg.MaxPlayers <= 0 {
		cfg.MaxPlayers = 20
	}
	if cfg.ViewDistance <= 0 {
		cfg.ViewDistance = 10
	}
	if cfg.MinRamMB < 256 {
		cfg.MinRamMB = 1024
	}
	if cfg.MaxRamMB < cfg.MinRamMB {
		cfg.MaxRamMB = max(2048, cfg.MinRamMB)
	}
	if cfg.Gamemode == "" {
		cfg.Gamemode = "survival"
	}
	if cfg.Difficulty == "" {
		cfg.Difficulty = "normal"
	}
	if cfg.MOTD == "" {
		cfg.MOTD = name + " — Hosted with Plume Launcher"
	}

	id := uuid.NewString()
	dir, err := m.Dir(id)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create server directory: %w", err)
	}

	now := time.Now().UTC()
	srv := &Server{
		ID:            id,
		Name:          name,
		Engine:        engine,
		MCVersion:     mcVersion,
		EngineVersion: engineVersion,
		State:         StateNotInstalled,
		Config:        cfg,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := m.saveLocked(dir, srv); err != nil {
		return nil, err
	}
	if err := SyncServerFiles(dir, srv.Config); err != nil {
		return nil, err
	}
	return srv, nil
}

// List returns all managed servers sorted by name.
func (m *Manager) List() ([]Server, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entries, err := os.ReadDir(m.ServersDir())
	if err != nil {
		if os.IsNotExist(err) {
			return []Server{}, nil
		}
		return nil, err
	}
	list := make([]Server, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		srv, err := readServerJSON(filepath.Join(m.ServersDir(), entry.Name(), "server.json"))
		if err != nil {
			continue
		}
		list = append(list, *srv)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list, nil
}

// Get loads a single server by ID.
func (m *Manager) Get(id string) (*Server, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	dir, err := m.Dir(id)
	if err != nil {
		return nil, err
	}
	return readServerJSON(filepath.Join(dir, "server.json"))
}

// Update persists updated metadata/configuration and syncs server.properties & eula.txt.
func (m *Manager) Update(srv *Server) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	dir, err := m.Dir(srv.ID)
	if err != nil {
		return err
	}
	srv.UpdatedAt = time.Now().UTC()
	if err := m.saveLocked(dir, srv); err != nil {
		return err
	}
	return SyncServerFiles(dir, srv.Config)
}

// SetState updates only the persisted state of a server.
func (m *Manager) SetState(id string, state ServerState) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	dir, err := m.Dir(id)
	if err != nil {
		return err
	}
	srv, err := readServerJSON(filepath.Join(dir, "server.json"))
	if err != nil {
		return err
	}
	srv.State = state
	srv.UpdatedAt = time.Now().UTC()
	return m.saveLocked(dir, srv)
}

// Delete removes a server directory completely.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	dir, err := m.Dir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("server not found: %s", id)
	}
	return os.RemoveAll(dir)
}

func (m *Manager) saveLocked(dir string, srv *Server) error {
	return storage.WriteJSON(filepath.Join(dir, "server.json"), srv)
}

func readServerJSON(path string) (*Server, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var srv Server
	if err := json.Unmarshal(data, &srv); err != nil {
		return nil, err
	}
	return &srv, nil
}

// SyncServerFiles writes eula.txt and merges managed fields into server.properties
// while preserving any custom properties already present in the file.
func SyncServerFiles(dir string, cfg ServerConfig) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	eulaContent := "# Managed by Plume Launcher — https://aka.ms/MinecraftEULA\neula=" + strconv.FormatBool(cfg.EULAAccepted) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "eula.txt"), []byte(eulaContent), 0o644); err != nil {
		return fmt.Errorf("write eula.txt: %w", err)
	}

	propsPath := filepath.Join(dir, "server.properties")
	props := make(map[string]string)
	var order []string
	if f, err := os.Open(propsPath); err == nil {
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if idx := strings.IndexByte(line, '='); idx > 0 {
				k := strings.TrimSpace(line[:idx])
				v := strings.TrimSpace(line[idx+1:])
				if _, exists := props[k]; !exists {
					order = append(order, k)
				}
				props[k] = v
			}
		}
		f.Close()
	}

	managed := []struct {
		k, v string
	}{
		{"server-port", strconv.Itoa(cfg.Port)},
		{"max-players", strconv.Itoa(cfg.MaxPlayers)},
		{"motd", cfg.MOTD},
		{"gamemode", cfg.Gamemode},
		{"difficulty", cfg.Difficulty},
		{"online-mode", strconv.FormatBool(cfg.OnlineMode)},
		{"pvp", strconv.FormatBool(cfg.PvP)},
		{"allow-flight", strconv.FormatBool(cfg.AllowFlight)},
		{"view-distance", strconv.Itoa(cfg.ViewDistance)},
	}
	for _, kv := range managed {
		if _, exists := props[kv.k]; !exists {
			order = append(order, kv.k)
		}
		props[kv.k] = kv.v
	}

	var b strings.Builder
	b.WriteString("# Minecraft server properties (managed by Plume Launcher)\n")
	for _, k := range order {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(props[k])
		b.WriteByte('\n')
	}
	return os.WriteFile(propsPath, []byte(b.String()), 0o644)
}

// OpenServerFolder opens the server directory in the OS file manager.
func OpenServerFolder(dataRoot, id string) error {
	m := NewManager(dataRoot)
	dir, err := m.Dir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("server folder not found: %s", id)
	}
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer", dir).Start()
	case "linux":
		return exec.Command("xdg-open", dir).Start()
	case "darwin":
		return exec.Command("open", dir).Start()
	default:
		return fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}
}

// LocalLANIPv4 returns the best non-loopback IPv4 address for LAN play, or empty string if unavailable.
func LocalLANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				return v4.String()
			}
		}
	}
	return ""
}
