package metadata

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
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

	"plumelauncher/internal/security"
)

const (
	legacyFabricLoaderURL = "https://meta.legacyfabric.net/v2/versions/loader/"
	legacyFabricGameURL   = "https://meta.legacyfabric.net/v2/versions/game"
	legacyFabricMavenURL  = "https://maven.legacyfabric.net/"

	forgeMavenMetadataURL = "https://maven.minecraftforge.net/net/minecraftforge/forge/maven-metadata.xml"
	forgePromotionsURL    = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"
	forgeMavenBaseURL     = "https://maven.minecraftforge.net/"

	neoForgeVersionsURL       = "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge"
	neoForgeLegacyVersionsURL = "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/forge"
	neoForgeMavenBaseURL      = "https://maven.neoforged.net/releases/"
)

// ForgeInstallProfile represents install_profile.json inside a Forge or NeoForge installer JAR.
type ForgeInstallProfile struct {
	Spec       int                         `json:"spec"`
	Profile    string                      `json:"profile"`
	Version    string                      `json:"version"`
	Minecraft  string                      `json:"minecraft"`
	JSON       string                      `json:"json"`
	Path       string                      `json:"path"`
	Data       map[string]ForgeProfileData `json:"data"`
	Processors []ForgeProcessor            `json:"processors"`
	Libraries  []Library                   `json:"libraries"`
	// Spec 0 (legacy Forge 1.7.10–1.12.2) fields:
	Install     *ForgeLegacyInstall `json:"install,omitempty"`
	VersionInfo *VersionDetail      `json:"versionInfo,omitempty"`
}

// ForgeLegacyInstall holds legacy spec-0 Forge install metadata.
type ForgeLegacyInstall struct {
	Target    string `json:"target"`
	Path      string `json:"path"`
	FilePath  string `json:"filePath"`
	Minecraft string `json:"minecraft"`
}

// ForgeProfileData holds client and server variable values for installer processors.
type ForgeProfileData struct {
	Client string `json:"client"`
	Server string `json:"server"`
}

// ForgeProcessor describes one JVM processor step in install_profile.json.
type ForgeProcessor struct {
	Sides     []string          `json:"sides,omitempty"`
	Jar       string            `json:"jar"`
	Classpath []string          `json:"classpath"`
	Args      []string          `json:"args"`
	Outputs   map[string]string `json:"outputs,omitempty"`
}

// ResolveLegacyFabric merges Legacy Fabric launcher metadata with Mojang metadata.
func (c *Client) ResolveLegacyFabric(ctx context.Context, gameVersion, loaderVersion string) (*VersionDetail, error) {
	return c.resolveLoader(ctx, "legacyfabric", gameVersion, loaderVersion, legacyFabricLoaderURL, legacyFabricMavenURL)
}

type mavenMetadataXML struct {
	Versioning struct {
		Versions struct {
			Version []string `xml:"version"`
		} `xml:"versions"`
	} `xml:"versioning"`
}

type forgePromotions struct {
	Promos map[string]string `json:"promos"`
}

type neoForgeVersionList struct {
	Versions []string `json:"versions"`
}

// fetchForgeMavenVersions fetches and caches all Forge versions from Maven metadata XML.
func (c *Client) fetchForgeMavenVersions(ctx context.Context) ([]string, error) {
	cachePath := filepath.Join(c.cacheDir, "forge-maven-metadata.xml")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		raw, fetchErr := c.fetchText(ctx, forgeMavenMetadataURL)
		if fetchErr != nil {
			return nil, fmt.Errorf("fetch forge maven metadata: %w", fetchErr)
		}
		data = []byte(raw)
		_ = os.WriteFile(cachePath, data, 0o644)
	}
	var meta mavenMetadataXML
	if err := xml.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("parse forge maven metadata: %w", err)
	}
	return meta.Versioning.Versions.Version, nil
}

func (c *Client) fetchForgePromotions(ctx context.Context) map[string]string {
	cachePath := filepath.Join(c.cacheDir, "forge-promotions.json")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		data, err = c.fetchURL(ctx, forgePromotionsURL)
		if err != nil {
			return nil
		}
		_ = os.WriteFile(cachePath, data, 0o644)
	}
	var promos forgePromotions
	if err := json.Unmarshal(data, &promos); err != nil {
		return nil
	}
	return promos.Promos
}

