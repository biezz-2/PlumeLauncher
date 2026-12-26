package content

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"plumelauncher/internal/metadata"
	"plumelauncher/internal/security"
)

const (
	optiFineProfileFileName = "optifine.json"
	optiFineMainClass       = "net.minecraft.launchwrapper.Launch"
	optiFineTweakClass      = "optifine.OptiFineTweaker"
)

// OptiFineInspection describes what was detected inside a local OptiFine JAR.
type OptiFineInspection struct {
	Version           string
	FileName          string
	HasTweaker        bool
	HasInstaller      bool
	LaunchWrapperPath string // zip entry path if embedded
	LaunchWrapperName string
}

// InspectOptiFineJar validates that jarPath is an OptiFine JAR and discovers
// any bundled launchwrapper-of JAR inside it.
func InspectOptiFineJar(jarPath string) (*OptiFineInspection, error) {
	if strings.TrimSpace(jarPath) == "" {
		return nil, fmt.Errorf("OptiFine JAR path is required")
	}
	if !strings.EqualFold(filepath.Ext(jarPath), ".jar") {
		return nil, fmt.Errorf("OptiFine file must have a .jar extension")
	}
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return nil, fmt.Errorf("open OptiFine JAR: %w", err)
	}
	defer zr.Close()

	info := &OptiFineInspection{
		FileName: filepath.Base(jarPath),
		Version:  inferOptiFineVersion(filepath.Base(jarPath)),
	}
	hasOptiFineMarker := false
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, `/`)
		lower := strings.ToLower(name)
		switch {
		case name == "optifine/OptiFineTweaker.class":
			info.HasTweaker = true
			hasOptiFineMarker = true
		case name == "optifine/Installer.class":
			info.HasInstaller = true
			hasOptiFineMarker = true
		case strings.HasPrefix(lower, "optifine/") || strings.HasPrefix(lower, "net/optifine/"):
			hasOptiFineMarker = true
		}
		base := filepath.Base(name)
		if strings.HasPrefix(strings.ToLower(base), "launchwrapper-of") && strings.HasSuffix(strings.ToLower(base), ".jar") {
			info.LaunchWrapperPath = f.Name
			info.LaunchWrapperName = base
		}
	}
	if !hasOptiFineMarker {
		return nil, fmt.Errorf("file does not appear to be a valid OptiFine JAR")
	}
	return info, nil
}

func inferOptiFineVersion(fileName string) string {
	name := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	name = strings.TrimPrefix(name, "OptiFine_")
	name = strings.TrimPrefix(name, "preview_OptiFine_")
	name = strings.TrimSpace(name)
	if name == "" {
		return "custom"
	}
	return sanitizePathSegment(name)
}

func sanitizePathSegment(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r == '.' || r == '_' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	res := strings.Trim(b.String(), "._-")
	if res == "" {
		return "custom"
	}
	return res
}

// InstallOptiFineJar installs a user-supplied OptiFine JAR into an instance:
//   - On Vanilla instances: extracts OptiFine (and any bundled launchwrapper-of)
//     into <DataRoot>/libraries/optifine/... and writes <instanceDir>/optifine.json.
//   - On Forge instances: installs OptiFine into .minecraft/mods/ as a drop-in mod.
//   - On Fabric/Quilt instances: returns an error guiding the user to Iris + Sodium.
func InstallOptiFineJar(dataRoot, instanceDir, mcVersion, loader, jarPath string) (*OptiFineProfile, error) {
	switch strings.ToLower(strings.TrimSpace(loader)) {
	case "fabric", "quilt":
		return nil, fmt.Errorf("OptiFine is not compatible with %s; install Iris + Sodium or the OptiFine Parity pack instead", loader)
	}

	insp, err := InspectOptiFineJar(jarPath)
	if err != nil {
		return nil, err
	}

	if strings.EqualFold(loader, "forge") {
		modsDir := filepath.Join(instanceDir, ".minecraft", "mods")
		if err := os.MkdirAll(modsDir, 0o755); err != nil {
			return nil, fmt.Errorf("create mods dir: %w", err)
		}
		destName := sanitizeFileName(insp.FileName)
		destPath, err := security.ResolveUnderRoot(modsDir, destName)
		if err != nil {
			return nil, err
		}
		if err := copyFileAtomic(jarPath, destPath); err != nil {
			return nil, err
		}
		profile := &OptiFineProfile{
			Version:     insp.Version,
			MCVersion:   mcVersion,
			Mode:        "forge-mod",
			FileName:    destName,
			InstalledAt: time.Now().UTC(),
		}
		if err := saveOptiFineProfile(instanceDir, profile); err != nil {
			return nil, err
		}
		return profile, nil
	}

	// Standalone Vanilla installation into shared libraries/optifine/...
	libRoot := filepath.Join(dataRoot, metadata.ResolveLibraryDir())
	ofRelPath := fmt.Sprintf("optifine/OptiFine/%s/OptiFine-%s.jar", insp.Version, insp.Version)
	ofAbsPath, err := security.ResolveUnderRoot(libRoot, ofRelPath)
	if err != nil {
		return nil, err
	}
	if err := copyFileAtomic(jarPath, ofAbsPath); err != nil {
		return nil, fmt.Errorf("copy OptiFine library: %w", err)
	}

	var lwRelPath string
	if insp.LaunchWrapperPath != "" {
		lwVer := sanitizePathSegment(strings.TrimSuffix(strings.TrimPrefix(insp.LaunchWrapperName, "launchwrapper-of-"), ".jar"))
		lwRelPath = fmt.Sprintf("optifine/launchwrapper-of/%s/%s", lwVer, sanitizeFileName(insp.LaunchWrapperName))
		lwAbsPath, err := security.ResolveUnderRoot(libRoot, lwRelPath)
		if err != nil {
			return nil, err
		}
		if err := extractZipEntry(jarPath, insp.LaunchWrapperPath, lwAbsPath); err != nil {
			return nil, fmt.Errorf("extract launchwrapper-of: %w", err)
		}
	}

	profile := &OptiFineProfile{
		Version:           insp.Version,
		MCVersion:         mcVersion,
		Mode:              "standalone",
		FileName:          insp.FileName,
		LibraryPath:       ofRelPath,
		LaunchWrapperPath: lwRelPath,
		MainClass:         optiFineMainClass,
		TweakClass:        optiFineTweakClass,
		InstalledAt:       time.Now().UTC(),
	}
	if err := saveOptiFineProfile(instanceDir, profile); err != nil {
		return nil, err
	}
	return profile, nil
}

