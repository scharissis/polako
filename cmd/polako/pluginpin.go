package main

// A shift keeps the plugin version it started with (issue #1096). The skill
// and the binary ship as a pair, and a run loads whatever plugin is installed
// when it starts, so an update part way through a shift — `polako update`, a
// `claude plugin update`, Claude Code's own auto-update — would put the new
// skill under the old binary. Each installed version has a folder of its own,
// and an update leaves the old one in place, so naming that folder on every
// run is enough.

import (
	"os"
	"path/filepath"
	"sync/atomic"
)

// pluginPin is that folder. Held by pointer because config is copied for each
// run, and nil when there is no one copy to name: those runs load the
// installed plugin.
type pluginPin struct {
	dir string
	// gone is set once the folder turns out to be missing, and never cleared:
	// a shift that went back to it would change version twice.
	gone atomic.Bool
}

// newPluginPin pins the copy installedCopy chose. A session copy comes from
// the operator's own --plugin-dir, which every run already gets.
func newPluginPin(p installedPlugin) *pluginPin {
	if p.ID == "" || p.Scope == "session" || !isPluginDir(p.InstallPath) {
		return nil
	}
	return &pluginPin{dir: p.InstallPath}
}

// isPluginDir asks for the manifest and not just the folder. --plugin-dir
// names a plugin with no manifest after its folder, here a version number, so
// pinning one would leave the skill's own command unknown.
func isPluginDir(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	return err == nil && info.Mode().IsRegular()
}

// path is the folder to pass as --plugin-dir, or "" for no flag.
func (p *pluginPin) path() string {
	if p == nil || p.gone.Load() {
		return ""
	}
	return p.dir
}

// checkPluginPin runs before each run is built. Claude Code can delete an old
// version 14 days after an update, and a shift can outlive that. A run told to
// load a missing folder would have no skill at all, so it's better off with
// the installed plugin.
func (c config) checkPluginPin() {
	if dir := c.plugin.path(); dir == "" || isPluginDir(dir) {
		return
	}
	c.plugin.gone.Store(true)
	c.narrate(sevWarning, "The plugin version this shift started with (%s) has been deleted, so its runs now load "+
		"the installed one, which may not match this binary. To get a matching pair, stop the shift, "+
		"run `polako update` and start it again", c.pluginVersion)
}

// ranPluginVersion is the plugin version for a run's record. With the pinned
// folder gone nobody asked which one loaded instead, and a wrong version in
// the run data is worse than none.
func (c config) ranPluginVersion() string {
	if c.plugin != nil && c.plugin.gone.Load() {
		return ""
	}
	return c.pluginVersion
}
