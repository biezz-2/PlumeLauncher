package content

import (
	"fmt"
	"strings"
	"time"
)

// ContentKind identifies a managed content category inside an instance or server.
type ContentKind string

const (
	KindMod          ContentKind = "mod"
	KindPlugin       ContentKind = "plugin"
	KindShader       ContentKind = "shader"
	KindResourcePack ContentKind = "resourcepack"
	KindDatapack     ContentKind = "datapack"
)

// Modrinth search sort index values.
const (
	SortRelevance = "relevance"
	SortDownloads = "downloads"
	SortUpdated   = "updated"
	SortNewest    = "newest"
)

// NormalizeSort validates a Modrinth sort index and falls back to relevance.
func NormalizeSort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SortDownloads:
		return SortDownloads
	case SortUpdated:
		return SortUpdated
	case SortNewest:
		return SortNewest
	default:
		return SortRelevance
	}
}

// ShaderEngine identifies a 1-click shader & graphics engine stack.
type ShaderEngine string

const (
	EngineIris           ShaderEngine = "iris"
	EngineOculus         ShaderEngine = "oculus"
	EngineOptiFineParity ShaderEngine = "optifine-parity"
	EngineOptiFine       ShaderEngine = "optifine"
)

// ValidateKind checks whether kind is a supported content category.
func ValidateKind(kind ContentKind) error {
	switch kind {
	case KindMod, KindPlugin, KindShader, KindResourcePack, KindDatapack:
		return nil
	default:
		return fmt.Errorf("unsupported content kind: %q", kind)
	}
}

// NormalizeKind parses a user-supplied content kind string.
func NormalizeKind(raw string) (ContentKind, error) {
	k := ContentKind(strings.ToLower(strings.TrimSpace(raw)))
	if err := ValidateKind(k); err != nil {
		return "", err
	}
	return k, nil
}

// SearchOptions configures a Modrinth catalog search query.
type SearchOptions struct {
	Query     string
	Kind      ContentKind
	MCVersion string
	Loader    string
	Sort      string
	Limit     int
	Offset    int
}

// InstalledItem describes one installed mod, plugin, shader, resource pack, or datapack.
type InstalledItem struct {
	ID            string      `json:"id"`
	FileName      string      `json:"fileName"`
	DisplayName   string      `json:"displayName"`
	Kind          ContentKind `json:"kind"`
	WorldName     string      `json:"worldName,omitempty"`
	Enabled       bool        `json:"enabled"`
	SizeBytes     int64       `json:"sizeBytes"`
	ModifiedAt    time.Time   `json:"modifiedAt"`
	Source        string      `json:"source"` // "modrinth" | "local" | "optifine"
	ProjectID     string      `json:"projectId,omitempty"`
	Slug          string      `json:"slug,omitempty"`
	VersionID     string      `json:"versionId,omitempty"`
	VersionNumber string      `json:"versionNumber,omitempty"`
	SHA512        string      `json:"sha512,omitempty"`
}

// CatalogItem is a search hit returned from the Modrinth catalog.
type CatalogItem struct {
	ProjectID    string      `json:"projectId"`
	Slug         string      `json:"slug"`
	Title        string      `json:"title"`
	Description  string      `json:"description"`
	Author       string      `json:"author"`
	Downloads    int64       `json:"downloads"`
	IconURL      string      `json:"iconUrl,omitempty"`
	Kind         ContentKind `json:"kind"`
	Loaders      []string    `json:"loaders,omitempty"`
	GameVersions []string    `json:"gameVersions,omitempty"`
}

// CatalogDependency is a dependency declared by a Modrinth project version.
type CatalogDependency struct {
	ProjectID      string `json:"projectId"`
	VersionID      string `json:"versionId,omitempty"`
	DependencyType string `json:"dependencyType"` // "required" | "optional" | "incompatible"
}

// CatalogVersion describes a downloadable version of a catalog project.
type CatalogVersion struct {
	ID            string              `json:"id"`
	ProjectID     string              `json:"projectId"`
	Name          string              `json:"name"`
	VersionNumber string              `json:"versionNumber"`
	GameVersions  []string            `json:"gameVersions"`
	Loaders       []string            `json:"loaders"`
	FileName      string              `json:"fileName"`
	DownloadURL   string              `json:"downloadUrl"`
	SizeBytes     int64               `json:"sizeBytes"`
	SHA512        string              `json:"sha512,omitempty"`
	SHA1          string              `json:"sha1,omitempty"`
	Dependencies  []CatalogDependency `json:"dependencies,omitempty"`
}

// InstallResult reports items installed, skipped, and any compatibility warnings.
type InstallResult struct {
	Installed []InstalledItem `json:"installed"`
	Skipped   []string        `json:"skipped,omitempty"`
	Warnings  []string        `json:"warnings,omitempty"`
}

// ConflictReport summarizes incompatible shader/optimization mod combinations.
type ConflictReport struct {
	HasConflict bool     `json:"hasConflict"`
	Summary     string   `json:"summary,omitempty"`
	Items       []string `json:"items,omitempty"`
}

// OptiFineProfile records an installed OptiFine JAR for an instance.
type OptiFineProfile struct {
	Version           string    `json:"version"`
	MCVersion         string    `json:"mcVersion"`
	Mode              string    `json:"mode"` // "standalone" | "forge-mod"
	FileName          string    `json:"fileName"`
	LibraryPath       string    `json:"libraryPath,omitempty"`
	LaunchWrapperPath string    `json:"launchWrapperPath,omitempty"`
	MainClass         string    `json:"mainClass,omitempty"`
	TweakClass        string    `json:"tweakClass,omitempty"`
	InstalledAt       time.Time `json:"installedAt"`
}

// InstanceContentSnapshot is the complete view for one content tab in the UI.
type InstanceContentSnapshot struct {
	InstanceID    string           `json:"instanceId"`
	Kind          ContentKind      `json:"kind"`
	Items         []InstalledItem  `json:"items"`
	Worlds        []string         `json:"worlds,omitempty"`
	SelectedWorld string           `json:"selectedWorld,omitempty"`
	OptiFine      *OptiFineProfile `json:"optiFine,omitempty"`
	Conflicts     ConflictReport   `json:"conflicts"`
}

// ServerContentSnapshot is the complete view for server plugins or mods in the UI.
type ServerContentSnapshot struct {
	ServerID string          `json:"serverId"`
	Kind     ContentKind     `json:"kind"`
	Items    []InstalledItem `json:"items"`
}
