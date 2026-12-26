package appmodel

import (
	"slices"
	"strconv"
	"strings"

	"plumelauncher/internal/servers"
	"plumelauncher/internal/services"

	"github.com/egoist/mygo/ui"
)

// ServerCreateState holds the Create Server dialog form state.
type ServerCreateState struct {
	Open            bool
	Name            string
	Engine          string
	MCVersion       string
	EngineVersion   string
	Versions        []string
	EngineVersions  []string
	LoadingVersions bool
	LoadingEngines  bool
	Port            string
	MaxPlayers      string
	MaxRamMB        string
	OnlineMode      bool
	EULAAccepted    bool
	Error           string
	Creating        bool
}

// ServerEditState holds the Server Settings modal state.
type ServerEditState struct {
	Open         bool
	ID           string
	Name         string
	Port         string
	MaxPlayers   string
	MOTD         string
	Gamemode     string
	Difficulty   string
	OnlineMode   bool
	PvP          bool
	AllowFlight  bool
	ViewDistance string
	MinRamMB     string
	MaxRamMB     string
	JVMArgs      string
	EULAAccepted bool
	Error        string
	Saving       bool
}

// ServerDeleteState holds delete server confirmation state.
type ServerDeleteState struct {
	Open  bool
	ID    string
	Name  string
	Error string
	Busy  bool
}

// InitServers initializes reactive signals for the built-in Server Hosting UI.
func (a *App) InitServers() {
	a.ActiveSection = ui.NewSignal("instances")
	a.ServerCreateOpen = ui.NewSignal(false)
	a.ServerConsoleOpen = ui.NewSignal(false)
	a.ServerConsoleID = ui.NewSignal("")
	a.ServerEditOpen = ui.NewSignal(false)
	a.ServerDeleteOpen = ui.NewSignal(false)
	a.ServerDelete = ui.NewSignal(ServerDeleteState{})
	a.ServerCreate = ui.NewSignalFunc(ServerCreateState{
		Engine:     "paper",
		Port:       "25565",
		MaxPlayers: "20",
		MaxRamMB:   "2048",
		OnlineMode: true,
	}, func(x, y ServerCreateState) bool {
		return x.Open == y.Open && x.Name == y.Name && x.Engine == y.Engine &&
			x.MCVersion == y.MCVersion && x.EngineVersion == y.EngineVersion &&
			x.LoadingVersions == y.LoadingVersions && x.LoadingEngines == y.LoadingEngines &&
			x.Port == y.Port && x.MaxPlayers == y.MaxPlayers && x.MaxRamMB == y.MaxRamMB &&
			x.OnlineMode == y.OnlineMode && x.EULAAccepted == y.EULAAccepted &&
			x.Error == y.Error && x.Creating == y.Creating &&
			slices.Equal(x.Versions, y.Versions) && slices.Equal(x.EngineVersions, y.EngineVersions)
	})
	a.ServerEdit = ui.NewSignal(ServerEditState{})
	a.InitServerModrinth()
}

// SetServers replaces the server list in the reactive store.
func (a *App) SetServers(list []servers.Server) {
	a.Store.Update(func(m *Model) {
		m.Servers = slices.Clone(list)
		if m.ServerStates == nil {
			m.ServerStates = map[string]string{}
		}
		for _, srv := range list {
			m.ServerStates[srv.ID] = string(srv.State)
		}
	})
}

// ServersMemo returns the reactive list of managed servers.
func (a *App) ServersMemo() *ui.Memo[[]servers.Server] {
	return a.Store.SelectFunc(func(m *Model) []servers.Server { return m.Servers }, slices.Equal)
}

// RunningServersCount returns the number of currently active servers.
func (a *App) RunningServersCount() int {
	n := 0
	for _, st := range a.Store.Get().ServerStates {
		if st == string(servers.StateRunning) || st == string(servers.StateStarting) || st == string(servers.StateInstalling) {
			n++
		}
	}
	return n
}

