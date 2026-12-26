package collie

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const collieTestEnvIsolatedFlag = "COLLIE_TEST_ENV_ISOLATED"

func isCollieTestSubprocess() bool {
	if os.Getenv(collieTestEnvIsolatedFlag) == "1" {
		return true
	}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "COLLIE_TEST_") {
			return true
		}
	}
	return false
}

// isolateTestProcessEnv strips all inherited host COLLIE_* (except COLLIE_TEST_*)
// and HERDR_* environment variables and binds COLLIE_HOME to a fresh empty temp
// directory so running bare `go test` inside a live Collie worker or host shell
// can never connect to the host Hub or live herdr socket (including `~/.collie`
// fallbacks).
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
		_ = os.Setenv("COLLIE_HOME", "/nonexistent-collie-test-home")
		_ = os.Setenv(collieTestEnvIsolatedFlag, "1")
		return func() {}
	}
	_ = os.Setenv("COLLIE_HOME", tmpHome)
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
