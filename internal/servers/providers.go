package servers

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"plumelauncher/internal/metadata"
	"plumelauncher/internal/security"
)

const (
	paperV3ProjectURL   = "https://fill.papermc.io/v3/projects/paper"
	purpurV2ProjectURL  = "https://api.purpurmc.org/v2/purpur"
	fabricInstallerURL  = "https://meta.fabricmc.net/v2/versions/installer"
	fabricServerBaseURL = "https://meta.fabricmc.net/v2/versions/loader"
)

// ProviderClient resolves server versions and installs server engines.
type ProviderClient struct {
	dataRoot   string
	httpClient *http.Client
	meta       *metadata.Client
}

// NewProviderClient creates a ProviderClient backed by dataRoot.
func NewProviderClient(dataRoot string) *ProviderClient {
	return &ProviderClient{
		dataRoot:   dataRoot,
		httpClient: &http.Client{Timeout: 60 * time.Second},
		meta:       metadata.NewClient(dataRoot),
	}
}

// SupportedVersions returns Minecraft versions supported by the chosen server engine, newest first.
func (p *ProviderClient) SupportedVersions(ctx context.Context, engine ServerEngine) ([]string, error) {
	switch engine {
	case EngineVanilla:
		manifest, err := p.meta.FetchManifest(ctx)
		if err != nil {
			return nil, err
		}
		versions := make([]string, 0, len(manifest.Versions))
		for _, v := range manifest.Versions {
			if v.Type == "release" {
				versions = append(versions, v.ID)
			}
		}
		return versions, nil
	case EngineFabric:
		return p.meta.SupportedLoaderVersions(ctx, "fabric")
	case EngineForge:
		return p.meta.SupportedLoaderVersions(ctx, "forge")
	case EngineNeoForge:
		return p.meta.SupportedLoaderVersions(ctx, "neoforge")
	case EnginePaper:
		return p.paperVersions(ctx)
	case EnginePurpur:
		return p.purpurVersions(ctx)
	default:
		return nil, fmt.Errorf("unsupported server engine %q", engine)
	}
}

// EngineVersions returns loader/engine versions for engines that have a secondary version selector.
func (p *ProviderClient) EngineVersions(ctx context.Context, engine ServerEngine, mcVersion string) ([]string, error) {
	switch engine {
	case EngineFabric:
		return p.meta.LoaderVersions(ctx, "fabric", mcVersion)
	case EngineForge:
		return p.meta.LoaderVersions(ctx, "forge", mcVersion)
	case EngineNeoForge:
		return p.meta.LoaderVersions(ctx, "neoforge", mcVersion)
	case EngineVanilla, EnginePaper, EnginePurpur:
		return []string{"latest"}, nil
	default:
		return nil, fmt.Errorf("unsupported server engine %q", engine)
	}
}

// InstallResult describes the installed server launch entrypoint.
type InstallResult struct {
	LaunchJar string
	ArgsFile  string
}

// InstallServer downloads and prepares the server files in serverDir.
// javaPath is required for Forge and NeoForge (--installServer).
func (p *ProviderClient) InstallServer(ctx context.Context, srv *Server, serverDir, javaPath string, onLog func(line string)) (*InstallResult, error) {
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		return nil, err
	}
	switch srv.Engine {
	case EngineVanilla:
		return p.installVanilla(ctx, srv.MCVersion, serverDir, onLog)
	case EnginePaper:
		return p.installPaper(ctx, srv.MCVersion, serverDir, onLog)
	case EnginePurpur:
		return p.installPurpur(ctx, srv.MCVersion, serverDir, onLog)
	case EngineFabric:
		return p.installFabric(ctx, srv.MCVersion, srv.EngineVersion, serverDir, onLog)
	case EngineForge:
		return p.installForgeLike(ctx, "forge", srv.MCVersion, srv.EngineVersion, serverDir, javaPath, onLog)
	case EngineNeoForge:
		return p.installForgeLike(ctx, "neoforge", srv.MCVersion, srv.EngineVersion, serverDir, javaPath, onLog)
	default:
		return nil, fmt.Errorf("unsupported server engine %q", srv.Engine)
	}
}

func (p *ProviderClient) installVanilla(ctx context.Context, mcVersion, serverDir string, onLog func(string)) (*InstallResult, error) {
	detail, err := p.meta.ResolveVersionChain(ctx, mcVersion)
	if err != nil {
		return nil, err
	}
	if detail.Downloads.Server == nil || detail.Downloads.Server.URL == "" {
		return nil, fmt.Errorf("Minecraft %s does not provide an official server download", mcVersion)
	}
	if onLog != nil {
		onLog(fmt.Sprintf("Downloading Vanilla %s server.jar...", mcVersion))
	}
	dest := filepath.Join(serverDir, "server.jar")
	if err := p.downloadVerified(ctx, detail.Downloads.Server.URL, dest, detail.Downloads.Server.SHA1, ""); err != nil {
		return nil, err
	}
	return &InstallResult{LaunchJar: "server.jar"}, nil
}

type paperV3Project struct {
	Versions map[string][]string `json:"versions"`
}