// ServerLogsMemo returns live console log lines for a server ID.
func (a *App) ServerLogsMemo(serverID string) *ui.Memo[[]LogLine] {
	return a.Store.SelectFunc(func(m *Model) []LogLine {
		raw := m.ServerLogs[serverID]
		out := make([]LogLine, len(raw))
		for i, l := range raw {
			out[i] = LogLine{ID: i, Message: l.Message, Level: l.Level}
		}
		return out
	}, func(x, y []LogLine) bool { return slices.Equal(x, y) })
}

// RefreshServers reloads servers from ServerSvc.
func (a *App) RefreshServers() {
	if a.ServerSvc == nil {
		return
	}
	if list, err := a.ServerSvc.ListServers(); err == nil {
		a.SetServers(list)
	}
}

// OpenCreateServer opens the Create Server modal and fetches versions for the default engine.
func (a *App) OpenCreateServer() {
	a.ServerCreate.Set(ServerCreateState{
		Open:       true,
		Engine:     "paper",
		Port:       "25565",
		MaxPlayers: "20",
		MaxRamMB:   "2048",
		OnlineMode: true,
	})
	a.ServerCreateOpen.Set(true)
	a.loadServerVersions()
}

// CloseCreateServer closes the Create Server modal.
func (a *App) CloseCreateServer() {
	a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState { v.Open = false; return v })
	a.ServerCreateOpen.Set(false)
}

// SetServerCreateEngine switches server engine and reloads MC versions.
func (a *App) SetServerCreateEngine(engine string) {
	a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState {
		v.Engine = engine
		v.MCVersion = ""
		v.Versions = nil
		v.EngineVersion = ""
		v.EngineVersions = nil
		v.Error = ""
		return v
	})
	a.loadServerVersions()
}

// SetServerCreateMCVersion selects a Minecraft version and loads secondary engine versions if needed.
func (a *App) SetServerCreateMCVersion(ver string) {
	eng := a.ServerCreate.Peek().Engine
	a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState {
		v.MCVersion = ver
		v.EngineVersion = ""
		v.EngineVersions = nil
		v.Error = ""
		return v
	})
	if e, ok := servers.ParseEngine(eng); ok && servers.NeedsEngineVersion(e) {
		a.loadServerEngineVersions(eng, ver)
	}
}

func (a *App) loadServerVersions() {
	if a.ServerSvc == nil {
		return
	}
	eng := a.ServerCreate.Peek().Engine
	a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState { v.LoadingVersions = true; return v })
	go func() {
		versions, err := a.ServerSvc.SupportedVersions(eng)
		a.post(func() {
			if a.ServerCreate.Peek().Engine != eng {
				return
			}
			a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState {
				v.LoadingVersions = false
				if err != nil {
					v.Error = err.Error()
					return v
				}
				v.Versions = versions
				if len(versions) > 0 && v.MCVersion == "" {
					v.MCVersion = versions[0]
				}
				return v
			})
			cur := a.ServerCreate.Peek()
			if e, ok := servers.ParseEngine(eng); ok && servers.NeedsEngineVersion(e) && cur.MCVersion != "" {
				a.loadServerEngineVersions(eng, cur.MCVersion)
			}
		})
	}()
}

func (a *App) loadServerEngineVersions(eng, mcVer string) {
	if a.ServerSvc == nil {
		return
	}
	a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState { v.LoadingEngines = true; return v })
	go func() {
		versions, err := a.ServerSvc.EngineVersions(eng, mcVer)
		a.post(func() {
			cur := a.ServerCreate.Peek()
			if cur.Engine != eng || cur.MCVersion != mcVer {
				return
			}
			a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState {
				v.LoadingEngines = false
				if err != nil {
					v.Error = err.Error()
					return v
				}
				v.EngineVersions = versions
				if len(versions) > 0 {
					v.EngineVersion = versions[0]
				}
				return v
			})
		})
	}()
}

