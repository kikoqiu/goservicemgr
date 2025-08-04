package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

// ServiceConfig 定义了 service.json 的结构
type ServiceConfig struct {
	ServiceID          string   `json:"serviceId"`
	ServiceDisplayName string   `json:"serviceDisplayName"`
	ProgramPath        string   `json:"programPath"`
	WorkingDirectory   string   `json:"workingDirectory,omitempty"`
	Args               []string `json:"args,omitempty"`
	Env                []string `json:"env,omitempty"`
	EnableLog          bool     `json:"enableLog"`
	RestartRetries     int      `json:"restartRetries,omitempty"`
	ShutdownTimeoutSec int      `json:"shutdownTimeoutSec,omitempty"`
}

// monthlyLogWriter
type monthlyLogWriter struct {
	mu           sync.Mutex
	logDir       string
	logFile      *os.File
	currentYear  int
	currentMonth time.Month
}

func NewMonthlyLogWriter(logDir string) (*monthlyLogWriter, error) {
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}
	writer := &monthlyLogWriter{
		logDir: logDir,
	}
	if err := writer.rotate(); err != nil {
		return nil, err
	}
	return writer, nil
}

func (w *monthlyLogWriter) Write(p []byte) (n int, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if now.Year() != w.currentYear || now.Month() != w.currentMonth {
		if err := w.rotate(); err != nil {
			log.Printf("ERROR: Failed to rotate log file: %v", err)
			if w.logFile != nil {
				return w.logFile.Write(p)
			}
			return 0, err
		}
	}
	if w.logFile == nil {
		return 0, os.ErrClosed
	}
	return w.logFile.Write(p)
}

func (w *monthlyLogWriter) rotate() error {
	now := time.Now()
	if w.logFile != nil {
		oldFileName := w.logFile.Name()
		w.logFile.Close()
		w.logFile = nil
		go func(filePath string) {
			log.Printf("Attempting to compress old log file: %s", filePath)
			if err := compressLogFile(filePath); err != nil {
				log.Printf("ERROR: Failed to compress log file %s: %v", filePath, err)
			} else {
				log.Printf("Successfully compressed and removed old log file: %s", filePath)
			}
		}(oldFileName)
	}
	logFileName := fmt.Sprintf("log-%d-%02d.log", now.Year(), now.Month())
	logFilePath := filepath.Join(w.logDir, logFileName)
	file, err := os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("failed to open new log file %s: %w", logFilePath, err)
	}
	w.logFile = file
	w.currentYear = now.Year()
	w.currentMonth = now.Month()
	log.Printf("Logging to new file: %s", logFilePath)
	return nil
}

func (w *monthlyLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.logFile != nil {
		err := w.logFile.Close()
		w.logFile = nil
		return err
	}
	return nil
}

func compressLogFile(sourcePath string) error {
	zipPath := sourcePath + ".zip"
	zipFile, err := os.Create(zipPath)
	if err != nil {
		return fmt.Errorf("failed to create zip file %s: %w", zipPath, err)
	}
	defer zipFile.Close()
	zipWriter := zip.NewWriter(zipFile)
	defer zipWriter.Close()
	sourceFile, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("failed to open source log file %s: %w", sourcePath, err)
	}
	defer sourceFile.Close()
	info, err := sourceFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to get file info for %s: %w", sourcePath, err)
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return fmt.Errorf("failed to create zip header for %s: %w", sourcePath, err)
	}
	header.Name = filepath.Base(sourcePath)
	header.Method = zip.Deflate
	writer, err := zipWriter.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("failed to create writer in zip file for %s: %w", sourcePath, err)
	}
	_, err = io.Copy(writer, sourceFile)
	sourceFile.Close()
	zipWriter.Close()
	zipFile.Close()
	if err != nil {
		os.Remove(zipPath)
		return fmt.Errorf("failed to copy content to zip for %s: %w", sourcePath, err)
	}
	return os.Remove(sourcePath)
}

