// Package servers renders the built-in local Minecraft server hosting screen,
// including server creation, live interactive console, and server.properties settings.
package servers

import (
	"fmt"
	"strings"

	"plumelauncher/assets"
	"plumelauncher/internal/servers"
	"plumelauncher/ui/appmodel"
	"plumelauncher/ui/primitives"
	"plumelauncher/ui/theme"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	pageRoot     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24, 28), s.Gap(18))
	headerRow    = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12))
	titleSt      = s.Of(s.FontSize(22), s.FontWeight(s.Bold))
	subtitleSt   = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	cardSt       = s.Of(s.Width(s.Fill), s.Padding(16, 18), s.Radius(14), s.Background(theme.Card), s.Gap(12))
	chipSt       = s.Of(s.Padding(4, 10), s.Radius(999), s.FontSize(11), s.FontWeight(s.Bold))
	emptyCardSt  = s.Of(s.Width(s.Fill), s.Padding(36), s.Radius(16), s.Background(theme.Card), s.Align(s.Center), s.Justify(s.Center), s.Gap(10))
	modalPanelSt = s.Of(s.Width(660), s.MaxWidth(s.Percent(94)), s.Radius(16), s.Overflow(s.Clip), s.Background(theme.Card), s.Shadow(s.BoxShadow{Y: 16, Blur: 40, Color: s.RGBA(0, 0, 0, 0.45)}))
	consolePanel = s.Of(s.Width(760), s.MaxWidth(s.Percent(95)), s.Height(560), s.Radius(16), s.Overflow(s.Clip), s.Background(theme.Card), s.Shadow(s.BoxShadow{Y: 16, Blur: 40, Color: s.RGBA(0, 0, 0, 0.45)}))
	fieldLabelSt = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
	inputSt      = s.Of(s.Height(40), s.Padding(8, 12), s.Radius(10), s.FontSize(14))
	engSegSt     = s.Of(s.Height(40), s.Padding(6, 10), s.Radius(10), s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1))
	actionBtnSt  = s.Of(s.Height(36), s.Padding(6, 14), s.Radius(10), s.FontSize(13))
	smallBtnSt   = s.Of(s.Height(32), s.Padding(4, 10), s.Radius(8), s.FontSize(12))
	errTextSt    = s.Of(s.FontSize(12), s.TextColor(s.Palette.Danger))
	logBoxSt     = s.Of(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Padding(12), s.Radius(10), s.Background(theme.MetaStrip))
	logLineSt    = s.Of(s.Font(theme.FontMono), s.FontSize(12))
)

var engineChoices = []struct {
	id, label string
}{
	{"vanilla", "Vanilla"},
	{"paper", "Paper"},
	{"purpur", "Purpur"},
	{"fabric", "Fabric"},
	{"forge", "Forge"},
	{"neoforge", "NeoForge"},
}

// View renders the Local Server Hosting screen and its modals.
func View(a *appmodel.App) {
	lanIP := ""
	if a.ServerSvc != nil {
		lanIP = a.ServerSvc.LocalLANIP()
	}

	ui.Column().Style(pageRoot).Children(func() {
		ui.Row().Style(headerRow).Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("Local Servers").Style(titleSt)
				addrInfo := "Host Vanilla, Paper, Purpur, Fabric, Forge, or NeoForge servers directly from Plume Launcher."
				if lanIP != "" {
					addrInfo = fmt.Sprintf("LAN IP: %s  •  Localhost: 127.0.0.1", lanIP)
				}
				ui.Text(addrInfo).Style(subtitleSt)
			})
			primitives.ButtonContent("New server", primitives.ButtonPrimary, func() {
				ui.Icon(assets.Icon("plus")).Style(s.Width(16), s.Height(16))
				ui.Text("New server")
			}).Style(actionBtnSt).OnClick(func() { a.OpenCreateServer() })
		})

		list := a.ServersMemo()
		ui.DynamicOn(func() bool { return len(list.Get()) == 0 }, func(empty bool) {
			if empty {
				ui.Column().Style(emptyCardSt).Children(func() {
					ui.Icon(assets.Icon("world")).Style(s.Width(36), s.Height(36), s.TextColor(s.Palette.TextMuted))
					ui.Text("No local servers yet").Style(s.FontSize(16), s.FontWeight(s.Bold))
					ui.Text("Create a Paper, Purpur, Fabric, Forge, NeoForge, or Vanilla server and run it right here.").Style(subtitleSt)
					primitives.ButtonContent("Create your first server", primitives.ButtonPrimary, func() {
						ui.Icon(assets.Icon("plus")).Style(s.Width(16), s.Height(16))
						ui.Text("Create server")
					}).Style(actionBtnSt).OnClick(func() { a.OpenCreateServer() })
				})
				return
			}
			ui.List(list, func(srv servers.Server) string { return srv.ID }, func(srv servers.Server, _ ui.ListRow) {
				serverCard(a, srv, lanIP)
			}).Label("Local servers list").Style(s.Grow(1), s.Height(0), s.Width(s.Fill), s.Gap(12)).EstimatedRowHeight(112)
		})
	})

	createServerDialog(a)
	consoleDialog(a)
	editServerDialog(a)
	deleteServerDialog(a)
	serverModrinthDialog(a)
}