// ServerCreateCanSubmit reports whether the Create Server form is ready to submit.
func ServerCreateCanSubmit(st ServerCreateState) bool {
	if st.Creating || st.LoadingVersions || st.LoadingEngines {
		return false
	}
	if strings.TrimSpace(st.Name) == "" || st.MCVersion == "" {
		return false
	}
	if eng, ok := servers.ParseEngine(st.Engine); ok && servers.NeedsEngineVersion(eng) && st.EngineVersion == "" {
		return false
	}
	return true
}

// SubmitCreateServer creates the server and refreshes the list.
func (a *App) SubmitCreateServer() {
	if a.ServerSvc == nil {
		return
	}
	st := a.ServerCreate.Peek()
	if !ServerCreateCanSubmit(st) {
		return
	}
	cfg := servers.DefaultServerConfig(st.Name)
	if p, err := strconv.Atoi(strings.TrimSpace(st.Port)); err == nil && p > 0 && p <= 65535 {
		cfg.Port = p
	}
	if mp, err := strconv.Atoi(strings.TrimSpace(st.MaxPlayers)); err == nil && mp > 0 {
		cfg.MaxPlayers = mp
	}
	if ram, err := strconv.Atoi(strings.TrimSpace(st.MaxRamMB)); err == nil && ram >= 512 {
		cfg.MaxRamMB = ram
		cfg.MinRamMB = min(1024, ram)
	}
	cfg.OnlineMode = st.OnlineMode
	cfg.EULAAccepted = st.EULAAccepted

	a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState { v.Creating = true; v.Error = ""; return v })
	go func() {
		_, err := a.ServerSvc.CreateServer(st.Name, st.Engine, st.MCVersion, st.EngineVersion, cfg)
		a.post(func() {
			if err != nil {
				a.ServerCreate.Update(func(v ServerCreateState) ServerCreateState { v.Creating = false; v.Error = err.Error(); return v })
				return
			}
			a.CloseCreateServer()
			a.RefreshServers()
		})
	}()
}

// InstallServer triggers async download/install for a server.
func (a *App) InstallServer(id string) {
	if a.ServerSvc == nil {
		return
	}
	go func() {
		_ = a.ServerSvc.InstallServer(id)
		a.post(func() { a.RefreshServers() })
	}()
}

// StartServer starts a local server.
func (a *App) StartServer(id string) {
	if a.ServerSvc == nil {
		return
	}
	go func() {
		if err := a.ServerSvc.StartServer(id); err != nil {
			a.post(func() {
				a.Apply(services.Event{
					Name: services.EventServerLogLine,
					Data: services.ServerLogLineEvent{ServerID: id, Level: "ERROR", Message: err.Error()},
				})
				a.OpenServerConsole(id)
			})
			return
		}
		a.post(func() { a.RefreshServers() })
	}()
}

// StopServer stops a running local server.
func (a *App) StopServer(id string) {
	if a.ServerSvc == nil {
		return
	}
	go func() {
		_ = a.ServerSvc.StopServer(id)
		a.post(func() { a.RefreshServers() })
	}()
}

// SendServerCommand sends a console command to a running server.
func (a *App) SendServerCommand(id, cmd string) {
	if a.ServerSvc == nil || strings.TrimSpace(cmd) == "" {
		return
	}
	go func() {
		_ = a.ServerSvc.SendCommand(id, cmd)
	}()
}

// OpenServerConsole opens the interactive live console modal for a server.
func (a *App) OpenServerConsole(id string) {
	a.ServerConsoleID.Set(id)
	a.ServerConsoleOpen.Set(true)
}

// CloseServerConsole closes the live console modal.
func (a *App) CloseServerConsole() {
	a.ServerConsoleOpen.Set(false)
}

