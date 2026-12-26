package appmodel

import (
	"context"
	"fmt"
	"strings"

	"plumelauncher/internal/content"

	"github.com/egoist/mygo/ui"
)

// ContentState holds the active content manager tab state for DetailSheet.
type ContentState struct {
	InstanceID           string
	Kind                 content.ContentKind
	Items                []content.InstalledItem
	Worlds               []string
	SelectedWorld        string
	OptiFine             *content.OptiFineProfile
	Conflicts            content.ConflictReport
	SearchQuery          string
	Sort                 string
	SearchResults        []content.CatalogItem
	SelectedProjectID    string
	SelectedProjectTitle string
	Versions             []content.CatalogVersion
	LoadingVersions      bool
	SelectedVersionID    string
	Searching            bool
	Loading              bool
	Installing           string
	Status               string
	Error                string
	Revision             int
}

// InitContent initializes the ContentState signal. Call from NewApp.
func (a *App) InitContent() {
	a.ContentState = ui.NewSignalFunc(ContentState{
		Kind: content.KindMod,
		Sort: content.SortRelevance,
	}, func(x, y ContentState) bool {
		return x.Revision == y.Revision
	})
}

func (a *App) updateContent(fn func(*ContentState)) {
	a.ContentState.Update(func(v ContentState) ContentState {
		fn(&v)
		v.Revision++
		return v
	})
}

// ResetContentForInstance clears content state when switching instances.
func (a *App) ResetContentForInstance(instanceID string) {
	a.updateContent(func(v *ContentState) {
		v.InstanceID = instanceID
		v.Kind = content.KindMod
		v.Items = nil
		v.Worlds = nil
		v.SelectedWorld = ""
		v.OptiFine = nil
		v.Conflicts = content.ConflictReport{}
		v.SearchQuery = ""
		v.Sort = content.SortRelevance
		v.SearchResults = nil
		v.SelectedProjectID = ""
		v.SelectedProjectTitle = ""
		v.Versions = nil
		v.LoadingVersions = false
		v.SelectedVersionID = ""
		v.Searching = false
		v.Loading = false
		v.Installing = ""
		v.Status = ""
		v.Error = ""
	})
}

// LoadContent refreshes installed content items for the current DetailSheet instance.
func (a *App) LoadContent(kind content.ContentKind) {
	instID := a.Detail.Peek().ID
	if instID == "" {
		return
	}
	world := a.ContentState.Peek().SelectedWorld
	if a.ContentState.Peek().Kind != kind {
		a.updateContent(func(v *ContentState) {
			v.InstanceID = instID
			v.Kind = kind
			v.SearchResults = nil
			v.SelectedProjectID = ""
			v.SelectedProjectTitle = ""
			v.Versions = nil
			v.SelectedVersionID = ""
			v.LoadingVersions = false
			v.Searching = false
			v.Installing = ""
			v.Status = ""
			v.Error = ""
		})
	}
	if a.Content == nil {
		return
	}
	a.updateContent(func(v *ContentState) {
		v.InstanceID = instID
		v.Kind = kind
		v.Loading = true
		v.Error = ""
	})
	go func() {
		snap, err := a.Content.ListContent(instID, kind, world)
		a.post(func() {
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind {
					return
				}
				v.Loading = false
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.Items = snap.Items
				v.Worlds = snap.Worlds
				v.SelectedWorld = snap.SelectedWorld
				v.OptiFine = snap.OptiFine
				v.Conflicts = snap.Conflicts
			})
		})
	}()
}

// SelectDatapackWorld switches the target world for datapack management.
func (a *App) SelectDatapackWorld(world string) {
	a.updateContent(func(v *ContentState) {
		v.SelectedWorld = world
	})
	a.LoadContent(content.KindDatapack)
}

// SetContentSearchQuery updates the Modrinth search box value.
func (a *App) SetContentSearchQuery(q string) {
	a.updateContent(func(v *ContentState) {
		v.SearchQuery = q
	})
}

// SetContentSort changes the Modrinth sort order and re-runs the search if results are visible.
func (a *App) SetContentSort(sort string) {
	norm := content.NormalizeSort(sort)
	hadResults := len(a.ContentState.Peek().SearchResults) > 0 || strings.TrimSpace(a.ContentState.Peek().SearchQuery) != ""
	a.updateContent(func(v *ContentState) {
		v.Sort = norm
	})
	if hadResults {
		a.SearchContentCatalog()
	}
}

