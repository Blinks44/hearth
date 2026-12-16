package ui

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

type dbConnDialogState struct {
	open             bool
	editing          bool
	id               string
	dsnInput         string
	name             string
	engine           string
	envTag           string
	host             string
	port             string
	dbName           string
	file             string
	user             string
	password         string
	passSig          *ui.Signal[string]
	rememberKeychain bool
	readOnly         bool
	allowMCP         bool
	tlsMode          string
	tlsCAPath        string
	sshEnabled       bool
	sshHost          string
	sshPort          string
	sshUser          string
	sshKeyPath       string
	sshPassphrase    string
	sshHosts         []string
	testing          bool
	testOK           string
	testErr          string
	formErr          string
}

type dbBackupDialogState struct {
	open     bool
	mode     int // 0 = Backup, 1 = Restore
	profile  store.DatabaseProfile
	database string
	format   string // "custom", "sql", "sqlite"
	scope    int    // 0 = All, 1 = Schema, 2 = Data
	path     string
	err      string
}

type dbCreateDialogState struct {
	open bool
	name string
	err  string
}

type dbDropDialogState struct {
	open    bool
	dbName  string
	confirm string
	err     string
}

type dbExpandDialogState struct {
	open     bool
	tabID    string
	colName  string
	value    string
	editable bool
	isJSON   bool
	jsonErr  string
}

func (a *App) openConnDialog(p store.DatabaseProfile, editing bool) {
	eng := cmp.Or(p.Engine, string(dbview.EnginePostgres))
	port := p.Port
	if port <= 0 {
		port = dbview.NormalizeEngine(eng).DefaultPort()
	}
	portStr := ""
	if port > 0 {
		portStr = strconv.Itoa(port)
	}
	sshPort := ""
	if p.SSHPort > 0 {
		sshPort = strconv.Itoa(p.SSHPort)
	} else {
		sshPort = "22"
	}
	var sshHosts []string
	if a.ListSSHConfigHosts != nil {
		sshHosts = a.ListSSHConfigHosts()
	}
	remember := a.KeychainAvailable != nil && a.KeychainAvailable()
	if editing {
		remember = remember && p.RememberPassword
	}
	a.dbConnDlg = dbConnDialogState{
		open:             true,
		editing:          editing,
		id:               p.ID,
		name:             p.Name,
		engine:           eng,
		envTag:           cmp.Or(p.Env, string(dbview.EnvLocal)),
		host:             cmp.Or(p.Host, "127.0.0.1"),
		port:             portStr,
		dbName:           p.DBName,
		file:             p.File,
		user:             p.User,
		rememberKeychain: remember,
		readOnly:         p.ReadOnly,
		allowMCP:         p.AllowMCP,
		tlsMode:          cmp.Or(p.TLSMode, string(dbview.TLSOff)),
		tlsCAPath:        p.TLSCAPath,
		sshEnabled:       p.SSHEnabled,
		sshHost:          p.SSHHost,
		sshPort:          sshPort,
		sshUser:          p.SSHUser,
		sshKeyPath:       p.SSHKeyPath,
		sshHosts:         sshHosts,
	}
	if editing && p.ID != "" && p.RememberPassword && dbview.NormalizeEngine(eng) != dbview.EngineSQLite && a.LoadDatabaseSecret != nil {
		id := p.ID
		a.LoadDatabaseSecret(p.PasswordSecretKey(), func(val string, ok bool, _ error) {
			if a.dbConnDlg.open && a.dbConnDlg.id == id && ok {
				a.dbConnDlg.password = val
				if a.dbConnDlg.passSig != nil {
					a.dbConnDlg.passSig.Set(val)
				}
				a.NotifyDB()
			}
		})
	}
	a.NotifyDB()
}

func (d *dbConnDialogState) toProfile() store.DatabaseProfile {
	port, _ := strconv.Atoi(strings.TrimSpace(d.port))
	sshPort, _ := strconv.Atoi(strings.TrimSpace(d.sshPort))
	id := d.id
	if id == "" {
		id = fmt.Sprintf("db-%d", time.Now().UnixNano())
	}
	eng := dbview.NormalizeEngine(d.engine)
	name := strings.TrimSpace(d.name)
	if name == "" {
		if eng == dbview.EngineSQLite && d.file != "" {
			name = filepath.Base(d.file)
		} else {
			name = eng.DisplayName() + " (" + cmp.Or(strings.TrimSpace(d.host), "localhost") + ")"
		}
	}
	hasSecret := d.password != "" || (d.sshEnabled && d.sshPassphrase != "")
	return store.DatabaseProfile{
		ID:               id,
		Name:             name,
		Engine:           string(eng),
		Host:             strings.TrimSpace(d.host),
		Port:             port,
		DBName:           strings.TrimSpace(d.dbName),
		File:             strings.TrimSpace(d.file),
		User:             strings.TrimSpace(d.user),
		Env:              cmp.Or(d.envTag, string(dbview.EnvLocal)),
		ReadOnly:         d.readOnly,
		AllowMCP:         d.allowMCP,
		RememberPassword: d.rememberKeychain && eng != dbview.EngineSQLite && hasSecret,
		TLSMode:          cmp.Or(d.tlsMode, string(dbview.TLSOff)),
		TLSCAPath:        strings.TrimSpace(d.tlsCAPath),
		SSHEnabled:       d.sshEnabled,
		SSHHost:          strings.TrimSpace(d.sshHost),
		SSHPort:          sshPort,
		SSHUser:          strings.TrimSpace(d.sshUser),
		SSHKeyPath:       strings.TrimSpace(d.sshKeyPath),
	}
}