// OpenServerEdit opens the server settings editor modal.
func (a *App) OpenServerEdit(srv servers.Server) {
	a.ServerEdit.Set(ServerEditState{
		Open:         true,
		ID:           srv.ID,
		Name:         srv.Name,
		Port:         strconv.Itoa(srv.Config.Port),
		MaxPlayers:   strconv.Itoa(srv.Config.MaxPlayers),
		MOTD:         srv.Config.MOTD,
		Gamemode:     srv.Config.Gamemode,
		Difficulty:   srv.Config.Difficulty,
		OnlineMode:   srv.Config.OnlineMode,
		PvP:          srv.Config.PvP,
		AllowFlight:  srv.Config.AllowFlight,
		ViewDistance: strconv.Itoa(srv.Config.ViewDistance),
		MinRamMB:     strconv.Itoa(srv.Config.MinRamMB),
		MaxRamMB:     strconv.Itoa(srv.Config.MaxRamMB),
		JVMArgs:      srv.Config.JVMArgs,
		EULAAccepted: srv.Config.EULAAccepted,
	})
	a.ServerEditOpen.Set(true)
}

// CloseServerEdit closes the server settings modal.
func (a *App) CloseServerEdit() {
	a.ServerEdit.Update(func(v ServerEditState) ServerEditState { v.Open = false; return v })
	a.ServerEditOpen.Set(false)
}

// SaveServerEdit persists updated server settings and syncs server.properties.
func (a *App) SaveServerEdit() {
	if a.ServerSvc == nil {
		return
	}
	st := a.ServerEdit.Peek()
	cfg := servers.DefaultServerConfig(st.Name)
	if v, err := strconv.Atoi(strings.TrimSpace(st.Port)); err == nil && v > 0 && v <= 65535 {
		cfg.Port = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(st.MaxPlayers)); err == nil && v > 0 {
		cfg.MaxPlayers = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(st.ViewDistance)); err == nil && v >= 2 && v <= 32 {
		cfg.ViewDistance = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(st.MinRamMB)); err == nil && v >= 256 {
		cfg.MinRamMB = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(st.MaxRamMB)); err == nil && v >= cfg.MinRamMB {
		cfg.MaxRamMB = v
	}
	cfg.MOTD = st.MOTD
	cfg.Gamemode = st.Gamemode
	cfg.Difficulty = st.Difficulty
	cfg.OnlineMode = st.OnlineMode
	cfg.PvP = st.PvP
	cfg.AllowFlight = st.AllowFlight
	cfg.JVMArgs = st.JVMArgs
	cfg.EULAAccepted = st.EULAAccepted

	a.ServerEdit.Update(func(v ServerEditState) ServerEditState { v.Saving = true; v.Error = ""; return v })
	go func() {
		_, err := a.ServerSvc.UpdateServerConfig(st.ID, st.Name, cfg)
		a.post(func() {
			if err != nil {
				a.ServerEdit.Update(func(v ServerEditState) ServerEditState { v.Saving = false; v.Error = err.Error(); return v })
				return
			}
			a.CloseServerEdit()
			a.RefreshServers()
		})
	}()
}

// AskDeleteServer opens the delete confirmation dialog for a server.
func (a *App) AskDeleteServer(srv servers.Server) {
	a.ServerDelete.Set(ServerDeleteState{Open: true, ID: srv.ID, Name: srv.Name})
	a.ServerDeleteOpen.Set(true)
}

// ConfirmDeleteServer deletes the selected server.
func (a *App) ConfirmDeleteServer() {
	if a.ServerSvc == nil {
		return
	}
	st := a.ServerDelete.Peek()
	go func() {
		err := a.ServerSvc.DeleteServer(st.ID)
		a.post(func() {
			if err != nil {
				a.ServerDelete.Update(func(v ServerDeleteState) ServerDeleteState { v.Error = err.Error(); return v })
				return
			}
			a.ServerDeleteOpen.Set(false)
			a.RefreshServers()
		})
	}()
}

// OpenServerFolder opens the server directory in the OS file manager.
func (a *App) OpenServerFolder(id string) {
	if a.ServerSvc != nil {
		_ = a.ServerSvc.OpenServerFolder(id)
	}
}
