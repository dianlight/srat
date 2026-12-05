// Test that TimeMachineSupport=supported renders correct fruit section in the config
package service_test

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/Masterminds/semver/v3"
	"github.com/dianlight/srat/converter"
	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/homeassistant/mount"
	"github.com/dianlight/srat/internal/commandexec"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/dianlight/srat/internal/osutil"
	service "github.com/dianlight/srat/service"
	"github.com/dianlight/srat/unixsamba"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"
)

type ServerProcessServiceSuite struct {
	suite.Suite
	serverService   service.ServerServiceInterface
	share_service   service.ShareServiceInterface
	setting_service service.SettingServiceInterface
	user_service    service.UserServiceInterface
	ctx             context.Context
	cancel          context.CancelFunc
	app             *fxtest.App
	db              *gorm.DB
	state           *dto.ContextState
}

func TestSambaServiceSuite(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("requires /etc/samba directory (HA addon environment)")
	}
	suite.Run(t, new(ServerProcessServiceSuite))
}

func (suite *ServerProcessServiceSuite) SetupTest() {
	data, err := os.ReadFile("../../test/data/mount_info.txt")
	if err != nil {
		log.Fatal(err)
	}
	osutil.MockMountInfo(string(data))

	fs := fstest.MapFS{
		"homeassistant": {
			Mode: os.ModeDir,
		},
		"media": {
			Mode: os.ModeDir,
		},
		"backup": {
			Mode: os.ModeDir,
		},
		"share": {
			Mode: os.ModeDir,
		},
		"addons": {
			Mode: os.ModeDir,
		},
		"addon_configs": {
			Mode: os.ModeDir,
		},
		"mnt/EFI": {
			Mode: os.ModeDir,
		},
		"mnt/LIBRARY": {
			Mode: os.ModeDir,
		},
		"mnt/Updater": {
			Mode: os.ModeDir,
		},
		"hello.txt": {
			Data: []byte("hello, world"),
		},
	}
	converter.MockFuncOsStat(fs.Stat)

	// Mock network interfaces for IP resolution
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "wlan0" || name == "end0" || name == "lo" || name == "hassio" {
			return &net.Interface{Name: name}, nil
		}
		return nil, fmt.Errorf("interface not found: %s", name)
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		switch iface.Name {
		case "lo":
			ipNet := &net.IPNet{
				IP:   net.IPv4(127, 0, 0, 1),
				Mask: net.CIDRMask(8, 32),
			}
			return []net.Addr{ipNet}, nil
		case "wlan0":
			ipNet := &net.IPNet{
				IP:   net.IPv4(192, 168, 1, 10),
				Mask: net.CIDRMask(24, 32),
			}
			return []net.Addr{ipNet}, nil
		case "end0":
			ipNet := &net.IPNet{
				IP:   net.IPv4(10, 0, 0, 5),
				Mask: net.CIDRMask(24, 32),
			}
			return []net.Addr{ipNet}, nil
		case "hassio":
			ipNet := &net.IPNet{
				IP:   net.IPv4(172, 30, 32, 1),
				Mask: net.CIDRMask(24, 32),
			}
			return []net.Addr{ipNet}, nil
		default:
			return nil, fmt.Errorf("no addresses for interface %s", iface.Name)
		}
	})

	//os.Setenv("HOSTNAME", "test-host")

	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.WithValue(context.Background(), ctxkeys.WaitGroup, &sync.WaitGroup{}))
			},
			func() *dto.ContextState {
				sharedResources := dto.ContextState{
					DockerInterface: "hassio",
					DockerNet:       "172.30.32.0/23"}
				var err error
				sharedResources.Template, err = os.ReadFile("../templates/smb.gtpl")
				if err != nil {
					suite.T().Errorf("Cant read template file %s", err)
				}
				sharedResources.DatabasePath = "file::memory:?cache=shared&_pragma=foreign_keys(1)"
				sharedResources.DisableIPv6 = false
				// ProtectedMode skips privileged OnStart operations (e.g. mkdir /etc/samba)
				// that require root. Tests run as non-root in WSL/CI.
				sharedResources.ProtectedMode = true
				return &sharedResources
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
			dbom.NewDB,
			service.NewServerProcessesService,
			service.NewFilesystemService,
			func(fs service.FilesystemServiceInterface) service.MountFlagProber { return fs },
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.UserServiceInterface],
			mock.Mock[service.BroadcasterServiceInterface],
			mock.Mock[commandexec.Executor],
			mock.Mock[service.DirtyDataServiceInterface],
			//mock.Mock[service.SupervisorServiceInterface],
			//mock.Mock[repository.ExportedShareRepositoryInterface],
			//mock.Mock[repository.PropertyRepositoryInterface],
			//mock.Mock[repository.SambaUserRepositoryInterface],
			//mock.Mock[repository.MountPointPathRepositoryInterface],
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.HaWsServiceInterface],
			mock.Mock[service.HDIdleServiceInterface],
			mock.Mock[service.SettingServiceInterface],
			mock.Mock[events.EventBusInterface],
			mock.Mock[service.HostServiceInterface],
		),
		fx.Populate(&suite.serverService),
		fx.Populate(&suite.setting_service),
		fx.Populate(&suite.share_service),
		fx.Populate(&suite.user_service),
		//fx.Populate(&suite.samba_user_repo),
		//fx.Populate(&suite.shareRepo),
		fx.Populate(&suite.ctx),
		fx.Populate(&suite.cancel),
		fx.Populate(&suite.db),
		fx.Populate(&suite.state),
	)
	/*
		mock.When(suite.samba_user_repo.All()).ThenReturn(dbom.SambaUsers{
			{
				Username: "dianlight",
				IsAdmin:  true,
			},
			{
				Username: "testuser",
				IsAdmin:  false,
			},
			{
				Username: "homeassistant",
				IsAdmin:  false,
			},
		}, nil)
	*/
	suite.app.RequireStart()
}

