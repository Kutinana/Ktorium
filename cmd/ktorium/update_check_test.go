package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUpdateSemanticVersions(t *testing.T) {
	for _, pair := range [][2]string{
		{"1.0.0-beta.2", "1.0.0"},
		{"1.0.9", "1.0.10"},
		{"1.0.0-beta.2", "1.0.0-beta.11"},
		{"1.0.0-beta.2", "1.0.0-beta.alpha"},
		{"1.0.0-beta", "1.0.0-beta.2"},
		{"1.0.0-9", "1.0.0-alpha"},
		{"99999999999999999999.0.0", "100000000000000000000.0.0"},
	} {
		before, validBefore := parseSemanticVersion(pair[0])
		after, validAfter := parseSemanticVersion(pair[1])
		if !validBefore || !validAfter || before.compare(after) >= 0 || after.compare(before) <= 0 {
			t.Errorf("expected %s < %s", pair[0], pair[1])
		}
	}
	first, _ := parseSemanticVersion("1.0.0+one")
	second, _ := parseSemanticVersion("1.0.0+two")
	if first.compare(second) != 0 {
		t.Fatal("build metadata changed precedence")
	}
	for _, invalid := range []string{"", "v1.0.0", "1.0", "01.0.0", "1.0.0-beta.02", "1.0.0-.", "1.0.0+"} {
		if _, valid := parseSemanticVersion(invalid); valid {
			t.Errorf("accepted invalid version %q", invalid)
		}
	}
}

func TestEditorUpdateFeedDefaults(t *testing.T) {
	for _, test := range []struct{ channel, override, want string }{
		{"", "", "https://ktory.ink/editor/stable.json"},
		{"stable", "", "https://ktory.ink/editor/stable.json"},
		{"beta", "", "https://ktory.ink/editor/beta.json"},
		{"beta", "https://example.test/feed.json", "https://example.test/feed.json"},
	} {
		if got := editorUpdateFeed(test.channel, test.override); got != test.want {
			t.Errorf("feed for %q = %q, want %q", test.channel, got, test.want)
		}
	}
}

func testUpdateServer(t *testing.T, handler http.HandlerFunc, timeout time.Duration) (*httptest.Server, *http.Client) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	client := newEditorUpdateClient(server.Client().Transport.(*http.Transport).Clone(), timeout)
	t.Cleanup(client.CloseIdleConnections)
	return server, client
}

func TestFetchEditorUpdate(t *testing.T) {
	const version = "1.0.0-beta.2"
	agent := "Ktorium/" + version + " (" + runtime.GOOS + ")"
	server, client := testUpdateServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RawQuery != "" || len(r.Header) != 1 || r.UserAgent() != agent {
			t.Errorf("unexpected request: %s %s %v", r.Method, r.URL, r.Header)
		}
		switch r.URL.Path {
		case "/valid":
			fmt.Fprint(w, `{"version":"1.0.1","published":"2027-03-01","notes":"One\nline","unknown":[1]}`)
		case "/redirect":
			http.Redirect(w, r, "/valid", http.StatusFound)
		case "/insecure":
			http.Redirect(w, r, "http://"+r.Host+"/valid", http.StatusFound)
		case "/large", "/limit":
			body := `{"version":"1.0.1"}`
			size := updateFeedLimit
			if r.URL.Path == "/large" {
				size++
			}
			w.(http.Flusher).Flush()
			fmt.Fprint(w, body, strings.Repeat(" ", size-len(body)))
		case "/bad-json":
			fmt.Fprint(w, `{"version":`)
		case "/trailing":
			fmt.Fprint(w, `{"version":"1.0.1"}{}`)
		case "/bad-version":
			fmt.Fprint(w, `{"version":"1.0"}`)
		case "/missing":
			fmt.Fprint(w, `{"notes":"One line"}`)
		case "/bad-download":
			fmt.Fprint(w, `{"version":"1.0.1","download":"http://example.test"}`)
		case "/empty-download":
			fmt.Fprint(w, `{"version":"1.0.1","download":""}`)
		case "/null-download":
			fmt.Fprint(w, `{"version":"1.0.1","download":null}`)
		default:
			http.NotFound(w, r)
		}
	}, time.Second)
	for _, path := range []string{"/valid", "/redirect", "/limit"} {
		got, err := fetchEditorUpdate(client, server.URL+path, version)
		if err != nil || got.Version != "1.0.1" || got.Download != defaultUpdateDownload {
			t.Errorf("%s: release = %+v, error = %v", path, got, err)
		}
		if path == "/valid" && (got.Notes != "One line" || got.Published != "2027-03-01") {
			t.Errorf("wrong release metadata: %+v", got)
		}
	}
	for _, path := range []string{"/insecure", "/large", "/bad-json", "/trailing", "/bad-version", "/missing", "/bad-download", "/empty-download", "/null-download", "/404"} {
		if _, err := fetchEditorUpdate(client, server.URL+path, version); err == nil {
			t.Errorf("%s: expected an error", path)
		}
	}
	for _, feed := range []string{"http" + strings.TrimPrefix(server.URL, "https"), "//ktory.ink/feed", "https:/feed", "https://user:secret@ktory.ink/feed"} {
		if _, err := fetchEditorUpdate(client, feed, version); err == nil {
			t.Errorf("accepted invalid feed %q", feed)
		}
	}
}

