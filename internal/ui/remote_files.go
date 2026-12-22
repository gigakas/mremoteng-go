package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
)

// requestRemoteFiles opens the two-pane transfer window for the SSH session the
// user is working in.
func (s *screen) requestRemoteFiles() {
	panel := s.sshPanelForTransfer()
	if panel == nil {
		s.setStatus("Open an SSH session before browsing remote files.")
		return
	}
	options := sshclient.Options{Password: panel.passwordFor(), Timeout: 15 * time.Second}
	s.openRemoteFiles(panel.target(), options, panel.profile.Host)
}

// sshPanelForTransfer prefers the session that owns the keyboard and falls back
// to the selected tab, so the menu works without clicking the terminal first.
func (s *screen) sshPanelForTransfer() *sessionPanel {
	if panel := s.focusedPanel(); panel != nil && panel.profile.Protocol == profiles.SSH {
		return panel
	}
	selected := s.tabs.Selected()
	if selected == nil {
		return nil
	}
	for id, tab := range s.openTabs {
		if tab != selected {
			continue
		}
		for _, panel := range s.tabPanels(id) {
			if panel.profile.Protocol == profiles.SSH {
				return panel
			}
		}
	}
	return nil
}

// openRemoteFiles dials SFTP and shows the browser. An unknown host key asks for
// approval with the same wording as the terminal, instead of failing with a
// status message the user can miss.
func (s *screen) openRemoteFiles(target sshclient.Target, options sshclient.Options, host string) {
	s.setStatus("Connecting to " + host + " for file transfer ...")
	go func() {
		files, _, err := sshclient.OpenRemoteFiles(target, options)
		runOnUI(func() {
			if err == nil {
				s.showRemoteBrowser(files, host)
				return
			}
			var unknown *sshclient.UnknownHostKeyError
			if errors.As(err, &unknown) {
				s.setProblem(fmt.Sprintf("Host key for %s is not in known_hosts (fingerprint %s).", unknown.HostPort, unknown.Fingerprint))
				s.confirm("Unverified SSH host key",
					fmt.Sprintf("The host key for %s is not in known_hosts.\n\nFingerprint: %s\n\nTrust it for this file transfer?",
						unknown.HostPort, unknown.Fingerprint),
					func() {
						approved := options
						// Only the key that was shown; another one asks again.
						approved.TrustedFingerprint = unknown.Fingerprint
						s.openRemoteFiles(target, approved, host)
					}, nil)
				return
			}
			s.setProblem("Could not open the remote files: " + err.Error())
		})
	}()
}

// showRemoteBrowser builds the window once the session is up.
func (s *screen) showRemoteBrowser(files *sshclient.RemoteFiles, host string) {
	browser := &remoteBrowser{
		screen: s,
		files:  files,
		host:   host,
		local:  newFilePane(localSource{}, "Upload to remote  \u2192"),
		remote: newFilePane(remoteSource{files: files, host: host}, "\u2190  Download to local"),
	}
	browser.show()
}

// remoteBrowser is a two-pane transfer window: the local filesystem on the left,
// the remote host on the right. Each transfer acts on the file selected in the
// pane it comes from and lands in the other pane's current directory, which is
// the FileZilla gesture without the queue, the recursion or the resume.
type remoteBrowser struct {
	screen *screen
	files  *sshclient.RemoteFiles
	host   string
	local  *filePane
	remote *filePane

	status   *widget.Label
	progress *widget.ProgressBar
	stop     *widget.Button
	cancel   context.CancelFunc
	// running is set while a copy is in progress, so a second transfer cannot
	// start on top of the first and share its progress and cancel function.
	running bool
	logBox  *fyne.Container
	log     []string
	popup   *modal
	content fyne.CanvasObject
	verify  *widget.Check
	limit   *widget.Entry
	chip    *widget.Button
	hidden  bool
	summary string
}

