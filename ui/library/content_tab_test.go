package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"plumelauncher/internal/instances"
	"plumelauncher/internal/services"
	"plumelauncher/ui/appmodel"

	"github.com/egoist/mygo/ui"
)

func TestDetailContentTabsSwitchAndShowShaderEngines(t *testing.T) {
	dataRoot := t.TempDir()
	instMgr := instances.NewManager(dataRoot, instances.DefaultLauncherDefaults())
	inst, err := instMgr.CreateWithLoaderVersion("Fabric Visuals", "1.21.1", instances.LoaderFabric, "0.16.10")
	if err != nil {
		t.Fatal(err)
	}
	instDir, err := instMgr.Dir(inst.ID)
	if err != nil {
		t.Fatal(err)
	}
	modsDir := filepath.Join(instDir, ".minecraft", "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modsDir, "iris-1.8.0.jar"), []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := appmodel.NewApp()
	a.Instances = instMgr
	a.Content = services.NewContentService(dataRoot, instMgr)
	inst.State = instances.StateReady
	inst.CreatedAt = time.Now()
	a.SetInstances([]instances.Instance{*inst})

	tt := ui.NewTester(func() { View(a) }, 1600, 900)
	if err := tt.Click("Instance settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if err := tt.Click("Mods"); err != nil {
		t.Fatalf("click Mods tab: %v texts=%q", err, tt.Texts())
	}
	tt.Frame()

	if !tt.HasText("Shader & Optimization Engine") {
		t.Fatalf("expected shader engine bar on Mods tab, texts=%q", tt.Texts())
	}
	if !tt.HasText("Install Iris + Sodium") {
		t.Fatalf("expected Iris + Sodium quick install on Fabric instance, texts=%q", tt.Texts())
	}

	if err := tt.Click("Shaders"); err != nil {
		t.Fatalf("click Shaders tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Browse Modrinth") {
		t.Fatalf("expected Browse Modrinth section on Shaders tab, texts=%q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}
