package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/tashnet"
)

// nasLoadedMsg carries a finished directory listing (local or from a peer).
type nasLoadedMsg struct {
	seq  uint64
	key  string
	dir  string
	list *tashnet.NASList
	info tashnet.NASInfo
	err  error
}

// nasActionMsg reports the result of an upload, download, mkdir or delete.
type nasActionMsg struct {
	what   string
	detail string
	err    error
	reload bool
}

// Peers and targets ----------------------------------------------------------

// nasPeers returns the Tashnet peers that share our network key and can be
// browsed over the encrypted tailnet.
func (a *App) nasPeers() []tashnet.Peer {
	var out []tashnet.Peer
	for _, p := range a.snap.Tashnet.Peers {
		if !p.SameNetwork || strings.TrimSpace(p.IP) == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

func nasPeerName(p tashnet.Peer) string {
	switch {
	case p.Name != "":
		return p.Name
	case p.Host != "":
		return p.Host
	default:
		return p.IP
	}
}

func nasPeerPort(p tashnet.Peer, fallback int) int {
	if p.Port > 0 {
		return p.Port
	}
	if fallback > 0 {
		return fallback
	}
	return tashnet.DefaultPort
}

// nasTargetPeer returns the peer currently selected for browsing, if any.
// Target 0 is always the local NAS.
func (a *App) nasTargetPeer() (tashnet.Peer, bool) {
	peers := a.nasPeers()
	if a.nasTarget <= 0 || a.nasTarget > len(peers) {
		return tashnet.Peer{}, false
	}
	return peers[a.nasTarget-1], true
}

func (a *App) nasTargetKey() string {
	if p, ok := a.nasTargetPeer(); ok {
		return fmt.Sprintf("peer:%s:%d", p.IP, nasPeerPort(p, a.cfg.Tashnet.Port))
	}
	return "local"
}

func (a *App) nasTargetLabel() string {
	if p, ok := a.nasTargetPeer(); ok {
		return nasPeerName(p) + "'s NAS"
	}
	return "Local NAS"
}

func (a *App) nasClamp() {
	if a.nasDir == "" {
		a.nasDir = "/"
	}
	if a.nasTarget < 0 {
		a.nasTarget = 0
	}
	if peers := a.nasPeers(); a.nasTarget > len(peers) {
		// The selected peer went away: fall back to the local NAS.
		a.nasTarget = 0
		a.nasDir = "/"
		a.nasList = nil
		a.nasPeerKey = ""
		a.nasErr = ""
		a.nasLoaded = false
	}
	a.nasCursor = clampInt(a.nasCursor, 0, maxInt(0, len(a.nasEntries())-1))
}

func (a *App) nasEntries() []tashnet.NASEntry {
	if a.nasList == nil || a.nasPeerKey != a.nasTargetKey() {
		return nil
	}
	return a.nasList.Entries
}

func (a *App) nasSelected() (tashnet.NASEntry, bool) {
	entries := a.nasEntries()
	if len(entries) == 0 {
		return tashnet.NASEntry{}, false
	}
	return entries[clampInt(a.nasCursor, 0, len(entries)-1)], true
}

func nasParent(dir string) string {
	dir = strings.TrimRight(dir, "/")
	if dir == "" {
		return "/"
	}
	i := strings.LastIndex(dir, "/")
	if i <= 0 {
		return "/"
	}
	return dir[:i]
}

func nasJoin(dir, name string) string {
	dir = strings.TrimRight(dir, "/")
	if dir == "" {
		return "/" + name
	}
	return dir + "/" + name
}

// Demo data -------------------------------------------------------------------

func demoNASList(dir string) *tashnet.NASList {
	now := time.Now().UTC()
	if dir == "" {
		dir = "/"
	}
	var entries []tashnet.NASEntry
	switch dir {
	case "/":
		entries = []tashnet.NASEntry{
			{Name: "backups", Path: "/backups", Dir: true, Modified: now.Add(-3 * time.Hour)},
			{Name: "media", Path: "/media", Dir: true, Modified: now.Add(-26 * time.Hour)},
			{Name: "notes.md", Path: "/notes.md", Size: 4821, Modified: now.Add(-2 * time.Hour)},
			{Name: "home-backup.tar.gz", Path: "/home-backup.tar.gz", Size: 812_646_400, Modified: now.Add(-9 * time.Hour)},
		}
	case "/backups":
		entries = []tashnet.NASEntry{
			{Name: "atlas-2026-12-19.tar.zst", Path: "/backups/atlas-2026-12-19.tar.zst", Size: 2_684_354_560, Modified: now.Add(-14 * time.Hour)},
			{Name: "photos-2026-12-14.tar.zst", Path: "/backups/photos-2026-12-14.tar.zst", Size: 1_932_735_283, Modified: now.Add(-5 * 24 * time.Hour)},
		}
	case "/media":
		entries = []tashnet.NASEntry{
			{Name: "demo-clip.mp4", Path: "/media/demo-clip.mp4", Size: 184_549_376, Modified: now.Add(-2 * 24 * time.Hour)},
			{Name: "podcast-ep12.mp3", Path: "/media/podcast-ep12.mp3", Size: 41_943_040, Modified: now.Add(-30 * time.Hour)},
			{Name: "sunset.jpg", Path: "/media/sunset.jpg", Size: 2_446_592, Modified: now.Add(-6 * 24 * time.Hour)},
		}
	}
	info := tashnet.NASInfo{
		Enabled: true, QuotaBytes: config.DefaultNASQuotaBytes,
		UsedBytes: 5_471_724_104, FreeBytes: config.DefaultNASQuotaBytes - 5_471_724_104,
		Files: 7, Dirs: 2,
	}
	return &tashnet.NASList{Path: dir, Entries: entries, Info: info}
}

func (a *App) nasApplyDemo() {
	peer, isPeer := a.nasTargetPeer()
	a.nasPeerKey = a.nasTargetKey()
	a.nasErr = ""
	a.nasList = nil
	if isPeer && peer.NAS != nil && !peer.NAS.Enabled {
		a.nasInfo = *peer.NAS
		a.nasErr = "NAS is disabled on " + nasPeerName(peer) + " — enable sharing there to browse its files."
		a.nasLoaded = true
		a.nasCursor = 0
		return
	}
	list := demoNASList(a.nasDir)
	if isPeer && peer.NAS != nil {
		info := *peer.NAS
		if info.QuotaBytes <= 0 {
			info.QuotaBytes = config.DefaultNASQuotaBytes
		}
		if info.FreeBytes <= 0 && info.UsedBytes < info.QuotaBytes {
			info.FreeBytes = info.QuotaBytes - info.UsedBytes
		}
		info.Enabled = true
		list.Info = info
	}
	a.nasList = list
	a.nasInfo = list.Info
	a.nasLoaded = true
	a.nasCursor = clampInt(a.nasCursor, 0, maxInt(0, len(list.Entries)-1))
}

// Loading ---------------------------------------------------------------------

// ensureNASLoaded refreshes the current listing. In demo mode it fills in the
// simulated listing immediately; live mode returns a command that fetches it.
func (a *App) ensureNASLoaded() tea.Cmd {
	if a.demo {
		a.nasApplyDemo()
		return nil
	}
	return a.nasLoadCmd()
}

func (a *App) nasLoadCmd() tea.Cmd {
	key, dir := a.nasTargetKey(), a.nasDir
	cfg, ctx := a.cfg, a.ctx
	peer, isPeer := a.nasTargetPeer()
	a.nasReqSeq++
	seq := a.nasReqSeq
	a.nasBusy = true
	return func() tea.Msg {
		if isPeer {
			port := nasPeerPort(peer, cfg.Tashnet.Port)
			list, err := tashnet.NASListFetch(ctx, peer.IP, port, cfg.Tashnet.Key, dir, 8*time.Second)
			msg := nasLoadedMsg{seq: seq, key: key, dir: dir, err: err}
			if err == nil && list != nil {
				msg.list = list
				msg.info = list.Info
			} else if err != nil {
				// Peers that report their NAS as disabled still answer /info;
				// use that to show the remote sharing state and quota.
				if info, ierr := tashnet.NASInfoFetch(ctx, peer.IP, port, cfg.Tashnet.Key, 3*time.Second); ierr == nil && info != nil {
					msg.info = *info
				}
			}
			return msg
		}
		list, err := tashnet.LocalNASList(cfg, dir)
		if err != nil {
			info, ierr := tashnet.LocalNASInfo(cfg)
			if ierr == nil {
				info.Enabled = cfg.NAS.Enabled
			}
			return nasLoadedMsg{seq: seq, key: key, dir: dir, info: info, err: err}
		}
		return nasLoadedMsg{seq: seq, key: key, dir: dir, list: list, info: list.Info}
	}
}

func (a *App) nasEnterDir(dir string) tea.Cmd {
	if dir == "" {
		dir = "/"
	}
	a.nasDir = dir
	a.nasCursor = 0
	a.nasList = nil
	a.nasErr = ""
	if a.demo {
		a.nasApplyDemo()
		return nil
	}
	return a.ensureNASLoaded()
}

func (a *App) nasSwitchTarget(next int) tea.Cmd {
	peers := a.nasPeers()
	next = clampInt(next, 0, len(peers))
	a.nasTarget = next
	a.nasDir = "/"
	a.nasCursor = 0
	a.nasList = nil
	a.nasPeerKey = ""
	a.nasErr = ""
	a.nasLoaded = false
	if a.demo {
		a.nasApplyDemo()
		return a.setToast("Browsing " + a.nasTargetLabel() + " (demo)")
	}
	text := a.setToast("Browsing " + a.nasTargetLabel())
	return tea.Batch(text, a.ensureNASLoaded())
}

// Key handling ----------------------------------------------------------------

func (a *App) updateNAS(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	entries := a.nasEntries()
	switch key {
	case "up", "k":
		if len(entries) > 0 {
			a.nasCursor = (a.nasCursor - 1 + len(entries)) % len(entries)
		}
		return nil
	case "down", "j":
		if len(entries) > 0 {
			a.nasCursor = (a.nasCursor + 1) % len(entries)
		}
		return nil
	case "home", "g":
		a.nasCursor = 0
		return nil
	case "end", "G":
		a.nasCursor = maxInt(0, len(entries)-1)
		return nil
	case "right", "l", "enter":
		e, ok := a.nasSelected()
		if !ok {
			return nil
		}
		if e.Dir {
			return a.nasEnterDir(e.Path)
		}
		// Enter on a file opens/previews it (text in Tash, photos and videos in
		// the desktop viewer/player). The download action saves a local copy.
		if kind := nasFileKind(e.Name); kind == "text" || kind == "video" || kind == "image" || kind == "gif" || kind == "audio" || kind == "other" {
			return a.previewNASSelected()
		}
		return a.nasDownload(e)
	case "left", "h", "backspace":
		if a.nasDir == "/" || a.nasDir == "" {
			if _, isPeer := a.nasTargetPeer(); isPeer {
				return a.nasSwitchTarget(0)
			}
			return nil
		}
		return a.nasEnterDir(nasParent(a.nasDir))
	}
	for _, id := range []string{"nas_quota", "nas_upload", "nas_newdir", "nas_delete", "nas_open", "nas_download", "nas_device", "nas_toggle", "nas_backup", "nas_verify", "nas_website"} {
		if keyMatches(a.cfg.Key(id), key) {
			return a.runNASAction(id)
		}
	}
	if key == " " {
		return a.runNASAction("nas_toggle")
	}
	return nil
}

// runNASAction executes one of the NAS page's rebindable actions by ID.
func (a *App) runNASAction(id string) tea.Cmd {
	switch id {
	case "nas_upload":
		if err := a.nasWritable(); err != nil {
			return a.setToast(err.Error())
		}
		a.openPrompt("Upload to "+a.nasTargetLabel()+" — "+a.nasDir,
			"Local path of the file to upload. It is stored as a new file in the current folder.", "", "nas_upload")
		return nil
	case "nas_newdir":
		if err := a.nasWritable(); err != nil {
			return a.setToast(err.Error())
		}
		a.openPrompt("New folder in "+a.nasTargetLabel()+" — "+a.nasDir, "Folder name", "", "nas_mkdir")
		return nil
	case "nas_delete":
		return a.nasDeleteSelected()
	case "nas_open":
		return a.previewNASSelected()
	case "nas_download":
		if e, ok := a.nasSelected(); ok {
			if e.Dir {
				return a.setToast("Open a folder with enter to browse it, or select a file to download")
			}
			return a.nasDownload(e)
		}
		return nil
	case "nas_backup":
		return a.nasBackupCommand()
	case "nas_verify":
		return a.nasVerifyCommand()
	case "nas_website":
		return a.nasWebsiteCommand()
	case "nas_device":
		peers := a.nasPeers()
		next := a.nasTarget + 1
		if next > len(peers) {
			next = 0
		}
		return a.nasSwitchTarget(next)
	case "nas_quota":
		if peer, isPeer := a.nasTargetPeer(); isPeer {
			return a.setToast("Quota is managed on " + nasPeerName(peer))
		}
		if a.demo {
			return a.setToast("Demo mode — NAS changes are simulated")
		}
		a.openPrompt("NAS space allocation",
			"Total space shared over Tashnet. Examples: 10G, 512M, 2T. Bare numbers are GiB (min 1M, max 10T).",
			formatNASQuota(a.cfg.NAS.QuotaBytes), "nas_quota")
		return nil
	case "nas_toggle":
		if peer, isPeer := a.nasTargetPeer(); isPeer {
			return a.setToast("Enable or disable sharing on " + nasPeerName(peer) + " itself")
		}
		if a.demo {
			return a.setToast("Demo mode — NAS changes are simulated")
		}
		a.cfg.NAS.Enabled = !a.cfg.NAS.Enabled
		cmd := a.commitConfig()
		restart := a.restartAgentIfRunning()
		state := "disabled"
		if a.cfg.NAS.Enabled {
			state = "enabled"
		}
		text := a.setToast("NAS " + state)
		reload := a.ensureNASLoaded()
		return tea.Batch(cmd, restart, text, reload)
	}
	return nil
}

func (a *App) nasDeleteSelected() tea.Cmd {
	e, ok := a.nasSelected()
	if !ok {
		return nil
	}
	if a.demo {
		return a.setToast("Demo mode — NAS changes are simulated")
	}
	body := "Remove " + e.Path + " from " + a.nasTargetLabel() + "?"
	if e.Dir {
		body = "Remove the folder " + e.Path + " and everything inside it from " + a.nasTargetLabel() + "?"
	}
	action := fmt.Sprintf("nas_delete|%d|%t|%s", a.nasTarget, e.Dir, e.Path)
	a.openConfirm("Delete "+e.Name+"?", body+" This cannot be undone.", action)
	return nil
}

func formatNASQuota(n int64) string {
	if n <= 0 {
		n = config.DefaultNASQuotaBytes
	}
	if n%(1<<30) == 0 {
		return fmt.Sprintf("%dG", n>>30)
	}
	if n%(1<<20) == 0 {
		return fmt.Sprintf("%dM", n>>20)
	}
	if n%(1<<10) == 0 {
		return fmt.Sprintf("%dK", n>>10)
	}
	return fmt.Sprintf("%dB", n)
}

func (a *App) nasWritable() error {
	if peer, isPeer := a.nasTargetPeer(); isPeer {
		if err := tashnet.ValidateKey(a.cfg.Tashnet.Key); err != nil {
			return errors.New("Tashnet needs a network key before files can be shared")
		}
		if peer.NAS != nil && !peer.NAS.Enabled {
			return errors.New("NAS is disabled on " + nasPeerName(peer))
		}
		return nil
	}
	if !a.cfg.NAS.Enabled {
		return errors.New("NAS is disabled — press " + config.KeyLabel(a.cfg.Key("nas_toggle")) + " to enable it")
	}
	return nil
}

// Actions ---------------------------------------------------------------------

func (a *App) nasMkdir(name string) tea.Cmd {
	name = strings.TrimSpace(name)
	if name == "" {
		return a.setToast("Folder name cannot be empty")
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\:`) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return a.setToast("Invalid folder name")
	}
	if a.demo {
		return a.setToast("Demo mode — NAS changes are simulated")
	}
	path := nasJoin(a.nasDir, name)
	cfg, ctx := a.cfg, a.ctx
	if peer, isPeer := a.nasTargetPeer(); isPeer {
		port := nasPeerPort(peer, cfg.Tashnet.Port)
		label := a.nasTargetLabel()
		return func() tea.Msg {
			_, err := tashnet.NASMkdir(ctx, peer.IP, port, cfg.Tashnet.Key, path, 8*time.Second)
			return nasActionMsg{what: "New folder", detail: "Created " + path + " on " + label, err: err, reload: true}
		}
	}
	return func() tea.Msg {
		_, err := tashnet.LocalNASMkdir(cfg, path)
		return nasActionMsg{what: "New folder", detail: "Created " + path, err: err, reload: true}
	}
}

func (a *App) nasUpload(localPath string) tea.Cmd {
	localPath = strings.TrimSpace(strings.Trim(localPath, `"'`))
	if localPath == "" {
		return a.setToast("No file path given")
	}
	if a.demo {
		return a.setToast("Demo mode — NAS changes are simulated")
	}
	fi, err := os.Stat(localPath)
	if err != nil {
		return a.setToast("Upload failed: " + err.Error())
	}
	if fi.IsDir() {
		return a.setToast("Upload failed: only files can be uploaded")
	}
	base := filepath.Base(localPath)
	path := nasJoin(a.nasDir, base)
	cfg, ctx := a.cfg, a.ctx
	if peer, isPeer := a.nasTargetPeer(); isPeer {
		port := nasPeerPort(peer, cfg.Tashnet.Port)
		label := a.nasTargetLabel()
		return func() tea.Msg {
			entry, err := tashnet.NASUpload(ctx, peer.IP, port, cfg.Tashnet.Key, path, localPath, 1500*time.Millisecond)
			detail := fmt.Sprintf("Uploaded %s (%s) to %s%s", base, tashnet.FormatNASBytes(entry.Size), label, path)
			return nasActionMsg{what: "Upload", detail: detail, err: err, reload: true}
		}
	}
	return func() tea.Msg {
		entry, err := tashnet.LocalNASUploadFile(cfg, localPath, path)
		detail := fmt.Sprintf("Uploaded %s (%s) to %s", base, tashnet.FormatNASBytes(entry.Size), path)
		return nasActionMsg{what: "Upload", detail: detail, err: err, reload: true}
	}
}

func (a *App) nasDownload(e tashnet.NASEntry) tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — " + e.Path + " is simulated")
	}
	dest := filepath.Join(platform.HomeDir(), "Downloads", "TashNAS", platform.SafeName(e.Name))
	cfg, ctx := a.cfg, a.ctx
	if peer, isPeer := a.nasTargetPeer(); isPeer {
		port := nasPeerPort(peer, cfg.Tashnet.Port)
		return func() tea.Msg {
			n, err := tashnet.NASDownload(ctx, peer.IP, port, cfg.Tashnet.Key, e.Path, dest, 1500*time.Millisecond)
			detail := fmt.Sprintf("Saved %s (%s) to %s", e.Name, tashnet.FormatNASBytes(n), dest)
			return nasActionMsg{what: "Download", detail: detail, err: err}
		}
	}
	return func() tea.Msg {
		n, err := tashnet.LocalNASDownload(cfg, e.Path, dest)
		detail := fmt.Sprintf("Saved %s (%s) to %s", e.Name, tashnet.FormatNASBytes(n), dest)
		return nasActionMsg{what: "Download", detail: detail, err: err}
	}
}

func (a *App) nasDeleteFromAction(rest string) tea.Cmd {
	parts := strings.SplitN(rest, "|", 3)
	if len(parts) != 3 {
		return nil
	}
	target, _ := atoi(parts[0])
	recursive := parts[1] == "true"
	p := parts[2]
	if a.demo {
		return a.setToast("Demo mode — NAS changes are simulated")
	}
	cfg, ctx := a.cfg, a.ctx
	peers := a.nasPeers()
	if target > 0 && target <= len(peers) {
		peer := peers[target-1]
		port := nasPeerPort(peer, cfg.Tashnet.Port)
		return func() tea.Msg {
			err := tashnet.NASDelete(ctx, peer.IP, port, cfg.Tashnet.Key, p, recursive, 8*time.Second)
			return nasActionMsg{what: "Delete", detail: "Deleted " + p, err: err, reload: true}
		}
	}
	return func() tea.Msg {
		err := tashnet.LocalNASDelete(cfg, p, recursive)
		return nasActionMsg{what: "Delete", detail: "Deleted " + p, err: err, reload: true}
	}
}

func nasErrText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// View ------------------------------------------------------------------------

func (a *App) viewNAS(width, height int) []string {
	if a.demo && !a.nasLoaded {
		a.nasApplyDemo()
	}
	if width >= 94 {
		rightW := clampInt(width*40/100, 36, 50)
		leftW := width - rightW - 1
		left := a.nasBrowserPanel(leftW, height)
		right := a.nasStatusPanel(rightW, height)
		return hjoin(1, left, right)
	}
	topH := maxInt(8, height*56/100)
	if height-topH < 6 {
		topH = height - 6
	}
	topH = maxInt(4, topH)
	left := a.nasBrowserPanel(width, topH)
	right := a.nasStatusPanel(width, height-topH)
	return vstack(left, right)
}

func (a *App) nasInfoView() tashnet.NASInfo {
	info := a.nasInfo
	if info.QuotaBytes <= 0 {
		info.QuotaBytes = a.cfg.NAS.QuotaBytes
		if info.QuotaBytes <= 0 {
			info.QuotaBytes = config.DefaultNASQuotaBytes
		}
	}
	if _, isPeer := a.nasTargetPeer(); !isPeer {
		// Remote peers report their own sharing state; only the local NAS
		// follows this device's toggle.
		info.Enabled = a.demo || a.cfg.NAS.Enabled
	}
	if info.FreeBytes < 0 || info.FreeBytes > info.QuotaBytes {
		info.FreeBytes = maxInt64(info.QuotaBytes-info.UsedBytes, 0)
	}
	return info
}

func nasWhen(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("Jan 02 15:04")
}

func (a *App) nasRow(e tashnet.NASEntry, inner int, selected bool) string {
	p := a.palette()
	name := e.Name
	if e.Dir {
		name += "/"
	}
	sizeW := 10
	dateW := 0
	if inner >= 46 {
		dateW = 12
	}
	nameW := inner - 2 - sizeW - 1
	if dateW > 0 {
		nameW -= dateW + 1
	}
	if nameW < 4 {
		nameW = 4
	}
	sizePlain := "<DIR>"
	if !e.Dir {
		sizePlain = tashnet.FormatNASBytes(e.Size)
	}
	namePlain := padRight(a.trunc(name, nameW), nameW)
	sizePlain = padRight(a.trunc(sizePlain, sizeW), sizeW)
	ptr := "  "
	if selected {
		ptr = a.sym("▸ ", "> ")
	}
	when := ""
	if dateW > 0 {
		when = padRight(nasWhen(e.Modified, a.now), dateW)
	}
	plain := padRight(ptr+namePlain+" "+sizePlain, inner)
	if dateW > 0 {
		plain = padRight(ptr+namePlain+" "+sizePlain+" "+when, inner)
	}
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	nameStyle := fg(p.Text)
	sizeStyle := fg(p.Muted)
	if e.Dir {
		nameStyle = boldFG(p.Secondary)
	}
	disp := fg(p.Faint).Render(ptr) + nameStyle.Render(namePlain) + " " + sizeStyle.Render(sizePlain)
	if dateW > 0 {
		disp += " " + fg(p.Faint).Render(when)
	}
	return padRight(disp, inner)
}

func (a *App) nasBrowserPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	entries := a.nasEntries()
	meta := a.nasTargetLabel()
	if len(entries) > 0 {
		meta = fmt.Sprintf("%d items", len(entries))
	} else if a.nasBusy && !a.demo {
		meta = "loading…"
	} else if a.nasErr != "" {
		meta = "unavailable"
	}
	var body []string
	if bodyH < 1 {
		return a.box(a.nasTargetLabel(), meta, w, true, nil, bodyH)
	}

	// Path breadcrumb.
	crumb := a.nasTargetLabel() + " " + a.sym("›", ">") + " " + a.nasDir
	body = append(body, boldFG(p.Primary).Render(a.trunc(a.txt(crumb), inner)))

	if bodyH >= 4 {
		// Column header.
		dateW := 0
		if inner >= 46 {
			dateW = 12
		}
		sizeW := 10
		nameW := inner - 2 - sizeW - 1
		if dateW > 0 {
			nameW -= dateW + 1
		}
		if nameW < 4 {
			nameW = 4
		}
		head := "  " + padRight("NAME", nameW) + " " + padRight("SIZE", sizeW)
		if dateW > 0 {
			head += " " + padRight("MODIFIED", dateW)
		}
		body = append(body, fg(p.Faint).Render(a.trunc(head, inner)))
	}

	// The browser fills the panel; key hints live in the footer.
	listRows := bodyH - len(body)
	if listRows < 1 {
		listRows = 1
		// Drop the column header to make room at tiny heights.
		if len(body) > 1 {
			body = body[:1]
			listRows = bodyH - len(body)
		}
	}

	switch {
	case !a.cfg.NAS.Enabled && !a.demo && a.nasTarget == 0:
		body = append(body, a.styleWarn("NAS is disabled on this device."))
		body = append(body, fg(p.Muted).Render(a.trunc(a.txt("Press "+config.KeyLabel(a.cfg.Key("nas_toggle"))+" to enable sharing again — files stay on disk."), inner)))
	case a.nasErr != "":
		for _, l := range wrapText(a.txt(a.nasErr), inner) {
			body = append(body, a.styleBad(" "+l))
		}
		if a.nasList == nil && len(body) < bodyH-1 {
			body = append(body, fg(p.Muted).Render(a.trunc(a.txt("Press backspace to go up or p to switch device."), inner)))
		}
	case len(entries) == 0:
		if a.nasBusy && !a.nasLoaded {
			body = append(body, fg(p.Muted).Render(a.txt("Loading folder…")))
		} else if a.nasList == nil && !a.nasLoaded {
			body = append(body, fg(p.Muted).Render(a.txt("Loading folder…")))
		} else {
			body = append(body, fg(p.Muted).Render(a.trunc(a.txt("This folder is empty. Press u to upload a file or n for a new folder."), inner)))
		}
	default:
		start := windowAround(a.nasCursor, len(entries), listRows)
		end := minInt(len(entries), start+listRows)
		for i := start; i < end; i++ {
			body = append(body, a.nasRow(entries[i], inner, i == a.nasCursor))
		}
	}
	body = fitLines(body, bodyH)
	return a.box(a.nasTargetLabel(), meta, w, true, body, bodyH)
}