func serverCard(a *appmodel.App, srv servers.Server, lanIP string) {
	stateSig := a.Store.SelectFunc(func(m *appmodel.Model) string {
		if st, ok := m.ServerStates[srv.ID]; ok {
			return st
		}
		return string(srv.State)
	}, func(x, y string) bool { return x == y })

	ui.Row().Style(cardSt, s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
		ui.Row().Style(s.Gap(14), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Image(assets.LoaderIcon(string(srv.Engine))).Style(s.Width(44), s.Height(44), s.Radius(10))
			ui.Column().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(srv.Name).Style(s.FontSize(16), s.FontWeight(s.Bold), s.MaxLines(1))
					ui.Text(servers.EngineLabel(srv.Engine)).Style(engineChipStyle(srv.Engine))
					ui.Text(func() string { return serverStateLabel(stateSig.Get()) }).Style(s.Dynamic(func() s.Attr {
						return serverStateChipStyle(stateSig.Get())
					}))
				})
				meta := fmt.Sprintf("MC %s", srv.MCVersion)
				if srv.EngineVersion != "" && srv.EngineVersion != "latest" {
					meta += " • " + srv.EngineVersion
				}
				meta += fmt.Sprintf(" • Port %d • %d MB RAM", srv.Config.Port, srv.Config.MaxRamMB)
				if lanIP != "" {
					meta += fmt.Sprintf(" • %s:%d", lanIP, srv.Config.Port)
				}
				ui.Text(meta).Style(subtitleSt, s.MaxLines(1))
			})
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() string { return stateSig.Get() }, func(st string) {
				switch servers.ServerState(st) {
				case servers.StateNotInstalled, servers.StateFailed:
					primitives.ButtonContent("Install", primitives.ButtonPrimary, func() {
						ui.Icon(assets.Icon("download")).Style(s.Width(15), s.Height(15))
						ui.Text("Install")
					}).Style(actionBtnSt).OnClick(func() { a.InstallServer(srv.ID) })
				case servers.StateInstalling:
					primitives.Button("Installing...", primitives.ButtonDefault).Style(actionBtnSt).Disabled(true)
				case servers.StateRunning, servers.StateStarting:
					primitives.ButtonContent("Stop", primitives.ButtonDanger, func() {
						ui.Icon(assets.Icon("player-stop")).Style(s.Width(15), s.Height(15))
						ui.Text("Stop")
					}).Style(actionBtnSt).OnClick(func() { a.StopServer(srv.ID) })
				case servers.StateStopping:
					primitives.Button("Stopping...", primitives.ButtonDefault).Style(actionBtnSt).Disabled(true)
				default:
					primitives.ButtonContent("Start", primitives.ButtonPrimary, func() {
						ui.Icon(assets.Icon("player-play")).Style(s.Width(15), s.Height(15))
						ui.Text("Start")
					}).Style(actionBtnSt).OnClick(func() { a.StartServer(srv.ID) })
				}
			})

			if srv.Engine != servers.EngineVanilla {
				browseLabel := "Mods"
				if srv.Engine == servers.EnginePaper || srv.Engine == servers.EnginePurpur {
					browseLabel = "Plugins"
				}
				primitives.ButtonContent("Browse "+browseLabel, primitives.ButtonSoft, func() {
					ui.Icon(assets.Icon("box")).Style(s.Width(15), s.Height(15))
					ui.Text(browseLabel)
				}).Style(actionBtnSt).OnClick(func() { a.OpenServerModrinth(srv) })
			}

			primitives.IconButton("Server console", func() {
				ui.Icon(assets.Icon("terminal-2")).Style(s.Width(17), s.Height(17))
			}).Style(s.Width(36), s.Height(36)).OnClick(func() { a.OpenServerConsole(srv.ID) })

			primitives.IconButton("Server settings", func() {
				ui.Icon(assets.Icon("settings")).Style(s.Width(17), s.Height(17))
			}).Style(s.Width(36), s.Height(36)).OnClick(func() { a.OpenServerEdit(srv) })

			primitives.IconButton("Open server folder", func() {
				ui.Icon(assets.Icon("folder-open")).Style(s.Width(17), s.Height(17))
			}).Style(s.Width(36), s.Height(36)).OnClick(func() { a.OpenServerFolder(srv.ID) })

			primitives.IconButton("Delete server", func() {
				ui.Icon(assets.Icon("trash")).Style(s.Width(17), s.Height(17))
			}).Style(s.Width(36), s.Height(36)).OnClick(func() { a.AskDeleteServer(srv) })
		})
	})
}