func styleDBDialog(backdrop, panel ui.Element, width, maxHeight float32) {
	styleDialogPanel(backdrop, panel, width)
	if maxHeight > 0 {
		panel.Style(style.MaxHeight(maxHeight))
	}
}

func (a *App) dbConnectionDialog() {
	d := &a.dbConnDlg
	openSig := boundSignal(func() bool {
		a.readDB()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDB()
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		hasKeychain := a.KeychainAvailable != nil && a.KeychainAvailable()

		dsnSig := ui.NewSignal(d.dsnInput)
		engineSig := ui.NewSignal(d.engine)
		envSig := ui.NewSignal(d.envTag)
		nameSig := ui.NewSignal(d.name)
		fileSig := ui.NewSignal(d.file)
		hostSig := ui.NewSignal(d.host)
		portSig := ui.NewSignal(d.port)
		dbNameSig := ui.NewSignal(d.dbName)
		userSig := ui.NewSignal(d.user)
		passSig := ui.NewSignal(d.password)
		rememberSig := ui.NewSignal(d.rememberKeychain)
		tlsModeSig := ui.NewSignal(d.tlsMode)
		tlsCASig := ui.NewSignal(d.tlsCAPath)
		sshOnSig := ui.NewSignal(d.sshEnabled)
		sshHostSig := ui.NewSignal(d.sshHost)
		sshPortSig := ui.NewSignal(d.sshPort)
		sshUserSig := ui.NewSignal(d.sshUser)
		sshKeySig := ui.NewSignal(d.sshKeyPath)
		sshPassSig := ui.NewSignal(d.sshPassphrase)
		readOnlySig := ui.NewSignal(d.readOnly)
		allowMCPSig := ui.NewSignal(d.allowMCP)

		d.passSig = passSig
		ui.OnCleanup(func() { d.passSig = nil })

		ui.Watch(engineSig.Get, func(v, prev string) {
			prevDef := dbview.NormalizeEngine(prev).DefaultPort()
			if def := dbview.NormalizeEngine(v).DefaultPort(); def > 0 && (portSig.Peek() == "" || portSig.Peek() == strconv.Itoa(prevDef)) {
				portSig.Set(strconv.Itoa(def))
			}
			if dbview.NormalizeEngine(v) == dbview.EngineClickHouse {
				readOnlySig.Set(true)
			}
		})
		ui.Watch(envSig.Get, func(v, prev string) {
			if v == "prod" && prev != "prod" {
				readOnlySig.Set(true)
			}
		})

		syncToState := func() {
			d.dsnInput = dsnSig.Peek()
			d.engine = engineSig.Peek()
			d.envTag = envSig.Peek()
			d.name = nameSig.Peek()
			d.file = fileSig.Peek()
			d.host = hostSig.Peek()
			d.port = portSig.Peek()
			d.dbName = dbNameSig.Peek()
			d.user = userSig.Peek()
			d.password = passSig.Peek()
			d.rememberKeychain = rememberSig.Peek()
			d.tlsMode = tlsModeSig.Peek()
			d.tlsCAPath = tlsCASig.Peek()
			d.sshEnabled = sshOnSig.Peek()
			d.sshHost = sshHostSig.Peek()
			d.sshPort = sshPortSig.Peek()
			d.sshUser = sshUserSig.Peek()
			d.sshKeyPath = sshKeySig.Peek()
			d.sshPassphrase = sshPassSig.Peek()
			d.readOnly = readOnlySig.Peek()
			d.allowMCP = allowMCPSig.Peek()
		}

		styleDBDialog(backdrop, panel, 580, 740)
		panel.Children(func() {
			title := locales.DbConnModalNewTitle()
			if d.editing {
				title = locales.DbConnModalEditTitle()
			}
			dialogHeader(title, "", "conn-x", func() { openSig.Set(false) })

			ui.ScrollView().Style(style.MaxHeight(590)).Children(func() {
				ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
					// Quick DSN paste
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(locales.DbConnDSNLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Gap(6)).Children(func() {
							ui.TextInput(dsnSig).Placeholder(locales.DbConnDSNPlaceholder()).Key("conn-dsn").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(30))
							ui.Button(locales.DbConnParseDSN()).Key("conn-parse").Style(style.Height(30), style.NoShrink(true)).OnClick(func() {
								rawDSN := cmp.Or(dsnSig.Peek(), d.dsnInput)
								d.dsnInput = rawDSN
								parsed, pass, err := dbview.ParseDSN(rawDSN)
								if err != nil {
									d.formErr = err.Error()
									a.NotifyDB()
									return
								}
								d.formErr = ""
								d.engine = parsed.Engine
								d.name = cmp.Or(nameSig.Peek(), parsed.Name)
								d.host = parsed.Host
								if parsed.Port > 0 {
									d.port = strconv.Itoa(parsed.Port)
								} else {
									d.port = portSig.Peek()
								}
								d.dbName = parsed.DBName
								d.file = parsed.File
								d.user = parsed.User
								d.password = pass
								d.envTag = parsed.Env
								d.readOnly = parsed.ReadOnly
								d.tlsMode = parsed.TLSMode

								engineSig.Set(d.engine)
								nameSig.Set(d.name)
								hostSig.Set(d.host)
								portSig.Set(d.port)
								dbNameSig.Set(d.dbName)
								fileSig.Set(d.file)
								userSig.Set(d.user)
								passSig.Set(d.password)
								envSig.Set(d.envTag)
								readOnlySig.Set(d.readOnly)
								tlsModeSig.Set(d.tlsMode)
								a.NotifyDB()
							})
						})
					})

					// Engine & Environment row
					ui.Row().Style(style.Gap(10)).Children(func() {
						ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
							ui.Text(locales.DbConnEngineLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
							styledSelectWith("", engineSig, []string{
								"postgres", "mysql", "mariadb", "sqlite", "mssql", "clickhouse",
								"redis", "mongodb", "elasticsearch", "opensearch", "meilisearch",
							}, dbEngineOptionMeta).Style(style.Width(style.Fill), style.Height(30))
						})
						ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
							ui.Text(locales.DbConnEnvLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
							styledSelect(envSig, []string{"local", "staging", "prod"}).Style(style.Width(style.Fill), style.Height(30))
						})
					})

					// Name
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(locales.DbConnNameLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
						ui.TextInput(nameSig).Placeholder("Local PostgreSQL").Key("conn-name").Style(style.Height(30))
					})

					ui.Show(func() bool {
						return dbview.NormalizeEngine(engineSig.Get()) == dbview.EngineSQLite
					}, func() {
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Text(locales.DbConnFileLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
							ui.Row().Style(style.Gap(6)).Children(func() {
								ui.TextInput(fileSig).Key("conn-file").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(30))
								if a.PickPath != nil {
									ui.Button(locales.DbConnBrowse()).Key("conn-pick-file").Style(style.Height(30)).OnClick(func() {
										a.PickPath(locales.DbConnFileLabel(), false, func(chosen string, _ error) {
											if chosen != "" {
												fileSig.Set(chosen)
												if nameSig.Peek() == "" {
													nameSig.Set(filepath.Base(chosen))
												}
											}
										})
									})
								}
							})
						})
					}, func() {
						// Host + Port + DBName
						ui.Row().Style(style.Gap(8)).Children(func() {
							ui.Column().Style(style.Grow(2), style.MinWidth(0), style.Gap(4)).Children(func() {
								ui.Text(locales.DbConnHostLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
								ui.TextInput(hostSig).Key("conn-host").Style(style.Font(FontMono), style.Height(30))
							})
							ui.Column().Style(style.Width(90), style.NoShrink(true), style.Gap(4)).Children(func() {
								ui.Text(locales.DbConnPortLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
								ui.TextInput(portSig).Key("conn-port").Style(style.Font(FontMono), style.Height(30))
							})
							ui.Show(func() bool {
								return dbview.NormalizeEngine(engineSig.Get()) != dbview.EngineRedis
							}, func() {
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
									ui.Text(locales.DbConnDatabaseLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
									ui.TextInput(dbNameSig).Key("conn-db").Style(style.Font(FontMono), style.Height(30))
								})
							})
						})

						// User + Password
						ui.Row().Style(style.Gap(8)).Children(func() {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
								ui.Text(locales.DbConnUserLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
								ui.TextInput(userSig).Key("conn-user").Style(style.Font(FontMono), style.Height(30))
							})
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
								ui.Text(locales.DbConnPasswordLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
								ui.TextInput(passSig).Password(true).Key("conn-pass").Style(style.Height(30))
							})
						})

						if hasKeychain {
							ui.Checkbox(rememberSig, locales.DbConnRememberKeychain()).Key("conn-kc")
						} else {
							ui.Text(locales.DbConnSessionOnlyNote()).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
						}

						// TLS
						ui.Row().Style(style.Gap(8)).Children(func() {
							ui.Column().Style(style.Width(150), style.NoShrink(true), style.Gap(4)).Children(func() {
								ui.Text(locales.DbConnTLSLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
								styledSelect(tlsModeSig, []string{"off", "preferred", "required", "verify-ca"}).Style(style.Width(style.Fill), style.Height(30))
							})
							ui.Show(func() bool { return tlsModeSig.Get() == "verify-ca" }, func() {
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
									ui.Text(locales.DbConnTLSCAPath()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
									ui.TextInput(tlsCASig).Key("conn-ca").Style(style.Font(FontMono), style.Height(30))
								})
							})
						})

						// SSH 1-hop toggle
						ui.Checkbox(sshOnSig, locales.DbConnSSHToggle()).Key("conn-ssh-on")
						ui.Show(sshOnSig.Get, func() {
							ui.Column().Style(style.Padding(10, 12), style.Gap(8), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
								if len(d.sshHosts) > 0 {
									ui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
										ui.Text(locales.DbConnSSHConfigPick()).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
										for i := 0; i < min(len(d.sshHosts), 6); i++ {
											hostAlias := d.sshHosts[i]
											ui.Button(hostAlias).Key("ssh-alias:" + hostAlias).Style(style.Height(22)).OnClick(func() {
												sshHostSig.Set(hostAlias)
											})
										}
									})
								}
								ui.Row().Style(style.Gap(8)).Children(func() {
									ui.Column().Style(style.Grow(2), style.MinWidth(0), style.Gap(4)).Children(func() {
										ui.Text(locales.DbConnSSHHost()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
										ui.TextInput(sshHostSig).Key("conn-ssh-h").Style(style.Font(FontMono), style.Height(28))
									})
									ui.Column().Style(style.Width(80), style.NoShrink(true), style.Gap(4)).Children(func() {
										ui.Text(locales.DbConnSSHPort()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
										ui.TextInput(sshPortSig).Key("conn-ssh-p").Style(style.Font(FontMono), style.Height(28))
									})
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
										ui.Text(locales.DbConnSSHUser()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
										ui.TextInput(sshUserSig).Key("conn-ssh-u").Style(style.Font(FontMono), style.Height(28))
									})
								})
								ui.Row().Style(style.Gap(8)).Children(func() {
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
										ui.Text(locales.DbConnSSHKey()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
										ui.TextInput(sshKeySig).Placeholder("~/.ssh/id_ed25519").Key("conn-ssh-k").Style(style.Font(FontMono), style.Height(28))
									})
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
										ui.Text(locales.DbConnSSHPassphrase()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
										ui.TextInput(sshPassSig).Password(true).Key("conn-ssh-pp").Style(style.Height(28))
									})
								})
							})
						})
					})

					ui.Checkbox(readOnlySig, locales.DbConnReadOnlyLabel()).Key("conn-ro")

					// Allow MCP (read-only) opt-in toggle card
					ui.Column().Key("conn-mcp-card").Style(style.Padding(10, 12), style.Gap(8), style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
						ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Width(28), style.Height(28), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Background(style.Palette.
								Background), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
								ui.Icon(Icon("plug")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
							})
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								ui.Text(locales.DbAllowMCPLabel()).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
								ui.Text(locales.DbAllowMCPDesc()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							})
							toggle("conn-allow-mcp", allowMCPSig).Label(locales.DbAllowMCPLabel())
						})
						ui.Dynamic(func() {
							eng := dbview.NormalizeEngine(engineSig.Get())
							host := strings.TrimSpace(hostSig.Get())
							envTag := envSig.Get()
							nonLocalHost := eng != dbview.EngineSQLite && host != "" &&
								host != "127.0.0.1" && !strings.EqualFold(host, "localhost") && host != "::1"
							if allowMCPSig.Get() && (envTag == string(dbview.EnvProd) || envTag == string(dbview.EnvStaging) || nonLocalHost) {
								envLabel := host
								switch envTag {
								case string(dbview.EnvProd):
									envLabel = locales.DbEnvProd()
								case string(dbview.EnvStaging):
									envLabel = locales.DbEnvStaging()
								}
								ui.Row().Key("conn-mcp-warn").Style(style.Padding(8, 10), style.Gap(8), style.Radius(8), style.Background(pal.WarningSoft), style.Align(style.Start)).Children(func() {
									ui.Icon(Icon("triangle-alert")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Margin(1, 0, 0, 0), style.TextColor(style.Palette.Warning))
									ui.Text(locales.DbAllowMCPProdWarn(envLabel)).Style(style.FontSize(11.5), style.TextColor(pal.WarningText))
								})
							}
						})
					})

					ui.Dynamic(func() {
						a.readDB()
						if d.formErr != "" {
							warningRow(d.formErr)
						}
						if d.testErr != "" {
							warningRow(d.testErr)
						}
						if d.testOK != "" {
							ui.Row().Style(style.Padding(8, 12), style.Radius(8), style.Background(pal.SuccessSoft), style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.Icon(Icon("circle-check")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Success))
								ui.Text(d.testOK).Style(style.FontSize(12), style.TextColor(pal.SuccessText))
							})
						}
					})
				})
			})

			// Dialog footer
			dialogFooter(func() {
				ui.Button(func() string {
					a.readDB()
					if d.testing {
						return locales.DbConnTesting()
					}
					return locales.DbConnTestBtn()
				}).Key("conn-test").Style(style.Height(controlHeight)).Disabled(func() bool {
					a.readDB()
					return d.testing || a.TestDatabaseConnection == nil
				}).OnClick(func() {
					syncToState()
					prof := d.toProfile()
					creds := dbview.Credentials{Password: d.password, SSHPassphrase: d.sshPassphrase}
					d.testing = true
					d.testOK = ""
					d.testErr = ""
					a.NotifyDB()
					a.TestDatabaseConnection(prof, creds, func(lat time.Duration, ver string, err error) {
						d.testing = false
						if err != nil {
							d.testErr = err.Error()
							a.NotifyDB()
							return
						}
						msg := locales.DbConnTestOK(int(lat.Milliseconds()))
						if ver != "" {
							msg += " · " + ver
						}
						d.testOK = msg
						a.NotifyDB()
					})
				})
				ui.Box().Style(style.Grow(1))
				ui.Button(locales.DbConnSaveOnly()).Key("conn-save").Style(style.Height(controlHeight)).OnClick(func() {
					syncToState()
					a.saveConnDialogProfile(false)
				})
				ui.PrimaryButton(locales.DbConnSaveConnect()).Key("conn-connect").Style(style.Height(controlHeight)).OnClick(func() {
					syncToState()
					a.saveConnDialogProfile(true)
				})
			})
		})
	})
}