type paperV3Build struct {
	ID        int    `json:"id"`
	Channel   string `json:"channel"`
	Downloads map[string]struct {
		Name      string `json:"name"`
		URL       string `json:"url"`
		Size      int64  `json:"size"`
		Checksums struct {
			SHA256 string `json:"sha256"`
		} `json:"checksums"`
	} `json:"downloads"`
}

func (p *ProviderClient) paperVersions(ctx context.Context) ([]string, error) {
	data, err := p.fetchBytes(ctx, paperV3ProjectURL)
	if err != nil {
		return nil, err
	}
	var proj paperV3Project
	if err := json.Unmarshal(data, &proj); err != nil {
		return nil, err
	}
	var versions []string
	for _, group := range proj.Versions {
		for _, v := range group {
			if strings.Contains(v, "-rc") || strings.Contains(v, "-pre") {
				continue
			}
			versions = append(versions, v)
		}
	}
	sort.SliceStable(versions, func(i, j int) bool {
		return compareVersionStringsDesc(versions[i], versions[j])
	})
	return versions, nil
}

func (p *ProviderClient) installPaper(ctx context.Context, mcVersion, serverDir string, onLog func(string)) (*InstallResult, error) {
	buildsURL := fmt.Sprintf("%s/versions/%s/builds", paperV3ProjectURL, mcVersion)
	data, err := p.fetchBytes(ctx, buildsURL)
	if err != nil {
		return nil, fmt.Errorf("fetch Paper builds for %s: %w", mcVersion, err)
	}
	var builds []paperV3Build
	if err := json.Unmarshal(data, &builds); err != nil {
		return nil, fmt.Errorf("parse Paper builds: %w", err)
	}
	if len(builds) == 0 {
		return nil, fmt.Errorf("no Paper builds found for Minecraft %s", mcVersion)
	}
	selected := builds[0]
	for _, b := range builds {
		if strings.EqualFold(b.Channel, "STABLE") {
			selected = b
			break
		}
	}
	dl, ok := selected.Downloads["server:default"]
	if !ok || dl.URL == "" {
		return nil, fmt.Errorf("Paper build %d has no server download", selected.ID)
	}
	if onLog != nil {
		onLog(fmt.Sprintf("Downloading Paper %s build #%d (%s)...", mcVersion, selected.ID, dl.Name))
	}
	dest := filepath.Join(serverDir, "server.jar")
	if err := p.downloadVerified(ctx, dl.URL, dest, "", dl.Checksums.SHA256); err != nil {
		return nil, err
	}
	return &InstallResult{LaunchJar: "server.jar"}, nil
}

type purpurProject struct {
	Versions []string `json:"versions"`
}

func (p *ProviderClient) purpurVersions(ctx context.Context) ([]string, error) {
	data, err := p.fetchBytes(ctx, purpurV2ProjectURL)
	if err != nil {
		return nil, err
	}
	var proj purpurProject
	if err := json.Unmarshal(data, &proj); err != nil {
		return nil, err
	}
	versions := append([]string(nil), proj.Versions...)
	sort.SliceStable(versions, func(i, j int) bool {
		return compareVersionStringsDesc(versions[i], versions[j])
	})
	return versions, nil
}

func (p *ProviderClient) installPurpur(ctx context.Context, mcVersion, serverDir string, onLog func(string)) (*InstallResult, error) {
	dlURL := fmt.Sprintf("%s/%s/latest/download", purpurV2ProjectURL, mcVersion)
	if onLog != nil {
		onLog(fmt.Sprintf("Downloading Purpur %s latest server.jar...", mcVersion))
	}
	dest := filepath.Join(serverDir, "server.jar")
	if err := p.downloadVerified(ctx, dlURL, dest, "", ""); err != nil {
		return nil, err
	}
	return &InstallResult{LaunchJar: "server.jar"}, nil
}

type fabricInstallerEntry struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

func (p *ProviderClient) installFabric(ctx context.Context, mcVersion, loaderVersion, serverDir string, onLog func(string)) (*InstallResult, error) {
	if loaderVersion == "" || loaderVersion == "latest" {
		versions, err := p.meta.LoaderVersions(ctx, "fabric", mcVersion)
		if err != nil || len(versions) == 0 {
			return nil, fmt.Errorf("resolve Fabric loader version for %s: %w", mcVersion, err)
		}
		loaderVersion = versions[0]
	}
	data, err := p.fetchBytes(ctx, fabricInstallerURL)
	if err != nil {
		return nil, fmt.Errorf("fetch Fabric installer versions: %w", err)
	}
	var installers []fabricInstallerEntry
	if err := json.Unmarshal(data, &installers); err != nil || len(installers) == 0 {
		return nil, fmt.Errorf("parse Fabric installer versions: %w", err)
	}
	installerVersion := installers[0].Version
	for _, entry := range installers {
		if entry.Stable {
			installerVersion = entry.Version
			break
		}
	}
	dlURL := fmt.Sprintf("%s/%s/%s/%s/server/jar", fabricServerBaseURL, mcVersion, loaderVersion, installerVersion)
	if onLog != nil {
		onLog(fmt.Sprintf("Downloading Fabric %s (loader %s) server launcher...", mcVersion, loaderVersion))
	}
	dest := filepath.Join(serverDir, "fabric-server-launch.jar")
	if err := p.downloadVerified(ctx, dlURL, dest, "", ""); err != nil {
		return nil, err
	}
	return &InstallResult{LaunchJar: "fabric-server-launch.jar"}, nil
}