func createServerDialog(a *appmodel.App) {
	primitives.Modal(a.ServerCreateOpen, modalPanelSt, func() {
		nameSig := ui.NewSignal("")
		portSig := ui.NewSignal("25565")
		ramSig := ui.NewSignal("2048")
		onlineSig := ui.NewSignal(true)
		eulaSig := ui.NewSignal(false)

		ui.Watch(func() string { return nameSig.Get() }, func(v, _ string) {
			a.ServerCreate.Update(func(c appmodel.ServerCreateState) appmodel.ServerCreateState { c.Name = v; return c })
		})
		ui.Watch(func() string { return portSig.Get() }, func(v, _ string) {
			a.ServerCreate.Update(func(c appmodel.ServerCreateState) appmodel.ServerCreateState { c.Port = v; return c })
		})
		ui.Watch(func() string { return ramSig.Get() }, func(v, _ string) {
			a.ServerCreate.Update(func(c appmodel.ServerCreateState) appmodel.ServerCreateState { c.MaxRamMB = v; return c })
		})
		ui.Watch(func() bool { return onlineSig.Get() }, func(v, _ bool) {
			a.ServerCreate.Update(func(c appmodel.ServerCreateState) appmodel.ServerCreateState { c.OnlineMode = v; return c })
		})
		ui.Watch(func() bool { return eulaSig.Get() }, func(v, _ bool) {
			a.ServerCreate.Update(func(c appmodel.ServerCreateState) appmodel.ServerCreateState { c.EULAAccepted = v; return c })
		})

		ui.Column().Style(s.Width(s.Fill), s.Padding(22), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Create local server").Style(s.FontSize(18), s.FontWeight(s.Bold))
				primitives.IconButton("Close", func() {
					ui.Icon(assets.Icon("x")).Style(s.Width(16), s.Height(16))
				}).Style(s.Width(32), s.Height(32)).OnClick(func() { a.CloseCreateServer() })
			})

			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("Server name").Style(fieldLabelSt)
				el := primitives.Input(nameSig)
				el.Element.Style(inputSt)
				el.Placeholder("e.g. Survival SMP")
				el.Label("Server name")
			})

			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("Server software").Style(fieldLabelSt)
				for rowStart := 0; rowStart < len(engineChoices); rowStart += 3 {
					rowEnd := min(rowStart+3, len(engineChoices))
					rowSlice := engineChoices[rowStart:rowEnd]
					ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						for _, ec := range rowSlice {
							id, label := ec.id, ec.label
							primitives.SegmentContent(label, func() bool { return a.ServerCreate.Get().Engine == id }, func() { a.SetServerCreateEngine(id) }, func() {
								ui.Image(assets.LoaderIcon(id)).Style(s.Width(20), s.Height(20), s.Radius(5))
								ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Bold))
							}).Style(engSegSt, s.Dynamic(func() s.Attr {
								if a.ServerCreate.Get().Engine == id {
									return s.Background(theme.Strip)
								}
								return s.Background(theme.MetaStrip)
							}))
						}
					})
				}
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
					ui.Text("Minecraft version").Style(fieldLabelSt)
					serverMCVersionSelect(a)
				})
				ui.Show(func() bool {
					eng, ok := servers.ParseEngine(a.ServerCreate.Get().Engine)
					return ok && servers.NeedsEngineVersion(eng)
				}, func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
						ui.Text("Loader version").Style(fieldLabelSt)
						serverEngineVersionSelect(a)
					})
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text("Port").Style(fieldLabelSt)
					el := primitives.Input(portSig)
					el.Element.Style(inputSt)
					el.Label("Port")
				})
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text("Max RAM (MB)").Style(fieldLabelSt)
					el := primitives.Input(ramSig)
					el.Element.Style(inputSt)
					el.Label("Max RAM (MB)")
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("Online mode (Mojang auth)").Style(s.FontSize(13), s.FontWeight(s.Medium))
					ui.Text("Turn off to allow offline or Ely.by players on LAN.").Style(subtitleSt)
				})
				primitives.Switch(onlineSig, "Online mode")
			})

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("Accept Minecraft EULA").Style(s.FontSize(13), s.FontWeight(s.Medium))
					ui.Text("Required to start the server (aka.ms/MinecraftEULA).").Style(subtitleSt)
				})
				primitives.Switch(eulaSig, "Accept Minecraft EULA")
			})

			ui.Show(func() bool { return a.ServerCreate.Get().Error != "" }, func() {
				ui.Text(func() string { return a.ServerCreate.Get().Error }).Style(errTextSt)
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				primitives.Button("Cancel", primitives.ButtonGhost).Style(actionBtnSt).OnClick(func() { a.CloseCreateServer() })
				primitives.Button("Create server", primitives.ButtonPrimary).Style(actionBtnSt).Disabled(func() bool {
					return !appmodel.ServerCreateCanSubmit(a.ServerCreate.Get())
				}).OnClick(func() { a.SubmitCreateServer() })
			})
		})
	})
}