func (a *App) saveConnDialogProfile(connectNow bool) {
	d := &a.dbConnDlg
	prof := d.toProfile()
	creds := dbview.Credentials{Password: d.password, SSHPassphrase: d.sshPassphrase}
	a.DatabaseProfiles = store.UpsertDatabaseProfile(a.DatabaseProfiles, prof)
	if a.OnSettings != nil {
		a.OnSettings()
	}
	if a.SaveDatabaseSecret != nil {
		if d.rememberKeychain && d.password != "" {
			a.SaveDatabaseSecret(prof.PasswordSecretKey(), d.password, nil)
		}
		if d.rememberKeychain && d.sshEnabled && d.sshPassphrase != "" {
			a.SaveDatabaseSecret(prof.SSHPassphraseSecretKey(), d.sshPassphrase, nil)
		}
	}
	d.open = false
	a.NotifyDB()
	if connectNow {
		a.openDatabaseProfile(prof, creds)
	} else if a.dbView.profile.ID != "" && a.dbView.profile.ID == prof.ID {
		a.dbView.profile = prof
		a.NotifyDB()
	}
}

func (a *App) openBackupDialog(profile store.DatabaseProfile, database string) {
	eng := dbview.NormalizeEngine(profile.Engine)
	format := "custom"
	ext := "dump"
	switch eng {
	case dbview.EngineMySQL, dbview.EngineMariaDB:
		format = "sql"
		ext = "sql"
	case dbview.EngineSQLite:
		format = "sqlite"
		ext = "sqlite"
	}
	base := cmp.Or(database, filepath.Base(profile.File), "backup")
	defaultName := fmt.Sprintf("%s-%s.%s", base, time.Now().Format("20060102-1504"), ext)
	defaultPath := filepath.Join(a.Home, "Downloads", defaultName)
	if a.Home == "" {
		defaultPath = defaultName
	}
	a.dbBackupDlg = dbBackupDialogState{
		open:     true,
		profile:  profile,
		database: database,
		format:   format,
		path:     defaultPath,
	}
	a.NotifyDB()
}

