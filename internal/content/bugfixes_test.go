package content

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"plumelauncher/internal/instances"
)

func TestResolveDependenciesFallsBackOnMismatchedPinnedLoader(t *testing.T) {
	var sawProjectVersions atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version/sodium-fabric-ver":
			_ = json.NewEncoder(w).Encode(modrinthVersion{
				ID:            "sodium-fabric-ver",
				ProjectID:     "AANobbMI",
				Name:          "Sodium 0.8.14 for Fabric 1.21.11",
				VersionNumber: "mc1.21.11-0.8.14-fabric",
				GameVersions:  []string{"1.21.11"},
				Loaders:       []string{"fabric"},
				Files: []modrinthFile{{
					Filename: "sodium-fabric-0.8.14+mc1.21.11.jar",
					URL:      "http://example.invalid/sodium-fabric.jar",
					Primary:  true,
				}},
			})
		case "/project/AANobbMI/version":
			sawProjectVersions.Store(true)
			if !strings.Contains(r.URL.Query().Get("loaders"), "neoforge") {
				t.Errorf("expected neoforge loader filter, got %q", r.URL.Query().Get("loaders"))
			}
			_ = json.NewEncoder(w).Encode([]modrinthVersion{{
				ID:            "sodium-neoforge-ver",
				ProjectID:     "AANobbMI",
				Name:          "Sodium 0.8.15 for NeoForge 1.21.11",
				VersionNumber: "mc1.21.11-0.8.15-neoforge",
				GameVersions:  []string{"1.21.11"},
				Loaders:       []string{"neoforge"},
				Files: []modrinthFile{{
					Filename: "sodium-neoforge-0.8.15+mc1.21.11.jar",
					URL:      "http://example.invalid/sodium-neoforge.jar",
					Primary:  true,
				}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &ModrinthClient{
		BaseURL:            srv.URL,
		HTTPClient:         srv.Client(),
		SkipHostValidation: true,
	}

	irisRoot := CatalogVersion{
		ID:            "iris-neoforge-ver",
		ProjectID:     "YL57xq9U",
		Name:          "Iris 1.10.8 for NeoForge 1.21.11",
		VersionNumber: "1.10.8+1.21.11-neoforge",
		Loaders:       []string{"neoforge"},
		FileName:      "iris-neoforge-1.10.8+mc1.21.11.jar",
		DownloadURL:   "http://example.invalid/iris-neoforge.jar",
		Dependencies: []CatalogDependency{{
			ProjectID:      "AANobbMI",
			VersionID:      "sodium-fabric-ver", // pinned to Fabric build!
			DependencyType: "required",
		}},
	}

	chain, err := client.ResolveDependencies(context.Background(), irisRoot, KindMod, "1.21.11", "neoforge")
	if err != nil {
		t.Fatalf("ResolveDependencies: %v", err)
	}
	if !sawProjectVersions.Load() {
		t.Fatal("expected fallback to /project/AANobbMI/version when pinned VersionID had mismatched loader")
	}
	if len(chain) != 2 {
		t.Fatalf("expected 2 versions in chain, got %d: %+v", len(chain), chain)
	}
	if chain[1].FileName != "sodium-neoforge-0.8.15+mc1.21.11.jar" {
		t.Fatalf("expected neoforge sodium, got %q", chain[1].FileName)
	}
}

func TestInstallShaderStackSkipsAlreadyInstalledDependencyByProjectID(t *testing.T) {
	sodiumBytes := []byte("sodium-neoforge-jar-bytes")
	irisBytes := []byte("iris-neoforge-jar-bytes")
	var sodiumDownloads atomic.Int32
	var fabricDownloads atomic.Int32

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/project/sodium/version", "/project/AANobbMI/version":
			_ = json.NewEncoder(w).Encode([]modrinthVersion{{
				ID:            "sodium-nf-0815",
				ProjectID:     "AANobbMI",
				Name:          "Sodium 0.8.15 for NeoForge 1.21.11",
				VersionNumber: "mc1.21.11-0.8.15-neoforge",
				Loaders:       []string{"neoforge"},
				Files: []modrinthFile{{
					Filename: "sodium-neoforge-0.8.15+mc1.21.11.jar",
					URL:      srvURL + "/files/sodium-neoforge.jar",
					Primary:  true,
					Hashes:   map[string]string{"sha512": sha512Hex(sodiumBytes)},
				}},
			}})
		case "/project/iris/version":
			_ = json.NewEncoder(w).Encode([]modrinthVersion{{
				ID:            "iris-nf-1108",
				ProjectID:     "YL57xq9U",
				Name:          "Iris 1.10.8 for NeoForge 1.21.11",
				VersionNumber: "1.10.8+1.21.11-neoforge",
				Loaders:       []string{"neoforge"},
				Files: []modrinthFile{{
					Filename: "iris-neoforge-1.10.8+mc1.21.11.jar",
					URL:      srvURL + "/files/iris-neoforge.jar",
					Primary:  true,
					Hashes:   map[string]string{"sha512": sha512Hex(irisBytes)},
				}},
				Dependencies: depHelper(nil).toRaw("AANobbMI", "sodium-fabric-0814"),
			}})
		case "/version/sodium-fabric-0814":
			_ = json.NewEncoder(w).Encode(modrinthVersion{
				ID:            "sodium-fabric-0814",
				ProjectID:     "AANobbMI",
				Name:          "Sodium 0.8.14 for Fabric 1.21.11",
				VersionNumber: "mc1.21.11-0.8.14-fabric",
				Loaders:       []string{"fabric"},
				Files: []modrinthFile{{
					Filename: "sodium-fabric-0.8.14+mc1.21.11.jar",
					URL:      srvURL + "/files/sodium-fabric.jar",
					Primary:  true,
				}},
			})
		case "/files/sodium-neoforge.jar":
			sodiumDownloads.Add(1)
			_, _ = w.Write(sodiumBytes)
		case "/files/sodium-fabric.jar":
			fabricDownloads.Add(1)
			_, _ = w.Write([]byte("wrong-fabric-jar"))
		case "/files/iris-neoforge.jar":
			_, _ = w.Write(irisBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	root := t.TempDir()
	instMgr := instances.NewManager(root, instances.DefaultLauncherDefaults())
	inst, err := instMgr.Create("tes", "1.21.11", instances.LoaderNeoForge)
	if err != nil {
		t.Fatalf("Create instance: %v", err)
	}

	mgr := NewManager(root, instMgr)
	mgr.Modrinth = &ModrinthClient{
		BaseURL:            srv.URL,
		HTTPClient:         srv.Client(),
		DownloadHTTPClient: srv.Client(),
		DownloadRetryDelay: time.Millisecond,
		SkipHostValidation: true,
	}

	res, err := mgr.InstallShaderStack(context.Background(), inst.ID, EngineIris)
	if err != nil {
		t.Fatalf("InstallShaderStack: %v", err)
	}
	if fabricDownloads.Load() != 0 {
		t.Fatalf("fabric sodium must never be downloaded on NeoForge (got %d)", fabricDownloads.Load())
	}
	if sodiumDownloads.Load() != 1 {
		t.Fatalf("sodium should be downloaded once, got %d", sodiumDownloads.Load())
	}
	if len(res.Installed) != 2 {
		t.Fatalf("expected 2 installed mods (sodium + iris), got %d", len(res.Installed))
	}

	instDir, _ := instMgr.Dir(inst.ID)
	modsDir := filepath.Join(instDir, ".minecraft", "mods")
	if _, err := os.Stat(filepath.Join(modsDir, "sodium-fabric-0.8.14+mc1.21.11.jar")); !os.IsNotExist(err) {
		t.Fatal("sodium-fabric jar must not exist in NeoForge mods dir")
	}
	if _, err := os.Stat(filepath.Join(modsDir, "iris-neoforge-1.10.8+mc1.21.11.jar")); err != nil {
		t.Fatalf("iris-neoforge jar missing: %v", err)
	}
}

type depHelper []CatalogDependency

func (depHelper) toRaw(projectID, versionID string) []modrinthDependency {
	return []modrinthDependency{{
		ProjectID:      projectID,
		VersionID:      versionID,
		DependencyType: "required",
	}}
}

func TestDownloadToFileUsesSeparateClientAndRetries(t *testing.T) {
	payload := []byte("mod-jar-binary-payload-for-retry-test")
	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		// Stream slowly enough to exceed a tiny API HTTPClient.Timeout (30ms).
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			_, _ = w.Write(payload[:10])
			flusher.Flush()
			time.Sleep(60 * time.Millisecond)
			_, _ = w.Write(payload[10:])
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	client := &ModrinthClient{
		BaseURL:            srv.URL,
		HTTPClient:         &http.Client{Timeout: 30 * time.Millisecond}, // intentionally tiny API timeout
		DownloadRetryDelay: 5 * time.Millisecond,
		SkipHostValidation: true,
	}

	dest := filepath.Join(t.TempDir(), "mod.jar")
	written, got512, err := client.DownloadToFile(context.Background(), srv.URL+"/mod.jar", dest, sha512Hex(payload), "")
	if err != nil {
		t.Fatalf("DownloadToFile should succeed with separate download client + retry: %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts (1 retry), got %d", attempts.Load())
	}
	if written != int64(len(payload)) || got512 != sha512Hex(payload) {
		t.Fatalf("unexpected size/hash: written=%d hash=%s", written, got512)
	}
}