// winService 定义了我们的服务结构
type winService struct {
	config     ServiceConfig
	cmd        *exec.Cmd
	logWriter  io.WriteCloser
	elog       *eventlog.Log // **FIXED**: Dedicated event log instance
	mu         sync.Mutex
	isStopping bool
}

// Execute 是服务的入口点
func (s *winService) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (ssec bool, errno uint32) {
	changes <- svc.Status{State: svc.StartPending}

	// **FIXED**: 初始化日志系统
	var err error
	s.elog, err = eventlog.Open(s.config.ServiceID)
	if err != nil {
		// 如果事件日志打开失败，服务依然可以运行，只是无法写入Windows事件
		log.Printf("WARNING: Could not open event log: %v", err)
	}
	if s.elog != nil {
		defer s.elog.Close()
	}

	if s.config.EnableLog {
		targetDir := filepath.Dir(s.config.ProgramPath)
		logDir := filepath.Join(targetDir, "servicelog")
		s.logWriter, err = NewMonthlyLogWriter(logDir)
		if err != nil {
			log.Printf("FATAL: Failed to initialize log writer: %v. Service will run without file logging.", err)
			s.elog.Error(1001, fmt.Sprintf("Failed to initialize file logger: %v", err))
		} else {
			log.SetOutput(s.logWriter) // 只将标准日志重定向到文件
			defer s.logWriter.Close()
		}
	}

	startMsg := fmt.Sprintf("Service [%s] starting...", s.config.ServiceDisplayName)
	log.Println(startMsg)
	s.elog.Info(1, startMsg)
	log.Printf("Using configuration: %+v", s.config)

	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	s.manageProcess(r, changes) // 启动并管理子进程

	stopMsg := fmt.Sprintf("Service [%s] stopped.", s.config.ServiceDisplayName)
	log.Println(stopMsg)
	s.elog.Info(2, stopMsg)

	changes <- svc.Status{State: svc.Stopped}
	return
}

// manageProcess 包含启动、监控和重启子进程的循环
func (s *winService) manageProcess(r <-chan svc.ChangeRequest, changes chan<- svc.Status) {
	stopSignal := make(chan bool, 1)
	go func() {
		for req := range r {
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s.mu.Lock()
				s.isStopping = true
				s.mu.Unlock()
				stopSignal <- true
				close(stopSignal)
				return
			default:
				log.Printf("Unexpected control request #%d", req)
			}
		}
	}()

	retries := s.config.RestartRetries
	if retries < 0 {
		retries = 0
	}

	for i := 0; i <= retries; i++ {
		select {
		case <-stopSignal:
			log.Println("Stop signal received, will not start/restart process.")
			return
		default:
		}

		if i > 0 {
			log.Printf("Restarting process, attempt %d of %d...", i, retries)
			time.Sleep(2 * time.Second)
		}

		s.cmd = exec.Command(s.config.ProgramPath, s.config.Args...)
		s.cmd.Dir = s.config.WorkingDirectory
		s.cmd.Env = append(os.Environ(), s.config.Env...)
		s.cmd.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}

		if s.logWriter != nil {
			s.cmd.Stdout = s.logWriter
			s.cmd.Stderr = s.logWriter
		}

		if err := s.cmd.Start(); err != nil {
			log.Printf("ERROR: Failed to start program: %v", err)
			s.elog.Error(1002, fmt.Sprintf("Failed to start program: %v", err))
			continue
		}
		log.Printf("Program started with PID %d. Working directory: %s", s.cmd.Process.Pid, s.cmd.Dir)

		waitChan := make(chan error, 1)
		go func() {
			waitChan <- s.cmd.Wait()
		}()

		select {
		case err := <-waitChan:
			s.mu.Lock()
			isStopping := s.isStopping
			s.mu.Unlock()
			if isStopping {
				log.Println("Program exited after stop request was sent. Considered a graceful shutdown.")
				return
			}
			errMsg := fmt.Sprintf("WARNING: Program exited unexpectedly with error: %v", err)
			log.Println(errMsg)
			s.elog.Warning(1003, errMsg)
		case <-stopSignal:
			log.Println("Stop request received, attempting graceful shutdown...")
			changes <- svc.Status{State: svc.StopPending}

			// **FIXED**: Correct function call for graceful shutdown
			err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(s.cmd.Process.Pid))
			if err != nil {
				log.Printf("WARNING: Failed to send graceful shutdown signal: %v. Will fall back to kill.", err)
			}
			timeout := time.Duration(s.config.ShutdownTimeoutSec) * time.Second
			if timeout <= 0 {
				timeout = 10 * time.Second
			}
			select {
			case <-time.After(timeout):
				log.Printf("WARNING: Program did not exit within %v, forcing kill.", timeout)
				s.cmd.Process.Kill()
			case <-waitChan:
				log.Println("Program exited gracefully after receiving shutdown signal.")
			}
			return
		}
	}
	fatalMsg := fmt.Sprintf("FATAL: Program has failed and exceeded restart retries (%d). Service is stopping.", retries)
	log.Println(fatalMsg)
	s.elog.Error(1004, fatalMsg)
}

