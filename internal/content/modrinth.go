package content

import (
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"plumelauncher/internal/security"
)

const (
	defaultModrinthBaseURL = "https://api.modrinth.com/v2"
	defaultUserAgent       = "PlumeLauncher/1.3.2 (https://github.com/biezz-2/PlumeLauncher)"
)

// ModrinthClient talks to Modrinth API v2 for browsing and downloading
// mods, plugins, shaders, resource packs, and datapacks.
type ModrinthClient struct {
	BaseURL            string
	HTTPClient         *http.Client
	DownloadHTTPClient *http.Client
	DownloadRetryDelay time.Duration // base retry backoff (defaults to 500ms)
	UserAgent          string
	SkipHostValidation bool // test-only hook for httptest.NewServer
}

func defaultDownloadHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 0, // no total-body timeout for binary file downloads
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   20 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   20 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}

// NewModrinthClient creates a Modrinth API v2 client with safe defaults.
func NewModrinthClient() *ModrinthClient {
	return &ModrinthClient{
		BaseURL: defaultModrinthBaseURL,
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		DownloadHTTPClient: defaultDownloadHTTPClient(),
		UserAgent:          defaultUserAgent,
	}
}

func (c *ModrinthClient) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return defaultModrinthBaseURL
}

func (c *ModrinthClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *ModrinthClient) downloadClient() *http.Client {
	if c.DownloadHTTPClient != nil {
		return c.DownloadHTTPClient
	}
	if c.HTTPClient != nil {
		cp := *c.HTTPClient
		cp.Timeout = 0
		return &cp
	}
	return defaultDownloadHTTPClient()
}

func (c *ModrinthClient) userAgent() string {
	if c.UserAgent != "" {
		return c.UserAgent
	}
	return defaultUserAgent
}