func (suite *ServerProcessServiceSuite) TearDownTest() {
	suite.cancel()
	suite.ctx.Value(ctxkeys.WaitGroup).(*sync.WaitGroup).Wait()
	suite.app.RequireStop()
}

func (suite *ServerProcessServiceSuite) SetupSubTest() {
	// Just a sanity check to ensure that the test setup is working and mocks are properly injected
	suite.SetupTest()
	suite.setupSharesMocks()
}

func (suite *ServerProcessServiceSuite) TearDownSubTest() {
	suite.TearDownTest()
}

// Helper function to setup common test data
func (suite *ServerProcessServiceSuite) setupCommonMocks() {
	suite.setupSettingsMocks()
	suite.setupSharesMocks()
}

func (suite *ServerProcessServiceSuite) setupSettingsMocks() {
	mock.When(suite.setting_service.Load()).ThenReturn(&dto.Settings{
		Hostname:          "test-host",
		Workgroup:         "WORKGROUP",
		AllowHost:         []string{"10.0.0.0/8", "100.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7"},
		Interfaces:        []string{"wlan0", "end0"},
		BindAllInterfaces: false,
		CompatibilityMode: false,
		LocalMaster:       new(true),
		HAUseNFS:          new(true),
		AllowGuest:        new(false),
	}, nil)
}
func (suite *ServerProcessServiceSuite) setupSharesMocks() {
	mock.When(suite.share_service.ListShares()).ThenReturn([]dto.SharedResource{
		{
			Name: "CONFIG",
			//MountPointDataPath: "/homeassistant",
			MountPointData: &dto.MountPointData{
				Path: "homeassistant",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
				},
			},
			VetoFiles: []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "MEDIA",
			//MountPointDataPath: "/media",
			MountPointData: &dto.MountPointData{
				Path: "media",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
					IsAdmin:  true,
				},
			},
			VetoFiles: []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "BACKUP",
			//MountPointDataPath: "/backup",
			MountPointData: &dto.MountPointData{
				Path: "backup",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
				},
			},
			VetoFiles: []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "SHARE",
			//MountPointDataPath: "/share",
			MountPointData: &dto.MountPointData{
				Path: "share",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
					IsAdmin:  true,
				},
			},
			VetoFiles: []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "ADDONS",
			//MountPointDataPath: "/addons",
			MountPointData: &dto.MountPointData{
				Path: "addons",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
					IsAdmin:  true,
				},
			},
			VetoFiles: []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "ADDON_CONFIGS",
			//MountPointDataPath: "/addon_configs",
			MountPointData: &dto.MountPointData{
				Path: "addon_configs",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
					IsAdmin:  true,
				},
			},
			VetoFiles: []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "EFI",
			//MountPointDataPath: "/mnt/EFI",
			MountPointData: &dto.MountPointData{
				Path: "mnt/EFI",
			},
			Users: []dto.User{
				{
					Username: "testuser",
					IsAdmin:  false,
				},
			},
			RoUsers: []dto.User{
				{
					Username: "dianlight",
					IsAdmin:  true,
				},
			},
			VetoFiles: []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "LIBRARY",
			//MountPointDataPath: "/mnt/LIBRARY",
			MountPointData: &dto.MountPointData{
				Path: "mnt/LIBRARY",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
					IsAdmin:  true,
				},
			},
			TimeMachine: new(true),
			VetoFiles:   []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
		{
			Name: "UPDATER",
			//MountPointDataPath: "/mnt/Updater",
			MountPointData: &dto.MountPointData{
				Path: "mnt/Updater",
			},
			Users: []dto.User{
				{
					Username: "dianlight",
					IsAdmin:  true,
				},
			},
			RecycleBin: new(true),
			VetoFiles:  []string{"._*", ".DS_Store", "Thumbs.db", "icon?", ".Trashes"},
		},
	}, nil)
}

// Helper function to compare generated config against expected template
func (suite *ServerProcessServiceSuite) compareConfigSections(generatedConfig *[]byte, testName string, expectedSections map[string]string) {
	dmp := diffmatchpatch.New()
	var re = regexp.MustCompile(`(?m)^\[([^[]+)\]\n(?:^[^[].*\n+)+`)

	var result = make(map[string]string)
	for _, match := range re.FindAllStringSubmatch(string(*generatedConfig), -1) {
		result[match[1]] = strings.TrimSpace(match[0])
	}

	suite.Len(result, len(expectedSections), "Test: %s - Expected %d sections, got %d", testName, len(expectedSections), len(result))

	for sectionName, expectedSection := range expectedSections {
		actualSection, ok := result[sectionName]
		suite.True(ok, "Test: %s - Section [%s] missing from generated config", testName, sectionName)
		if !ok {
			continue
		}

		var elines = strings.Split(strings.TrimSpace(expectedSection), "\n")
		var lines = strings.Split(strings.TrimSpace(actualSection), "\n")

		filterComments := func(inputLines []string) []string {
			var filtered []string
			for _, line := range inputLines {
				trimmedLine := strings.TrimSpace(line)
				if trimmedLine != "" && !strings.HasPrefix(trimmedLine, "#") {
					filtered = append(filtered, trimmedLine)
				}
			}
			return filtered
		}

		filteredExpectedLines := filterComments(elines)
		filteredActualLines := filterComments(lines)

		filteredExpectedString := strings.Join(filteredExpectedLines, "\n")
		filteredActualString := strings.Join(filteredActualLines, "\n")

		rawDiffs := dmp.DiffMain(filteredExpectedString, filteredActualString, false)

		var foundDifference bool
		if len(rawDiffs) > 0 {
			for _, d := range rawDiffs {
				if d.Type == diffmatchpatch.DiffInsert || d.Type == diffmatchpatch.DiffDelete {
					foundDifference = true
					break
				}
			}
		}

		if foundDifference {
			semanticDiffs := dmp.DiffCleanupSemantic(rawDiffs)
			var diffEvidenceBuilder strings.Builder
			for _, d := range semanticDiffs {
				scanner := bufio.NewScanner(strings.NewReader(d.Text))
				for scanner.Scan() {
					line := scanner.Text()
					switch d.Type {
					case diffmatchpatch.DiffDelete:
						fmt.Fprintf(&diffEvidenceBuilder, "- %s\n", line)
					case diffmatchpatch.DiffInsert:
						fmt.Fprintf(&diffEvidenceBuilder, "+ %s\n", line)
					case diffmatchpatch.DiffEqual:
						fmt.Fprintf(&diffEvidenceBuilder, "  %s\n", line)
					}
				}
			}
			suite.T().Errorf("Test: %s - Config mismatch for section [%s]:\n%s", testName, sectionName, diffEvidenceBuilder.String())
		}
	}
}