// splitForgeCoordinate splits a Forge Maven version like "1.20.1-47.3.0" into ("1.20.1", "47.3.0").
func splitForgeCoordinate(raw string) (mcVersion, forgeVersion string, ok bool) {
	idx := strings.IndexByte(raw, '-')
	if idx <= 0 || idx >= len(raw)-1 {
		return "", "", false
	}
	return raw[:idx], raw[idx+1:], true
}

func (c *Client) forgeSupportedGameVersions(ctx context.Context) ([]string, error) {
	all, err := c.fetchForgeMavenVersions(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	versions := make([]string, 0, 64)
	for _, entry := range all {
		mc, _, ok := splitForgeCoordinate(entry)
		if !ok || strings.Contains(mc, "_") || strings.Contains(mc, "pre") || strings.Contains(mc, "rc") {
			continue
		}
		if _, dup := seen[mc]; !dup {
			seen[mc] = struct{}{}
			versions = append(versions, mc)
		}
	}
	sort.SliceStable(versions, func(i, j int) bool {
		return compareMCVersionsDesc(versions[i], versions[j])
	})
	return versions, nil
}

func (c *Client) forgeLoaderVersions(ctx context.Context, gameVersion string) ([]string, error) {
	if gameVersion == "" || strings.ContainsAny(gameVersion, `/\`) {
		return nil, fmt.Errorf("invalid game version %q", gameVersion)
	}
	all, err := c.fetchForgeMavenVersions(ctx)
	if err != nil {
		return nil, err
	}
	var versions []string
	seen := make(map[string]struct{})
	for _, entry := range all {
		mc, fv, ok := splitForgeCoordinate(entry)
		if !ok || mc != gameVersion {
			continue
		}
		if _, dup := seen[fv]; !dup {
			seen[fv] = struct{}{}
			versions = append(versions, fv)
		}
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("forge does not support Minecraft %s", gameVersion)
	}
	promos := c.fetchForgePromotions(ctx)
	recommended := promos[gameVersion+"-recommended"]
	latest := promos[gameVersion+"-latest"]
	sort.SliceStable(versions, func(i, j int) bool {
		a, b := versions[i], versions[j]
		if a == recommended && b != recommended {
			return true
		}
		if b == recommended && a != recommended {
			return false
		}
		if a == latest && b != latest {
			return true
		}
		if b == latest && a != latest {
			return false
		}
		return loaderVersionPreferred(a, b)
	})
	return versions, nil
}

// NeoForgeMCVersion derives the Minecraft game version from a NeoForge version string.
//   - Legacy 1.20.1: "1.20.1-47.1.106" -> "1.20.1"
//   - Pre-2026 (20.x, 21.x): "21.1.90" -> "1.21.1", "21.0.14" -> "1.21"
//   - 2026+ (26.x+): "26.4.0.15-beta" -> "26.4", "26.4.1.5-beta" -> "26.4.1"
func NeoForgeMCVersion(neoVersion string) (string, bool) {
	if strings.HasPrefix(neoVersion, "1.20.1-") {
		return "1.20.1", true
	}
	core := strings.SplitN(neoVersion, "-", 2)[0]
	parts := strings.Split(core, ".")
	if len(parts) < 3 {
		return "", false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major <= 0 {
		return "", false
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil || minor < 0 {
		return "", false
	}
	if major >= 26 {
		if len(parts) >= 4 {
			patch, pErr := strconv.Atoi(parts[2])
			if pErr != nil || patch < 0 {
				return "", false
			}
			if patch == 0 {
				return fmt.Sprintf("%d.%d", major, minor), true
			}
			return fmt.Sprintf("%d.%d.%d", major, minor, patch), true
		}
		return fmt.Sprintf("%d.%d", major, minor), true
	}
	if minor == 0 {
		return fmt.Sprintf("1.%d", major), true
	}
	return fmt.Sprintf("1.%d.%d", major, minor), true
}

func (c *Client) fetchNeoForgeVersions(ctx context.Context) (modern []string, legacy []string, err error) {
	cacheModern := filepath.Join(c.cacheDir, "neoforge-versions.json")
	data, readErr := os.ReadFile(cacheModern)
	if readErr != nil {
		data, err = c.fetchURL(ctx, neoForgeVersionsURL)
		if err != nil {
			return nil, nil, fmt.Errorf("fetch neoforge versions: %w", err)
		}
		_ = os.WriteFile(cacheModern, data, 0o644)
	}
	var list neoForgeVersionList
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, nil, fmt.Errorf("unmarshal neoforge versions: %w", err)
	}
	modern = list.Versions

	// Optional legacy 1.20.1 NeoForge versions
	cacheLegacy := filepath.Join(c.cacheDir, "neoforge-legacy-versions.json")
	legacyData, lReadErr := os.ReadFile(cacheLegacy)
	if lReadErr != nil {
		if fetched, fErr := c.fetchURL(ctx, neoForgeLegacyVersionsURL); fErr == nil {
			legacyData = fetched
			_ = os.WriteFile(cacheLegacy, fetched, 0o644)
		}
	}
	if len(legacyData) > 0 {
		var legacyList neoForgeVersionList
		if json.Unmarshal(legacyData, &legacyList) == nil {
			legacy = legacyList.Versions
		}
	}
	return modern, legacy, nil
}

func (c *Client) neoForgeSupportedGameVersions(ctx context.Context) ([]string, error) {
	modern, legacy, err := c.fetchNeoForgeVersions(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	versions := make([]string, 0, 32)
	for _, v := range modern {
		mc, ok := NeoForgeMCVersion(v)
		if !ok {
			continue
		}
		if _, dup := seen[mc]; !dup {
			seen[mc] = struct{}{}
			versions = append(versions, mc)
		}
	}
	for _, v := range legacy {
		if strings.HasPrefix(v, "1.20.1-") {
			if _, dup := seen["1.20.1"]; !dup {
				seen["1.20.1"] = struct{}{}
				versions = append(versions, "1.20.1")
			}
			break
		}
	}
	sort.SliceStable(versions, func(i, j int) bool {
		return compareMCVersionsDesc(versions[i], versions[j])
	})
	return versions, nil
}

func (c *Client) neoForgeLoaderVersions(ctx context.Context, gameVersion string) ([]string, error) {
	if gameVersion == "" || strings.ContainsAny(gameVersion, `/\`) {
		return nil, fmt.Errorf("invalid game version %q", gameVersion)
	}
	modern, legacy, err := c.fetchNeoForgeVersions(ctx)
	if err != nil {
		return nil, err
	}
	var versions []string
	seen := make(map[string]struct{})
	if gameVersion == "1.20.1" {
		for _, v := range legacy {
			if !strings.HasPrefix(v, "1.20.1-") {
				continue
			}
			if _, dup := seen[v]; !dup {
				seen[v] = struct{}{}
				versions = append(versions, v)
			}
		}
	} else {
		for _, v := range modern {
			mc, ok := NeoForgeMCVersion(v)
			if !ok || mc != gameVersion {
				continue
			}
			if _, dup := seen[v]; !dup {
				seen[v] = struct{}{}
				versions = append(versions, v)
			}
		}
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("neoforge does not support Minecraft %s", gameVersion)
	}
	sort.SliceStable(versions, func(i, j int) bool {
		return loaderVersionPreferred(versions[i], versions[j])
	})
	return versions, nil
}

// ForgeInstallerURL returns the official Forge installer JAR URL for a game and Forge version.
func ForgeInstallerURL(gameVersion, forgeVersion string) string {
	full := gameVersion + "-" + forgeVersion
	return fmt.Sprintf("%snet/minecraftforge/forge/%s/forge-%s-installer.jar", forgeMavenBaseURL, full, full)
}

// NeoForgeInstallerURL returns the official NeoForge installer JAR URL.
func NeoForgeInstallerURL(gameVersion, neoVersion string) string {
	if gameVersion == "1.20.1" || strings.HasPrefix(neoVersion, "1.20.1-") {
		full := neoVersion
		if !strings.HasPrefix(full, "1.20.1-") {
			full = "1.20.1-" + full
		}
		return fmt.Sprintf("%snet/neoforged/forge/%s/forge-%s-installer.jar", neoForgeMavenBaseURL, full, full)
	}
	return fmt.Sprintf("%snet/neoforged/neoforge/%s/neoforge-%s-installer.jar", neoForgeMavenBaseURL, neoVersion, neoVersion)
}

// InstallerCachePath returns the local path for a cached Forge/NeoForge installer JAR.
func (c *Client) InstallerCachePath(loader, gameVersion, loaderVersion string) string {
	safe := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(loader + "-" + gameVersion + "-" + loaderVersion)
	return filepath.Join(c.cacheDir, safe+"-installer.jar")
}

// ResolveForge downloads/caches the Forge installer JAR, extracts its version metadata,
// and merges it with the base Mojang VersionDetail.
func (c *Client) ResolveForge(ctx context.Context, gameVersion, loaderVersion string) (*VersionDetail, error) {
	if loaderVersion == "" {
		versions, err := c.forgeLoaderVersions(ctx, gameVersion)
		if err != nil {
			return nil, err
		}
		loaderVersion = versions[0]
	}
	installerURL := ForgeInstallerURL(gameVersion, loaderVersion)
	return c.resolveInstallerLoader(ctx, "forge", gameVersion, loaderVersion, installerURL, forgeMavenBaseURL)
}

// ResolveNeoForge downloads/caches the NeoForge installer JAR, extracts its version metadata,
// and merges it with the base Mojang VersionDetail.
func (c *Client) ResolveNeoForge(ctx context.Context, gameVersion, loaderVersion string) (*VersionDetail, error) {
	if loaderVersion == "" {
		versions, err := c.neoForgeLoaderVersions(ctx, gameVersion)
		if err != nil {
			return nil, err
		}
		loaderVersion = versions[0]
	}
	installerURL := NeoForgeInstallerURL(gameVersion, loaderVersion)
	return c.resolveInstallerLoader(ctx, "neoforge", gameVersion, loaderVersion, installerURL, neoForgeMavenBaseURL)
}

func (c *Client) resolveInstallerLoader(ctx context.Context, loader, gameVersion, loaderVersion, installerURL, defaultMaven string) (*VersionDetail, error) {
	if err := security.ValidateArtifactURL(installerURL); err != nil {
		return nil, fmt.Errorf("validate %s installer URL: %w", loader, err)
	}
	installerPath := c.InstallerCachePath(loader, gameVersion, loaderVersion)
	if _, err := os.Stat(installerPath); err != nil {
		if err := c.downloadBinary(ctx, installerURL, installerPath); err != nil {
			return nil, fmt.Errorf("download %s installer: %w", loader, err)
		}
	}
	detail, profile, err := parseInstallerJAR(installerPath, defaultMaven)
	if err != nil {
		return nil, fmt.Errorf("parse %s installer: %w", loader, err)
	}
	if detail.Jar == "" {
		detail.Jar = gameVersion
	}
	base, err := c.ResolveVersionChain(ctx, gameVersion)
	if err != nil {
		return nil, err
	}
	// Keep installer processor libraries separate from runtime Libraries:
	// ResolvePlan downloads both so RunClientProcessors can execute, while
	// buildClasspath only puts runtime Libraries on the game classpath/module path.
	merged := MergeVersions(detail, base)
	if profile != nil && len(profile.Libraries) > 0 {
		seen := make(map[string]struct{}, len(merged.Libraries)+len(profile.Libraries))
		for _, existing := range merged.Libraries {
			if existing.Name != "" {
				seen[existing.Name] = struct{}{}
			}
		}
		for _, lib := range profile.Libraries {
			normalizeLibraryURL(&lib, defaultMaven)
			if lib.Downloads != nil && lib.Downloads.Artifact.URL != "" {
				if _, exists := seen[lib.Name]; !exists {
					seen[lib.Name] = struct{}{}
					merged.ProcessorLibraries = append(merged.ProcessorLibraries, lib)
				}
			}
		}
	}
	// If spec-0 legacy Forge embeds the universal JAR inside the installer, extract it directly into libraries/.
	if profile != nil && profile.Install != nil && profile.Install.FilePath != "" && profile.Install.Path != "" {
		_ = extractEmbeddedLegacyJar(installerPath, profile.Install.FilePath, filepath.Join(c.dataRoot, ResolveLibraryDir(), ResolveMavenPath(profile.Install.Path)))
	}
	return merged, nil
}

func parseInstallerJAR(installerPath, defaultMaven string) (*VersionDetail, *ForgeInstallProfile, error) {
	zr, err := zip.OpenReader(installerPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open installer zip: %w", err)
	}
	defer zr.Close()

	var profileData, versionData []byte
	for _, f := range zr.File {
		switch strings.TrimPrefix(f.Name, "/") {
		case "install_profile.json":
			profileData, err = readZipFile(f)
			if err != nil {
				return nil, nil, err
			}
		case "version.json":
			versionData, err = readZipFile(f)
			if err != nil {
				return nil, nil, err
			}
		}
	}

	var profile *ForgeInstallProfile
	if len(profileData) > 0 {
		var p ForgeInstallProfile
		if err := json.Unmarshal(profileData, &p); err != nil {
			return nil, nil, fmt.Errorf("unmarshal install_profile.json: %w", err)
		}
		profile = &p
	}

	var detail VersionDetail
	if len(versionData) > 0 {
		if err := json.Unmarshal(versionData, &detail); err != nil {
			return nil, nil, fmt.Errorf("unmarshal version.json: %w", err)
		}
	} else if profile != nil && profile.VersionInfo != nil {
		// Legacy spec-0 Forge
		detail = *profile.VersionInfo
	} else {
		return nil, nil, fmt.Errorf("installer jar missing version.json and versionInfo")
	}

	for i := range detail.Libraries {
		normalizeLibraryURL(&detail.Libraries[i], defaultMaven)
	}
	return &detail, profile, nil
}

func normalizeLibraryURL(lib *Library, defaultMaven string) {
	relPath := ResolveMavenPath(lib.Name)
	if relPath == "" {
		return
	}
	if lib.Downloads == nil {
		base := lib.URL
		if base == "" {
			base = defaultMaven
		}
		lib.Downloads = &LibraryDownloads{
			Artifact: DownloadInfo{
				Path: relPath,
				URL:  strings.TrimRight(base, "/") + "/" + relPath,
			},
		}
		return
	}
	if lib.Downloads.Artifact.Path == "" {
		lib.Downloads.Artifact.Path = relPath
	}
	// Note: Modern Forge/NeoForge intentionally leave artifact URL empty for processor-generated JARs
	// (e.g., net.minecraftforge:forge:...:client). Only fill URL when lib.URL is explicitly set.
	if lib.Downloads.Artifact.URL == "" && lib.URL != "" {
		lib.Downloads.Artifact.URL = strings.TrimRight(lib.URL, "/") + "/" + lib.Downloads.Artifact.Path
	}
}

func extractEmbeddedLegacyJar(installerPath, entryName, destPath string) error {
	if _, err := os.Stat(destPath); err == nil {
		return nil
	}
	zr, err := zip.OpenReader(installerPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == entryName || strings.TrimPrefix(f.Name, "/") == strings.TrimPrefix(entryName, "/") {
			data, err := readZipFile(f)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return err
			}
			return os.WriteFile(destPath, data, 0o644)
		}
	}
	return fmt.Errorf("embedded jar %q not found in installer", entryName)
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func (c *Client) downloadBinary(ctx context.Context, rawURL, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, rawURL)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	tmpPath := destPath + ".part"
	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		out.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, destPath)
}

// RunClientProcessors executes Forge/NeoForge install_profile.json client processors
// using the specified Java executable. Processors whose declared outputs already match
// their expected SHA-1 are skipped automatically.
func (c *Client) RunClientProcessors(ctx context.Context, loader, gameVersion, loaderVersion, javaPath string) error {
	if loader != "forge" && loader != "neoforge" {
		return nil
	}
	installerPath := c.InstallerCachePath(loader, gameVersion, loaderVersion)
	_, profile, err := parseInstallerJAR(installerPath, "")
	if err != nil {
		return fmt.Errorf("load %s install profile: %w", loader, err)
	}
	if profile == nil || len(profile.Processors) == 0 {
		return nil
	}
	if javaPath == "" {
		return fmt.Errorf("java executable required to run %s processors", loader)
	}

	libRoot := filepath.Join(c.dataRoot, ResolveLibraryDir())
	mcJar := filepath.Join(c.dataRoot, "versions", gameVersion, gameVersion+".jar")
	extractDir, err := os.MkdirTemp("", "plume-forge-proc-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(extractDir)

	// Extract embedded maven/ entries (if any) into libraries/ and /data/ entries into extractDir
	if err := extractInstallerResources(installerPath, libRoot, extractDir); err != nil {
		return fmt.Errorf("extract installer resources: %w", err)
	}

	// Build variable map for client side
	vars := map[string]string{
		"SIDE":          "client",
		"MINECRAFT_JAR": mcJar,
		"ROOT":          c.dataRoot,
		"INSTALLER":     installerPath,
		"LIBRARY_DIR":   libRoot,
	}
	for k, v := range profile.Data {
		raw := v.Client
		if raw == "" {
			continue
		}
		vars[k] = resolveProcessorToken(raw, libRoot, extractDir)
	}

	sep := ":"
	if runtime.GOOS == "windows" {
		sep = ";"
	}

	for idx, proc := range profile.Processors {
		if !processorMatchesSide(proc.Sides, "client") {
			continue
		}
		if len(proc.Outputs) > 0 && processorOutputsValid(proc.Outputs, vars, libRoot, extractDir) {
			continue
		}

		jarPath := filepath.Join(libRoot, ResolveMavenPath(proc.Jar))
		mainClass, err := readJarMainClass(jarPath)
		if err != nil {
			return fmt.Errorf("processor %d (%s) main class: %w", idx, proc.Jar, err)
		}
		cp := []string{jarPath}
		for _, cpCoord := range proc.Classpath {
			if p := ResolveMavenPath(cpCoord); p != "" {
				cp = append(cp, filepath.Join(libRoot, p))
			}
		}

		args := make([]string, 0, len(proc.Args)+3)
		args = append(args, "-cp", strings.Join(cp, sep), mainClass)
		for _, a := range proc.Args {
			args = append(args, expandProcessorArg(a, vars, libRoot, extractDir))
		}

		cmd := exec.CommandContext(ctx, javaPath, args...)
		cmd.Dir = c.dataRoot
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("processor %d (%s) failed: %w: %s", idx, proc.Jar, err, strings.TrimSpace(stderr.String()))
		}
	}
	return nil
}

func processorMatchesSide(sides []string, target string) bool {
	if len(sides) == 0 {
		return true
	}
	for _, s := range sides {
		if s == target {
			return true
		}
	}
	return false
}

func resolveProcessorToken(raw, libRoot, extractDir string) string {
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		coord := raw[1 : len(raw)-1]
		if rel := ResolveMavenPath(coord); rel != "" {
			return filepath.Join(libRoot, rel)
		}
	}
	if strings.HasPrefix(raw, "'") && strings.HasSuffix(raw, "'") && len(raw) >= 2 {
		return raw[1 : len(raw)-1]
	}
	if strings.HasPrefix(raw, "/") {
		return filepath.Join(extractDir, filepath.FromSlash(strings.TrimPrefix(raw, "/")))
	}
	return raw
}

func expandProcessorArg(arg string, vars map[string]string, libRoot, extractDir string) string {
	if strings.HasPrefix(arg, "[") && strings.HasSuffix(arg, "]") {
		return resolveProcessorToken(arg, libRoot, extractDir)
	}
	if strings.HasPrefix(arg, "{") && strings.HasSuffix(arg, "}") {
		key := arg[1 : len(arg)-1]
		if val, ok := vars[key]; ok {
			return val
		}
	}
	out := arg
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}

func processorOutputsValid(outputs map[string]string, vars map[string]string, libRoot, extractDir string) bool {
	for rawPath, rawHash := range outputs {
		targetPath := expandProcessorArg(rawPath, vars, libRoot, extractDir)
		expectedHash := strings.Trim(expandProcessorArg(rawHash, vars, libRoot, extractDir), "'\"")
		if expectedHash == "" {
			if _, err := os.Stat(targetPath); err != nil {
				return false
			}
			continue
		}
		f, err := os.Open(targetPath)
		if err != nil {
			return false
		}
		h := sha1.New()
		_, copyErr := io.Copy(h, f)
		f.Close()
		if copyErr != nil {
			return false
		}
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expectedHash) {
			return false
		}
	}
	return true
}

func extractInstallerResources(installerPath, libRoot, extractDir string) error {
	zr, err := zip.OpenReader(installerPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(filepath.ToSlash(f.Name), "/")
		var dest string
		switch {
		case strings.HasPrefix(clean, "maven/"):
			rel := strings.TrimPrefix(clean, "maven/")
			if err := ValidatePath(rel); err != nil {
				continue
			}
			dest = filepath.Join(libRoot, filepath.FromSlash(rel))
			if _, err := os.Stat(dest); err == nil {
				continue
			}
		case strings.HasPrefix(clean, "data/"):
			if err := ValidatePath(clean); err != nil {
				continue
			}
			dest = filepath.Join(extractDir, filepath.FromSlash(clean))
		default:
			continue
		}
		data, err := readZipFile(f)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func readJarMainClass(jarPath string) (string, error) {
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "META-INF/MANIFEST.MF") {
			data, err := readZipFile(f)
			if err != nil {
				return "", err
			}
			for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
				if strings.HasPrefix(line, "Main-Class:") {
					return strings.TrimSpace(strings.TrimPrefix(line, "Main-Class:")), nil
				}
			}
		}
	}
	return "", fmt.Errorf("Main-Class not found in %s", jarPath)
}

// compareMCVersionsDesc sorts Minecraft versions descending (e.g. 26.4.1 > 26.1 > 1.21.11 > 1.20.1).
func compareMCVersionsDesc(a, b string) bool {
	ap := strings.Split(a, ".")
	bp := strings.Split(b, ".")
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
