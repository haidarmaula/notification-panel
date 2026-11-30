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

// runServer starts the server in order: database, onboarding dependencies,
// routes, mobile policy, then the observed public listener. Each step owns
// its own sanitized failure message.
func runServer(ctx context.Context, cfg *config.ServerConfig) (err error) {
	db, err := openDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	if db == nil {
		return nil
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
		defer closeStager()
	}

	mux := serverRoutes(queries, db, cfg, onboardingService)

	mobileHash, err := registerMobileRoutes(cfg, mux, queries, db)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	return serveWithObservability(ctx, cfg, db, mux, mobileHash)
}

// openDatabase opens the pool under a bounded startup timeout. Cancellation
// during startup is a clean exit (nil, nil), not a failure.
func openDatabase(ctx context.Context, cfg *config.ServerConfig) (*pgxpool.Pool, error) {
	startup, stopStartup := context.WithTimeout(ctx, 15*time.Second)
	defer stopStartup()
	db, err := cfg.OpenDatabase(startup)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil
		}
		return nil, errors.New("server database startup failed")
	}
	return db, nil
}

// buildOnboardingService wires the protected onboarding dependencies when
// configured. The returned cleanup closes the provisioner client at server
// shutdown and is nil when onboarding is disabled.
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
	profiles := make([]applications.OnboardingProfile, 0, len(cfg.Onboarding.Profiles))
	for _, profile := range cfg.Onboarding.Profiles {
		mapped := applications.OnboardingProfile{
			Profile: onboarding.Profile{
				ID:        profile.ID,
				Name:      profile.Name,
				Platforms: []onboarding.Platform{},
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
	service, err := applications.NewOnboardingService(queries, db, applications.OnboardingSettings{
		FingerprintKey:        cfg.Onboarding.FingerprintKey,
		FingerprintKeyVersion: cfg.Onboarding.FingerprintKeyVersion,
		Profiles:              profiles,
		Stager:                stager,
	})
	if err != nil {
		stager.Close()
		return nil, nil, errors.New("invalid onboarding setup configuration")
	}
	return service, stager.Close, nil
}

// registerMobileRoutes loads the mobile policy, hashes it for the runtime
// lease and mounts the mobile lifecycle and receipt routes. A zero hash
// means no mobile policy is configured.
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
	copy(mobileHash[:], hash.Sum(nil))
	closeErr := file.Close()
	if loadErr != nil || closeErr != nil {
		return mobileHash, errors.New("invalid mobile policy configuration")
	}
	applications.RegisterMobileLifecycle(mux, runtime)
	if err := applications.RegisterMobileReceipts(mux, runtime, db); err != nil {
		return mobileHash, errors.New("invalid mobile receipt configuration")
	}
	return mobileHash, nil
}

// serveWithObservability runs the public API under the monitoring lifecycle.
func serveWithObservability(ctx context.Context, cfg *config.ServerConfig, db *pgxpool.Pool, mux *http.ServeMux, mobileHash [32]byte) error {
	state := observability.New()
	output := observability.BoundedOutput(os.Stderr, state.Dropped)
	logger := slog.New(slog.NewJSONHandler(output, nil)).With("component", "server")
	return state.Run(ctx, cfg.Monitoring, db, logger, func(ctx context.Context) error {
		return servePublicAPI(ctx, cfg, db, mux, state, logger, mobileHash)
	})
}

// servePublicAPI binds the listener, then serves it alone or alongside the
// runtime lease heartbeat when a mobile policy digest is configured.
func servePublicAPI(ctx context.Context, cfg *config.ServerConfig, db *pgxpool.Pool, mux *http.ServeMux, state *observability.State, logger *slog.Logger, mobileHash [32]byte) error {
	listener, handler, err := startPublicListener(ctx, cfg, mux)
	if err != nil {
		return err
	}
	logger.InfoContext(ctx, "public API listener started")
	serve := func(ctx context.Context) error {
		return serveHTTP(ctx, listener,
			observability.Access(handler, state.Observe),
			state.TransportLog(),
			10*time.Second, 5*time.Second)
	}
	digest, ok := cfg.RuntimePolicyHash(mobileHash)
	if !ok {
		return serve(ctx)
	}
	heartbeat, err := onboarding.SharedRuntimeHeartbeat(ctx, db, logger, "SERVER", digest)
	if err != nil {
		_ = listener.Close()
		return errors.New("server runtime lease startup failed")
	}
	if heartbeat == nil {
		return serve(ctx)
	}
	return runloop.RunGroup(ctx, serve, heartbeat)
}

// startPublicListener binds the public listener and wraps the mux with CORS
// and, when deployed, the authenticated gateway.
func startPublicListener(ctx context.Context, cfg *config.ServerConfig, mux *http.ServeMux) (net.Listener, http.Handler, error) {
	var handler http.Handler = http.HandlerFunc(middleware.NewCORSMiddleware(cfg.CORSAllowedOrigins)(mux.ServeHTTP))
	var listener net.Listener
	var err error
	if cfg.Gateway != nil {
		listener, err = cfg.Gateway.Listener.Listen(ctx)
		handler = cfg.Gateway.ProtectHandler(mux, handler)
	} else {
		var lc net.ListenConfig
		listener, err = lc.Listen(ctx, "tcp", cfg.ListenAddress)
	}
	if err != nil {
		return nil, nil, errors.New("server listener startup failed")
	}
	return listener, handler, nil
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