func serverMCVersionSelect(a *appmodel.App) {
	sig := ui.NewSignal(a.ServerCreate.Peek().MCVersion)
	ui.Watch(func() string { return sig.Get() }, func(v, _ string) {
		if v != "" && a.ServerCreate.Peek().MCVersion != v {
			a.SetServerCreateMCVersion(v)
		}
	})
	ui.Watch(func() string { return a.ServerCreate.Get().MCVersion }, func(v, _ string) {
		if v != "" && sig.Peek() != v {
			sig.Set(v)
		}
	})
	primitives.Select(sig, "Server Minecraft version", primitives.SelectMedium,
		func() string {
			if a.ServerCreate.Get().LoadingVersions {
				return "Loading versions..."
			}
			if v := sig.Get(); v != "" {
				return v
			}
			return "Pick a version"
		},
		func() []primitives.SelectOption[string] {
			var out []primitives.SelectOption[string]
			for _, v := range a.ServerCreate.Peek().Versions {
				out = append(out, primitives.SelectOption[string]{Value: v, Label: v})
			}
			return out
		})
}

func serverEngineVersionSelect(a *appmodel.App) {
	sig := ui.NewSignal(a.ServerCreate.Peek().EngineVersion)
	ui.Watch(func() string { return sig.Get() }, func(v, _ string) {
		a.ServerCreate.Update(func(c appmodel.ServerCreateState) appmodel.ServerCreateState {
			c.EngineVersion = v
			return c
		})
	})
	ui.Watch(func() string { return a.ServerCreate.Get().EngineVersion }, func(v, _ string) {
		if v != "" && sig.Peek() != v {
			sig.Set(v)
		}
	})
	primitives.Select(sig, "Server loader version", primitives.SelectMedium,
		func() string {
			if a.ServerCreate.Get().LoadingEngines {
				return "Loading loader versions..."
			}
			if v := sig.Get(); v != "" {
				return v
			}
			return "Pick a version"
		},
		func() []primitives.SelectOption[string] {
			var out []primitives.SelectOption[string]
			for _, v := range a.ServerCreate.Peek().EngineVersions {
				out = append(out, primitives.SelectOption[string]{Value: v, Label: v})
			}
			return out
		})
}

