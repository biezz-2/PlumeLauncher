package services

import (
	"context"
	"fmt"
	"strings"

	"plumelauncher/internal/instances"
	"plumelauncher/internal/java"
	"plumelauncher/internal/logging"
	"plumelauncher/internal/servers"
)

// ServerService exposes local Minecraft server hosting operations to the UI.
type ServerService struct {
	DataRoot  string
	Defaults  instances.LauncherDefaults
	Manager   *servers.Manager
	Providers *servers.ProviderClient
	Runner    *servers.Runner
	Events    EventSink
	Logger    *logging.Logger
}

// NewServerService constructs a ServerService with wired manager, providers, and process runner.
func NewServerService(dataRoot string, defaults instances.LauncherDefaults, logger *logging.Logger) *ServerService {
	svc := &ServerService{
		DataRoot:  dataRoot,
		Defaults:  defaults,
		Manager:   servers.NewManager(dataRoot),
		Providers: servers.NewProviderClient(dataRoot),
		Logger:    logger,
	}
	svc.Runner = servers.NewRunner(servers.RunnerCallbacks{
		OnState: func(serverID string, state servers.ServerState, errMsg string) {
			_ = svc.Manager.SetState(serverID, state)
			emit(svc.Events, EventServerState, ServerStateEvent{
				ServerID: serverID,
				State:    string(state),
				Error:    errMsg,
			})
		},
		OnLog: func(serverID, level, line string) {
			emit(svc.Events, EventServerLogLine, ServerLogLineEvent{
				ServerID: serverID,
				Level:    level,
				Message:  line,
			})
		},
	})
	return svc
}

// ListServers returns all persisted local servers, normalizing stale active states after restart.
func (s *ServerService) ListServers() ([]servers.Server, error) {
	list, err := s.Manager.List()
	if err != nil {
		return nil, NewInternalError("Unable to list servers.")
	}
	for i := range list {
		if !s.Runner.IsRunning(list[i].ID) {
			switch list[i].State {
			case servers.StateRunning, servers.StateStarting, servers.StateStopping, servers.StateInstalling:
				list[i].State = servers.StateStopped
				if list[i].LaunchJar == "" && list[i].ArgsFile == "" {
					list[i].State = servers.StateNotInstalled
				}
				_ = s.Manager.SetState(list[i].ID, list[i].State)
			}
		}
	}
	return list, nil
}

// SupportedVersions returns Minecraft versions available for the chosen server engine.
func (s *ServerService) SupportedVersions(engine string) ([]string, error) {
	eng, ok := servers.ParseEngine(engine)
	if !ok {
		return nil, NewValidationError("Pick a valid server engine.", "engine")
	}
	versions, err := s.Providers.SupportedVersions(context.Background(), eng)
	if err != nil {
		return nil, NewUpstreamError("Unable to load server versions. Check your connection and try again.")
	}
	return versions, nil
}

// EngineVersions returns loader/engine versions for engines like Fabric, Forge, or NeoForge.
func (s *ServerService) EngineVersions(engine, mcVersion string) ([]string, error) {
	eng, ok := servers.ParseEngine(engine)
	if !ok {
		return nil, NewValidationError("Pick a valid server engine.", "engine")
	}
	versions, err := s.Providers.EngineVersions(context.Background(), eng, mcVersion)
	if err != nil {
		return nil, NewUpstreamError("Unable to load engine versions. Check your connection and try again.")
	}
	return versions, nil
}

// CreateServer persists a new local server configuration.
func (s *ServerService) CreateServer(name, engine, mcVersion, engineVersion string, cfg servers.ServerConfig) (*servers.Server, error) {
	eng, ok := servers.ParseEngine(engine)
	if !ok {
		return nil, NewValidationError("Pick a valid server engine.", "engine")
	}
	if strings.TrimSpace(name) == "" {
		return nil, NewValidationError("Enter a server name.", "name")
	}
	if strings.TrimSpace(mcVersion) == "" {
		return nil, NewValidationError("Pick a Minecraft version.", "mcVersion")
	}
	if servers.NeedsEngineVersion(eng) && strings.TrimSpace(engineVersion) == "" {
		return nil, NewValidationError("Pick a loader version.", "engineVersion")
	}
	srv, err := s.Manager.Create(name, eng, mcVersion, engineVersion, cfg)
	if err != nil {
		return nil, NewInternalError("Unable to create server: " + err.Error())
	}
	return srv, nil
}

// UpdateServerConfig updates an existing server's settings and syncs server.properties & eula.txt.
func (s *ServerService) UpdateServerConfig(id string, name string, cfg servers.ServerConfig) (*servers.Server, error) {
	srv, err := s.Manager.Get(id)
	if err != nil {
		return nil, NewNotFoundError("Server not found.")
	}
	if strings.TrimSpace(name) != "" {
		srv.Name = strings.TrimSpace(name)
	}
	srv.Config = cfg
	if err := s.Manager.Update(srv); err != nil {
		return nil, NewInternalError("Unable to save server settings.")
	}
	return srv, nil
}