func (c *ModrinthClient) getJSON(ctx context.Context, rawURL string, out any) error {
	if !c.SkipHostValidation {
		if err := security.ValidateArtifactURL(rawURL); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		reset := strings.TrimSpace(resp.Header.Get("X-Ratelimit-Reset"))
		if reset != "" {
			return fmt.Errorf("modrinth API rate limit exceeded (retry after %ss)", reset)
		}
		return fmt.Errorf("modrinth API rate limit exceeded; please wait a moment and try again")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("modrinth API status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type modrinthSearchResponse struct {
	Hits []modrinthSearchHit `json:"hits"`
}

type modrinthSearchHit struct {
	ProjectID   string   `json:"project_id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Downloads   int64    `json:"downloads"`
	IconURL     string   `json:"icon_url"`
	ProjectType string   `json:"project_type"`
	Categories  []string `json:"categories"`
	Versions    []string `json:"versions"`
}

// BuildSearchFacets constructs Modrinth /v2/search facets for the target
// content kind, Minecraft version, and loader/server engine.
func BuildSearchFacets(kind ContentKind, mcVersion, loader string) [][]string {
	facets := [][]string{
		{"project_type:" + string(kind)},
	}
	if v := strings.TrimSpace(mcVersion); v != "" {
		facets = append(facets, []string{"versions:" + v})
	}
	if kind == KindMod || kind == KindPlugin {
		if loaders := modrinthLoadersFor(kind, loader); len(loaders) > 0 {
			orGroup := make([]string, 0, len(loaders))
			for _, l := range loaders {
				orGroup = append(orGroup, "categories:"+l)
			}
			facets = append(facets, orGroup)
		}
	}
	return facets
}

// Search queries Modrinth for content matching kind, Minecraft version, and loader.
func (c *ModrinthClient) Search(ctx context.Context, query string, kind ContentKind, mcVersion, loader string, limit int) ([]CatalogItem, error) {
	return c.SearchWithOptions(ctx, SearchOptions{
		Query:     query,
		Kind:      kind,
		MCVersion: mcVersion,
		Loader:    loader,
		Sort:      SortRelevance,
		Limit:     limit,
	})
}

// SearchWithOptions queries Modrinth /v2/search with explicit sorting, facets,
// and pagination options.
func (c *ModrinthClient) SearchWithOptions(ctx context.Context, opts SearchOptions) ([]CatalogItem, error) {
	if err := ValidateKind(opts.Kind); err != nil {
		return nil, err
	}
	limit := opts.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	facets := BuildSearchFacets(opts.Kind, opts.MCVersion, opts.Loader)
	facetsJSON, err := json.Marshal(facets)
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	if q := strings.TrimSpace(opts.Query); q != "" {
		params.Set("query", q)
	}
	params.Set("facets", string(facetsJSON))
	params.Set("index", NormalizeSort(opts.Sort))
	params.Set("limit", fmt.Sprintf("%d", limit))
	if opts.Offset > 0 {
		params.Set("offset", fmt.Sprintf("%d", opts.Offset))
	}

	rawURL := c.baseURL() + "/search?" + params.Encode()
	var resp modrinthSearchResponse
	if err := c.getJSON(ctx, rawURL, &resp); err != nil {
		return nil, err
	}

	items := make([]CatalogItem, 0, len(resp.Hits))
	for _, h := range resp.Hits {
		items = append(items, CatalogItem{
			ProjectID:    h.ProjectID,
			Slug:         h.Slug,
			Title:        h.Title,
			Description:  h.Description,
			Author:       h.Author,
			Downloads:    h.Downloads,
			IconURL:      h.IconURL,
			Kind:         opts.Kind,
			Loaders:      h.Categories,
			GameVersions: h.Versions,
		})
	}
	return items, nil
}

type modrinthVersion struct {
	ID            string               `json:"id"`
	ProjectID     string               `json:"project_id"`
	Name          string               `json:"name"`
	VersionNumber string               `json:"version_number"`
	GameVersions  []string             `json:"game_versions"`
	Loaders       []string             `json:"loaders"`
	Files         []modrinthFile       `json:"files"`
	Dependencies  []modrinthDependency `json:"dependencies"`
}

type modrinthFile struct {
	Hashes   map[string]string `json:"hashes"`
	URL      string            `json:"url"`
	Filename string            `json:"filename"`
	Primary  bool              `json:"primary"`
	Size     int64             `json:"size"`
}

type modrinthDependency struct {
	VersionID      string `json:"version_id"`
	ProjectID      string `json:"project_id"`
	DependencyType string `json:"dependency_type"`
}

// ProjectVersions fetches compatible versions for a Modrinth project ID or slug.
func (c *ModrinthClient) ProjectVersions(ctx context.Context, projectIDOrSlug string, kind ContentKind, mcVersion, loader string) ([]CatalogVersion, error) {
	if strings.TrimSpace(projectIDOrSlug) == "" {
		return nil, fmt.Errorf("project ID is required")
	}
	params := url.Values{}
	if mcVersion != "" {
		gv, _ := json.Marshal([]string{mcVersion})
		params.Set("game_versions", string(gv))
	}
	if loaders := modrinthLoadersFor(kind, loader); len(loaders) > 0 {
		lv, _ := json.Marshal(loaders)
		params.Set("loaders", string(lv))
	}

	rawURL := c.baseURL() + "/project/" + url.PathEscape(projectIDOrSlug) + "/version"
	if encoded := params.Encode(); encoded != "" {
		rawURL += "?" + encoded
	}

	var raw []modrinthVersion
	if err := c.getJSON(ctx, rawURL, &raw); err != nil {
		return nil, err
	}

	out := make([]CatalogVersion, 0, len(raw))
	for _, v := range raw {
		cv, ok := convertModrinthVersion(v)
		if !ok {
			continue
		}
		out = append(out, cv)
	}
	return out, nil
}

// GetVersion fetches a single Modrinth version by its exact version ID.
func (c *ModrinthClient) GetVersion(ctx context.Context, versionID string) (*CatalogVersion, error) {
	if strings.TrimSpace(versionID) == "" {
		return nil, fmt.Errorf("version ID is required")
	}
	rawURL := c.baseURL() + "/version/" + url.PathEscape(versionID)
	var raw modrinthVersion
	if err := c.getJSON(ctx, rawURL, &raw); err != nil {
		return nil, err
	}
	cv, ok := convertModrinthVersion(raw)
	if !ok {
		return nil, fmt.Errorf("version %s has no downloadable file", versionID)
	}
	return &cv, nil
}

func convertModrinthVersion(v modrinthVersion) (CatalogVersion, bool) {
	if len(v.Files) == 0 {
		return CatalogVersion{}, false
	}
	chosen := v.Files[0]
	for _, f := range v.Files {
		if f.Primary {
			chosen = f
			break
		}
	}
	if chosen.URL == "" || chosen.Filename == "" {
		return CatalogVersion{}, false
	}
	deps := make([]CatalogDependency, 0, len(v.Dependencies))
	for _, d := range v.Dependencies {
		deps = append(deps, CatalogDependency{
			ProjectID:      d.ProjectID,
			VersionID:      d.VersionID,
			DependencyType: d.DependencyType,
		})
	}
	return CatalogVersion{
		ID:            v.ID,
		ProjectID:     v.ProjectID,
		Name:          v.Name,
		VersionNumber: v.VersionNumber,
		GameVersions:  v.GameVersions,
		Loaders:       v.Loaders,
		FileName:      chosen.Filename,
		DownloadURL:   chosen.URL,
		SizeBytes:     chosen.Size,
		SHA512:        chosen.Hashes["sha512"],
		SHA1:          chosen.Hashes["sha1"],
		Dependencies:  deps,
	}, true
}

func modrinthLoadersFor(kind ContentKind, loader string) []string {
	l := strings.ToLower(strings.TrimSpace(loader))
	switch kind {
	case KindMod:
		switch l {
		case "", "vanilla":
			return nil
		case "quilt":
			// Quilt can load both Quilt and Fabric mods.
			return []string{"quilt", "fabric"}
		case "legacyfabric", "legacy-fabric":
			return []string{"legacy-fabric", "fabric"}
		default:
			return []string{l}
		}
	case KindPlugin:
		switch l {
		case "", "vanilla":
			return nil
		case "purpur":
			return []string{"purpur", "paper", "spigot", "bukkit"}
		case "paper":
			return []string{"paper", "spigot", "bukkit"}
		default:
			return []string{l}
		}
	case KindShader:
		return []string{"iris", "optifine", "oculus"}
	default:
		return nil
	}
}

func versionMatchesLoader(v CatalogVersion, kind ContentKind, loader string) bool {
	allowed := modrinthLoadersFor(kind, loader)
	if len(allowed) == 0 || len(v.Loaders) == 0 {
		return true
	}
	for _, vl := range v.Loaders {
		norm := strings.ToLower(strings.TrimSpace(vl))
		for _, al := range allowed {
			if norm == al {
				return true
			}
		}
	}
	return false
}

// ResolveDependencies returns root followed by any required dependencies
// resolved recursively (up to depth 3) without duplicates.
func (c *ModrinthClient) ResolveDependencies(ctx context.Context, root CatalogVersion, kind ContentKind, mcVersion, loader string) ([]CatalogVersion, error) {
	result := []CatalogVersion{root}
	if kind != KindMod && kind != KindPlugin {
		return result, nil
	}

	visited := map[string]bool{
		root.ProjectID: true,
	}
	type queueItem struct {
		dep   CatalogDependency
		depth int
	}
	var queue []queueItem
	for _, d := range root.Dependencies {
		if d.DependencyType == "required" {
			queue = append(queue, queueItem{dep: d, depth: 1})
		}
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth > 3 {
			continue
		}
		if cur.dep.ProjectID != "" && visited[cur.dep.ProjectID] {
			continue
		}

		var resolved *CatalogVersion
		var err error
		fallbackProjectID := cur.dep.ProjectID
		if cur.dep.VersionID != "" {
			cand, gErr := c.GetVersion(ctx, cur.dep.VersionID)
			if gErr == nil && cand != nil {
				if fallbackProjectID == "" {
					fallbackProjectID = cand.ProjectID
				}
				if versionMatchesLoader(*cand, kind, loader) {
					resolved = cand
				}
			} else {
				err = gErr
			}
		}
		if resolved == nil && fallbackProjectID != "" && !visited[fallbackProjectID] {
			versions, vErr := c.ProjectVersions(ctx, fallbackProjectID, kind, mcVersion, loader)
			if vErr == nil && len(versions) > 0 {
				v := versions[0]
				resolved = &v
				err = nil
			} else {
				err = vErr
			}
		}
		if err != nil || resolved == nil || !versionMatchesLoader(*resolved, kind, loader) {
			continue
		}
		if visited[resolved.ProjectID] {
			continue
		}
		visited[resolved.ProjectID] = true
		result = append(result, *resolved)

		for _, next := range resolved.Dependencies {
			if next.DependencyType == "required" && !visited[next.ProjectID] {
				queue = append(queue, queueItem{dep: next, depth: cur.depth + 1})
			}
		}
	}
	return result, nil
}

type downloadStatusError struct {
	statusCode int
}

func (e downloadStatusError) Error() string {
	return fmt.Sprintf("download failed with status %d", e.statusCode)
}

func isRetryableDownloadErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	var statusErr downloadStatusError
	if errors.As(err, &statusErr) {
		return statusErr.statusCode == http.StatusTooManyRequests || statusErr.statusCode >= 500
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "sha512 mismatch") || strings.Contains(lower, "sha1 mismatch") {
		return false
	}
	return true
}

// DownloadToFile streams a file to destPath atomically and verifies SHA-512 (or SHA-1),
// retrying transient network or upstream 5xx/429 failures up to 3 attempts.
func (c *ModrinthClient) DownloadToFile(ctx context.Context, rawURL, destPath, expectedSHA512, expectedSHA1 string) (int64, string, error) {
	if !c.SkipHostValidation {
		if err := security.ValidateArtifactURL(rawURL); err != nil {
			return 0, "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, "", err
	}

	const maxAttempts = 3
	baseDelay := c.DownloadRetryDelay
	if baseDelay <= 0 {
		baseDelay = 500 * time.Millisecond
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			delay := baseDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return 0, "", ctx.Err()
			case <-time.After(delay):
			}
		}
		written, got512, err := c.downloadToFileOnce(ctx, rawURL, destPath, expectedSHA512, expectedSHA1)
		if err == nil {
			return written, got512, nil
		}
		lastErr = err
		if !isRetryableDownloadErr(err) || ctx.Err() != nil {
			return 0, "", err
		}
	}
	return 0, "", lastErr
}

func (c *ModrinthClient) downloadToFileOnce(ctx context.Context, rawURL, destPath, expectedSHA512, expectedSHA1 string) (int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", c.userAgent())

	resp, err := c.downloadClient().Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, "", downloadStatusError{statusCode: resp.StatusCode}
	}

	partPath := destPath + ".part"
	out, err := os.Create(partPath)
	if err != nil {
		return 0, "", err
	}
	cleanupPart := true
	defer func() {
		out.Close()
		if cleanupPart {
			_ = os.Remove(partPath)
		}
	}()

	h512 := sha512.New()
	h1 := sha1.New()
	written, err := io.Copy(io.MultiWriter(out, h512, h1), resp.Body)
	if err != nil {
		return 0, "", err
	}
	if err := out.Close(); err != nil {
		return 0, "", err
	}

	got512 := hex.EncodeToString(h512.Sum(nil))
	got1 := hex.EncodeToString(h1.Sum(nil))
	if expectedSHA512 != "" && !strings.EqualFold(got512, expectedSHA512) {
		return 0, "", fmt.Errorf("sha512 mismatch: got %s, want %s", got512, expectedSHA512)
	}
	if expectedSHA512 == "" && expectedSHA1 != "" && !strings.EqualFold(got1, expectedSHA1) {
		return 0, "", fmt.Errorf("sha1 mismatch: got %s, want %s", got1, expectedSHA1)
	}

	if err := os.Rename(partPath, destPath); err != nil {
		return 0, "", err
	}
	cleanupPart = false
	return written, got512, nil
}
