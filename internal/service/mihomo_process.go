package service

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// MihomoProcess 管理 mihomo 子進程：同進程組啟動、健康檢查、自動重啟、graceful 關閉。
// 單一容器模式下由 proxy-gateway 主進程直接 spawn，統一生命週期。
type MihomoProcess struct {
	binaryPath    string
	configPath    string
	controllerURL string

	mu      sync.Mutex
	cmd     *exec.Cmd
	ctx     context.Context
	cancel  context.CancelFunc
	stopped bool
}

// NewMihomoProcess 建立 mihomo 子進程管理器。
func NewMihomoProcess(binary, configPath, controllerURL string) *MihomoProcess {
	return &MihomoProcess{
		binaryPath:    binary,
		configPath:    configPath,
		controllerURL: controllerURL,
	}
}

// Start 啟動 mihomo 子進程：最多重試 3 次（5s/10s/30s backoff），
// 每次啟動後輪詢 controller /version 直到健康（timeout 30s）才視為成功。
func (m *MihomoProcess) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.ctx != nil {
		return fmt.Errorf("mihomo process already started")
	}

	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.stopped = false

	backoffs := []time.Duration{5 * time.Second, 10 * time.Second, 30 * time.Second}
	maxRetries := len(backoffs)

	for i := 0; i < maxRetries; i++ {
		if err := m.doStart(); err != nil {
			log.Printf("mihomo start attempt %d failed: %v", i+1, err)
			if i == maxRetries-1 {
				return fmt.Errorf("failed to start mihomo after %d attempts: %w", maxRetries, err)
			}
			time.Sleep(backoffs[i])
			continue
		}
		if err := m.waitHealthy(30 * time.Second); err != nil {
			log.Printf("mihomo health check failed: %v", err)
			m.stopProcess()
			if i == maxRetries-1 {
				return fmt.Errorf("mihomo unhealthy after %d attempts: %w", maxRetries, err)
			}
			time.Sleep(backoffs[i])
			continue
		}
		log.Printf("mihomo started successfully (pid=%d)", m.cmd.Process.Pid)
		go m.monitor()
		return nil
	}
	return fmt.Errorf("unreachable")
}

func (m *MihomoProcess) doStart() error {
	if _, err := os.Stat(m.configPath); os.IsNotExist(err) {
		return fmt.Errorf("config file %s not found", m.configPath)
	}

	cmd := exec.CommandContext(m.ctx, m.binaryPath, "-f", m.configPath)
	cmd.Stdout = log.Writer()
	cmd.Stderr = log.Writer()
	cmd.Env = os.Environ()

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start mihomo command failed: %w", err)
	}
	m.cmd = cmd
	return nil
}

func (m *MihomoProcess) waitHealthy(timeout time.Duration) error {
	client := &http.Client{Timeout: 5 * time.Second}
	url := m.controllerURL + "/version"
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for time.Now().Before(deadline) {
		select {
		case <-m.ctx.Done():
			return fmt.Errorf("context cancelled")
		case <-ticker.C:
			resp, err := client.Get(url)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("timeout waiting for mihomo healthy")
}

func (m *MihomoProcess) monitor() {
	for {
		select {
		case <-m.ctx.Done():
			return
		default:
		}

		err := m.cmd.Wait()
		m.mu.Lock()
		stopped := m.stopped
		m.mu.Unlock()

		if stopped {
			log.Println("mihomo process stopped intentionally")
			return
		}

		log.Printf("mihomo process exited unexpectedly: %v, restarting...", err)
		if err := m.doStart(); err != nil {
			log.Printf("mihomo restart failed: %v, retry after 5s", err)
			time.Sleep(5 * time.Second)
			continue
		}
		if err := m.waitHealthy(30 * time.Second); err != nil {
			log.Printf("mihomo restarted but unhealthy: %v, retry", err)
			m.stopProcess()
			time.Sleep(5 * time.Second)
			continue
		}
		log.Printf("mihomo restarted successfully (pid=%d)", m.cmd.Process.Pid)
	}
}

func (m *MihomoProcess) stopProcess() {
	if m.cmd == nil || m.cmd.Process == nil {
		return
	}
	if err := m.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		log.Printf("mihomo SIGTERM error: %v", err)
	}
	select {
	case <-time.After(5 * time.Second):
		if err := m.cmd.Process.Kill(); err != nil {
			log.Printf("mihomo SIGKILL error: %v", err)
		}
	case <-m.ctx.Done():
		_ = m.cmd.Process.Kill()
	}
}

// Stop 停止 mihomo 子進程：取消 context（讓 monitor 退出）、SIGTERM、等待退出、超時 SIGKILL。
func (m *MihomoProcess) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx == nil {
		return
	}
	m.stopped = true
	m.cancel()
	m.stopProcess()
	if m.cmd != nil {
		_ = m.cmd.Wait()
	}
	log.Println("mihomo process stopped")
}