func consoleDialog(a *appmodel.App) {
	primitives.Modal(a.ServerConsoleOpen, consolePanel, func() {
		cmdSig := ui.NewSignal("")
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(18), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Server Console").Style(s.FontSize(17), s.FontWeight(s.Bold))
				ui.Row().Style(s.Gap(6)).Children(func() {
					primitives.Button("list", primitives.ButtonGhost).Style(smallBtnSt).OnClick(func() {
						a.SendServerCommand(a.ServerConsoleID.Peek(), "list")
					})
					primitives.Button("save-all", primitives.ButtonGhost).Style(smallBtnSt).OnClick(func() {
						a.SendServerCommand(a.ServerConsoleID.Peek(), "save-all")
					})
					primitives.IconButton("Close console", func() {
						ui.Icon(assets.Icon("x")).Style(s.Width(16), s.Height(16))
					}).Style(s.Width(32), s.Height(32)).OnClick(func() { a.CloseServerConsole() })
				})
			})

			ui.Box().Style(logBoxSt).Children(func() {
				ui.DynamicOn(func() string { return a.ServerConsoleID.Get() }, func(id string) {
					logs := a.ServerLogsMemo(id)
					ui.List(logs, func(l appmodel.LogLine) int { return l.ID }, func(l appmodel.LogLine, _ ui.ListRow) {
						color := s.Palette.Text
						if l.Level == "ERROR" {
							color = s.Palette.Danger
						} else if l.Level == "WARN" {
							color = s.Palette.Warning
						}
						ui.Text(l.Message).Style(logLineSt, s.TextColor(color))
					}).Label("Server console output").Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(2)).EstimatedRowHeight(18)
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				el := primitives.Input(cmdSig)
				el.Element.Style(inputSt, s.Grow(1))
				el.Placeholder("Type server command (e.g. op Steve, say Hello, stop)...")
				el.Label("Server command")
				send := func() {
					cmd := strings.TrimSpace(cmdSig.Peek())
					if cmd == "" {
						return
					}
					a.SendServerCommand(a.ServerConsoleID.Peek(), cmd)
					cmdSig.Set("")
				}
				el.OnSubmit(send)
				primitives.Button("Send", primitives.ButtonPrimary).Style(actionBtnSt).OnClick(send)
			})
		})
	})
}

func editServerDialog(a *appmodel.App) {
	primitives.Modal(a.ServerEditOpen, modalPanelSt, func() {
		st := a.ServerEdit.Peek()
		nameSig := ui.NewSignal(st.Name)
		portSig := ui.NewSignal(st.Port)
		maxPlayersSig := ui.NewSignal(st.MaxPlayers)
		motdSig := ui.NewSignal(st.MOTD)
		maxRamSig := ui.NewSignal(st.MaxRamMB)
		onlineSig := ui.NewSignal(st.OnlineMode)
		pvpSig := ui.NewSignal(st.PvP)
		eulaSig := ui.NewSignal(st.EULAAccepted)

		ui.Watch(func() string { return nameSig.Get() }, func(v, _ string) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.Name = v; return c })
		})
		ui.Watch(func() string { return portSig.Get() }, func(v, _ string) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.Port = v; return c })
		})
		ui.Watch(func() string { return maxPlayersSig.Get() }, func(v, _ string) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.MaxPlayers = v; return c })
		})
		ui.Watch(func() string { return motdSig.Get() }, func(v, _ string) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.MOTD = v; return c })
		})
		ui.Watch(func() string { return maxRamSig.Get() }, func(v, _ string) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.MaxRamMB = v; return c })
		})
		ui.Watch(func() bool { return onlineSig.Get() }, func(v, _ bool) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.OnlineMode = v; return c })
		})
		ui.Watch(func() bool { return pvpSig.Get() }, func(v, _ bool) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.PvP = v; return c })
		})
		ui.Watch(func() bool { return eulaSig.Get() }, func(v, _ bool) {
			a.ServerEdit.Update(func(c appmodel.ServerEditState) appmodel.ServerEditState { c.EULAAccepted = v; return c })
		})

		ui.Column().Style(s.Width(s.Fill), s.Padding(22), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Server Settings").Style(s.FontSize(18), s.FontWeight(s.Bold))
				primitives.IconButton("Close", func() {
					ui.Icon(assets.Icon("x")).Style(s.Width(16), s.Height(16))
				}).Style(s.Width(32), s.Height(32)).OnClick(func() { a.CloseServerEdit() })
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text("Name").Style(fieldLabelSt)
					el := primitives.Input(nameSig)
					el.Element.Style(inputSt)
					el.Label("Name")
				})
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text("MOTD").Style(fieldLabelSt)
					el := primitives.Input(motdSig)
					el.Element.Style(inputSt)
					el.Label("MOTD")
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text("Port").Style(fieldLabelSt)
					el := primitives.Input(portSig)
					el.Element.Style(inputSt)
					el.Label("Port")
				})
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text("Max players").Style(fieldLabelSt)
					el := primitives.Input(maxPlayersSig)
					el.Element.Style(inputSt)
					el.Label("Max players")
				})
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Text("Max RAM (MB)").Style(fieldLabelSt)
					el := primitives.Input(maxRamSig)
					el.Element.Style(inputSt)
					el.Label("Max RAM (MB)")
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Online mode (Mojang auth)").Style(s.FontSize(13))
				primitives.Switch(onlineSig, "Online mode")
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("PvP enabled").Style(s.FontSize(13))
				primitives.Switch(pvpSig, "PvP")
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Accept Minecraft EULA").Style(s.FontSize(13))
				primitives.Switch(eulaSig, "Accept EULA")
			})

			ui.Show(func() bool { return a.ServerEdit.Get().Error != "" }, func() {
				ui.Text(func() string { return a.ServerEdit.Get().Error }).Style(errTextSt)
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				primitives.Button("Cancel", primitives.ButtonGhost).Style(actionBtnSt).OnClick(func() { a.CloseServerEdit() })
				primitives.Button("Save", primitives.ButtonPrimary).Style(actionBtnSt).OnClick(func() { a.SaveServerEdit() })
			})
		})
	})
}

