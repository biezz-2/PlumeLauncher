package library

import (
	"fmt"
	"strings"

	"plumelauncher/assets"
	"plumelauncher/internal/content"
	"plumelauncher/ui/appmodel"
	"plumelauncher/ui/primitives"
	"plumelauncher/ui/theme"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	contentTabStrip = s.Of(s.Width(s.Fill), s.Padding(10, 20), s.Gap(6), s.Align(s.Center), s.Background(theme.MetaStrip))
	contentCard     = s.Of(s.Width(s.Fill), s.Padding(14), s.Gap(10), s.Radius(12), s.Background(theme.MetaStrip))
	contentRowCard  = s.Of(s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Radius(10), s.Background(theme.Strip))
	conflictBanner  = s.Of(s.Width(s.Fill), s.Padding(10, 14), s.Gap(8), s.Radius(10), s.Background(theme.WarningTint))
	contentSubText  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	contentBtnSm    = s.Of(s.Height(34), s.Padding(6, 12), s.Radius(9), s.FontSize(12))
)

var detailTabItems = []struct {
	label string
	tab   int
}{
	{"Settings", appmodel.DetailTabSettings},
	{"Mods", appmodel.DetailTabMods},
	{"Shaders", appmodel.DetailTabShaders},
	{"Resource Packs", appmodel.DetailTabResourcePacks},
	{"Datapacks", appmodel.DetailTabDatapacks},
}

func detailTabs(a *appmodel.App) {
	ui.Row().Style(contentTabStrip).Children(func() {
		for _, item := range detailTabItems {
			tab := item.tab
			primitives.SegmentButton(item.label, func() bool {
				return a.Detail.Get().Tab == tab
			}, func() {
				a.SetDetailTab(tab)
			}).Style(s.Height(34), s.Padding(6, 12), s.FontSize(13))
		}
	})
}

func contentTabBody(a *appmodel.App) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		shaderEngineBar(a)
		conflictAlert(a)
		datapackWorldPicker(a)
		contentStatusBanner(a)
		modrinthSearchSection(a)
		installedContentSection(a)
	})
}

func shaderEngineBar(a *appmodel.App) {
	ui.Show(func() bool {
		t := a.Detail.Get().Tab
		return t == appmodel.DetailTabMods || t == appmodel.DetailTabShaders
	}, func() {
		ui.Column().Style(contentCard).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("Shader & Optimization Engine").Style(sectionTitle)
					ui.Text("Install Iris + Sodium, Oculus + Embeddium, or import a local OptiFine JAR.").Style(contentSubText)
				})
				ui.Show(func() bool { return a.ContentState.Get().OptiFine != nil }, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						primitives.Badge(func() string {
							if of := a.ContentState.Get().OptiFine; of != nil {
								return "OptiFine " + of.Version
							}
							return ""
						}, primitives.BadgeSuccess)
						primitives.ButtonContent("Remove OptiFine", primitives.ButtonDangerGhost, nil).Style(contentBtnSm).OnClick(func() {
							a.RemoveOptiFine()
						})
					})
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Show(func() bool {
					l := strings.ToLower(a.Detail.Get().Loader)
					return l == "fabric" || l == "quilt" || l == "neoforge"
				}, func() {
					primitives.ButtonContent("Install Iris + Sodium", primitives.ButtonPrimary, nil).Style(contentBtnSm).Disabled(func() bool {
						return a.ContentState.Get().Installing != ""
					}).OnClick(func() {
						a.InstallShaderEngine(content.EngineIris)
					})
				})
				ui.Show(func() bool {
					l := strings.ToLower(a.Detail.Get().Loader)
					return l == "fabric" || l == "quilt"
				}, func() {
					primitives.ButtonContent("OptiFine Parity Pack", primitives.ButtonSoft, nil).Style(contentBtnSm).Disabled(func() bool {
						return a.ContentState.Get().Installing != ""
					}).OnClick(func() {
						a.InstallShaderEngine(content.EngineOptiFineParity)
					})
				})
				ui.Show(func() bool {
					return strings.EqualFold(a.Detail.Get().Loader, "forge")
				}, func() {
					primitives.ButtonContent("Install Oculus + Embeddium", primitives.ButtonPrimary, nil).Style(contentBtnSm).Disabled(func() bool {
						return a.ContentState.Get().Installing != ""
					}).OnClick(func() {
						a.InstallShaderEngine(content.EngineOculus)
					})
				})
				ui.Show(func() bool {
					l := strings.ToLower(a.Detail.Get().Loader)
					return l == "vanilla" || l == "forge"
				}, func() {
					primitives.ButtonContent("Import OptiFine JAR", primitives.ButtonSoft, func() {
						ui.Icon(assets.Icon("upload")).Style(s.Width(14), s.Height(14))
						ui.Text("Import OptiFine JAR")
					}).Style(contentBtnSm).Disabled(func() bool {
						return a.ContentState.Get().Installing != ""
					}).OnClick(func() {
						pickOptiFineJar(a)
					})
				})
			})
		})
	})
}

