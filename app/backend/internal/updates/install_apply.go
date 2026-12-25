package updates

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CheckCommand is the read-only dry run a new program passes before the
// switch: `holyarrs update-check -config <dir>`.
const CheckCommand = "update-check"

// Install limits.
const (
	downloadTimeout = 10 * time.Minute
	// IdleWait is how long an update waits for imports and moves to finish.
	IdleWait = 10 * time.Minute
	idlePoll = 5 * time.Second
)

// Install phases, shown while an update runs.
const (
	PhaseIdle        = "idle"
	PhaseDownloading = "downloading"
	PhaseChecking    = "checking"
	PhaseReady       = "ready"
	PhaseWaiting     = "waiting"
	PhaseCopying     = "copying"
	PhaseRestarting  = "restarting"
	PhaseFailed      = "failed"
)

// Installer downloads, checks and switches to a newer version in the
// config folder. The image's program is never changed.
type Installer struct {
	ConfigDir string
	Version   string
	// Keys check signatures (nil: Pinned()).
	Keys []PublicKey
	// Client downloads (tests); nil uses a client limited to allowed hosts.
	Client *http.Client
	// Check replaces the dry run of bin on the data in dir (tests).
	Check func(ctx context.Context, bin, dir string) error
	// Snapshot copies the databases into dir before a release that
	// changes them.
	Snapshot func(dir string) error
	// BackupFor finds the newest backup from before an update for a version
	// that reads the main and events data only up to these (0: as they are);
	// nil when none is kept.
	BackupFor func(main, events int) (*Backup, error)
	// PutBack checks a backup and puts it in place for the next start, once
	// reads finds it readable in the folder it was unpacked in.
	PutBack func(name string, reads func(dir string) error) error
	// Busy says what still runs that an update must wait for ("" when idle).
	Busy func() string
	// Restart stops the app cleanly and starts the launcher again.
	Restart func()
	// IdleWait replaces IdleWait (tests).
	IdleWait time.Duration

	mu         sync.Mutex
	installing bool // a switch to another version is under way
	goingBack  bool // and it is one back
	preparing  string
	unwanted   bool // the download under way is no longer offered
	prog       Progress
	staged     *Installed
	offer      Channel
}

// Progress is the install's current step.
type Progress struct {
	Phase   string `json:"phase"`
	Version string `json:"version,omitempty"`
	Message string `json:"message,omitempty"`
	// Back says this is about going back, not about an update.
	Back bool      `json:"back,omitempty"`
	At   time.Time `json:"at"`
}

// ErrNotReady says there is no checked download to install.
var ErrNotReady = errors.New("no update is downloaded and checked yet")

// Prepare downloads and checks the offered release so it is ready to
// install. It keeps the signed list for the launcher's withdrawn check.
func (in *Installer) Prepare(ctx context.Context, l *List, data, sig []byte, c Channel) error {
	if NoUpdater {
		return errors.New("this build is updated by its package manager")
	}
	if err := in.keepList(data, sig); err != nil {
		return err
	}
	if why := whyNot(l, c, in.Version, in.folder().skip()); why != "" {
		return errors.New(why)
	}
	in.mu.Lock()
	if (in.staged != nil && in.staged.Version == c.Version) || in.installing {
		in.mu.Unlock()
		return nil
	}
	if in.preparing != "" {
		if in.preparing == c.Version {
			in.unwanted = false // offered again
		}
		in.mu.Unlock()
		return errors.New("a download is already running")
	}
	in.preparing, in.unwanted = c.Version, false
	in.mu.Unlock()
	got, err := in.stage(ctx, c)
	in.mu.Lock()
	in.preparing = ""
	if in.unwanted {
		in.mu.Unlock()
		in.progress(PhaseIdle, "", "")
		return errors.New("the release feed does not name it")
	}
	if err == nil {
		in.staged, in.offer = &got, c
	}
	in.mu.Unlock()
	if err != nil {
		in.progress(PhaseFailed, c.Version, err.Error())
		return err
	}
	in.progress(PhaseReady, c.Version, "")
	return nil
}

// keepList keeps the signed list for the launcher's withdrawn check.
func (in *Installer) keepList(data, sig []byte) error {
	f := in.folder()
	if err := os.MkdirAll(string(f), 0o750); err != nil {
		return err
	}
	if data != nil {
		_ = writeAtomic(f.path(keptListFile+SigSuffix), sig, 0o600)
		_ = writeAtomic(f.path(keptListFile), data, 0o600)
	}
	return nil
}

// Staged is the downloaded, checked release, if any.
func (in *Installer) Staged() (Channel, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.offer, in.staged != nil
}

