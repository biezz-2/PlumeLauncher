package appmodel

import (
	"context"
	"strings"

	"plumelauncher/internal/content"
	"plumelauncher/internal/servers"

	"github.com/egoist/mygo/ui"
)

// ServerModrinthState holds state for the Modrinth Plugin/Mod Browser modal on local servers.
type ServerModrinthState struct {
	Open                 bool
	ServerID             string
	ServerName           string
	Engine               servers.ServerEngine
	MCVersion            string
	Kind                 content.ContentKind
	ActiveTab            string // "browse" | "installed"
	SearchQuery          string
	Sort                 string
	SearchResults        []content.CatalogItem
	SelectedProjectID    string
	SelectedProjectTitle string
	Versions             []content.CatalogVersion
	LoadingVersions      bool
	SelectedVersionID    string
	Items                []content.InstalledItem
	Searching            bool
	Loading              bool
	Installing           string
	Status               string
	Error                string
	Revision             int
}

// InitServerModrinth initializes reactive signals for the server Modrinth browser.
func (a *App) InitServerModrinth() {
	a.ServerModrinthOpen = ui.NewSignal(false)
	a.ServerModrinth = ui.NewSignalFunc(ServerModrinthState{
		ActiveTab: "browse",
		Sort:      content.SortDownloads,
	}, func(x, y ServerModrinthState) bool {
		return x.Revision == y.Revision
	})
}

func (a *App) updateServerModrinth(fn func(*ServerModrinthState)) {
	a.ServerModrinth.Update(func(v ServerModrinthState) ServerModrinthState {
		fn(&v)
		v.Revision++
		return v
	})
}

// OpenServerModrinth opens the Modrinth Plugin/Mod browser modal for a local server.
func (a *App) OpenServerModrinth(srv servers.Server) {
	kind, ok := content.ServerContentKind(srv.Engine)
	if !ok {
		return
	}
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.Open = true
		v.ServerID = srv.ID
		v.ServerName = srv.Name
		v.Engine = srv.Engine
		v.MCVersion = srv.MCVersion
		v.Kind = kind
		v.ActiveTab = "browse"
		v.SearchQuery = ""
		v.Sort = content.SortDownloads
		v.SearchResults = nil
		v.SelectedProjectID = ""
		v.SelectedProjectTitle = ""
		v.Versions = nil
		v.LoadingVersions = false
		v.SelectedVersionID = ""
		v.Items = nil
		v.Searching = false
		v.Loading = false
		v.Installing = ""
		v.Status = ""
		v.Error = ""
	})
	a.ServerModrinthOpen.Set(true)
	a.LoadServerContent()
	a.SearchServerModrinth()
}

// CloseServerModrinth closes the server Modrinth browser modal.
func (a *App) CloseServerModrinth() {
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.Open = false
	})
	a.ServerModrinthOpen.Set(false)
}

// SetServerModrinthTab switches between "browse" and "installed" tabs.
func (a *App) SetServerModrinthTab(tab string) {
	if tab != "installed" {
		tab = "browse"
	}
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.ActiveTab = tab
	})
	if tab == "installed" {
		a.LoadServerContent()
	}
}

// SetServerModrinthQuery updates the search input for the server Modrinth browser.
func (a *App) SetServerModrinthQuery(q string) {
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.SearchQuery = q
	})
}

// SetServerModrinthSort changes sort order and refreshes search results.
func (a *App) SetServerModrinthSort(sort string) {
	norm := content.NormalizeSort(sort)
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.Sort = norm
	})
	a.SearchServerModrinth()
}

// LoadServerContent refreshes installed plugins or mods from disk for the active server.
func (a *App) LoadServerContent() {
	if a.Content == nil {
		return
	}
	serverID := a.ServerModrinth.Peek().ServerID
	if serverID == "" {
		return
	}
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.Loading = true
	})
	go func() {
		snap, err := a.Content.ListServerContent(serverID)
		a.post(func() {
			a.updateServerModrinth(func(v *ServerModrinthState) {
				if v.ServerID != serverID {
					return
				}
				v.Loading = false
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.Items = snap.Items
			})
		})
	}()
}

