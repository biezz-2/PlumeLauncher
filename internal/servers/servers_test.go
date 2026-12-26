package servers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagerCRUDAndSyncFiles(t *testing.T) {
	root := t.TempDir()
	mgr := NewManager(root)

	cfg := DefaultServerConfig("Survival SMP")
	cfg.Port = 25570
	cfg.OnlineMode = false
	cfg.EULAAccepted = true

	srv, err := mgr.Create("Survival SMP", EnginePaper, "1.21.4", "latest", cfg)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if srv.ID == "" || srv.State != StateNotInstalled {
		t.Fatalf("unexpected server: %#v", srv)
	}

	dir, err := mgr.Dir(srv.ID)
	if err != nil {
		t.Fatalf("Dir failed: %v", err)
	}
	eulaBytes, err := os.ReadFile(filepath.Join(dir, "eula.txt"))
	if err != nil || !strings.Contains(string(eulaBytes), "eula=true") {
		t.Fatalf("unexpected eula.txt: %q err=%v", string(eulaBytes), err)
	}
	propsBytes, err := os.ReadFile(filepath.Join(dir, "server.properties"))
	if err != nil {
		t.Fatalf("read server.properties: %v", err)
	}
	props := string(propsBytes)
	if !strings.Contains(props, "server-port=25570") || !strings.Contains(props, "online-mode=false") {
		t.Fatalf("unexpected server.properties:\n%s", props)
	}

	// Preserve user custom property across Update
	customProps := props + "level-seed=plume-seed-123\n"
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(customProps), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.Config.MaxPlayers = 50
	if err := mgr.Update(srv); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	propsAfter, _ := os.ReadFile(filepath.Join(dir, "server.properties"))
	if !strings.Contains(string(propsAfter), "level-seed=plume-seed-123") || !strings.Contains(string(propsAfter), "max-players=50") {
		t.Fatalf("custom property lost or max-players not updated:\n%s", string(propsAfter))
	}

	list, err := mgr.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 server, got %d err=%v", len(list), err)
	}

	if err := mgr.Delete(srv.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	listAfter, _ := mgr.List()
	if len(listAfter) != 0 {
		t.Fatalf("expected 0 servers after delete, got %d", len(listAfter))
	}
}

func TestBuildServerArgs(t *testing.T) {
	srv := &Server{
		ID:        "srv-1",
		Engine:    EnginePaper,
		LaunchJar: "server.jar",
		Config: ServerConfig{
			MinRamMB:     1024,
			MaxRamMB:     4096,
			JVMArgs:      "-XX:+UseG1GC -agentlib:jdwp=transport=dt_socket",
			EULAAccepted: false,
		},
	}
	if _, err := BuildServerArgs(srv); err == nil {
		t.Fatal("expected EULA rejection")
	}

	srv.Config.EULAAccepted = true
	args, err := BuildServerArgs(srv)
	if err != nil {
		t.Fatalf("BuildServerArgs failed: %v", err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-Xms1024M -Xmx4096M -XX:+UseG1GC -jar server.jar nogui") {
		t.Fatalf("unexpected jar args: %q", joined)
	}
	if strings.Contains(joined, "-agentlib") {
		t.Fatalf("unsafe JVM arg was not sanitized: %q", joined)
	}

	// Modern Forge/NeoForge @argsFile
	srv.LaunchJar = ""
	srv.ArgsFile = "libraries/net/neoforged/neoforge/21.1.90/unix_args.txt"
	args2, err := BuildServerArgs(srv)
	if err != nil {
		t.Fatalf("BuildServerArgs argsFile failed: %v", err)
	}
	if !strings.Contains(strings.Join(args2, " "), "@libraries") {
		t.Fatalf("expected @argsFile launch arg, got %v", args2)
	}
}
