package collie

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const collieTestEnvIsolatedFlag = "COLLIE_TEST_ENV_ISOLATED"

// collieTestSubprocessEnvKeys lists ONLY the explicit child-process re-exec
// helper environment variables used by tests in this package (plus the
// already-isolated marker set by the parent TestMain). Top-level opt-in test
// switches such as COLLIE_TEST_WINDOWS_CODEX are intentionally excluded so
// they can never bypass host environment isolation.
var collieTestSubprocessEnvKeys = []string{
	collieTestEnvIsolatedFlag,
	"COLLIE_TEST_APPROVAL_CLI",
	"COLLIE_TEST_CLI_NOPROXY_CHILD",
	"COLLIE_TEST_HUB_LOCK_MODE",
	"COLLIE_TEST_HUMAN_RECEIPT_DB",
	"COLLIE_TEST_LISTEN_ADDR",
	"COLLIE_TEST_MAIN_SUBPROCESS",
	"COLLIE_TEST_PANE_HELPER",
	"COLLIE_TEST_PEER_RECEIPT_EXIT_DB",
	"COLLIE_TEST_QUEUE_SEND_CHILD",
	"COLLIE_TEST_ROUTER_TURN_DIR",
}

func isCollieTestSubprocess() bool {
	for _, k := range collieTestSubprocessEnvKeys {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

// isolateTestProcessEnv strips all inherited host COLLIE_* (except COLLIE_TEST_*)
// and HERDR_* environment variables, binds COLLIE_HOME to a fresh empty temp
// directory, and pins HERDR_SOCKET_PATH / HERDR_CLIENT_SOCKET_PATH inside that
// isolated directory so running bare `go test` inside a live Collie worker or
// host shell can never connect to the host Hub (`~/.collie`) or live herdr
// socket (`~/.config/herdr/herdr.sock`).
func isolateTestProcessEnv() func() {
	if isCollieTestSubprocess() {
		return func() {}
	}
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" || strings.HasPrefix(k, "COLLIE_TEST_") {
			continue
		}
		if strings.HasPrefix(k, "COLLIE_") || strings.HasPrefix(k, "HERDR_") {
			_ = os.Unsetenv(k)
		}
	}
	tmpHome, err := os.MkdirTemp("", "collie-test-home-*")
	if err != nil {
		fallbackHome := "/nonexistent-collie-test-home"
		fallbackSock := filepath.Join(fallbackHome, "herdr.sock")
		_ = os.Setenv("COLLIE_HOME", fallbackHome)
		_ = os.Setenv("HERDR_SOCKET_PATH", fallbackSock)
		_ = os.Setenv("HERDR_CLIENT_SOCKET_PATH", fallbackSock)
		_ = os.Setenv(collieTestEnvIsolatedFlag, "1")
		return func() {}
	}
	isoSock := filepath.Join(tmpHome, "herdr.sock")
	_ = os.Setenv("COLLIE_HOME", tmpHome)
	_ = os.Setenv("HERDR_SOCKET_PATH", isoSock)
	_ = os.Setenv("HERDR_CLIENT_SOCKET_PATH", isoSock)
	_ = os.Setenv(collieTestEnvIsolatedFlag, "1")
	return func() {
		_ = os.RemoveAll(tmpHome)
	}
}

func TestMain(m *testing.M) {
	// Allow isolated-herdr tests to re-exec the test binary directly as
	// `_herdr-guard` (identical to the production `collie _herdr-guard` path).
	if len(os.Args) > 1 && os.Args[1] == "_herdr-guard" {
		runHerdrGuard(os.Args[2:])
		return
	}
	cleanupEnv := isolateTestProcessEnv()
	// Keep unit tests hermetic and fast: never probe real host CLIs (`agy models`),
	// never spawn real host `herdr server` daemons, and skip artificial auth/pair
	// brute-force sleep delays. Dedicated tests (`defaults_test.go`,
	// `herdr_selfheal_test.go`, `isolated_herdr_test.go`) explicitly exercise
	// those paths with stubs or supervised child processes.
	detectInitialSettingsFn = func(_ *Server, home string) Settings {
		return defaultSettings(home)
	}
	startHerdrServerFn = func(herdrStartRequest) bool { return false }
	setFindWindowsCodex(func(string) (windowsCodexInstallation, error) {
		return windowsCodexInstallation{}, errors.New("disabled during unit tests")
	})
	authFailDelay = 0
	pairFailDelay = 0
	code := m.Run()
	cleanupEnv()
	os.Exit(code)
}