func (a *App) nasStatusPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	info := a.nasInfoView()
	tn := a.snap.Tashnet
	meta := "off"
	if info.Enabled {
		meta = "sharing"
	}
	var body []string
	add := func(s string) { body = append(body, s) }
	wrapAdd := func(s, col string) {
		for _, l := range wrapText(a.txt(s), maxInt(8, inner-2)) {
			add(" " + fg(col).Render(l))
		}
	}

	// Status line.
	status, col := "Disabled", "muted"
	if info.Enabled {
		status, col = "Enabled", "ok"
	}
	line := a.statusPill(status, col)
	if info.Enabled {
		addr := "agent is not running"
		if tn.AgentRunning {
			addr = "port " + fmt.Sprint(nasPortOf(a.cfg.Tashnet.Port))
		} else if a.demo {
			addr = "port " + fmt.Sprint(nasPortOf(a.cfg.Tashnet.Port))
		}
		line += " " + fg(p.Muted).Render(a.trunc(a.txt(addr), maxInt(4, inner-12)))
	}
	add(line)
	add("")

	// Usage.
	add(a.sectionRule("SHARED SPACE", -1, inner))
	pct := 0.0
	if info.QuotaBytes > 0 {
		pct = float64(info.UsedBytes) / float64(info.QuotaBytes) * 100
	}
	add(" " + a.gauge(pct, maxInt(6, inner-2), a.gaugeColor(pct)))
	used := tashnet.FormatNASBytes(info.UsedBytes)
	quota := tashnet.FormatNASBytes(info.QuotaBytes)
	free := tashnet.FormatNASBytes(info.FreeBytes)
	usedLine := used + " used of " + quota
	add(" " + boldFG(p.Text).Render(a.trunc(a.txt(usedLine), inner-1)))
	freeLine := fmt.Sprintf("%s free · %d files · %d folders", free, info.Files, info.Dirs)
	add(" " + fg(p.Muted).Render(a.trunc(a.txt(freeLine), inner-1)))
	add("")

	// Settings.
	add(a.sectionRule("SETTINGS", -1, inner))
	kv := func(k, v string) {
		kPlain := padRight(k, 8)
		vW := maxInt(4, inner-10)
		add(" " + boldFG(p.Secondary).Render(kPlain) + fg(p.Text).Render(a.trunc(a.txt(v), vW)))
	}
	toggleKey := config.KeyLabel(a.cfg.Key("nas_toggle"))
	quotaKey := config.KeyLabel(a.cfg.Key("nas_quota"))
	peer, isPeer := a.nasTargetPeer()
	state := "off"
	if info.Enabled {
		state = "on"
	}
	quotaLine := formatNASQuota(info.QuotaBytes)
	if !isPeer {
		state += "  (press " + toggleKey + " to toggle)"
		quotaLine += "  (press " + quotaKey + " to change)"
	}
	kv("Sharing", state)
	kv("Quota", quotaLine)
	if isPeer {
		kv("Agent", "on "+nasPeerName(peer)+" (remote)")
		kv("Folder", nasPeerName(peer)+"'s shared NAS")
	} else {
		agentText := "not running"
		if tn.AgentRunning {
			agentText = "running on " + tn.AgentAddr
		} else if a.demo {
			agentText = "running on 100.101.102.103:" + fmt.Sprint(nasPortOf(a.cfg.Tashnet.Port))
		}
		kv("Agent", agentText)
		if a.demo {
			kv("Folder", "~/.tash/nas (simulated)")
		} else {
			kv("Folder", a.cfg.NASDir())
		}
	}
	add("")

	// Connected devices.
	peers := a.nasPeers()
	add(a.sectionRule("TASHNET DEVICES", len(peers), inner))
	rowW := maxInt(4, inner-4)
	peerRow := func(selected bool, label string) {
		text := a.trunc(a.txt(label), rowW)
		if selected {
			add(" " + boldFG(p.Primary).Render(a.sym("▸ ", "> ")+text))
		} else {
			add("   " + fg(p.Text).Render(text))
		}
	}
	peerRow(a.nasTarget == 0, "This device (local)")
	for i, peer := range peers {
		peerRow(a.nasTarget == i+1, nasPeerName(peer)+"  "+peer.IP)
	}
	if len(peers) == 0 {
		wrapAdd("No peers found yet. Use the same network key on your other devices and start the agent there.", p.Muted)
	} else {
		wrapAdd(config.KeyLabel(a.cfg.Key("nas_device"))+" cycles the browser between this device and its peers.", p.Faint)
	}

	return a.box("Tashnet NAS", meta, w, true, fitLines(body, bodyH), bodyH)
}

func nasPortOf(port int) int {
	if port <= 0 {
		return tashnet.DefaultPort
	}
	return port
}
