package content

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"plumelauncher/internal/security"
	"plumelauncher/internal/servers"
)

// ServerContentKind maps a local server engine to its Modrinth content kind.
// Paper and Purpur install plugins; Fabric, Forge, and NeoForge install mods.
// Vanilla returns false because it supports neither.
func ServerContentKind(engine servers.ServerEngine) (ContentKind, bool) {
	switch engine {
	case servers.EnginePaper, servers.EnginePurpur:
		return KindPlugin, true
	case servers.EngineFabric, servers.EngineForge, servers.EngineNeoForge:
		return KindMod, true
	default:
		return "", false
	}
}

// ServerContentDir resolves the plugins/ or mods/ directory inside a local server folder.
func ServerContentDir(serverDir string, engine servers.ServerEngine) (string, ContentKind, error) {
	kind, ok := ServerContentKind(engine)
	if !ok {
		return "", "", fmt.Errorf("%s servers do not support Modrinth mods or plugins", servers.EngineLabel(engine))
	}
	sub := "mods"
	if kind == KindPlugin {
		sub = "plugins"
	}
	return filepath.Join(serverDir, sub), kind, nil
}

func (m *Manager) requireServer(serverID string) (*servers.Server, string, error) {
	if m.Servers == nil {
		return nil, "", fmt.Errorf("server manager is not configured")
	}
	srv, err := m.Servers.Get(serverID)
	if err != nil {
		return nil, "", err
	}
	dir, err := m.Servers.Dir(serverID)
	if err != nil {
		return nil, "", err
	}
	return srv, dir, nil
}

// ListServer returns installed plugins (Paper/Purpur) or mods (Fabric/Forge/NeoForge) for a server.
func (m *Manager) ListServer(serverID string) (ServerContentSnapshot, error) {
	srv, serverDir, err := m.requireServer(serverID)
	if err != nil {
		return ServerContentSnapshot{}, err
	}
	dir, kind, err := ServerContentDir(serverDir, srv.Engine)
	if err != nil {
		return ServerContentSnapshot{}, err
	}
	manifest := loadManifest(serverDir)
	items, err := scanContentDir(dir, kind, "", manifest)
	if err != nil {
		return ServerContentSnapshot{}, err
	}
	return ServerContentSnapshot{
		ServerID: serverID,
		Kind:     kind,
		Items:    items,
	}, nil
}

// SearchServer queries Modrinth for plugins or mods compatible with the target server.
func (m *Manager) SearchServer(ctx context.Context, serverID, query, sort string, limit int) ([]CatalogItem, error) {
	srv, _, err := m.requireServer(serverID)
	if err != nil {
		return nil, err
	}
	kind, ok := ServerContentKind(srv.Engine)
	if !ok {
		return nil, fmt.Errorf("%s servers do not support Modrinth mods or plugins", servers.EngineLabel(srv.Engine))
	}
	return m.modrinth().SearchWithOptions(ctx, SearchOptions{
		Query:     query,
		Kind:      kind,
		MCVersion: srv.MCVersion,
		Loader:    string(srv.Engine),
		Sort:      sort,
		Limit:     limit,
	})
}

// ListServerVersions fetches compatible Modrinth versions for a server and project.
func (m *Manager) ListServerVersions(ctx context.Context, serverID, projectIDOrSlug string) ([]CatalogVersion, error) {
	srv, _, err := m.requireServer(serverID)
	if err != nil {
		return nil, err
	}
	kind, ok := ServerContentKind(srv.Engine)
	if !ok {
		return nil, fmt.Errorf("%s servers do not support Modrinth mods or plugins", servers.EngineLabel(srv.Engine))
	}
	return m.modrinth().ProjectVersions(ctx, projectIDOrSlug, kind, srv.MCVersion, string(srv.Engine))
}

// InstallServerFromModrinth downloads and installs a Modrinth plugin or mod
// (plus required dependencies) into the server's plugins/ or mods/ directory.
func (m *Manager) InstallServerFromModrinth(ctx context.Context, serverID, projectIDOrSlug, versionID string) (InstallResult, error) {
	srv, serverDir, err := m.requireServer(serverID)
	if err != nil {
		return InstallResult{}, err
	}
	dir, kind, err := ServerContentDir(serverDir, srv.Engine)
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return InstallResult{}, err
	}

	client := m.modrinth()
	var root *CatalogVersion
	if strings.TrimSpace(versionID) != "" {
		root, err = client.GetVersion(ctx, versionID)
		if err != nil {
			return InstallResult{}, err
		}
	} else {
		versions, vErr := client.ProjectVersions(ctx, projectIDOrSlug, kind, srv.MCVersion, string(srv.Engine))
		if vErr != nil {
			return InstallResult{}, vErr
		}
		if len(versions) == 0 {
			return InstallResult{}, fmt.Errorf("no compatible %s version found for Minecraft %s (%s)", projectIDOrSlug, srv.MCVersion, servers.EngineLabel(srv.Engine))
		}
		v := versions[0]
		root = &v
	}

	chain, err := client.ResolveDependencies(ctx, *root, kind, srv.MCVersion, string(srv.Engine))
	if err != nil {
		return InstallResult{}, err
	}

	manifest := loadManifest(serverDir)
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
			if existing, ok := installedProjectFile(dir, kind, "", manifest, ver.ProjectID); ok {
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
			ID:            manifestKey(kind, "", safeName),
			FileName:      safeName,
			DisplayName:   displayName,
			Kind:          kind,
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
	_ = saveManifest(serverDir, manifest)
	return result, nil
}

// ToggleServer enables or disables an installed server plugin or mod by renaming with .disabled.
func (m *Manager) ToggleServer(serverID, fileName string, enable bool) (InstalledItem, error) {
	srv, serverDir, err := m.requireServer(serverID)
	if err != nil {
		return InstalledItem{}, err
	}
	dir, kind, err := ServerContentDir(serverDir, srv.Engine)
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
		ID:          manifestKey(kind, "", baseName),
		FileName:    targetName,
		DisplayName: humanizeFileName(baseName),
		Kind:        kind,
		Enabled:     enable,
		SizeBytes:   size,
		ModifiedAt:  modTime,
		Source:      "local",
	}
	manifest := loadManifest(serverDir)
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
	return item, nil
}

// DeleteServerContent removes an installed server plugin or mod file and its manifest entry.
func (m *Manager) DeleteServerContent(serverID, fileName string) error {
	srv, serverDir, err := m.requireServer(serverID)
	if err != nil {
		return err
	}
	dir, kind, err := ServerContentDir(serverDir, srv.Engine)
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
	manifest := loadManifest(serverDir)
	delete(manifest.Entries, manifestKey(kind, "", baseName))
	_ = saveManifest(serverDir, manifest)
	return nil
}
