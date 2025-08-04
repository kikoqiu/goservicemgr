# GoServiceMgr (gsm)

**GoServiceMgr (gsm)** is a powerful, command-line tool written in Go that wraps any command-line application (e.g., `.exe`, `.bat`) into a robust, manageable Windows service.

[![Go Version](https://img.shields.io/badge/go-1.18+-blue.svg)](https://golang.org)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Platform](https://img.shields.io/badge/platform-windows-lightgrey.svg)]()

---

## English Documentation

### Core Features

*   **Universal**: Wraps any command-line application to run as a service.
*   **Unique Service ID**: `gsm` automatically generates a unique ID for each service instance, perfectly supporting the installation of the **same application** (e.g., `node.exe`) as **multiple distinct service instances**.
*   **Powerful External Configuration**: Easily configure the target application's command-line arguments, environment variables, and working directory via a `service.json` file.
*   **Process Guardian & Auto-Restart**: Includes a built-in process guardian. If the wrapped application crashes unexpectedly, `gsm` will automatically attempt to restart it based on the configured number of retries, while the service itself remains running.
*   **Graceful Shutdown**: When stopping the service, `gsm` first attempts to send a shutdown signal to the child process and waits for a timeout, rather than immediately terminating it, ensuring maximum data integrity.
*   **Advanced Logging**:
    *   Aggregates service management logs and the target application's console output (stdout/stderr) into log files.
    *   Logs are automatically rotated on a **monthly** basis.
    *   Older log files are automatically compressed into `.zip` format to save disk space.
*   **Simple Command-Line Interface (CLI)**: Provides clear management commands like `install`, `uninstall`, `start`, `stop`, and `restart`.

### How It Works

The tool itself (`gsm.exe`) is a lightweight Windows service program.

1.  When you use the `install` command, `gsm.exe` registers **itself** as a new service with the Windows Service Control Manager (SCM), passing the path to an auto-generated `service.json` config file as its startup argument.
2.  When Windows starts this service (i.e., runs `gsm.exe` as a service), it reads the `service.json` file.
3.  Based on the configuration (target program path, arguments, etc.), it launches and manages the specified application as a child process.
4.  The `gsm` service continuously monitors the child process's status and executes the restart policy if it exits unexpectedly.
5.  All console output from the child process and events from the service itself are captured by the logging system.

### Requirements

*   **Runtime**: Windows OS. All management commands require **Administrator privileges**.
*   **Build**: Go environment (version 1.18 or higher is recommended).

### Build Instructions

If you wish to build from source, follow these steps:

1.  **Get Dependencies**:
    This project relies on the `golang.org/x/sys` package to interact with the Windows API.
    ```shell
    go get golang.org/x/sys/windows
    go get golang.org/x/sys/windows/svc
    ```

2.  **Build**:
    In the directory containing `main.go`, run the following command to build `gsm.exe`.
    ```shell
    go build -o gsm.exe main.go
    ```

### Usage Guide

All commands must be executed from a command line or PowerShell with **Administrator privileges**. The command format is `gsm.exe <command> [target_program_path]`.

#### 1. Install a Service

This is the first step for any operation. This command creates a new Windows service for your target application and generates a `service.json` configuration file in its directory.

```shell
# Syntax
.\gsm.exe install [full_path_to_target_program]

# Example: Install a service for a data processor
.\gsm.exe install C:\my_apps\data_processor.exe
```

After execution, you will see the unique `serviceId` and display name. A `service.json` file will be created at `C:\my_apps\service.json`.

#### 2. Manage a Service

All management commands locate the corresponding service via the target program's path.

*   **Start the service**
    ```shell
    .\gsm.exe start C:\my_apps\data_processor.exe
    ```

*   **Stop the service**
    ```shell
    .\gsm.exe stop C:\my_apps\data_processor.exe
    ```

*   **Restart the service**
    ```shell
    .\gsm.exe restart C:\my_apps\data_processor.exe
    ```

You can also find the service in the Windows "Services" app (services.msc) by its `serviceDisplayName` and manage it from there.

#### 3. Uninstall a Service

This command will stop the service, remove it from the system, and delete the `service.json` configuration file for a complete cleanup.

```shell
.\gsm.exe uninstall C:\my_apps\data_processor.exe
```

#### 4. Get Help

```shell
.\gsm.exe help
```

### Configuration (`service.json`)

This file is the control center for the service's behavior. After `install`, you can manually edit this file to suit your needs. **You must restart the service for any changes to take effect.**

Here is an example demonstrating all available options:

```json
{
  "serviceId": "data_processor_f3a4",
  "serviceDisplayName": "Data Processor Service (Production)",
  "programPath": "C:\\my_apps\\data_processor.exe",
  "workingDirectory": "C:\\my_apps\\data",
  "args": [
    "--mode=production",
    "--config",
    "conf.ini"
  ],
  "env": [
    "API_KEY=your_secret_key",
    "TZ=Asia/Shanghai"
  ],
  "enableLog": true,
  "restartRetries": 3,
  "shutdownTimeoutSec": 15
}
```

#### Configuration Options

| Key                  | Type       | Description                                                                                                                           |
| -------------------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| `serviceId`          | `string`   | **[Auto-generated]** The unique identifier for the service in the system. Do not modify this manually.                                |
| `serviceDisplayName` | `string`   | **[Auto-generated]** The name displayed in the "Services" app. Can be modified as needed.                                             |
| `programPath`        | `string`   | **[Auto-generated]** The absolute path to the wrapped target application.                                                             |
| `workingDirectory`   | `string`   | (Optional) Specifies the working directory for the target program. If empty, it defaults to the directory of the target program.      |
| `args`               | `[]string` | (Optional) A list of command-line arguments to pass to the target application.                                                        |
| `env`                | `[]string` | (Optional) A list of environment variables to set for the target program, in `"KEY=VALUE"` format.                                    |
| `enableLog`          | `bool`     | Enables or disables logging. `true` to enable, `false` to disable.                                                                    |
| `restartRetries`     | `int`      | (Optional) The number of times to auto-restart the application if it exits unexpectedly. Defaults to `1`.                              |
| `shutdownTimeoutSec` | `int`      | (Optional) The maximum time (in seconds) to wait for the program to exit gracefully when stopping. Defaults to `10`.                    |

### Logging

*   **Location**: If enabled, log files are stored in the `servicelog` sub-folder within the target application's directory.
*   **Format**: The log file for the current month is named `log-YYYY-MM.log`.
*   **Compression**: When a new month begins, the previous month's log file (`log-YYYY-MM.log`) is automatically compressed to `log-YYYY-MM.log.zip`, and the original file is deleted.

### Contributing

Pull requests and issues are welcome to improve this project! Potential future enhancements include:
*   More flexible log rotation strategies (e.g., by size, by day).
*   Allowing the service to be configured to run as a specific, low-privilege user.
*   Adding a health check mechanism.

### License

This project is licensed under the [MIT License](https://opensource.org/licenses/MIT).

---

## 中文说明 (Chinese Documentation)

### 核心功能

*   **通用性**: 可包装任何命令行程序（如 .exe, .bat 文件等）作为服务运行。
*   **唯一服务ID生成**: `gsm` 会自动为每个服务实例生成唯一的ID，完美支持将**同一个程序**（如 `node.exe`）安装为**多个不同的服务实例**，互不干扰。
*   **强大的外部配置**: 通过 `service.json` 文件，轻松配置目标程序的命令行参数、环境变量和工作目录。
*   **进程守护与自动重启**: 内置进程守护机制。当被包装的程序意外崩溃时，`gsm` 会根据配置的次数自动尝试重启它，而服务本身保持运行。
*   **优雅关闭 (Graceful Shutdown)**: 在停止服务时，`gsm` 会先尝试向子进程发送关闭信号并等待超时，而不是粗暴地直接终止，最大限度确保数据安全。
*   **高级日志管理**:
    *   自动将服务的管理日志和目标程序的控制台输出（stdout/stderr）聚合到日志文件中。
    *   日志按**月份**自动分割。
    *   旧的日志文件会自动被压缩为 `.zip` 格式，以节省磁盘空间。
*   **简洁的命令行接口 (CLI)**: 提供 `install`, `uninstall`, `start`, `stop`, `restart` 等简单明了的管理命令。

### 工作原理

本工具 (`gsm.exe`) 自身是一个轻量级的 Windows 服务程序。

1.  当您使用 `install` 命令时，`gsm.exe` 会在 Windows 服务管理器(SCM)中将**自身**注册为一个新服务，并把一个自动生成的 `service.json` 配置文件路径作为其启动参数。
2.  当 Windows 启动这个服务时（即运行`gsm.exe`作为服务），它会读取 `service.json` 文件。
3.  根据配置文件中的信息（如目标程序路径、参数等），它会启动并管理指定的目标程序作为一个子进程。
4.  `gsm` 服务会持续监控子进程的存活状态，并在其意外退出时执行重启策略。
5.  所有来自子进程的控制台输出和服务的自身事件都会被记录到日志系统中。

### 环境要求

*   **运行**: Windows 操作系统。所有管理命令均需要**管理员权限**。
*   **编译**: Go 语言环境 (建议版本 1.18 或更高)。

### 如何编译

如果您想从源码自行编译，请遵循以下步骤：

1.  **获取依赖**:
    本项目依赖于 `golang.org/x/sys` 包来与 Windows API 交互。
    ```shell
    go get golang.org/x/sys/windows
    go get golang.org/x/sys/windows/svc
    ```

2.  **编译**:
    在包含 `main.go` 的目录下，运行以下命令来编译生成 `gsm.exe`。
    ```shell
    go build -o gsm.exe main.go
    ```

### 使用指南

所有命令都应该在**管理员权限**的命令行或 PowerShell 中执行。命令格式为: `gsm.exe <command> [target_program_path]`

#### 1. 安装服务

这是所有操作的第一步。该命令会为您的目标程序创建一个新的 Windows 服务，并在其目录下生成一个 `service.json` 配置文件。

```shell
# 语法
.\gsm.exe install [目标程序的完整路径]

# 示例: 为一个数据处理器安装服务
.\gsm.exe install C:\my_apps\data_processor.exe
```

执行后，您会看到服务的唯一ID (`serviceId`) 和显示名称。同时，`C:\my_apps\service.json` 文件会被创建。

#### 2. 管理服务

所有管理命令都通过目标程序的路径来定位对应的服务。

*   **启动服务**
    ```shell
    .\gsm.exe start C:\my_apps\data_processor.exe
    ```

*   **停止服务**
    ```shell
    .\gsm.exe stop C:\my_apps\data_processor.exe
    ```

*   **重启服务**
    ```shell
    .\gsm.exe restart C:\my_apps\data_processor.exe
    ```

您也可以在 Windows 的 "服务" (services.msc) 应用中找到对应的服务（根据 `serviceDisplayName`）并进行启停操作。

#### 3. 卸载服务

此命令会停止服务、从系统中移除服务，并删除 `service.json` 配置文件，实现完全清理。

```shell
.\gsm.exe uninstall C:\my_apps\data_processor.exe
```

#### 4. 获取帮助

```shell
.\gsm.exe help
```

### 配置文件 (`service.json`)

这是控制服务行为的核心。在 `install` 后，您可以手动编辑此文件以满足您的需求。**修改配置后，必须重启服务才能生效。**

这是一个包含所有可用选项的示例：

```json
{
  "serviceId": "data_processor_f3a4",
  "serviceDisplayName": "数据处理器 (生产环境)",
  "programPath": "C:\\my_apps\\data_processor.exe",
  "workingDirectory": "C:\\my_apps\\data",
  "args": [
    "--mode=production",
    "--config",
    "conf.ini"
  ],
  "env": [
    "API_KEY=your_secret_key",
    "TZ=Asia/Shanghai"
  ],
  "enableLog": true,
  "restartRetries": 3,
  "shutdownTimeoutSec": 15
}
```

#### 配置项说明

| 键名                 | 类型     | 描述                                                                                                                              |
| -------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `serviceId`          | `string` | **[自动生成]** 服务在系统中的唯一标识符。请勿手动修改。                                                                               |
| `serviceDisplayName` | `string` | **[自动生成]** 服务在 "服务" 应用中显示的名称。可以按需修改。                                                                       |
| `programPath`        | `string` | **[自动生成]** 被包装的目标程序的绝对路径。                                                                                         |
| `workingDirectory`   | `string` | (可选) 指定目标程序的工作目录。如果留空，默认为目标程序所在的目录。                                                              |
| `args`               | `[]string` | (可选) 传递给目标程序的命令行参数列表。                                                                                           |
| `env`                | `[]string` | (可选) 为目标程序设置的环境变量列表，格式为 `"KEY=VALUE"`。                                                                       |
| `enableLog`          | `bool`   | 是否启用日志记录。`true` 为启用，`false` 为禁用。                                                                                    |
| `restartRetries`     | `int`    | (可选) 当程序意外退出时，自动重启的次数。默认为 `1`。                                                                                |
| `shutdownTimeoutSec` | `int`    | (可选) 停止服务时，等待程序优雅退出的最长时间（秒）。超时后将强制终止。默认为 `10`。                                                  |

### 日志记录

*   **位置**: 如果启用，日志文件会存储在目标程序所在目录下的 `servicelog` 文件夹中。
*   **格式**: 当前月份的日志文件名为 `log-YYYY-MM.log`。
*   **压缩**: 当进入新月份时，上个月的日志文件 `log-YYYY-MM.log` 会被自动压缩成 `log-YYYY-MM.log.zip`，并删除原文件。

### 贡献

欢迎提交 PRs 或 Issues 来改进这个项目！一些可能的未来方向包括：
*   支持更灵活的日志轮转策略（如按大小、按天）。
*   允许配置服务以特定的低权限用户运行。
*   增加健康检查机制。

### 许可证

本项目采用 [MIT License](https://opensource.org/licenses/MIT) 授权。