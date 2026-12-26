package content

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"plumelauncher/internal/instances"
	"plumelauncher/internal/security"
	"plumelauncher/internal/servers"
)

const (
	disabledSuffix       = ".disabled"
	manifestFileName     = "content-manifest.json"
	defaultOptiFineSlug  = "optifine"
)

type contentManifest struct {
	Entries map[string]manifestEntry `json:"entries"`
}

type manifestEntry struct {
	Kind          ContentKind `json:"kind"`
	WorldName     string      `json:"worldName,omitempty"`
	FileName      string      `json:"fileName"`
	DisplayName   string      `json:"displayName"`
	Source        string      `json:"source"`
	ProjectID     string      `json:"projectId,omitempty"`
	Slug          string      `json:"slug,omitempty"`
	VersionID     string      `json:"versionId,omitempty"`
	VersionNumber string      `json:"versionNumber,omitempty"`
	SHA512        string      `json:"sha512,omitempty"`
}

// Manager coordinates mods, shaders, resource packs, datapacks, and OptiFine
// per Minecraft instance.
type Manager struct {
	DataRoot  string
	Instances *instances.Manager
	Servers   *servers.Manager
	Modrinth  *ModrinthClient
}

// NewManager creates a content manager backed by the given instance manager.
func NewManager(dataRoot string, instMgr *instances.Manager) *Manager {
	return &Manager{
		DataRoot:  dataRoot,
		Instances: instMgr,
		Modrinth:  NewModrinthClient(),
	}
}

func (m *Manager) modrinth() *ModrinthClient {
	if m.Modrinth != nil {
		return m.Modrinth
	}
	return NewModrinthClient()
}

// ContentDir resolves the isolated directory inside an instance for the given
// content kind (and world name for datapacks).
func ContentDir(instanceDir string, kind ContentKind, worldName string) (string, error) {
	if err := ValidateKind(kind); err != nil {
		return "", err
	}
	gameDir := filepath.Join(instanceDir, ".minecraft")
	switch kind {
	case KindMod:
		return filepath.Join(gameDir, "mods"), nil
	case KindShader:
		return filepath.Join(gameDir, "shaderpacks"), nil
	case KindResourcePack:
		return filepath.Join(gameDir, "resourcepacks"), nil
	case KindDatapack:
		if strings.TrimSpace(worldName) == "" {
			return "", fmt.Errorf("select a world to manage datapacks")
		}
		savesDir := filepath.Join(gameDir, "saves")
		worldDir, err := security.ResolveUnderRoot(savesDir, worldName)
		if err != nil {
			return "", fmt.Errorf("invalid world name: %w", err)
		}
		return filepath.Join(worldDir, "datapacks"), nil
	default:
		return "", fmt.Errorf("unsupported content kind: %q", kind)
	}
}

// ListWorlds returns the saved world folder names inside an instance.
func (m *Manager) ListWorlds(instanceID string) ([]string, error) {
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return nil, err
	}
	savesDir := filepath.Join(instanceDir, ".minecraft", "saves")
	entries, err := os.ReadDir(savesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	worlds := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			worlds = append(worlds, entry.Name())
		}
	}
	slices.Sort(worlds)
	return worlds, nil
}

// List returns installed content items, worlds (for datapacks), OptiFine
// profile, and conflict diagnostics for one instance and content kind.
func (m *Manager) List(instanceID string, kind ContentKind, worldName string) (InstanceContentSnapshot, error) {
	if err := ValidateKind(kind); err != nil {
		return InstanceContentSnapshot{}, err
	}
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return InstanceContentSnapshot{}, err
	}

	snap := InstanceContentSnapshot{
		InstanceID: instanceID,
		Kind:       kind,
		Items:      []InstalledItem{},
	}

	optiFine, _ := LoadOptiFineProfile(instanceDir)
	snap.OptiFine = optiFine

	if kind == KindDatapack {
		worlds, _ := m.ListWorlds(instanceID)
		snap.Worlds = worlds
		if worldName == "" && len(worlds) > 0 {
			worldName = worlds[0]
		}
		snap.SelectedWorld = worldName
		if worldName == "" {
			return snap, nil
		}
	}

	dir, err := ContentDir(instanceDir, kind, worldName)
	if err != nil {
		return snap, err
	}

	manifest := loadManifest(instanceDir)
	items, err := scanContentDir(dir, kind, worldName, manifest)
	if err != nil {
		return snap, err
	}
	snap.Items = items

	// Conflict detection checks installed mods + OptiFine profile.
	if kind == KindMod || kind == KindShader {
		modItems := items
		if kind != KindMod {
			if modDir, mErr := ContentDir(instanceDir, KindMod, ""); mErr == nil {
				modItems, _ = scanContentDir(modDir, KindMod, "", manifest)
			}
		}
		snap.Conflicts = DetectConflicts(modItems, optiFine)
	}

	return snap, nil
}