// readTargetConfVariant reads the smb.conf file for a given variant (currently only default is used)
func readTargetConfVariant(variants []string, version semver.Version) ([]byte, error) {
	// For now, ignore variant and always read the default test config
	bytes, err := os.ReadFile("../../test/data/smb.conf")

	// Generate automatic version tag in the form >(version) or <(version) based on the version parameter
	// The version in the tag are only mayor and minor, patch is ignored for simplicity since we only have major version boundaries in the config template
	// If version is 4.22.0, the tag will be >4.22 and generate all tag  for older  versions
	baseVersion := semver.New(4, 21, 0, "", "")
	var versionTags []string
	for v := *baseVersion; v.Major() <= version.Major(); v = v.IncMajor() {
		for ; v.Minor() <= version.Minor(); v = v.IncMinor() {
			versionTags = append(versionTags, fmt.Sprintf(">%d.%d", v.Major(), v.Minor()))
		}
	}

	variants = append(variants, versionTags...)

	// Read all bytes line by line and filter out all line non conatining the variant.
	// The variant lines are in the form !<tag>,<tag2>,.. <content>
	var filteredLines []string
	scanner := bufio.NewScanner(strings.NewReader(string(bytes)))
	for scanner.Scan() {
		line := scanner.Text()
		trimmedLine := strings.TrimSpace(line)
		if len(trimmedLine) == 0 {
			filteredLines = append(filteredLines, line)
			continue
		}
		prefix := trimmedLine[0:1]
		if prefix == "|" || prefix == "&" || prefix == "!" {
			parts := strings.SplitN(trimmedLine[1:], " ", 2)
			if len(parts) == 2 {
				tags := strings.Split(parts[0], ",")
				switch prefix {
				case "|":
					// OR - include line if any tag matches
					for _, tag := range tags {
						if slices.Contains(variants, tag) {
							filteredLines = append(filteredLines, parts[1])
							break
						}
					}
				case "&":
					// AND - include line if all tags match (for simplicity, we will treat it as OR since we don't have complex combinations in the test config)
					mtc := 0
					for _, tag := range tags {
						if slices.Contains(variants, tag) {
							mtc++
						}
					}
					if mtc == len(tags) {
						filteredLines = append(filteredLines, parts[1])
					}
				case "!":
					// NOT - include line if one of the tags match
					mtc := 0
					for _, tag := range tags {
						if slices.Contains(variants, tag) {
							mtc++
						}
					}
					if mtc == 0 {
						filteredLines = append(filteredLines, parts[1])
					}
				default:
					// Invalid prefix, treat as normal line
					filteredLines = append(filteredLines, line)
				}
			} else {
				// If line starts with |,! or & but doesn't have a space, treat it as normal line (could be a comment or malformed line)
				filteredLines = append(filteredLines, line)
			}
		} else {
			filteredLines = append(filteredLines, line)
		}
	}
	filteredContent := strings.Join(filteredLines, "\n")

	// srat#1724: on Samba 4.23+ compatibility mode re-enables the nbt transport,
	// so the expected `server smb transports = tcp` line becomes `tcp, nbt`.
	// (The fixture metalanguage cannot express "version AND NOT variant", hence
	// the rewrite here instead of a second fixture line. No-op below 4.23 where
	// the transports line is absent, and QUIC is never enabled in this matrix.)
	if slices.Contains(variants, "cmp_mode") {
		filteredContent = strings.ReplaceAll(filteredContent, "server smb transports = tcp", "server smb transports = tcp, nbt")
	}

	return []byte(filteredContent), err
}

