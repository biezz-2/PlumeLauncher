package services

import (
	"context"
	"errors"
	"strings"

	"plumelauncher/internal/content"
	"plumelauncher/internal/instances"
	"plumelauncher/internal/servers"
)

// ContentService exposes instance and local server content management
// (mods, plugins, shaders, resource packs, datapacks, and OptiFine/Iris/Oculus stacks) to the UI.
type ContentService struct {
	Manager *content.Manager
}

// NewContentService constructs a ContentService wired to the launcher data root.
func NewContentService(dataRoot string, instMgr *instances.Manager) *ContentService {
	return &ContentService{
		Manager: content.NewManager(dataRoot, instMgr),
	}
}

// SetServerManager wires the local server manager for server plugin/mod management.
func (s *ContentService) SetServerManager(srvMgr *servers.Manager) {
	if s != nil && s.Manager != nil {
		s.Manager.Servers = srvMgr
	}
}

func (s *ContentService) ListContent(instanceID string, kind content.ContentKind, worldName string) (content.InstanceContentSnapshot, error) {
	if s.Manager == nil {
		return content.InstanceContentSnapshot{}, NewInternalError("Content manager is not configured.")
	}
	snap, err := s.Manager.List(instanceID, kind, worldName)
	if err != nil {
		return content.InstanceContentSnapshot{}, mapContentError(err)
	}
	return snap, nil
}

func (s *ContentService) SearchCatalog(ctx context.Context, instanceID string, kind content.ContentKind, query string) ([]content.CatalogItem, error) {
	return s.SearchCatalogSorted(ctx, instanceID, kind, query, content.SortRelevance)
}

func (s *ContentService) SearchCatalogSorted(ctx context.Context, instanceID string, kind content.ContentKind, query, sort string) ([]content.CatalogItem, error) {
	if s.Manager == nil {
		return nil, NewInternalError("Content manager is not configured.")
	}
	items, err := s.Manager.SearchWithSort(ctx, instanceID, kind, query, sort, 20)
	if err != nil {
		return nil, NewUpstreamError("Unable to search Modrinth: " + err.Error())
	}
	return items, nil
}

func (s *ContentService) ListCatalogVersions(ctx context.Context, instanceID string, kind content.ContentKind, projectID string) ([]content.CatalogVersion, error) {
	if s.Manager == nil {
		return nil, NewInternalError("Content manager is not configured.")
	}
	versions, err := s.Manager.ListInstanceVersions(ctx, instanceID, kind, projectID)
	if err != nil {
		return nil, NewUpstreamError("Unable to load versions from Modrinth: " + err.Error())
	}
	return versions, nil
}

func (s *ContentService) InstallFromCatalog(ctx context.Context, instanceID string, kind content.ContentKind, worldName, projectID, versionID string) (content.InstallResult, error) {
	if s.Manager == nil {
		return content.InstallResult{}, NewInternalError("Content manager is not configured.")
	}
	res, err := s.Manager.InstallFromModrinth(ctx, instanceID, kind, worldName, projectID, versionID)
	if err != nil {
		return res, mapContentError(err)
	}
	return res, nil
}

func (s *ContentService) InstallShaderStack(ctx context.Context, instanceID string, engine content.ShaderEngine) (content.InstallResult, error) {
	if s.Manager == nil {
		return content.InstallResult{}, NewInternalError("Content manager is not configured.")
	}
	res, err := s.Manager.InstallShaderStack(ctx, instanceID, engine)
	if err != nil {
		return res, mapContentError(err)
	}
	return res, nil
}

func (s *ContentService) ImportLocalFile(instanceID string, kind content.ContentKind, worldName, sourcePath string) (content.InstalledItem, error) {
	if s.Manager == nil {
		return content.InstalledItem{}, NewInternalError("Content manager is not configured.")
	}
	item, err := s.Manager.ImportLocal(instanceID, kind, worldName, sourcePath)
	if err != nil {
		return content.InstalledItem{}, mapContentError(err)
	}
	return item, nil
}

func (s *ContentService) InstallOptiFineJar(instanceID, jarPath string) (*content.OptiFineProfile, error) {
	if s.Manager == nil {
		return nil, NewInternalError("Content manager is not configured.")
	}
	profile, err := s.Manager.InstallOptiFine(instanceID, jarPath)
	if err != nil {
		return nil, mapContentError(err)
	}
	return profile, nil
}

