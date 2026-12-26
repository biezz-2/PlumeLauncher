package content

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"plumelauncher/internal/instances"
	"plumelauncher/internal/launch"
	"plumelauncher/internal/metadata"
)

func TestModrinthSearchAndInstallWithDependencies(t *testing.T) {
	dataRoot := t.TempDir()
	instMgr := instances.NewManager(dataRoot, instances.DefaultLauncherDefaults())
	inst, err := instMgr.CreateWithLoaderVersion("Fabric Shaders", "1.21.1", instances.LoaderFabric, "0.16.10")
	if err != nil {
		t.Fatal(err)
	}

	irisBytes := []byte("fake-iris-jar-content")
	sodiumBytes := []byte("fake-sodium-jar-content")
	irisHash := sha512Hex(irisBytes)
	sodiumHash := sha512Hex(sodiumBytes)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{
					{
						"project_id":   "YL57xq9U",
						"slug":         "iris",
						"title":        "Iris Shaders",
						"description":  "Modern shader mod for Minecraft",
						"author":       "coderbot",
						"downloads":    50000000,
						"project_type": "mod",
						"categories":   []string{"fabric"},
						"versions":     []string{"1.21.1"},
					},
				},
			})
		case "/project/iris/version", "/project/YL57xq9U/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":             "ver-iris-1",
					"project_id":     "YL57xq9U",
					"name":           "Iris 1.8.0",
					"version_number": "1.8.0",
					"game_versions":  []string{"1.21.1"},
					"loaders":        []string{"fabric"},
					"files": []map[string]any{
						{
							"url":      srv.URL + "/files/iris-1.8.0.jar",
							"filename": "iris-1.8.0.jar",
							"primary":  true,
							"size":     len(irisBytes),
							"hashes":   map[string]string{"sha512": irisHash},
						},
					},
					"dependencies": []map[string]any{
						{"project_id": "AANobbMI", "dependency_type": "required"},
					},
				},
			})
		case "/project/sodium/version", "/project/AANobbMI/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":             "ver-sodium-1",
					"project_id":     "AANobbMI",
					"name":           "Sodium 0.6.0",
					"version_number": "0.6.0",
					"game_versions":  []string{"1.21.1"},
					"loaders":        []string{"fabric"},
					"files": []map[string]any{
						{
							"url":      srv.URL + "/files/sodium-0.6.0.jar",
							"filename": "sodium-0.6.0.jar",
							"primary":  true,
							"size":     len(sodiumBytes),
							"hashes":   map[string]string{"sha512": sodiumHash},
						},
					},
				},
			})
		case "/files/iris-1.8.0.jar":
			_, _ = w.Write(irisBytes)
		case "/files/sodium-0.6.0.jar":
			_, _ = w.Write(sodiumBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(dataRoot, instMgr)
	mgr.Modrinth = &ModrinthClient{
		BaseURL:            srv.URL,
		HTTPClient:         srv.Client(),
		SkipHostValidation: true,
	}

	hits, err := mgr.Search(context.Background(), inst.ID, KindMod, "iris", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(hits) != 1 || hits[0].Slug != "iris" {
		t.Fatalf("unexpected search hits: %+v", hits)
	}

	res, err := mgr.InstallFromModrinth(context.Background(), inst.ID, KindMod, "", "iris", "")
	if err != nil {
		t.Fatalf("InstallFromModrinth: %v", err)
	}
	if len(res.Installed) != 2 {
		t.Fatalf("expected 2 installed mods (iris + required sodium), got %d: %+v", len(res.Installed), res.Installed)
	}

	snap, err := mgr.List(inst.ID, KindMod, "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("expected 2 listed mods, got %d", len(snap.Items))
	}
	if snap.Conflicts.HasConflict {
		t.Fatalf("did not expect conflict for iris+sodium: %+v", snap.Conflicts)
	}
}

func TestContentLifecycleToggleDeleteImportAndDatapackSafety(t *testing.T) {
	dataRoot := t.TempDir()
	instMgr := instances.NewManager(dataRoot, instances.DefaultLauncherDefaults())
	inst, err := instMgr.Create("Survival", "1.21.1", instances.LoaderVanilla)
	if err != nil {
		t.Fatal(err)
	}
	instDir, err := instMgr.Dir(inst.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Create a local shader zip and import it.
	srcZip := filepath.Join(t.TempDir(), "BSL_v8.zip")
	if err := os.WriteFile(srcZip, []byte("zip-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(dataRoot, instMgr)
	item, err := mgr.ImportLocal(inst.ID, KindShader, "", srcZip)
	if err != nil {
		t.Fatalf("ImportLocal: %v", err)
	}
	if !item.Enabled || item.FileName != "BSL_v8.zip" {
		t.Fatalf("unexpected imported item: %+v", item)
	}

	// Disable -> .disabled
	disabled, err := mgr.Toggle(inst.ID, KindShader, "", "BSL_v8.zip", false)
	if err != nil {
		t.Fatalf("Toggle disable: %v", err)
	}
	if disabled.Enabled || disabled.FileName != "BSL_v8.zip.disabled" {
		t.Fatalf("expected disabled item, got %+v", disabled)
	}

	// Re-enable -> original name
	enabled, err := mgr.Toggle(inst.ID, KindShader, "", "BSL_v8.zip.disabled", true)
	if err != nil {
		t.Fatalf("Toggle enable: %v", err)
	}
	if !enabled.Enabled || enabled.FileName != "BSL_v8.zip" {
		t.Fatalf("expected enabled item, got %+v", enabled)
	}

	// Delete
	if err := mgr.Delete(inst.ID, KindShader, "", "BSL_v8.zip"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	snap, err := mgr.List(inst.ID, KindShader, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Items) != 0 {
		t.Fatalf("expected 0 shaders after delete, got %d", len(snap.Items))
	}

	// Datapack world traversal rejection
	if _, err := ContentDir(instDir, KindDatapack, "../escape"); err == nil {
		t.Fatal("expected traversal error for invalid world name")
	}
}

func TestOptiFineStandaloneInstallOverlayAndConflictDetection(t *testing.T) {
	dataRoot := t.TempDir()
	instMgr := instances.NewManager(dataRoot, instances.DefaultLauncherDefaults())
	inst, err := instMgr.Create("Vanilla OF", "1.21.1", instances.LoaderVanilla)
	if err != nil {
		t.Fatal(err)
	}
	instDir, err := instMgr.Dir(inst.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Build a minimal valid OptiFine JAR with embedded launchwrapper-of.
	ofJar := filepath.Join(t.TempDir(), "OptiFine_1.21.1_HD_U_J1.jar")
	createMockOptiFineJar(t, ofJar)

	mgr := NewManager(dataRoot, instMgr)
	profile, err := mgr.InstallOptiFine(inst.ID, ofJar)
	if err != nil {
		t.Fatalf("InstallOptiFine: %v", err)
	}
	if profile.Mode != "standalone" || profile.LaunchWrapperPath == "" {
		t.Fatalf("unexpected OptiFine profile: %+v", profile)
	}

	detail := &metadata.VersionDetail{
		ID:        "1.21.1",
		MainClass: "net.minecraft.client.main.Main",
		Arguments: &metadata.Arguments{
			JVM:  []metadata.Argument{{StringValue: "-cp"}, {StringValue: "${classpath}"}},
			Game: []metadata.Argument{{StringValue: "--username"}, {StringValue: "${auth_player_name}"}},
		},
	}
	if err := ApplyOptiFineOverlay(detail, dataRoot, instDir); err != nil {
		t.Fatalf("ApplyOptiFineOverlay: %v", err)
	}
	if detail.MainClass != optiFineMainClass {
		t.Fatalf("MainClass = %q, want %q", detail.MainClass, optiFineMainClass)
	}

	args, err := launch.BuildArguments(*detail, launch.Options{
		PlayerName:    "Steve",
		UUID:          "00000000-0000-0000-0000-000000000000",
		AccessToken:   "token",
		UserType:      "offline",
		VersionID:     inst.ID,
		MCVersion:     "1.21.1",
		GameDir:       filepath.Join(instDir, ".minecraft"),
		ClasspathRoot: dataRoot,
		AssetsDir:     filepath.Join(dataRoot, "assets"),
	})
	if err != nil {
		t.Fatalf("BuildArguments: %v", err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "OptiFine-") || !strings.Contains(joined, "launchwrapper-of") {
		t.Fatalf("classpath missing OptiFine or launchwrapper: %s", joined)
	}
	if !strings.Contains(joined, "--tweakClass "+optiFineTweakClass) {
		t.Fatalf("game args missing OptiFine tweakClass: %s", joined)
	}

	// Conflict guard should flag OptiFine + Sodium.
	conflict := DetectConflicts([]InstalledItem{
		{FileName: "sodium-0.6.0.jar", DisplayName: "Sodium", Enabled: true},
	}, profile)
	if !conflict.HasConflict {
		t.Fatal("expected conflict between OptiFine and Sodium")
	}
}

func createMockOptiFineJar(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	w1, err := zw.Create("optifine/OptiFineTweaker.class")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w1.Write([]byte("mock-class"))

	w2, err := zw.Create("launchwrapper-of-2.3.jar")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w2.Write([]byte("mock-launchwrapper"))

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func sha512Hex(data []byte) string {
	sum := sha512.Sum512(data)
	return hex.EncodeToString(sum[:])
}