func (b *remoteBrowser) show() {
	b.status = widget.NewLabel("")
	b.status.Wrapping = fyne.TextWrapWord
	b.progress = widget.NewProgressBar()
	b.progress.Hide()
	b.stop = widget.NewButtonWithIcon("Stop", theme.CancelIcon(), b.stopTransfer)
	b.stop.Disable()
	b.logBox = container.NewVBox()
	logScroll := container.NewVScroll(b.logBox)
	logScroll.SetMinSize(fyne.NewSize(200, 84))

	closeButton := widget.NewButton("Close", b.close)
	minimizeButton := widget.NewButton("Minimize", b.minimize)
	b.verify = widget.NewCheck("Verify SHA-256", nil)
	b.limit = widget.NewEntry()
	b.limit.SetPlaceHolder("0")
	limitBox := container.NewGridWrap(fyne.NewSize(80, b.limit.MinSize().Height), b.limit)

	panes := container.NewHSplit(b.local.content(), b.remote.content())
	panes.SetOffset(0.5)

	content := container.NewBorder(
		nil,
		container.NewVBox(widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, b.stop, b.progress),
			logScroll, b.status, container.NewHBox(closeButton, minimizeButton, b.verify, widget.NewLabel("Limit KiB/s (0 = none):"), limitBox)),
		nil, nil,
		panes,
	)
	b.local.onSelect = func(entries []fileEntry) { b.describeSelection("Local", entries) }
	b.remote.onSelect = func(entries []fileEntry) { b.describeSelection("Remote", entries) }
	b.local.onTransfer = b.uploadSelected
	b.remote.onTransfer = b.downloadSelected
	b.local.onNewFolder = func() { b.createFolder(b.local, "Local") }
	b.remote.onNewFolder = func() { b.createFolder(b.remote, "Remote") }
	b.local.onDelete = func(entries []fileEntry) { b.deleteEntries(b.local, entries, "Local") }
	b.remote.onDelete = func(entries []fileEntry) { b.deleteEntries(b.remote, entries, "Remote") }
	b.local.onRename = func(entries []fileEntry) { b.renameEntry(b.local, entries, "Local") }
	b.remote.onRename = func(entries []fileEntry) { b.renameEntry(b.remote, entries, "Remote") }

	b.content = content
	b.popup = b.screen.showModal(content, fyne.NewSize(1000, 620))
	b.local.start()
	b.remote.start()
}

// uploadSelected copies the file selected on the left into the remote directory
// shown on the right, keeping its name.
func (b *remoteBrowser) uploadSelected() {
	entries := b.local.selection()
	if len(entries) == 0 {
		b.status.SetText("Select a file or folder on the left to upload it.")
		return
	}
	files, remoteDir, verify := b.files, b.remote.dir, b.verifyEnabled()
	b.confirmOverwrite(entries, b.remote, func() {
		b.transferMany("Uploading", entries, func(ctx context.Context, entry fileEntry, progress sshclient.TransferProgress) error {
			remote := sshclient.JoinRemote(remoteDir, entry.Name)
			if err := files.Upload(ctx, entry.Path, remote, progress); err != nil {
				return err
			}
			return b.verifyCopy(ctx, entry, entry.Path, remote, verify, files.Verify)
		})
	})
}

// downloadSelected copies the file selected on the right into the local
// directory shown on the left, keeping its name.
func (b *remoteBrowser) downloadSelected() {
	entries := b.remote.selection()
	if len(entries) == 0 {
		b.status.SetText("Select a file or folder on the right to download it.")
		return
	}
	files, localDir, verify := b.files, b.local.dir, b.verifyEnabled()
	b.confirmOverwrite(entries, b.local, func() {
		b.transferMany("Downloading", entries, func(ctx context.Context, entry fileEntry, progress sshclient.TransferProgress) error {
			local := filepath.Join(localDir, entry.Name)
			if err := files.Download(ctx, entry.Path, local, progress); err != nil {
				return err
			}
			return b.verifyCopy(ctx, entry, local, entry.Path, verify, files.VerifyDownload)
		})
	})
}

