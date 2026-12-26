package servers

import (
	"fmt"
	"strings"

	"plumelauncher/assets"
	"plumelauncher/internal/content"
	"plumelauncher/internal/servers"
	"plumelauncher/ui/appmodel"
	"plumelauncher/ui/primitives"
	"plumelauncher/ui/theme"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	modrinthModalSt = s.Of(
		s.Width(820), s.MaxWidth(s.Percent(95)), s.Height(620),
		s.Radius(16), s.Overflow(s.Clip), s.Background(theme.Card),
		s.Shadow(s.BoxShadow{Y: 16, Blur: 40, Color: s.RGBA(0, 0, 0, 0.45)}),
	)
	modrinthRowSt     = s.Of(s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Radius(10), s.Background(theme.MetaStrip))
	modrinthVerBoxSt  = s.Of(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Radius(8), s.Background(theme.Strip))
	modrinthScrollSt  = s.Of(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Gap(8))
	modrinthSortChip  = s.Of(s.Height(28), s.Padding(4, 10), s.Radius(8), s.FontSize(12))
	modrinthSubTextSt = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)

var modrinthSortChoices = []struct {
	id, label string
}{
	{content.SortRelevance, "Relevance"},
	{content.SortDownloads, "Downloads"},
	{content.SortUpdated, "Updated"},
	{content.SortNewest, "Newest"},
}

func serverModrinthDialog(a *appmodel.App) {
	primitives.Modal(a.ServerModrinthOpen, modrinthModalSt, func() {
		qSig := ui.NewSignal(a.ServerModrinth.Peek().SearchQuery)
		ui.Watch(func() string { return qSig.Get() }, func(v, _ string) {
			if a.ServerModrinth.Peek().SearchQuery != v {
				a.SetServerModrinthQuery(v)
			}
		})
		ui.Watch(func() string { return a.ServerModrinth.Get().SearchQuery }, func(v, _ string) {
			if qSig.Peek() != v {
				qSig.Set(v)
			}
		})

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(12)).Children(func() {
			// Header
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(func() string {
						st := a.ServerModrinth.Get()
						label := "Mods"
						if st.Kind == content.KindPlugin {
							label = "Plugins"
						}
						if st.ServerName != "" {
							return fmt.Sprintf("%s — Modrinth %s", st.ServerName, label)
						}
						return "Modrinth " + label
					}).Style(s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text(func() string {
						st := a.ServerModrinth.Get()
						folder := "mods/"
						if st.Kind == content.KindPlugin {
							folder = "plugins/"
						}
						return fmt.Sprintf("%s • MC %s • Target: %s", servers.EngineLabel(st.Engine), st.MCVersion, folder)
					}).Style(modrinthSubTextSt)
				})
				primitives.IconButton("Close Modrinth browser", func() {
					ui.Icon(assets.Icon("x")).Style(s.Width(16), s.Height(16))
				}).Style(s.Width(32), s.Height(32)).OnClick(func() { a.CloseServerModrinth() })
			})

			// Tab bar: Browse | Installed
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					primitives.SegmentButton("Browse Modrinth", func() bool {
						return a.ServerModrinth.Get().ActiveTab != "installed"
					}, func() {
						a.SetServerModrinthTab("browse")
					}).Style(smallBtnSt)

					primitives.SegmentButton(func() string {
						return fmt.Sprintf("Installed (%d)", len(a.ServerModrinth.Get().Items))
					}, func() bool {
						return a.ServerModrinth.Get().ActiveTab == "installed"
					}, func() {
						a.SetServerModrinthTab("installed")
					}).Style(smallBtnSt)
				})

				primitives.ButtonContent("Refresh installed", primitives.ButtonSoft, func() {
					ui.Icon(assets.Icon("refresh")).Style(s.Width(14), s.Height(14))
					ui.Text("Refresh")
				}).Style(smallBtnSt).Disabled(func() bool {
					return a.ServerModrinth.Get().Loading
				}).OnClick(func() { a.LoadServerContent() })
			})

			// Status / Error banners
			ui.Show(func() bool { return a.ServerModrinth.Get().Installing != "" }, func() {
				ui.Text(func() string { return a.ServerModrinth.Get().Installing }).Style(s.FontSize(12), s.TextColor(theme.AccentForeground))
			})
			ui.Show(func() bool { return a.ServerModrinth.Get().Status != "" }, func() {
				ui.Text(func() string { return a.ServerModrinth.Get().Status }).Style(s.FontSize(12), s.TextColor(s.Palette.Success))
			})
			ui.Show(func() bool { return a.ServerModrinth.Get().Error != "" }, func() {
				ui.Text(func() string { return a.ServerModrinth.Get().Error }).Style(errTextSt)
			})

			// Tab body
			ui.DynamicOn(func() string { return a.ServerModrinth.Get().ActiveTab }, func(tab string) {
				if tab == "installed" {
					serverInstalledBody(a)
					return
				}
				serverBrowseBody(a, qSig)
			})
		})
	})
}