// SearchContentCatalog searches Modrinth for the current tab's content kind.
func (a *App) SearchContentCatalog() {
	if a.Content == nil {
		return
	}
	st := a.ContentState.Peek()
	instID := a.Detail.Peek().ID
	kind := st.Kind
	query := strings.TrimSpace(st.SearchQuery)
	sort := content.NormalizeSort(st.Sort)
	if instID == "" || kind == "" {
		return
	}
	a.updateContent(func(v *ContentState) {
		v.Searching = true
		v.Error = ""
		v.Status = ""
		v.SelectedProjectID = ""
		v.SelectedProjectTitle = ""
		v.Versions = nil
		v.SelectedVersionID = ""
	})
	go func() {
		items, err := a.Content.SearchCatalogSorted(context.Background(), instID, kind, query, sort)
		a.post(func() {
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind {
					return
				}
				v.Searching = false
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.SearchResults = items
			})
		})
	}()
}

// LoadCatalogVersions loads compatible Modrinth versions for a catalog project so the user can pick one.
func (a *App) LoadCatalogVersions(projectID, title string) {
	if a.Content == nil || projectID == "" {
		return
	}
	st := a.ContentState.Peek()
	if st.SelectedProjectID == projectID && !st.LoadingVersions {
		// Toggle closed
		a.updateContent(func(v *ContentState) {
			v.SelectedProjectID = ""
			v.SelectedProjectTitle = ""
			v.Versions = nil
			v.SelectedVersionID = ""
		})
		return
	}
	instID := a.Detail.Peek().ID
	kind := st.Kind
	if instID == "" {
		return
	}
	a.updateContent(func(v *ContentState) {
		v.SelectedProjectID = projectID
		v.SelectedProjectTitle = title
		v.Versions = nil
		v.SelectedVersionID = ""
		v.LoadingVersions = true
		v.Error = ""
	})
	go func() {
		versions, err := a.Content.ListCatalogVersions(context.Background(), instID, kind, projectID)
		a.post(func() {
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind || v.SelectedProjectID != projectID {
					return
				}
				v.LoadingVersions = false
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.Versions = versions
				if len(versions) > 0 {
					v.SelectedVersionID = versions[0].ID
				}
			})
		})
	}()
}

// SelectCatalogVersion selects a specific version ID in the version picker.
func (a *App) SelectCatalogVersion(versionID string) {
	a.updateContent(func(v *ContentState) {
		v.SelectedVersionID = versionID
	})
}

// InstallCatalogItem downloads and installs the latest compatible Modrinth version for a project.
func (a *App) InstallCatalogItem(projectID, title string) {
	a.InstallCatalogVersion(projectID, title, "")
}

// InstallCatalogVersion downloads and installs a specific Modrinth version (or latest if versionID == "").
func (a *App) InstallCatalogVersion(projectID, title, versionID string) {
	if a.Content == nil {
		return
	}
	st := a.ContentState.Peek()
	instID := a.Detail.Peek().ID
	kind := st.Kind
	world := st.SelectedWorld
	if instID == "" || projectID == "" {
		return
	}
	a.updateContent(func(v *ContentState) {
		v.Installing = "Installing " + title + "..."
		v.Error = ""
		v.Status = ""
	})
	go func() {
		res, err := a.Content.InstallFromCatalog(context.Background(), instID, kind, world, projectID, versionID)
		a.post(func() {
			stillActive := false
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind {
					return
				}
				stillActive = true
				v.Installing = ""
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.Status = formatInstallSummary(title, res)
			})
			if err == nil && stillActive {
				a.LoadContent(kind)
			}
		})
	}()
}

// InstallShaderEngine runs a 1-click shader & graphics stack installation
// (Iris+Sodium, Oculus+Embeddium, or OptiFine Parity).
func (a *App) InstallShaderEngine(engine content.ShaderEngine) {
	if a.Content == nil {
		return
	}
	instID := a.Detail.Peek().ID
	kind := a.ContentState.Peek().Kind
	if instID == "" {
		return
	}
	label := string(engine)
	switch engine {
	case content.EngineIris:
		label = "Iris + Sodium"
	case content.EngineOculus:
		label = "Oculus + Embeddium"
	case content.EngineOptiFineParity:
		label = "OptiFine Parity Pack"
	}
	a.updateContent(func(v *ContentState) {
		v.Installing = "Installing " + label + "..."
		v.Error = ""
		v.Status = ""
	})
	go func() {
		res, err := a.Content.InstallShaderStack(context.Background(), instID, engine)
		a.post(func() {
			stillActive := false
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind {
					return
				}
				stillActive = true
				v.Installing = ""
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.Status = formatInstallSummary(label, res)
			})
			if err == nil && stillActive {
				a.LoadContent(kind)
			}
		})
	}()
}

