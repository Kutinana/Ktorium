package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// These values can be set at build time with -ldflags -X.
var releaseVersion, updateChannel, updateFeedURL, distribution string

const (
	updateStartupDelay    = 5 * time.Second
	updateCheckInterval   = 24 * time.Hour
	updateTimeout         = 10 * time.Second
	updateFeedLimit       = 64 * 1024
	defaultUpdateDownload = "https://ktory.ink/download/"
)

var semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

type semanticVersion struct {
	core []string
	pre  []string
}

func parseSemanticVersion(value string) (semanticVersion, bool) {
	parts := semverPattern.FindStringSubmatch(value)
	if parts == nil {
		return semanticVersion{}, false
	}
	version := semanticVersion{core: parts[1:4]}
	if parts[4] != "" {
		version.pre = strings.Split(parts[4], ".")
		for _, id := range version.pre {
			if len(id) > 1 && id[0] == '0' && numericVersionID(id) {
				return semanticVersion{}, false
			}
		}
	}
	return version, true
}

func numericVersionID(id string) bool {
	return strings.IndexFunc(id, func(r rune) bool { return r < '0' || r > '9' }) == -1
}

func compareVersionNumbers(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

func (a semanticVersion) compare(b semanticVersion) int {
	if cmp := slices.CompareFunc(a.core, b.core, compareVersionNumbers); cmp != 0 {
		return cmp
	}
	if len(a.pre) == 0 || len(b.pre) == 0 {
		return len(b.pre) - len(a.pre)
	}
	return slices.CompareFunc(a.pre, b.pre, func(x, y string) int {
		xNumber, yNumber := numericVersionID(x), numericVersionID(y)
		switch {
		case xNumber && yNumber:
			return compareVersionNumbers(x, y)
		case xNumber:
			return -1
		case yNumber:
			return 1
		default:
			return strings.Compare(x, y)
		}
	})
}

func editorUpdateFeed(channel, override string) string {
	if override != "" {
		return override
	}
	if channel == "beta" {
		return "https://ktory.ink/editor/beta.json"
	}
	return "https://ktory.ink/editor/stable.json"
}

func httpsUpdateURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

type updateRelease struct {
	Version   string `json:"version"`
	Published string `json:"published"`
	Download  string `json:"download"`
	Notes     string `json:"notes"`
}

type updateStatus int

const (
	updateUnchecked updateStatus = iota
	updateChecking
	updateCurrent
	updateFailed
	updateAvailable
)

type editorUpdate struct {
	status  updateStatus
	release updateRelease
	badge   bool
}

var editorUpdateClient = newEditorUpdateClient(http.DefaultTransport.(*http.Transport).Clone(), updateTimeout)

func newEditorUpdateClient(transport *http.Transport, timeout time.Duration) *http.Client {
	transport.DisableCompression = true
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || !httpsUpdateURL(req.URL.String()) {
				return errors.New("invalid update feed redirect")
			}
			req.Header.Del("Referer")
			return nil
		},
	}
}

func fetchEditorUpdate(client *http.Client, feed, version string) (updateRelease, error) {
	var release updateRelease
	if !httpsUpdateURL(feed) {
		return release, errors.New("invalid update feed URL")
	}
	req, err := http.NewRequest(http.MethodGet, feed, nil)
	if err != nil {
		return release, err
	}
	req.Header.Set("User-Agent", "Ktorium/"+version+" ("+runtime.GOOS+")")
	resp, err := client.Do(req)
	if err != nil {
		return release, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release, fmt.Errorf("update feed: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > updateFeedLimit {
		return release, errors.New("update feed exceeds size limit")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, updateFeedLimit+1))
	if err != nil {
		return release, err
	}
	if len(body) > updateFeedLimit {
		return release, errors.New("update feed exceeds size limit")
	}
	defaultDownload := defaultUpdateDownload
	feedData := struct {
		*updateRelease
		Download *string `json:"download"`
	}{updateRelease: &release, Download: &defaultDownload}
	if err := json.Unmarshal(body, &feedData); err != nil {
		return release, err
	}
	if _, ok := parseSemanticVersion(release.Version); !ok {
		return release, errors.New("invalid update version")
	}
	if feedData.Download == nil || !httpsUpdateURL(*feedData.Download) {
		return release, errors.New("invalid update download URL")
	}
	release.Download = *feedData.Download
	release.Notes = strings.Join(strings.Fields(release.Notes), " ")
	return release, nil
}

func editorUpdateChecksEnabled() bool {
	return distribution != "store" && releaseVersion != ""
}

func (a *lab) checkForUpdates(automatic bool) {
	a.startUpdateCheck(automatic, time.Now(), editorUpdateClient, mygo.RunOnMain)
}

func (a *lab) startUpdateCheck(automatic bool, now time.Time, client *http.Client, dispatch func(func())) {
	if !editorUpdateChecksEnabled() || a.update.status == updateChecking {
		return
	}
	if automatic {
		last := a.files.state.LastUpdateCheck
		if !a.files.state.Settings.AutoCheckUpdates || (!last.IsZero() && now.Sub(last) < updateCheckInterval) {
			return
		}
	}
	current, valid := parseSemanticVersion(strings.TrimPrefix(releaseVersion, "v"))
	if !valid {
		a.update.status = updateFailed
		a.ui.Invalidate()
		return
	}
	channel := updateChannel
	if channel == "" && len(current.pre) != 0 {
		channel = "beta"
	}
	feed, version := editorUpdateFeed(channel, updateFeedURL), releaseVersion
	a.update.status = updateChecking
	a.ui.Invalidate()
	go func() {
		defer a.recovery.recoverPanic("update check")
		release, err := fetchEditorUpdate(client, feed, version)
		dispatch(func() {
			defer a.recovery.recoverPanic("update check completion")
			if a.window != nil && a.window.IsDestroyed() {
				return
			}
			a.finishUpdateCheck(automatic, current, release, err, time.Now())
		})
	}()
}

func (a *lab) finishUpdateCheck(automatic bool, current semanticVersion, release updateRelease, err error, now time.Time) {
	defer a.ui.Invalidate()
	if err != nil {
		a.update.status = updateFailed
		return
	}
	state := &a.files.state
	state.LastUpdateCheck = now
	a.update.release = release
	a.update.status = updateCurrent
	latest, _ := parseSemanticVersion(release.Version)
	if latest.compare(current) > 0 {
		a.update.status = updateAvailable
		// Build metadata does not distinguish releases for notification purposes.
		version, _, _ := strings.Cut(release.Version, "+")
		if automatic && !slices.Contains(state.UpdateReminders, version) {
			state.UpdateReminders = append(state.UpdateReminders, version)
			a.update.badge = !a.settingsPage.open || a.settingsPage.category != "about"
		}
	} else {
		a.update.badge = false
	}
	a.persistFileState()
}
