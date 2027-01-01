// Package api is the HTTP interface of the panel: the requests of the web page,
// the page itself, metrics and health.
package api

import (
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/Karatells/streamlink-studio/internal/auth"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/ftp"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/listen"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/telegram"
	"github.com/Karatells/streamlink-studio/internal/update"
	"github.com/Karatells/streamlink-studio/internal/version"
)

// API answers the HTTP requests of the panel.
type API struct {
	m    *studio.Manager
	auth *auth.Auth
	upd  *update.Updater
	tg   *telegram.Bot
	ftp  *ftp.Server

	Listen *listen.Server // the addresses of the panel; nil in tests
}

// New connects the parts of the program to the web interface.
func New(m *studio.Manager, auth *auth.Auth, upd *update.Updater, tg *telegram.Bot, ftp *ftp.Server) *API {
	auth.AppAccess = tg.AppAccess
	return &API{m: m, auth: auth, upd: upd, tg: tg, ftp: ftp}
}

func (a *API) state(w http.ResponseWriter, r *http.Request) {
	if a.Listen != nil {
		a.Listen.Seen(listen.Local(r))
	}
	chs := a.m.Store.Channels()
	views := make([]studio.ChannelView, 0, len(chs))
	active := []studio.ChannelView{}
	for _, c := range chs {
		v := a.m.View(c)
		views = append(views, v)
		if v.Status == studio.StatusRecording {
			active = append(active, v)
		}
	}
	n := 0
	if es, err := os.ReadDir(a.m.Config.RecDir); err == nil {
		for _, e := range es {
			if !e.IsDir() && fsutil.IsMedia(e.Name()) && !strings.HasPrefix(e.Name(), ".") {
				n++
			}
		}
	}
	nSaved := a.m.LibrarySize().Saved
	upd := map[string]any{"available": false}
	if c, ok := a.upd.Cached(); ok && c.Available && c.Latest != nil {
		upd = map[string]any{"available": true, "version": c.Latest.Tag}
	}
	httpx.WriteJSON(w, 200, map[string]any{"channels": views, "active": active, "jobs": a.m.Jobs(),
		"counts": map[string]int{"channels": len(views), "recordings": n, "saved": nSaved}, "update": upd,
		"notifications": a.m.Notes.Summary(), "icons": a.customIcons()})
}

func (a *API) version(w http.ResponseWriter, r *http.Request) {
	tool := func(bin string, args ...string) map[string]any {
		path, err := exec.LookPath(bin)
		if err != nil {
			return map[string]any{"found": false}
		}
		out, _ := exec.Command(path, args...).CombinedOutput()
		return map[string]any{"found": true, "version": lastLineFirst(string(out))}
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"version": version.Version, "commit": version.CurrentCommit(), "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
		"streamlink": tool(a.m.Streamlink.Bin(), "--version"),
		"ffmpeg":     tool(a.m.FFmpegBin(), "-version"),
	})
}

