package config_test

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-common/pkg/version"
	"github.com/getoptimum/optimum-gateway/pkg/config"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/forks"
	"github.com/getoptimum/optimum-gateway/pkg/service/auth_token"
	"github.com/getoptimum/optimum-gateway/pkg/service/jwks_verifier"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

const (
	testLibP2PDir = "/tmp/lib"
	testMumP2PDir = "/tmp/mump2p"
	testClusterID = "cluster"
)

// helper to create a temporary config file
func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), "app_conf.yml")
	require.NoError(t, os.WriteFile(tmp, []byte(content), 0o600))
	return tmp
}

func TestLoadConfig_FromFile(t *testing.T) {
	// given
	confPath := writeTempConfig(t, `
log_level: "info"
identity_libp2p_dir: "/tmp/lib"
identity_mump2p_dir: "/tmp/mump2p"
agent_lib_p2p_port: 4000
agent_mump2p_port: 4001
gateway_id: "gw-1"
gateway_cluster_id: "gw-cluster"
telemetry_enable: true
telemetry_port: 9999`)

	// when
	cfg, err := config.LoadConfig(confPath)
	require.NoError(t, err)

	// then
	require.Equal(t, "info", cfg.LogLevel)
	require.Equal(t, 4000, cfg.AgentLibP2PPort)
	require.True(t, cfg.TelemetryEnable)
	require.Equal(t, "127.0.0.1:6060", cfg.PProfAddr)
	require.Equal(t, version.GetVersion(), cfg.Version)
	require.Equal(t, version.GetCommitHash(), cfg.CommitHash)
}

func TestLoadConfig_FileNotFound_ShouldFail(t *testing.T) {
	_, err := config.LoadConfig("/does/not/exist.yml")
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to read config file")
}

func TestLoadConfig_FromEnvOnly(t *testing.T) {
	t.Setenv("OPT_LOG_LEVEL", "debug")
	t.Setenv("OPT_AGENT_LIB_P2P_PORT", "5000")
	t.Setenv("OPT_AGENT_MUMP2P_PORT", "5001")
	t.Setenv("OPT_IDENTITY_LIBP2P_DIR", "./libid")
	t.Setenv("OPT_IDENTITY_MUMP2P_DIR", "./mump2pid")
	t.Setenv("OPT_GATEWAY_ID", "gw-env")
	t.Setenv("OPT_DEV_CHAIN", "hoodi")
	t.Setenv("OPT_GATEWAY_CLUSTER_ID", "gw-cluster-env")
	t.Setenv("OPT_ENABLE_TELEMETRY", "true")
	t.Setenv("OPT_TELEMETRY_PORT", "8888")

	cfg, err := config.LoadConfig("")
	require.NoError(t, err)

	require.Equal(t, 5000, cfg.AgentLibP2PPort)
	require.True(t, cfg.TelemetryEnable)
	require.Equal(t, "gw-env", cfg.GatewayID)
	require.Equal(t, "hoodi", cfg.Chain)
	require.Equal(t, 8888, cfg.TelemetryPort)
	require.Equal(t, "127.0.0.1:6060", cfg.PProfAddr)
	require.Equal(t, version.GetVersion(), cfg.Version)
	require.Equal(t, version.GetCommitHash(), cfg.CommitHash)
}

// JWKS refresh default was lowered from 24h to 1h to tighten the
// revocation-propagation window; a regression that flipped it back to
// 86400 would silently widen the gap. Pin the default so the change
// doesn't decay.
func TestLoadConfig_JWKSRefreshDefault_Is1Hour(t *testing.T) {
	// Per-test temp dirs so parallel runs (or `-count=N`) don't share
	// state through fixed relative paths.
	tmp := t.TempDir()
	t.Setenv("OPT_IDENTITY_LIBP2P_DIR", filepath.Join(tmp, "libid"))
	t.Setenv("OPT_IDENTITY_MUMP2P_DIR", filepath.Join(tmp, "mump2pid"))
	t.Setenv("OPT_GATEWAY_CLUSTER_ID", "gw-cluster-env")
	t.Setenv("OPT_TELEMETRY_PORT", "8888")

	cfg, err := config.LoadConfig("")
	require.NoError(t, err)
	require.Equal(t, 3600, cfg.JWKSRefreshIntervalSec,
		"JWKS refresh default must stay at 1h — see Finding #9 (24h gave a too-wide revocation window)")
}