func serverBrowseBody(a *appmodel.App, qSig *ui.Signal[string]) {
	ui.Column().Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Gap(10)).Children(func() {
		// Search row
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			el := primitives.Input(qSig)
			el.Element.Style(inputSt, s.Grow(1), s.Width(0))
			el.Label("Search Modrinth")
			el.Placeholder("Search plugins or mods on Modrinth...")
			el.OnSubmit(func() { a.SearchServerModrinth() })

			primitives.ButtonContent("Search Modrinth", primitives.ButtonPrimary, func() {
				ui.Icon(assets.Icon("search")).Style(s.Width(14), s.Height(14))
				ui.Text(func() string {
					if a.ServerModrinth.Get().Searching {
						return "Searching..."
					}
					return "Search"
				})
			}).Style(actionBtnSt).Disabled(func() bool {
				return a.ServerModrinth.Get().Searching
			}).OnClick(func() { a.SearchServerModrinth() })
		})

		// Sort chips
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("Sort:").Style(modrinthSubTextSt)
			for _, sc := range modrinthSortChoices {
				id, label := sc.id, sc.label
				primitives.ToggleChip(label, func() bool {
					return a.ServerModrinth.Get().Sort == id
				}, func() {
					a.SetServerModrinthSort(id)
				}).Style(modrinthSortChip)
			}
		})

		// Results scroll area
		ui.ScrollView().Style(modrinthScrollSt).Children(func() {
			ui.DynamicOn(func() string {
				st := a.ServerModrinth.Get()
				return fmt.Sprintf("srv-browse:%d", st.Revision)
			}, func(string) {
				st := a.ServerModrinth.Peek()
				if st.Searching && len(st.SearchResults) == 0 {
					ui.Text("Searching Modrinth...").Style(modrinthSubTextSt)
					return
				}
				if len(st.SearchResults) == 0 {
					ui.Text("No matching projects found for this server engine and Minecraft version.").Style(modrinthSubTextSt)
					return
				}

				installedByProject := map[string]bool{}
				for _, it := range st.Items {
					if it.ProjectID != "" {
						installedByProject[it.ProjectID] = true
					}
					if it.Slug != "" {
						installedByProject[strings.ToLower(it.Slug)] = true
					}
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					for _, hit := range st.SearchResults {
						projectID, slug, title, author, desc, downloads := hit.ProjectID, hit.Slug, hit.Title, hit.Author, hit.Description, hit.Downloads
						isInstalled := installedByProject[projectID] || installedByProject[strings.ToLower(slug)]
						isExpanded := st.SelectedProjectID == projectID

						ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							ui.Row().Style(modrinthRowSt).Children(func() {
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
									ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
										ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.MaxLines(1))
										if author != "" {
											ui.Text("by "+author).Style(modrinthSubTextSt)
										}
										primitives.Badge(formatModrinthDownloads(downloads), primitives.BadgeNeutral)
										if isInstalled {
											primitives.Badge("Installed", primitives.BadgeSuccess)
										}
									})
									if desc != "" {
										ui.Text(desc).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
									}
								})

								verLabel := "Versions"
								if isExpanded {
									verLabel = "Hide"
								}
								primitives.ButtonContent(verLabel+" for "+title, primitives.ButtonSoft, func() {
									ui.Text(verLabel)
								}).Style(smallBtnSt).OnClick(func() {
									a.LoadServerModrinthVersions(projectID, title)
								})

								primitives.ButtonContent("Install "+title, primitives.ButtonPrimary, func() {
									ui.Icon(assets.Icon("download")).Style(s.Width(14), s.Height(14))
									ui.Text("Install")
								}).Style(smallBtnSt).Disabled(func() bool {
									return a.ServerModrinth.Get().Installing != ""
								}).OnClick(func() {
									a.InstallServerModrinthItem(projectID, title, "")
								})
							})

							if isExpanded {
								ui.Column().Style(modrinthVerBoxSt).Children(func() {
									if st.LoadingVersions {
										ui.Text("Loading compatible versions...").Style(modrinthSubTextSt)
									} else if len(st.Versions) == 0 {
										ui.Text("No compatible versions found for this server.").Style(modrinthSubTextSt)
									} else {
										maxShow := min(len(st.Versions), 8)
										ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
											for i := 0; i < maxShow; i++ {
												ver := st.Versions[i]
												vid := ver.ID
												vLabel := ver.VersionNumber
												if vLabel == "" {
													vLabel = ver.Name
												}
												primitives.ToggleChip(vLabel, func() bool {
													return a.ServerModrinth.Get().SelectedVersionID == vid
												}, func() {
													a.SelectServerModrinthVersion(vid)
												}).Style(modrinthSortChip)
											}
										})
										ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
											chosenID := st.SelectedVersionID
											primitives.ButtonContent("Install selected version", primitives.ButtonPrimary, func() {
												ui.Icon(assets.Icon("download")).Style(s.Width(14), s.Height(14))
												ui.Text("Install selected")
											}).Style(smallBtnSt).Disabled(func() bool {
												cur := a.ServerModrinth.Get()
												return cur.Installing != "" || cur.SelectedVersionID == ""
											}).OnClick(func() {
												a.InstallServerModrinthItem(projectID, title, chosenID)
											})
										})
									}
								})
							}
						})
					}
				})
			})
		})
	})
}