func (suite *ServerProcessServiceSuite) TestCreateConfigStream_AllVersionAndMode() {
	version := []semver.Version{
		*semver.New(4, 21, 0, "", ""),
		*semver.New(4, 22, 0, "", ""),
		*semver.New(4, 23, 0, "", ""),
		*semver.New(4, 24, 0, "", ""),
	}

	variants := [][]string{
		{},
		{"ipv4"},
		{"cmp_mode"},
		{"ipv4", "cmp_mode"},
		{"mch"},
		{"ipv4", "mch"},
		{"cmp_mode", "mch"},
		{"ipv4", "cmp_mode", "mch"},
		{"guest"},
		{"ipv4", "guest"},
		{"cmp_mode", "guest"},
		{"ipv4", "cmp_mode", "guest"},
		{"mch", "guest"},
		{"ipv4", "mch", "guest"},
		{"cmp_mode", "mch", "guest"},
		{"ipv4", "cmp_mode", "mch", "guest"},
		{"nomaster"},
		{"ipv4", "nomaster"},
		{"cmp_mode", "nomaster"},
		{"ipv4", "cmp_mode", "nomaster"},
		{"mch", "nomaster"},
		{"ipv4", "mch", "nomaster"},
		{"cmp_mode", "mch", "nomaster"},
		{"ipv4", "cmp_mode", "mch", "nomaster"},
		//{"ball"},
	}

	for _, v := range version {
		for _, variant := range variants {
			suite.Run(fmt.Sprintf("SambaVersion_%s_Variant_%v", v.String(), variant), func() {
				defer unixsamba.MockSambaVersion(v.String())()
				//suite.setupCommonMocks()
				//suite.T().Logf("Compatibility mode: %v, Multi-channel: %v, Disable IPv6: %v", slices.Contains(variant, "cmp_mode"), slices.Contains(variant, "mch"), slices.Contains(variant, "ipv4"))
				mock.When(suite.setting_service.Load()).ThenReturn(&dto.Settings{
					Hostname:          "test-host",
					Workgroup:         "WORKGROUP",
					AllowHost:         []string{"10.0.0.0/8", "100.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7"},
					Interfaces:        []string{"wlan0", "end0"},
					BindAllInterfaces: false,
					CompatibilityMode: slices.Contains(variant, "cmp_mode"),
					MultiChannel:      slices.Contains(variant, "mch"),
					LocalMaster:       new(!slices.Contains(variant, "nomaster")),
					HAUseNFS:          new(true),
					AllowGuest:        new(slices.Contains(variant, "guest")),
				}, nil)
				targetServerService := suite.serverService
				targetState := *suite.state
				if slices.Contains(variant, "ipv4") {
					targetState.DisableIPv6 = true
				}
				targetServerService.SetState(&targetState)

				settings, _ := suite.setting_service.Load()
				suite.T().Logf("Actual settings for test: variant=%#v, settings=%#v", variant, settings)

				stream, errE := suite.serverService.CreateSambaConfigStream()
				suite.Require().NoError(errE)
				suite.NotNil(stream)

				fsbyte, err := readTargetConfVariant(variant, v)
				suite.Require().NoError(err)

				var re = regexp.MustCompile(`(?m)^\[([^[]+)\]\n(?:^[^[].*\n+)+`)

				var expected = make(map[string]string)
				for _, match := range re.FindAllStringSubmatch(string(fsbyte), -1) {
					expected[match[1]] = strings.TrimSpace(match[0])
				}

				suite.compareConfigSections(stream, fmt.Sprintf("SambaVersion_%s", v.String()), expected)
			})
		}
	}
}

