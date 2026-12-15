// Command yt-scraper is the JellyIDE server: it serves the API, the media
// files and the SPA frontend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"yt-scraper/internal/api"
	"yt-scraper/internal/auth"
	"yt-scraper/internal/db"
	"yt-scraper/internal/download"
	"yt-scraper/internal/jobs"
	"yt-scraper/internal/library"
	"yt-scraper/internal/metadata"
	"yt-scraper/internal/scanner"
	"yt-scraper/internal/selfupdate"
	"yt-scraper/internal/syncconf"
	"yt-scraper/internal/ytdlp"

	"github.com/gorilla/mux"
)

// version is the release this binary was built from, set at build time
// with -ldflags "-X main.version=v1.2.3". Plain builds report "dev" and
// never update themselves.
var version = selfupdate.DevVersion

// spaBuildDir is where the frontend build output is expected.
const spaBuildDir = "./frontend/build"

// allowedMediaExt lists the only file types the media route will serve.
var allowedMediaExt = map[string]bool{
	"flac": true, "mp3": true, "m4a": true, "aac": true,
	"ogg": true, "opus": true, "wav": true,
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true,
}

// contentSecurityPolicy matches the assets the SPA loads: self-hosted
// bundles, Google Fonts and cover art from the MusicBrainz/Cover Art
// Archive CDNs.
const contentSecurityPolicy = "default-src 'self'; " +
	"img-src 'self' data: https://coverartarchive.org https://*.archive.org; " +
	"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src https://fonts.gstatic.com; " +
	"object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