func deleteServerDialog(a *appmodel.App) {
	ui.AlertDialog(a.ServerDeleteOpen,
		"Delete local server?",
		func() string {
			return fmt.Sprintf("This will permanently remove \"%s\" and all its worlds and configs.", a.ServerDelete.Get().Name)
		},
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: func() { a.ConfirmDeleteServer() }},
	)
}

func engineChipStyle(e servers.ServerEngine) s.Attr {
	switch e {
	case servers.EnginePaper:
		return s.Of(chipSt, s.Background(theme.Paper.Alpha(0.18)), s.TextColor(theme.Paper))
	case servers.EnginePurpur:
		return s.Of(chipSt, s.Background(theme.Purpur.Alpha(0.18)), s.TextColor(theme.Purpur))
	case servers.EngineFabric:
		return s.Of(chipSt, s.Background(theme.WarningTint), s.TextColor(s.Palette.Warning))
	case servers.EngineForge:
		return s.Of(chipSt, s.Background(theme.Forge.Alpha(0.18)), s.TextColor(theme.Forge))
	case servers.EngineNeoForge:
		return s.Of(chipSt, s.Background(theme.NeoForge.Alpha(0.18)), s.TextColor(theme.NeoForge))
	default:
		return s.Of(chipSt, s.Background(theme.SuccessTint), s.TextColor(s.Palette.Success))
	}
}

func serverStateChipStyle(st string) s.Attr {
	switch servers.ServerState(st) {
	case servers.StateRunning:
		return s.Of(chipSt, s.Background(theme.SuccessTint), s.TextColor(s.Palette.Success))
	case servers.StateInstalling, servers.StateStarting, servers.StateStopping:
		return s.Of(chipSt, s.Background(theme.InfoTint), s.TextColor(theme.Info))
	case servers.StateCrashed, servers.StateFailed:
		return s.Of(chipSt, s.Background(theme.DangerTint), s.TextColor(s.Palette.Danger))
	default:
		return s.Of(chipSt, s.Background(theme.Strip), s.TextColor(s.Palette.TextMuted))
	}
}

func serverStateLabel(st string) string {
	switch servers.ServerState(st) {
	case servers.StateNotInstalled:
		return "Not installed"
	case servers.StateInstalling:
		return "Installing"
	case servers.StateStarting:
		return "Starting"
	case servers.StateRunning:
		return "Running"
	case servers.StateStopping:
		return "Stopping"
	case servers.StateCrashed:
		return "Crashed"
	case servers.StateFailed:
		return "Failed"
	default:
		return "Stopped"
	}
}