func scanContentDir(dir string, kind ContentKind, worldName string, manifest contentManifest) ([]InstalledItem, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []InstalledItem{}, nil
		}
		return nil, err
	}

	items := make([]InstalledItem, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".part") {
			continue
		}
		if entry.IsDir() && kind != KindResourcePack && kind != KindDatapack {
			continue
		}

		enabled := true
		baseName := name
		if strings.HasSuffix(name, disabledSuffix) {
			enabled = false
			baseName = strings.TrimSuffix(name, disabledSuffix)
		}
		if !entry.IsDir() && !isAllowedExtension(kind, baseName) {
			continue
		}

		info, statErr := entry.Info()
		var size int64
		var modTime time.Time
		if statErr == nil {
			size = info.Size()
			modTime = info.ModTime()
		}

		item := InstalledItem{
			ID:          manifestKey(kind, worldName, baseName),
			FileName:    name,
			DisplayName: humanizeFileName(baseName),
			Kind:        kind,
			WorldName:   worldName,
			Enabled:     enabled,
			SizeBytes:   size,
			ModifiedAt:  modTime,
			Source:      "local",
		}
		if meta, ok := manifest.Entries[item.ID]; ok {
			if meta.DisplayName != "" {
				item.DisplayName = meta.DisplayName
			}
			if meta.Source != "" {
				item.Source = meta.Source
			}
			item.ProjectID = meta.ProjectID
			item.Slug = meta.Slug
			item.VersionID = meta.VersionID
			item.VersionNumber = meta.VersionNumber
			item.SHA512 = meta.SHA512
		}
		items = append(items, item)
	}

	slices.SortFunc(items, func(a, b InstalledItem) int {
		return strings.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName))
	})
	return items, nil
}

// Toggle enables or disables an installed content file by renaming with .disabled.
func (m *Manager) Toggle(instanceID string, kind ContentKind, worldName, fileName string, enable bool) (InstalledItem, error) {
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return InstalledItem{}, err
	}
	dir, err := ContentDir(instanceDir, kind, worldName)
	if err != nil {
		return InstalledItem{}, err
	}
	srcPath, err := security.ResolveUnderRoot(dir, fileName)
	if err != nil {
		return InstalledItem{}, err
	}
	if _, err := os.Stat(srcPath); err != nil {
		return InstalledItem{}, fmt.Errorf("content file not found: %w", err)
	}

	baseName := strings.TrimSuffix(fileName, disabledSuffix)
	targetName := baseName
	if !enable {
		targetName = baseName + disabledSuffix
	}
	dstPath, err := security.ResolveUnderRoot(dir, targetName)
	if err != nil {
		return InstalledItem{}, err
	}
	if srcPath != dstPath {
		if err := os.Rename(srcPath, dstPath); err != nil {
			return InstalledItem{}, err
		}
	}

	info, _ := os.Stat(dstPath)
	var size int64
	var modTime time.Time
	if info != nil {
		size = info.Size()
		modTime = info.ModTime()
	}
	item := InstalledItem{
		ID:          manifestKey(kind, worldName, baseName),
		FileName:    targetName,
		DisplayName: humanizeFileName(baseName),
		Kind:        kind,
		WorldName:   worldName,
		Enabled:     enable,
		SizeBytes:   size,
		ModifiedAt:  modTime,
		Source:      "local",
	}
	manifest := loadManifest(instanceDir)
	if meta, ok := manifest.Entries[item.ID]; ok {
		if meta.DisplayName != "" {
			item.DisplayName = meta.DisplayName
		}
		item.Source = meta.Source
		item.ProjectID = meta.ProjectID
		item.Slug = meta.Slug
		item.VersionID = meta.VersionID
		item.VersionNumber = meta.VersionNumber
		item.SHA512 = meta.SHA512
	}
	return item, nil
}

