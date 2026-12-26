package content

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"plumelauncher/internal/servers"
)

func TestBuildSearchFacets(t *testing.T) {
	cases := []struct {
		name       string
		kind       ContentKind
		mcVersion  string
		loader     string
		wantGroups [][]string
	}{
		{
			name:      "paper server plugins",
			kind:      KindPlugin,
			mcVersion: "1.21.4",
			loader:    "paper",
			wantGroups: [][]string{
				{"project_type:plugin"},
				{"versions:1.21.4"},
				{"categories:paper", "categories:spigot", "categories:bukkit"},
			},
		},
		{
			name:      "purpur server plugins",
			kind:      KindPlugin,
			mcVersion: "1.21.4",
			loader:    "purpur",
			wantGroups: [][]string{
				{"project_type:plugin"},
				{"versions:1.21.4"},
				{"categories:purpur", "categories:paper", "categories:spigot", "categories:bukkit"},
			},
		},
		{
			name:      "quilt client mods include fabric",
			kind:      KindMod,
			mcVersion: "1.20.4",
			loader:    "quilt",
			wantGroups: [][]string{
				{"project_type:mod"},
				{"versions:1.20.4"},
				{"categories:quilt", "categories:fabric"},
			},
		},
		{
			name:      "legacy fabric client mods",
			kind:      KindMod,
			mcVersion: "1.8.9",
			loader:    "legacyfabric",
			wantGroups: [][]string{
				{"project_type:mod"},
				{"versions:1.8.9"},
				{"categories:legacy-fabric", "categories:fabric"},
			},
		},
		{
			name:      "neoforge server mods",
			kind:      KindMod,
			mcVersion: "1.21.1",
			loader:    "neoforge",
			wantGroups: [][]string{
				{"project_type:mod"},
				{"versions:1.21.1"},
				{"categories:neoforge"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildSearchFacets(tc.kind, tc.mcVersion, tc.loader)
			if len(got) != len(tc.wantGroups) {
				t.Fatalf("facets len = %d, want %d (%v)", len(got), len(tc.wantGroups), got)
			}
			for i := range tc.wantGroups {
				if !slices.Equal(got[i], tc.wantGroups[i]) {
					t.Errorf("facet[%d] = %v, want %v", i, got[i], tc.wantGroups[i])
				}
			}
		})
	}
}

func TestServerModrinthSearchInstallToggleDelete(t *testing.T) {
	pluginBytes := []byte("fake-essentials-plugin-jar-bytes")
	pluginSum := sha512.Sum512(pluginBytes)
	pluginSHA512 := hex.EncodeToString(pluginSum[:])

	depBytes := []byte("fake-vault-dep-jar-bytes")
	depSum := sha512.Sum512(depBytes)
	depSHA512 := hex.EncodeToString(depSum[:])

	var lastSearchIndex string
	var lastSearchFacets string
	var srvURL string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			lastSearchIndex = r.URL.Query().Get("index")
			lastSearchFacets = r.URL.Query().Get("facets")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{
					{
						"project_id":   "proj-essentials",
						"slug":         "essentialsx",
						"title":        "EssentialsX",
						"description":  "Essential server commands",
						"author":       "EssentialsX Team",
						"downloads":    5000000,
						"project_type": "plugin",
						"categories":   []string{"paper", "purpur", "spigot"},
						"versions":     []string{"1.21.4"},
					},
				},
			})
		case "/project/proj-essentials/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":             "ver-ess-1",
					"project_id":     "proj-essentials",
					"name":           "EssentialsX 2.21.0",
					"version_number": "2.21.0",
					"game_versions":  []string{"1.21.4"},
					"loaders":        []string{"paper", "purpur"},
					"files": []map[string]any{
						{
							"url":      srvURL + "/files/EssentialsX-2.21.0.jar",
							"filename": "EssentialsX-2.21.0.jar",
							"primary":  true,
							"size":     len(pluginBytes),
							"hashes":   map[string]string{"sha512": pluginSHA512},
						},
					},
					"dependencies": []map[string]any{
						{
							"project_id":      "proj-vault",
							"dependency_type": "required",
						},
					},
				},
			})
		case "/project/proj-vault/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":             "ver-vault-1",
					"project_id":     "proj-vault",
					"name":           "Vault 1.7.3",
					"version_number": "1.7.3",
					"game_versions":  []string{"1.21.4"},
					"loaders":        []string{"paper", "purpur", "spigot"},
					"files": []map[string]any{
						{
							"url":      srvURL + "/files/Vault-1.7.3.jar",
							"filename": "Vault-1.7.3.jar",
							"primary":  true,
							"size":     len(depBytes),
							"hashes":   map[string]string{"sha512": depSHA512},
						},
					},
				},
			})
		case "/files/EssentialsX-2.21.0.jar":
			_, _ = w.Write(pluginBytes)
		case "/files/Vault-1.7.3.jar":
			_, _ = w.Write(depBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	srvURL = ts.URL

	root := t.TempDir()
	srvMgr := servers.NewManager(root)
	srv, err := srvMgr.Create("Survival Purpur", servers.EnginePurpur, "1.21.4", "", servers.DefaultServerConfig("Survival Purpur"))
	if err != nil {
		t.Fatalf("create server: %v", err)
	}

	mgr := NewManager(root, nil)
	mgr.Servers = srvMgr
	mgr.Modrinth = &ModrinthClient{
		BaseURL:            ts.URL,
		HTTPClient:         ts.Client(),
		SkipHostValidation: true,
	}

	// 1. Search plugins with downloads sort
	hits, err := mgr.SearchServer(context.Background(), srv.ID, "essentials", SortDownloads, 10)
	if err != nil {
		t.Fatalf("SearchServer: %v", err)
	}
	if len(hits) != 1 || hits[0].ProjectID != "proj-essentials" {
		t.Fatalf("unexpected search hits: %+v", hits)
	}
	if lastSearchIndex != SortDownloads {
		t.Errorf("search index = %q, want %q", lastSearchIndex, SortDownloads)
	}
	if !strings.Contains(lastSearchFacets, "categories:purpur") || !strings.Contains(lastSearchFacets, "project_type:plugin") {
		t.Errorf("unexpected facets: %s", lastSearchFacets)
	}

	// 2. Install plugin + required dependency into <serverDir>/plugins/
	res, err := mgr.InstallServerFromModrinth(context.Background(), srv.ID, "proj-essentials", "")
	if err != nil {
		t.Fatalf("InstallServerFromModrinth: %v", err)
	}
	if len(res.Installed) != 2 {
		t.Fatalf("installed count = %d, want 2 (plugin + required dep): %+v", len(res.Installed), res.Installed)
	}

	srvDir, _ := srvMgr.Dir(srv.ID)
	pluginPath := filepath.Join(srvDir, "plugins", "EssentialsX-2.21.0.jar")
	depPath := filepath.Join(srvDir, "plugins", "Vault-1.7.3.jar")
	if _, err := os.Stat(pluginPath); err != nil {
		t.Fatalf("expected plugin file at %s: %v", pluginPath, err)
	}
	if _, err := os.Stat(depPath); err != nil {
		t.Fatalf("expected dependency file at %s: %v", depPath, err)
	}

	// 3. Re-install skips already-present jars
	res2, err := mgr.InstallServerFromModrinth(context.Background(), srv.ID, "proj-essentials", "")
	if err != nil {
		t.Fatalf("second install: %v", err)
	}
	if len(res2.Installed) != 0 || len(res2.Skipped) != 2 {
		t.Fatalf("expected 0 installed and 2 skipped, got installed=%d skipped=%v", len(res2.Installed), res2.Skipped)
	}

	// 4. List installed plugins
	snap, err := mgr.ListServer(srv.ID)
	if err != nil {
		t.Fatalf("ListServer: %v", err)
	}
	if snap.Kind != KindPlugin || len(snap.Items) != 2 {
		t.Fatalf("ListServer = kind %q len %d, want plugin len 2", snap.Kind, len(snap.Items))
	}

	// 5. Disable then re-enable plugin
	disabled, err := mgr.ToggleServer(srv.ID, "EssentialsX-2.21.0.jar", false)
	if err != nil {
		t.Fatalf("disable plugin: %v", err)
	}
	if disabled.Enabled || disabled.FileName != "EssentialsX-2.21.0.jar.disabled" {
		t.Fatalf("unexpected disabled item: %+v", disabled)
	}

	enabled, err := mgr.ToggleServer(srv.ID, disabled.FileName, true)
	if err != nil {
		t.Fatalf("re-enable plugin: %v", err)
	}
	if !enabled.Enabled || enabled.FileName != "EssentialsX-2.21.0.jar" {
		t.Fatalf("unexpected re-enabled item: %+v", enabled)
	}

	// 6. Delete plugin
	if err := mgr.DeleteServerContent(srv.ID, "EssentialsX-2.21.0.jar"); err != nil {
		t.Fatalf("DeleteServerContent: %v", err)
	}
	snapAfter, err := mgr.ListServer(srv.ID)
	if err != nil {
		t.Fatalf("ListServer after delete: %v", err)
	}
	if len(snapAfter.Items) != 1 {
		t.Fatalf("expected 1 remaining plugin, got %d", len(snapAfter.Items))
	}
}

