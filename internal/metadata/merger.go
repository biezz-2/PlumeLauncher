package metadata

import (
	"reflect"
	"strings"
)

// MergeVersions merges a child VersionDetail with its parent (from inheritsFrom).
// Child fields take precedence; missing fields are filled from parent.
func MergeVersions(child, parent *VersionDetail) *VersionDetail {
	if parent == nil {
		result := *child
		result.Libraries = dedupeLibraries(child.Libraries)
		return &result
	}
	result := *child

	if result.AssetIndex.ID == "" {
		result.AssetIndex = parent.AssetIndex
	}
	if result.Assets == "" {
		result.Assets = parent.Assets
	}
	if result.JavaVersion.Component == "" {
		result.JavaVersion = parent.JavaVersion
	}
	if result.MainClass == "" {
		result.MainClass = parent.MainClass
	}
	if result.Type == "" {
		result.Type = parent.Type
	}
	if result.MinimumLauncherVersion == 0 {
		result.MinimumLauncherVersion = parent.MinimumLauncherVersion
	}
	if result.Downloads.Client == nil {
		result.Downloads.Client = parent.Downloads.Client
	}
	if result.Logging == nil {
		result.Logging = parent.Logging
	}

	// Merge arguments: child first, then parent
	if result.Arguments == nil && parent.Arguments != nil {
		result.Arguments = &Arguments{}
	}
	if parent.Arguments != nil {
		if result.Arguments == nil {
			result.Arguments = &Arguments{}
		}
		result.Arguments.Game = append(result.Arguments.Game, parent.Arguments.Game...)
		result.Arguments.JVM = append(result.Arguments.JVM, parent.Arguments.JVM...)
	}

	// Merge libraries: child first, parent appended.
	// Child libraries override parent libraries sharing the same Maven
	// group:artifact[:classifier][@ext] when neither carries legacy native
	// maps or OS rules, preventing conflicting versions on the JVM module path.
	combined := make([]Library, 0, len(child.Libraries)+len(parent.Libraries))
	combined = append(combined, child.Libraries...)
	combined = append(combined, parent.Libraries...)
	result.Libraries = dedupeLibraries(combined)

	// Clear InheritsFrom after merge
	result.InheritsFrom = ""

	return &result
}

// libraryArtifactKey returns a version-independent Maven identity key
// ("group:artifact:classifier:ext") for unconditional, non-native libraries.
// Legacy native entries and ruled libraries return ("", false) so callers
// preserve OS/classifier variants via exact DeepEqual matching.
func libraryArtifactKey(lib Library) (string, bool) {
	if len(lib.Natives) > 0 || len(lib.Rules) > 0 || lib.Name == "" {
		return "", false
	}
	name := lib.Name
	ext := "jar"
	if idx := strings.Index(name, "@"); idx != -1 {
		ext = name[idx+1:]
		name = name[:idx]
		if ext == "" {
			return "", false
		}
	}
	parts := strings.Split(name, ":")
	if len(parts) < 3 || len(parts) > 4 {
		return "", false
	}
	if parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", false
	}
	classifier := ""
	if len(parts) == 4 {
		classifier = parts[3]
	}
	return parts[0] + ":" + parts[1] + ":" + classifier + ":" + ext, true
}

func dedupeLibraries(libs []Library) []Library {
	if len(libs) == 0 {
		return nil
	}
	result := make([]Library, 0, len(libs))
	seenKeys := make(map[string]struct{}, len(libs))
	for _, lib := range libs {
		if key, ok := libraryArtifactKey(lib); ok {
			if _, dup := seenKeys[key]; dup {
				continue
			}
			seenKeys[key] = struct{}{}
			result = append(result, lib)
			continue
		}
		duplicate := false
		for _, existing := range result {
			if reflect.DeepEqual(existing, lib) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			result = append(result, lib)
		}
	}
	return result
}