func serverInstalledBody(a *appmodel.App) {
	ui.ScrollView().Style(modrinthScrollSt).Children(func() {
		ui.DynamicOn(func() string {
			st := a.ServerModrinth.Get()
			return fmt.Sprintf("srv-installed:%d", st.Revision)
		}, func(string) {
			st := a.ServerModrinth.Peek()
			if st.Loading && len(st.Items) == 0 {
				ui.Text("Loading installed items...").Style(modrinthSubTextSt)
				return
			}
			if len(st.Items) == 0 {
				ui.Text("Nothing installed yet. Switch to Browse Modrinth to install plugins or mods.").Style(modrinthSubTextSt)
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				for _, it := range st.Items {
					fileName, displayName, enabled, source, ver := it.FileName, it.DisplayName, it.Enabled, it.Source, it.VersionNumber
					ui.Row().Style(modrinthRowSt).Children(func() {
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text(displayName).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.MaxLines(1))
								if ver != "" {
									primitives.Badge(ver, primitives.BadgeNeutral)
								}
								if source != "" {
									primitives.Badge(source, primitives.BadgeInfo)
								}
								if !enabled {
									primitives.Badge("Disabled", primitives.BadgeWarning)
								}
							})
							ui.Text(fileName).Style(s.Font(theme.FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
						})

						toggleLabel := "Disable"
						if !enabled {
							toggleLabel = "Enable"
						}
						primitives.ButtonContent(toggleLabel+" "+displayName, primitives.ButtonSoft, func() {
							ui.Text(toggleLabel)
						}).Style(smallBtnSt).OnClick(func() {
							a.ToggleServerContentItem(fileName, !enabled)
						})

						primitives.ButtonContent("Uninstall "+displayName, primitives.ButtonDangerGhost, func() {
							ui.Icon(assets.Icon("trash")).Style(s.Width(14), s.Height(14))
						}).Style(smallBtnSt).OnClick(func() {
							a.DeleteServerContentItem(fileName)
						})
					})
				}
			})
		})
	})
}

func formatModrinthDownloads(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