func (s *ContentService) RemoveOptiFine(instanceID string) error {
	if s.Manager == nil {
		return NewInternalError("Content manager is not configured.")
	}
	if err := s.Manager.RemoveOptiFine(instanceID); err != nil {
		return mapContentError(err)
	}
	return nil
}

func (s *ContentService) ToggleContent(instanceID string, kind content.ContentKind, worldName, fileName string, enable bool) (content.InstalledItem, error) {
	if s.Manager == nil {
		return content.InstalledItem{}, NewInternalError("Content manager is not configured.")
	}
	item, err := s.Manager.Toggle(instanceID, kind, worldName, fileName, enable)
	if err != nil {
		return content.InstalledItem{}, mapContentError(err)
	}
	return item, nil
}

func (s *ContentService) DeleteContent(instanceID string, kind content.ContentKind, worldName, fileName string) error {
	if s.Manager == nil {
		return NewInternalError("Content manager is not configured.")
	}
	if err := s.Manager.Delete(instanceID, kind, worldName, fileName); err != nil {
		return mapContentError(err)
	}
	return nil
}

// --- Local Server Plugins & Mods ---

func (s *ContentService) ListServerContent(serverID string) (content.ServerContentSnapshot, error) {
	if s.Manager == nil {
		return content.ServerContentSnapshot{}, NewInternalError("Content manager is not configured.")
	}
	snap, err := s.Manager.ListServer(serverID)
	if err != nil {
		return content.ServerContentSnapshot{}, mapContentError(err)
	}
	return snap, nil
}

func (s *ContentService) SearchServerCatalog(ctx context.Context, serverID, query, sort string) ([]content.CatalogItem, error) {
	if s.Manager == nil {
		return nil, NewInternalError("Content manager is not configured.")
	}
	items, err := s.Manager.SearchServer(ctx, serverID, query, sort, 20)
	if err != nil {
		return nil, NewUpstreamError("Unable to search Modrinth: " + err.Error())
	}
	return items, nil
}

func (s *ContentService) ListServerCatalogVersions(ctx context.Context, serverID, projectID string) ([]content.CatalogVersion, error) {
	if s.Manager == nil {
		return nil, NewInternalError("Content manager is not configured.")
	}
	versions, err := s.Manager.ListServerVersions(ctx, serverID, projectID)
	if err != nil {
		return nil, NewUpstreamError("Unable to load versions from Modrinth: " + err.Error())
	}
	return versions, nil
}

func (s *ContentService) InstallServerFromCatalog(ctx context.Context, serverID, projectID, versionID string) (content.InstallResult, error) {
	if s.Manager == nil {
		return content.InstallResult{}, NewInternalError("Content manager is not configured.")
	}
	res, err := s.Manager.InstallServerFromModrinth(ctx, serverID, projectID, versionID)
	if err != nil {
		return res, mapContentError(err)
	}
	return res, nil
}

func (s *ContentService) ToggleServerContent(serverID, fileName string, enable bool) (content.InstalledItem, error) {
	if s.Manager == nil {
		return content.InstalledItem{}, NewInternalError("Content manager is not configured.")
	}
	item, err := s.Manager.ToggleServer(serverID, fileName, enable)
	if err != nil {
		return content.InstalledItem{}, mapContentError(err)
	}
	return item, nil
}

func (s *ContentService) DeleteServerContent(serverID, fileName string) error {
	if s.Manager == nil {
		return NewInternalError("Content manager is not configured.")
	}
	if err := s.Manager.DeleteServerContent(serverID, fileName); err != nil {
		return mapContentError(err)
	}
	return nil
}

func mapContentError(err error) error {
	if errors.Is(err, context.Canceled) {
		return NewCancelledError(err.Error())
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	if errors.Is(err, context.DeadlineExceeded) {
		return NewUpstreamError(msg)
	}
	switch {
	case strings.Contains(lower, "not found"):
		return NewNotFoundError(msg)
	case strings.Contains(lower, "not compatible") || strings.Contains(lower, "requires") || strings.Contains(lower, "do not support"):
		return NewIncompatibleError(msg)
	case strings.Contains(lower, "sha512") || strings.Contains(lower, "sha1"):
		return NewIntegrityError(msg)
	case strings.Contains(lower, "modrinth api") ||
		strings.Contains(lower, "download failed") ||
		strings.Contains(lower, "download ") ||
		strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "no such host") ||
		strings.Contains(lower, "eof"):
		return NewUpstreamError(msg)
	default:
		return NewValidationError(msg)
	}
}