func TestFetchEditorUpdateTimesOut(t *testing.T) {
	started := make(chan struct{})
	server, client := testUpdateServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"1.0.1"}`)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}, 250*time.Millisecond)
	_, err := fetchEditorUpdate(client, server.URL, "1.0.0")
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("expected body read to time out, got %v", err)
	}
	select {
	case <-started:
	default:
		t.Fatal("timed out before the server started writing the response body")
	}
}

func setTestUpdateBuild(t *testing.T, version, channel, feed string) {
	t.Helper()
	oldVersion, oldChannel, oldFeed := releaseVersion, updateChannel, updateFeedURL
	t.Cleanup(func() { releaseVersion, updateChannel, updateFeedURL = oldVersion, oldChannel, oldFeed })
	releaseVersion, updateChannel, updateFeedURL = version, channel, feed
}

func TestEditorAutomaticUpdatePolicy(t *testing.T) {
	var calls atomic.Int32
	server, client := testUpdateServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"version":"1.0.1"}`)
	}, time.Second)
	setTestUpdateBuild(t, "1.0.0", "", server.URL)
	a, _ := openTestLab(t, ": text", 1000)
	now := time.Now()
	done := make(chan func(), 1)
	dispatch := func(fn func()) { done <- fn }
	skip := func(automatic bool) {
		t.Helper()
		a.startUpdateCheck(automatic, now, client, dispatch)
		if a.update.status != updateUnchecked {
			t.Fatalf("unexpected check, status = %v", a.update.status)
		}
	}
	finish := func() {
		t.Helper()
		select {
		case fn := <-done:
			fn()
		case <-time.After(3 * time.Second):
			t.Fatal("check did not finish")
		}
		if a.update.status != updateAvailable {
			t.Fatalf("expected available, status = %v", a.update.status)
		}
	}

	releaseVersion = ""
	skip(true)
	skip(false)
	releaseVersion = "1.0.0"
	a.files.state.Settings.AutoCheckUpdates = false
	skip(true)
	a.files.state.Settings.AutoCheckUpdates = true
	a.files.state.LastUpdateCheck = now.Add(-updateCheckInterval + time.Second)
	skip(true)
	a.files.state.LastUpdateCheck = now.Add(-updateCheckInterval)
	a.startUpdateCheck(true, now, client, dispatch)
	a.startUpdateCheck(false, now, client, dispatch)
	finish()
	if calls.Load() != 1 || !a.update.badge || a.files.state.LastUpdateCheck.Before(now) {
		t.Fatalf("automatic calls = %d, badge = %v, last = %v", calls.Load(), a.update.badge, a.files.state.LastUpdateCheck)
	}

	a.update = editorUpdate{}
	a.files.state.Settings.AutoCheckUpdates = false
	a.startUpdateCheck(false, now, client, dispatch)
	finish()
	if calls.Load() != 2 || a.update.badge {
		t.Fatalf("manual calls = %d, badge = %v", calls.Load(), a.update.badge)
	}
}