func TestLoadConfig_EnvOverridesYAML(t *testing.T) {
	// given
	confPath := writeTempConfig(t, `
identity_libp2p_dir: "./lib"
identity_mump2p_dir: "./mump2p"
agent_lib_p2p_port: 4000
agent_mump2p_port: 4001
gateway_id: abc
gateway_cluster_id: cluster-1
`)

	// override gateway_id from env
	t.Setenv("OPT_GATEWAY_ID", "from-env")

	// when
	cfg, err := config.LoadConfig(confPath)
	require.NoError(t, err)

	// then env should win over YAML
	require.Equal(t, "from-env", cfg.GatewayID)
}

func TestValidate_PProfEnabled_EmptyAddr(t *testing.T) {
	cfg := &config.AppConfig{
		IdentityLibP2PDir: testLibP2PDir,
		IdentityMumP2PDir: testMumP2PDir,
		AgentLibP2PPort:   33212,
		AgentMumP2PPort:   33213,
		TelemetryPort:     48123,
		GatewayID:         "gw-pprof",
		GatewayClusterID:  testClusterID,
		EnablePProf:       true,
		PProfAddr:         "  ",
	}
	err := cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "pprof_addr")
}

func TestValidate_PProfEnabled_InvalidAddr(t *testing.T) {
	cfg := &config.AppConfig{
		IdentityLibP2PDir: testLibP2PDir,
		IdentityMumP2PDir: testMumP2PDir,
		AgentLibP2PPort:   33212,
		AgentMumP2PPort:   33213,
		TelemetryPort:     48123,
		GatewayID:         "gw-pprof",
		GatewayClusterID:  testClusterID,
		EnablePProf:       true,
		PProfAddr:         "not-a-valid-tcp-addr",
	}
	err := cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid pprof_addr")
}

func TestValidate_PProfEnabled_ValidAddr(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())

	cfg := &config.AppConfig{
		IdentityLibP2PDir: testLibP2PDir,
		IdentityMumP2PDir: testMumP2PDir,
		AgentLibP2PPort:   33212,
		AgentMumP2PPort:   33213,
		TelemetryPort:     48123,
		GatewayID:         "gw-pprof",
		GatewayClusterID:  testClusterID,
		EnablePProf:       true,
		PProfAddr:         addr,
	}
	require.NoError(t, cfg.Validate())
}

func TestValidate_MissingFields(t *testing.T) {
	cfg := &config.AppConfig{
		// empty on purpose
	}
	err := cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "OPT_IDENTITY_LIBP2P_DIR")
}

func TestValidate_InvalidPorts(t *testing.T) {
	cfg := &config.AppConfig{
		IdentityLibP2PDir: testLibP2PDir,
		IdentityMumP2PDir: testMumP2PDir,
		AgentLibP2PPort:   -1,
		AgentMumP2PPort:   70000,
	}
	err := cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "must be between 1 and 65535")
}

