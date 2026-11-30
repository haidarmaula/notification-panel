// Command server serves scoped business APIs and global staff administration.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"hello/internal/config"
	"hello/internal/database/repository"
	"hello/internal/database/sqlc"
	"hello/internal/features/applications"
	"hello/internal/features/auth"
	"hello/internal/features/profile"
	"hello/internal/features/staff"
	"hello/internal/installation"
	"hello/internal/middleware"
	"hello/internal/observability"
	"hello/internal/onboarding"
	"hello/internal/provisioning"
	"hello/internal/runloop"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	startupTimeout = 15 * time.Second
	shutdownGrace  = 10 * time.Second
	shutdownForce  = 5 * time.Second
)

func main() { os.Exit(run()) }

func run() int {
	signal.Ignore(syscall.SIGPIPE)
	restore, err := runloop.PrepareCommandOutputs()
	if err != nil {
		return 1
	}
	defer restore()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// The returned function unregisters the interrupt at exit; the interrupt
	// itself fires when ctx is cancelled, unblocking pipe writes.
	defer runloop.InterruptOutputOnCancel(ctx, os.Stdout, os.Stderr)()
	cfg, err := config.ServerForCommand(os.Args[1:])
	if err != nil {
		log.Print("invalid server configuration")
		return 1
	}
	if err := runServer(ctx, cfg); err != nil {
		log.Print(err)
		return 1
	}
	return 0
}

// runServer starts the server and blocks until shutdown. The named err
// result lets the deferred pool close distinguish errHandlersBusy, where
// uncooperative handlers still own the pool and the OS must reclaim it.
func runServer(ctx context.Context, cfg *config.ServerConfig) (err error) {
	db, err := openDatabase(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			// Shutdown requested during startup is a clean exit, not a failure.
			return nil
		}
		return err
	}
	defer func() {
		// An uncooperative handler still owns its dependencies. The process
		// exits nonzero and the OS reclaims them on this last-resort path.
		if !errors.Is(err, errHandlersBusy) {
			db.Close()
		}
	}()
	queries := sqlc.New(db)

	onboardingService, closeStager, err := buildOnboardingService(cfg, queries, db)
	if err != nil {
		return err
	}
	if closeStager != nil {
		// The provisioner client must outlive startup: onboarding operations
		// use it until server shutdown.
		defer closeStager()
	}

	mux := serverRoutes(queries, db, cfg, onboardingService)

	mobileHash, err := registerMobileRoutes(cfg, mux, queries, db)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		// Shutdown requested mid-startup is a clean exit.
		return nil
	}

	state := observability.New()
	output := observability.BoundedOutput(os.Stderr, state.Dropped)
	logger := slog.New(slog.NewJSONHandler(output, nil)).With("component", "server")
	return state.Run(ctx, cfg.Monitoring, db, logger, func(ctx context.Context) error {
		cors := middleware.NewCORSMiddleware(cfg.CORSAllowedOrigins)
		var handler http.Handler = cors(mux.ServeHTTP)
		var listener net.Listener
		var listenErr error
		if cfg.Gateway != nil {
			listener, listenErr = cfg.Gateway.Listener.Listen(ctx)
			// The gateway needs the mux for route-specific limits and wraps the
			// CORS handler for everything else.
			handler = cfg.Gateway.ProtectHandler(mux, handler)
		} else {
			var lc net.ListenConfig
			listener, listenErr = lc.Listen(ctx, "tcp", cfg.ListenAddress)
		}
		if listenErr != nil {
			return errors.New("server listener startup failed")
		}
		logger.InfoContext(ctx, "public API listener started")

		serve := func(ctx context.Context) error {
			observed := observability.Access(handler, state.Observe)
			return serveHTTP(ctx, listener, observed, state.TransportLog(), shutdownGrace, shutdownForce)
		}
		digest, ok := cfg.RuntimePolicyHash(mobileHash)
		if !ok {
			// No mobile policy is configured, so there is no runtime lease to renew.
			return serve(ctx)
		}
		heartbeat, hbErr := onboarding.SharedRuntimeHeartbeat(ctx, db, logger, "SERVER", digest)
		if hbErr != nil {
			_ = listener.Close()
			return errors.New("server runtime lease startup failed")
		}
		if heartbeat == nil {
			// This database identity lacks the lease grant; serve without renewal.
			return serve(ctx)
		}
		return runloop.RunGroup(ctx, serve, heartbeat)
	})
}

// openDatabase bounds pool startup by startupTimeout.
func openDatabase(ctx context.Context, cfg *config.ServerConfig) (*pgxpool.Pool, error) {
	startup, stopStartup := context.WithTimeout(ctx, startupTimeout)
	defer stopStartup()
	db, err := cfg.OpenDatabase(startup)
	if err != nil {
		return nil, errors.New("server database startup failed")
	}
	return db, nil
}