func TestStoreBuildDisablesUpdateChecks(t *testing.T) {
	setTestUpdateBuild(t, "v1.0.0", "", "https://ktory.ink/editor/stable.json")
	oldDistribution := distribution
	t.Cleanup(func() { distribution = oldDistribution })
	distribution = "store"
	a, tt := openTestLab(t, ": text", 1000)
	a.files.state.Settings.AutoCheckUpdates = true
	if editorUpdateChecksEnabled() {
		t.Fatal("Store build must not schedule an update check")
	}
	for _, automatic := range []bool{true, false} {
		// No client or dispatcher is necessary: both checks must return
		// before starting any work, including manual checks.
		a.startUpdateCheck(automatic, time.Now(), nil, nil)
		if a.update.status != updateUnchecked || !a.files.state.LastUpdateCheck.IsZero() {
			t.Fatal("Store build started an update check")
		}
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("about", "")
	tt.Frame()
	if _, ok := tt.Find(messages().SettingsUpdateStore()); !ok {
		t.Fatal("missing Microsoft Store update status")
	}
	for _, button := range []string{messages().SettingsCheckUpdate(), messages().SettingsUpdateRetry(), messages().SettingsUpdateDownload()} {
		if _, ok := tt.Find(button); ok {
			t.Fatalf("unexpected update button: %s", button)
		}
	}
	if _, ok := tt.Find(settingsBuildVersion()); !ok {
		t.Fatal("missing build version")
	}
}

func TestTaggedEditorBuildChecksSelectedFeed(t *testing.T) {
	const download = "https://github.com/Kutinana/Ktorium/releases/tag/v0.1.0-alpha.1"
	for _, test := range []struct {
		tag, channel, feedPath, version string
		status                          updateStatus
	}{
		{"v0.1.0-alpha.1", "", "/editor/beta.json", "0.1.0-alpha.1", updateCurrent},
		{"v0.1.0-alpha.1", "beta", "/editor/beta.json", "0.1.0-alpha.2", updateAvailable},
		{"v0.1.0", "", "/editor/stable.json", "0.1.0", updateCurrent},
	} {
		t.Run(test.tag+"/"+test.version, func(t *testing.T) {
			setTestUpdateBuild(t, test.tag, test.channel, "")
			server, client := testUpdateServer(t, func(w http.ResponseWriter, req *http.Request) {
				if req.Host != "ktory.ink" || req.URL.Path != test.feedPath {
					t.Errorf("unexpected feed URL: https://%s%s", req.Host, req.URL.Path)
					http.NotFound(w, req)
					return
				}
				if want := "Ktorium/" + test.tag + " (" + runtime.GOOS + ")"; req.UserAgent() != want {
					t.Errorf("User-Agent = %q, want %q", req.UserAgent(), want)
				}
				fmt.Fprintf(w, `{"version":%q,"published":"2026-12-08","download":%q}`, test.version, download)
			}, time.Second)
			// Keep the production request host and path, with TLS terminating at the fixture server.
			transport := client.Transport.(*http.Transport)
			transport.Proxy = nil
			transport.TLSClientConfig.ServerName = server.Certificate().DNSNames[0]
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				if address != "ktory.ink:443" {
					return nil, fmt.Errorf("unexpected update connection to %s", address)
				}
				return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
			}
			a, _ := openTestLab(t, ": text", 1000)
			done := make(chan func(), 1)
			a.startUpdateCheck(true, time.Now(), client, func(fn func()) { done <- fn })
			select {
			case finish := <-done:
				finish()
			case <-time.After(3 * time.Second):
				t.Fatal("update check did not finish")
			}
			if a.update.status != test.status || a.update.release.Download != download || a.files.state.LastUpdateCheck.IsZero() {
				t.Fatalf("update = %+v, last check = %v", a.update, a.files.state.LastUpdateCheck)
			}
		})
	}
}