func TestValidate_MumP2PAnnounce(t *testing.T) {
	const announceIPEnv = "OPT_AGENT_MUMP2P_ANNOUNCE_IP"
	cases := []struct {
		name    string
		ip      string
		port    int
		wantErr string
	}{
		{name: "unset"},
		{name: "ipv4 only", ip: "203.0.113.7"},
		{name: "ipv6 with port", ip: "2001:db8::7", port: 40001},
		{name: "hostname", ip: "lb.example.com", wantErr: announceIPEnv},
		{name: "private", ip: "10.0.0.5"},
		{name: "unspecified", ip: "0.0.0.0", wantErr: announceIPEnv},
		{name: "loopback", ip: "127.0.0.1", wantErr: announceIPEnv},
		{name: "ipv6 loopback", ip: "::1", wantErr: announceIPEnv},
		{name: "multicast", ip: "224.0.0.1", wantErr: announceIPEnv},
		{name: "link-local", ip: "169.254.1.1", wantErr: announceIPEnv},
		{name: "broadcast", ip: "255.255.255.255", wantErr: announceIPEnv},
		{name: "port out of range", ip: "203.0.113.7", port: 70000, wantErr: "OPT_AGENT_MUMP2P_ANNOUNCE_PORT"},
		{name: "port without ip", port: 40001, wantErr: "requires OPT_AGENT_MUMP2P_ANNOUNCE_IP"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.AppConfig{
				IdentityLibP2PDir:  testLibP2PDir,
				IdentityMumP2PDir:  testMumP2PDir,
				AgentLibP2PPort:    33212,
				AgentMumP2PPort:    33213,
				TelemetryPort:      48123,
				GatewayClusterID:   testClusterID,
				MumP2PAnnounceIP:   tc.ip,
				MumP2PAnnouncePort: tc.port,
			}
			err := cfg.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}

	t.Run("not dialable", func(t *testing.T) {
		cfg := &config.AppConfig{
			IdentityLibP2PDir: testLibP2PDir,
			IdentityMumP2PDir: testMumP2PDir,
			AgentLibP2PPort:   33212,
			AgentMumP2PPort:   33213,
			TelemetryPort:     48123,
			GatewayClusterID:  testClusterID,
			MumP2PNotDialable: true,
		}
		require.NoError(t, cfg.Validate())
	})
	t.Run("not dialable with announce ip", func(t *testing.T) {
		cfg := &config.AppConfig{
			IdentityLibP2PDir: testLibP2PDir,
			IdentityMumP2PDir: testMumP2PDir,
			AgentLibP2PPort:   33212,
			AgentMumP2PPort:   33213,
			TelemetryPort:     48123,
			GatewayClusterID:  testClusterID,
			MumP2PAnnounceIP:  "203.0.113.7",
			MumP2PNotDialable: true,
		}
		require.ErrorContains(t, cfg.Validate(), "OPT_AGENT_MUMP2P_NOT_DIALABLE")
	})
}

func TestValidate_MissingClusterID(t *testing.T) {
	// GatewayID is no longer required (JWT subject overrides), but
	// GatewayClusterID still must be supplied by config.
	cfg := &config.AppConfig{
		IdentityLibP2PDir: testLibP2PDir,
		IdentityMumP2PDir: testMumP2PDir,
		AgentLibP2PPort:   33212,
		AgentMumP2PPort:   33213,
		TelemetryEnable:   true,
		TelemetryPort:     48123,
	}
	err := cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "OPT_GATEWAY_CLUSTER_ID")
}

func TestValidate_TelemetryPortRequiredWhenTelemetryDisabled(t *testing.T) {
	cfg := &config.AppConfig{
		IdentityLibP2PDir: testLibP2PDir,
		IdentityMumP2PDir: testMumP2PDir,
		AgentLibP2PPort:   33212,
		AgentMumP2PPort:   33213,
		GatewayClusterID:  "optimum_hoodi_v0_3",
		TelemetryEnable:   false,
		TelemetryPort:     0,
	}
	err := cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "OPT_TELEMETRY_PORT")
}

func TestInitRuntime_GatewayIDFromSub(t *testing.T) {
	cfg := &config.AppConfig{
		GatewayID:        "yaml-fallback",
		GatewayClusterID: "optimum_hoodi_v0_3",
	}
	log := logger.NewAppSLogger(logger.Debug)

	require.NoError(t, cfg.InitRuntime(t.Context(), log, "560048", "ag_test_sub", "hermes", "org-123", nil))
	require.Equal(t, "ag_test_sub", cfg.GatewayID)
	require.Equal(t, "hermes", cfg.GatewayType)
	require.Equal(t, "org-123", cfg.OrgID)

	require.NoError(t, cfg.InitRuntime(t.Context(), log, "hoodi", "", "", "", nil))
	require.Equal(t, "ag_test_sub", cfg.GatewayID, "empty sub must not overwrite existing gateway id")
	require.Equal(t, "hermes", cfg.GatewayType, "empty type must not overwrite existing gateway type")
}