// keepReady forgets a release got ready to install, or still being got ready,
// unless it is version.
func (in *Installer) keepReady(version string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.unwanted = in.preparing != "" && !sameVersion(in.preparing, version)
	if in.staged != nil && !in.installing && !sameVersion(in.staged.Version, version) {
		in.staged, in.offer, in.prog = nil, Channel{}, Progress{}
	}
}

// Install waits until nothing important runs, copies the database when the
// release changes it, points the launcher at the new version and restarts.
func (in *Installer) Install(ctx context.Context) (err error) {
	in.mu.Lock()
	st := in.staged
	if st == nil || in.installing || in.preparing != "" {
		in.mu.Unlock()
		if st == nil {
			return ErrNotReady
		}
		return nil // already installing: a second click changes nothing
	}
	// Stays set after a restart is asked for; cleared only on failure.
	in.installing = true
	in.mu.Unlock()
	defer func() {
		if err != nil {
			in.mu.Lock()
			in.installing = false
			in.mu.Unlock()
		}
	}()
	if err := in.waitIdle(ctx, st.Version); err != nil {
		in.progress(PhaseFailed, st.Version, err.Error())
		return err
	}
	f := in.folder()
	// A release that keeps the database leaves an earlier copy alone:
	// going back past the release that made it still needs it.
	if st.Migrates {
		in.progress(PhaseCopying, st.Version, "")
		if err := in.copyDB(f, st.Version); err != nil {
			in.progress(PhaseFailed, st.Version, err.Error())
			return err
		}
	}
	var cur Installed
	if f.read(currentFile, &cur) && cur.Version == in.Version {
		if err := f.write(previousFile, cur); err != nil {
			return err
		}
	} else {
		f.remove(previousFile)
		cur = Installed{}
	}
	if err := f.write(currentFile, *st); err != nil {
		in.progress(PhaseFailed, st.Version, err.Error())
		return err
	}
	f.keepOnly(st.Version, cur.Version)
	// A new version clears the note about the last going back.
	f.setStatus(func(s *LaunchStatus) { s.Rollback, s.RollbackAt, s.Chosen, s.Left, s.To = "", nil, false, "", "" })
	in.progress(PhaseRestarting, st.Version, "")
	log.Printf("updates: switching from %s to %s", in.Version, st.Version)
	if in.Restart != nil {
		in.Restart()
	}
	return nil
}

// Previous is the version "Go back" returns to: a downloaded one, or the
// image's when none is kept ("" when the image itself runs).
func (in *Installer) Previous(imageVersion string) string {
	if os.Getenv(envFromVolume) != "1" {
		return ""
	}
	var p Installed
	if in.folder().read(previousFile, &p) && p.Version != "" {
		return p.Version
	}
	if !in.canGoBack() {
		return ""
	}
	if v := os.Getenv(envImageVersion); v != "" {
		return v
	}
	return imageVersion
}

// Progress is the install's current step.
func (in *Installer) Progress() Progress {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.prog.Phase == "" {
		return Progress{Phase: PhaseIdle}
	}
	return in.prog
}

// Launch is what the launcher last did.
func (in *Installer) Launch() LaunchStatus { return in.folder().status() }

func (in *Installer) waitIdle(ctx context.Context, version string) error {
	if in.Busy == nil {
		return nil
	}
	wait := in.IdleWait
	if wait <= 0 {
		wait = IdleWait
	}
	deadline := time.Now().Add(wait)
	for {
		what := in.Busy()
		if what == "" {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("still busy with " + what + "; try again when it finishes")
		}
		in.progress(PhaseWaiting, version, what)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(idlePoll, wait)):
		}
	}
}

// copyDB copies the databases. No database yet is fine: nothing to copy.
func (in *Installer) copyDB(f folder, version string) error {
	if in.Snapshot == nil {
		return nil
	}
	dir := f.path(dbCopyFolder)
	_ = os.RemoveAll(dir)
	tmp := dir + tmpSuffix
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := in.Snapshot(tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return errors.New("the database could not be copied, so nothing was changed: " + err.Error())
	}
	if err := os.WriteFile(filepath.Join(tmp, copyForFile), []byte(version), 0o600); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	syncDir(filepath.Dir(dir))
	return nil
}

func (in *Installer) progress(phase, version, msg string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.goingBack {
		return // a download that still runs has no say any more
	}
	in.prog = Progress{Phase: phase, Version: version, Message: msg, At: time.Now().UTC()}
}

func (in *Installer) folder() folder { return folder(filepath.Join(in.ConfigDir, AppFolder)) }

func (in *Installer) keys() []PublicKey {
	if in.Keys != nil {
		return in.Keys
	}
	return Pinned()
}