// buildOnboardingService wires the protected provisioner client and the
// onboarding service. The returned cleanup closes that client at server
// shutdown; both are nil when onboarding is off.
func buildOnboardingService(cfg *config.ServerConfig, queries *sqlc.Queries, db *pgxpool.Pool) (*applications.OnboardingService, func(), error) {
	if cfg.Onboarding == nil {
		return nil, nil, nil
	}
	tlsConfig, err := cfg.Onboarding.TLSConfig()
	if err != nil {
		return nil, nil, errors.New("invalid onboarding configuration")
	}
	stager, err := provisioning.NewClient(cfg.Onboarding.ProvisionerURL, tlsConfig)
	if err != nil {
		return nil, nil, errors.New("invalid onboarding provisioner configuration")
	}
	service, err := applications.NewOnboardingService(queries, db, applications.OnboardingSettings{
		FingerprintKey:        cfg.Onboarding.FingerprintKey,
		FingerprintKeyVersion: cfg.Onboarding.FingerprintKeyVersion,
		Profiles:              onboardingProfiles(cfg.Onboarding.Profiles),
		Stager:                stager,
	})
	if err != nil {
		// The caller never receives cleanup on this path, so close here.
		stager.Close()
		return nil, nil, errors.New("invalid onboarding setup configuration")
	}
	return service, stager.Close, nil
}

// onboardingProfiles translates configured enrollment profiles into domain
// settings, copying identifier slices so config stays immutable.
func onboardingProfiles(configured []onboarding.ProfilePolicy) []applications.OnboardingProfile {
	profiles := make([]applications.OnboardingProfile, 0, len(configured))
	for _, profile := range configured {
		mapped := applications.OnboardingProfile{
			Profile: onboarding.Profile{
				ID:        profile.ID,
				Name:      profile.Name,
				Platforms: []onboarding.Platform{}, // non-nil: the wire shape is [] not null
			},
			ApplicationIdentifiers: map[onboarding.Platform][]string{},
			StagingAppID:           profile.StagingAppID,
			StagingProject:         profile.StagingProject,
		}
		for _, platform := range profile.Platforms {
			mapped.Profile.Platforms = append(mapped.Profile.Platforms, platform.Platform)
			mapped.ApplicationIdentifiers[platform.Platform] = append([]string(nil), platform.ApplicationIdentifiers...)
		}
		profiles = append(profiles, mapped)
	}
	return profiles
}

// registerMobileRoutes loads and hashes the mobile policy for the runtime
// lease, then mounts the mobile routes. A zero hash means no policy file.
func registerMobileRoutes(cfg *config.ServerConfig, mux *http.ServeMux, queries *sqlc.Queries, db *pgxpool.Pool) ([32]byte, error) {
	var mobileHash [32]byte
	file, err := cfg.MobilePolicy()
	if err != nil {
		return mobileHash, errors.New("cannot open mobile policy file")
	}
	if file == nil {
		return mobileHash, nil
	}
	hash := sha256.New()
	runtime, loadErr := installation.LoadRuntime(io.TeeReader(file, hash), queries, db)
	closeErr := file.Close()
	if loadErr != nil || closeErr != nil {
		return mobileHash, errors.New("invalid mobile policy configuration")
	}
	copy(mobileHash[:], hash.Sum(nil))
	applications.RegisterMobileLifecycle(mux, runtime)
	if err := applications.RegisterMobileReceipts(mux, runtime, db); err != nil {
		return mobileHash, errors.New("invalid mobile receipt configuration")
	}
	return mobileHash, nil
}

// serverRoutes mounts the staff and application modules behind their guards.
// onboardingService is nil when onboarding is not configured.
func serverRoutes(queries *sqlc.Queries, db applications.Transactor, cfg *config.ServerConfig, onboardingService *applications.OnboardingService) *http.ServeMux {
	tokenManager := cfg.StaffTokens()
	apiKeyMW := middleware.NewAPIKeyMiddleware(cfg.APIKey)
	jwtMW := middleware.NewJWTMiddleware(tokenManager, repository.NewStaffUserRepository(queries))
	auditMW := middleware.NewAuditMiddleware()
	if cfg.Gateway != nil {
		auditMW = &middleware.AuditMiddleware{VerifiedClientIP: cfg.Gateway.ClientIP}
	}

	mux := http.NewServeMux()
	auth.NewAuthModule(queries, tokenManager, apiKeyMW.Use).RegisterRoutes(mux)
	applications.NewModule(queries, db, apiKeyMW.Use, jwtMW.Use, auditMW.Use).RegisterRoutes(mux)
	staff.NewStaffModule(queries, db, apiKeyMW.Use, jwtMW.Use, auditMW.Use).RegisterRoutes(mux)
	profile.NewProfileModule(queries, db, apiKeyMW.Use, jwtMW.Use).RegisterRoutes(mux)
	if onboardingService != nil {
		applications.RegisterOnboardingSetup(mux, queries, onboardingService, apiKeyMW.Use, jwtMW.Use, auditMW.Use)
	}
	return mux
}