func TestLoadConfig_BasicFieldsFromYAML(t *testing.T) {
	confYml := `
log_level: debug
identity_libp2p_dir: /tmp/libp2p
identity_mump2p_dir: /tmp/mump2p
agent_lib_p2p_port: 33212
agent_mump2p_port: 43213
telemetry_enable: true
telemetry_port: 48123
gateway_cluster_id: optimum_hoodi_v0_1
gateway_id: local-dockerized
chain: hoodi
`
	confPath := writeTempConfig(t, confYml)

	cfg, err := config.LoadConfig(confPath)
	require.NoError(t, err)

	require.Equal(t, "debug", cfg.LogLevel)
	require.Equal(t, 33212, cfg.AgentLibP2PPort)
	require.Equal(t, 43213, cfg.AgentMumP2PPort)
	require.True(t, cfg.TelemetryEnable)
	require.Equal(t, "local-dockerized", cfg.GatewayID)
	require.Equal(t, "hoodi", cfg.Chain)
	require.Equal(t, "optimum_hoodi_v0_1", cfg.GatewayClusterID)
}

func TestInitRuntime_DevChainWhenClaimEmpty(t *testing.T) {
	log := logger.NewAppSLogger(logger.Debug)

	t.Run("yaml chain is used when the claim is empty", func(t *testing.T) {
		cfg := &config.AppConfig{
			Chain:            "hoodi",
			GatewayClusterID: "optimum_hoodi_v0_3",
		}
		require.NoError(t, cfg.InitRuntime(t.Context(), log, "", "", "", "", nil))
	})

	t.Run("empty claim and empty chain still fail", func(t *testing.T) {
		cfg := &config.AppConfig{GatewayClusterID: "optimum_hoodi_v0_3"}
		err := cfg.InitRuntime(t.Context(), log, "  ", "", "", "", nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "empty chain ID")
	})

	t.Run("jwt claim wins over an unusable dev chain", func(t *testing.T) {
		cfg := &config.AppConfig{
			Chain:            "not-a-chain",
			GatewayClusterID: "optimum_hoodi_v0_3",
		}
		require.NoError(t, cfg.InitRuntime(t.Context(), log, "560048", "", "", "", nil))
	})

	// Auth on: a chain / OPT_DEV_CHAIN value must not replace the minted claim,
	// including when that value would not parse.
	for _, override := range []string{"hoodi", "not-a-chain"} {
		t.Run("auth on ignores chain override "+override, func(t *testing.T) {
			rig := test_utils.NewAuthTestRig(t)
			rig.ClaimMod = func(c *jwks_verifier.Claims) { c.ChainID = "1" }
			bootstrap := test_utils.NewLocalBootstrapServerWithRig(t, rig)
			bootstrap.SetForkResponse(map[string]any{
				"chain_id":    "mainnet",
				"fork_digest": "deadbeef",
				"future_fork": "",
			})

			cfg := rig.AppCfg(t)
			cfg.EnableAuth = true
			cfg.Chain = override
			cfg.RemoteBootstrapURL = bootstrap.URL()

			mgr, err := auth_token.New(t.Context(), log, cfg)
			require.NoError(t, err)
			_, err = mgr.Token(t.Context())
			require.NoError(t, err)
			require.True(t, mgr.IsEnabled())
			require.Equal(t, "mainnet", mgr.Chain().String())

			chainID := ""
			if c := mgr.OwnClaims(); c != nil {
				chainID = c.ChainID
			}
			require.Equal(t, "1", chainID)
			require.NoError(t, cfg.InitRuntime(t.Context(), log, chainID, "", "", "", nil))
			require.Equal(t, override, cfg.Chain)

			srv, err := forks.NewService(t.Context(), cfg, log, mgr)
			require.NoError(t, err)
			require.Equal(t, "mainnet", srv.AppChain().String())
			require.Equal(t, uint64(1), srv.AppChainID())
		})
	}
}

// The stream is off by default, and when enabled auth may be disabled only on
// a loopback bind (ADR-0011 exposure rule).
// requireUnset clears env vars for the duration of a subtest, so a default
// assertion cannot silently read a value inherited from the test process.
func requireUnset(t *testing.T, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if prev, ok := os.LookupEnv(k); ok {
			require.NoError(t, os.Unsetenv(k))
			t.Cleanup(func() { require.NoError(t, os.Setenv(k, prev)) })
		}
	}
}