func conflictAlert(a *appmodel.App) {
	ui.Show(func() bool { return a.ContentState.Get().Conflicts.HasConflict }, func() {
		ui.Row().Style(conflictBanner).Children(func() {
			primitives.Badge("Conflict", primitives.BadgeWarning)
			ui.Text(func() string { return a.ContentState.Get().Conflicts.Summary }).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
		})
	})
}

func datapackWorldPicker(a *appmodel.App) {
	ui.Show(func() bool { return a.Detail.Get().Tab == appmodel.DetailTabDatapacks }, func() {
		ui.Column().Style(contentCard).Children(func() {
			ui.Text("Target world").Style(sectionTitle)
			ui.DynamicOn(func() string {
				st := a.ContentState.Get()
				return fmt.Sprintf("worlds:%s:%d", st.SelectedWorld, st.Revision)
			}, func(string) {
				st := a.ContentState.Peek()
				if len(st.Worlds) == 0 {
					ui.Text("No saved worlds found yet. Launch Minecraft and create a world to install datapacks.").Style(contentSubText)
					return
				}
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					for _, w := range st.Worlds {
						world := w
						primitives.ToggleChip(world, func() bool {
							return a.ContentState.Get().SelectedWorld == world
						}, func() {
							a.SelectDatapackWorld(world)
						}).Style(chipPreset)
					}
				})
			})
		})
	})
}

func contentStatusBanner(a *appmodel.App) {
	ui.Show(func() bool { return a.ContentState.Get().Installing != "" }, func() {
		ui.Text(func() string { return a.ContentState.Get().Installing }).Style(s.FontSize(12), s.TextColor(theme.AccentForeground))
	})
	ui.Show(func() bool { return a.ContentState.Get().Status != "" }, func() {
		ui.Text(func() string { return a.ContentState.Get().Status }).Style(s.FontSize(12), s.TextColor(s.Palette.Success))
	})
	ui.Show(func() bool { return a.ContentState.Get().Error != "" }, func() {
		ui.Text(func() string { return a.ContentState.Get().Error }).Style(errText)
	})
}

