package manager

import (
	"os"
	"path/filepath"
	"strings"

	"appimagemanager/internal/xdg"
)

// DetectDataDirs lists existing config/cache/data directories that likely
// belong to the app (matched by its display name, id or StartupWMClass).
// They are recorded so uninstall can offer to remove them.
func DetectDataDirs(name, id, wmClass string) []string {
	guesses := make([]string, 0, 6)
	addGuess := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(s) < 3 {
			return
		}
		for _, variant := range []string{s, strings.ToLower(s), strings.ToLower(strings.ReplaceAll(s, " ", ""))} {
			guesses = append(guesses, variant)
		}
	}
	addGuess(name)
	addGuess(id)
	addGuess(wmClass)

	bases := []string{xdg.ConfigHome(), xdg.CacheHome(), xdg.DataHome()}
	seen := map[string]bool{}
	var out []string
	for _, base := range bases {
		for _, guess := range guesses {
			candidate := filepath.Join(base, guess)
			if seen[candidate] {
				continue
			}
			seen[candidate] = true
			if st, err := os.Stat(candidate); err == nil && st.IsDir() {
				out = append(out, candidate)
			}
		}
	}
	return out
}