// Delete removes an installed content file (or unpacked pack folder) and its metadata.
func (m *Manager) Delete(instanceID string, kind ContentKind, worldName, fileName string) error {
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return err
	}
	dir, err := ContentDir(instanceDir, kind, worldName)
	if err != nil {
		return err
	}
	targetPath, err := security.ResolveUnderRoot(dir, fileName)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(targetPath); err != nil {
		return err
	}

	baseName := strings.TrimSuffix(fileName, disabledSuffix)
	manifest := loadManifest(instanceDir)
	delete(manifest.Entries, manifestKey(kind, worldName, baseName))
	_ = saveManifest(instanceDir, manifest)
	return nil
}

// ImportLocal copies a local .jar or .zip file into the instance's content directory.
func (m *Manager) ImportLocal(instanceID string, kind ContentKind, worldName, sourcePath string) (InstalledItem, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return InstalledItem{}, fmt.Errorf("source file path is required")
	}
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return InstalledItem{}, err
	}
	dir, err := ContentDir(instanceDir, kind, worldName)
	if err != nil {
		return InstalledItem{}, err
	}
	fileName := sanitizeFileName(filepath.Base(sourcePath))
	if !isAllowedExtension(kind, fileName) {
		return InstalledItem{}, fmt.Errorf("file %q is not a supported %s format", fileName, kind)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return InstalledItem{}, err
	}
	destPath, err := security.ResolveUnderRoot(dir, fileName)
	if err != nil {
		return InstalledItem{}, err
	}
	if err := copyFileAtomic(sourcePath, destPath); err != nil {
		return InstalledItem{}, err
	}

	info, _ := os.Stat(destPath)
	var size int64
	var modTime time.Time
	if info != nil {
		size = info.Size()
		modTime = info.ModTime()
	}

	item := InstalledItem{
		ID:          manifestKey(kind, worldName, fileName),
		FileName:    fileName,
		DisplayName: humanizeFileName(fileName),
		Kind:        kind,
		WorldName:   worldName,
		Enabled:     true,
		SizeBytes:   size,
		ModifiedAt:  modTime,
		Source:      "local",
	}

	manifest := loadManifest(instanceDir)
	manifest.Entries[item.ID] = manifestEntry{
		Kind:        kind,
		WorldName:   worldName,
		FileName:    fileName,
		DisplayName: item.DisplayName,
		Source:      "local",
	}
	_ = saveManifest(instanceDir, manifest)
	return item, nil
}

// Search queries Modrinth scoped to the instance's MCVersion and Loader.
func (m *Manager) Search(ctx context.Context, instanceID string, kind ContentKind, query string, limit int) ([]CatalogItem, error) {
	return m.SearchWithSort(ctx, instanceID, kind, query, SortRelevance, limit)
}

// SearchWithSort queries Modrinth scoped to the instance's MCVersion and Loader with explicit sort order.
func (m *Manager) SearchWithSort(ctx context.Context, instanceID string, kind ContentKind, query, sort string, limit int) ([]CatalogItem, error) {
	inst, err := m.Instances.Get(instanceID)
	if err != nil {
		return nil, err
	}
	return m.modrinth().SearchWithOptions(ctx, SearchOptions{
		Query:     query,
		Kind:      kind,
		MCVersion: inst.MCVersion,
		Loader:    string(inst.Loader),
		Sort:      sort,
		Limit:     limit,
	})
}

// ListInstanceVersions fetches compatible Modrinth versions for an instance and project.
func (m *Manager) ListInstanceVersions(ctx context.Context, instanceID string, kind ContentKind, projectIDOrSlug string) ([]CatalogVersion, error) {
	inst, err := m.Instances.Get(instanceID)
	if err != nil {
		return nil, err
	}
	return m.modrinth().ProjectVersions(ctx, projectIDOrSlug, kind, inst.MCVersion, string(inst.Loader))
}

