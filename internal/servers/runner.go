package servers

import (
	"bufio"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"plumelauncher/internal/launch"
)

// RunnerCallbacks receives real-time server process lifecycle and log updates.
type RunnerCallbacks struct {
	OnState func(serverID string, state ServerState, errMsg string)
	OnLog   func(serverID, level, line string)
}

type runningServer struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{}
	mu    sync.Mutex
	ready bool
}

// Runner supervises local Minecraft server child processes with interactive stdin console.
type Runner struct {
	mu      sync.Mutex
	procs   map[string]*runningServer
	cb      RunnerCallbacks
	stopDur time.Duration
}

// NewRunner constructs a server Runner.
func NewRunner(cb RunnerCallbacks) *Runner {
	return &Runner{
		procs:   make(map[string]*runningServer),
		cb:      cb,
		stopDur: 15 * time.Second,
	}
}

// BuildServerArgs builds the JVM arguments for launching a Minecraft server.
func BuildServerArgs(srv *Server) ([]string, error) {
	if srv == nil {
		return nil, fmt.Errorf("server is nil")
	}
	if !srv.Config.EULAAccepted {
		return nil, fmt.Errorf("Mojang EULA must be accepted before starting the server")
	}
	args := make([]string, 0, 12)
	if srv.Config.MinRamMB > 0 {
		args = append(args, fmt.Sprintf("-Xms%dM", srv.Config.MinRamMB))
	}
	if srv.Config.MaxRamMB > 0 {
		args = append(args, fmt.Sprintf("-Xmx%dM", srv.Config.MaxRamMB))
	}
	if strings.TrimSpace(srv.Config.JVMArgs) != "" {
		args = append(args, launch.SanitizeJvmArgs(launch.ParseArgumentString(srv.Config.JVMArgs))...)
	}
	switch {
	case srv.ArgsFile != "":
		args = append(args, "@"+filepath.FromSlash(srv.ArgsFile), "nogui")
	case srv.LaunchJar != "":
		args = append(args, "-jar", srv.LaunchJar, "nogui")
	default:
		return nil, fmt.Errorf("server is not installed yet")
	}
	return args, nil
}

// Start launches the server process and begins streaming logs.
func (r *Runner) Start(srv *Server, serverDir, javaPath string) error {
	if javaPath == "" {
		return fmt.Errorf("Java runtime path is required")
	}
	args, err := BuildServerArgs(srv)
	if err != nil {
		return err
	}

	r.mu.Lock()
	if _, active := r.procs[srv.ID]; active {
		r.mu.Unlock()
		return fmt.Errorf("server is already running")
	}

	cmd := exec.Command(javaPath, args...)
	cmd.Dir = serverDir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		r.mu.Unlock()
		return fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		r.mu.Unlock()
		return fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		r.mu.Unlock()
		return fmt.Errorf("stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		r.mu.Unlock()
		return fmt.Errorf("start server process: %w", err)
	}

	rs := &runningServer{
		cmd:   cmd,
		stdin: stdin,
		done:  make(chan struct{}),
	}
	r.procs[srv.ID] = rs
	r.mu.Unlock()

	r.emitState(srv.ID, StateStarting, "")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		r.streamPipe(srv.ID, rs, stdout, "INFO")
	}()
	go func() {
		defer wg.Done()
		r.streamPipe(srv.ID, rs, stderr, "ERROR")
	}()

	go func() {
		wg.Wait()
		waitErr := cmd.Wait()
		r.mu.Lock()
		delete(r.procs, srv.ID)
		r.mu.Unlock()
		close(rs.done)
		if waitErr != nil {
			r.emitState(srv.ID, StateCrashed, waitErr.Error())
		} else {
			r.emitState(srv.ID, StateStopped, "")
		}
	}()
	return nil
}

func (r *Runner) streamPipe(serverID string, rs *runningServer, pipe io.Reader, defaultLevel string) {
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		level := defaultLevel
		if strings.Contains(line, "/WARN]") || strings.Contains(line, "WARN:") {
			level = "WARN"
		} else if strings.Contains(line, "/ERROR]") || strings.Contains(line, "FATAL") {
			level = "ERROR"
		}
		if r.cb.OnLog != nil {
			r.cb.OnLog(serverID, level, line)
		}
		if strings.Contains(line, "Done (") && strings.Contains(line, "For help, type") {
			rs.mu.Lock()
			if !rs.ready {
				rs.ready = true
				rs.mu.Unlock()
				r.emitState(serverID, StateRunning, "")
			} else {
				rs.mu.Unlock()
			}
		}
	}
}

// SendCommand writes a single command line to the running server's stdin.
func (r *Runner) SendCommand(serverID, command string) error {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil
	}
	r.mu.Lock()
	rs, ok := r.procs[serverID]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("server is not running")
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if _, err := io.WriteString(rs.stdin, command+"\n"); err != nil {
		return fmt.Errorf("send command: %w", err)
	}
	if r.cb.OnLog != nil {
		r.cb.OnLog(serverID, "INFO", "> "+command)
	}
	return nil
}

// Stop gracefully stops a running server by sending "stop" to stdin, then kills if it times out.
func (r *Runner) Stop(serverID string) error {
	r.mu.Lock()
	rs, ok := r.procs[serverID]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("server is not running")
	}
	r.emitState(serverID, StateStopping, "")
	rs.mu.Lock()
	_, _ = io.WriteString(rs.stdin, "stop\n")
	rs.mu.Unlock()

	select {
	case <-rs.done:
		return nil
	case <-time.After(r.stopDur):
		if rs.cmd.Process != nil {
			_ = rs.cmd.Process.Kill()
		}
		<-rs.done
		return nil
	}
}

// IsRunning reports whether the specified server currently has an active process.
func (r *Runner) IsRunning(serverID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.procs[serverID]
	return ok
}

// HasRunning reports whether any local server is currently running.
func (r *Runner) HasRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.procs) > 0
}

// RunningCount returns the number of currently running local servers.
func (r *Runner) RunningCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.procs)
}

// StopAll gracefully stops all running servers in parallel.
func (r *Runner) StopAll() {
	r.mu.Lock()
	ids := make([]string, 0, len(r.procs))
	for id := range r.procs {
		ids = append(ids, id)
	}
	r.mu.Unlock()

	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(serverID string) {
			defer wg.Done()
			_ = r.Stop(serverID)
		}(id)
	}
	wg.Wait()
}

func (r *Runner) emitState(serverID string, state ServerState, errMsg string) {
	if r.cb.OnState != nil {
		r.cb.OnState(serverID, state, errMsg)
	}
}