// Base test with Samba 4.23 (latest modern version)
func (suite *ServerProcessServiceSuite) TestCreateConfigStream() {
	defer unixsamba.MockSambaVersion("4.23.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	fsbyte, err := readTargetConfVariant(nil, *semver.New(4, 23, 0, "", ""))
	suite.Require().NoError(err)

	var re = regexp.MustCompile(`(?m)^\[([^[]+)\]\n(?:^[^[].*\n+)+`)

	var expected = make(map[string]string)
	for _, match := range re.FindAllStringSubmatch(string(fsbyte), -1) {
		expected[match[1]] = strings.TrimSpace(match[0])
	}

	suite.compareConfigSections(stream, "Samba4.23", expected)
}

// Base test with Samba 4.23 (latest modern version)
func (suite *ServerProcessServiceSuite) TestCreateConfigStreamIPv4() {
	defer unixsamba.MockSambaVersion("4.23.0")()
	suite.setupCommonMocks()

	targetServerService := suite.serverService
	targetState := *suite.state
	targetState.DisableIPv6 = true
	targetServerService.SetState(&targetState)

	stream, errE := targetServerService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	fsbyte, err := readTargetConfVariant([]string{"ipv4"}, *semver.New(4, 23, 0, "", ""))
	suite.Require().NoError(err)

	var re = regexp.MustCompile(`(?m)^\[([^[]+)\]\n(?:^[^[].*\n+)+`)

	var expected = make(map[string]string)
	for _, match := range re.FindAllStringSubmatch(string(fsbyte), -1) {
		expected[match[1]] = strings.TrimSpace(match[0])
	}

	suite.compareConfigSections(stream, "Samba4.23", expected)
}

// Test with Samba 4.21.0 - earliest supported version
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_Samba421() {
	defer unixsamba.MockSambaVersion("4.21.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	// Samba 4.21 expectations:
	// - Should include fruit:posix_rename (4.22 removed it)
	// - Should NOT include server smb transports (4.23+ feature)
	configStr := string(*stream)
	suite.Contains(configStr, "fruit:posix_rename", "Samba 4.21 should include fruit:posix_rename")
	suite.NotContains(configStr, "server smb transports", "Samba 4.21 should NOT include server smb transports")
}

// Test with Samba 4.22.0 - middle supported version
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_Samba422() {
	defer unixsamba.MockSambaVersion("4.22.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	// Samba 4.22 expectations:
	// - Should NOT include fruit:posix_rename (removed in 4.22)
	// - Should NOT include server smb transports (4.23+ feature)
	configStr := string(*stream)
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 4.22 should NOT include fruit:posix_rename")
	suite.NotContains(configStr, "server smb transports", "Samba 4.22 should NOT include server smb transports")
}

// Test with Samba 4.23.0 - latest modern version with full features
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_Samba423() {
	defer unixsamba.MockSambaVersion("4.23.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	// Samba 4.23 expectations:
	// - Should NOT include fruit:posix_rename (removed in 4.22)
	// - Should include server smb transports (4.23+ feature)
	configStr := string(*stream)
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 4.23 should NOT include fruit:posix_rename")
	suite.Contains(configStr, "server smb transports", "Samba 4.23 should include server smb transports")
}

// Test with Samba 4.24.0 - future version
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_Samba424() {
	defer unixsamba.MockSambaVersion("4.24.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	// Samba 4.24 expectations (same as 4.23+):
	// - Should NOT include fruit:posix_rename
	// - Should include server smb transports
	configStr := string(*stream)
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 4.24 should NOT include fruit:posix_rename")
	suite.Contains(configStr, "server smb transports", "Samba 4.24 should include server smb transports")
}

// Test with Samba 5.0.0 - major version bump (hypothetical future)
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_Samba500() {
	defer unixsamba.MockSambaVersion("5.0.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	// Samba 5.0 should maintain forward compatibility
	configStr := string(*stream)
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 5.0 should NOT include fruit:posix_rename")
	suite.Contains(configStr, "server smb transports", "Samba 5.0 should include server smb transports")
}

// Test with unparseable version string (should fallback gracefully)
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_InvalidVersion() {
	defer unixsamba.MockSambaVersion("invalid-version-string")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	// Should still succeed but with safe defaults
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	// With invalid version, should fallback to conservative defaults
	configStr := string(*stream)
	// Should not crash and produce valid config output
	suite.Contains(configStr, "[global]", "Config should still have global section")
}

// Test with empty version string (edge case)
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_EmptyVersion() {
	defer unixsamba.MockSambaVersion("")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.NotNil(stream)

	configStr := string(*stream)
	suite.Contains(configStr, "[global]", "Config should still have global section even with empty version")
}

// Test version comparison logic for boundary conditions
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionBoundary_4_21_9() {
	// Test version 4.21.9 (should still be 4.21 behavior)
	defer unixsamba.MockSambaVersion("4.21.9")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)

	configStr := string(*stream)
	suite.Contains(configStr, "fruit:posix_rename", "Samba 4.21.9 should include fruit:posix_rename")
}

// Test version comparison logic for boundary conditions
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionBoundary_4_22_1() {
	// Test version 4.22.1 (should be 4.22 behavior)
	defer unixsamba.MockSambaVersion("4.22.1")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)

	configStr := string(*stream)
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 4.22.1 should NOT include fruit:posix_rename")
}

// Test version comparison logic for boundary conditions
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionBoundary_4_23_0() {
	// Test version 4.23.0 (exact match)
	defer unixsamba.MockSambaVersion("4.23.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)

	configStr := string(*stream)
	suite.Contains(configStr, "server smb transports", "Samba 4.23.0 should include server smb transports")
}

// Test version with patch level variations
// These tests verify that version boundaries are correctly detected
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionPatchVariations_4_20() {
	defer unixsamba.MockSambaVersion("4.20.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	configStr := string(*stream)

	// Samba 4.20 (before 4.21) - should have fruit:posix_rename
	suite.Contains(configStr, "fruit:posix_rename", "Samba 4.20 should include fruit:posix_rename")
	suite.NotContains(configStr, "server smb transports =", "Samba 4.20 should NOT include server smb transports")
}

func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionPatchVariations_4_21_17() {
	defer unixsamba.MockSambaVersion("4.21.17")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	configStr := string(*stream)

	// Samba 4.21.17 - should have fruit:posix_rename
	suite.Contains(configStr, "fruit:posix_rename", "Samba 4.21.17 should include fruit:posix_rename")
	suite.NotContains(configStr, "server smb transports =", "Samba 4.21.17 should NOT include server smb transports")
}

func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionPatchVariations_4_22_10() {
	defer unixsamba.MockSambaVersion("4.22.10")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	configStr := string(*stream)

	// Samba 4.22.10 - should NOT have fruit:posix_rename
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 4.22.10 should NOT include fruit:posix_rename")
	suite.NotContains(configStr, "server smb transports =", "Samba 4.22.10 should NOT include server smb transports")
}

func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionPatchVariations_4_23_5() {
	defer unixsamba.MockSambaVersion("4.23.5")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	configStr := string(*stream)

	// Samba 4.23.5 - should NOT have fruit:posix_rename but SHOULD have server smb transports
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 4.23.5 should NOT include fruit:posix_rename")
	suite.Contains(configStr, "server smb transports", "Samba 4.23.5 should include server smb transports")
}

func (suite *ServerProcessServiceSuite) TestCreateSambaUsersMapStream_WithSpaceUsername() {
	suite.Require().NoError(suite.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&dbom.SambaUser{}).Error)

	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{Username: "john doe", Password: "secret1"}).Error)
	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{Username: "janedoe", Password: "secret2"}).Error)

	mock.When(suite.user_service.ListUsers()).ThenReturn([]dto.User{
		{Username: "john doe"},
		{Username: "janedoe"},
	}, nil)

	stream, errE := suite.serverService.CreateSambaUsersMapStream()
	suite.Require().NoError(errE)
	suite.Require().NotNil(stream)

	configStr := string(*stream)
	suite.Contains(configStr, "johndoe = \"john doe\"", "normalized mapping should be generated when username contains spaces")
	suite.NotContains(configStr, "janedoe = \"janedoe\"", "mapping should not be generated when username does not require normalization")
}

func (suite *ServerProcessServiceSuite) TestCreateSambaUsersMapStream_GroupsAliasesByNormalizedUsername() {
	suite.Require().NoError(suite.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&dbom.SambaUser{}).Error)

	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{Username: "john doe", Password: "secret1"}).Error)
	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{Username: "john  doe", Password: "secret2"}).Error)

	mock.When(suite.user_service.ListUsers()).ThenReturn([]dto.User{
		{Username: "john doe"},
		{Username: "john  doe"},
	}, nil)

	stream, errE := suite.serverService.CreateSambaUsersMapStream()
	suite.Require().NoError(errE)
	suite.Require().NotNil(stream)

	configStr := string(*stream)
	suite.Contains(configStr, "johndoe = \"john  doe\" \"john doe\"", "aliases with the same normalized username should share one mapping row")
}

func (suite *ServerProcessServiceSuite) TestCreateConfigStream_VersionPatchVariations_4_24_0() {
	defer unixsamba.MockSambaVersion("4.24.0")()
	suite.setupCommonMocks()

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	configStr := string(*stream)

	// Samba 4.24.0 - forward compatible with 4.23+
	suite.NotContains(configStr, "fruit:posix_rename = yes", "Samba 4.24.0 should NOT include fruit:posix_rename")
	suite.Contains(configStr, "server smb transports", "Samba 4.24.0 should include server smb transports")
}

