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
			}
		})
	}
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

func styleDBDialog(backdrop, panel ui.Element, t *ui.Theme, width, maxHeight float32) {
	styleDialogPanel(backdrop, panel, t, width)
	if maxHeight > 0 {
		panel.MaxHeight(maxHeight)
	}
}

func (a *App) dbConnectionDialog(c *ui.Context) {
	d := &a.dbConnDlg
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	eng := dbview.NormalizeEngine(d.engine)
	hasKeychain := a.KeychainAvailable != nil && a.KeychainAvailable()

	dialogBase(c.Key("db-conn-dlg"), &d.open, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, t, 580, 740)
		panel.Children(func() {
			title := locales.DbConnModalNewTitle()
			if d.editing {
				title = locales.DbConnModalEditTitle()
			}
			dialogHeader(c, title, "", "conn-x", func() { d.open = false })

			ui.Scroll(c).MaxHeight(590).Children(func() {
				ui.Column(c).Padding(16, dialogPadX).Gap(12).Children(func() {
					// Quick DSN paste
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, locales.DbConnDSNLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
						ui.Row(c).Gap(6).Children(func() {
							ui.TextInput(c.Key("conn-dsn"), &d.dsnInput).Font(FontMono).Placeholder(locales.DbConnDSNPlaceholder()).Grow(1).MinWidth(0).Height(30)
							ui.Button(c.Key("conn-parse"), locales.DbConnParseDSN()).Height(30).Shrink(0).OnClick(func() {
								parsed, pass, err := dbview.ParseDSN(d.dsnInput)
								if err != nil {
									d.formErr = err.Error()
									return
								}
								d.formErr = ""
								d.engine = parsed.Engine
								d.name = cmp.Or(d.name, parsed.Name)
								d.host = parsed.Host
								if parsed.Port > 0 {
									d.port = strconv.Itoa(parsed.Port)
								}
								d.dbName = parsed.DBName
								d.file = parsed.File
								d.user = parsed.User
								d.password = pass
								d.envTag = parsed.Env
								d.readOnly = parsed.ReadOnly
								d.tlsMode = parsed.TLSMode
							})
						})
					})

					// Engine & Environment row
					ui.Row(c).Gap(10).Children(func() {
						ui.Column(c).Grow(1).Gap(4).Children(func() {
							ui.Text(c, locales.DbConnEngineLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
							sel := styledSelectWith(c.Key("conn-eng"), "", &d.engine, []string{"postgres", "mysql", "mariadb", "sqlite", "redis"}, dbEngineOptionMeta).FillWidth().Height(30)
							if sel.Changed() {
								if def := dbview.NormalizeEngine(d.engine).DefaultPort(); def > 0 {
									d.port = strconv.Itoa(def)
								}
							}
						})
						ui.Column(c).Grow(1).Gap(4).Children(func() {
							ui.Text(c, locales.DbConnEnvLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
							sel := styledSelect(c.Key("conn-env"), &d.envTag, []string{"local", "staging", "prod"}).FillWidth().Height(30)
							if sel.Changed() && d.envTag == "prod" {
								d.readOnly = true
							}
						})
					})

					// Name
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, locales.DbConnNameLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
						ui.TextInput(c.Key("conn-name"), &d.name).Placeholder("Local PostgreSQL").Height(30)
					})

					if eng == dbview.EngineSQLite {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, locales.DbConnFileLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
							ui.Row(c).Gap(6).Children(func() {
								ui.TextInput(c.Key("conn-file"), &d.file).Font(FontMono).Grow(1).MinWidth(0).Height(30)
								if a.PickPath != nil {
									ui.Button(c.Key("conn-pick-file"), locales.DbConnBrowse()).Height(30).OnClick(func() {
										a.PickPath(locales.DbConnFileLabel(), false, func(chosen string, _ error) {
											if chosen != "" {
												d.file = chosen
												if d.name == "" {
													d.name = filepath.Base(chosen)
												}
											}
										})
									})
								}
							})
						})
					} else {
						// Host + Port + DBName
						ui.Row(c).Gap(8).Children(func() {
							ui.Column(c).Grow(2).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, locales.DbConnHostLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
								ui.TextInput(c.Key("conn-host"), &d.host).Font(FontMono).Height(30)
							})
							ui.Column(c).Width(90).Shrink(0).Gap(4).Children(func() {
								ui.Text(c, locales.DbConnPortLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
								ui.TextInput(c.Key("conn-port"), &d.port).Font(FontMono).Height(30)
							})
							if eng != dbview.EngineRedis {
								ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
									ui.Text(c, locales.DbConnDatabaseLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
									ui.TextInput(c.Key("conn-db"), &d.dbName).Font(FontMono).Height(30)
								})
							}
						})

						// User + Password
						ui.Row(c).Gap(8).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, locales.DbConnUserLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
								ui.TextInput(c.Key("conn-user"), &d.user).Font(FontMono).Height(30)
							})
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, locales.DbConnPasswordLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
								ui.TextInput(c.Key("conn-pass"), &d.password).Password().Height(30)
							})
						})

						if hasKeychain {
							ui.Checkbox(c.Key("conn-kc"), &d.rememberKeychain, locales.DbConnRememberKeychain())
						} else {
							ui.Text(c, locales.DbConnSessionOnlyNote()).FontSize(11).TextColor(pal.TextFaint).Wrap()
						}

						// TLS
						ui.Row(c).Gap(8).Children(func() {
							ui.Column(c).Width(150).Shrink(0).Gap(4).Children(func() {
								ui.Text(c, locales.DbConnTLSLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
								styledSelect(c.Key("conn-tls"), &d.tlsMode, []string{"off", "preferred", "required", "verify-ca"}).FillWidth().Height(30)
							})
							if d.tlsMode == "verify-ca" {
								ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
									ui.Text(c, locales.DbConnTLSCAPath()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
									ui.TextInput(c.Key("conn-ca"), &d.tlsCAPath).Font(FontMono).Height(30)
								})
							}
						})

						// SSH 1-hop toggle
						ui.Checkbox(c.Key("conn-ssh-on"), &d.sshEnabled, locales.DbConnSSHToggle())
						if d.sshEnabled {
							ui.Column(c).Padding(10, 12).Gap(8).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
								if len(d.sshHosts) > 0 {
									ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
										ui.Text(c, locales.DbConnSSHConfigPick()).FontSize(11).TextColor(pal.TextFaint)
										for i := 0; i < min(len(d.sshHosts), 6); i++ {
											hostAlias := d.sshHosts[i]
											ui.Button(c.Key("ssh-alias:"+hostAlias), hostAlias).Height(22).OnClick(func() {
												d.sshHost = hostAlias
											})
										}
									})
								}
								ui.Row(c).Gap(8).Children(func() {
									ui.Column(c).Grow(2).MinWidth(0).Gap(4).Children(func() {
										ui.Text(c, locales.DbConnSSHHost()).FontSize(11).TextColor(t.TextMuted)
										ui.TextInput(c.Key("conn-ssh-h"), &d.sshHost).Font(FontMono).Height(28)
									})
									ui.Column(c).Width(80).Shrink(0).Gap(4).Children(func() {
										ui.Text(c, locales.DbConnSSHPort()).FontSize(11).TextColor(t.TextMuted)
										ui.TextInput(c.Key("conn-ssh-p"), &d.sshPort).Font(FontMono).Height(28)
									})
									ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
										ui.Text(c, locales.DbConnSSHUser()).FontSize(11).TextColor(t.TextMuted)
										ui.TextInput(c.Key("conn-ssh-u"), &d.sshUser).Font(FontMono).Height(28)
									})
								})
								ui.Row(c).Gap(8).Children(func() {
									ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
										ui.Text(c, locales.DbConnSSHKey()).FontSize(11).TextColor(t.TextMuted)
										ui.TextInput(c.Key("conn-ssh-k"), &d.sshKeyPath).Font(FontMono).Placeholder("~/.ssh/id_ed25519").Height(28)
									})
									ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
										ui.Text(c, locales.DbConnSSHPassphrase()).FontSize(11).TextColor(t.TextMuted)
										ui.TextInput(c.Key("conn-ssh-pp"), &d.sshPassphrase).Password().Height(28)
									})
								})
							})
						}
					}

					ui.Checkbox(c.Key("conn-ro"), &d.readOnly, locales.DbConnReadOnlyLabel())

					// Allow MCP (read-only) opt-in toggle card
					ui.Column(c.Key("conn-mcp-card")).Padding(10, 12).Gap(8).Radius(10).
						Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(28, 28).Radius(7).Center().Shrink(0).
								Background(t.Background).BorderWidth(1).BorderColor(pal.Line).Children(func() {
								ui.Icon(c, Icon("plug")).Size(14, 14).TextColor(t.TextMuted)
							})
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, locales.DbAllowMCPLabel()).FontSize(12.5).FontWeight(500).SingleLine()
								ui.Text(c, locales.DbAllowMCPDesc()).FontSize(11).TextColor(t.TextMuted).Wrap()
							})
							toggle(c, "conn-allow-mcp", &d.allowMCP).Label(locales.DbAllowMCPLabel())
						})
						host := strings.TrimSpace(d.host)
						nonLocalHost := eng != dbview.EngineSQLite && host != "" &&
							host != "127.0.0.1" && !strings.EqualFold(host, "localhost") && host != "::1"
						if d.allowMCP && (d.envTag == string(dbview.EnvProd) || d.envTag == string(dbview.EnvStaging) || nonLocalHost) {
							envLabel := host
							switch d.envTag {
							case string(dbview.EnvProd):
								envLabel = locales.DbEnvProd()
							case string(dbview.EnvStaging):
								envLabel = locales.DbEnvStaging()
							}
							ui.Row(c.Key("conn-mcp-warn")).Padding(8, 10).Gap(8).Radius(8).
								Background(pal.WarningSoft).AlignItems(ui.Start).Children(func() {
								ui.Icon(c, Icon("triangle-alert")).Size(14, 14).Shrink(0).Margin(1, 0, 0, 0).TextColor(t.Warning)
								ui.Text(c, locales.DbAllowMCPProdWarn(envLabel)).FontSize(11.5).TextColor(pal.WarningText).Wrap()
							})
						}
					})

					if d.formErr != "" {
						warningRow(c, d.formErr)
					}
					if d.testErr != "" {
						warningRow(c, d.testErr)
					}
					if d.testOK != "" {
						ui.Row(c).Padding(8, 12).Radius(8).Background(pal.SuccessSoft).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, Icon("circle-check")).Size(14, 14).TextColor(t.Success)
							ui.Text(c, d.testOK).FontSize(12).TextColor(pal.SuccessText)
						})
					}
				})
			})

			// Dialog footer
			dialogFooter(c, func() {
				testLabel := locales.DbConnTestBtn()
				if d.testing {
					testLabel = locales.DbConnTesting()
				}
				ui.Button(c.Key("conn-test"), testLabel).Height(controlHeight).Disabled(d.testing || a.TestDatabaseConnection == nil).OnClick(func() {
					prof := d.toProfile()
					creds := dbview.Credentials{Password: d.password, SSHPassphrase: d.sshPassphrase}
					d.testing = true
					d.testOK = ""
					d.testErr = ""
					a.TestDatabaseConnection(prof, creds, func(lat time.Duration, ver string, err error) {
						d.testing = false
						if err != nil {
							d.testErr = err.Error()
							return
						}
						msg := locales.DbConnTestOK(int(lat.Milliseconds()))
						if ver != "" {
							msg += " · " + ver
						}
						d.testOK = msg
					})
				})
				ui.Box(c).Grow(1)
				ui.Button(c.Key("conn-save"), locales.DbConnSaveOnly()).Height(controlHeight).OnClick(func() {
					a.saveConnDialogProfile(false)
				})
				ui.PrimaryButton(c.Key("conn-connect"), locales.DbConnSaveConnect()).Height(controlHeight).OnClick(func() {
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
	if connectNow {
		a.openDatabaseProfile(prof, creds)
	} else if a.dbView.profile.ID != "" && a.dbView.profile.ID == prof.ID {
		a.dbView.profile = prof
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
}

func (a *App) dbBackupDialogView(c *ui.Context) {
	d := &a.dbBackupDlg
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	eng := dbview.NormalizeEngine(d.profile.Engine)

	dialogBase(c.Key("db-backup-dlg"), &d.open, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, t, 520, 0)
		panel.Children(func() {
			dialogHeader(c, locales.DbBackupModalTitle(), "", "bak-x", func() { d.open = false })

			ui.Column(c).Padding(16, dialogPadX).Gap(12).Children(func() {
				segments(c, "bak-mode", &d.mode, []segment{
					{locales.DbBackupModeBackup(), ""},
					{locales.DbBackupModeRestore(), ""},
				})

				if d.mode == 0 && eng != dbview.EngineSQLite {
					if eng == dbview.EnginePostgres {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, locales.DbBackupFormatLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
							styledSelect(c.Key("bak-fmt"), &d.format, []string{"custom", "sql"}).FillWidth().Height(30)
						})
					}
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, locales.DbBackupScopeLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
						segments(c, "bak-scope", &d.scope, []segment{
							{locales.DbBackupScopeAll(), ""},
							{locales.DbBackupScopeSchema(), ""},
							{locales.DbBackupScopeData(), ""},
						})
					})
				}

				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, locales.DbBackupPathLabel()).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
					ui.Row(c).Gap(6).Children(func() {
						ui.TextInput(c.Key("bak-path"), &d.path).Font(FontMono).Grow(1).MinWidth(0).Height(30)
						ui.Button(c.Key("bak-pick"), locales.DbConnBrowse()).Height(30).OnClick(func() {
							if d.mode == 1 && a.PickPath != nil {
								a.PickPath(locales.DbBackupModeRestore(), false, func(chosen string, _ error) {
									if chosen != "" {
										d.path = chosen
									}
								})
							} else if a.SaveBackupPath != nil {
								a.SaveBackupPath(filepath.Base(d.path), []string{"dump", "sql", "sqlite"}, func(chosen string, _ error) {
									if chosen != "" {
										d.path = chosen
									}
								})
							}
						})
					})
				})

				if eng != dbview.EngineSQLite {
					ui.Row(c).Padding(8, 10).Radius(8).Background(pal.Subtle).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, Icon("shield")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
						ui.Text(c, locales.DbBackupSafetyNote()).FontSize(11).TextColor(t.TextMuted).Wrap()
					})
				}
				if d.err != "" {
					warningRow(c, d.err)
				}
			})

			dialogFooter(c, func() {
				ui.Button(c.Key("bak-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
				ui.PrimaryButton(c.Key("bak-go"), locales.DbBackupReviewPlan()).Height(controlHeight).Disabled(a.BuildDBBackupPlan == nil).OnClick(func() {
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
							return
						}
						d.open = false
						a.Propose(plan)
					})
				})
			})
		})
	})
}