func (p *ProviderClient) installForgeLike(ctx context.Context, engine, mcVersion, loaderVersion, serverDir, javaPath string, onLog func(string)) (*InstallResult, error) {
	if javaPath == "" {
		return nil, fmt.Errorf("Java runtime is required to install %s server", engine)
	}
	if loaderVersion == "" || loaderVersion == "latest" {
		versions, err := p.meta.LoaderVersions(ctx, engine, mcVersion)
		if err != nil || len(versions) == 0 {
			return nil, fmt.Errorf("resolve %s version for %s: %w", engine, mcVersion, err)
		}
		loaderVersion = versions[0]
	}
	var installerURL string
	if engine == "forge" {
		installerURL = metadata.ForgeInstallerURL(mcVersion, loaderVersion)
	} else {
		installerURL = metadata.NeoForgeInstallerURL(mcVersion, loaderVersion)
	}
	installerFile := filepath.Join(serverDir, engine+"-installer.jar")
	if onLog != nil {
		onLog(fmt.Sprintf("Downloading %s %s installer...", engine, loaderVersion))
	}
	if err := p.downloadVerified(ctx, installerURL, installerFile, "", ""); err != nil {
		return nil, err
	}
	if onLog != nil {
		onLog(fmt.Sprintf("Running %s --installServer (this may take a minute)...", engine))
	}
	cmd := exec.CommandContext(ctx, javaPath, "-jar", installerFile, "--installServer")
	cmd.Dir = serverDir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s --installServer failed: %w: %s", engine, err, lastLines(out.String(), 8))
	}

	// Detect modern @argsFile (Forge 1.17+ / NeoForge) or legacy server JAR
	argsFile := findForgeArgsFile(serverDir)
	if argsFile != "" {
		return &InstallResult{ArgsFile: argsFile}, nil
	}
	jar := findLegacyForgeServerJar(serverDir)
	if jar != "" {
		return &InstallResult{LaunchJar: jar}, nil
	}
	return nil, fmt.Errorf("%s installer finished but no launch args file or server JAR was found", engine)
}

func findForgeArgsFile(serverDir string) string {
	target := "unix_args.txt"
	if runtime.GOOS == "windows" {
		target = "win_args.txt"
	}
	var found string
	_ = filepath.WalkDir(filepath.Join(serverDir, "libraries"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if d.Name() == target {
			if rel, relErr := filepath.Rel(serverDir, path); relErr == nil {
				found = filepath.ToSlash(rel)
				return filepath.SkipAll
			}
		}
		return nil
	})
	return found
}

func findLegacyForgeServerJar(serverDir string) string {
	entries, err := os.ReadDir(serverDir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".jar") {
			continue
		}
		if strings.Contains(name, "installer") {
			continue
		}
		if strings.HasPrefix(name, "forge-") || strings.HasPrefix(name, "neoforge-") {
			return name
		}
	}
	return ""
}

func (p *ProviderClient) fetchBytes(ctx context.Context, rawURL string) ([]byte, error) {
	if err := security.ValidateArtifactURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PlumeLauncher/1.3.1")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, rawURL)
	}
	return io.ReadAll(resp.Body)
}

func (p *ProviderClient) downloadVerified(ctx context.Context, rawURL, destPath, wantSHA1, wantSHA256 string) error {
	if err := security.ValidateArtifactURL(rawURL); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "PlumeLauncher/1.3.1")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, rawURL)
	}
	tmpPath := destPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	h1 := sha1.New()
	h256 := sha256.New()
	mw := io.MultiWriter(f, h1, h256)
	if _, err := io.Copy(mw, resp.Body); err != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if wantSHA1 != "" && !strings.EqualFold(hex.EncodeToString(h1.Sum(nil)), wantSHA1) {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("SHA-1 checksum mismatch for %s", filepath.Base(destPath))
	}
	if wantSHA256 != "" && !strings.EqualFold(hex.EncodeToString(h256.Sum(nil)), wantSHA256) {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("SHA-256 checksum mismatch for %s", filepath.Base(destPath))
	}
	return os.Rename(tmpPath, destPath)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) <= n {
		return strings.TrimSpace(s)
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

func compareVersionStringsDesc(a, b string) bool {
	ap := strings.Split(strings.SplitN(a, "-", 2)[0], ".")
	bp := strings.Split(strings.SplitN(b, "-", 2)[0], ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		ai, aErr := strconv.Atoi(ap[i])
		bi, bErr := strconv.Atoi(bp[i])
		if aErr != nil || bErr != nil {
			if ap[i] != bp[i] {
				return ap[i] > bp[i]
			}
			continue
		}
		if ai != bi {
			return ai > bi
		}
	}
	if len(ap) != len(bp) {
		return len(ap) > len(bp)
	}
	return a > b
}