// transfer runs one copy off the UI thread and reports progress in the dialog
// and the status bar. Both panes are re-listed afterwards, so the copied file
// appears without a manual refresh. A second transfer is refused: one progress
// bar, one Stop button and one cancel function cannot describe two copies.
func (b *remoteBrowser) transfer(label string, run func(context.Context, sshclient.TransferProgress) error) {
	if b.running {
		b.status.SetText("A transfer is already running; stop it before starting another.")
		return
	}
	b.running = true
	ctx, cancel := context.WithCancel(sshclient.WithRateLimit(context.Background(), b.rateLimit()))
	b.cancel = cancel
	b.startProgress(label)
	go func() {
		defer cancel()
		meter := &speedMeter{}
		progress := func(done, total int64) {
			rate := meter.observe(done, time.Now())
			runOnUI(func() {
				b.setProgress(done, total)
				line := progressText(label, done, total) + speedSuffix(rate) + etaSuffix(done, total, rate)
				b.status.SetText(line)
				b.setSummary(line)
			})
		}
		err := run(ctx, progress)
		runOnUI(func() { b.finishTransfer(label, err) })
	}()
}

// finishTransfer ends a copy on the UI thread: it clears the busy state, reports
// the outcome and re-lists both panes whatever happened.
func (b *remoteBrowser) finishTransfer(label string, err error) {
	b.running = false
	b.cancel = nil
	defer func() { b.setSummary(b.status.Text) }()
	switch {
	case errors.Is(err, context.Canceled):
		b.abandonProgress()
		b.status.SetText(label + " cancelled.")
		b.screen.setStatus(label + " cancelled.")
		b.logf("warn", label+" cancelled")
	case err != nil:
		b.abandonProgress()
		b.status.SetText(label + " failed: " + err.Error())
		b.screen.setProblem(label + " failed: " + err.Error())
		b.logf("error", label+" failed: "+err.Error())
	default:
		b.finishProgress()
		b.status.SetText(label + ": done.")
		b.screen.setStatus(label + ": done.")
		b.logf("info", label+": done.")
	}
	b.local.refresh()
	b.remote.refresh()
}

// createFolder asks for a name and makes it in the pane's current directory.
func (b *remoteBrowser) createFolder(pane *filePane, side string) {
	entry := widget.NewEntry()
	entry.SetPlaceHolder("new-folder")
	b.screen.showTextDialog("New folder", "Create", entry, func() {
		name := strings.TrimSpace(entry.Text)
		if name == "" {
			return
		}
		b.createNamedFolder(pane, name, side)
	})
}

// createNamedFolder makes the folder off the UI thread; creating a remote
// directory can take as long as the server needs and must not freeze the window.
func (b *remoteBrowser) createNamedFolder(pane *filePane, name, side string) {
	target := pane.source.Join(pane.dir, name)
	b.runFileOp(pane, func() fileOpResult {
		if err := pane.source.Mkdir(target); err != nil {
			return fileOpResult{failure: "Could not create " + side + " folder: " + err.Error()}
		}
		return fileOpResult{success: side + " folder created: " + target}
	})
}

// renameEntry gives one selected entry a new name inside its own directory. One
// field can only name one thing, so a multiple selection is reported instead of
// half-renamed.
func (b *remoteBrowser) renameEntry(pane *filePane, entries []fileEntry, side string) {
	if len(entries) != 1 {
		b.status.SetText("Select one " + strings.ToLower(side) + " entry to rename.")
		return
	}
	entry := entries[0]
	name := widget.NewEntry()
	name.SetText(entry.Name)
	b.screen.showTextDialog("Rename "+side+" entry", "Rename", name, func() {
		next := strings.TrimSpace(name.Text)
		if !validEntryName(next) {
			b.status.SetText("A name cannot be empty, contain a path separator, or be . or ..")
			return
		}
		if next == entry.Name {
			return
		}
		b.renameEntryTo(pane, entry, next, side)
	})
}

// renameEntryTo renames one entry off the UI thread and refreshes the pane
// afterwards.
func (b *remoteBrowser) renameEntryTo(pane *filePane, entry fileEntry, next, side string) {
	target := pane.source.Join(pane.dir, next)
	b.runFileOp(pane, func() fileOpResult {
		if err := pane.source.Rename(entry.Path, target); err != nil {
			return fileOpResult{failure: "Could not rename " + entry.Name + ": " + err.Error()}
		}
		return fileOpResult{success: "Renamed " + entry.Name + " to " + next + "."}
	})
}

