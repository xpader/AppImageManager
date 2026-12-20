// Package registry persists what AppImageManager installed for each app,
// so uninstall can remove exactly the files it created.
package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// App is one installed AppImage and every file created for it.
type App struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	NameZhCN    string   `json:"name_zh_cn,omitempty"`
	Comment     string   `json:"comment,omitempty"`
	CommentZhCN string   `json:"comment_zh_cn,omitempty"`
	Categories  []string `json:"categories,omitempty"`

	AppImage string `json:"appimage"` // absolute path of the installed AppImage
	Dir      string `json:"dir"`      // the app's subdirectory under InstallDir

	Version   string `json:"version,omitempty"`
	SizeBytes int64  `json:"size_bytes"`

	// IconName is the theme icon name (the entry id).
	IconName string `json:"icon_name"`
	// IconFile is the main icon copy stored next to the AppImage.
	IconFile string `json:"icon_file,omitempty"`
	// IconsInstalled are the hicolor icon files written on install.
	IconsInstalled []string `json:"icons_installed,omitempty"`
	// DesktopFiles are the launcher files written on install.
	DesktopFiles []string `json:"desktop_files,omitempty"`
	// DataDirs are config/cache directories detected for the app, offered
	// for deletion on uninstall.
	DataDirs []string `json:"data_dirs,omitempty"`

	InstalledAt time.Time `json:"installed_at"`
}

// Registry is the persisted list of installed apps.
type Registry struct {
	mu   sync.Mutex
	path string
	apps []*App
}

// Path returns the registry file location, under MyGo's user data directory
// (~/.config/<Name> on Linux), alongside the config and window state.
func Path() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "registry.json"), nil
}

// Load reads the registry, returning an empty one when the file is absent.
func Load() (*Registry, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	r := &Registry{path: p}
	data, err := os.ReadFile(r.path)
	if os.IsNotExist(err) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &r.apps); err != nil {
		return nil, err
	}
	return r, nil
}

// Save writes the registry atomically.
func (r *Registry) Save() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveLocked()
}

func (r *Registry) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r.apps, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}

// List returns the installed apps sorted by name.
func (r *Registry) List() []*App {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*App, len(r.apps))
	copy(out, r.apps)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ByID returns the app with the given id, or nil.
func (r *Registry) ByID(id string) *App {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.apps {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// ByPath returns the app whose installed AppImage path matches, or nil.
func (r *Registry) ByPath(path string) *App {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.apps {
		if a.AppImage == path {
			return a
		}
	}
	return nil
}

// Upsert inserts or replaces the record for app.ID.
func (r *Registry) Upsert(app *App) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, a := range r.apps {
		if a.ID == app.ID {
			r.apps[i] = app
			return r.saveLocked()
		}
	}
	r.apps = append(r.apps, app)
	return r.saveLocked()
}

// Remove deletes the record with the given id; reports whether it existed.
func (r *Registry) Remove(id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, a := range r.apps {
		if a.ID == id {
			r.apps = append(r.apps[:i], r.apps[i+1:]...)
			return true, r.saveLocked()
		}
	}
	return false, nil
}
