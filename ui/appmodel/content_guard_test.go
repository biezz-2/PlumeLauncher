package appmodel

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"plumelauncher/internal/content"
	"plumelauncher/internal/instances"
	"plumelauncher/internal/services"
)

func TestContentInstallErrorDoesNotLeakAcrossTabs(t *testing.T) {
	unblock := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-unblock
		http.Error(w, "upstream failure", http.StatusBadGateway)
	}))
	defer srv.Close()

	root := t.TempDir()
	instMgr := instances.NewManager(root, instances.DefaultLauncherDefaults())
	inst, err := instMgr.Create("tes", "1.21.11", instances.LoaderNeoForge)
	if err != nil {
		t.Fatalf("Create instance: %v", err)
	}

	a := NewApp()
	a.Post = func(fn func()) { fn() }
	a.Content = services.NewContentService(root, instMgr)
	a.Content.Manager.Modrinth = &content.ModrinthClient{
		BaseURL:            srv.URL,
		HTTPClient:         srv.Client(),
		DownloadHTTPClient: srv.Client(),
		DownloadRetryDelay: time.Millisecond,
		SkipHostValidation: true,
	}

	a.Detail.Update(func(d DetailState) DetailState {
		d.ID = inst.ID
		return d
	})
	a.ResetContentForInstance(inst.ID)

	// Start installing Iris + Sodium on the Mods tab.
	a.InstallShaderEngine(content.EngineIris)
	if got := a.ContentState.Peek().Installing; got == "" {
		t.Fatal("expected Installing indicator while shader stack install is in flight")
	}

	// Switch to Datapacks tab before the Mods request fails.
	a.LoadContent(content.KindDatapack)
	if got := a.ContentState.Peek().Kind; got != content.KindDatapack {
		t.Fatalf("expected active tab Datapacks, got %q", got)
	}

	// Release the failing Mods request and give the goroutine time to complete.
	close(unblock)
	time.Sleep(100 * time.Millisecond)

	st := a.ContentState.Peek()
	if st.Kind != content.KindDatapack {
		t.Fatalf("active tab changed unexpectedly to %q", st.Kind)
	}
	if st.Error != "" {
		t.Fatalf("Mods install error leaked onto Datapacks tab: %q", st.Error)
	}
	if st.Installing != "" {
		t.Fatalf("Mods installing banner leaked onto Datapacks tab: %q", st.Installing)
	}
}