func modrinthSearchSection(a *appmodel.App) {
	ui.Column().Style(contentCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Text("Browse Modrinth").Style(sectionTitle)
			primitives.ButtonContent("Import local file", primitives.ButtonSoft, func() {
				ui.Icon(assets.Icon("upload")).Style(s.Width(14), s.Height(14))
				ui.Text("Import file")
			}).Style(contentBtnSm).Disabled(func() bool {
				return a.ContentState.Get().Installing != ""
			}).OnClick(func() {
				pickLocalContentFile(a)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			qSig := ui.NewSignal(a.ContentState.Peek().SearchQuery)
			ui.Watch(func() string { return qSig.Get() }, func(v string, _ string) {
				if a.ContentState.Peek().SearchQuery != v {
					a.SetContentSearchQuery(v)
				}
			})
			ui.Watch(func() string { return a.ContentState.Get().SearchQuery }, func(v string, _ string) {
				if qSig.Peek() != v {
					qSig.Set(v)
				}
			})
			el := primitives.Input(qSig)
			el.Element.Style(fieldInput, s.Grow(1), s.Width(0))
			el.Label("Search Modrinth").Placeholder("Search mods, shaders, packs on Modrinth...")
			el.OnSubmit(func() { a.SearchContentCatalog() })
			primitives.ButtonContent("Search Modrinth", primitives.ButtonSoft, func() {
				ui.Text(func() string {
					if a.ContentState.Get().Searching {
						return "Searching..."
					}
					return "Search"
				})
			}).Style(ghostSize).Disabled(func() bool {
				return a.ContentState.Get().Searching
			}).OnClick(func() { a.SearchContentCatalog() })
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("Sort:").Style(contentSubText)
			for _, sc := range []struct{ id, label string }{
				{content.SortRelevance, "Relevance"},
				{content.SortDownloads, "Downloads"},
				{content.SortUpdated, "Updated"},
				{content.SortNewest, "Newest"},
			} {
				id, label := sc.id, sc.label
				primitives.ToggleChip(label, func() bool {
					return a.ContentState.Get().Sort == id
				}, func() {
					a.SetContentSort(id)
				}).Style(chipPreset)
			}
		})
		ui.DynamicOn(func() string {
			st := a.ContentState.Get()
			return fmt.Sprintf("catalog:%d", st.Revision)
		}, func(string) {
			st := a.ContentState.Peek()
			results := st.SearchResults
			if len(results) == 0 {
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
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, hit := range results {
					projectID, slug, title, author, desc, downloads := hit.ProjectID, hit.Slug, hit.Title, hit.Author, hit.Description, hit.Downloads
					isInstalled := installedByProject[projectID] || installedByProject[strings.ToLower(slug)]
					isExpanded := st.SelectedProjectID == projectID
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Row().Style(contentRowCard).Children(func() {
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
									ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.MaxLines(1))
									if author != "" {
										ui.Text("by "+author).Style(contentSubText)
									}
									primitives.Badge(formatDownloads(downloads), primitives.BadgeNeutral)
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
							primitives.ButtonContent(verLabel+" "+title, primitives.ButtonSoft, func() {
								ui.Text(verLabel)
							}).Style(contentBtnSm).OnClick(func() {
								a.LoadCatalogVersions(projectID, title)
							})
							primitives.ButtonContent("Install "+title, primitives.ButtonPrimary, func() {
								ui.Icon(assets.Icon("download")).Style(s.Width(14), s.Height(14))
								ui.Text("Install")
							}).Style(contentBtnSm).Disabled(func() bool {
								return a.ContentState.Get().Installing != ""
							}).OnClick(func() {
								a.InstallCatalogItem(projectID, title)
							})
						})
						if isExpanded {
							ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(6), s.Radius(8), s.Background(theme.Strip)).Children(func() {
								if st.LoadingVersions {
									ui.Text("Loading compatible versions...").Style(contentSubText)
								} else if len(st.Versions) == 0 {
									ui.Text("No compatible versions found for this instance.").Style(contentSubText)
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
												return a.ContentState.Get().SelectedVersionID == vid
											}, func() {
												a.SelectCatalogVersion(vid)
											}).Style(chipPreset)
										}
									})
									ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
										chosenID := st.SelectedVersionID
										primitives.ButtonContent("Install selected version", primitives.ButtonPrimary, func() {
											ui.Icon(assets.Icon("download")).Style(s.Width(14), s.Height(14))
											ui.Text("Install selected")
										}).Style(contentBtnSm).Disabled(func() bool {
											cur := a.ContentState.Get()
											return cur.Installing != "" || cur.SelectedVersionID == ""
										}).OnClick(func() {
											a.InstallCatalogVersion(projectID, title, chosenID)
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
}

func installedContentSection(a *appmodel.App) {
	ui.Column().Style(contentCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Text(func() string {
				st := a.ContentState.Get()
				return fmt.Sprintf("Installed (%d)", len(st.Items))
			}).Style(sectionTitle)
			primitives.ButtonContent("Refresh content", primitives.ButtonSoft, func() {
				ui.Icon(assets.Icon("refresh")).Style(s.Width(14), s.Height(14))
				ui.Text("Refresh")
			}).Style(contentBtnSm).Disabled(func() bool {
				return a.ContentState.Get().Loading
			}).OnClick(func() {
				a.LoadContent(a.ContentState.Peek().Kind)
			})
		})
		ui.DynamicOn(func() string {
			st := a.ContentState.Get()
			return fmt.Sprintf("installed:%s:%d", st.Kind, st.Revision)
		}, func(string) {
			st := a.ContentState.Peek()
			if st.Loading && len(st.Items) == 0 {
				ui.Text("Loading installed items...").Style(contentSubText)
				return
			}
			if len(st.Items) == 0 {
				ui.Text("Nothing installed yet. Search Modrinth above or import a local file.").Style(contentSubText)
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, it := range st.Items {
					fileName, displayName, enabled, source, ver := it.FileName, it.DisplayName, it.Enabled, it.Source, it.VersionNumber
					ui.Row().Style(contentRowCard).Children(func() {
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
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
						}).Style(contentBtnSm).OnClick(func() {
							a.ToggleContentItem(fileName, !enabled)
						})
						primitives.ButtonContent("Remove "+displayName, primitives.ButtonDangerGhost, func() {
							ui.Icon(assets.Icon("trash")).Style(s.Width(14), s.Height(14))
						}).Style(contentBtnSm).OnClick(func() {
							a.DeleteContentItem(fileName)
						})
					})
				}
			})
		})
	})
}

func pickLocalContentFile(a *appmodel.App) {
	kind := a.ContentState.Peek().Kind
	go func() {
		paths, err := mygoDialogOpenContent(kind)
		if err != nil || len(paths) == 0 {
			return
		}
		a.PostUI(func() { a.ImportLocalContentFile(paths[0]) })
	}()
}

func pickOptiFineJar(a *appmodel.App) {
	go func() {
		paths, err := mygoDialogOpenOptiFine()
		if err != nil || len(paths) == 0 {
			return
		}
		a.PostUI(func() { a.ImportOptiFineJar(paths[0]) })
	}()
}

func formatDownloads(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