// InstallFromModrinth downloads and installs a Modrinth project (plus required
// dependencies for mods) into the target instance.
func (m *Manager) InstallFromModrinth(ctx context.Context, instanceID string, kind ContentKind, worldName, projectIDOrSlug, versionID string) (InstallResult, error) {
	inst, err := m.Instances.Get(instanceID)
	if err != nil {
		return InstallResult{}, err
	}
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return InstallResult{}, err
	}
	if kind == KindMod && inst.Loader == instances.LoaderVanilla {
		return InstallResult{}, fmt.Errorf("mods require Fabric, Quilt, Forge, or NeoForge (this instance uses Vanilla)")
	}
	dir, err := ContentDir(instanceDir, kind, worldName)
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return InstallResult{}, err
	}

	client := m.modrinth()
	var root *CatalogVersion
	if versionID != "" {
		root, err = client.GetVersion(ctx, versionID)
		if err != nil {
			return InstallResult{}, err
		}
	} else {
		versions, vErr := client.ProjectVersions(ctx, projectIDOrSlug, kind, inst.MCVersion, string(inst.Loader))
		if vErr != nil {
			return InstallResult{}, vErr
		}
		if len(versions) == 0 {
			return InstallResult{}, fmt.Errorf("no compatible %s version found for Minecraft %s (%s)", projectIDOrSlug, inst.MCVersion, inst.Loader)
		}
		v := versions[0]
		root = &v
	}

	chain, err := client.ResolveDependencies(ctx, *root, kind, inst.MCVersion, string(inst.Loader))
	if err != nil {
		return InstallResult{}, err
	}

	manifest := loadManifest(instanceDir)
	var result InstallResult
	for idx, ver := range chain {
		safeName := sanitizeFileName(ver.FileName)
		destPath, rErr := security.ResolveUnderRoot(dir, safeName)
		if rErr != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("skipped unsafe filename %q", ver.FileName))
			continue
		}
		if _, statErr := os.Stat(destPath); statErr == nil {
			result.Skipped = append(result.Skipped, safeName)
			continue
		}
		if idx > 0 {
			if existing, ok := installedProjectFile(dir, kind, worldName, manifest, ver.ProjectID); ok {
				result.Skipped = append(result.Skipped, existing)
				continue
			}
		}

		written, sha512Hex, dlErr := client.DownloadToFile(ctx, ver.DownloadURL, destPath, ver.SHA512, ver.SHA1)
		if dlErr != nil {
			return result, fmt.Errorf("download %s: %w", safeName, dlErr)
		}

		displayName := ver.Name
		if displayName == "" {
			displayName = humanizeFileName(safeName)
		}
		itemSlug := ""
		if idx == 0 {
			itemSlug = projectIDOrSlug
		}
		item := InstalledItem{
			ID:            manifestKey(kind, worldName, safeName),
			FileName:      safeName,
			DisplayName:   displayName,
			Kind:          kind,
			WorldName:     worldName,
			Enabled:       true,
			SizeBytes:     written,
			ModifiedAt:    time.Now(),
			Source:        "modrinth",
			ProjectID:     ver.ProjectID,
			Slug:          itemSlug,
			VersionID:     ver.ID,
			VersionNumber: ver.VersionNumber,
			SHA512:        sha512Hex,
		}
		manifest.Entries[item.ID] = manifestEntry{
			Kind:          kind,
			WorldName:     worldName,
			FileName:      safeName,
			DisplayName:   displayName,
			Source:        "modrinth",
			ProjectID:     ver.ProjectID,
			Slug:          itemSlug,
			VersionID:     ver.ID,
			VersionNumber: ver.VersionNumber,
			SHA512:        sha512Hex,
		}
		result.Installed = append(result.Installed, item)
	}
	_ = saveManifest(instanceDir, manifest)

	if kind == KindMod {
		optiFine, _ := LoadOptiFineProfile(instanceDir)
		allMods, _ := scanContentDir(dir, KindMod, "", manifest)
		if report := DetectConflicts(allMods, optiFine); report.HasConflict {
			result.Warnings = append(result.Warnings, report.Summary)
		}
	}
	return result, nil
}