func (a *App) dbBackupDialogView() {
	d := &a.dbBackupDlg
	openSig := boundSignal(func() bool {
		a.readDB()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDB()
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		eng := dbview.NormalizeEngine(d.profile.Engine)
		modeSig := ui.NewSignal(d.mode)
		formatSig := ui.NewSignal(d.format)
		scopeSig := ui.NewSignal(d.scope)
		pathSig := ui.NewSignal(d.path)

		styleDBDialog(backdrop, panel, 520, 0)
		panel.Children(func() {
			dialogHeader(locales.DbBackupModalTitle(), "", "bak-x", func() { openSig.Set(false) })

			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
				segments("bak-mode", modeSig, []segment{
					{locales.DbBackupModeBackup(), ""},
					{locales.DbBackupModeRestore(), ""},
				})

				ui.Show(func() bool {
					return modeSig.Get() == 0 && eng != dbview.EngineSQLite
				}, func() {
					if eng == dbview.EnginePostgres {
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Text(locales.DbBackupFormatLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
							styledSelect(formatSig, []string{"custom", "sql"}).Style(style.Width(style.Fill), style.Height(30))
						})
					}
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(locales.DbBackupScopeLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
						segments("bak-scope", scopeSig, []segment{
							{locales.DbBackupScopeAll(), ""},
							{locales.DbBackupScopeSchema(), ""},
							{locales.DbBackupScopeData(), ""},
						})
					})
				})

				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text(locales.DbBackupPathLabel()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
					ui.Row().Style(style.Gap(6)).Children(func() {
						ui.TextInput(pathSig).Key("bak-path").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(30))
						ui.Button(locales.DbConnBrowse()).Key("bak-pick").Style(style.Height(30)).OnClick(func() {
							if modeSig.Peek() == 1 && a.PickPath != nil {
								a.PickPath(locales.DbBackupModeRestore(), false, func(chosen string, _ error) {
									if chosen != "" {
										pathSig.Set(chosen)
									}
								})
							} else if a.SaveBackupPath != nil {
								a.SaveBackupPath(filepath.Base(pathSig.Peek()), []string{"dump", "sql", "sqlite"}, func(chosen string, _ error) {
									if chosen != "" {
										pathSig.Set(chosen)
									}
								})
							}
						})
					})
				})

				if eng != dbview.EngineSQLite {
					ui.Row().Style(style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Icon(Icon("shield")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint), style.NoShrink(true))
						ui.Text(locales.DbBackupSafetyNote()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					})
				}
				ui.Dynamic(func() {
					a.readDB()
					if d.err != "" {
						warningRow(d.err)
					}
				})
			})

			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("bak-cancel").Style(style.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
				ui.PrimaryButton(locales.DbBackupReviewPlan()).Key("bak-go").Style(style.Height(controlHeight)).Disabled(a.BuildDBBackupPlan == nil).OnClick(func() {
					d.mode = modeSig.Peek()
					d.format = formatSig.Peek()
					d.scope = scopeSig.Peek()
					d.path = pathSig.Peek()
					scope := ops.BackupScopeAll
					switch d.scope {
					case 1:
						scope = ops.BackupScopeSchemaOnly
					case 2:
						scope = ops.BackupScopeDataOnly
					}
					opts := ops.BackupOptions{
						Profile:  d.profile,
						Database: d.database,
						Format:   ops.BackupFormat(d.format),
						Scope:    scope,
						Path:     d.path,
					}
					a.BuildDBBackupPlan(a.dbView.sessionID, opts, d.mode == 1, func(plan ops.Plan, err error) {
						if err != nil {
							d.err = err.Error()
							a.NotifyDB()
							return
						}
						d.open = false
						a.NotifyDB()
						a.Propose(plan)
					})
				})
			})
		})
	})
}