func TestServerModrinthFabricUsesModsDirAndVanillaRejected(t *testing.T) {
	root := t.TempDir()
	srvMgr := servers.NewManager(root)

	fabricSrv, err := srvMgr.Create("Fabric SMP", servers.EngineFabric, "1.21.4", "0.16.10", servers.DefaultServerConfig("Fabric SMP"))
	if err != nil {
		t.Fatalf("create fabric server: %v", err)
	}
	vanillaSrv, err := srvMgr.Create("Vanilla SMP", servers.EngineVanilla, "1.21.4", "", servers.DefaultServerConfig("Vanilla SMP"))
	if err != nil {
		t.Fatalf("create vanilla server: %v", err)
	}

	mgr := NewManager(root, nil)
	mgr.Servers = srvMgr

	fabricDir, _ := srvMgr.Dir(fabricSrv.ID)
	dir, kind, err := ServerContentDir(fabricDir, fabricSrv.Engine)
	if err != nil {
		t.Fatalf("ServerContentDir fabric: %v", err)
	}
	if kind != KindMod || filepath.Base(dir) != "mods" {
		t.Fatalf("fabric server dir = (%s, %s), want (*/mods, mod)", dir, kind)
	}

	if _, err := mgr.ListServer(vanillaSrv.ID); err == nil {
		t.Fatal("expected error when listing Modrinth content for Vanilla server")
	}
}