func (a *App) openCreateDBDialog() {
	a.dbCreateDlg = dbCreateDialogState{open: true}
}

func (a *App) dbCreateDBDialogView(c *ui.Context) {
	d := &a.dbCreateDlg
	if !d.open {
		return
	}
	t := c.Theme()
	dialogBase(c.Key("db-create-dlg"), &d.open, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, t, 420, 0)
		panel.Children(func() {
			dialogHeader(c, locales.DbCreateDBTitle(), "", "cdb-x", func() { d.open = false })
			ui.Column(c).Padding(16, dialogPadX).Gap(10).Children(func() {
				ui.TextInput(c.Key("cdb-name"), &d.name).Font(FontMono).Placeholder(locales.DbCreateDBPlaceholder()).Height(32)
				if d.err != "" {
					warningRow(c, d.err)
				}
			})
			dialogFooter(c, func() {
				ui.Button(c.Key("cdb-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
				ui.PrimaryButton(c.Key("cdb-go"), locales.DbBackupReviewPlan()).Height(controlHeight).Disabled(a.BuildDBCreatePlan == nil).OnClick(func() {
					a.BuildDBCreatePlan(a.dbView.sessionID, a.dbView.profile, d.name, func(plan ops.Plan, err error) {
						if err != nil {
							d.err = err.Error()
							return
						}
						d.open = false
						a.Propose(plan)
					})
				})
			})
		})
	})
}

