package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// updateFixture is the common update: both halves one
// release behind, the binary go-installed.
func updateFixture() []updateHalf {
	p := pluginPlan{state: pluginFound, version: "0.51.0", id: "polako@scharissis", scope: "user", marketplace: "scharissis"}
	b := binaryPlan{tier: tierModule, current: "0.51.0"}
	return []updateHalf{pluginHalf(p, "0.52.0"), binaryHalf(context.Background(), config{}, b, "0.52.0")}
}

func noopRun(updateHalf) error { return nil }

// A real run says what it did, not what it ran: the commands are -check's
// by-hand recipe, and on a real run they read as steps left for you.
func TestWriteUpdateRealRun(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if err := writeUpdate(&out, report{}, "0.52.0", false, updateFixture(), noopRun); err != nil {
		t.Fatal(err)
	}
	want := "polako 0.52.0 is the newest release\n" +
		"\n" +
		"Plugin  updated 0.51.0 → 0.52.0\n" +
		"Binary  updated 0.51.0 → 0.52.0\n" +
		"\n" +
		"A shift that's already running finishes on the version it started with.\n" +
		"What's new since 0.51.0: https://github.com/scharissis/polako/blob/v0.52.0/CHANGELOG.md\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestWriteUpdateCheckListsTheCommands(t *testing.T) {
	t.Parallel()
	ran := false
	var out strings.Builder
	err := writeUpdate(&out, report{}, "0.52.0", true, updateFixture(), func(updateHalf) error { ran = true; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if ran {
		t.Error("-check ran a half")
	}
	want := "polako 0.52.0 is the newest release\n" +
		"\n" +
		"Plugin  0.51.0, can update to 0.52.0\n" +
		"  claude plugin marketplace update scharissis\n" +
		"  claude plugin update polako@scharissis --scope user\n" +
		"Binary  0.51.0, can update to 0.52.0\n" +
		"  go install github.com/scharissis/polako/cmd/polako@v0.52.0\n" +
		"\n" +
		"Next: run `polako update` to update both\n" +
		"What's new since 0.51.0: https://github.com/scharissis/polako/blob/v0.52.0/CHANGELOG.md\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

// On a colour terminal each half shows what it's doing while it runs, then
// the finished row overwrites that line.
func TestWriteUpdateShowsProgressOnATerminal(t *testing.T) {
	t.Parallel()
	rpt := report{tty: true, style: styler{on: true}}
	var out strings.Builder
	if err := writeUpdate(&out, rpt, "0.52.0", false, updateFixture(), noopRun); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"Binary  updating to 0.52.0…\x1b[0m\r\x1b[2K",
		"\x1b[32m✓\x1b[0m Binary  updated 0.51.0 → 0.52.0\n",
		"\n  A shift that's already running finishes",
		"\n  What's new since 0.51.0: ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%q", want, got)
		}
	}
}

// NO_COLOR keeps the marks but drops the in-place rewrite: a terminal that
// asked for no escapes gets none.
func TestWriteUpdateWithoutColourPrintsNoProgress(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if err := writeUpdate(&out, report{tty: true}, "0.52.0", false, updateFixture(), noopRun); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") || strings.Contains(out.String(), "updating") {
		t.Errorf("progress or escapes with colour off:\n%q", out.String())
	}
	if !strings.Contains(out.String(), "✓ Plugin  updated 0.51.0 → 0.52.0\n") {
		t.Errorf("no ✓ on the finished row:\n%s", out.String())
	}
}