// validEntryName rejects what the single-field dialog cannot mean: an empty name,
// a path separator (which would move the entry rather than rename it) and the two
// directory shorthands.
func validEntryName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "/\\\x00")
}

// deleteEntries confirms, then deletes the selected entries. A folder goes with
// everything inside it, and the current directory is never a target.
func (b *remoteBrowser) deleteEntries(pane *filePane, entries []fileEntry, side string) {
	targets, folders := deletableTargets(pane.dir, entries)
	if len(targets) == 0 {
		b.status.SetText("That is the directory being shown; select an entry inside it.")
		return
	}
	what := fmt.Sprintf("%d item(s)", len(targets))
	if folders > 0 {
		what = fmt.Sprintf("%d item(s), including %d folder(s) that go with everything inside them", len(targets), folders)
	}
	b.screen.confirm("Delete "+side+" selection?",
		fmt.Sprintf("Delete %s? This cannot be undone.", what),
		func() { b.deleteTargets(pane, targets, side) }, nil)
}

// deletableTargets drops the directory being shown, which the pane never offers
// to delete, and counts the folders among the rest.
func deletableTargets(dir string, entries []fileEntry) (targets []fileEntry, folders int) {
	targets = make([]fileEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Path == dir {
			continue
		}
		if entry.IsDir {
			folders++
		}
		targets = append(targets, entry)
	}
	return targets, folders
}

// deleteTargets removes the targets off the UI thread, keeps going after one
// failure and refreshes the pane even when only some deletes worked: a partial
// delete otherwise leaves the listing showing entries that are already gone.
func (b *remoteBrowser) deleteTargets(pane *filePane, targets []fileEntry, side string) {
	b.runFileOp(pane, func() fileOpResult {
		deleted := 0
		var firstErr error
		for _, entry := range targets {
			if err := pane.source.Remove(entry.Path); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", entry.Name, err)
				}
				continue
			}
			deleted++
		}
		if firstErr != nil {
			return fileOpResult{failure: fmt.Sprintf("Deleted %d of %d item(s); could not delete %v", deleted, len(targets), firstErr)}
		}
		return fileOpResult{success: fmt.Sprintf("Deleted %d item(s).", deleted)}
	})
}

// fileOpResult is what one pane operation reports: either a success line or a
// failure line for the status bar.
type fileOpResult struct {
	success string
	failure string
}

// runFileOp runs one filesystem operation off the UI thread, then refreshes the
// pane and reports the outcome. The refresh happens on both paths, because a
// failed or partial operation leaves the listing stale just as a successful one
// does.
func (b *remoteBrowser) runFileOp(pane *filePane, op func() fileOpResult) {
	go func() {
		result := op()
		runOnUI(func() {
			pane.refresh()
			if result.failure != "" {
				b.status.SetText(result.failure)
				b.screen.setProblem(result.failure)
				return
			}
			b.status.SetText(result.success)
		})
	}()
}

// confirmOverwrite asks before a copy replaces files that already exist in the
// destination directory. The check uses the pane's last listing, so it costs no
// extra round trip and matches what the user sees.
func (b *remoteBrowser) confirmOverwrite(entries []fileEntry, destination *filePane, start func()) {
	conflicts := existingNames(entries, destination)
	if len(conflicts) == 0 {
		start()
		return
	}
	b.screen.confirm("Overwrite existing files?", overwriteMessage(conflicts, destination.dir), start, nil)
}

// existingNames lists the selected names the destination already holds.
func existingNames(entries []fileEntry, destination *filePane) []string {
	if destination == nil {
		return nil
	}
	present := make(map[string]bool, len(destination.all))
	for _, entry := range destination.all {
		present[entry.Name] = true
	}
	conflicts := make([]string, 0, len(entries))
	for _, entry := range entries {
		if present[entry.Name] {
			conflicts = append(conflicts, entry.Name)
		}
	}
	return conflicts
}

