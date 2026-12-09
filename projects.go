package main

import (
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/internal/watch"
	"github.com/Blinks44/hearth/locales"
)

// projectList keeps the user's projects: their folders in the settings,
// and what was read in them shown by the app. Its methods run on the UI
// thread; reading and saving go in the background.
type projectList struct {
	win         *mygo.Window
	app         *hearthui.App
	dir         string // where the settings are kept; "" keeps them nowhere
	settings    store.Settings
	reads       int               // the latest read, whose result alone is shown
	watch       *watch.Service    // follows the project folders; nil follows none
	watchPaused bool              // true while hidden in tray to release watcher FDs
	env         func() sysenv.Env // terminal environment for project checks
	onRead      func()            // called on UI thread after Projects are updated

	saving sync.Mutex   // one save at a time
	saves  atomic.Int64 // the latest save, which an older one does not undo
}

// pauseWatch stops per-project folder watchers while the main window is hidden
// in the tray, releasing macOS kqueue/directory file descriptors.
func (l *projectList) pauseWatch() {
	if l.watchPaused {
		return
	}
	l.watchPaused = true
	if l.watch != nil {
		l.watch.Projects(nil)
	}
}

// resumeWatch re-enables project folder watchers and refreshes projects after
// the main window returns from the tray.
func (l *projectList) resumeWatch() {
	if !l.watchPaused {
		return
	}
	l.watchPaused = false
	l.read()
}

// read reads every project again and shows them, and follows their
// folders.
func (l *projectList) read() {
	if l.watch != nil && !l.watchPaused {
		l.watch.Projects(l.dirs())
	}
	l.reads++
	gen := l.reads
	dirs := l.dirs()
	var env sysenv.Env
	if l.env != nil {
		env = slices.Clone(l.env())
	}
	go func() {
		ps := make([]projects.Project, len(dirs))
		for i, d := range dirs {
			ps[i] = projects.ReadWithEnv(d, env)
		}
		l.win.Update(func() {
			if gen == l.reads {
				l.app.Projects = ps
				if l.onRead != nil {
					l.onRead()
				}
			}
		})
	}()
}

// update shows p, read again after its files changed, in place of what
// was read of its folder before.
func (l *projectList) update(p projects.Project) {
	ps := slices.Clone(l.app.Projects)
	if i := slices.IndexFunc(ps, func(old projects.Project) bool { return old.Dir == p.Dir }); i >= 0 {
		ps[i] = p
		l.app.Projects = ps
	}
}

// choose asks for a folder and offers to add it with the projects nested
// in it.
func (l *projectList) choose() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: l.win, Directory: true, Title: locales.AddProjectTitle(), ButtonLabel: locales.AddFolder(),
		})
		if err != nil {
			log.Print(err)
		}
		if len(paths) == 0 {
			return
		}
		root, nested := projects.Find(paths[0])
		l.win.Update(func() { l.app.Offer(root, nested) })
	}()
}

// find offers projects from the usual code folders when the user asks.
func (l *projectList) find() {
	home := l.app.Home
	go func() {
		folders, found := projects.Suggest(home)
		l.win.Update(func() {
			l.app.OfferFound(folders, found, time.Now())
		})
	}()
}

// add adds the folders not added yet, normalizing paths and merging symlink duplicates.
func (l *projectList) add(dirs []string) {
	for _, d := range dirs {
		canon := store.CanonicalProjectPath(d)
		if canon == "" {
			continue
		}
		l.settings.Projects = append(l.settings.Projects, store.Project{Path: canon})
	}
	l.settings.Projects, _ = store.DeduplicateProjects(l.settings.Projects)
	l.save()
	l.read()
}

// remove takes the project in dir off the list; the folder stays.
func (l *projectList) remove(dir string) {
	key := store.ProjectPathKey(dir)
	l.settings.Projects = slices.DeleteFunc(l.settings.Projects, func(p store.Project) bool {
		return store.ProjectPathKey(p.Path) == key
	})
	l.app.Projects = slices.DeleteFunc(slices.Clone(l.app.Projects), func(p projects.Project) bool {
		return store.ProjectPathKey(p.Dir) == key
	})
	l.app.KubeLinks = l.kubeLinks()
	if l.watch != nil && !l.watchPaused {
		l.watch.Projects(l.dirs())
	}
	l.save()
}

// linkKube links the project in dir to a Kubernetes context, or unlinks
// it when link is nil.
func (l *projectList) linkKube(dir string, link *store.KubeLink) {
	key := store.ProjectPathKey(dir)
	i := slices.IndexFunc(l.settings.Projects, func(p store.Project) bool {
		return store.ProjectPathKey(p.Path) == key
	})
	if i < 0 {
		return
	}
	l.settings.Projects = slices.Clone(l.settings.Projects)
	l.settings.Projects[i].Kube = link
	l.app.KubeLinks = l.kubeLinks()
	l.save()
}

// kubeLinks are the projects' Kubernetes links by folder.
func (l *projectList) kubeLinks() map[string]store.KubeLink {
	links := map[string]store.KubeLink{}
	for _, p := range l.settings.Projects {
		if p.Kube != nil {
			links[p.Path] = *p.Kube
		}
	}
	return links
}

func (l *projectList) save() {
	if l.dir == "" {
		return
	}
	s := l.settings.Clone()
	gen := l.saves.Add(1)
	go func() {
		l.saving.Lock()
		defer l.saving.Unlock()
		if gen != l.saves.Load() {
			return
		}
		if err := store.SaveSettings(l.dir, s); err != nil {
			log.Print(err)
			l.win.Update(func() { l.app.SettingsError = locales.SettingsError(err.Error()) })
		} else {
			l.win.Update(func() { l.app.SettingsError = "" })
		}
	}()
}

func (l *projectList) dirs() []string {
	dirs := make([]string, len(l.settings.Projects))
	for i, p := range l.settings.Projects {
		dirs[i] = p.Path
	}
	return dirs
}
