package appsetup

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"strings"

	"github.com/dianlight/srat/config"
	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/homeassistant/apps"
	ha_core "github.com/dianlight/srat/homeassistant/core"
	"github.com/dianlight/srat/homeassistant/core_api"
	"github.com/dianlight/srat/homeassistant/discovery"
	"github.com/dianlight/srat/homeassistant/hardware"
	"github.com/dianlight/srat/homeassistant/host"
	"github.com/dianlight/srat/homeassistant/ingress"
	"github.com/dianlight/srat/homeassistant/mount"
	"github.com/dianlight/srat/homeassistant/resolution"
	"github.com/dianlight/srat/homeassistant/root"
	"github.com/dianlight/srat/homeassistant/websocket"
	"github.com/dianlight/srat/internal"
	"github.com/dianlight/srat/internal/commandexec"
	"github.com/dianlight/srat/service"
	servicefilesystem "github.com/dianlight/srat/service/filesystem"
	sr "github.com/dianlight/srat/service/rclone"
	"github.com/dianlight/srat/unixsamba"
	"github.com/dianlight/tlog"
	"github.com/gofri/go-github-ratelimit/v2/github_ratelimit"
	"github.com/google/go-github/v93/github"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/securityprovider"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

// NewFXLoggerOption provides the FX logger configuration.
func NewFXLoggerOption() fx.Option {
	return fx.WithLogger(func(l *slog.Logger) fxevent.Logger { // l is provided by FX
		l.Debug("Starting FX") // Use the logger FX provides for this initial message
		fxlog := &fxevent.SlogLogger{
			Logger: l.WithGroup("fx"), // Use the logger FX provides to this function for FX events
		}
		fxlog.UseLogLevel(tlog.LevelTrace)   // FX events at Trace
		fxlog.UseErrorLevel(tlog.LevelError) // FX errors at Error
		return fxlog
	})
}

// BaseAppParams holds common parameters for initializing FX application components.
type BaseAppParams struct {
	Ctx          context.Context
	CancelFn     context.CancelFunc
	StaticConfig *dto.ContextState
}

// ProvideCoreDependencies provides FX options for core services and repositories.
func ProvideCoreDependencies(params BaseAppParams) fx.Option {
	return fx.Options(
		fx.Provide(
			dbom.NewDB,
			func() *slog.Logger { return slog.Default() },
			func() (context.Context, context.CancelFunc) { return params.Ctx, params.CancelFn },
			func() *dto.ContextState { return params.StaticConfig },
			func() *dto.DiskMap { return dto.NewDiskMap() },
			func(ctx context.Context) events.EventBusInterface { return events.NewEventBus(ctx) },
			func() *github.Client {
				rateLimiter := github_ratelimit.New(nil)
				client, err := github.NewClient(
					github.WithAuthToken(config.GistToken),
					github.WithUserAgent("SRAT/"+config.Version),                // Set a custom User-Agent
					github.WithHTTPClient(&http.Client{Transport: rateLimiter}), // Use the rate limiter in the HTTP client
				)
				if err != nil {
					log.Fatalf("Failed to create GitHub client: %v", err)
				}
				return client
			},
			/*
				func() *config.DefaultConfig {
					var nconfig config.Config
					buffer, err := templates.Default_Config_content.ReadFile("default_config.json")
					if err != nil {
						log.Fatalf("Cant read default config file %#+v", err)
					}
					err = nconfig.LoadConfigBuffer(buffer) // Assign to existing err
					if err != nil {
						log.Fatalf("Cant load default config from buffer %#+v", err)
					}
					return &config.DefaultConfig{Config: nconfig}
				},
			*/
			service.NewAddonsService,
			service.NewHomeAssistantService,
			service.NewHomeAssistantComponentService,
			service.NewBroadcasterService,
			commandexec.NewCommandExecutor,
			service.NewVolumeMountManager,
			service.NewVolumeService,
			service.NewServerProcessesService,
			service.NewUpgradeService,
			service.NewDirtyDataService,
			service.NewSupervisorService,
			service.NewHaRootService,
			service.NewFilesystemService,
			func(fs service.FilesystemServiceInterface) service.MountFlagProber { return fs },
			func(fs service.FilesystemServiceInterface) service.FilesystemProber { return fs },
			service.NewShareService,
			service.NewUserService,
			service.NewHostService,
			service.NewDiskStatsService,
			service.NewNetworkStatsService,
			service.NewSmartService,
			service.NewProblemService,
			service.NewProblemHABridge,
			service.NewProtectedModeAlertService,
			service.NewRepairService,
			service.NewMDNSService,
			service.NewAddonConfigWatcherService,
			service.NewIssueReportService,
			service.NewIssueTemplateService,
			service.NewTelemetryService,
			service.NewHaWsService,
			service.NewHardwareService,
			service.NewHDIdleService,
			sr.NewRPC,
			service.NewRcloneService,
			service.NewHaDiscoveryService,
			service.NewSettingService,
			service.NewBrokerClient,
			//repository.NewPropertyRepositoryRepository,
		),
		fx.Invoke(func(service.AddonConfigWatcherServiceInterface) {}),
		fx.Invoke(func(service.ProblemHABridgeInterface) {}),
		fx.Invoke(func(service.ProtectedModeAlertServiceInterface) {}),
		fx.Invoke(func(b service.BrokerClientInterface, ctx context.Context) {
			// Ensure per-install Ed25519 keypair exists in DB (persistent client_id)
			if _, err := b.GetKeyPair(ctx); err != nil {
				slog.Error("Failed to ensure broker keypair", "error", err)
			}
		}),
		fx.Invoke(func(commandRunner commandexec.Executor) {
			servicefilesystem.SetDefaultCommandRunner(commandRunner)
			unixsamba.SetCommandRunner(commandRunner)
		}),
	)
}