// overwriteMessage names the files that would be replaced, showing a few and
// counting the rest so the dialog stays readable.
func overwriteMessage(names []string, dir string) string {
	shown, suffix := names, ""
	if len(shown) > 3 {
		suffix = fmt.Sprintf(" and %d more", len(shown)-3)
		shown = shown[:3]
	}
	return fmt.Sprintf("%d item(s) already exist in %s and will be replaced: %s%s. Continue?",
		len(names), dir, strings.Join(shown, ", "), suffix)
}

// startProgress shows the bar at zero for a new transfer.
func (b *remoteBrowser) startProgress(label string) {
	if b.progress == nil {
		return
	}
	b.progress.Min = 0
	b.progress.Max = 1
	b.progress.SetValue(0)
	b.progress.Show()
	if b.stop != nil {
		b.stop.Enable()
	}
	b.status.SetText(label + " ...")
	b.screen.setStatus(label + " ...")
	b.logf("info", label+" started")
}

// transferMany copies every selected entry in order, reusing the single-transfer
// machinery so the bar, the Stop button and the log behave the same. A cancel
// stops the queue between entries as well as inside a file.
func (b *remoteBrowser) transferMany(verb string, entries []fileEntry, copyOne func(context.Context, fileEntry, sshclient.TransferProgress) error) {
	label := fmt.Sprintf("%s %d item(s)", verb, len(entries))
	b.transfer(label, func(ctx context.Context, progress sshclient.TransferProgress) error {
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := copyOne(ctx, entry, progress); err != nil {
				return fmt.Errorf("%s: %w", entry.Name, err)
			}
		}
		return nil
	})
}

// stopTransfer cancels the running copy. The button is disabled when idle, so a
// stray press cannot cancel somebody else's transfer.
func (b *remoteBrowser) stopTransfer() {
	if b.cancel == nil {
		return
	}
	b.cancel()
	b.cancel = nil
	b.status.SetText("Stopping ...")
}

// setProgress moves the bar; an unknown total leaves it at zero rather than
// claiming a percentage nobody measured.
func (b *remoteBrowser) setProgress(done, total int64) {
	if b.progress == nil || total <= 0 {
		return
	}
	b.progress.Max = float64(total)
	b.progress.SetValue(float64(done))
}

// finishProgress parks the bar at full so the finished transfer is visible, and
// logs the outcome.
func (b *remoteBrowser) finishProgress() {
	if b.progress == nil {
		return
	}
	if b.stop != nil {
		b.stop.Disable()
	}
	if b.progress.Max <= 0 {
		b.progress.Max = 1
	}
	b.progress.SetValue(b.progress.Max)
}

// abandonProgress ends a transfer that did not complete: the stop button is
// disabled and the bar keeps the point it reached instead of claiming 100%.
func (b *remoteBrowser) abandonProgress() {
	if b.stop != nil {
		b.stop.Disable()
	}
}

// logf appends one line to the window log and to the application activity log,
// so a transfer is recorded whether the window is open or not.
func (b *remoteBrowser) logf(kind, text string) {
	line := time.Now().Format("15:04:05") + "  " + kind + "  " + text
	b.log = append(b.log, line)
	if len(b.log) > transferLogLimit {
		b.log = b.log[len(b.log)-transferLogLimit:]
	}
	if b.logBox == nil {
		return
	}
	b.logBox.Objects = b.logBox.Objects[:0]
	for _, entry := range b.log {
		label := widget.NewLabel(entry)
		label.TextStyle = fyne.TextStyle{Monospace: true}
		label.Importance = widget.LowImportance
		b.logBox.Add(label)
	}
	b.logBox.Refresh()
	if b.screen != nil {
		b.screen.log.add(kind, text)
	}
}

// transferLogLimit bounds the window log, like the activity log does.
const transferLogLimit = 100