// TestCreateConfigStream_Samba423_QUICEnabled tests that QUIC transport and TLS settings
// are included when SMBoverQUIC is enabled on Samba 4.23+.
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_Samba423_QUICEnabled() {
	defer unixsamba.MockSambaVersion("4.23.0")()

	mock.When(suite.setting_service.Load()).ThenReturn(&dto.Settings{
		Hostname:          "test-host",
		Workgroup:         "WORKGROUP",
		AllowHost:         []string{"10.0.0.0/8", "100.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7"},
		Interfaces:        []string{"wlan0", "end0"},
		BindAllInterfaces: false,
		CompatibilityMode: false,
		LocalMaster:       new(true),
		HAUseNFS:          new(true),
		AllowGuest:        new(false),
		SMBoverQUIC:       new(true),
	}, nil)

	mock.When(suite.share_service.ListShares()).ThenReturn([]dto.SharedResource{}, nil)

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.Require().NotNil(stream)

	configStr := string(*stream)
	suite.Contains(configStr, "quic", "Samba 4.23+ with QUIC enabled should include quic in server smb transports")
	suite.Contains(configStr, "tls enabled = yes", "Samba 4.23+ with QUIC enabled should include TLS settings")
	suite.Contains(configStr, "tls keyfile", "Samba 4.23+ with QUIC enabled should include tls keyfile")
	suite.Contains(configStr, "tls certfile", "Samba 4.23+ with QUIC enabled should include tls certfile")
	suite.Contains(configStr, "smb3 unix extensions = yes", "Samba 4.23+ with QUIC enabled should include smb3 unix extensions")
	suite.NotContains(configStr, "WARNING: SMB over QUIC requires Samba 4.23.0+", "Samba 4.23+ should not emit version warning for QUIC")
}

// TestCreateConfigStream_Samba421_QUICEnabled tests that QUIC is NOT activated on
// Samba versions below 4.23 even when SMBoverQUIC is enabled, and a warning is emitted.
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_Samba421_QUICEnabled() {
	defer unixsamba.MockSambaVersion("4.21.0")()

	mock.When(suite.setting_service.Load()).ThenReturn(&dto.Settings{
		Hostname:          "test-host",
		Workgroup:         "WORKGROUP",
		AllowHost:         []string{"10.0.0.0/8", "100.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7"},
		Interfaces:        []string{"wlan0", "end0"},
		BindAllInterfaces: false,
		CompatibilityMode: false,
		LocalMaster:       new(true),
		HAUseNFS:          new(true),
		AllowGuest:        new(false),
		SMBoverQUIC:       new(true),
	}, nil)

	mock.When(suite.share_service.ListShares()).ThenReturn([]dto.SharedResource{}, nil)

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.Require().NotNil(stream)

	configStr := string(*stream)
	suite.NotContains(configStr, "tls enabled = yes", "Samba 4.21 should NOT include TLS/QUIC settings")
	suite.Contains(configStr, "WARNING: SMB over QUIC requires Samba 4.23.0+", "Samba 4.21 should emit version warning when QUIC is requested")
}

// TestCreateConfigStream_CompatNBTTransport covers srat#1724: on Samba 4.23+
// compatibility mode re-enables the nbt transport (port 139) via
// `server smb transports`, while Samba < 4.23 keeps its default (nbt already
// included, no transports line emitted).
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_CompatNBTTransport() {
	testCases := []struct {
		name              string
		sambaVersion      string
		compatibilityMode bool
		smbOverQUIC       *bool
		expectedContains  []string
		expectedAbsent    []string
		expectedLineRegex string
	}{
		{
			name:              "Samba423_CompatOn_QuicNil",
			sambaVersion:      "4.23.0",
			compatibilityMode: true,
			smbOverQUIC:       nil,
			expectedContains:  []string{"server smb transports = tcp, nbt"},
			expectedAbsent:    []string{"quic"},
		},
		{
			name:              "Samba423_CompatOn_QuicOn",
			sambaVersion:      "4.23.0",
			compatibilityMode: true,
			smbOverQUIC:       new(true),
			expectedContains:  []string{"server smb transports = tcp, nbt, quic"},
		},
		{
			name:              "Samba423_CompatOff_QuicOn",
			sambaVersion:      "4.23.0",
			compatibilityMode: false,
			smbOverQUIC:       new(true),
			expectedContains:  []string{"server smb transports = tcp, quic"},
			expectedAbsent:    []string{"nbt"},
		},
		{
			name:              "Samba423_CompatOff_QuicOff",
			sambaVersion:      "4.23.0",
			compatibilityMode: false,
			smbOverQUIC:       new(false),
			expectedAbsent:    []string{"nbt", "quic"},
			expectedLineRegex: `(?m)^\s*server smb transports = tcp\s*$`,
		},
		{
			name:              "Samba422_CompatOn",
			sambaVersion:      "4.22.0",
			compatibilityMode: true,
			smbOverQUIC:       nil,
			expectedAbsent:    []string{"server smb transports"},
		},
		{
			name:              "Samba424_CompatOn_QuicNil",
			sambaVersion:      "4.24.0",
			compatibilityMode: true,
			smbOverQUIC:       nil,
			expectedContains:  []string{"server smb transports = tcp, nbt"},
			expectedAbsent:    []string{"quic"},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			defer unixsamba.MockSambaVersion(tc.sambaVersion)()

			mock.When(suite.setting_service.Load()).ThenReturn(&dto.Settings{
				Hostname:          "test-host",
				Workgroup:         "WORKGROUP",
				AllowHost:         []string{"10.0.0.0/8", "100.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7"},
				Interfaces:        []string{"wlan0", "end0"},
				BindAllInterfaces: false,
				CompatibilityMode: tc.compatibilityMode,
				LocalMaster:       new(true),
				HAUseNFS:          new(true),
				AllowGuest:        new(false),
				SMBoverQUIC:       tc.smbOverQUIC,
			}, nil)

			mock.When(suite.share_service.ListShares()).ThenReturn([]dto.SharedResource{}, nil)

			stream, errE := suite.serverService.CreateSambaConfigStream()
			suite.Require().NoError(errE)
			suite.Require().NotNil(stream)

			configStr := string(*stream)
			for _, expected := range tc.expectedContains {
				suite.Contains(configStr, expected, "Test: %s - expected %q in config", tc.name, expected)
			}
			for _, absent := range tc.expectedAbsent {
				suite.NotContains(configStr, absent, "Test: %s - expected %q absent from config", tc.name, absent)
			}
			if tc.expectedLineRegex != "" {
				suite.Regexp(tc.expectedLineRegex, configStr, "Test: %s - expected exact transports line", tc.name)
			}
		})
	}
}