func TestServerModrinthSHA512MismatchRejected(t *testing.T) {
	var srvURL string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/project/bad-hash/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":             "ver-bad",
					"project_id":     "bad-hash",
					"name":           "BadPlugin",
					"version_number": "1.0.0",
					"files": []map[string]any{
						{
							"url":      srvURL + "/files/BadPlugin.jar",
							"filename": "BadPlugin.jar",
							"primary":  true,
							"hashes":   map[string]string{"sha512": strings.Repeat("0", 128)},
						},
					},
				},
			})
		case "/files/BadPlugin.jar":
			_, _ = w.Write([]byte("tampered-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	srvURL = ts.URL

	root := t.TempDir()
	srvMgr := servers.NewManager(root)
	srv, err := srvMgr.Create("Paper Test", servers.EnginePaper, "1.21.4", "", servers.DefaultServerConfig("Paper Test"))
	if err != nil {
		t.Fatalf("create paper server: %v", err)
	}

	mgr := NewManager(root, nil)
	mgr.Servers = srvMgr
	mgr.Modrinth = &ModrinthClient{
		BaseURL:            ts.URL,
		HTTPClient:         ts.Client(),
		SkipHostValidation: true,
	}

	if _, err := mgr.InstallServerFromModrinth(context.Background(), srv.ID, "bad-hash", ""); err == nil || !strings.Contains(err.Error(), "sha512 mismatch") {
		t.Fatalf("expected sha512 mismatch error, got: %v", err)
	}
}

func TestModrinthRateLimit429(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Ratelimit-Reset", "42")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer ts.Close()

	client := &ModrinthClient{
		BaseURL:            ts.URL,
		HTTPClient:         ts.Client(),
		SkipHostValidation: true,
	}
	_, err := client.Search(context.Background(), "sodium", KindMod, "1.21.4", "fabric", 10)
	if err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("expected rate limit error, got: %v", err)
	}
}