func (a *App) openDropDBDialog(dbName string) {
	a.dbDropDlg = dbDropDialogState{open: true, dbName: dbName}
}

func (a *App) dbDropDBDialogView(c *ui.Context) {
	d := &a.dbDropDlg
	if !d.open {
		return
	}
	t := c.Theme()
	dialogBase(c.Key("db-drop-dlg"), &d.open, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, t, 440, 0)
		panel.Children(func() {
			dialogHeaderColored(c, locales.DbDropDBTitle(d.dbName), "", t.Danger, "ddb-x", func() { d.open = false })
			ui.Column(c).Padding(16, dialogPadX).Gap(10).Children(func() {
				ui.Text(c, locales.DbDropDBPrompt(d.dbName)).FontSize(12.5).TextColor(t.TextMuted).Wrap()
				ui.TextInput(c.Key("ddb-confirm"), &d.confirm).Font(FontMono).Placeholder(d.dbName).Height(32)
				if d.err != "" {
					warningRow(c, d.err)
				}
			})
			dialogFooter(c, func() {
				ui.Button(c.Key("ddb-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
				ui.PrimaryButton(c.Key("ddb-go"), locales.DbBackupReviewPlan()).Height(controlHeight).
					Disabled(strings.TrimSpace(d.confirm) != d.dbName || a.BuildDBDropPlan == nil).OnClick(func() {
					a.BuildDBDropPlan(a.dbView.sessionID, a.dbView.profile, d.dbName, func(plan ops.Plan, err error) {
						if err != nil {
							d.err = err.Error()
							return
						}
						d.open = false
						a.Propose(plan)
					})
				})
			})
		})
	})
}