// InstallServer downloads and prepares the server engine files.
func (s *ServerService) InstallServer(id string) error {
	srv, err := s.Manager.Get(id)
	if err != nil {
		return NewNotFoundError("Server not found.")
	}
	if s.Runner.IsRunning(id) {
		return NewConflictError("Stop the server before reinstalling it.")
	}
	dir, err := s.Manager.Dir(id)
	if err != nil {
		return NewNotFoundError("Server directory not found.")
	}
	javaPath := ""
	if srv.Engine == servers.EngineForge || srv.Engine == servers.EngineNeoForge {
		jp, jErr := s.resolveServerJava(srv)
		if jErr != nil {
			return jErr
		}
		javaPath = jp
	}

	_ = s.Manager.SetState(id, servers.StateInstalling)
	emit(s.Events, EventServerState, ServerStateEvent{ServerID: id, State: string(servers.StateInstalling)})

	res, err := s.Providers.InstallServer(context.Background(), srv, dir, javaPath, func(line string) {
		emit(s.Events, EventServerLogLine, ServerLogLineEvent{ServerID: id, Level: "INFO", Message: line})
	})
	if err != nil {
		_ = s.Manager.SetState(id, servers.StateFailed)
		emit(s.Events, EventServerState, ServerStateEvent{ServerID: id, State: string(servers.StateFailed), Error: err.Error()})
		return NewUpstreamError("Server installation failed: " + err.Error())
	}
	srv.LaunchJar = res.LaunchJar
	srv.ArgsFile = res.ArgsFile
	srv.State = servers.StateStopped
	if err := s.Manager.Update(srv); err != nil {
		return NewInternalError("Unable to save installed server state.")
	}
	emit(s.Events, EventServerLogLine, ServerLogLineEvent{ServerID: id, Level: "INFO", Message: "Server installed successfully."})
	emit(s.Events, EventServerState, ServerStateEvent{ServerID: id, State: string(servers.StateStopped)})
	return nil
}

// StartServer starts a local server process.
func (s *ServerService) StartServer(id string) error {
	srv, err := s.Manager.Get(id)
	if err != nil {
		return NewNotFoundError("Server not found.")
	}
	if srv.LaunchJar == "" && srv.ArgsFile == "" {
		return NewConflictError("Server is not installed yet. Install it first.")
	}
	if !srv.Config.EULAAccepted {
		return NewValidationError("Accept the Minecraft EULA in server settings before starting.", "eula")
	}
	dir, err := s.Manager.Dir(id)
	if err != nil {
		return NewNotFoundError("Server directory not found.")
	}
	if err := servers.SyncServerFiles(dir, srv.Config); err != nil {
		return NewInternalError("Unable to write server.properties.")
	}
	javaPath, err := s.resolveServerJava(srv)
	if err != nil {
		return err
	}
	if err := s.Runner.Start(srv, dir, javaPath); err != nil {
		return NewConflictError(err.Error())
	}
	return nil
}

// StopServer gracefully stops a running local server.
func (s *ServerService) StopServer(id string) error {
	if err := s.Runner.Stop(id); err != nil {
		return NewConflictError(err.Error())
	}
	return nil
}

// SendCommand sends a console command to a running server.
func (s *ServerService) SendCommand(id, command string) error {
	if err := s.Runner.SendCommand(id, command); err != nil {
		return NewConflictError(err.Error())
	}
	return nil
}

// DeleteServer removes a stopped server from disk.
func (s *ServerService) DeleteServer(id string) error {
	if s.Runner.IsRunning(id) {
		return NewConflictError("Stop the server before deleting it.")
	}
	if err := s.Manager.Delete(id); err != nil {
		return NewNotFoundError("Server not found.")
	}
	return nil
}

// OpenServerFolder opens the server folder in the OS file manager.
func (s *ServerService) OpenServerFolder(id string) error {
	if err := servers.OpenServerFolder(s.DataRoot, id); err != nil {
		return NewNotFoundError("Unable to open the server folder.")
	}
	return nil
}

// LocalLANIP returns the local IPv4 address for LAN play.
func (s *ServerService) LocalLANIP() string {
	return servers.LocalLANIPv4()
}

// HasRunning reports whether any local server is active.
func (s *ServerService) HasRunning() bool {
	return s.Runner != nil && s.Runner.HasRunning()
}

// StopAll gracefully stops all running local servers.
func (s *ServerService) StopAll() {
	if s.Runner != nil {
		s.Runner.StopAll()
	}
}

func (s *ServerService) resolveServerJava(srv *servers.Server) (string, error) {
	required := java.RequiredJavaMajor(srv.MCVersion)
	if srv.Config.JavaPath != "" {
		if _, err := java.ValidateJavaPath(srv.Config.JavaPath, required); err != nil {
			return "", NewIncompatibleError(fmt.Sprintf("Configured Java does not meet Java %d requirement for Minecraft %s.", required, srv.MCVersion))
		}
		return srv.Config.JavaPath, nil
	}
	defaults, err := instances.LoadConfig(s.DataRoot)
	if err != nil {
		defaults = s.Defaults
	}
	if defaults.DefaultJavaPath != "" {
		if _, err := java.ValidateJavaPath(defaults.DefaultJavaPath, required); err == nil {
			return defaults.DefaultJavaPath, nil
		}
	}
	found, scanErr := launchJavaCandidates(s.DataRoot, defaults)
	if scanErr != nil {
		return "", NewIncompatibleError("Unable to scan for Java installations.")
	}
	selected, selErr := java.SelectJava(found, srv.MCVersion)
	if selErr != nil {
		return "", NewIncompatibleError(fmt.Sprintf("Java %d is required for Minecraft %s server. Download it in Settings > Java.", required, srv.MCVersion))
	}
	return selected.Path, nil
}