// InstallShaderStack installs a curated shader + optimization engine stack
// (Iris+Sodium, Oculus+Embeddium, or OptiFine Parity) in one action.
func (m *Manager) InstallShaderStack(ctx context.Context, instanceID string, engine ShaderEngine) (InstallResult, error) {
	inst, err := m.Instances.Get(instanceID)
	if err != nil {
		return InstallResult{}, err
	}
	loader := strings.ToLower(string(inst.Loader))

	var slugs []string
	switch engine {
	case EngineIris:
		if loader != "fabric" && loader != "quilt" && loader != "neoforge" {
			return InstallResult{}, fmt.Errorf("Iris + Sodium requires Fabric, Quilt, or NeoForge (current loader: %s)", inst.Loader)
		}
		slugs = []string{"sodium", "iris"}
		if (loader == "fabric" || loader == "quilt") && mcVersionLessThan(inst.MCVersion, 1, 21, 1) {
			slugs = append(slugs, "indium")
		}
	case EngineOculus:
		if loader != "forge" {
			return InstallResult{}, fmt.Errorf("Oculus + Embeddium requires Forge (current loader: %s)", inst.Loader)
		}
		slugs = []string{"embeddium", "oculus"}
	case EngineOptiFineParity:
		if loader != "fabric" && loader != "quilt" {
			return InstallResult{}, fmt.Errorf("OptiFine Parity pack requires Fabric or Quilt (current loader: %s)", inst.Loader)
		}
		slugs = []string{"sodium", "iris", "continuity", "entity-model-features", "entitytexturefeatures", "lambdynamiclights", "zoomify"}
	default:
		return InstallResult{}, fmt.Errorf("unsupported shader engine: %q", engine)
	}

	var combined InstallResult
	for _, slug := range slugs {
		res, err := m.InstallFromModrinth(ctx, instanceID, KindMod, "", slug, "")
		if err != nil {
			// Core engine mods (sodium/iris/embeddium/oculus) fail fast; optional parity extras warn.
			if slug == "sodium" || slug == "iris" || slug == "embeddium" || slug == "oculus" {
				return combined, err
			}
			combined.Warnings = append(combined.Warnings, fmt.Sprintf("%s skipped: %v", slug, err))
			continue
		}
		combined.Installed = append(combined.Installed, res.Installed...)
		combined.Skipped = append(combined.Skipped, res.Skipped...)
		combined.Warnings = append(combined.Warnings, res.Warnings...)
	}
	return combined, nil
}

// InstallOptiFine installs a user-provided OptiFine JAR onto an instance.
func (m *Manager) InstallOptiFine(instanceID, jarPath string) (*OptiFineProfile, error) {
	inst, err := m.Instances.Get(instanceID)
	if err != nil {
		return nil, err
	}
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return nil, err
	}
	return InstallOptiFineJar(m.DataRoot, instanceDir, inst.MCVersion, string(inst.Loader), jarPath)
}

// RemoveOptiFine removes the OptiFine integration from an instance.
func (m *Manager) RemoveOptiFine(instanceID string) error {
	instanceDir, err := m.Instances.Dir(instanceID)
	if err != nil {
		return err
	}
	return RemoveOptiFine(instanceDir)
}