// Routes builds the HTTP handler (API + embedded UI).
func (a *API) Routes(static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/status", a.auth.Status)
	mux.HandleFunc("POST /api/login", a.auth.Login)
	mux.HandleFunc("/api/logout", a.auth.Logout)
	mux.HandleFunc("GET /api/state", a.state)
	mux.HandleFunc("GET /api/version", a.version)
	mux.HandleFunc("GET /api/stats", a.stats)
	mux.HandleFunc("GET /api/notifications", a.listNotifications)
	mux.HandleFunc("POST /api/notifications/read", a.readNotifications)
	mux.HandleFunc("DELETE /api/notifications", a.clearNotifications)
	mux.HandleFunc("GET /api/thumb", a.thumb)
	mux.HandleFunc("GET /api/moments", a.moments)
	mux.HandleFunc("POST /api/moments/clip", a.momentClips)
	mux.HandleFunc("GET /api/cleanup", a.cleanupPreview)
	mux.HandleFunc("POST /api/cleanup/run", a.cleanupRun)
	mux.HandleFunc("GET /api/ftp", a.ftpStatus)
	mux.HandleFunc("GET /api/telegram", a.telegramStatus)
	mux.HandleFunc("POST /api/telegram/test", a.telegramTest)
	mux.HandleFunc("POST /api/telegram/login", a.telegramLogin)
	mux.HandleFunc("GET /api/gotify", a.gotifyStatus)
	mux.HandleFunc("POST /api/gotify/test", a.gotifyTest)
	mux.HandleFunc("GET /icons/{file}", a.serveIcon)
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) { httpx.WriteJSON(w, 200, a.upd.Status()) })
	mux.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		a.upd.Check(r.Context(), true)
		httpx.WriteJSON(w, 200, a.upd.Status())
	})
	mux.HandleFunc("POST /api/update/apply", func(w http.ResponseWriter, r *http.Request) {
		if err := a.upd.Apply(); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, 202, a.upd.Status())
	})
	mux.HandleFunc("GET /api/settings", a.getSettings)
	mux.HandleFunc("PUT /api/settings", a.putSettings)
	mux.HandleFunc("POST /api/backup", a.backupMake)
	mux.HandleFunc("POST /api/backup/check", a.backupCheck)
	mux.HandleFunc("POST /api/backup/restore", a.backupRestore)
	mux.HandleFunc("GET /api/listen", a.listenStatus)
	mux.HandleFunc("PUT /api/listen", a.listenSet)
	mux.HandleFunc("DELETE /api/listen", a.listenCancel)
	mux.HandleFunc("PUT /api/settings/cookies", a.putCookies(true))
	mux.HandleFunc("DELETE /api/settings/cookies", a.deleteCookies(true))

	mux.HandleFunc("POST /api/channels", a.createChannel)
	mux.HandleFunc("POST /api/channels/test", a.testChannel)
	mux.HandleFunc("PUT /api/channels/{id}", a.updateChannel)
	mux.HandleFunc("DELETE /api/channels/{id}", a.deleteChannel)
	mux.HandleFunc("POST /api/channels/{id}/record", a.channelAction("record"))
	mux.HandleFunc("POST /api/channels/{id}/stop", a.channelAction("stop"))
	mux.HandleFunc("POST /api/channels/{id}/check", a.channelAction("check"))
	mux.HandleFunc("PUT /api/channels/{id}/cookies", a.putCookies(false))
	mux.HandleFunc("DELETE /api/channels/{id}/cookies", a.deleteCookies(false))

	mux.HandleFunc("GET /api/library", a.library)
	mux.HandleFunc("POST /api/library/delete", a.libraryDelete)
	mux.HandleFunc("POST /api/library/rename", a.libraryRename)
	mux.HandleFunc("GET /api/activity", a.activity)
	mux.HandleFunc("GET /api/play", a.play)
	mux.HandleFunc("GET /api/play/info", a.playInfo)
	mux.HandleFunc("GET /api/emotes", a.emoteNames)
	mux.HandleFunc("GET /api/emote/{source}/{id}", a.emote)
	mux.HandleFunc("PUT /api/watched", a.putWatched)
	mux.HandleFunc("DELETE /api/watched", a.deleteWatched)
	mux.HandleFunc("GET /api/trash", a.trashList)
	mux.HandleFunc("POST /api/trash/restore", a.trashAction(true))
	mux.HandleFunc("POST /api/trash/delete", a.trashAction(false))

	mux.HandleFunc("GET /api/recordings", a.recordings)
	mux.HandleFunc("GET /api/recordings/{name}/stream", a.streamRec(false))
	mux.HandleFunc("GET /api/recordings/{name}/download", a.streamRec(true))
	mux.HandleFunc("POST /api/recordings/delete", a.bulkDeleteRecs)
	mux.HandleFunc("POST /api/recordings/save", a.saveRecs)
	mux.HandleFunc("POST /api/recordings/merge", a.mergeRecs)
	mux.HandleFunc("POST /api/recordings/compress", a.compressRecs)
	mux.HandleFunc("DELETE /api/recordings/{name}", a.deleteRec)
	mux.HandleFunc("POST /api/recordings/{name}/convert", a.convertRec)
	mux.HandleFunc("POST /api/recordings/{name}/trim", a.trimRec)
	mux.HandleFunc("GET /api/recordings/{name}/chat/{fmt}", a.recChat)
	mux.HandleFunc("GET /api/files/chat/{fmt}/{path...}", a.savedChat)
	mux.HandleFunc("GET /api/files", a.listFiles)
	mux.HandleFunc("GET /api/files/tree", a.filesTree)
	mux.HandleFunc("GET /api/files/zip", a.filesZip)
	mux.HandleFunc("GET /api/files/stream/{path...}", a.filesServe(false))
	mux.HandleFunc("GET /api/files/download/{path...}", a.filesServe(true))
	mux.HandleFunc("POST /api/files/mkdir", a.filesMkdir)
	mux.HandleFunc("POST /api/files/rename", a.filesRename)
	mux.HandleFunc("POST /api/files/move", a.filesTransfer(false))
	mux.HandleFunc("POST /api/files/copy", a.filesTransfer(true))
	mux.HandleFunc("POST /api/files/delete", a.filesDelete)
	mux.HandleFunc("POST /api/files/restore", a.filesRestore)
	mux.HandleFunc("POST /api/files/upload", a.filesUpload)
	mux.HandleFunc("POST /api/files/trim", a.filesTrim)
	mux.HandleFunc("POST /api/files/convert", a.filesConvert)
	mux.HandleFunc("GET /api/jobs", func(w http.ResponseWriter, r *http.Request) { httpx.WriteJSON(w, 200, a.m.Jobs()) })
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /api/health", a.health)
	mux.HandleFunc("GET /metrics", a.metrics)
	mux.HandleFunc("GET /api/events", a.listEvents)
	mux.HandleFunc("DELETE /api/events", a.clearEvents)
	mux.Handle("/", static)
	return mux
}