func TestStreamValidation(t *testing.T) {
	base := func(t *testing.T) {
		t.Helper()
		t.Setenv("OPT_IDENTITY_LIBP2P_DIR", "./libid")
		t.Setenv("OPT_IDENTITY_MUMP2P_DIR", "./mump2pid")
		t.Setenv("OPT_AGENT_LIB_P2P_PORT", "5000")
		t.Setenv("OPT_AGENT_MUMP2P_PORT", "5001")
		t.Setenv("OPT_GATEWAY_CLUSTER_ID", "gw-cluster")
		t.Setenv("OPT_TELEMETRY_PORT", "8888")
	}

	t.Run("off by default", func(t *testing.T) {
		base(t)
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.False(t, cfg.StreamEnable)
		require.False(t, cfg.StreamPublishEnable)
		require.True(t, cfg.StreamRequireAuth)
		// Loopback by default: enabling the stream must not, on its own,
		// publish a consumer feed on every interface (ADR-0011 §Exposure).
		require.Equal(t, "127.0.0.1:9600", cfg.StreamAddr)
		require.Equal(t, "127.0.0.1:9601", cfg.StreamGRPCAddr)
		require.Equal(t, "127.0.0.1:9602", cfg.StreamPublishGRPCAddr)
	})

	t.Run("auth off on default bind allowed", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		t.Setenv("OPT_STREAM_REQUIRE_AUTH", "false")
		_, err := config.LoadConfig("")
		require.NoError(t, err)
	})

	t.Run("auth off on loopback allowed", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		t.Setenv("OPT_STREAM_REQUIRE_AUTH", "false")
		t.Setenv("OPT_STREAM_ADDR", "127.0.0.1:9600")
		t.Setenv("OPT_STREAM_GRPC_ADDR", "localhost:9601")
		_, err := config.LoadConfig("")
		require.NoError(t, err)
	})

	t.Run("auth off on exposed bind rejected", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		t.Setenv("OPT_STREAM_REQUIRE_AUTH", "false")
		t.Setenv("OPT_STREAM_ADDR", "0.0.0.0:9600")
		_, err := config.LoadConfig("")
		require.ErrorContains(t, err, "stream_require_auth=true")
	})

	t.Run("stream_only without stream_enable rejected", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ONLY", "true")
		_, err := config.LoadConfig("")
		require.ErrorContains(t, err, "stream_only requires stream_enable")
	})

	t.Run("stream_only with stream_enable allowed", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		t.Setenv("OPT_STREAM_ONLY", "true")
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.True(t, cfg.StreamOnly)
	})

	t.Run("stream_publish_enable rules", func(t *testing.T) {
		const publishAddrEnv = "OPT_STREAM_PUBLISH_GRPC_ADDR"
		const loopbackErr = "stream_publish_enable requires a loopback IP stream_publish_grpc_addr with a non-zero port"
		cases := []struct {
			name string
			env  map[string]string
			want string // empty means valid
		}{
			{"valid", nil, ""},
			{"needs stream_enable", map[string]string{"OPT_STREAM_ENABLE": "false"}, "stream_publish_enable requires stream_enable"},
			{"needs auth", map[string]string{"OPT_STREAM_REQUIRE_AUTH": "false"}, "stream_publish_enable requires stream_require_auth"},
			{"not with stream_only", map[string]string{"OPT_STREAM_ONLY": "true"}, "stream_only: false"},
			{"wildcard v4", map[string]string{publishAddrEnv: "0.0.0.0:9602"}, loopbackErr},
			{"empty host", map[string]string{publishAddrEnv: ":9602"}, loopbackErr},
			{"wildcard v6", map[string]string{publishAddrEnv: "[::]:9602"}, loopbackErr},
			{"hostname", map[string]string{publishAddrEnv: "localhost:9602"}, loopbackErr},
			{"empty value", map[string]string{publishAddrEnv: ""}, loopbackErr},
			{"port zero", map[string]string{publishAddrEnv: "127.0.0.1:0"}, loopbackErr},
			{"same as stream_addr", map[string]string{publishAddrEnv: "127.0.0.1:9600"}, "stream_publish_grpc_addr and stream_addr must differ"},
			{"same as stream_grpc_addr", map[string]string{publishAddrEnv: "127.0.0.1:9601"}, "stream_publish_grpc_addr and stream_grpc_addr must differ"},
			{"same as stream_grpc_addr in another IPv6 form", map[string]string{publishAddrEnv: "[::1]:9602", "OPT_STREAM_GRPC_ADDR": "[0:0:0:0:0:0:0:1]:9602"}, "stream_publish_grpc_addr and stream_grpc_addr must differ"},
			{"stream_grpc_addr wildcard on the same port", map[string]string{"OPT_STREAM_GRPC_ADDR": "0.0.0.0:9602"}, "stream_publish_grpc_addr and stream_grpc_addr must differ"},
			{"stream_addr empty host on the same port", map[string]string{"OPT_STREAM_ADDR": ":9602"}, "stream_publish_grpc_addr and stream_addr must differ"},
			{"public stream_grpc_addr", map[string]string{"OPT_STREAM_GRPC_ADDR": "0.0.0.0:9601"}, ""},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				base(t)
				t.Setenv("OPT_STREAM_ENABLE", "true")
				t.Setenv("OPT_STREAM_PUBLISH_ENABLE", "true")
				for k, v := range tc.env {
					t.Setenv(k, v)
				}
				cfg, err := config.LoadConfig("")
				if tc.want == "" {
					require.NoError(t, err)
					require.True(t, cfg.StreamPublishEnable)
					return
				}
				require.ErrorContains(t, err, tc.want)
				require.ErrorContains(t, err, "stream_publish")
			})
		}
	})

	t.Run("stream_publish_grpc_addr is not validated with publish off", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		t.Setenv("OPT_STREAM_PUBLISH_GRPC_ADDR", "0.0.0.0:9602")
		_, err := config.LoadConfig("")
		require.NoError(t, err)
	})

	t.Run("heartbeat on by default, may be disabled, never negative", func(t *testing.T) {
		base(t)
		requireUnset(t, "OPT_STREAM_HEARTBEAT_INTERVAL_SEC")
		t.Setenv("OPT_STREAM_ENABLE", "true")
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		// On by default: a stream that can starve silently is the failure this
		// exists to prevent, so it must not need opting in.
		require.Equal(t, 20, cfg.StreamHeartbeatIntervalSec)

		t.Setenv("OPT_STREAM_HEARTBEAT_INTERVAL_SEC", "0")
		cfg, err = config.LoadConfig("")
		require.NoError(t, err, "0 is a valid way to disable it")
		require.Zero(t, cfg.StreamHeartbeatIntervalSec, "0 must survive, not become the default")

		t.Setenv("OPT_STREAM_HEARTBEAT_INTERVAL_SEC", "-1")
		_, err = config.LoadConfig("")
		require.ErrorContains(t, err, "stream_heartbeat_interval_sec")
	})

	t.Run("keepalive min time defaults below the documented client interval", func(t *testing.T) {
		base(t)
		requireUnset(t, "OPT_STREAM_KEEPALIVE_MIN_TIME_SEC")
		t.Setenv("OPT_STREAM_ENABLE", "true")
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		// Consumers are told to ping every ~30s, so the accepted minimum has to
		// sit below that or they are GOAWAY'd for pinging too often.
		require.Equal(t, 20, cfg.StreamKeepaliveMinTimeSec)
	})

	t.Run("reauth interval defaults to 60", func(t *testing.T) {
		base(t)
		requireUnset(t, "OPT_STREAM_REAUTH_INTERVAL_SEC")
		t.Setenv("OPT_STREAM_ENABLE", "true")
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.Equal(t, 60, cfg.StreamReauthIntervalSec)
	})

	t.Run("a removed stream_reauth_mode setting still loads", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		_, err := config.LoadConfig(writeTempConfig(t, "stream_reauth_mode: bogus\n"))
		require.NoError(t, err)
	})

	t.Run("reauth interval rejects zero", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		t.Setenv("OPT_STREAM_REAUTH_INTERVAL_SEC", "0")
		_, err := config.LoadConfig("")
		require.ErrorContains(t, err, "stream_reauth_interval_sec")
	})

	t.Run("keepalive min time rejects zero", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_STREAM_ENABLE", "true")
		t.Setenv("OPT_STREAM_KEEPALIVE_MIN_TIME_SEC", "0")
		_, err := config.LoadConfig("")
		require.ErrorContains(t, err, "stream_keepalive_min_time_sec")
	})
}