// ImportLocalContentFile imports a local .jar or .zip into the active tab.
func (a *App) ImportLocalContentFile(path string) {
	if a.Content == nil || strings.TrimSpace(path) == "" {
		return
	}
	st := a.ContentState.Peek()
	instID := a.Detail.Peek().ID
	kind := st.Kind
	world := st.SelectedWorld
	a.updateContent(func(v *ContentState) {
		v.Installing = "Importing file..."
		v.Error = ""
		v.Status = ""
	})
	go func() {
		item, err := a.Content.ImportLocalFile(instID, kind, world, path)
		a.post(func() {
			stillActive := false
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind {
					return
				}
				stillActive = true
				v.Installing = ""
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.Status = "Imported " + item.FileName
			})
			if err == nil && stillActive {
				a.LoadContent(kind)
			}
		})
	}()
}

// ImportOptiFineJar installs a user-provided OptiFine JAR onto the instance.
func (a *App) ImportOptiFineJar(path string) {
	if a.Content == nil || strings.TrimSpace(path) == "" {
		return
	}
	instID := a.Detail.Peek().ID
	kind := a.ContentState.Peek().Kind
	a.updateContent(func(v *ContentState) {
		v.Installing = "Installing OptiFine..."
		v.Error = ""
		v.Status = ""
	})
	go func() {
		profile, err := a.Content.InstallOptiFineJar(instID, path)
		a.post(func() {
			stillActive := false
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind {
					return
				}
				stillActive = true
				v.Installing = ""
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.OptiFine = profile
				v.Status = "OptiFine " + profile.Version + " installed (" + profile.Mode + ")"
			})
			if err == nil && stillActive {
				a.LoadContent(kind)
			}
		})
	}()
}

// RemoveOptiFine removes OptiFine integration from the current instance.
func (a *App) RemoveOptiFine() {
	if a.Content == nil {
		return
	}
	instID := a.Detail.Peek().ID
	kind := a.ContentState.Peek().Kind
	go func() {
		err := a.Content.RemoveOptiFine(instID)
		a.post(func() {
			stillActive := false
			a.updateContent(func(v *ContentState) {
				if v.InstanceID != instID || v.Kind != kind {
					return
				}
				stillActive = true
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.OptiFine = nil
				v.Status = "OptiFine removed"
			})
			if err == nil && stillActive {
				a.LoadContent(kind)
			}
		})
	}()
}

// ToggleContentItem enables or disables one installed content item.
func (a *App) ToggleContentItem(fileName string, enable bool) {
	if a.Content == nil {
		return
	}
	st := a.ContentState.Peek()
	instID := a.Detail.Peek().ID
	kind := st.Kind
	world := st.SelectedWorld
	go func() {
		_, err := a.Content.ToggleContent(instID, kind, world, fileName, enable)
		a.post(func() {
			cur := a.ContentState.Peek()
			if cur.InstanceID != instID || cur.Kind != kind {
				return
			}
			if err != nil {
				a.updateContent(func(v *ContentState) {
					if v.InstanceID != instID || v.Kind != kind {
						return
					}
					v.Error = err.Error()
				})
				return
			}
			a.LoadContent(kind)
		})
	}()
}

// DeleteContentItem removes one installed content item.
func (a *App) DeleteContentItem(fileName string) {
	if a.Content == nil {
		return
	}
	st := a.ContentState.Peek()
	instID := a.Detail.Peek().ID
	kind := st.Kind
	world := st.SelectedWorld
	go func() {
		err := a.Content.DeleteContent(instID, kind, world, fileName)
		a.post(func() {
			cur := a.ContentState.Peek()
			if cur.InstanceID != instID || cur.Kind != kind {
				return
			}
			if err != nil {
				a.updateContent(func(v *ContentState) {
					if v.InstanceID != instID || v.Kind != kind {
						return
					}
					v.Error = err.Error()
				})
				return
			}
			a.LoadContent(kind)
		})
	}()
}

func formatInstallSummary(label string, res content.InstallResult) string {
	msg := fmt.Sprintf("Installed %s (%d file(s))", label, len(res.Installed))
	if len(res.Installed) == 0 && len(res.Skipped) > 0 {
		msg = label + " is already installed"
	}
	if len(res.Warnings) > 0 {
		msg += " — " + res.Warnings[0]
	}
	return msg
}