// progressText is the status line shown under the bar.
func progressText(label string, done, total int64) string {
	if total <= 0 {
		return fmt.Sprintf("%s: %s", label, formatSize(done))
	}
	return fmt.Sprintf("%s: %s of %s (%d%%)", label, formatSize(done), formatSize(total), done*100/total)
}

// speedMeter turns the cumulative byte counts a transfer reports into a smoothed
// bytes-per-second rate. A count that goes backwards (the next item of a queue
// starting from zero) is read as that many fresh bytes.
type speedMeter struct {
	lastDone int64
	lastAt   time.Time
	rate     float64
}

// observe records the byte count at now and returns the smoothed rate.
func (m *speedMeter) observe(done int64, now time.Time) float64 {
	if m.lastAt.IsZero() {
		m.lastDone, m.lastAt = done, now
		return 0
	}
	elapsed := now.Sub(m.lastAt).Seconds()
	if elapsed < 0.25 {
		return m.rate
	}
	delta := done - m.lastDone
	if delta < 0 {
		delta = done
	}
	instant := float64(delta) / elapsed
	if m.rate == 0 {
		m.rate = instant
	} else {
		m.rate = 0.7*m.rate + 0.3*instant
	}
	m.lastDone, m.lastAt = done, now
	return m.rate
}

// speedSuffix formats a rate for the status line; no rate yet shows nothing.
func speedSuffix(rate float64) string {
	if rate <= 0 {
		return ""
	}
	return " - " + formatSize(int64(rate)) + "/s"
}

// etaSuffix estimates the time left from the current rate. It stays silent until
// there is a rate and a known total, and once the transfer is complete.
func etaSuffix(done, total int64, rate float64) string {
	if rate <= 0 || total <= 0 || done >= total {
		return ""
	}
	return " - " + formatDuration(time.Duration(float64(total-done)/rate*float64(time.Second))) + " left"
}

// formatDuration renders a remaining time coarsely: seconds under a minute,
// minutes under an hour, then hours and minutes.
func formatDuration(d time.Duration) string {
	seconds := int64(d.Round(time.Second) / time.Second)
	switch {
	case seconds < 1:
		return "<1 s"
	case seconds < 60:
		return fmt.Sprintf("%d s", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%d min", (seconds+30)/60)
	default:
		return fmt.Sprintf("%d h %d min", seconds/3600, seconds%3600/60)
	}
}

// describeSelection says what the transfer buttons would move, so a click on a
// row is visibly a selection and not a silent no-op.
func (b *remoteBrowser) describeSelection(side string, entries []fileEntry) {
	switch len(entries) {
	case 0:
		b.status.SetText("")
	case 1:
		entry := entries[0]
		kind := formatSize(entry.Size)
		if entry.IsDir {
			kind = "folder, copied recursively"
		}
		b.status.SetText(fmt.Sprintf("%s selection: %s (%s)", side, entry.Name, kind))
	default:
		folders := 0
		for _, entry := range entries {
			if entry.IsDir {
				folders++
			}
		}
		b.status.SetText(fmt.Sprintf("%s selection: %d items (%d folder(s), %d file(s))",
			side, len(entries), folders, len(entries)-folders))
	}
}

func (b *remoteBrowser) close() {
	b.removeChip()
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	files := b.files
	b.files = nil
	if b.popup != nil {
		b.popup.Hide()
		b.popup = nil
	}
	if files == nil {
		return
	}
	// Closing an SSH session writes a disconnect and waits for the socket, which
	// on a remote host is long enough to freeze the window behind it.
	go func() { _ = files.Close() }()
}

// verifyEnabled reports whether the user asked for a checksum after each copy.
func (b *remoteBrowser) verifyEnabled() bool {
	return b.verify != nil && b.verify.Checked
}

// rateLimit reads the limit field as bytes per second; empty, zero or invalid
// text means unlimited.
func (b *remoteBrowser) rateLimit() int64 {
	if b.limit == nil {
		return 0
	}
	return parseRateLimit(b.limit.Text)
}

// parseRateLimit converts a KiB/s text into bytes per second.
func parseRateLimit(text string) int64 {
	kib, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil || kib <= 0 {
		return 0
	}
	return kib * 1024
}

// verifyCopy compares the checksums of a finished copy when requested. A server
// without sha256sum only logs a warning; a mismatch fails the transfer.
func (b *remoteBrowser) verifyCopy(ctx context.Context, entry fileEntry, local, remote string, enabled bool,
	verify func(context.Context, string, string) (sshclient.VerifyReport, error)) error {
	if !enabled {
		return nil
	}
	stop := b.showVerifying(entry.Name)
	// Which side lists the files depends on the direction of the copy.
	report, err := verify(ctx, local, remote)
	stop()
	switch {
	case errors.Is(err, sshclient.ErrVerifyUnavailable):
		runOnUI(func() { b.logf("warn", "checksum skipped: the server has no sha256sum") })
		return nil
	case err != nil:
		return fmt.Errorf("verify %s: %w", entry.Name, err)
	case !report.OK():
		return fmt.Errorf("checksum mismatch in %d file(s), first: %s", len(report.Mismatched), report.Mismatched[0])
	}
	runOnUI(func() {
		b.logf("info", fmt.Sprintf("%s verified: SHA-256 matches (%d file(s), %s)", entry.Name, report.Files, formatSize(report.Bytes)))
	})
	return nil
}

// showVerifying keeps the status line moving while the server hashes its copy,
// which takes as long as it needs to read the file and sends nothing back. A
// static message there looks exactly like a frozen window. The returned func
// stops the updates.
func (b *remoteBrowser) showVerifying(name string) func() {
	started := time.Now()
	done := make(chan struct{})
	update := func() {
		elapsed := formatDuration(time.Since(started))
		runOnUI(func() {
			b.status.SetText(verifyingText(name, elapsed))
		})
	}
	update()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				update()
			}
		}
	}()
	return func() { close(done) }
}