func TestGatewayCredentialConfig(t *testing.T) {
	base := func(t *testing.T) {
		t.Helper()
		t.Setenv("OPT_IDENTITY_LIBP2P_DIR", t.TempDir())
		t.Setenv("OPT_IDENTITY_MUMP2P_DIR", t.TempDir())
		t.Setenv("OPT_AGENT_LIB_P2P_PORT", "5000")
		t.Setenv("OPT_AGENT_MUMP2P_PORT", "5001")
		t.Setenv("OPT_GATEWAY_CLUSTER_ID", "gw-cluster")
		t.Setenv("OPT_TELEMETRY_PORT", "8888")
	}

	// A missed env tag leaves JoinKey empty, which disables auth rather than erroring.
	// Nothing else stops DefaultGatewayID drifting from the tag it mirrors.
	t.Run("DefaultGatewayID matches the struct tag default", func(t *testing.T) {
		base(t)
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.Equal(t, config.DefaultGatewayID, cfg.GatewayID)
	})

	t.Run("join_key and enroll_cred_dir bind from env", func(t *testing.T) {
		base(t)
		dir := t.TempDir()
		t.Setenv("OPT_JOIN_KEY", "ojk_test_fromenv")
		t.Setenv("OPT_ENROLL_CRED_DIR", dir)
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.Equal(t, "ojk_test_fromenv", cfg.JoinKey)
		require.Equal(t, dir, cfg.EnrollCredDir)
		require.Equal(t, dir, cfg.EnrollmentDir())
	})

	t.Run("enrollment dir defaults to the mump2p identity dir", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_JOIN_KEY", "ojk_test_fromenv")
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.Equal(t, cfg.IdentityMumP2PDir, cfg.EnrollmentDir())
		require.DirExists(t, cfg.EnrollmentDir())
	})

	// Mutually exclusive on purpose: a half-migrated host must fail loudly rather
	// than silently authenticate with whichever credential wins a precedence rule.
	t.Run("api_key and join_key together are rejected", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_API_KEY", "ogw_test_secret")
		t.Setenv("OPT_JOIN_KEY", "ojk_test_secret")
		_, err := config.LoadConfig("")
		require.ErrorContains(t, err, "mutually exclusive")
	})

	t.Run("either credential alone is accepted", func(t *testing.T) {
		base(t)
		t.Setenv("OPT_API_KEY", "ogw_test_secret")
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.Equal(t, "ogw_test_secret", cfg.APIKey)
		require.Empty(t, cfg.JoinKey)
	})
}