// generateHash 创建一个短哈希字符串
func generateHash(s string) string {
	h := fnv.New32a()
	h.Write([]byte(s))
	return strconv.FormatUint(uint64(h.Sum32()), 36)
}

// getServiceConfig 根据目标程序路径找到并解析 service.json
func getServiceConfig(targetPath string) (*ServiceConfig, string, error) {
	absTargetPath, err := filepath.Abs(targetPath)
	if err != nil {
		return nil, "", fmt.Errorf("failed to get absolute path for target: %w", err)
	}
	configPath := filepath.Join(filepath.Dir(absTargetPath), "service.json")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return nil, configPath, fmt.Errorf("configuration file not found at %s. Please run 'install' first", configPath)
	}
	file, err := os.Open(configPath)
	if err != nil {
		return nil, configPath, fmt.Errorf("failed to open config file: %w", err)
	}
	defer file.Close()
	var config ServiceConfig
	decoder := json.NewDecoder(file)
	if err := decoder.Decode(&config); err != nil {
		return nil, configPath, fmt.Errorf("failed to parse config file: %w", err)
	}
	return &config, configPath, nil
}

// main 函数入口
func main() {
	isInteractive, err := svc.IsAnInteractiveSession()
	if err != nil {
		log.Fatalf("Failed to determine session type: %v", err)
	}

	if !isInteractive {
		// 作为服务运行
		if len(os.Args) < 2 {
			log.Fatal("FATAL: Config path argument is missing when running as a service.")
		}
		configPath := os.Args[1]
		file, err := os.Open(configPath)
		if err != nil {
			log.Fatalf("FATAL: Could not open config file %s: %v", configPath, err)
		}
		var config ServiceConfig
		if err := json.NewDecoder(file).Decode(&config); err != nil {
			file.Close()
			log.Fatalf("FATAL: Could not parse config file %s: %v", configPath, err)
		}
		file.Close()
		err = svc.Run(config.ServiceID, &winService{config: config})
		if err != nil {
			log.Fatalf("Service [%s] failed: %v", config.ServiceID, err)
		}
		return
	}

	// 从命令行运行
	handleCommandLine()
}

// handleCommandLine 处理所有命令行参数
func handleCommandLine() {
	if len(os.Args) < 2 {
		printHelp()
		return
	}
	cmd := strings.ToLower(os.Args[1])
	var targetPath string
	if len(os.Args) > 2 {
		targetPath = os.Args[2]
	} else if cmd != "h" && cmd != "help" {
		fmt.Println("Error: Missing target program path.")
		printHelp()
		return
	}

	switch cmd {
	case "i", "install":
		installService(targetPath)
	case "u", "uninstall":
		uninstallService(targetPath)
	case "s", "stop":
		controlServiceStop(targetPath)
	case "start":
		controlServiceStart(targetPath)
	case "r", "restart":
		config, _, err := getServiceConfig(targetPath)
		if err != nil {
			log.Fatalf("ERROR: %v", err)
		}
		fmt.Printf("Sending restart command to '%s'...\n", config.ServiceDisplayName)
		controlServiceStop(targetPath)
		// 优雅关闭可能需要时间
		timeout := time.Duration(config.ShutdownTimeoutSec)*time.Second + 2*time.Second
		fmt.Printf("Waiting %v for service to stop...\n", timeout)
		time.Sleep(timeout)
		controlServiceStart(targetPath)
		fmt.Println("Restart command sequence sent.")
	case "h", "help":
		printHelp()
	default:
		fmt.Printf("Error: Unknown command '%s'\n", cmd)
		printHelp()
	}
}