func main() {
	// The admin recovery CLI: `server admin <command>` operates on the
	// database directly; without arguments the server runs, as before.
	if len(os.Args) > 1 && os.Args[1] == "admin" {
		os.Exit(runAdmin(os.Args[2:], os.Stdin, os.Stdout))
	}
	// `server version` prints the build version (the updater's smoke test).
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}

	// Initialize config. The database and other app state live in
	// DATA_DIR, outside the (often network-mounted) music dir; state left
	// there by older versions is moved over once.
	paths, err := resolvePaths()
	if err != nil {
		log.Fatal("Failed to prepare storage: ", err)
	}
	downloadDir, dataDir, dbPath := paths.Music, paths.Data, paths.DB

	// Hand over to a JellyIDE update installed from the admin panel when
	// it is newer than this (image) binary. Returns only when there is
	// nothing to start, or starting it failed.
	launcher := selfupdate.NewLauncher(filepath.Join(dataDir, "app"), version)
	if err := launcher.ExecInstalled(); err != nil {
		log.Printf("Starting the installed update failed, running %s: %v", version, err)
	}

	// Initialize DB
	database, err := db.NewDB(dbPath)
	if err != nil {
		log.Fatal("Failed to initialize database: ", err)
	}

	// Initialize auth (bootstraps the admin account when needed). The
	// database is closed explicitly before any log.Fatal below, because
	// deferred calls do not run when the process exits that way.
	authSvc, err := auth.NewService(auth.LoadConfig(), database)
	if err != nil {
		if cerr := database.Close(); cerr != nil {
			log.Printf("Failed to close database: %v", cerr)
		}
		log.Fatal("Failed to initialize auth: ", err)
	}

	// Enable OIDC before the routes are registered (they depend on it).
	if oc := auth.LoadOIDCConfig(); oc.Enabled {
		if err := authSvc.EnableOIDC(context.Background(), oc); err != nil {
			if cerr := database.Close(); cerr != nil {
				log.Printf("Failed to close database: %v", cerr)
			}
			log.Fatal("Failed to enable OIDC: ", err)
		}
	}

	// SAML 2.0 service provider (optional). Built before route registration
	// so its endpoints can be mounted below; a misconfigured SP is a fatal
	// error rather than a half-armed login page.
	samlCfg := auth.LoadSAMLConfig(dataDir)
	if samlCfg.Enabled {
		if err := authSvc.EnableSAML(context.Background(), samlCfg); err != nil {
			if cerr := database.Close(); cerr != nil {
				log.Printf("Failed to close database: %v", cerr)
			}
			log.Fatal("Failed to enable SAML: ", err)
		}
	}

	// Initialize Services. The shared tag writer backs the metadata
	// editor, the scanner's file reads and the conflict resolutions.
	libService := library.NewService(database, downloadDir)
	jobManager := jobs.NewManager(database)
	// A scan is not resumed after a restart: close out any that were cut
	// off so they do not read "running" forever.
	if err := jobManager.FailInterrupted(jobs.TypeScan); err != nil {
		log.Printf("Failed to close interrupted scan jobs: %v", err)
	}
	pyTags := metadata.NewPythonTagWriter()
	musicScanner := scanner.NewScanner(libService, jobManager, downloadDir)
	musicScanner.Tags = pyTags
	downloader := download.NewDownloader(jobManager, musicScanner, downloadDir)

	// Managed yt-dlp binary (T15). The downloader resolves the binary
	// path through the manager on every job, so an update takes effect
	// without a restart. YTDLP_MANAGED=false keeps the system yt-dlp.
	ytdlpMgr := ytdlp.NewManager(database, jobManager, filepath.Join(dataDir, "bin"),
		ytdlp.ParseManagedEnv(os.Getenv("YTDLP_MANAGED")))
	downloader.SetYtDlpResolver(ytdlpMgr)
	ytdlpMgr.SetGate(downloader)
	metaService := metadata.NewServiceWith(metadata.Deps{
		DB:      database,
		Library: libService,
		Jobs:    jobManager,
		Tags:    pyTags,
	})
	syncService := syncconf.NewService(libService, jobManager, pyTags)

	// T16 sync bookkeeping at startup: make sure the policy setting row
	// exists and drop trash entries past the 30-day retention.
	if err := libService.SeedSyncPolicy(); err != nil {
		log.Printf("Failed to seed sync policy: %v", err)
	}
	if err := syncService.Purge(); err != nil {
		log.Printf("Failed to purge expired trash entries: %v", err)
	}

	// JellyIDE self-update (admin panel). A restart is requested through
	// restartCh so the server shuts down cleanly before the exec.
	restartCh := make(chan struct{}, 1)
	appUpdater := selfupdate.NewManager(launcher, os.Getenv("JELLYIDE_UPDATE_REPO"),
		selfupdate.ParseEnabled(os.Getenv("JELLYIDE_SELF_UPDATE")))
	appUpdater.SetGate(downloader)
	appUpdater.SetRestart(func() {
		select {
		case restartCh <- struct{}{}:
		default:
		}
	})

	// Main Router
	r := mux.NewRouter()

	// API Router (Using Subrouter natively)
	apiSub := r.PathPrefix("/api").Subrouter()
	authSvc.RegisterRoutes(apiSub)
	if samlCfg.Enabled {
		authSvc.RegisterSAMLRoutes(apiSub)
	}
	api.RegisterRoutes(apiSub, downloader, libService, metaService, jobManager, musicScanner, ytdlpMgr, syncService, authSvc.RequireAdmin)
	selfupdate.RegisterRoutes(apiSub, appUpdater, authSvc.RequireAdmin)

	// Serve media files
	r.PathPrefix("/media/").Handler(http.StripPrefix("/media", newMediaHandler(downloadDir)))

	// SPA Handler for Frontend
	r.PathPrefix("/").Handler(newSPAHandler(spaBuildDir))

	// yt-dlp updater loop: installs the managed binary on first boot and
	// checks for new releases on the configured interval. A failure never
	// breaks downloads (the previous binary stays in place).
	updaterCtx, stopUpdater := context.WithCancel(context.Background())
	go ytdlpMgr.Loop(updaterCtx)

	// Wrap the whole router with the auth middleware. The SPA is
	// same-origin, so no CORS handling is needed.
	handler := securityHeaders(authSvc.Middleware(r))

	// In first-run setup mode (no users, no ADMIN_PASSWORD) the gate
	// 503s the API and media except /api/setup/* and /api/auth/providers.
	// It opens without a restart once the first user exists.
	handler = authSvc.SetupGate(handler)

	port := getEnv("PORT", "8080")
	log.Printf("JellyIDE %s starting on :%s", version, port)
	log.Printf("Data Dir: %s", dataDir)
	log.Printf("DB Path: %s", dbPath)
	log.Printf("Media Dir: %s", downloadDir)

	srv := newHTTPServer(":"+port, handler)

	// Shut down cleanly on SIGINT/SIGTERM so in-flight requests finish and
	// the database is closed once.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()

	restarting := false
	select {
	case err = <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Server error: %v", err)
		}
	case <-restartCh:
		restarting = true
		log.Println("Restarting for an update...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if serr := srv.Shutdown(shutdownCtx); serr != nil {
			log.Printf("Graceful shutdown failed: %v", serr)
		}
		cancel()
		err = <-serveErr
	case <-ctx.Done():
		log.Println("Shutting down server...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if serr := srv.Shutdown(shutdownCtx); serr != nil {
			log.Printf("Graceful shutdown failed: %v", serr)
		}
		cancel()
		err = <-serveErr
	}
	stop()

	if cerr := database.Close(); cerr != nil {
		log.Printf("Failed to close database: %v", cerr)
	}
	if restarting {
		stopUpdater()
		rerr := launcher.Restart()
		log.Fatal("Restart failed: ", rerr)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		stopUpdater()
		log.Fatal("Failed to start server: ", err)
	}
}