func TestEditorUpdateBadgeAndPersistence(t *testing.T) {
	setTestUpdateBuild(t, "1.0.0", "", "")
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.files.location = filepath.Join(t.TempDir(), "state-mygo.json")
	if err := os.WriteFile(a.files.location, []byte(`{"settings":{"startup":"blank"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := loadFileState(a.files.location)
	if err != nil || !state.Settings.AutoCheckUpdates {
		t.Fatalf("legacy state: auto check = %v, error = %v", state.Settings.AutoCheckUpdates, err)
	}
	a.files.state = state
	a.files.state.Settings.AutoCheckUpdates = false
	current, _ := parseSemanticVersion(releaseVersion)
	now := time.Now()
	release := updateRelease{Version: "1.0.1", Download: defaultUpdateDownload}
	a.finishUpdateCheck(true, current, release, nil, now)
	if !a.update.badge || a.files.toast.Text != "" {
		t.Fatal("an automatic check should only show the settings badge")
	}
	for _, theme := range []struct {
		dark bool
		ink  color.RGBA
	}{{false, color.RGBA{R: 0x31, G: 0x5e, B: 0x97, A: 255}}, {true, color.RGBA{R: 0xa6, G: 0xbc, B: 0xda, A: 255}}} {
		tt.SetDark(theme.dark)
		tt.Frame()
		box := a.chromeButtonRect(chromeSettings)
		got := tt.Image().RGBAAt(int(box.X+box.W-4), int(box.Y+4))
		if got != theme.ink {
			t.Errorf("dark=%v: badge pixel = %v, want %v", theme.dark, got, theme.ink)
		}
	}
	a.openSettingsPage("about", "")
	tt.Frame()
	if a.update.badge {
		t.Fatal("badge remained after About opened")
	}

	reloaded, err := loadFileState(a.files.location)
	if err != nil || !reloaded.LastUpdateCheck.Equal(now) || !slices.Equal(reloaded.UpdateReminders, []string{"1.0.1"}) || reloaded.Settings.AutoCheckUpdates {
		t.Fatalf("stored update settings = %+v, error = %v", reloaded, err)
	}
	fresh, _ := openTestLab(t, ": text", 1000)
	fresh.files.state = reloaded
	fresh.finishUpdateCheck(true, current, release, nil, now.Add(updateCheckInterval))
	if fresh.update.badge {
		t.Fatal("the same release produced another badge after restart")
	}
	fresh.finishUpdateCheck(true, current, updateRelease{Version: "1.0.2"}, nil, now)
	if !fresh.update.badge {
		t.Fatal("a different release did not produce a badge")
	}
	fresh.finishUpdateCheck(true, current, updateRelease{}, errors.New("request failed"), now.Add(time.Second))
	if fresh.update.status != updateFailed || !fresh.files.state.LastUpdateCheck.Equal(now) || fresh.files.toast.Text != "" {
		t.Fatal("automatic failure changed the last successful time or raised a toast")
	}
}

func TestAboutUpdateStates(t *testing.T) {
	setTestUpdateBuild(t, "v0.1.0-alpha.1", "", "")
	a, tt := openTestLab(t, ": text", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("about", "")
	a.files.state.LastUpdateCheck = time.Now()
	a.update.release = updateRelease{Version: "1.1.0", Notes: "One-line notes", Download: "https://example.test/download/"}
	version := messages().SettingsReleaseVersion(releaseVersion) + " · " + messages().SettingsBetaVersion()
	lastCheck := formatLastUpdateCheck(a.files.state.LastUpdateCheck, time.Now())
	for _, test := range []struct {
		state updateStatus
		texts []string
	}{
		{updateUnchecked, []string{messages().SettingsCheckUpdate()}},
		{updateChecking, []string{messages().SettingsUpdateChecking()}},
		{updateCurrent, []string{messages().SettingsUpdateCurrent(), lastCheck, messages().SettingsCheckUpdate()}},
		{updateFailed, []string{messages().SettingsUpdateFailed(), messages().SettingsUpdateRetry()}},
		{updateAvailable, []string{messages().SettingsUpdateAvailable("1.1.0"), "One-line notes", messages().SettingsUpdateDownload()}},
	} {
		a.update.status = test.state
		tt.Frame()
		for _, text := range append(test.texts, version) {
			if !tt.HasText(text) {
				t.Errorf("state %v: missing %q in %v", test.state, text, tt.Texts())
			}
		}
	}
	if err := tt.Click(messages().SettingsUpdateDownload()); err != nil {
		t.Fatal(err)
	}
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{a.update.release.Download}) {
		t.Fatalf("opened URLs = %v", got)
	}

	releaseVersion, updateChannel = "1.1.0", ""
	if got, want := settingsBuildVersion(), messages().SettingsReleaseVersion(releaseVersion); got != want {
		t.Errorf("stable version = %q, want %q", got, want)
	}
	now := time.Date(2027, 3, 1, 14, 20, 0, 0, time.Local)
	if got, want := formatLastUpdateCheck(now, now), messages().SettingsLastUpdateCheck(messages().SettingsUpdateToday("14:20")); got != want {
		t.Errorf("today's check = %q, want %q", got, want)
	}
}

func TestSettingsUpdateSearch(t *testing.T) {
	a, _ := openTestLab(t, ": text", 1000)
	for _, query := range []string{"update", messages().SettingsUpdate(), messages().SettingsCheckUpdate(), strings.Fields(messages().SettingsReleaseVersion("1.0.0"))[0]} {
		var general, about bool
		for _, category := range a.settingsCatalog() {
			for _, result := range a.settingsSearchResults(category, query) {
				general = general || (result.target.category == "general" && result.target.item == "AutoCheckUpdates")
				about = about || (result.target.category == "about" && result.target.item == "Update" && result.navigate)
			}
		}
		if !general || !about {
			t.Errorf("query %q: found toggle = %v, found About row = %v", query, general, about)
		}
	}
}