func TestWriteUpdateUpToDateIsOneLine(t *testing.T) {
	t.Parallel()
	halves := []updateHalf{
		pluginHalf(pluginPlan{state: pluginFound, version: "0.52.0"}, "0.52.0"),
		binaryHalf(context.Background(), config{}, binaryPlan{tier: tierStamped, current: "0.52.0"}, "0.52.0"),
	}
	var out strings.Builder
	if err := writeUpdate(&out, report{tty: true}, "0.52.0", false, halves, nil); err != nil {
		t.Fatal(err)
	}
	if want := "✓ Up to date: the plugin and the binary are on 0.52.0, the newest release\n"; out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

// A failed plugin update stops before the binary: run the binary anyway
// and the halves no longer match.
func TestWriteUpdateStopsAtTheFirstFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	var ran []string
	var out strings.Builder
	err := writeUpdate(&out, report{}, "0.52.0", false, updateFixture(), func(h updateHalf) error {
		ran = append(ran, h.name)
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if len(ran) != 1 || ran[0] != "Plugin" {
		t.Errorf("ran %v, want the plugin alone", ran)
	}
	if strings.Contains(out.String(), "Binary") || strings.Contains(out.String(), "What's new") {
		t.Errorf("printed past the failure:\n%s", out.String())
	}
}

func TestPluginFailedIsARefusalWithTheCommands(t *testing.T) {
	t.Parallel()
	cause := errors.New("updating the scharissis marketplace: exit status 1")
	p := pluginPlan{state: pluginFound, version: "0.51.0", id: "polako@scharissis", scope: "user", marketplace: "scharissis"}
	err := pluginFailed(cause, p, updateFixture()[1], "0.52.0")
	if err.Error() != cause.Error() || !errors.Is(err, cause) {
		t.Errorf("plain = %q (is cause %v), want the cause's own words", err, errors.Is(err, cause))
	}
	fe, ok := asRefusal(err)
	if !ok {
		t.Fatal("not a refusal")
	}
	block := strings.Join(fe.lines(styler{}), "\n")
	for _, want := range []string{"The binary stays on 0.51.0 too", "claude plugin marketplace update scharissis",
		"claude plugin update polako@scharissis --scope user"} {
		if !strings.Contains(block, want) {
			t.Errorf("block lacks %q:\n%s", want, block)
		}
	}
}

func TestBinaryFailedSaysTheHalvesDiffer(t *testing.T) {
	t.Parallel()
	cause := errors.New("go install: exit status 1")
	err := binaryFailed(cause, binaryPlan{tier: tierModule, current: "0.51.0"}, true, "0.52.0")
	fe, ok := asRefusal(err)
	if !ok {
		t.Fatal("not a refusal")
	}
	block := strings.Join(fe.lines(styler{}), "\n")
	// The block wraps, so the shift's line is looked for on one line.
	if !strings.Contains(strings.Join(strings.Fields(block), " "), runningShiftLine) {
		t.Errorf("the plugin moved, yet nothing says a running shift is safe:\n%s", block)
	}
	for _, want := range []string{"plugin is on 0.52.0 now and the binary is still on 0.51.0",
		"go install " + updateModulePath + "@v0.52.0", "go said: go install: exit status 1"} {
		if !strings.Contains(block, want) {
			t.Errorf("block lacks %q:\n%s", want, block)
		}
	}
	stamped, _ := asRefusal(binaryFailed(cause, binaryPlan{tier: tierStamped, current: "0.51.0"}, false, "0.52.0"))
	if block := strings.Join(stamped.lines(styler{}), "\n"); !strings.Contains(block, releaseURL("0.52.0")) ||
		strings.Contains(block, "plugin is on") {
		t.Errorf("stamped block should point at the release and leave the plugin out:\n%s", block)
	}
}

func TestWriteUpdateSaysToInstallAMissingPlugin(t *testing.T) {
	t.Parallel()
	halves := []updateHalf{
		pluginHalf(pluginPlan{state: pluginNotInstalled}, "0.52.0"),
		binaryHalf(context.Background(), config{}, binaryPlan{tier: tierVCS, current: "a1b2c3d"}, "0.52.0"),
	}
	var out strings.Builder
	if err := writeUpdate(&out, report{}, "0.52.0", false, halves, nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Plugin  not installed\n  claude plugin marketplace add scharissis/polako\n",
		"Binary  built from source (a1b2c3d)", "Next: install the plugin with the two commands above"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "What's new") {
		t.Errorf("nothing was behind, yet it links what's new:\n%s", out.String())
	}
	if strings.Contains(out.String(), "already running") {
		t.Errorf("nothing moved, yet it talks about a running shift:\n%s", out.String())
	}
}

// A go install that lands off PATH still updated something, but the polako
// you run is the old one, so the finished row is a ! with the fix under it.
func TestBinaryHalfOffPathFinishesAsAWarning(t *testing.T) {
	t.Parallel()
	running, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	installDir := t.TempDir()
	cfg := config{dir: t.TempDir(), goBin: fakeCLI(t)}
	setFakeEnv(&cfg, fakeGoEnv, "1")
	setFakeEnv(&cfg, fakeGoGOBINEnv, installDir)
	b := binaryPlan{tier: tierModule, current: "0.51.0", exe: filepath.Join(running, exeBaseName())}

	h := binaryHalf(context.Background(), cfg, b, "0.52.0")
	if h.doneSev != sevWarning || len(h.doneDetail) != 1 || !strings.Contains(h.doneDetail[0], installDir) {
		t.Errorf("done row = %v %q, want a warning naming %s", h.doneSev, h.doneDetail, installDir)
	}
	if len(h.detail) != 2 {
		t.Errorf("-check detail = %q, want the command and the warning", h.detail)
	}
}

func TestOldestBehind(t *testing.T) {
	t.Parallel()
	halves := []updateHalf{{from: "0.51.0"}, {from: "0.49.2"}, {from: "a1b2c3d"}, {}}
	if got := oldestBehind(halves); got != "0.49.2" {
		t.Errorf("oldestBehind = %q, want 0.49.2", got)
	}
}

// A reverted publish moves a newer copy back. It says so, and links no
// what's-new: there's nothing new going that way.
func TestPluginHalfNewerThanTheReleaseMovesBack(t *testing.T) {
	t.Parallel()
	p := pluginPlan{state: pluginFound, version: "0.53.0", id: "polako@scharissis", scope: "user", marketplace: "scharissis"}
	h := pluginHalf(p, "0.52.0")
	if !h.action || h.from != "" {
		t.Errorf("action %v, from %q: want an action with no what's-new", h.action, h.from)
	}
	if want := "0.53.0, newer than the release, can move back to 0.52.0"; h.text != want {
		t.Errorf("text = %q, want %q", h.text, want)
	}
	if want := "moved back 0.53.0 → 0.52.0"; h.doneText != want {
		t.Errorf("doneText = %q, want %q", h.doneText, want)
	}
}