// verifyingText is the status line while a checksum is being compared.
func verifyingText(name, elapsed string) string {
	return fmt.Sprintf("Verifying %s: hashing on the server, %s elapsed (Stop cancels) ...", name, elapsed)
}

// minimize hides the window but keeps the SFTP session and any running copy
// alive, leaving a button in the status bar that brings it back. The terminal
// underneath is usable again while the transfer carries on.
func (b *remoteBrowser) minimize() {
	if b.popup == nil || b.hidden {
		return
	}
	b.hidden = true
	b.popup.Hide()
	b.popup = nil
	if b.chip == nil {
		b.chip = widget.NewButtonWithIcon("", theme.DownloadIcon(), b.restore)
	}
	b.chip.SetText(chipText(b.host, b.summary))
	b.screen.transferChips.Add(b.chip)
	b.screen.transferChips.Refresh()
}

// restore brings a minimized window back.
func (b *remoteBrowser) restore() {
	if !b.hidden || b.files == nil {
		return
	}
	b.hidden = false
	b.removeChip()
	b.popup = b.screen.showModal(b.content, fyne.NewSize(1000, 620))
}

// removeChip takes the restore button out of the status bar.
func (b *remoteBrowser) removeChip() {
	if b.chip == nil || b.screen == nil || b.screen.transferChips == nil {
		return
	}
	b.screen.transferChips.Remove(b.chip)
	b.screen.transferChips.Refresh()
}

// setSummary remembers the latest status line and mirrors it on the chip.
func (b *remoteBrowser) setSummary(line string) {
	b.summary = line
	if b.hidden && b.chip != nil {
		b.chip.SetText(chipText(b.host, line))
	}
}

// chipText is the compact label of a minimized transfer window.
func chipText(host, summary string) string {
	if summary == "" {
		return "Files: " + host
	}
	return "Files " + host + " - " + summary
}

// formatSize renders a byte count for the list and the progress line.
func formatSize(bytes int64) string {
	if bytes < 0 {
		return "?"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	value := float64(bytes)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", bytes, units[0])
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

// formatModified renders a modification time as a short date, empty when the
// server did not report one.
func formatModified(when time.Time) string {
	if when.IsZero() {
		return ""
	}
	return when.Format("2006-01-02 15:04")
}