// ProvideCoreDependenciesWithoutDB provides FX options for core services without database dependencies.
// This is useful for commands that truly don't need database access (e.g., version only).
func ProvideCoreDependenciesWithoutDB(params BaseAppParams) fx.Option {
	return fx.Provide(
		func() *slog.Logger { return slog.Default() },
		func() (context.Context, context.CancelFunc) { return params.Ctx, params.CancelFn },
		func() *dto.ContextState { return params.StaticConfig },
	)
}

// ProvideHAClientDependencies provides FX options for Home Assistant API clients.
func ProvideHAClientDependencies(params BaseAppParams) fx.Option {
	return fx.Provide(
		func() (*securityprovider.SecurityProviderBearerToken, error) {
			return securityprovider.NewSecurityProviderBearerToken(params.StaticConfig.SupervisorToken)
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (ingress.ClientWithResponsesInterface, error) {
			return ingress.NewClientWithResponses(params.StaticConfig.SupervisorURL, ingress.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (hardware.ClientWithResponsesInterface, error) {
			return hardware.NewClientWithResponses(params.StaticConfig.SupervisorURL, hardware.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (mount.ClientWithResponsesInterface, error) {
			return mount.NewClientWithResponses(params.StaticConfig.SupervisorURL, mount.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (host.ClientWithResponsesInterface, error) {
			return host.NewClientWithResponses(params.StaticConfig.SupervisorURL, host.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (apps.ClientWithResponsesInterface, error) {
			return apps.NewClientWithResponses(params.StaticConfig.SupervisorURL, apps.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (resolution.ClientWithResponsesInterface, error) {
			return resolution.NewClientWithResponses(params.StaticConfig.SupervisorURL, resolution.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (core_api.ClientWithResponsesInterface, error) {
			return core_api.NewClientWithResponses(params.StaticConfig.SupervisorURL, core_api.WithRequestEditorFn(bearerAuth.Intercept))
		}, func(bearerAuth *securityprovider.SecurityProviderBearerToken) (ha_core.ClientWithResponsesInterface, error) {
			return ha_core.NewClientWithResponses(params.StaticConfig.SupervisorURL, ha_core.WithRequestEditorFn(bearerAuth.Intercept))
		}, func(bearerAuth *securityprovider.SecurityProviderBearerToken) (root.ClientWithResponsesInterface, error) {
			return root.NewClientWithResponses(params.StaticConfig.SupervisorURL, root.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (discovery.ClientWithResponsesInterface, error) {
			return discovery.NewClientWithResponses(params.StaticConfig.SupervisorURL, discovery.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (websocket.ClientInterface, error) {
			return websocket.NewClient(strings.Replace(params.StaticConfig.SupervisorURL, "http", "ws", 1), params.StaticConfig.SupervisorToken), nil
		},
	)
}

// ProvideHAClientDependenciesWithoutWebSocket provides FX options for Home Assistant API clients excluding the websocket client.
func ProvideHAClientDependenciesWithoutWebSocket(params BaseAppParams) fx.Option {
	return fx.Provide(
		func() (*securityprovider.SecurityProviderBearerToken, error) {
			return securityprovider.NewSecurityProviderBearerToken(params.StaticConfig.SupervisorToken)
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (ingress.ClientWithResponsesInterface, error) {
			return ingress.NewClientWithResponses(params.StaticConfig.SupervisorURL, ingress.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (hardware.ClientWithResponsesInterface, error) {
			return hardware.NewClientWithResponses(params.StaticConfig.SupervisorURL, hardware.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (mount.ClientWithResponsesInterface, error) {
			return mount.NewClientWithResponses(params.StaticConfig.SupervisorURL, mount.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (host.ClientWithResponsesInterface, error) {
			return host.NewClientWithResponses(params.StaticConfig.SupervisorURL, host.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (apps.ClientWithResponsesInterface, error) {
			return apps.NewClientWithResponses(params.StaticConfig.SupervisorURL, apps.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (resolution.ClientWithResponsesInterface, error) {
			return resolution.NewClientWithResponses(params.StaticConfig.SupervisorURL, resolution.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (core_api.ClientWithResponsesInterface, error) {
			return core_api.NewClientWithResponses(params.StaticConfig.SupervisorURL, core_api.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (ha_core.ClientWithResponsesInterface, error) {
			return ha_core.NewClientWithResponses(params.StaticConfig.SupervisorURL, ha_core.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (root.ClientWithResponsesInterface, error) {
			return root.NewClientWithResponses(params.StaticConfig.SupervisorURL, root.WithRequestEditorFn(bearerAuth.Intercept))
		},
		func(bearerAuth *securityprovider.SecurityProviderBearerToken) (discovery.ClientWithResponsesInterface, error) {
			return discovery.NewClientWithResponses(params.StaticConfig.SupervisorURL, discovery.WithRequestEditorFn(bearerAuth.Intercept))
		},
		// Note: websocket client is intentionally excluded
	)
}

// ProvideFrontendOption provides the FX option for the static frontend file system.
func ProvideFrontendOption() fx.Option {
	return fx.Provide(internal.GetFrontend)
}

// ProvideCyclicDependencyWorkaroundOption provides the FX option for the ShareService/VolumeService cyclic dependency.
func ProvideCyclicDependencyWorkaroundOption() fx.Option {
	return fx.Invoke(func() {
		//	s.SetSupervisorService(sup)
	})
}