const (
	loopbackTelemetry = "127.0.0.1:48123"
	tcp4              = "tcp4"
)

func TestTelemetryAddr(t *testing.T) {
	base := func(t *testing.T) {
		t.Helper()
		t.Setenv("OPT_IDENTITY_LIBP2P_DIR", "./libid")
		t.Setenv("OPT_IDENTITY_MUMP2P_DIR", "./mump2pid")
		t.Setenv("OPT_GATEWAY_CLUSTER_ID", "gw-cluster")
	}

	t.Run("defaults to all interfaces on 48123", func(t *testing.T) {
		base(t)
		requireUnset(t, "OPT_TELEMETRY_ADDR", "OPT_TELEMETRY_PORT")
		cfg, err := config.LoadConfig("")
		require.NoError(t, err)
		require.Empty(t, cfg.TelemetryAddr)
		require.Equal(t, ":48123", cfg.TelemetryListenAddr())
	})

	t.Run("yaml sets it and env overrides yaml", func(t *testing.T) {
		base(t)
		requireUnset(t, "OPT_TELEMETRY_ADDR")
		confPath := writeTempConfig(t, `telemetry_addr: "127.0.0.1"`)
		cfg, err := config.LoadConfig(confPath)
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1", cfg.TelemetryAddr)

		t.Setenv("OPT_TELEMETRY_ADDR", "::1")
		cfg, err = config.LoadConfig(confPath)
		require.NoError(t, err)
		require.Equal(t, "::1", cfg.TelemetryAddr)
	})

	for _, addr := range []string{"", "0.0.0.0", "::", "127.0.0.1", "::1", "localhost", "LOCALHOST"} {
		t.Run("accepts "+addr, func(t *testing.T) {
			base(t)
			t.Setenv("OPT_TELEMETRY_ADDR", addr)
			_, err := config.LoadConfig("")
			require.NoError(t, err)
		})
	}
	for _, addr := range []string{loopbackTelemetry, "[::1]", "not a host", "http://x"} {
		t.Run("rejects "+addr, func(t *testing.T) {
			base(t)
			t.Setenv("OPT_TELEMETRY_ADDR", addr)
			_, err := config.LoadConfig("")
			require.ErrorContains(t, err, "telemetry_addr")
		})
	}
}

