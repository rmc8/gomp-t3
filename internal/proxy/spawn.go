package proxy

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rmc8/gomp-t3/internal/cli"
	"github.com/rmc8/gomp-t3/internal/doctor"
	"github.com/rmc8/gomp-t3/internal/frames"
	"github.com/rmc8/gomp-t3/internal/modelcatalog"
	"github.com/rmc8/gomp-t3/internal/symlink"
	"github.com/rmc8/gomp-t3/internal/version"
)

type SpawnOptions struct {
	T3ExtensionPath string
}

type childStdin struct {
	mu    sync.Mutex
	w     *os.File
	close sync.Once
	errCb func(error)
}

func (c *childStdin) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, err := c.w.Write(p)
	if err != nil && c.errCb != nil {
		c.errCb(err)
	}
	return n, err
}

func (c *childStdin) Close() error {
	var err error
	c.close.Do(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		err = c.w.Close()
	})
	return err
}

func setEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key := entry
		if idx := strings.Index(entry, "="); idx >= 0 {
			key = entry[:idx]
		}
		if _, overridden := overrides[key]; overridden {
			continue
		}
		out = append(out, entry)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

// SpawnAndProxy spawns the omp child and proxies stdio. It returns the
// process exit code for normal exits; a child terminated by a signal
// re-raises that signal on the current process.
func SpawnAndProxy(ompArgs []string, options SpawnOptions) int {
	ompPath, err := resolveOmp()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[gomp-t3] %s\n", err.Error())
		return 1
	}
	_ = symlink.SetupSessionSymlink(true)

	doc := doctor.New(doctor.DoctorOptions{ShimVersion: version.Version})
	models := modelcatalog.New(func(err error) { doc.ReportDiscoveryFailure(err) })
	models.Prewarm(ompPath)

	env := setEnv(os.Environ(), map[string]string{
		"PI_CODING_AGENT_DIR": frames.OmpAgentDir(),
	})
	if options.T3ExtensionPath != "" {
		env = setEnv(env, map[string]string{
			"T3_PI_MCP_EXTENSION_PATH": options.T3ExtensionPath,
		})
	}

	childInR, childInW, err := os.Pipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[gomp-t3] Failed to spawn omp child process (%s): %s\n", ompPath, err.Error())
		return 1
	}
	childOutR, childOutW, err := os.Pipe()
	if err != nil {
		_ = childInR.Close()
		_ = childInW.Close()
		fmt.Fprintf(os.Stderr, "[gomp-t3] Failed to spawn omp child process (%s): %s\n", ompPath, err.Error())
		return 1
	}
	cmd := exec.Command(ompPath, ompArgs...)
	cmd.Stdin = childInR
	cmd.Stdout = childOutW
	cmd.Stderr = os.Stderr
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		_ = childInR.Close()
		_ = childInW.Close()
		_ = childOutR.Close()
		_ = childOutW.Close()
		fmt.Fprintf(os.Stderr, "[gomp-t3] Failed to spawn omp child process (%s): %s\n", ompPath, err.Error())
		return 1
	}
	_ = childInR.Close()
	_ = childOutW.Close()

	stdin := &childStdin{w: childInW}
	stdin.errCb = func(err error) {
		fmt.Fprintf(os.Stderr, "[gomp-t3] omp stdin write failed (window cancel or late frame): %s\n", err.Error())
	}
	pipeline := NewPipeline(Options{
		ClientIn:     os.Stdin,
		ClientOut:    os.Stdout,
		ChildIn:      stdin,
		ChildOut:     childOutR,
		Doctor:       doc,
		ModelManager: models,
		OmpPath:      ompPath,
		ShimVersion:  version.Version,
	})
	doc.Init(ompPath, "", "")
	pipeline.Start()

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	close(done)
	signal.Stop(sigCh)
	pipeline.Stop()
	_ = childOutR.Close()
	_ = stdin.Close()

	if waitErr != nil {
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				sig := ws.Signal()
				signal.Reset(sig)
				_ = syscall.Kill(os.Getpid(), sig)
				timeSleepShort()
				return 128 + int(sig)
			}
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

func resolveOmp() (string, error) {
	return cli.ResolveOmpPath()
}

func timeSleepShort() {
	time.Sleep(50 * time.Millisecond)
}