// SearchServerModrinth searches Modrinth for plugins or mods matching the server's engine and MC version.
func (a *App) SearchServerModrinth() {
	if a.Content == nil {
		return
	}
	st := a.ServerModrinth.Peek()
	serverID := st.ServerID
	if serverID == "" {
		return
	}
	query := strings.TrimSpace(st.SearchQuery)
	sort := content.NormalizeSort(st.Sort)
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.Searching = true
		v.Error = ""
		v.Status = ""
		v.SelectedProjectID = ""
		v.SelectedProjectTitle = ""
		v.Versions = nil
		v.SelectedVersionID = ""
	})
	go func() {
		items, err := a.Content.SearchServerCatalog(context.Background(), serverID, query, sort)
		a.post(func() {
			a.updateServerModrinth(func(v *ServerModrinthState) {
				if v.ServerID != serverID {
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

// LoadServerModrinthVersions fetches compatible versions for a Modrinth project in the server browser.
func (a *App) LoadServerModrinthVersions(projectID, title string) {
	if a.Content == nil || projectID == "" {
		return
	}
	st := a.ServerModrinth.Peek()
	if st.SelectedProjectID == projectID && !st.LoadingVersions {
		a.updateServerModrinth(func(v *ServerModrinthState) {
			v.SelectedProjectID = ""
			v.SelectedProjectTitle = ""
			v.Versions = nil
			v.SelectedVersionID = ""
		})
		return
	}
	serverID := st.ServerID
	if serverID == "" {
		return
	}
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.SelectedProjectID = projectID
		v.SelectedProjectTitle = title
		v.Versions = nil
		v.SelectedVersionID = ""
		v.LoadingVersions = true
		v.Error = ""
	})
	go func() {
		versions, err := a.Content.ListServerCatalogVersions(context.Background(), serverID, projectID)
		a.post(func() {
			a.updateServerModrinth(func(v *ServerModrinthState) {
				if v.ServerID != serverID || v.SelectedProjectID != projectID {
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

// SelectServerModrinthVersion selects a specific version ID in the server Modrinth version picker.
func (a *App) SelectServerModrinthVersion(versionID string) {
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.SelectedVersionID = versionID
	})
}

// InstallServerModrinthItem installs a Modrinth plugin/mod (and required dependencies) into the server.
func (a *App) InstallServerModrinthItem(projectID, title, versionID string) {
	if a.Content == nil || projectID == "" {
		return
	}
	serverID := a.ServerModrinth.Peek().ServerID
	if serverID == "" {
		return
	}
	a.updateServerModrinth(func(v *ServerModrinthState) {
		v.Installing = "Installing " + title + "..."
		v.Error = ""
		v.Status = ""
	})
	go func() {
		res, err := a.Content.InstallServerFromCatalog(context.Background(), serverID, projectID, versionID)
		a.post(func() {
			a.updateServerModrinth(func(v *ServerModrinthState) {
				if v.ServerID != serverID {
					return
				}
				v.Installing = ""
				if err != nil {
					v.Error = err.Error()
					return
				}
				v.Status = formatInstallSummary(title, res)
			})
			if err == nil {
				a.LoadServerContent()
			}
		})
	}()
}

// ToggleServerContentItem enables or disables one installed server plugin or mod.
func (a *App) ToggleServerContentItem(fileName string, enable bool) {
	if a.Content == nil {
		return
	}
	serverID := a.ServerModrinth.Peek().ServerID
	if serverID == "" {
		return
	}
	go func() {
		_, err := a.Content.ToggleServerContent(serverID, fileName, enable)
		a.post(func() {
			if err != nil {
				a.updateServerModrinth(func(v *ServerModrinthState) { v.Error = err.Error() })
				return
			}
			a.LoadServerContent()
		})
	}()
}

// DeleteServerContentItem removes one installed server plugin or mod.
func (a *App) DeleteServerContentItem(fileName string) {
	if a.Content == nil {
		return
	}
	serverID := a.ServerModrinth.Peek().ServerID
	if serverID == "" {
		return
	}
	go func() {
		err := a.Content.DeleteServerContent(serverID, fileName)
		a.post(func() {
			if err != nil {
				a.updateServerModrinth(func(v *ServerModrinthState) { v.Error = err.Error() })
				return
			}
			a.LoadServerContent()
		})
	}()
}