// TestGetSambaProcess_ReturnsProcessStatus tests that GetSambaProcess returns process status
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_NtfsOmitsForceUser() {
	defer unixsamba.MockSambaVersion("4.23.0")()
	suite.setupSettingsMocks()

	ntfsFs := "ntfs3"
	ext4Fs := "ext4"
	mock.When(suite.share_service.ListShares()).ThenReturn([]dto.SharedResource{
		{
			Name:           "NTFSTEST",
			MountPointData: &dto.MountPointData{Path: "/mnt/ntfsvol", FSType: &ntfsFs},
			Users:          []dto.User{{Username: "dianlight"}},
		},
		{
			Name:           "EXT4TEST",
			MountPointData: &dto.MountPointData{Path: "/mnt/ext4vol", FSType: &ext4Fs},
			Users:          []dto.User{{Username: "dianlight"}},
		},
	}, nil)

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)
	suite.Require().NotNil(stream)
	configStr := string(*stream)

	ntfsStart := strings.Index(configStr, "[NTFSTEST]")
	suite.NotEqual(-1, ntfsStart, "NTFS section missing")
	ntfsRest := configStr[ntfsStart:]
	if next := strings.Index(ntfsRest[1:], "\n["); next != -1 {
		ntfsRest = ntfsRest[:next+1]
	}
	suite.NotContains(ntfsRest, "force user", "NTFS share must omit force user (srat#1391)")
	suite.NotContains(ntfsRest, "force group", "NTFS share must omit force group (srat#1391)")
	suite.Contains(ntfsRest, "create mask = 0666", "NTFS share must use open create mask (hassio-addons#802)")
	suite.Contains(ntfsRest, "directory mask = 0777", "NTFS share must use open directory mask")

	ext4Start := strings.Index(configStr, "[EXT4TEST]")
	suite.NotEqual(-1, ext4Start, "ext4 section missing")
	ext4Rest := configStr[ext4Start:]
	if next := strings.Index(ext4Rest[1:], "\n["); next != -1 {
		ext4Rest = ext4Rest[:next+1]
	}
	suite.Contains(ext4Rest, "force user = root")
	suite.Contains(ext4Rest, "force group = root")
}

func (suite *ServerProcessServiceSuite) TestGetSambaProcess_ReturnsProcessStatus() {
	// GetSambaProcess should return a non-nil SambaProcessStatus
	status, err := suite.serverService.GetServerProcesses()

	suite.Require().NoError(err)
	suite.NotNil(status)
}

// TestGetSambaProcess_WithHDIdleSubprocess tests that HDIdle subprocess is included
// when GetSambaProcess detects the current process (srat-server)
func (suite *ServerProcessServiceSuite) TestGetSambaProcess_WithHDIdleSubprocess() {
	// GetSambaProcess should return valid status
	// The HDIdle mock is already set up in fx.Provide
	status, err := suite.serverService.GetServerProcesses()

	suite.Require().NoError(err)
	suite.NotNil(status)
	// Status should be a map of process names to ProcessStatus
	suite.IsType(dto.ServerProcessStatus{}, *status)
}

/*
func (suite *SambaHandlerSuite) checkStringInSMBConfig(testvalue string, expected string, t *testing.T) bool {
	stream, err := suite.CreateConfigStream(testContext)
	require.NoError(t, err)
	assert.NotNil(t, stream)

	rexpt := fmt.Sprintf(expected, testvalue)

	m, err := regexp.MatchString(rexpt, string(*stream))
	require.NoError(t, err)
	assert.True(t, m, "Wrong Match `%s` not found in stream \n%s", rexpt, string(*stream))

	return true
}
*/

// TestResolveInterfaceIPv4s_Unit tests the resolveInterfaceIPv4s helper function.
type ResolveInterfaceIPv4sSuite struct {
	suite.Suite
	originalInterfaceByName func(name string) (*net.Interface, error)
	originalInterfaceAddrs  func(iface *net.Interface) ([]net.Addr, error)
}

func TestResolveInterfaceIPv4sSuite(t *testing.T) {
	suite.Run(t, new(ResolveInterfaceIPv4sSuite))
}

func (suite *ResolveInterfaceIPv4sSuite) SetupTest() {
	suite.originalInterfaceByName = service.NetInterfaceByName
	suite.originalInterfaceAddrs = service.NetInterfaceAddrs
}

func (suite *ResolveInterfaceIPv4sSuite) TearDownTest() {
	service.SetNetInterfaceByName(suite.originalInterfaceByName)
	service.SetNetInterfaceAddrs(suite.originalInterfaceAddrs)
}

func (suite *ResolveInterfaceIPv4sSuite) TestResolveInterfaceIPv4s_IPv4Only() {
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "eth0" {
			return &net.Interface{Name: "eth0"}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		if iface.Name == "eth0" {
			ipNet := &net.IPNet{
				IP:   net.IPv4(192, 168, 1, 10),
				Mask: net.CIDRMask(24, 32),
			}
			return []net.Addr{ipNet}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})

	result := service.ResolveInterfaceIPv4s([]string{"eth0"})
	//	suite.Contains(result, "127.0.0.1", "should always include loopback")
	suite.Contains(result, "192.168.1.10", "should include IPv4 address")
	suite.Len(result, 1, "should have exactly 1 IP: eth0")
}

func (suite *ResolveInterfaceIPv4sSuite) TestResolveInterfaceIPv4s_IPv6Only() {
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "eth0" {
			return &net.Interface{Name: "eth0"}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		if iface.Name == "eth0" {
			ipNet := &net.IPNet{
				IP:   net.ParseIP("2001:db8::1"),
				Mask: net.CIDRMask(64, 128),
			}
			return []net.Addr{ipNet}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})

	result := service.ResolveInterfaceIPv4s([]string{"eth0"})
	//suite.Contains(result, "127.0.0.1")
	suite.NotContains(result, "2001:db8::1")
	suite.Empty(result)
}