func (a *App) dbStagedSQLDialogView(c *ui.Context) {
	s := &a.dbView
	if !s.stagedDlgOpen {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	dialogBase(c.Key("db-staged-dlg"), &s.stagedDlgOpen, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, t, 580, 560)
		panel.Children(func() {
			dialogHeader(c, locales.DbStagedDialogTitle(), locales.DbStagedDialogSub(), "stg-x", func() { s.stagedDlgOpen = false })
			ui.Column(c).Padding(16, dialogPadX).Gap(10).Children(func() {
				ui.Scroll(c).MaxHeight(300).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Padding(10, 12).Children(func() {
					ui.Text(c, s.stagedDlgPlan.SQLPreview).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Wrap().Selectable()
				})
			})
			dialogFooter(c, func() {
				ui.Button(c.Key("stg-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { s.stagedDlgOpen = false })
				ui.PrimaryButton(c.Key("stg-apply"), locales.DbStagedApplyBtn()).Height(controlHeight).Disabled(a.ApplyDBStaged == nil).OnClick(func() {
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
							}
							return
						}
						a.notice = locales.DbStagedAppliedToast(int(affected))
						if tab != nil {
							a.fetchTabPage(tab)
						}
					})
				})
			})
		})
	})
}

func (a *App) dbSQLConfirmDialogView(c *ui.Context) {
	s := &a.dbView
	if !s.sqlConfirmOpen {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	dialogBase(c.Key("db-sqlc-dlg"), &s.sqlConfirmOpen, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, t, 520, 0)
		panel.Children(func() {
			dialogHeaderColored(c, locales.DbSQLConfirmTitle(), locales.DbSQLConfirmBody(), t.Danger, "sqlc-x", func() { s.sqlConfirmOpen = false })
			ui.Column(c).Padding(16, dialogPadX).Gap(10).Children(func() {
				ui.Scroll(c).MaxHeight(180).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Padding(10, 12).Children(func() {
					ui.Text(c, s.sqlConfirmQuery).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Wrap().Selectable()
				})
			})
			dialogFooter(c, func() {
				ui.Button(c.Key("sqlc-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { s.sqlConfirmOpen = false })
				ui.PrimaryButton(c.Key("sqlc-run"), locales.DbSQLConfirmRun()).Height(controlHeight).OnClick(func() {
					q := s.sqlConfirmQuery
					explain := s.sqlConfirmExplain
					tabID := s.sqlConfirmTabID
					s.sqlConfirmOpen = false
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

func (a *App) dbExpandFieldDialogView(c *ui.Context) {
	d := &a.dbExpandDlg
	if !d.open {
		return
	}
	t := c.Theme()
	showJSONTools := d.isJSON || looksLikeJSON(d.value)

	dialogBase(c.Key("db-expand-dlg"), &d.open, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, t, 640, 620)
		panel.Children(func() {
			dialogHeader(c, locales.DbExpandModalTitle(d.colName), "", "exp-x", func() { d.open = false })
			ui.Column(c).Padding(16, dialogPadX).Height(380).Gap(8).Children(func() {
				ta := ui.TextArea(c.Key("exp-ta"), &d.value).Font(FontMono).Fill().Disabled(!d.editable)
				if ta.Changed() {
					d.jsonErr = ""
				}
				if d.jsonErr != "" {
					ui.Text(c, locales.DbJSONInvalid(d.jsonErr)).FontSize(11.5).TextColor(t.Danger).Wrap().Shrink(0)
				}
			})
			dialogFooter(c, func() {
				if showJSONTools {
					ui.Button(c.Key("exp-json-fmt"), locales.DbJSONFormat()).Height(controlHeight).OnClick(func() {
						formatted, err := formatJSONPretty(d.value)
						if err != nil {
							d.jsonErr = err.Error()
							return
						}
						d.value = formatted
						d.jsonErr = ""
					})
					ui.Button(c.Key("exp-json-min"), locales.DbJSONMinify()).Height(controlHeight).OnClick(func() {
						compact, err := formatJSONCompact(d.value)
						if err != nil {
							d.jsonErr = err.Error()
							return
						}
						d.value = compact
						d.jsonErr = ""
					})
				}
				ui.Box(c).Grow(1)
				ui.Button(c.Key("exp-copy"), locales.DbCtxCopyValue()).Height(controlHeight).OnClick(func() {
					c.WriteClipboard(d.value)
					c.Toast(locales.DbCopiedToast())
				})
				if d.editable {
					ui.PrimaryButton(c.Key("exp-save"), locales.DbConnSaveOnly()).Height(controlHeight).OnClick(func() {
						for _, tab := range a.dbView.tabs {
							if tab.id == d.tabID {
								a.applyInspectorChange(tab, d.colName, d.value)
								break
							}
						}
						d.open = false
					})
				} else {
					ui.Button(c.Key("exp-close"), locales.OpClose()).Height(controlHeight).OnClick(func() { d.open = false })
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
	default:
		return "lucide/database", eng.DisplayName()
	}
}
