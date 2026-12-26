package metadata

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"plumelauncher/internal/security"
)

func TestResolveMavenPathExtended(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"com.mojang:logging:1.0.0", "com/mojang/logging/1.0.0/logging-1.0.0.jar"},
		{"net.minecraftforge:forge:1.20.1-47.3.0:universal", "net/minecraftforge/forge/1.20.1-47.3.0/forge-1.20.1-47.3.0-universal.jar"},
		{"net.neoforged:neoform:1.21.1-20240808@zip", "net/neoforged/neoform/1.21.1-20240808/neoform-1.21.1-20240808.zip"},
		{"net.minecraftforge:forge:1.20.1-47.3.0:client@lzma", "net/minecraftforge/forge/1.20.1-47.3.0/forge-1.20.1-47.3.0-client.lzma"},
		{"invalid", ""},
		{"a:b", ""},
	}
	for _, tc := range cases {
		if got := ResolveMavenPath(tc.in); got != tc.want {
			t.Errorf("ResolveMavenPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNeoForgeMCVersion(t *testing.T) {
	cases := []struct {
		in     string
		wantMC string
		wantOK bool
	}{
		{"1.20.1-47.1.106", "1.20.1", true},
		{"20.4.237", "1.20.4", true},
		{"21.0.14-beta", "1.21", true},
		{"21.1.90", "1.21.1", true},
		{"26.4.0.15-beta", "26.4", true},
		{"26.4.1.5-beta", "26.4.1", true},
		{"0.25w14craftmine.3-beta", "", false},
	}
	for _, tc := range cases {
		got, ok := NeoForgeMCVersion(tc.in)
		if ok != tc.wantOK || got != tc.wantMC {
			t.Errorf("NeoForgeMCVersion(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.wantMC, tc.wantOK)
		}
	}
}

func TestInstallerURLsTrusted(t *testing.T) {
	urls := []string{
		ForgeInstallerURL("1.20.1", "47.3.0"),
		NeoForgeInstallerURL("1.21.1", "21.1.90"),
		NeoForgeInstallerURL("1.20.1", "47.1.106"),
	}
	for _, u := range urls {
		if err := security.ValidateArtifactURL(u); err != nil {
			t.Errorf("ValidateArtifactURL(%q) failed: %v", u, err)
		}
	}
}

func TestParseInstallerJARModernAndLegacy(t *testing.T) {
	tmp := t.TempDir()

	// Modern spec-1 installer
	modernPath := filepath.Join(tmp, "modern-installer.jar")
	createZip(t, modernPath, map[string]string{
		"install_profile.json": `{"spec":1,"profile":"NeoForge","version":"neoforge-21.1.90","minecraft":"1.21.1","libraries":[{"name":"net.neoforged:installertools:2.1.2"}],"processors":[{"sides":["client"],"jar":"net.neoforged:installertools:2.1.2","args":["--task","EXTRACT"]}]}`,
		"version.json":         `{"id":"neoforge-21.1.90","inheritsFrom":"1.21.1","mainClass":"cpw.mods.bootstraplauncher.BootstrapLauncher","libraries":[{"name":"net.neoforged:neoforge:21.1.90:universal"}]}`,
	})
	detail, profile, err := parseInstallerJAR(modernPath, neoForgeMavenBaseURL)
	if err != nil {
		t.Fatalf("parse modern installer: %v", err)
	}
	if detail.MainClass != "cpw.mods.bootstraplauncher.BootstrapLauncher" {
		t.Fatalf("unexpected mainClass: %q", detail.MainClass)
	}
	if profile == nil || len(profile.Processors) != 1 {
		t.Fatalf("expected 1 processor, got %#v", profile)
	}
	if len(detail.Libraries) != 1 || detail.Libraries[0].Downloads == nil || detail.Libraries[0].Downloads.Artifact.Path != "net/neoforged/neoforge/21.1.90/neoforge-21.1.90-universal.jar" {
		t.Fatalf("unexpected normalized library: %#v", detail.Libraries)
	}

	// Legacy spec-0 installer
	legacyPath := filepath.Join(tmp, "legacy-installer.jar")
	createZip(t, legacyPath, map[string]string{
		"install_profile.json": `{"install":{"target":"1.12.2-forge-14.23.5.2859","path":"net.minecraftforge:forge:1.12.2-14.23.5.2859","filePath":"forge-universal.jar","minecraft":"1.12.2"},"versionInfo":{"id":"1.12.2-forge-14.23.5.2859","inheritsFrom":"1.12.2","mainClass":"net.minecraft.launchwrapper.Launch","libraries":[{"name":"net.minecraftforge:forge:1.12.2-14.23.5.2859"}]}}`,
		"forge-universal.jar":  "fake-jar-bytes",
	})
	legacyDetail, legacyProfile, err := parseInstallerJAR(legacyPath, forgeMavenBaseURL)
	if err != nil {
		t.Fatalf("parse legacy installer: %v", err)
	}
	if legacyDetail.MainClass != "net.minecraft.launchwrapper.Launch" {
		t.Fatalf("unexpected legacy mainClass: %q", legacyDetail.MainClass)
	}
	if legacyProfile == nil || legacyProfile.Install == nil || legacyProfile.Install.FilePath != "forge-universal.jar" {
		t.Fatalf("unexpected legacy profile: %#v", legacyProfile)
	}
}

func createZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePlanIncludesProcessorLibrariesSeparately(t *testing.T) {
	detail := VersionDetail{
		ID: "1.21.11-forge-61.2.6",
		Libraries: []Library{
			{
				Name: "net.sf.jopt-simple:jopt-simple:5.0.4",
				Downloads: &LibraryDownloads{Artifact: DownloadInfo{
					Path: "net/sf/jopt-simple/jopt-simple/5.0.4/jopt-simple-5.0.4.jar",
					URL:  "https://libraries.minecraft.net/net/sf/jopt-simple/jopt-simple/5.0.4/jopt-simple-5.0.4.jar",
				}},
			},
		},
		ProcessorLibraries: []Library{
			{
				Name: "net.sf.jopt-simple:jopt-simple:6.0-alpha-3",
				Downloads: &LibraryDownloads{Artifact: DownloadInfo{
					Path: "net/sf/jopt-simple/jopt-simple/6.0-alpha-3/jopt-simple-6.0-alpha-3.jar",
					URL:  "https://maven.minecraftforge.net/net/sf/jopt-simple/jopt-simple/6.0-alpha-3/jopt-simple-6.0-alpha-3.jar",
				}},
			},
		},
	}
	plan := ResolvePlan(detail, SystemInfo{OS: "windows", Arch: "x64"})
	var foundRuntime, foundProc bool
	for _, a := range plan.Artifacts {
		if a.Path == "libraries/net/sf/jopt-simple/jopt-simple/5.0.4/jopt-simple-5.0.4.jar" {
			foundRuntime = true
		}
		if a.Path == "libraries/net/sf/jopt-simple/jopt-simple/6.0-alpha-3/jopt-simple-6.0-alpha-3.jar" {
			foundProc = true
		}
	}
	if !foundRuntime || !foundProc {
		t.Fatalf("ResolvePlan missing artifacts: runtime=%v proc=%v", foundRuntime, foundProc)
	}
}