func (suite *ResolveInterfaceIPv4sSuite) TestResolveInterfaceIPv4s_DualStack() {
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "eth0" {
			return &net.Interface{Name: "eth0"}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		if iface.Name == "eth0" {
			ipv4 := &net.IPNet{
				IP:   net.IPv4(192, 168, 1, 10),
				Mask: net.CIDRMask(24, 32),
			}
			ipv6 := &net.IPNet{
				IP:   net.ParseIP("2001:db8::1"),
				Mask: net.CIDRMask(64, 128),
			}
			return []net.Addr{ipv4, ipv6}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})

	result := service.ResolveInterfaceIPv4s([]string{"eth0"})
	//suite.Contains(result, "127.0.0.1")
	suite.Contains(result, "192.168.1.10")
	suite.NotContains(result, "2001:db8::1")
	suite.Len(result, 1)
}

func (suite *ResolveInterfaceIPv4sSuite) TestResolveInterfaceIPv4s_MissingInterface() {
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "eth0" {
			return &net.Interface{Name: "eth0"}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		return nil, fmt.Errorf("no addresses")
	})

	result := service.ResolveInterfaceIPv4s([]string{"eth0", "nonexistent"})
	//suite.Contains(result, "127.0.0.1", "should still include loopback")
	suite.Empty(result)
}

func (suite *ResolveInterfaceIPv4sSuite) TestResolveInterfaceIPv4s_MultipleInterfaces() {
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "eth0" || name == "wlan0" {
			return &net.Interface{Name: name}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		switch iface.Name {
		case "eth0":
			ipNet := &net.IPNet{
				IP:   net.IPv4(192, 168, 1, 10),
				Mask: net.CIDRMask(24, 32),
			}
			return []net.Addr{ipNet}, nil
		case "wlan0":
			ipNet := &net.IPNet{
				IP:   net.IPv4(10, 0, 0, 5),
				Mask: net.CIDRMask(24, 32),
			}
			return []net.Addr{ipNet}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})

	result := service.ResolveInterfaceIPv4s([]string{"eth0", "wlan0"})
	//suite.Contains(result, "127.0.0.1")
	suite.Contains(result, "192.168.1.10")
	suite.Contains(result, "10.0.0.5")
	suite.Len(result, 2)
}

func (suite *ResolveInterfaceIPv4sSuite) TestResolveInterfaceIPv4s_Deduplication() {
	// Both interfaces share the same IP (e.g., alias)
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "eth0" || name == "eth0:1" {
			return &net.Interface{Name: name}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		ipNet := &net.IPNet{
			IP:   net.IPv4(192, 168, 1, 10),
			Mask: net.CIDRMask(24, 32),
		}
		return []net.Addr{ipNet}, nil
	})

	result := service.ResolveInterfaceIPv4s([]string{"eth0", "eth0:1"})
	//suite.Contains(result, "127.0.0.1")
	suite.Contains(result, "192.168.1.10")
	suite.Len(result, 1, "should deduplicate duplicate IPs")
}

func (suite *ResolveInterfaceIPv4sSuite) TestResolveInterfaceIPv4s_LinkLocalFiltered() {
	service.SetNetInterfaceByName(func(name string) (*net.Interface, error) {
		if name == "eth0" {
			return &net.Interface{Name: "eth0"}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})
	service.SetNetInterfaceAddrs(func(iface *net.Interface) ([]net.Addr, error) {
		if iface.Name == "eth0" {
			ipv4 := &net.IPNet{
				IP:   net.IPv4(192, 168, 1, 10),
				Mask: net.CIDRMask(24, 32),
			}
			linkLocal := &net.IPNet{
				IP:   net.ParseIP("169.254.1.1"),
				Mask: net.CIDRMask(16, 32),
			}
			return []net.Addr{ipv4, linkLocal}, nil
		}
		return nil, fmt.Errorf("interface not found")
	})

	result := service.ResolveInterfaceIPv4s([]string{"eth0"})
	suite.Contains(result, "192.168.1.10")
	suite.NotContains(result, "169.254.1.1", "link-local addresses should be filtered")
}

// TestCreateConfigStream_SubfolderSharePath checks that a subfolder share
// (issue #184) exposes its folder while the volume root share keeps the root.
func (suite *ServerProcessServiceSuite) TestCreateConfigStream_SubfolderSharePath() {
	defer unixsamba.MockSambaVersion("4.23.0")()
	suite.setupSettingsMocks()
	users := []dto.User{{Username: "dianlight", IsAdmin: true}}
	mock.When(suite.share_service.ListShares()).ThenReturn([]dto.SharedResource{
		{Name: "DATA1", MountPointData: &dto.MountPointData{Path: "/mnt/DATA1"}, Users: users},
		{Name: "EMPEROR", Subfolder: new("emperor"), MountPointData: &dto.MountPointData{Path: "/mnt/DATA1"}, Users: users},
		{Name: "PHOTOS", Subfolder: new("Rodina/photos 2024"), MountPointData: &dto.MountPointData{Path: "/mnt/DATA1"}, Users: users},
	}, nil)

	stream, errE := suite.serverService.CreateSambaConfigStream()
	suite.Require().NoError(errE)

	sections := map[string]string{}
	re := regexp.MustCompile(`(?m)^\[([^[]+)\]\n(?:^[^[].*\n+)+`)
	for _, match := range re.FindAllStringSubmatch(string(*stream), -1) {
		sections[match[1]] = match[0]
	}
	suite.Regexp(`(?m)^\s*path = /mnt/DATA1$`, sections["DATA1"])
	suite.Regexp(`(?m)^\s*path = /mnt/DATA1/emperor$`, sections["EMPEROR"])
	suite.Regexp(`(?m)^\s*path = /mnt/DATA1/Rodina/photos 2024$`, sections["PHOTOS"])
}