func (a *App) openCreateDBDialog() {
	a.dbCreateDlg = dbCreateDialogState{open: true}
	a.NotifyDB()
}

func (a *App) dbCreateDBDialogView() {
	d := &a.dbCreateDlg
	openSig := boundSignal(func() bool {
		a.readDB()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDB()
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		nameSig := ui.NewSignal(d.name)
		styleDBDialog(backdrop, panel, 420, 0)
		panel.Children(func() {
			dialogHeader(locales.DbCreateDBTitle(), "", "cdb-x", func() { openSig.Set(false) })
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(10)).Children(func() {
				ui.TextInput(nameSig).Placeholder(locales.DbCreateDBPlaceholder()).Key("cdb-name").Style(style.Font(FontMono), style.Height(32))
				ui.Dynamic(func() {
					a.readDB()
					if d.err != "" {
						warningRow(d.err)
					}
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("cdb-cancel").Style(style.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
				ui.PrimaryButton(locales.DbBackupReviewPlan()).Key("cdb-go").Style(style.Height(controlHeight)).Disabled(a.BuildDBCreatePlan == nil).OnClick(func() {
					d.name = nameSig.Peek()
					a.BuildDBCreatePlan(a.dbView.sessionID, a.dbView.profile, d.name, func(plan ops.Plan, err error) {
						if err != nil {
							d.err = err.Error()
							a.NotifyDB()
							return
						}
						d.open = false
						a.NotifyDB()
						a.Propose(plan)
					})
				})
			})
		})
	})
}

func (a *App) openDropDBDialog(dbName string) {
	a.dbDropDlg = dbDropDialogState{open: true, dbName: dbName}
	a.NotifyDB()
}

func (a *App) dbDropDBDialogView() {
	d := &a.dbDropDlg
	openSig := boundSignal(func() bool {
		a.readDB()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDB()
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		confirmSig := ui.NewSignal(d.confirm)
		styleDBDialog(backdrop, panel, 440, 0)
		panel.Children(func() {
			dialogHeaderColored(locales.DbDropDBTitle(d.dbName), "", style.Palette.Danger, "ddb-x", func() { openSig.Set(false) })
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(10)).Children(func() {
				ui.Text(locales.DbDropDBPrompt(d.dbName)).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
				ui.TextInput(confirmSig).Placeholder(d.dbName).Key("ddb-confirm").Style(style.Font(FontMono), style.Height(32))
				ui.Dynamic(func() {
					a.readDB()
					if d.err != "" {
						warningRow(d.err)
					}
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("ddb-cancel").Style(style.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
				ui.PrimaryButton(locales.DbBackupReviewPlan()).Key("ddb-go").Style(style.Height(controlHeight)).
					Disabled(func() bool {
						return strings.TrimSpace(confirmSig.Get()) != d.dbName || a.BuildDBDropPlan == nil
					}).OnClick(func() {
					a.BuildDBDropPlan(a.dbView.sessionID, a.dbView.profile, d.dbName, func(plan ops.Plan, err error) {
						if err != nil {
							d.err = err.Error()
							a.NotifyDB()
							return
						}
						d.open = false
						a.NotifyDB()
						a.Propose(plan)
					})
				})
			})
		})
	})
}

func (a *App) dbStagedSQLDialogView() {
	s := &a.dbView
	openSig := boundSignal(func() bool {
		a.readDB()
		return s.stagedDlgOpen
	}, func(v bool) {
		s.stagedDlgOpen = v
		a.NotifyDB()
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 580, 560)
		panel.Children(func() {
			dialogHeader(locales.DbStagedDialogTitle(), locales.DbStagedDialogSub(), "stg-x", func() { openSig.Set(false) })
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(10)).Children(func() {
				ui.ScrollView().Style(style.MaxHeight(300), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Padding(10, 12)).Children(func() {
					ui.Text(s.stagedDlgPlan.SQLPreview).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText)).Selectable()
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("stg-cancel").Style(style.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
				ui.PrimaryButton(locales.DbStagedApplyBtn()).Key("stg-apply").Style(style.Height(controlHeight)).Disabled(a.ApplyDBStaged == nil).OnClick(func() {
					tabID := s.stagedDlgTab
					plan := s.stagedDlgPlan
					seq := s.seq
					s.stagedDlgOpen = false
					var tab *dbOpenTab
					for _, tb := range s.tabs {
						if tb.id == tabID {
							tab = tb
							tab.stagedBusy = true
							break
						}
					}
					a.NotifyDB()
					a.ApplyDBStaged(s.sessionID, plan, func(affected int64, err error) {
						if a.dbView.seq != seq {
							return
						}
						if tab != nil {
							tab.stagedBusy = false
						}
						if err != nil {
							if tab != nil {
								tab.stagedErr = err.Error()
							} else {
								a.planErr = err.Error()
								a.Notify()
							}
							a.NotifyDB()
							return
						}
						a.notice = locales.DbStagedAppliedToast(int(affected))
						a.Notify()
						a.NotifyDB()
						if tab != nil {
							a.fetchTabPage(tab)
						}
					})
				})
			})
		})
	})
}

func (a *App) dbSQLConfirmDialogView() {
	s := &a.dbView
	openSig := boundSignal(func() bool {
		a.readDB()
		return s.sqlConfirmOpen
	}, func(v bool) {
		s.sqlConfirmOpen = v
		a.NotifyDB()
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 520, 0)
		panel.Children(func() {
			dialogHeaderColored(locales.DbSQLConfirmTitle(), locales.DbSQLConfirmBody(), style.Palette.Danger, "sqlc-x", func() { openSig.Set(false) })
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(10)).Children(func() {
				ui.ScrollView().Style(style.MaxHeight(180), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Padding(10, 12)).Children(func() {
					ui.Text(s.sqlConfirmQuery).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText)).Selectable()
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("sqlc-cancel").Style(style.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
				ui.PrimaryButton(locales.DbSQLConfirmRun()).Key("sqlc-run").Style(style.Height(controlHeight)).OnClick(func() {
					q := s.sqlConfirmQuery
					explain := s.sqlConfirmExplain
					tabID := s.sqlConfirmTabID
					s.sqlConfirmOpen = false
					a.NotifyDB()
					if i := slices.IndexFunc(s.tabs, func(tb *dbOpenTab) bool { return tb.id == tabID }); i >= 0 {
						a.executeSQLQuery(s.tabs[i], q, explain)
					}
				})
			})
		})
	})
}

func looksLikeJSON(s string) bool {
	tr := strings.TrimSpace(s)
	return len(tr) >= 2 && ((tr[0] == '{' && tr[len(tr)-1] == '}') || (tr[0] == '[' && tr[len(tr)-1] == ']'))
}

func formatJSONPretty(raw string) (string, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(strings.TrimSpace(raw)), "", "  "); err != nil {
		return "", err
	}
	return out.String(), nil
}

func formatJSONCompact(raw string) (string, error) {
	var out bytes.Buffer
	if err := json.Compact(&out, []byte(strings.TrimSpace(raw))); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (a *App) dbExpandFieldDialogView() {
	c := ui.Current()
	d := &a.dbExpandDlg
	openSig := boundSignal(func() bool {
		a.readDB()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDB()
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		valueSig := ui.NewSignal(d.value)
		ui.Watch(valueSig.Get, func(v, _ string) {
			d.value = v
			if d.jsonErr != "" {
				d.jsonErr = ""
				a.NotifyDB()
			}
		})

		styleDBDialog(backdrop, panel, 640, 620)
		panel.Children(func() {
			dialogHeader(locales.DbExpandModalTitle(d.colName), "", "exp-x", func() { openSig.Set(false) })
			ui.Column().Style(style.Padding(16, dialogPadX), style.Height(380), style.Gap(8)).Children(func() {
				ui.TextArea(valueSig).Key("exp-ta").Style(style.Font(FontMono), style.Width(style.Fill), style.Height(style.Fill)).Disabled(!d.editable)
				ui.Dynamic(func() {
					a.readDB()
					if d.jsonErr != "" {
						ui.Text(locales.DbJSONInvalid(d.jsonErr)).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger), style.NoShrink(true))
					}
				})
			})
			dialogFooter(func() {
				ui.Show(func() bool {
					return d.isJSON || looksLikeJSON(valueSig.Get())
				}, func() {
					ui.Button(locales.DbJSONFormat()).Key("exp-json-fmt").Style(style.Height(controlHeight)).OnClick(func() {
						formatted, err := formatJSONPretty(d.value)
						if err != nil {
							d.jsonErr = err.Error()
							a.NotifyDB()
							return
						}
						d.value = formatted
						d.jsonErr = ""
						valueSig.Set(formatted)
						a.NotifyDB()
					})
					ui.Button(locales.DbJSONMinify()).Key("exp-json-min").Style(style.Height(controlHeight)).OnClick(func() {
						compact, err := formatJSONCompact(d.value)
						if err != nil {
							d.jsonErr = err.Error()
							a.NotifyDB()
							return
						}
						d.value = compact
						d.jsonErr = ""
						valueSig.Set(compact)
						a.NotifyDB()
					})
				})
				ui.Box().Style(style.Grow(1))
				ui.Button(locales.DbCtxCopyValue()).Key("exp-copy").Style(style.Height(controlHeight)).OnClick(func() {
					c.WriteClipboard(d.value)
					c.Toast(locales.DbCopiedToast())
				})
				if d.editable {
					ui.PrimaryButton(locales.DbConnSaveOnly()).Key("exp-save").Style(style.Height(controlHeight)).OnClick(func() {
						for _, tab := range a.dbView.tabs {
							if tab.id == d.tabID {
								a.applyInspectorChange(tab, d.colName, d.value)
								break
							}
						}
						openSig.Set(false)
					})
				} else {
					ui.Button(locales.OpClose()).Key("exp-close").Style(style.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
				}
			})
		})
	})
}

func dbEngineOptionMeta(raw string) (iconKey, label string) {
	eng := dbview.NormalizeEngine(raw)
	switch eng {
	case dbview.EnginePostgres:
		return "brand/postgresql", eng.DisplayName()
	case dbview.EngineMySQL:
		return "brand/mysql", eng.DisplayName()
	case dbview.EngineMariaDB:
		return "brand/mariadb", eng.DisplayName()
	case dbview.EngineSQLite:
		return "brand/sqlite", eng.DisplayName()
	case dbview.EngineRedis:
		return "brand/redis", eng.DisplayName()
	case dbview.EngineElastic:
		return "brand/elasticsearch", eng.DisplayName()
	case dbview.EngineOpenSearch:
		return "brand/opensearch", eng.DisplayName()
	case dbview.EngineMeilisearch:
		return "brand/meilisearch", eng.DisplayName()
	default:
		return databaseKindIconKey(eng.DisplayName(), string(eng)), eng.DisplayName()
	}
}
