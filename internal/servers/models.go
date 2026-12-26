package servers

import "time"

// ServerEngine identifies the Minecraft server software engine.
type ServerEngine string

const (
	EngineVanilla  ServerEngine = "vanilla"
	EnginePaper    ServerEngine = "paper"
	EnginePurpur   ServerEngine = "purpur"
	EngineFabric   ServerEngine = "fabric"
	EngineForge    ServerEngine = "forge"
	EngineNeoForge ServerEngine = "neoforge"
)

// AllEngines lists all supported server engines in display order.
var AllEngines = []ServerEngine{
	EngineVanilla,
	EnginePaper,
	EnginePurpur,
	EngineFabric,
	EngineForge,
	EngineNeoForge,
}

// ParseEngine validates and converts a string to ServerEngine.
func ParseEngine(v string) (ServerEngine, bool) {
	switch ServerEngine(v) {
	case "", EngineVanilla:
		return EngineVanilla, true
	case EnginePaper:
		return EnginePaper, true
	case EnginePurpur:
		return EnginePurpur, true
	case EngineFabric:
		return EngineFabric, true
	case EngineForge:
		return EngineForge, true
	case EngineNeoForge:
		return EngineNeoForge, true
	default:
		return "", false
	}
}

// EngineLabel returns a human-readable display name for a server engine.
func EngineLabel(e ServerEngine) string {
	switch e {
	case EnginePaper:
		return "Paper"
	case EnginePurpur:
		return "Purpur"
	case EngineFabric:
		return "Fabric"
	case EngineForge:
		return "Forge"
	case EngineNeoForge:
		return "NeoForge"
	default:
		return "Vanilla"
	}
}

// NeedsEngineVersion reports whether the engine requires a separate loader/engine version.
func NeedsEngineVersion(e ServerEngine) bool {
	return e == EngineFabric || e == EngineForge || e == EngineNeoForge
}

// ServerState represents the lifecycle state of a managed Minecraft server.
type ServerState string

const (
	StateNotInstalled ServerState = "not_installed"
	StateInstalling   ServerState = "installing"
	StateStopped      ServerState = "stopped"
	StateStarting     ServerState = "starting"
	StateRunning      ServerState = "running"
	StateStopping     ServerState = "stopping"
	StateCrashed      ServerState = "crashed"
	StateFailed       ServerState = "failed"
)

// ServerConfig holds editable Minecraft server.properties and JVM settings.
type ServerConfig struct {
	Port         int    `json:"port"`
	MaxPlayers   int    `json:"maxPlayers"`
	MOTD         string `json:"motd"`
	Gamemode     string `json:"gamemode"`
	Difficulty   string `json:"difficulty"`
	OnlineMode   bool   `json:"onlineMode"`
	PvP          bool   `json:"pvp"`
	AllowFlight  bool   `json:"allowFlight"`
	ViewDistance int    `json:"viewDistance"`
	MinRamMB     int    `json:"minRamMB"`
	MaxRamMB     int    `json:"maxRamMB"`
	JavaPath     string `json:"javaPath,omitempty"`
	JVMArgs      string `json:"jvmArgs,omitempty"`
	EULAAccepted bool   `json:"eulaAccepted"`
}

// DefaultServerConfig returns sensible defaults for a new Minecraft server.
func DefaultServerConfig(name string) ServerConfig {
	motd := "A Plume Launcher Minecraft Server"
	if name != "" {
		motd = name + " — Hosted with Plume Launcher"
	}
	return ServerConfig{
		Port:         25565,
		MaxPlayers:   20,
		MOTD:         motd,
		Gamemode:     "survival",
		Difficulty:   "normal",
		OnlineMode:   true,
		PvP:          true,
		AllowFlight:  false,
		ViewDistance: 10,
		MinRamMB:     1024,
		MaxRamMB:     2048,
		EULAAccepted: false,
	}
}

// Server represents a managed local Minecraft server.
type Server struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Engine        ServerEngine `json:"engine"`
	MCVersion     string       `json:"mcVersion"`
	EngineVersion string       `json:"engineVersion,omitempty"`
	State         ServerState  `json:"state"`
	LaunchJar     string       `json:"launchJar,omitempty"`
	ArgsFile      string       `json:"argsFile,omitempty"`
	Config        ServerConfig `json:"config"`
	CreatedAt     time.Time    `json:"createdAt"`
	UpdatedAt     time.Time    `json:"updatedAt"`
}