// newHTTPServer builds the server with conservative timeouts. The write
// timeout is left at zero so long media streams are not cut off.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      0,
		IdleTimeout:       120 * time.Second,
	}
}

// securityHeaders adds the browser hardening headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

// newMediaHandler serves only known audio and image files from musicDir.
// Dotfiles, the SQLite database, the SAML metadata directory and any path
// that would escape musicDir are hidden behind a 404.
func newMediaHandler(musicDir string) http.Handler {
	fileServer := http.FileServer(http.Dir(musicDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/")
		if rel == "" || strings.ContainsRune(rel, 0) {
			http.NotFound(w, r)
			return
		}

		clean := filepath.Clean(rel)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			http.NotFound(w, r)
			return
		}
		slashPath := filepath.ToSlash(clean)
		for _, segment := range strings.Split(slashPath, "/") {
			if strings.HasPrefix(segment, ".") {
				http.NotFound(w, r)
				return
			}
		}
		if strings.HasPrefix(filepath.Base(clean), "jellyide.db") {
			http.NotFound(w, r)
			return
		}
		if slashPath == "saml" || strings.HasPrefix(slashPath, "saml/") {
			http.NotFound(w, r)
			return
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(clean), "."))
		if !allowedMediaExt[ext] {
			http.NotFound(w, r)
			return
		}

		full := filepath.Join(musicDir, clean)
		if !withinDir(musicDir, full) {
			http.NotFound(w, r)
			return
		}

		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + slashPath
		fileServer.ServeHTTP(w, r2)
	})
}

// newSPAHandler serves the built frontend. Existing files are served as-is;
// unknown extensionless paths fall back to index.html so client-side routes
// work. A missing asset (a path with an extension) returns 404 instead of
// the HTML shell.
// Cache policy for the frontend build. Files under static/ carry a content
// hash in their name, so they never change and may be cached for a year.
// Everything else (index.html, the manifest, the logo) keeps its name
// across builds and must be revalidated on every load: without that, a
// browser that reaches "/" through a redirect (the SSO callback) reuses a
// heuristically cached index.html that points at an older build.
const (
	cacheImmutable  = "public, max-age=31536000, immutable"
	cacheRevalidate = "no-cache"
)

func newSPAHandler(buildDir string) http.Handler {
	fileServer := http.FileServer(http.Dir(buildDir))
	index := filepath.Join(buildDir, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/")
		if rel != "" && !strings.ContainsRune(rel, 0) {
			clean := filepath.Clean(rel)
			full := filepath.Join(buildDir, clean)
			if withinDir(buildDir, full) {
				//nolint:gosec // G703 - rel came from the request path, was NUL-checked and Cleaned, and full is confined to buildDir by the withinDir guard
				info, err := os.Stat(full)
				switch {
				case err == nil && !info.IsDir():
					if strings.HasPrefix(filepath.ToSlash(clean), "static/") {
						w.Header().Set("Cache-Control", cacheImmutable)
					} else {
						w.Header().Set("Cache-Control", cacheRevalidate)
					}
					r2 := r.Clone(r.Context())
					r2.URL.Path = "/" + filepath.ToSlash(clean)
					fileServer.ServeHTTP(w, r2)
					return
				case err == nil && info.IsDir():
					// Directory: fall through to the SPA shell.
				case os.IsNotExist(err):
					if filepath.Ext(clean) != "" {
						http.NotFound(w, r)
						return
					}
				default:
					http.Error(w, "internal server error", http.StatusInternalServerError)
					return
				}
			}
		}
		w.Header().Set("Cache-Control", cacheRevalidate)
		http.ServeFile(w, r, index)
	})
}

// withinDir reports whether path is base itself or lies inside base.
func withinDir(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