func TestTelemetryListenAndLocalTarget(t *testing.T) {
	for _, tc := range []struct {
		addr, listen, network, target string
	}{
		{"", ":48123", tcp4, loopbackTelemetry},
		{"0.0.0.0", "0.0.0.0:48123", tcp4, loopbackTelemetry},
		{"localhost", loopbackTelemetry, tcp4, loopbackTelemetry},
		{"Localhost", loopbackTelemetry, tcp4, loopbackTelemetry},
		{"127.0.0.1", loopbackTelemetry, tcp4, loopbackTelemetry},
		{"10.0.0.5", "10.0.0.5:48123", tcp4, "10.0.0.5:48123"},
		{"::", "[::]:48123", "tcp", loopbackTelemetry},
		{"::1", "[::1]:48123", "tcp6", "[::1]:48123"},
		{"fd00::5", "[fd00::5]:48123", "tcp6", "[fd00::5]:48123"},
	} {
		t.Run(tc.addr, func(t *testing.T) {
			cfg := &config.AppConfig{TelemetryAddr: tc.addr, TelemetryPort: 48123}
			require.Equal(t, tc.listen, cfg.TelemetryListenAddr())
			require.Equal(t, tc.network, cfg.TelemetryListenNetwork())
			require.Equal(t, tc.target, cfg.TelemetryLocalTarget())
		})
	}
}

// Each accepted address must actually bind with the network we pick, and the
// self-scrape target must reach it.
func TestTelemetryBindReachesLocalTarget(t *testing.T) {
	for _, addr := range []string{"", "0.0.0.0", "127.0.0.1", "localhost", "::", "::1"} {
		t.Run(addr, func(t *testing.T) {
			cfg := &config.AppConfig{TelemetryAddr: addr}
			if cfg.TelemetryListenNetwork() != tcp4 {
				probe, err := net.Listen("tcp6", "[::1]:0")
				if err != nil {
					t.Skipf("no IPv6 on this host: %v", err)
				}
				_ = probe.Close()
			}
			ln, err := net.Listen(cfg.TelemetryListenNetwork(), cfg.TelemetryListenAddr())
			require.NoError(t, err)
			t.Cleanup(func() { _ = ln.Close() })
			cfg.TelemetryPort = ln.Addr().(*net.TCPAddr).Port

			conn, err := net.Dial("tcp", cfg.TelemetryLocalTarget())
			require.NoError(t, err)
			_ = conn.Close()
		})
	}
}

func TestGetVersion_UsesBuildVersionOverride(t *testing.T) {
	orig := config.BuildVersion
	t.Cleanup(func() { config.BuildVersion = orig })

	config.BuildVersion = ""
	require.Equal(t, version.GetVersion(), config.GetVersion())

	config.BuildVersion = "v2.0.0"
	require.Equal(t, "v2.0.0", config.GetVersion())

	config.BuildVersion = "v2.0.0-rc1+dirty"
	require.Equal(t, "v2.0.0-rc1", config.GetVersion())

	config.BuildVersion = "   "
	require.Equal(t, version.GetVersion(), config.GetVersion())
}