// LoadOptiFineProfile returns the OptiFine profile for an instance, or nil if absent.
func LoadOptiFineProfile(instanceDir string) (*OptiFineProfile, error) {
	path := filepath.Join(instanceDir, optiFineProfileFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var p OptiFineProfile
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// RemoveOptiFine removes the OptiFine profile (and Forge drop-in JAR if present).
func RemoveOptiFine(instanceDir string) error {
	profile, err := LoadOptiFineProfile(instanceDir)
	if err != nil {
		return err
	}
	if profile != nil && profile.Mode == "forge-mod" && profile.FileName != "" {
		modsDir := filepath.Join(instanceDir, ".minecraft", "mods")
		if target, rErr := security.ResolveUnderRoot(modsDir, profile.FileName); rErr == nil {
			_ = os.Remove(target)
		}
	}
	err = os.Remove(filepath.Join(instanceDir, optiFineProfileFileName))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// ApplyOptiFineOverlay injects standalone OptiFine libraries, LaunchWrapper
// MainClass, and --tweakClass game arguments into a resolved VersionDetail.
func ApplyOptiFineOverlay(detail *metadata.VersionDetail, dataRoot, instanceDir string) error {
	if detail == nil || instanceDir == "" {
		return nil
	}
	profile, err := LoadOptiFineProfile(instanceDir)
	if err != nil {
		return err
	}
	if profile == nil || profile.Mode != "standalone" {
		return nil
	}

	libRoot := filepath.Join(dataRoot, metadata.ResolveLibraryDir())
	ofAbs, err := security.ResolveUnderRoot(libRoot, profile.LibraryPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(ofAbs); err != nil {
		return fmt.Errorf("OptiFine library missing: %w", err)
	}

	injected := []metadata.Library{
		{
			Name: "optifine:OptiFine:" + profile.Version,
			Downloads: &metadata.LibraryDownloads{
				Artifact: metadata.DownloadInfo{
					Path: profile.LibraryPath,
				},
			},
		},
	}

	if profile.LaunchWrapperPath != "" {
		lwAbs, err := security.ResolveUnderRoot(libRoot, profile.LaunchWrapperPath)
		if err != nil {
			return err
		}
		if _, err := os.Stat(lwAbs); err == nil {
			injected = append(injected, metadata.Library{
				Name: "optifine:launchwrapper-of:" + profile.Version,
				Downloads: &metadata.LibraryDownloads{
					Artifact: metadata.DownloadInfo{
						Path: profile.LaunchWrapperPath,
					},
				},
			})
		}
	}

	detail.Libraries = append(injected, detail.Libraries...)
	if profile.MainClass != "" {
		detail.MainClass = profile.MainClass
	} else {
		detail.MainClass = optiFineMainClass
	}

	tweakClass := profile.TweakClass
	if tweakClass == "" {
		tweakClass = optiFineTweakClass
	}

	if detail.Arguments == nil {
		detail.Arguments = &metadata.Arguments{}
	}
	detail.Arguments.Game = append(detail.Arguments.Game,
		metadata.Argument{StringValue: "--tweakClass"},
		metadata.Argument{StringValue: tweakClass},
	)
	return nil
}

func saveOptiFineProfile(instanceDir string, profile *OptiFineProfile) error {
	data, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(instanceDir, optiFineProfileFileName), data)
}

func extractZipEntry(zipPath, entryName, destPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.Name != entryName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()

		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		part := destPath + ".part"
		out, err := os.Create(part)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(part)
			return copyErr
		}
		if closeErr != nil {
			_ = os.Remove(part)
			return closeErr
		}
		return os.Rename(part, destPath)
	}
	return fmt.Errorf("entry %q not found in archive", entryName)
}