func printHelp() {
	// ... 帮助信息
	fmt.Println("A universal Windows service wrapper for command-line applications.")
	fmt.Println("\nUsage: service_wrapper.exe <command> [target_program_path]")
	fmt.Println("\nCommands:")
	fmt.Println("  i, install <path>   : Installs the target program as a Windows service.")
	fmt.Println("                        Creates 'service.json' if it doesn't exist.")
	fmt.Println("  u, uninstall <path> : Stops, removes the service, and deletes 'service.json'.")
	fmt.Println("  s, stop <path>      : Stops the service.")
	fmt.Println("  start <path>        : Starts the service.")
	fmt.Println("  r, restart <path>   : Restarts the service.")
	fmt.Println("  h, help             : Shows this help message.")
	fmt.Println("\nConfiguration is managed via 'service.json' in the target program's directory.")
	fmt.Println("All commands must be run with Administrator privileges.")
}

func installService(targetPath string) {
	// ... 安装逻辑
	fmt.Println("Attempting to install service for:", targetPath)
	absTargetPath, err := filepath.Abs(targetPath)
	if err != nil {
		log.Fatalf("ERROR: Invalid target path: %v", err)
	}
	if _, err := os.Stat(absTargetPath); os.IsNotExist(err) {
		log.Fatalf("ERROR: Target program not found at: %s", absTargetPath)
	}
	targetDir := filepath.Dir(absTargetPath)
	configPath := filepath.Join(targetDir, "service.json")
	var config ServiceConfig
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		fmt.Println("Configuration file not found, creating a new one...")
		baseName := strings.TrimSuffix(filepath.Base(absTargetPath), filepath.Ext(absTargetPath))
		hash := generateHash(absTargetPath)
		config = ServiceConfig{
			ServiceID:          fmt.Sprintf("%s_%s", baseName, hash),
			ServiceDisplayName: baseName + " Service",
			ProgramPath:        absTargetPath,
			WorkingDirectory:   targetDir,
			EnableLog:          true,
			RestartRetries:     1,
			ShutdownTimeoutSec: 10,
		}
		data, err := json.MarshalIndent(config, "", "  ")
		if err != nil {
			log.Fatalf("ERROR: Failed to create config data: %v", err)
		}
		if err := os.WriteFile(configPath, data, 0644); err != nil {
			log.Fatalf("ERROR: Failed to write config file: %v", err)
		}
		fmt.Println("New configuration file created at:", configPath)
	} else {
		fmt.Println("Existing configuration file found, using it.")
		cfg, _, err := getServiceConfig(targetPath)
		if err != nil {
			log.Fatalf("ERROR: Could not read existing config: %v", err)
		}
		config = *cfg
	}
	fmt.Printf("Service ID: %s\n", config.ServiceID)
	fmt.Printf("Display Name: %s\n", config.ServiceDisplayName)
	wrapperPath, err := os.Executable()
	if err != nil {
		log.Fatalf("ERROR: Failed to get wrapper path: %v", err)
	}
	m, err := mgr.Connect()
	if err != nil {
		log.Fatalf("ERROR: Failed to connect to SCM: %v", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(config.ServiceID)
	if err == nil {
		fmt.Println("Service already exists, removing it before re-installing...")
		s.Close()
		if err := removeService(config.ServiceID, m); err != nil {
			log.Fatalf("ERROR: Failed to remove existing service: %v", err)
		}
	}
	absConfigPath, _ := filepath.Abs(configPath)
	s, err = m.CreateService(config.ServiceID, wrapperPath, mgr.Config{
		DisplayName: config.ServiceDisplayName,
		Description: "Manages the " + filepath.Base(config.ProgramPath) + " application.",
		StartType:   mgr.StartAutomatic,
	}, absConfigPath)
	if err != nil {
		log.Fatalf("ERROR: Failed to create service: %v", err)
	}
	defer s.Close()
	fmt.Println("Service installed successfully!")
}

func uninstallService(targetPath string) {
	// ... 卸载逻辑
	config, _, err := getServiceConfig(targetPath)
	if err != nil {
		if strings.Contains(err.Error(), "configuration file not found") {
			fmt.Println("Uninstall cannot proceed: configuration file not found.")
			fmt.Println("The service may have already been uninstalled.")
			return
		}
		log.Fatalf("ERROR: %v", err)
	}
	fmt.Println("Uninstalling service:", config.ServiceDisplayName)
	m, err := mgr.Connect()
	if err != nil {
		log.Fatalf("ERROR: Failed to connect to SCM: %v", err)
	}
	defer m.Disconnect()
	if err := removeService(config.ServiceID, m); err != nil {
		log.Fatalf("ERROR: Failed to remove service: %v", err)
	}
	configPath := filepath.Join(filepath.Dir(config.ProgramPath), "service.json")
	fmt.Println("Removing configuration file:", configPath)
	os.Remove(configPath)
	fmt.Println("Service uninstalled successfully!")
}

func removeService(serviceID string, m *mgr.Mgr) error {
	// ... 内部删除服务逻辑
	s, err := m.OpenService(serviceID)
	if err != nil {
		fmt.Printf("Service '%s' is not installed, no action needed.\n", serviceID)
		return nil
	}
	defer s.Close()
	status, err := s.Query()
	if err == nil && status.State != svc.Stopped {
		fmt.Println("Service is running, stopping it first...")
		_, err = s.Control(svc.Stop)
		if err != nil {
			return fmt.Errorf("failed to send stop control to service '%s': %w", serviceID, err)
		}
		time.Sleep(4 * time.Second)
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("failed to delete service '%s': %w", serviceID, err)
	}
	fmt.Printf("Service '%s' removed.\n", serviceID)
	return nil
}

// **FIXED**: 分离 Start 和 Stop 的控制逻辑
func controlServiceStart(targetPath string) {
	config, _, err := getServiceConfig(targetPath)
	if err != nil {
		log.Fatalf("ERROR: %v", err)
	}
	fmt.Printf("Attempting to start service '%s'...\n", config.ServiceDisplayName)
	m, err := mgr.Connect()
	if err != nil {
		log.Fatalf("ERROR: Failed to connect to SCM: %v", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(config.ServiceID)
	if err != nil {
		log.Fatalf("ERROR: Service '%s' is not installed.", config.ServiceID)
	}
	defer s.Close()
	if err = s.Start(); err != nil {
		log.Fatalf("ERROR: Failed to start service: %v", err)
	}
	fmt.Println("Service start command sent successfully.")
}

func controlServiceStop(targetPath string) {
	config, _, err := getServiceConfig(targetPath)
	if err != nil {
		log.Fatalf("ERROR: %v", err)
	}
	fmt.Printf("Attempting to stop service '%s'...\n", config.ServiceDisplayName)
	m, err := mgr.Connect()
	if err != nil {
		log.Fatalf("ERROR: Failed to connect to SCM: %v", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(config.ServiceID)
	if err != nil {
		log.Fatalf("ERROR: Service '%s' is not installed.", config.ServiceID)
	}
	defer s.Close()
	status, err := s.Query()
	if err != nil {
		log.Fatalf("ERROR: Could not query service status: %v", err)
	}
	if status.State == svc.Stopped {
		fmt.Println("Service is already stopped.")
		return
	}
	_, err = s.Control(svc.Stop)
	if err != nil {
		log.Fatalf("ERROR: Failed to stop service: %v", err)
	}
	fmt.Println("Service stop command sent successfully.")
}