// DetectConflicts checks for known incompatible shader/optimization stacks
// (e.g. OptiFine alongside Sodium/Iris/Embeddium/Oculus).
func DetectConflicts(mods []InstalledItem, optifine *OptiFineProfile) ConflictReport {
	hasOptiFine := optifine != nil
	var hasSodium, hasIris, hasEmbeddium, hasOculus bool
	var offending []string

	for _, mod := range mods {
		if !mod.Enabled {
			continue
		}
		token := strings.ToLower(mod.FileName + " " + mod.Slug + " " + mod.DisplayName)
		switch {
		case strings.Contains(token, defaultOptiFineSlug):
			hasOptiFine = true
			offending = append(offending, mod.FileName)
		case strings.Contains(token, "iris"):
			hasIris = true
			offending = append(offending, mod.FileName)
		case strings.Contains(token, "sodium"):
			hasSodium = true
			offending = append(offending, mod.FileName)
		case strings.Contains(token, "oculus"):
			hasOculus = true
			offending = append(offending, mod.FileName)
		case strings.Contains(token, "embeddium") || strings.Contains(token, "rubidium"):
			hasEmbeddium = true
			offending = append(offending, mod.FileName)
		}
	}

	if hasOptiFine && (hasSodium || hasIris || hasEmbeddium || hasOculus) {
		return ConflictReport{
			HasConflict: true,
			Summary:     "OptiFine conflicts with Sodium/Iris/Embeddium/Oculus. Disable or remove OptiFine before launching.",
			Items:       offending,
		}
	}
	if hasIris && hasOculus {
		return ConflictReport{
			HasConflict: true,
			Summary:     "Both Iris and Oculus are enabled. Keep only the shader mod matching your loader.",
			Items:       offending,
		}
	}
	if hasSodium && hasEmbeddium {
		return ConflictReport{
			HasConflict: true,
			Summary:     "Both Sodium and Embeddium are enabled. Keep only one renderer.",
			Items:       offending,
		}
	}
	return ConflictReport{}
}

func isAllowedExtension(kind ContentKind, fileName string) bool {
	ext := strings.ToLower(filepath.Ext(fileName))
	switch kind {
	case KindMod, KindPlugin:
		return ext == ".jar"
	case KindShader, KindResourcePack, KindDatapack:
		return ext == ".zip"
	default:
		return false
	}
}

func sanitizeFileName(name string) string {
	base := filepath.Base(strings.ReplaceAll(name, `\`, `/`))
	base = strings.ReplaceAll(base, "..", "_")
	base = strings.TrimSpace(base)
	if base == "" || base == "." {
		return "content.bin"
	}
	return base
}

func humanizeFileName(fileName string) string {
	name := strings.TrimSuffix(fileName, disabledSuffix)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if name == "" {
		return fileName
	}
	return name
}

func manifestKey(kind ContentKind, worldName, baseFileName string) string {
	if kind == KindDatapack {
		return string(kind) + ":" + worldName + ":" + baseFileName
	}
	return string(kind) + ":" + baseFileName
}

func installedProjectFile(dir string, kind ContentKind, worldName string, manifest contentManifest, projectID string) (string, bool) {
	if strings.TrimSpace(projectID) == "" {
		return "", false
	}
	for _, entry := range manifest.Entries {
		if entry.Kind != kind || entry.WorldName != worldName || entry.ProjectID != projectID || entry.FileName == "" {
			continue
		}
		if p, err := security.ResolveUnderRoot(dir, entry.FileName); err == nil {
			if _, statErr := os.Stat(p); statErr == nil {
				return entry.FileName, true
			}
		}
		if p, err := security.ResolveUnderRoot(dir, entry.FileName+disabledSuffix); err == nil {
			if _, statErr := os.Stat(p); statErr == nil {
				return entry.FileName + disabledSuffix, true
			}
		}
	}
	return "", false
}

func loadManifest(instanceDir string) contentManifest {
	m := contentManifest{Entries: map[string]manifestEntry{}}
	data, err := os.ReadFile(filepath.Join(instanceDir, manifestFileName))
	if err != nil {
		return m
	}
	_ = json.Unmarshal(data, &m)
	if m.Entries == nil {
		m.Entries = map[string]manifestEntry{}
	}
	return m
}

func saveManifest(instanceDir string, m contentManifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(instanceDir, manifestFileName), data)
}

func copyFileAtomic(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	part := dstPath + ".part"
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return closeErr
	}
	return os.Rename(part, dstPath)
}

func writeFileAtomic(dstPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	part := dstPath + ".part"
	if err := os.WriteFile(part, data, 0o644); err != nil {
		return err
	}
	return os.Rename(part, dstPath)
}

func mcVersionLessThan(ver string, major, minor, patch int) bool {
	parts := strings.Split(strings.TrimSpace(ver), ".")
	if len(parts) < 2 {
		return false
	}
	a, err1 := strconv.Atoi(parts[0])
	b, err2 := strconv.Atoi(parts[1])
	c := 0
	if len(parts) >= 3 {
		c, _ = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil {
		return false
	}
	if a != major {
		return a < major
	}
	if b != minor {
		return b < minor
	}
	return c < patch
}
